package api_service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"phytomni-server/common/citation"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

const (
	c3ExchangeSchemaVersion = 2
	c3ExpectedG2ManifestSHA = "42256b0015f75e91e1ce9ef3236a4654595b23eb60b61e6b00cd4e3a2e1e1e38"
	c3ExchangeOwner         = "alice"
	c3ExchangeOtherOwner    = "mallory"
	c3ExchangeServiceToken  = "c3-exchange-service-token"
	c3ExchangeUserAPIKey    = "ptm_c3_exchange_test_key"
	c3ExchangeExportRelpath = "exports/combined_export.jsonl"
)

type c3BotManifest struct {
	SchemaVersion       int                      `json:"schema_version"`
	BatchRunID          string                   `json:"batch_run_id"`
	G2DefSHA            string                   `json:"g2_def_sha"`
	G2ManifestSHA256    string                   `json:"g2_manifest_sha256"`
	ScenariosVerified   []string                 `json:"scenarios_verified"`
	Records             []c3BotRecord            `json:"records"`
	AuthorizedContexts  json.RawMessage          `json:"authorized_contexts"`
	S20OutOfOrderEvents c3BotS20OutOfOrderEvents `json:"s20_out_of_order_events"`
	ExpectedMetrics     json.RawMessage          `json:"expected_metrics"`
	SecurityReceipts    json.RawMessage          `json:"security_receipts"`
}

type c3BotS20OutOfOrderEvents struct {
	ExecutionID          string   `json:"execution_id"`
	MessageID            string   `json:"message_id"`
	ArrivalEventRelpaths []string `json:"arrival_event_relpaths"`
	ActiveRevision       int64    `json:"active_revision"`
	ArchivedRevision     int64    `json:"archived_revision"`
}

type c3BotRecord struct {
	SlotID                string              `json:"slot_id"`
	QuestionID            string              `json:"question_id"`
	Condition             string              `json:"condition"`
	ReplicateID           string              `json:"replicate_id"`
	RecordKind            string              `json:"record_kind"`
	ExpectedState         string              `json:"expected_state"`
	IsPrimarySlot         bool                `json:"is_primary_slot"`
	PrimaryOutputRevision *int64              `json:"primary_output_revision"`
	ReboundFrom           json.RawMessage     `json:"rebound_from"`
	AnswerText            string              `json:"answer_text"`
	AnswerIdentity        json.RawMessage     `json:"answer_identity"`
	DeliveryState         string              `json:"delivery_state"`
	UnavailableReason     *string             `json:"unavailable_reason"`
	EvidenceRef           json.RawMessage     `json:"evidence_ref"`
	V2EventRelpath        *string             `json:"v2_event_relpath"`
	BundleRelpath         *string             `json:"bundle_relpath"`
	BundleSHA256          *string             `json:"bundle_sha256"`
	BundleSizeBytes       *int64              `json:"bundle_size_bytes"`
	ScopeSummary          *string             `json:"scope_summary"`
	MaterialSummary       json.RawMessage     `json:"material_summary"`
	InventoryPageRelpaths []string            `json:"inventory_page_relpaths"`
	DetailPagesByClaim    map[string][]string `json:"detail_pages_by_claim"`
}

type c3WebNegativeChecks struct {
	LastPageSwapRejected          bool `json:"last_page_swap_rejected"`
	CrossRevisionSpliceRejected   bool `json:"cross_revision_splice_rejected"`
	MissingCitationDigestRejected bool `json:"missing_citation_digest_rejected"`
	CrossOwnerRejected            bool `json:"cross_owner_rejected"`
	JointMissingArtifactRejected  bool `json:"joint_missing_artifact_rejected"`
}

type c3WebManifest struct {
	SchemaVersion          int                 `json:"schema_version"`
	BatchRunID             string              `json:"batch_run_id"`
	G2DefSHA               string              `json:"g2_def_sha"`
	G2ManifestSHA256       string              `json:"g2_manifest_sha256"`
	ExportJSONLRelpath     string              `json:"export_jsonl_relpath"`
	ExportJSONLSHA256      string              `json:"export_jsonl_sha256"`
	ExportedStreamRecords  int                 `json:"exported_stream_records"`
	ExportedHistoryRecords int                 `json:"exported_history_records"`
	S20LateRev1Archived    bool                `json:"s20_late_rev1_archived"`
	NegativeChecks         c3WebNegativeChecks `json:"negative_checks"`
}

type c3LoadedRecord struct {
	Spec           c3BotRecord
	AnswerID       citation.C3AnswerIdentity
	Ref            *citation.EvidenceRef
	Bundle         *citation.EvidenceBundle
	Legacy         *citation.LegacyUncollectedEnvelope
	BundleBytes    []byte
	V2EventBytes   []byte
	V2Event        *rxBot.ExecutionEventV2
	InventoryPages []c3LoadedPage
	DetailPages    map[string][]c3LoadedPage
	IsMultiPage    bool
}

type c3LoadedPage struct {
	Cursor string
	Raw    []byte
	Page   citation.EvidencePage
}

type c3MockArtifact struct {
	Ref             citation.EvidenceRef
	BundleBytes     []byte
	InvByCursor     map[string][]byte
	DetailByClaimCu map[string]map[string][]byte
}

type c3ExchangeServerState struct {
	mu             sync.RWMutex
	v2Artifacts    map[string]*c3MockArtifact
	nonV2Artifacts map[string]*c3MockArtifact
	bundleOverride map[string][]byte
	pageOverride   map[string][]byte
}

func c3SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func vendoredC3PackRoot() string {
	return filepath.Join("..", "..", "external", "bot", "testdata", "head", "claim-evidence", "v2")
}

func readFileSHA256Hex(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return c3SHA256Hex(raw), nil
}

func readBotArtifact(botDir, relPath string) ([]byte, error) {
	rel := strings.TrimSpace(relPath)
	if rel == "" {
		return nil, errors.New("empty bot artifact relative path")
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return nil, fmt.Errorf("bot artifact path must be relative: %q", relPath)
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
		return nil, fmt.Errorf("bot artifact path traverses outside bot directory: %q", relPath)
	}
	absBot, err := filepath.EvalSymlinks(botDir)
	if err != nil {
		return nil, fmt.Errorf("resolve bot directory %q: %w", botDir, err)
	}
	candidate := filepath.Join(absBot, cleanRel)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return nil, fmt.Errorf("read bot artifact %q: %w", relPath, err)
	}
	prefix := absBot + string(os.PathSeparator)
	if !strings.HasPrefix(resolved, prefix) {
		return nil, fmt.Errorf("bot artifact resolves outside bot directory: %q", relPath)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("stat bot artifact %q: %w", relPath, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("bot artifact is a directory: %q", relPath)
	}
	return os.ReadFile(resolved)
}

func decodeC3AnswerIdentityJSON(raw json.RawMessage) (citation.C3AnswerIdentity, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return citation.C3AnswerIdentity{}, errors.New("answer_identity is required")
	}
	parsed, err := citation.DecodeStrictC3JSON(trimmed, "answer_identity")
	if err != nil {
		return citation.C3AnswerIdentity{}, err
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj == nil {
		return citation.C3AnswerIdentity{}, errors.New("answer_identity must be an object")
	}
	kind, _ := obj["kind"].(string)
	switch kind {
	case "v2":
		if len(obj) != 5 {
			return citation.C3AnswerIdentity{}, errors.New("invalid v2 answer_identity key count")
		}
		execID, ok1 := obj["execution_id"].(string)
		msgID, ok2 := obj["message_id"].(string)
		rev, ok3 := obj["output_revision"].(int64)
		sha, ok4 := obj["answer_sha256"].(string)
		if !ok1 || !ok2 || !ok3 || !ok4 || execID == "" || msgID == "" || rev < 0 || !isLowerHex64(sha) {
			return citation.C3AnswerIdentity{}, errors.New("invalid v2 answer_identity fields")
		}
		return citation.C3AnswerIdentity{
			Kind: "v2", ExecutionID: execID, MessageID: msgID, OutputRevision: &rev, AnswerSHA256: sha,
		}, nil
	case "non_v2":
		if len(obj) != 3 {
			return citation.C3AnswerIdentity{}, errors.New("invalid non_v2 answer_identity key count")
		}
		ansID, ok1 := obj["answer_id"].(string)
		sha, ok2 := obj["answer_sha256"].(string)
		if !ok1 || !ok2 || ansID == "" || !isLowerHex64(sha) {
			return citation.C3AnswerIdentity{}, errors.New("invalid non_v2 answer_identity fields")
		}
		return citation.C3AnswerIdentity{Kind: "non_v2", AnswerID: ansID, AnswerSHA256: sha}, nil
	default:
		return citation.C3AnswerIdentity{}, fmt.Errorf("invalid answer_identity kind %q", kind)
	}
}

func decodeLegacyUncollectedBundleBytes(raw []byte) (citation.LegacyUncollectedEnvelope, error) {
	parsed, err := citation.DecodeStrictC3JSON(raw, "legacy_uncollected")
	if err != nil {
		return citation.LegacyUncollectedEnvelope{}, err
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj == nil {
		return citation.LegacyUncollectedEnvelope{}, errors.New("legacy_uncollected bundle must be JSON object")
	}
	if ver, hasVer := obj["schema_version"]; hasVer {
		verInt, ok := ver.(int64)
		if !ok || verInt != c3ExchangeSchemaVersion {
			return citation.LegacyUncollectedEnvelope{}, fmt.Errorf("legacy_uncollected schema_version %v != 2", ver)
		}
		delete(obj, "schema_version")
	}
	canon, err := citation.CanonicalC3(obj)
	if err != nil {
		return citation.LegacyUncollectedEnvelope{}, err
	}
	return citation.DecodeLegacyUncollectedEnvelope(canon)
}

func answerIdentityEqual(a, b citation.C3AnswerIdentity) bool {
	return exportAnswerIdentityEqual(a, b)
}

func loadAndValidateBotManifest(exchangeDir, expectedRunID string) (c3BotManifest, error) {
	if strings.TrimSpace(exchangeDir) == "" {
		return c3BotManifest{}, errors.New("exchange directory is empty")
	}
	webManifestPath := filepath.Join(exchangeDir, "web", "web_manifest.json")
	if _, err := os.Stat(webManifestPath); err == nil {
		return c3BotManifest{}, fmt.Errorf("refusing cross-batch reuse: %s already exists", webManifestPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return c3BotManifest{}, fmt.Errorf("stat web manifest %s: %w", webManifestPath, err)
	}
	botDir := filepath.Join(exchangeDir, "bot")
	raw, err := readBotArtifact(botDir, "bot_manifest.json")
	if err != nil {
		return c3BotManifest{}, fmt.Errorf("missing or unreadable bot_manifest.json: %w", err)
	}
	if _, err := citation.DecodeStrictC3JSON(raw, "bot_manifest"); err != nil {
		return c3BotManifest{}, fmt.Errorf("invalid bot_manifest.json syntax: %w", err)
	}
	var manifest c3BotManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return c3BotManifest{}, fmt.Errorf("unmarshal bot_manifest.json: %w", err)
	}
	if manifest.SchemaVersion != c3ExchangeSchemaVersion {
		return c3BotManifest{}, fmt.Errorf("unexpected bot_manifest schema_version %d", manifest.SchemaVersion)
	}
	if strings.TrimSpace(manifest.BatchRunID) == "" {
		return c3BotManifest{}, errors.New("bot_manifest batch_run_id is blank")
	}
	if expectedRunID != "" && manifest.BatchRunID != expectedRunID {
		return c3BotManifest{}, fmt.Errorf("batch_run_id %q does not match expected %q", manifest.BatchRunID, expectedRunID)
	}
	if strings.TrimSpace(manifest.G2DefSHA) == "" {
		return c3BotManifest{}, errors.New("bot_manifest g2_def_sha is blank")
	}
	localPackSHA, err := readFileSHA256Hex(filepath.Join(vendoredC3PackRoot(), "MANIFEST.sha256"))
	if err != nil {
		return c3BotManifest{}, fmt.Errorf("read vendored G2 MANIFEST.sha256: %w", err)
	}
	if localPackSHA != c3ExpectedG2ManifestSHA {
		return c3BotManifest{}, fmt.Errorf("vendored G2 MANIFEST.sha256 %s != pinned %s", localPackSHA, c3ExpectedG2ManifestSHA)
	}
	if manifest.G2ManifestSHA256 != c3ExpectedG2ManifestSHA {
		return c3BotManifest{}, fmt.Errorf("bot_manifest g2_manifest_sha256 %s != pinned %s", manifest.G2ManifestSHA256, c3ExpectedG2ManifestSHA)
	}
	if len(manifest.Records) == 0 {
		return c3BotManifest{}, errors.New("bot_manifest contains zero records")
	}
	return manifest, nil
}

func loadAndVerifyV2Event(botDir, relPath string) ([]byte, rxBot.ExecutionEventV2, *rxBot.ExecutionClaimEvidenceStateV2, error) {
	raw, err := readBotArtifact(botDir, relPath)
	if err != nil {
		return nil, rxBot.ExecutionEventV2{}, nil, err
	}
	parsed, err := citation.DecodeStrictC3JSON(raw, "v2_event")
	if err != nil {
		return nil, rxBot.ExecutionEventV2{}, nil, fmt.Errorf("event %s failed strict C3 JSON check: %w", relPath, err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, rxBot.ExecutionEventV2{}, nil, fmt.Errorf("event %s must be JSON object", relPath)
	}
	if payloadObj, ok := obj["public_payload"].(map[string]any); ok {
		if _, hasInline := payloadObj["claim_evidence"]; hasInline {
			return nil, rxBot.ExecutionEventV2{}, nil, fmt.Errorf("event %s illegally embeds inline claim_evidence", relPath)
		}
	}
	var event rxBot.ExecutionEventV2
	if err := json.Unmarshal(raw, &event); err != nil {
		return nil, rxBot.ExecutionEventV2{}, nil, fmt.Errorf("unmarshal event %s: %w", relPath, err)
	}
	state, err := rxBot.ExtractExecutionClaimEvidenceStateV2(event)
	if err != nil {
		return nil, rxBot.ExecutionEventV2{}, nil, fmt.Errorf("ExtractExecutionClaimEvidenceStateV2(%s): %w", relPath, err)
	}
	if state == nil {
		return nil, rxBot.ExecutionEventV2{}, nil, fmt.Errorf("event %s missing C3 v2 claim_evidence state", relPath)
	}
	return raw, event, state, nil
}

func loadAndVerifyPageChain(
	botDir string,
	relPaths []string,
	ref *citation.EvidenceRef,
	wantView, wantClaimID string,
) ([]c3LoadedPage, error) {
	pages := make([]c3LoadedPage, 0, len(relPaths))
	cursor := ""
	seenCursors := map[string]struct{}{}
	var expectedOffset int64
	var expectedTotal int64
	for i, rel := range relPaths {
		raw, err := readBotArtifact(botDir, rel)
		if err != nil {
			return nil, err
		}
		page, err := citation.DecodeEvidencePage(raw)
		if err != nil {
			return nil, fmt.Errorf("page %s invalid: %w", rel, err)
		}
		if page.View != wantView {
			return nil, fmt.Errorf("page %s view %q != %q", rel, page.View, wantView)
		}
		if wantView == "detail" && (page.ClaimID == nil || *page.ClaimID != wantClaimID) {
			return nil, fmt.Errorf("page %s claim_id mismatch for %q", rel, wantClaimID)
		}
		if ref != nil {
			if err := citation.VerifyEvidencePageMatchesRef(*ref, page, wantView, wantClaimID); err != nil {
				return nil, fmt.Errorf("page %s failed ref binding: %w", rel, err)
			}
		}
		if i == 0 {
			expectedTotal = page.Total
		} else if page.Total != expectedTotal {
			return nil, fmt.Errorf("page %s total %d != %d", rel, page.Total, expectedTotal)
		}
		if page.Offset != expectedOffset {
			return nil, fmt.Errorf("page %s offset %d != %d", rel, page.Offset, expectedOffset)
		}
		count := int64(len(page.InventoryItems))
		if wantView == "detail" {
			count = int64(len(page.EvidenceItems))
		}
		expectedOffset += count
		pages = append(pages, c3LoadedPage{Cursor: cursor, Raw: raw, Page: page})
		if i < len(relPaths)-1 {
			if page.NextCursor == nil || *page.NextCursor == "" {
				return nil, fmt.Errorf("page %s terminated early before last page", rel)
			}
			if _, dup := seenCursors[*page.NextCursor]; dup {
				return nil, fmt.Errorf("page %s repeated cursor %q", rel, *page.NextCursor)
			}
			seenCursors[*page.NextCursor] = struct{}{}
			cursor = *page.NextCursor
		} else if page.NextCursor != nil {
			return nil, fmt.Errorf("last page %s still has next_cursor %q", rel, *page.NextCursor)
		}
	}
	if len(pages) > 0 && expectedOffset != expectedTotal {
		return nil, fmt.Errorf("%s page chain covered %d != total %d", wantView, expectedOffset, expectedTotal)
	}
	return pages, nil
}

func loadAndVerifyBotRecords(botDir string, manifest c3BotManifest) ([]c3LoadedRecord, error) {
	loaded := make([]c3LoadedRecord, 0, len(manifest.Records))
	for _, spec := range manifest.Records {
		if strings.TrimSpace(spec.SlotID) == "" {
			return nil, errors.New("record missing slot_id")
		}
		switch spec.RecordKind {
		case "initial", "supplement", "recheck", "legacy_uncollected":
		default:
			return nil, fmt.Errorf("record %s has invalid record_kind %q", spec.SlotID, spec.RecordKind)
		}
		answerID, err := decodeC3AnswerIdentityJSON(spec.AnswerIdentity)
		if err != nil {
			return nil, fmt.Errorf("record %s invalid answer_identity: %w", spec.SlotID, err)
		}
		rec := c3LoadedRecord{
			Spec:        spec,
			AnswerID:    answerID,
			DetailPages: make(map[string][]c3LoadedPage, len(spec.DetailPagesByClaim)),
		}
		if spec.V2EventRelpath != nil && strings.TrimSpace(*spec.V2EventRelpath) != "" {
			rawEv, ev, state, err := loadAndVerifyV2Event(botDir, *spec.V2EventRelpath)
			if err != nil {
				return nil, fmt.Errorf("record %s v2 event: %w", spec.SlotID, err)
			}
			rec.V2EventBytes = rawEv
			evCopy := ev
			rec.V2Event = &evCopy
			if state.State != spec.DeliveryState {
				return nil, fmt.Errorf("record %s event delivery_state %q != manifest %q", spec.SlotID, state.State, spec.DeliveryState)
			}
			if state.State == citation.C3DeliveryReference && state.Ref != nil {
				if !answerIdentityEqual(state.Ref.AnswerIdentity, answerID) {
					return nil, fmt.Errorf("record %s event ref answer_identity mismatch", spec.SlotID)
				}
			}
		}
		trimmedRef := bytes.TrimSpace(spec.EvidenceRef)
		if len(trimmedRef) > 0 && !bytes.Equal(trimmedRef, []byte("null")) {
			ref, err := citation.DecodeEvidenceRef(trimmedRef)
			if err != nil {
				return nil, fmt.Errorf("record %s invalid evidence_ref: %w", spec.SlotID, err)
			}
			if !answerIdentityEqual(ref.AnswerIdentity, answerID) {
				return nil, fmt.Errorf("record %s evidence_ref answer_identity mismatch", spec.SlotID)
			}
			rec.Ref = &ref
			if rec.V2Event != nil {
				state, err := rxBot.ExtractExecutionClaimEvidenceStateV2(*rec.V2Event)
				if err != nil || state == nil || state.Ref == nil || !citation.EvidenceRefEqual(*state.Ref, ref) {
					return nil, fmt.Errorf("record %s event ref disagrees with manifest evidence_ref", spec.SlotID)
				}
			}
		} else if spec.DeliveryState == citation.C3DeliveryReference {
			return nil, fmt.Errorf("record %s declares delivery_state=reference without evidence_ref", spec.SlotID)
		}
		if spec.RecordKind == "legacy_uncollected" {
			if rec.Ref != nil {
				return nil, fmt.Errorf("legacy_uncollected record %s must not carry evidence_ref", spec.SlotID)
			}
			legacyEnv := citation.LegacyUncollectedEnvelope{
				Status:         citation.C3StatusUnverified,
				Reason:         citation.C3ReasonLegacyNotCollected,
				AnswerIdentity: answerID,
			}
			if spec.BundleRelpath != nil && strings.TrimSpace(*spec.BundleRelpath) != "" {
				bundleBytes, err := readBotArtifact(botDir, *spec.BundleRelpath)
				if err != nil {
					return nil, fmt.Errorf("record %s legacy bundle: %w", spec.SlotID, err)
				}
				gotSHA := c3SHA256Hex(bundleBytes)
				if spec.BundleSHA256 != nil && *spec.BundleSHA256 != gotSHA {
					return nil, fmt.Errorf("record %s legacy bundle_sha256 mismatch: got %s want %s", spec.SlotID, gotSHA, *spec.BundleSHA256)
				}
				if spec.BundleSizeBytes != nil && *spec.BundleSizeBytes != int64(len(bundleBytes)) {
					return nil, fmt.Errorf("record %s legacy bundle_size_bytes mismatch: got %d want %d", spec.SlotID, len(bundleBytes), *spec.BundleSizeBytes)
				}
				decoded, err := decodeLegacyUncollectedBundleBytes(bundleBytes)
				if err != nil {
					return nil, fmt.Errorf("record %s invalid legacy bundle: %w", spec.SlotID, err)
				}
				if !answerIdentityEqual(decoded.AnswerIdentity, answerID) {
					return nil, fmt.Errorf("record %s legacy bundle answer_identity mismatch", spec.SlotID)
				}
				legacyEnv = decoded
				rec.BundleBytes = bundleBytes
			}
			rec.Legacy = &legacyEnv
			loaded = append(loaded, rec)
			continue
		}
		if spec.DeliveryState == citation.C3DeliveryUnavailable {
			if spec.UnavailableReason == nil || strings.TrimSpace(*spec.UnavailableReason) == "" {
				return nil, fmt.Errorf("unavailable record %s missing unavailable_reason", spec.SlotID)
			}
			loaded = append(loaded, rec)
			continue
		}
		if answerID.Kind == "v2" && spec.DeliveryState == "inline" {
			return nil, fmt.Errorf("v2 record %s illegally uses inline delivery", spec.SlotID)
		}
		if spec.BundleRelpath == nil || strings.TrimSpace(*spec.BundleRelpath) == "" {
			return nil, fmt.Errorf("collected record %s missing bundle_relpath", spec.SlotID)
		}
		bundleBytes, err := readBotArtifact(botDir, *spec.BundleRelpath)
		if err != nil {
			return nil, fmt.Errorf("record %s bundle: %w", spec.SlotID, err)
		}
		gotSHA := c3SHA256Hex(bundleBytes)
		if spec.BundleSHA256 != nil && *spec.BundleSHA256 != gotSHA {
			return nil, fmt.Errorf("record %s bundle_sha256 mismatch: got %s want %s", spec.SlotID, gotSHA, *spec.BundleSHA256)
		}
		if spec.BundleSizeBytes != nil && *spec.BundleSizeBytes != int64(len(bundleBytes)) {
			return nil, fmt.Errorf("record %s bundle_size_bytes mismatch: got %d want %d", spec.SlotID, len(bundleBytes), *spec.BundleSizeBytes)
		}
		var bundle citation.EvidenceBundle
		if rec.Ref != nil {
			bundle, err = citation.VerifyEvidenceBundleBytes(*rec.Ref, bundleBytes)
			if err != nil {
				return nil, fmt.Errorf("record %s bundle failed ref verification: %w", spec.SlotID, err)
			}
		} else {
			bundle, err = citation.DecodeEvidenceBundle(bundleBytes)
			if err != nil {
				return nil, fmt.Errorf("record %s invalid bundle: %w", spec.SlotID, err)
			}
			canon, err := citation.CanonicalC3(bundle)
			if err != nil || !bytes.Equal(canon, bundleBytes) {
				return nil, fmt.Errorf("record %s bundle is not canonical UTF-8 JSON", spec.SlotID)
			}
		}
		if !answerIdentityEqual(bundle.AnswerIdentity, answerID) {
			return nil, fmt.Errorf("record %s bundle answer_identity mismatch", spec.SlotID)
		}
		if spec.AnswerText != "" {
			if err := citation.ValidateEvidenceBundleAnswer(bundle, spec.AnswerText); err != nil {
				return nil, fmt.Errorf("record %s bundle answer validation failed: %w", spec.SlotID, err)
			}
		}
		if spec.ScopeSummary != nil && *spec.ScopeSummary != "" && *spec.ScopeSummary != bundle.ScopeSummary {
			return nil, fmt.Errorf("record %s scope_summary mismatch", spec.SlotID)
		}
		rec.BundleBytes = bundleBytes
		bundleCopy := bundle
		rec.Bundle = &bundleCopy
		if len(spec.InventoryPageRelpaths) > 0 {
			invPages, err := loadAndVerifyPageChain(botDir, spec.InventoryPageRelpaths, rec.Ref, "inventory", "")
			if err != nil {
				return nil, fmt.Errorf("record %s inventory pages: %w", spec.SlotID, err)
			}
			rec.InventoryPages = invPages
			if len(invPages) >= 2 {
				rec.IsMultiPage = true
			}
		}
		for claimID, rels := range spec.DetailPagesByClaim {
			detPages, err := loadAndVerifyPageChain(botDir, rels, rec.Ref, "detail", claimID)
			if err != nil {
				return nil, fmt.Errorf("record %s detail pages for %s: %w", spec.SlotID, claimID, err)
			}
			rec.DetailPages[claimID] = detPages
			if len(detPages) >= 2 {
				rec.IsMultiPage = true
			}
		}
		loaded = append(loaded, rec)
	}
	return loaded, nil
}

func v2ArtifactKey(execID, artID string) string {
	return execID + "|" + artID
}

func pageOverrideKey(execID, artID, view, claimID, cursor string) string {
	return execID + "|" + artID + "|" + view + "|" + claimID + "|" + cursor
}

func newC3ExchangeBotServer(t *testing.T, records []c3LoadedRecord) (*httptest.Server, *c3ExchangeServerState) {
	t.Helper()
	state := &c3ExchangeServerState{
		v2Artifacts:    map[string]*c3MockArtifact{},
		nonV2Artifacts: map[string]*c3MockArtifact{},
		bundleOverride: map[string][]byte{},
		pageOverride:   map[string][]byte{},
	}
	for _, rec := range records {
		if rec.Ref == nil || len(rec.BundleBytes) == 0 {
			continue
		}
		art := &c3MockArtifact{
			Ref:             *rec.Ref,
			BundleBytes:     rec.BundleBytes,
			InvByCursor:     map[string][]byte{},
			DetailByClaimCu: map[string]map[string][]byte{},
		}
		for _, p := range rec.InventoryPages {
			art.InvByCursor[p.Cursor] = p.Raw
		}
		for cid, ps := range rec.DetailPages {
			m := map[string][]byte{}
			for _, p := range ps {
				m[p.Cursor] = p.Raw
			}
			art.DetailByClaimCu[cid] = m
		}
		if rec.Ref.AnswerIdentity.Kind == "v2" {
			state.v2Artifacts[v2ArtifactKey(rec.Ref.AnswerIdentity.ExecutionID, rec.Ref.ID)] = art
		} else {
			state.nonV2Artifacts[rec.Ref.ID] = art
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/claim-evidence/") {
			if r.Header.Get("Authorization") != "Bearer "+c3ExchangeUserAPIKey {
				http.Error(w, `{"error":{"type":"auth","code":403,"message":"forbidden"}}`, http.StatusForbidden)
				return
			}
			artID := strings.TrimPrefix(r.URL.Path, "/v1/claim-evidence/")
			state.mu.RLock()
			art := state.nonV2Artifacts[artID]
			override := state.bundleOverride["non_v2|"+artID]
			state.mu.RUnlock()
			if art == nil {
				http.NotFound(w, r)
				return
			}
			serveMockClaimArtifact(w, r, art, "", override, nil)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/v2/executions/") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Service-Token") != c3ExchangeServiceToken {
			http.Error(w, `{"error":{"type":"auth","code":401,"message":"unauthorized"}}`, http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Phyto-Owner") != c3ExchangeOwner {
			http.Error(w, `{"error":{"type":"auth","code":403,"message":"forbidden"}}`, http.StatusForbidden)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/executions/"), "/")
		if len(parts) < 4 || parts[1] != "targets" || parts[2] != "artifact" {
			http.NotFound(w, r)
			return
		}
		execID, artID := parts[0], parts[3]
		key := v2ArtifactKey(execID, artID)
		state.mu.RLock()
		art := state.v2Artifacts[key]
		bundleOv := state.bundleOverride[key]
		pageOv := state.pageOverride
		state.mu.RUnlock()
		if art == nil {
			http.NotFound(w, r)
			return
		}
		if len(parts) == 4 {
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"schema_version":     2,
				"execution_id":       execID,
				"target":             map[string]any{"kind": "artifact", "id": artID},
				"resolution":         "authorized",
				"delivery_available": true,
				"name":               "claim-evidence.json",
				"media_type":         "application/json",
				"size_bytes":         art.Ref.SizeBytes,
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		if len(parts) == 5 && parts[4] == "content" {
			serveMockClaimArtifact(w, r, art, execID, bundleOv, pageOv)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, state
}

func serveMockClaimArtifact(
	w http.ResponseWriter,
	r *http.Request,
	art *c3MockArtifact,
	execID string,
	bundleOverride []byte,
	pageOverrides map[string][]byte,
) {
	view := r.URL.Query().Get("view")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Claim-Evidence-Sha256", art.Ref.ContentSHA256)
	w.Header().Set("X-Claim-Evidence-View-Id", art.Ref.ViewID)
	if view == "" {
		body := art.BundleBytes
		if bundleOverride != nil {
			body = bundleOverride
		}
		w.Header().Set("Content-Disposition", `attachment; filename="claim-evidence.json"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
		return
	}
	cursor := r.URL.Query().Get("cursor")
	claimID := r.URL.Query().Get("claim_id")
	if pageOverrides != nil {
		if ov, ok := pageOverrides[pageOverrideKey(execID, art.Ref.ID, view, claimID, cursor)]; ok {
			_, _ = w.Write(ov)
			return
		}
	}
	switch view {
	case "inventory":
		body, ok := art.InvByCursor[cursor]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	case "detail":
		claimMap := art.DetailByClaimCu[claimID]
		if claimMap == nil {
			http.NotFound(w, r)
			return
		}
		body, ok := claimMap[cursor]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	default:
		http.Error(w, `{"error":{"type":"invalid","code":400,"message":"bad view"}}`, http.StatusBadRequest)
	}
}

func seedExchangeDBForRecords(t *testing.T, records []c3LoadedRecord) {
	t.Helper()
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	gdb := model.DB(ctx)
	now := time.Now().UTC()
	seenExec := map[string]bool{}
	nextLogID := int64(7001)
	for i, rec := range records {
		if rec.Ref == nil {
			continue
		}
		if rec.Ref.AnswerIdentity.Kind == "v2" {
			execID := rec.Ref.AnswerIdentity.ExecutionID
			if seenExec[execID] {
				continue
			}
			seenExec[execID] = true
			runID := "run-exch-" + strconv.Itoa(i+1)
			fp := c3SHA256Hex([]byte(execID))
			if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
				UserName:           c3ExchangeOwner,
				ExecutionID:        execID,
				RequestFingerprint: fp,
				FingerprintVersion: 2,
				BotRunID:           &runID,
				Status:             "succeeded",
				TrackingHealth:     "healthy",
				CreatedAt:          now,
				UpdatedAt:          now,
			}).Error; err != nil {
				t.Fatalf("seed admission %s: %v", execID, err)
			}
		} else {
			refJSON, err := citation.CanonicalC3(*rec.Ref)
			if err != nil {
				t.Fatalf("canonicalize non_v2 ref %s: %v", rec.Spec.SlotID, err)
			}
			if err := gdb.Create(&model.QuestionAgentLog{
				Id:         nextLogID,
				DialogueId: "dlg-exch-nonv2-" + strconv.Itoa(i+1),
				FId:        0,
				UserName:   c3ExchangeOwner,
				ToolName:   "KnowledgeAgent",
				Status:     statusSucceeded,
				TaskId:     "task-exch-nonv2-" + strconv.Itoa(i+1),
				Answer:     fmt.Sprintf(`{"content":"ok","doc_list":[],"delivery_state":"reference","claim_evidence_ref":%s}`, refJSON),
			}).Error; err != nil {
				t.Fatalf("seed non_v2 log %s: %v", rec.Spec.SlotID, err)
			}
			nextLogID++
		}
	}
}

func buildPagedExportSource(
	svc *Service,
	rec c3LoadedRecord,
	scope string,
) *ExportPagedBundleSource {
	ref := *rec.Ref
	bundle := *rec.Bundle
	execID := ref.AnswerIdentity.ExecutionID
	return &ExportPagedBundleSource{
		Meta: ExportBundleMeta{
			AnswerIdentity:       bundle.AnswerIdentity,
			VerificationID:       bundle.VerificationID,
			RecordKind:           bundle.RecordKind,
			ParentVerificationID: bundle.ParentVerificationID,
			ScopeSummary:         bundle.ScopeSummary,
			InventoryStatus:      bundle.InventoryStatus,
			VerificationStatus:   bundle.VerificationStatus,
			IncompleteReason:     bundle.IncompleteReason,
			ClaimCount:           bundle.ClaimCount,
			RowCount:             bundle.RowCount,
			MaterialSummary:      bundle.MaterialSummary,
			ContentSHA256:        ref.ContentSHA256,
		},
		NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
			page, err := svc.ReadClaimPage(ctx, c3ExchangeOwner, execID, ref, "", cursor, 0)
			if err != nil {
				return ExportClaimPage{}, err
			}
			next := ""
			if page.NextCursor != nil {
				next = *page.NextCursor
			}
			return ExportClaimPage{
				ProvenanceScope: scope,
				VerificationID:  page.VerificationID,
				ContentSHA256:   page.ContentSHA256,
				Items:           page.InventoryItems,
				NextCursor:      next,
			}, nil
		},
		NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
			if len(rec.DetailPages[claimID]) == 0 {
				return ExportEvidencePage{
					ProvenanceScope: scope,
					VerificationID:  ref.VerificationID,
					ContentSHA256:   ref.ContentSHA256,
				}, nil
			}
			page, err := svc.ReadClaimPage(ctx, c3ExchangeOwner, execID, ref, claimID, cursor, 0)
			if err != nil {
				return ExportEvidencePage{}, err
			}
			next := ""
			if page.NextCursor != nil {
				next = *page.NextCursor
			}
			return ExportEvidencePage{
				ProvenanceScope: scope,
				VerificationID:  page.VerificationID,
				ContentSHA256:   page.ContentSHA256,
				Items:           page.EvidenceItems,
				NextCursor:      next,
			}, nil
		},
	}
}

func makeRawExportRecordSource(
	ctx context.Context,
	svc *Service,
	rec c3LoadedRecord,
	scope string,
) (ExportRecordSource, error) {
	ref := *rec.Ref
	if ref.AnswerIdentity.Kind == "v2" {
		src, err := svc.openRawReferenceExportSource(ctx, c3ExchangeOwner, ref.AnswerIdentity.ExecutionID, scope, ref)
		if err != nil {
			return ExportRecordSource{}, err
		}
		return *src, nil
	}
	return ExportRecordSource{
		Owner:                 c3ExchangeOwner,
		ProvenanceScope:       scope,
		ExpectedContentSHA256: ref.ContentSHA256,
		Raw: &ExportRawBundleSource{
			Ref: ref,
			Open: func(openCtx context.Context) (io.ReadCloser, error) {
				body, meta, _, err := rxBot.NewClient().OpenNonV2ClaimEvidenceArtifact(openCtx, ref.ID, rxBot.ClaimEvidenceContentQuery{})
				if err != nil {
					return nil, err
				}
				if err := checkClaimEvidenceHeaders(ref, meta); err != nil {
					_ = body.Close()
					return nil, err
				}
				return body, nil
			},
		},
	}, nil
}

func buildExportRecordSource(
	ctx context.Context,
	svc *Service,
	rec c3LoadedRecord,
	scope string,
) (ExportRecordSource, error) {
	if rec.Spec.RecordKind == "legacy_uncollected" {
		legacy := rec.Legacy
		if legacy == nil {
			legacy = &citation.LegacyUncollectedEnvelope{
				Status:         citation.C3StatusUnverified,
				Reason:         citation.C3ReasonLegacyNotCollected,
				AnswerIdentity: rec.AnswerID,
			}
		}
		return ExportRecordSource{
			Owner:           c3ExchangeOwner,
			ProvenanceScope: scope,
			Legacy:          legacy,
		}, nil
	}
	if rec.Spec.DeliveryState == citation.C3DeliveryUnavailable {
		return ExportRecordSource{
			Owner:           c3ExchangeOwner,
			ProvenanceScope: scope,
			Unverified: &ExportUnverifiedMeta{
				AnswerIdentity:     rec.AnswerID,
				VerificationStatus: "incomplete",
				IncompleteReason:   rec.Spec.UnavailableReason,
			},
		}, nil
	}
	if rec.Ref == nil {
		return ExportRecordSource{
			Owner:                 c3ExchangeOwner,
			ProvenanceScope:       scope,
			ExpectedContentSHA256: c3SHA256Hex(rec.BundleBytes),
			Bundle:                rec.Bundle,
		}, nil
	}
	if rec.Ref.AnswerIdentity.Kind == "v2" && rec.IsMultiPage {
		return ExportRecordSource{
			Owner:                 c3ExchangeOwner,
			ProvenanceScope:       scope,
			ExpectedContentSHA256: rec.Ref.ContentSHA256,
			Paged:                 buildPagedExportSource(svc, rec, scope),
		}, nil
	}
	return makeRawExportRecordSource(ctx, svc, rec, scope)
}

func verifyRecordGatewayAndParity(ctx context.Context, svc *Service, records []c3LoadedRecord) error {
	for _, rec := range records {
		if rec.Ref == nil {
			continue
		}
		ref := *rec.Ref
		if ref.SizeBytes <= MaxInlineClaimEvidenceBytes {
			resolved, err := svc.ResolveClaimEvidence(ctx, c3ExchangeOwner, ref)
			if err != nil {
				return fmt.Errorf("ResolveClaimEvidence(%s): %w", rec.Spec.SlotID, err)
			}
			gotCanon, err := citation.CanonicalC3(resolved)
			if err != nil || !bytes.Equal(gotCanon, rec.BundleBytes) {
				return fmt.Errorf("ResolveClaimEvidence(%s) bytes mismatch", rec.Spec.SlotID)
			}
		}
		if ref.AnswerIdentity.Kind == "v2" {
			execID := ref.AnswerIdentity.ExecutionID
			meta := rxBot.ExecutionTargetContentMetadataV2{
				ClaimEvidenceSHA256: ref.ContentSHA256,
				ClaimEvidenceViewID: ref.ViewID,
			}
			for _, p := range rec.InventoryPages {
				if _, err := VerifyClaimEvidencePageBytes(execID, rxBot.ClaimEvidenceContentQuery{View: "inventory", Cursor: p.Cursor}, meta, p.Raw); err != nil {
					return fmt.Errorf("VerifyClaimEvidencePageBytes inventory(%s): %w", rec.Spec.SlotID, err)
				}
				if _, err := svc.ReadClaimPage(ctx, c3ExchangeOwner, execID, ref, "", p.Cursor, 0); err != nil {
					return fmt.Errorf("ReadClaimPage inventory(%s): %w", rec.Spec.SlotID, err)
				}
			}
			for cid, ps := range rec.DetailPages {
				for _, p := range ps {
					if _, err := VerifyClaimEvidencePageBytes(execID, rxBot.ClaimEvidenceContentQuery{View: "detail", ClaimID: cid, Cursor: p.Cursor}, meta, p.Raw); err != nil {
						return fmt.Errorf("VerifyClaimEvidencePageBytes detail(%s/%s): %w", rec.Spec.SlotID, cid, err)
					}
					if _, err := svc.ReadClaimPage(ctx, c3ExchangeOwner, execID, ref, cid, p.Cursor, 0); err != nil {
						return fmt.Errorf("ReadClaimPage detail(%s/%s): %w", rec.Spec.SlotID, cid, err)
					}
				}
			}
			if rec.IsMultiPage {
				var pagedBuf bytes.Buffer
				if err := WriteClaimExport(ctx, &pagedBuf, ExportSnapshot{
					BatchID:    "parity-paged-check",
					Owner:      c3ExchangeOwner,
					Authorized: true,
					Records: []ExportRecordSource{{
						Owner:                 c3ExchangeOwner,
						ProvenanceScope:       "stream",
						ExpectedContentSHA256: ref.ContentSHA256,
						Paged:                 buildPagedExportSource(svc, rec, "stream"),
					}},
				}); err != nil {
					return fmt.Errorf("paged export parity(%s): %w", rec.Spec.SlotID, err)
				}
				rawSrc, err := makeRawExportRecordSource(ctx, svc, rec, "stream")
				if err != nil {
					return fmt.Errorf("open raw parity(%s): %w", rec.Spec.SlotID, err)
				}
				var rawBuf bytes.Buffer
				if err := WriteClaimExport(ctx, &rawBuf, ExportSnapshot{
					BatchID:    "parity-paged-check",
					Owner:      c3ExchangeOwner,
					Authorized: true,
					Records:    []ExportRecordSource{rawSrc},
				}); err != nil {
					return fmt.Errorf("raw export parity(%s): %w", rec.Spec.SlotID, err)
				}
				if !bytes.Equal(pagedBuf.Bytes(), rawBuf.Bytes()) {
					return fmt.Errorf("paged vs raw export bytes diverged for %s", rec.Spec.SlotID)
				}
			}
		}
	}
	return nil
}

func runSingleScopeExport(
	ctx context.Context,
	svc *Service,
	batchID string,
	scope string,
	records []c3LoadedRecord,
) ([]byte, []citation.ClaimExportRecord, error) {
	sources := make([]ExportRecordSource, 0, len(records))
	cleanup := func() {
		snap := ExportSnapshot{Records: sources}
		_ = snap.Close()
	}
	for _, rec := range records {
		src, err := buildExportRecordSource(ctx, svc, rec, scope)
		if err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("build %s export source for %s: %w", scope, rec.Spec.SlotID, err)
		}
		sources = append(sources, src)
	}
	var buf bytes.Buffer
	if err := WriteClaimExport(ctx, &buf, ExportSnapshot{
		BatchID:    batchID,
		Owner:      c3ExchangeOwner,
		Authorized: true,
		Records:    sources,
	}); err != nil {
		return nil, nil, fmt.Errorf("WriteClaimExport(%s): %w", scope, err)
	}
	decoded, err := citation.DecodeClaimExportJSONL(buf.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf("DecodeClaimExportJSONL(%s): %w", scope, err)
	}
	if len(decoded) != len(records) {
		return nil, nil, fmt.Errorf("%s export record count %d != %d", scope, len(decoded), len(records))
	}
	return buf.Bytes(), decoded, nil
}

func validateCombinedExportJSONL(raw []byte, streamBatchID, historyBatchID string, wantCount int) error {
	if bytes.Contains(raw, []byte(`\u003c`)) || bytes.Contains(raw, []byte(`\u003e`)) || bytes.Contains(raw, []byte(`\u0026`)) {
		return errors.New("combined export contains forbidden HTML escapes")
	}
	trimmed := bytes.TrimSuffix(raw, []byte("\n"))
	if len(trimmed) == 0 {
		return errors.New("combined export is empty")
	}
	lines := bytes.Split(trimmed, []byte("\n"))
	var streamLines [][]byte
	var historyLines [][]byte
	sawHistory := false
	for i, line := range lines {
		if len(line) == 0 {
			return fmt.Errorf("blank line at combined export line %d", i+1)
		}
		parsed, err := citation.DecodeStrictC3JSON(line, "export_line")
		if err != nil {
			return fmt.Errorf("combined line %d invalid C3 JSON: %w", i+1, err)
		}
		obj, ok := parsed.(map[string]any)
		if !ok {
			return fmt.Errorf("combined line %d must be object", i+1)
		}
		batchID, _ := obj["batch_id"].(string)
		switch batchID {
		case streamBatchID:
			if sawHistory {
				return errors.New("stream batch lines interleaved after history batch lines")
			}
			streamLines = append(streamLines, line)
		case historyBatchID:
			sawHistory = true
			historyLines = append(historyLines, line)
		default:
			return fmt.Errorf("unexpected batch_id %q at combined line %d", batchID, i+1)
		}
	}
	streamRecs, err := citation.DecodeClaimExportJSONL(bytes.Join(streamLines, []byte("\n")))
	if err != nil || len(streamRecs) != wantCount {
		return fmt.Errorf("combined stream batch invalid: count=%d want=%d err=%v", len(streamRecs), wantCount, err)
	}
	historyRecs, err := citation.DecodeClaimExportJSONL(bytes.Join(historyLines, []byte("\n")))
	if err != nil || len(historyRecs) != wantCount {
		return fmt.Errorf("combined history batch invalid: count=%d want=%d err=%v", len(historyRecs), wantCount, err)
	}
	for i := 0; i < wantCount; i++ {
		if streamRecs[i].Header.ProvenanceScope != "stream" || historyRecs[i].Header.ProvenanceScope != "history" {
			return fmt.Errorf("record %d provenance scope mismatch", i+1)
		}
		if streamRecs[i].BundleState != historyRecs[i].BundleState ||
			!reflect.DeepEqual(streamRecs[i].Header.ContentSHA256, historyRecs[i].Header.ContentSHA256) ||
			!reflect.DeepEqual(streamRecs[i].Claims, historyRecs[i].Claims) ||
			!reflect.DeepEqual(streamRecs[i].Evidence, historyRecs[i].Evidence) {
			return fmt.Errorf("record %d stream vs history payload diverged", i+1)
		}
	}
	return nil
}

func verifyS20OutOfOrder(t *testing.T, botDir string, s20 c3BotS20OutOfOrderEvents) error {
	t.Helper()
	if s20.ExecutionID == "" || s20.MessageID == "" || len(s20.ArrivalEventRelpaths) < 2 {
		return errors.New("s20_out_of_order_events is incomplete")
	}
	arrivalEvents := make([]rxBot.ExecutionEventV2, 0, len(s20.ArrivalEventRelpaths))
	var activeRef *citation.EvidenceRef
	var archivedRef *citation.EvidenceRef
	var activeText string
	var activeEventID string
	for i, rel := range s20.ArrivalEventRelpaths {
		_, ev, state, err := loadAndVerifyV2Event(botDir, rel)
		if err != nil {
			return fmt.Errorf("s20 arrival[%d] (%s): %w", i, rel, err)
		}
		if ev.ExecutionID != s20.ExecutionID {
			return fmt.Errorf("s20 arrival[%d] execution_id %q != %q", i, ev.ExecutionID, s20.ExecutionID)
		}
		msgID, _ := ev.PublicPayload["message_id"].(string)
		if msgID != s20.MessageID {
			return fmt.Errorf("s20 arrival[%d] message_id %q != %q", i, msgID, s20.MessageID)
		}
		rev, ok := payloadInt64(ev.PublicPayload, "output_revision")
		if !ok {
			return fmt.Errorf("s20 arrival[%d] missing output_revision", i)
		}
		ev.Seq = int64(i + 1)
		arrivalEvents = append(arrivalEvents, ev)
		if rev == s20.ActiveRevision {
			activeRef = state.Ref
			activeText, _ = ev.PublicPayload["text"].(string)
			activeEventID = ev.EventID
		} else if rev == s20.ArchivedRevision {
			archivedRef = state.Ref
		}
	}
	if activeRef == nil || archivedRef == nil {
		return errors.New("s20 arrival events missing active or archived reference")
	}
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	gdb := model.DB(ctx)
	admitted, err := NewService().admitExecutionCommand(
		ctx, c3ExchangeOwner,
		QueryInput{Query: "s20-exchange?", Mode: "expert", Tool: "ReviewAgent", ClientTurnID: s20.ExecutionID},
		v1SubmissionTarget{dialogueID: "dlg-s20-exch", mode: "expert", operation: "append"},
		AgentPermissionResolution{AllowedTools: []string{"ReviewAgent"}}, false, "review",
	)
	if err != nil {
		return fmt.Errorf("admit s20: %w", err)
	}
	if err := gdb.Model(&model.ConversationMessageV2{}).
		Where("message_id = ?", admitted.assistantMessageID).
		Updates(map[string]any{"message_id": s20.MessageID, "source_message_id": s20.MessageID}).Error; err != nil {
		return err
	}
	if err := gdb.Model(&model.QuestionAgentExecutionAdmission{}).
		Where("user_name = ? AND execution_id = ?", c3ExchangeOwner, s20.ExecutionID).
		Update("assistant_message_id", s20.MessageID).Error; err != nil {
		return err
	}
	fakeRT := &fakeExecutionRuntimeV2{
		admission: &rxBot.ExecutionAdmissionResponseV2{
			SchemaVersion: 2, ExecutionID: s20.ExecutionID, RunID: "run-s20-exch",
			AgentSlug: "review", Status: "queued", SupervisorRevision: 1,
		},
		page: &rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: s20.ExecutionID,
			NextAfterSeq: int64(len(arrivalEvents)), Items: arrivalEvents,
		},
		snapshot: &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: s20.ExecutionID, RunID: "run-s20-exch",
			AgentSlug: "review", Status: "succeeded", LatestSeq: int64(len(arrivalEvents)),
			OutputRevision: s20.ActiveRevision, OutputOffset: int64(len([]rune(activeText))),
			TrackingHealth: "healthy",
			Terminal:       &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: activeEventID, ResultRevision: s20.ActiveRevision},
		},
	}
	workerSvc := &Service{runtimeClient: fakeRT}
	if stats, err := workerSvc.DispatchExecutionOutboxOnce(ctx, "w-s20-exch"); err != nil || stats.Acknowledged != 1 {
		return fmt.Errorf("s20 dispatch stats=%#v err=%v", stats, err)
	}
	if stats, err := workerSvc.ProjectExecutionsOnce(ctx); err != nil || stats.Projected != 1 {
		return fmt.Errorf("s20 project stats=%#v err=%v", stats, err)
	}
	history, err := workerSvc.ConversationHistoryV2(ctx, c3ExchangeOwner, "dlg-s20-exch")
	if err != nil {
		return fmt.Errorf("s20 ConversationHistoryV2: %w", err)
	}
	active, ok := history.ClaimEvidenceV2[s20.MessageID]
	if !ok || active.OutputRevision != s20.ActiveRevision || active.ClaimEvidenceRef == nil || active.ClaimEvidenceRef.VerificationID != activeRef.VerificationID {
		return fmt.Errorf("s20 active revision wrong: got=%#v want_rev=%d want_ver=%s", active, s20.ActiveRevision, activeRef.VerificationID)
	}
	if len(history.Executions) != 1 || len(history.Executions[0].Events) != len(arrivalEvents) {
		return fmt.Errorf("s20 late valid rev 1 was not archived cleanly: %#v", history.Executions)
	}
	var persisted model.ConversationMessageV2
	if err := gdb.Where("message_id = ?", s20.MessageID).Take(&persisted).Error; err != nil {
		return err
	}
	if !strings.Contains(persisted.ClaimEvidenceJSON, activeRef.VerificationID) || strings.Contains(persisted.ClaimEvidenceJSON, archivedRef.VerificationID) {
		return fmt.Errorf("s20 persisted ClaimEvidenceJSON wrong revision: %s", persisted.ClaimEvidenceJSON)
	}
	return nil
}

func resignEvidencePageRaw(raw []byte, mutate func(obj map[string]any) error) ([]byte, error) {
	parsed, err := citation.DecodeStrictC3JSON(raw, "page")
	if err != nil {
		return nil, err
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, errors.New("page is not an object")
	}
	if err := mutate(obj); err != nil {
		return nil, err
	}
	delete(obj, "page_sha256")
	unsigned, err := citation.CanonicalC3(obj)
	if err != nil {
		return nil, err
	}
	obj["page_sha256"] = c3SHA256Hex(unsigned)
	return citation.CanonicalC3(obj)
}

func verifyLastPageSwapRejected(ctx context.Context, svc *Service, state *c3ExchangeServerState, records []c3LoadedRecord) error {
	var target *c3LoadedRecord
	targetView := ""
	targetClaim := ""
	for i := range records {
		r := &records[i]
		if r.Ref == nil || r.Ref.AnswerIdentity.Kind != "v2" {
			continue
		}
		for cid, ps := range r.DetailPages {
			if len(ps) >= 2 {
				target, targetView, targetClaim = r, "detail", cid
				break
			}
		}
		if target != nil {
			break
		}
		if len(r.InventoryPages) >= 2 {
			target, targetView = r, "inventory"
			break
		}
	}
	if target == nil {
		return errors.New("no multi-page V2 record found for last-page replacement negative")
	}
	var lastPage c3LoadedPage
	if targetView == "detail" {
		ps := target.DetailPages[targetClaim]
		lastPage = ps[len(ps)-1]
	} else {
		lastPage = target.InventoryPages[len(target.InventoryPages)-1]
	}
	// Re-sign the swapped last page so it passes single-page page_sha256 checks
	// and forces the full-bundle digest verification inside WriteClaimExport to catch it.
	tampered, err := resignEvidencePageRaw(lastPage.Raw, func(obj map[string]any) error {
		items, ok := obj["items"].([]any)
		if !ok || len(items) == 0 {
			return errors.New("last page has no items to tamper")
		}
		lastItem, ok := items[len(items)-1].(map[string]any)
		if !ok {
			return errors.New("last page item is not object")
		}
		if targetView == "detail" && lastItem["relation"] != "unsupported" {
			lastItem["snippet"] = "TAMPERED_LAST_PAGE_SNIPPET"
		} else {
			lastItem["text"] = "TAMPERED_LAST_PAGE_CLAIM_TEXT"
		}
		return nil
	})
	if err != nil {
		return err
	}
	ovKey := pageOverrideKey(target.Ref.AnswerIdentity.ExecutionID, target.Ref.ID, targetView, targetClaim, lastPage.Cursor)
	state.mu.Lock()
	state.pageOverride[ovKey] = tampered
	state.mu.Unlock()
	defer func() {
		state.mu.Lock()
		delete(state.pageOverride, ovKey)
		state.mu.Unlock()
	}()
	var buf bytes.Buffer
	exportErr := WriteClaimExport(ctx, &buf, ExportSnapshot{
		BatchID:    "neg-last-page-swap",
		Owner:      c3ExchangeOwner,
		Authorized: true,
		Records: []ExportRecordSource{{
			Owner:                 c3ExchangeOwner,
			ProvenanceScope:       "stream",
			ExpectedContentSHA256: target.Ref.ContentSHA256,
			Paged:                 buildPagedExportSource(svc, *target, "stream"),
		}},
	})
	if !errors.Is(exportErr, ErrClaimEvidenceIntegrity) {
		return fmt.Errorf("WriteClaimExport swapped last page err=%v, want ErrClaimEvidenceIntegrity", exportErr)
	}
	if strings.Contains(buf.String(), `"line_type":"end"`) {
		return errors.New("swapped last-page abort emitted a closing end line")
	}
	if _, decErr := citation.DecodeClaimExportJSONL(buf.Bytes()); decErr == nil {
		return errors.New("truncated export after swapped last page passed DecodeClaimExportJSONL")
	}
	return nil
}

func verifyCrossRevisionSpliceRejected(ctx context.Context, svc *Service, state *c3ExchangeServerState, records []c3LoadedRecord, s20 c3BotS20OutOfOrderEvents) error {
	var rev1Rec, rev2Rec *c3LoadedRecord
	for i := range records {
		r := &records[i]
		if r.Ref == nil || r.Ref.AnswerIdentity.Kind != "v2" {
			continue
		}
		if r.Ref.AnswerIdentity.ExecutionID == s20.ExecutionID && r.Ref.AnswerIdentity.MessageID == s20.MessageID && r.Ref.AnswerIdentity.OutputRevision != nil {
			switch *r.Ref.AnswerIdentity.OutputRevision {
			case s20.ArchivedRevision:
				rev1Rec = r
			case s20.ActiveRevision:
				rev2Rec = r
			}
		}
	}
	if rev1Rec == nil || rev2Rec == nil {
		return errors.New("missing S20 rev1/rev2 records for cross-revision splice negative")
	}
	key := v2ArtifactKey(rev2Rec.Ref.AnswerIdentity.ExecutionID, rev2Rec.Ref.ID)
	state.mu.Lock()
	state.bundleOverride[key] = rev1Rec.BundleBytes
	state.mu.Unlock()
	defer func() {
		state.mu.Lock()
		delete(state.bundleOverride, key)
		state.mu.Unlock()
	}()
	if _, err := svc.ResolveClaimEvidence(ctx, c3ExchangeOwner, *rev2Rec.Ref); !errors.Is(err, ErrClaimEvidenceIntegrity) {
		return fmt.Errorf("ResolveClaimEvidence cross-revision splice err=%v, want ErrClaimEvidenceIntegrity", err)
	}
	rawSrc, err := makeRawExportRecordSource(ctx, svc, *rev2Rec, "stream")
	if err != nil {
		if !errors.Is(err, ErrClaimEvidenceIntegrity) {
			return fmt.Errorf("makeRawExportRecordSource cross-revision splice err=%v, want ErrClaimEvidenceIntegrity", err)
		}
	} else {
		var buf bytes.Buffer
		expErr := WriteClaimExport(ctx, &buf, ExportSnapshot{
			BatchID:    "neg-cross-rev-splice",
			Owner:      c3ExchangeOwner,
			Authorized: true,
			Records:    []ExportRecordSource{rawSrc},
		})
		if !errors.Is(expErr, ErrClaimEvidenceIntegrity) {
			return fmt.Errorf("WriteClaimExport cross-revision splice err=%v, want ErrClaimEvidenceIntegrity", expErr)
		}
		if strings.Contains(buf.String(), `"line_type":"end"`) {
			return errors.New("cross-revision splice emitted a closing end line")
		}
	}
	if len(rev1Rec.BundleBytes) == len(rev2Rec.BundleBytes) {
		unequal := append(append([]byte(nil), rev1Rec.BundleBytes...), ' ')
		state.mu.Lock()
		state.bundleOverride[key] = unequal
		state.mu.Unlock()
		if _, err := makeRawExportRecordSource(ctx, svc, *rev2Rec, "stream"); !errors.Is(err, ErrClaimEvidenceIntegrity) {
			return fmt.Errorf("makeRawExportRecordSource unequal-length cross-revision splice err=%v, want ErrClaimEvidenceIntegrity", err)
		}
	}
	if len(rev1Rec.InventoryPages) > 0 {
		page, err := VerifyClaimEvidencePageBytes(
			rev2Rec.Ref.AnswerIdentity.ExecutionID,
			rxBot.ClaimEvidenceContentQuery{View: "inventory"},
			rxBot.ExecutionTargetContentMetadataV2{},
			rev1Rec.InventoryPages[0].Raw,
		)
		if err == nil {
			if matchErr := citation.VerifyEvidencePageMatchesRef(*rev2Rec.Ref, page, "inventory", ""); matchErr == nil {
				return errors.New("VerifyEvidencePageMatchesRef accepted rev1 page under rev2 ref")
			}
		}
	}
	return nil
}

func verifyMissingCitationDigestRejected(ctx context.Context, records []c3LoadedRecord) error {
	var target *c3LoadedRecord
	for i := range records {
		r := &records[i]
		if r.Bundle == nil {
			continue
		}
		for _, cl := range r.Bundle.ClaimInventory {
			for _, occ := range cl.Occurrences {
				if len(occ.OriginalCitations) > 0 {
					target = r
					break
				}
			}
			if target != nil {
				break
			}
		}
		if target != nil {
			break
		}
	}
	if target == nil {
		return errors.New("no record with original_citations found for missing-citation negative")
	}
	origSHA := c3SHA256Hex(target.BundleBytes)
	mutated := *target.Bundle
	mutated.ClaimInventory = append([]citation.C3ClaimInventoryItem(nil), target.Bundle.ClaimInventory...)
	dropped := false
	for ci := range mutated.ClaimInventory {
		mutated.ClaimInventory[ci].Occurrences = append([]citation.C3ClaimOccurrence(nil), mutated.ClaimInventory[ci].Occurrences...)
		for oi := range mutated.ClaimInventory[ci].Occurrences {
			if len(mutated.ClaimInventory[ci].Occurrences[oi].OriginalCitations) > 0 {
				mutated.ClaimInventory[ci].Occurrences[oi].OriginalCitations = mutated.ClaimInventory[ci].Occurrences[oi].OriginalCitations[1:]
				dropped = true
				break
			}
		}
		if dropped {
			break
		}
	}
	if !dropped {
		return errors.New("failed to drop original citation in negative test")
	}
	var buf bytes.Buffer
	err := WriteClaimExport(ctx, &buf, ExportSnapshot{
		BatchID:    "neg-missing-citation",
		Owner:      c3ExchangeOwner,
		Authorized: true,
		Records: []ExportRecordSource{{
			Owner:                 c3ExchangeOwner,
			ProvenanceScope:       "history",
			ExpectedContentSHA256: origSHA,
			Bundle:                &mutated,
		}},
	})
	if !errors.Is(err, ErrClaimEvidenceIntegrity) || buf.Len() != 0 {
		return fmt.Errorf("missing citation digest err=%v bytes=%d, want ErrClaimEvidenceIntegrity and 0 bytes", err, buf.Len())
	}
	if target.Ref != nil {
		mutCanon, mErr := citation.CanonicalC3(mutated)
		if mErr != nil {
			return mErr
		}
		if _, vErr := citation.VerifyEvidenceBundleBytes(*target.Ref, mutCanon); vErr == nil {
			return errors.New("VerifyEvidenceBundleBytes accepted bundle with missing original citation")
		}
	}
	return nil
}

func verifyCrossOwnerRejected(ctx context.Context, svc *Service, botURL string, records []c3LoadedRecord) error {
	var v2Target *c3LoadedRecord
	for i := range records {
		if records[i].Ref != nil && records[i].Ref.AnswerIdentity.Kind == "v2" {
			v2Target = &records[i]
			break
		}
	}
	if v2Target == nil {
		return errors.New("no V2 record found for cross-owner negative")
	}
	ref := *v2Target.Ref
	if _, err := svc.ResolveClaimEvidence(ctx, c3ExchangeOtherOwner, ref); !errors.Is(err, ErrExecutionRunOwnership) {
		return fmt.Errorf("cross-owner ResolveClaimEvidence err=%v, want ErrExecutionRunOwnership", err)
	}
	if _, err := svc.ReadClaimPage(ctx, c3ExchangeOtherOwner, ref.AnswerIdentity.ExecutionID, ref, "", "", 10); !errors.Is(err, ErrExecutionRunOwnership) {
		return fmt.Errorf("cross-owner ReadClaimPage err=%v, want ErrExecutionRunOwnership", err)
	}
	var buf bytes.Buffer
	if err := WriteClaimExport(ctx, &buf, ExportSnapshot{
		BatchID:    "neg-cross-owner",
		Owner:      c3ExchangeOtherOwner,
		Authorized: true,
		Records: []ExportRecordSource{{
			Owner:           c3ExchangeOwner,
			ProvenanceScope: "history",
			Bundle:          v2Target.Bundle,
		}},
	}); !errors.Is(err, ErrExecutionRunOwnership) || buf.Len() != 0 {
		return fmt.Errorf("cross-owner WriteClaimExport err=%v bytes=%d, want ErrExecutionRunOwnership and 0 bytes", err, buf.Len())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/v2/executions/%s/targets/artifact/%s/content", botURL, ref.AnswerIdentity.ExecutionID, ref.ID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Service-Token", c3ExchangeServiceToken)
	req.Header.Set("X-Phyto-Owner", c3ExchangeOtherOwner)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		return fmt.Errorf("mock Bot server cross-owner status = %d, want 403", resp.StatusCode)
	}
	return nil
}

func verifyJointModeGuards(t *testing.T) error {
	t.Helper()
	// 1. Missing bot_manifest.json must fail closed (never fall back to static fixtures).
	missingDir := t.TempDir()
	if _, err := loadAndValidateBotManifest(missingDir, ""); err == nil {
		return errors.New("missing bot_manifest.json was unexpectedly accepted")
	}
	// 2. Pre-existing web_manifest.json must refuse cross-batch reuse.
	reuseDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(reuseDir, "bot"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(reuseDir, "web"), 0o755); err != nil {
		return err
	}
	validStub, _ := json.Marshal(map[string]any{
		"schema_version":     2,
		"batch_run_id":       "batch-reuse",
		"g2_def_sha":         "def-sha-test",
		"g2_manifest_sha256": c3ExpectedG2ManifestSHA,
		"records":            []any{map[string]any{"slot_id": "s1"}},
	})
	if err := os.WriteFile(filepath.Join(reuseDir, "bot", "bot_manifest.json"), validStub, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(reuseDir, "web", "web_manifest.json"), []byte("{}"), 0o644); err != nil {
		return err
	}
	if _, err := loadAndValidateBotManifest(reuseDir, ""); err == nil {
		return errors.New("existing web_manifest.json was unexpectedly overwritten")
	}
	// 3. Expected batch_run_id mismatch fails closed.
	freshDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(freshDir, "bot"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(freshDir, "bot", "bot_manifest.json"), validStub, 0o644); err != nil {
		return err
	}
	if _, err := loadAndValidateBotManifest(freshDir, "other-batch-id"); err == nil {
		return errors.New("mismatched expectedRunID was unexpectedly accepted")
	}
	// 4. Mismatched g2_manifest_sha256 fails closed.
	badPackDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(badPackDir, "bot"), 0o755); err != nil {
		return err
	}
	badStub := bytes.Replace(validStub, []byte(c3ExpectedG2ManifestSHA), []byte(strings.Repeat("0", 64)), 1)
	if err := os.WriteFile(filepath.Join(badPackDir, "bot", "bot_manifest.json"), badStub, 0o644); err != nil {
		return err
	}
	if _, err := loadAndValidateBotManifest(badPackDir, ""); err == nil {
		return errors.New("mismatched g2_manifest_sha256 was unexpectedly accepted")
	}
	// 5. Path traversal outside bot/ fails closed.
	if _, err := readBotArtifact(filepath.Join(freshDir, "bot"), "../escape.json"); err == nil {
		return errors.New("path traversal outside bot directory was unexpectedly accepted")
	}
	return nil
}

func writeJSONNoEscapeIndented(path string, value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func runC3WebExchange(t *testing.T, exchangeDir, expectedRunID string) error {
	t.Helper()
	manifest, err := loadAndValidateBotManifest(exchangeDir, expectedRunID)
	if err != nil {
		return err
	}
	botDir := filepath.Join(exchangeDir, "bot")
	records, err := loadAndVerifyBotRecords(botDir, manifest)
	if err != nil {
		return err
	}
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", c3ExchangeServiceToken)
	t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "")
	srv, state := newC3ExchangeBotServer(t, records)
	prevCfg := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{
		BaseURL:        srv.URL,
		UserAPIKey:     c3ExchangeUserAPIKey,
		ProxyEnabled:   true,
		TimeoutSeconds: 10,
	}
	t.Cleanup(func() { rxBot.BotConfig = prevCfg })

	seedExchangeDBForRecords(t, records)
	ctx := context.Background()
	svc := NewService()

	if err := verifyRecordGatewayAndParity(ctx, svc, records); err != nil {
		return err
	}

	streamBatchID := manifest.BatchRunID + "-stream"
	historyBatchID := manifest.BatchRunID + "-history"
	streamBytes, streamRecs, err := runSingleScopeExport(ctx, svc, streamBatchID, "stream", records)
	if err != nil {
		return err
	}
	historyBytes, historyRecs, err := runSingleScopeExport(ctx, svc, historyBatchID, "history", records)
	if err != nil {
		return err
	}
	combined := append(append([]byte(nil), streamBytes...), historyBytes...)
	if err := validateCombinedExportJSONL(combined, streamBatchID, historyBatchID, len(records)); err != nil {
		return err
	}
	exportPath := filepath.Join(exchangeDir, "web", filepath.FromSlash(c3ExchangeExportRelpath))
	if err := os.MkdirAll(filepath.Dir(exportPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(exportPath, combined, 0o644); err != nil {
		return err
	}

	if err := verifyLastPageSwapRejected(ctx, svc, state, records); err != nil {
		return fmt.Errorf("negative last_page_swap_rejected: %w", err)
	}
	if err := verifyCrossRevisionSpliceRejected(ctx, svc, state, records, manifest.S20OutOfOrderEvents); err != nil {
		return fmt.Errorf("negative cross_revision_splice_rejected: %w", err)
	}
	if err := verifyMissingCitationDigestRejected(ctx, records); err != nil {
		return fmt.Errorf("negative missing_citation_digest_rejected: %w", err)
	}
	if err := verifyCrossOwnerRejected(ctx, svc, srv.URL, records); err != nil {
		return fmt.Errorf("negative cross_owner_rejected: %w", err)
	}
	if err := verifyJointModeGuards(t); err != nil {
		return fmt.Errorf("negative joint_missing_artifact_rejected: %w", err)
	}
	if err := verifyS20OutOfOrder(t, botDir, manifest.S20OutOfOrderEvents); err != nil {
		return fmt.Errorf("s20 out-of-order check failed: %w", err)
	}

	webManifest := c3WebManifest{
		SchemaVersion:          c3ExchangeSchemaVersion,
		BatchRunID:             manifest.BatchRunID,
		G2DefSHA:               manifest.G2DefSHA,
		G2ManifestSHA256:       manifest.G2ManifestSHA256,
		ExportJSONLRelpath:     c3ExchangeExportRelpath,
		ExportJSONLSHA256:      c3SHA256Hex(combined),
		ExportedStreamRecords:  len(streamRecs),
		ExportedHistoryRecords: len(historyRecs),
		S20LateRev1Archived:    true,
		NegativeChecks: c3WebNegativeChecks{
			LastPageSwapRejected:          true,
			CrossRevisionSpliceRejected:   true,
			MissingCitationDigestRejected: true,
			CrossOwnerRejected:            true,
			JointMissingArtifactRejected:  true,
		},
	}
	if _, err := writeJSONNoEscapeIndented(filepath.Join(exchangeDir, "web", "web_manifest.json"), webManifest); err != nil {
		return err
	}
	return nil
}

func buildS19BundleFromRecipe(t *testing.T) (citation.EvidenceBundle, []byte, string) {
	t.Helper()
	rawRecipe := readVendoredC3Fixture(t, "s19_size_boundary_recipe.json")
	var recipe struct {
		SchemaVersion        int64                             `json:"schema_version"`
		ExecutionID          string                            `json:"execution_id"`
		MessageID            string                            `json:"message_id"`
		OutputRevision       int64                             `json:"output_revision"`
		VerificationID       string                            `json:"verification_id"`
		RecordKind           string                            `json:"record_kind"`
		ParentVerificationID *string                           `json:"parent_verification_id"`
		ScopeSummary         string                            `json:"scope_summary"`
		InventoryStatus      string                            `json:"inventory_status"`
		VerificationStatus   string                            `json:"verification_status"`
		IncompleteReason     *string                           `json:"incomplete_reason"`
		MaterialSummary      []citation.C3MaterialSummaryEntry `json:"material_summary"`
		AnswerText           string                            `json:"answer_text"`
		ClaimDefaults        struct {
			ClaimID          string                         `json:"claim_id"`
			Text             string                         `json:"text"`
			Qualifiers       []string                       `json:"qualifiers"`
			InTargetScope    bool                           `json:"in_target_scope"`
			ScopeStatus      string                         `json:"scope_status"`
			CheckStatus      string                         `json:"check_status"`
			HasConflict      bool                           `json:"has_conflict"`
			IncompleteReason *string                        `json:"incomplete_reason"`
			ParentBinding    *citation.C3ParentClaimBinding `json:"parent_binding"`
		} `json:"claim_defaults"`
		OccurrenceDefaults struct {
			OccurrenceID      string                             `json:"occurrence_id"`
			Quote             string                             `json:"quote"`
			SectionID         *string                            `json:"section_id"`
			CandidateLocators []citation.C3CandidateLocator      `json:"candidate_locators"`
			OriginalCitations []citation.C3OriginalCitationCheck `json:"original_citations"`
		} `json:"occurrence_defaults"`
		PadChar          string `json:"pad_char"`
		SnippetPadLength int    `json:"snippet_pad_length"`
		RowDefaults      struct {
			Version            string `json:"version"`
			VersionSource      string `json:"version_source"`
			VersionByteLength  *int64 `json:"version_byte_length"`
			VerificationOrigin string `json:"verification_origin"`
			SourceScope        string `json:"source_scope"`
		} `json:"row_defaults"`
		RowGroups []struct {
			Relation           string `json:"relation"`
			Count              int    `json:"count"`
			IndexBase          int    `json:"index_base"`
			IndexWidth         int    `json:"index_width"`
			LocatorIndexOffset int    `json:"locator_index_offset"`
			DocIDTemplate      string `json:"doc_id_template"`
			LocatorTemplate    string `json:"locator_template"`
			SnippetTemplate    string `json:"snippet_template"`
			DocTitleTemplate   string `json:"doc_title_template"`
		} `json:"row_groups"`
	}
	if err := json.Unmarshal(rawRecipe, &recipe); err != nil {
		t.Fatalf("unmarshal s19 recipe: %v", err)
	}
	pad := strings.Repeat(recipe.PadChar, recipe.SnippetPadLength)
	rows := make([]citation.C3ClaimEvidenceRow, 0, 56)
	for _, g := range recipe.RowGroups {
		for i := 0; i < g.Count; i++ {
			idx := fmt.Sprintf("%0*d", g.IndexWidth, g.IndexBase+i)
			locIdx := strconv.Itoa(g.IndexBase + i + g.LocatorIndexOffset)
			docID := strings.ReplaceAll(g.DocIDTemplate, "{index}", idx)
			loc := strings.ReplaceAll(g.LocatorTemplate, "{locator_index}", locIdx)
			snip := strings.ReplaceAll(strings.ReplaceAll(g.SnippetTemplate, "{index}", idx), "{pad}", pad)
			title := strings.ReplaceAll(g.DocTitleTemplate, "{index}", idx)
			ver := recipe.RowDefaults.Version
			vs := recipe.RowDefaults.VersionSource
			origin := recipe.RowDefaults.VerificationOrigin
			occID := recipe.OccurrenceDefaults.OccurrenceID
			rows = append(rows, citation.C3ClaimEvidenceRow{
				ClaimID:            recipe.ClaimDefaults.ClaimID,
				Text:               recipe.ClaimDefaults.Text,
				DocID:              &docID,
				Version:            &ver,
				VersionSource:      &vs,
				VersionByteLength:  recipe.RowDefaults.VersionByteLength,
				Locator:            &loc,
				Relation:           g.Relation,
				Snippet:            &snip,
				DocTitle:           &title,
				VerificationOrigin: &origin,
				Associations:       []citation.C3EvidenceAssociation{{OccurrenceID: &occID, SourceScope: recipe.RowDefaults.SourceScope}},
			})
		}
	}
	rev := recipe.OutputRevision
	ansSHA := c3SHA256Hex([]byte(recipe.AnswerText))
	bundle := citation.EvidenceBundle{
		SchemaVersion: recipe.SchemaVersion,
		AnswerIdentity: citation.C3AnswerIdentity{
			Kind: "v2", ExecutionID: recipe.ExecutionID, MessageID: recipe.MessageID,
			OutputRevision: &rev, AnswerSHA256: ansSHA,
		},
		VerificationID:       recipe.VerificationID,
		RecordKind:           recipe.RecordKind,
		ParentVerificationID: recipe.ParentVerificationID,
		ScopeSummary:         recipe.ScopeSummary,
		InventoryStatus:      recipe.InventoryStatus,
		VerificationStatus:   recipe.VerificationStatus,
		IncompleteReason:     recipe.IncompleteReason,
		ClaimCount:           1,
		RowCount:             int64(len(rows)),
		MaterialSummary:      recipe.MaterialSummary,
		ClaimInventory: []citation.C3ClaimInventoryItem{{
			ClaimID:          recipe.ClaimDefaults.ClaimID,
			Text:             recipe.ClaimDefaults.Text,
			Qualifiers:       recipe.ClaimDefaults.Qualifiers,
			InTargetScope:    recipe.ClaimDefaults.InTargetScope,
			ScopeStatus:      recipe.ClaimDefaults.ScopeStatus,
			CheckStatus:      recipe.ClaimDefaults.CheckStatus,
			HasConflict:      recipe.ClaimDefaults.HasConflict,
			IncompleteReason: recipe.ClaimDefaults.IncompleteReason,
			ParentBinding:    recipe.ClaimDefaults.ParentBinding,
			Occurrences: []citation.C3ClaimOccurrence{{
				OccurrenceID:      recipe.OccurrenceDefaults.OccurrenceID,
				Quote:             recipe.OccurrenceDefaults.Quote,
				Context:           recipe.AnswerText,
				Start:             0,
				End:               int64(len([]rune(recipe.OccurrenceDefaults.Quote))),
				SectionID:         recipe.OccurrenceDefaults.SectionID,
				CandidateLocators: recipe.OccurrenceDefaults.CandidateLocators,
				OriginalCitations: recipe.OccurrenceDefaults.OriginalCitations,
			}},
		}},
		ClaimEvidence: rows,
	}
	canon, err := citation.CanonicalC3(bundle)
	if err != nil {
		t.Fatalf("CanonicalC3(s19): %v", err)
	}
	if len(canon) != 35532 || c3SHA256Hex(canon) != "a9aad9dac3fd5eb5a1da148a8f011be95a9dfb2de4c8ae6ba8ef855264c808f3" {
		t.Fatalf("s19 recipe bundle drifted: size=%d sha=%s", len(canon), c3SHA256Hex(canon))
	}
	return bundle, canon, recipe.AnswerText
}

func writeSignedEvidencePages(
	t *testing.T,
	botDir, prefix string,
	bundle citation.EvidenceBundle,
	ref citation.EvidenceRef,
	invLimit, detailLimit int,
) ([]string, map[string][]string) {
	t.Helper()
	writePage := func(rel string, obj map[string]any) {
		unsigned, err := citation.CanonicalC3(obj)
		if err != nil {
			t.Fatalf("canonicalize page %s: %v", rel, err)
		}
		obj["page_sha256"] = c3SHA256Hex(unsigned)
		raw, err := citation.CanonicalC3(obj)
		if err != nil {
			t.Fatalf("canonicalize signed page %s: %v", rel, err)
		}
		if _, err := citation.DecodeEvidencePage(raw); err != nil {
			t.Fatalf("DecodeEvidencePage(%s): %v", rel, err)
		}
		full := filepath.Join(botDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var invRels []string
	totalInv := len(bundle.ClaimInventory)
	for off := 0; off < totalInv; off += invLimit {
		end := off + invLimit
		if end > totalInv {
			end = totalInv
		}
		var next *string
		if end < totalInv {
			c := fmt.Sprintf("cur-%s-inv-%d", prefix, end)
			next = &c
		}
		rel := fmt.Sprintf("pages/%s_inv_%d.json", prefix, off)
		writePage(rel, map[string]any{
			"schema_version":  2,
			"view":            "inventory",
			"claim_id":        nil,
			"answer_identity": ref.AnswerIdentity,
			"verification_id": ref.VerificationID,
			"content_sha256":  ref.ContentSHA256,
			"view_id":         ref.ViewID,
			"offset":          int64(off),
			"limit":           int64(invLimit),
			"total":           int64(totalInv),
			"items":           bundle.ClaimInventory[off:end],
			"next_cursor":     next,
		})
		invRels = append(invRels, rel)
	}
	rowsByClaim := map[string][]citation.C3ClaimEvidenceRow{}
	for _, row := range bundle.ClaimEvidence {
		rowsByClaim[row.ClaimID] = append(rowsByClaim[row.ClaimID], row)
	}
	detailRels := map[string][]string{}
	for _, cl := range bundle.ClaimInventory {
		rows := rowsByClaim[cl.ClaimID]
		if len(rows) == 0 {
			continue
		}
		var rels []string
		for off := 0; off < len(rows); off += detailLimit {
			end := off + detailLimit
			if end > len(rows) {
				end = len(rows)
			}
			var next *string
			if end < len(rows) {
				c := fmt.Sprintf("cur-%s-%s-%d", prefix, cl.ClaimID, end)
				next = &c
			}
			rel := fmt.Sprintf("pages/%s_det_%s_%d.json", prefix, cl.ClaimID, off)
			writePage(rel, map[string]any{
				"schema_version":  2,
				"view":            "detail",
				"claim_id":        cl.ClaimID,
				"answer_identity": ref.AnswerIdentity,
				"verification_id": ref.VerificationID,
				"content_sha256":  ref.ContentSHA256,
				"view_id":         ref.ViewID,
				"offset":          int64(off),
				"limit":           int64(detailLimit),
				"total":           int64(len(rows)),
				"items":           rows[off:end],
				"next_cursor":     next,
			})
			rels = append(rels, rel)
		}
		detailRels[cl.ClaimID] = rels
	}
	return invRels, detailRels
}

func writeStandaloneV2Event(t *testing.T, botDir, rel, eventID string, seq int64, answer string, ref citation.EvidenceRef) {
	t.Helper()
	rev := *ref.AnswerIdentity.OutputRevision
	payload := messageContentPayload(ref.AnswerIdentity.MessageID, answer, rev, 0, int64(len([]rune(answer))), 0, 1, ref.AnswerIdentity.AnswerSHA256)
	payload["claim_evidence_state"] = citation.C3DeliveryReference
	payload["claim_evidence_ref"] = ref
	ev := map[string]any{
		"schema_version": 2,
		"event_id":       eventID,
		"execution_id":   ref.AnswerIdentity.ExecutionID,
		"seq":            seq,
		"type":           "message.completed",
		"status":         "succeeded",
		"occurred_at":    fmt.Sprintf("2026-12-22T00:00:%02dZ", seq),
		"source":         "message",
		"span_id":        "root",
		"attempt":        1,
		"summary":        map[string]any{"key": "message.completed", "text": "Completed"},
		"public_payload": payload,
	}
	raw, err := citation.CanonicalC3(ev)
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(botDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func buildStandaloneC3BotExchange(t *testing.T, exchangeDir string) {
	t.Helper()
	botDir := filepath.Join(exchangeDir, "bot")
	for _, sub := range []string{"bundles", "events", "pages"} {
		if err := os.MkdirAll(filepath.Join(botDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeBundle := func(rel string, canon []byte) {
		if err := os.WriteFile(filepath.Join(botDir, filepath.FromSlash(rel)), canon, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustRefJSON := func(ref citation.EvidenceRef) json.RawMessage {
		raw, err := citation.CanonicalC3(ref)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	mustIDJSON := func(id citation.C3AnswerIdentity) json.RawMessage {
		raw, err := citation.CanonicalC3(id)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	strPtr := func(s string) *string { return &s }
	i64Ptr := func(v int64) *int64 { return &v }

	s4Bundle, s4Canon, _ := loadC3ExportFixtureBundle(t, "s4_two_claims_same_doc_bundle.json")
	s4Ans := "🌾水稻 OsSYN1 promotes elongation [1]. OsSYN1 peaks at panicle initiation [1]."
	s4Ref, _, _ := buildCanonicalEvidenceRef(t, "art-s4-001", "view-s4-owner", s4Bundle)
	writeBundle("bundles/s4.json", s4Canon)

	emptyBundle, emptyCanon, _ := loadC3ExportFixtureBundle(t, "empty_inventory_bundle.json")
	emptyAns := "Brief conceptual definition with no key claim."
	emptyRef, _, _ := buildCanonicalEvidenceRef(t, "art-empty-001", "view-empty-owner", emptyBundle)
	writeBundle("bundles/empty.json", emptyCanon)
	writeStandaloneV2Event(t, botDir, "events/empty.json", "evt-empty-1", 1, emptyAns, emptyRef)

	s5Bundle, s5Canon, _ := loadC3ExportFixtureBundle(t, "s5_contradict_and_unsupported_bundle.json")
	s5Ans := "OsSYN1 boosts stem length [1]. OsSYN1 inhibits root growth. OsSYN1 binds OsSYN9 directly. OsSYN1 doubles yield [2]. OsSYN1 maps to locus LOC1. Background note on rice."
	s5Ref, _, _ := buildCanonicalEvidenceRef(t, "art-s5-001", "view-s5-owner", s5Bundle)
	writeBundle("bundles/s5.json", s5Canon)
	writeStandaloneV2Event(t, botDir, "events/s5.json", "evt-s5-1", 1, s5Ans, s5Ref)
	s5InvRels, s5DetRels := writeSignedEvidencePages(t, botDir, "s5", s5Bundle, s5Ref, 2, 1)

	s19Bundle, s19Canon, s19Ans := buildS19BundleFromRecipe(t)
	s19Ref, _, _ := buildCanonicalEvidenceRef(t, "art-s19-001", "view-s19-owner", s19Bundle)
	writeBundle("bundles/s19.json", s19Canon)
	writeStandaloneV2Event(t, botDir, "events/s19.json", "evt-s19-1", 1, s19Ans, s19Ref)
	s19InvRels, s19DetRels := writeSignedEvidencePages(t, botDir, "s19", s19Bundle, s19Ref, 1, 20)

	s20R1Bundle, s20R1Canon, _ := loadC3ExportFixtureBundle(t, "s20_cross_revision_bundle_rev1.json")
	s20R1Ans := "Draft revision 1 summary."
	s20R1Ref, _, _ := buildCanonicalEvidenceRef(t, "art-s20-r1", "view-s20-r1", s20R1Bundle)
	writeBundle("bundles/s20_r1.json", s20R1Canon)
	writeStandaloneV2Event(t, botDir, "events/s20_r1.json", "evt-s20-r1", 2, s20R1Ans, s20R1Ref)

	s20R2Bundle, s20R2Canon, _ := loadC3ExportFixtureBundle(t, "s20_cross_revision_bundle_rev2.json")
	s20R2Ans := "Revised revision 2 summary."
	s20R2Ref, _, _ := buildCanonicalEvidenceRef(t, "art-s20-r2", "view-s20-r2", s20R2Bundle)
	writeBundle("bundles/s20_r2.json", s20R2Canon)
	writeStandaloneV2Event(t, botDir, "events/s20_r2.json", "evt-s20-r2", 1, s20R2Ans, s20R2Ref)

	s6Raw := readVendoredC3Fixture(t, "s6_legacy_uncollected.json")
	s6Env, err := citation.DecodeLegacyUncollectedEnvelope(s6Raw)
	if err != nil {
		t.Fatal(err)
	}
	s6BotBundle, err := citation.CanonicalC3(map[string]any{
		"schema_version":        int64(2),
		"status":                s6Env.Status,
		"reason":                s6Env.Reason,
		"source_schema_version": s6Env.SourceSchemaVersion,
		"answer_identity":       s6Env.AnswerIdentity,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeBundle("bundles/s6_legacy.json", s6BotBundle)

	a07Rev2 := int64(2)
	a07ParentVer := "ver-a07-draft-r1"
	a07Bundle := s20R2Bundle
	a07Bundle.AnswerIdentity = citation.C3AnswerIdentity{
		Kind: "v2", ExecutionID: "exec-a07-001", MessageID: "msg-a07-001",
		OutputRevision: &a07Rev2, AnswerSHA256: s20R2Bundle.AnswerIdentity.AnswerSHA256,
	}
	a07Bundle.VerificationID = "ver-a07-final-r2"
	a07Bundle.RecordKind = "recheck"
	a07Bundle.ParentVerificationID = &a07ParentVer
	a07Bundle.ScopeSummary = "Final review revision rebound as primary recheck slot."
	a07Ref, a07Canon, _ := buildCanonicalEvidenceRef(t, "art-a07-final-r2", "view-a07-final-r2", a07Bundle)
	writeBundle("bundles/a07_final_r2.json", a07Canon)
	writeStandaloneV2Event(t, botDir, "events/a07_final_r2.json", "evt-a07-r2", 1, s20R2Ans, a07Ref)

	manifest := c3BotManifest{
		SchemaVersion:     c3ExchangeSchemaVersion,
		BatchRunID:        "standalone-c3-web-001",
		G2DefSHA:          "standalone-vendored-g2",
		G2ManifestSHA256:  c3ExpectedG2ManifestSHA,
		ScenariosVerified: []string{"S4", "S5", "S6", "S19", "S20"},
		Records: []c3BotRecord{
			{
				SlotID: "slot-s4", QuestionID: "q-s4", Condition: "c3", ReplicateID: "r1",
				RecordKind: "initial", ExpectedState: "present", IsPrimarySlot: true,
				AnswerText: s4Ans, AnswerIdentity: mustIDJSON(s4Bundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(s4Ref),
				BundleRelpath: strPtr("bundles/s4.json"), BundleSHA256: strPtr(c3SHA256Hex(s4Canon)),
				BundleSizeBytes: i64Ptr(int64(len(s4Canon))), ScopeSummary: strPtr(s4Bundle.ScopeSummary),
			},
			{
				SlotID: "slot-empty", QuestionID: "q-empty", Condition: "c3", ReplicateID: "r1",
				RecordKind: "initial", ExpectedState: "empty", IsPrimarySlot: true,
				PrimaryOutputRevision: emptyBundle.AnswerIdentity.OutputRevision,
				AnswerText:            emptyAns, AnswerIdentity: mustIDJSON(emptyBundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(emptyRef),
				V2EventRelpath: strPtr("events/empty.json"),
				BundleRelpath:  strPtr("bundles/empty.json"), BundleSHA256: strPtr(c3SHA256Hex(emptyCanon)),
				BundleSizeBytes: i64Ptr(int64(len(emptyCanon))), ScopeSummary: strPtr(emptyBundle.ScopeSummary),
			},
			{
				SlotID: "slot-s5", QuestionID: "q-s5", Condition: "c3", ReplicateID: "r1",
				RecordKind: "initial", ExpectedState: "present", IsPrimarySlot: true,
				PrimaryOutputRevision: s5Bundle.AnswerIdentity.OutputRevision,
				AnswerText:            s5Ans, AnswerIdentity: mustIDJSON(s5Bundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(s5Ref),
				V2EventRelpath: strPtr("events/s5.json"),
				BundleRelpath:  strPtr("bundles/s5.json"), BundleSHA256: strPtr(c3SHA256Hex(s5Canon)),
				BundleSizeBytes: i64Ptr(int64(len(s5Canon))), ScopeSummary: strPtr(s5Bundle.ScopeSummary),
				InventoryPageRelpaths: s5InvRels, DetailPagesByClaim: s5DetRels,
			},
			{
				SlotID: "slot-s6", QuestionID: "q-s6", Condition: "legacy", ReplicateID: "r1",
				RecordKind: "legacy_uncollected", ExpectedState: "unverified", IsPrimarySlot: true,
				PrimaryOutputRevision: s6Env.AnswerIdentity.OutputRevision,
				AnswerIdentity:        mustIDJSON(s6Env.AnswerIdentity),
				DeliveryState:         "unverified", UnavailableReason: strPtr("legacy_not_collected"),
				BundleRelpath:   strPtr("bundles/s6_legacy.json"),
				BundleSHA256:    strPtr(c3SHA256Hex(s6BotBundle)),
				BundleSizeBytes: i64Ptr(int64(len(s6BotBundle))),
			},
			{
				SlotID: "slot-a07-review-final-rev2", QuestionID: "q-a07", Condition: "c3", ReplicateID: "r1",
				RecordKind: "recheck", ExpectedState: "empty", IsPrimarySlot: true,
				PrimaryOutputRevision: i64Ptr(2),
				ReboundFrom:           json.RawMessage(`["slot-a07-review-draft-rev1"]`),
				AnswerText:            s20R2Ans, AnswerIdentity: mustIDJSON(a07Bundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(a07Ref),
				V2EventRelpath: strPtr("events/a07_final_r2.json"),
				BundleRelpath:  strPtr("bundles/a07_final_r2.json"), BundleSHA256: strPtr(c3SHA256Hex(a07Canon)),
				BundleSizeBytes: i64Ptr(int64(len(a07Canon))), ScopeSummary: strPtr(a07Bundle.ScopeSummary),
			},
			{
				SlotID: "slot-s19", QuestionID: "q-s19", Condition: "c3", ReplicateID: "r1",
				RecordKind: "initial", ExpectedState: "present", IsPrimarySlot: true,
				PrimaryOutputRevision: s19Bundle.AnswerIdentity.OutputRevision,
				AnswerText:            s19Ans, AnswerIdentity: mustIDJSON(s19Bundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(s19Ref),
				V2EventRelpath: strPtr("events/s19.json"),
				BundleRelpath:  strPtr("bundles/s19.json"), BundleSHA256: strPtr(c3SHA256Hex(s19Canon)),
				BundleSizeBytes: i64Ptr(int64(len(s19Canon))), ScopeSummary: strPtr(s19Bundle.ScopeSummary),
				InventoryPageRelpaths: s19InvRels, DetailPagesByClaim: s19DetRels,
			},
			{
				SlotID: "slot-s20-r2", QuestionID: "q-s20", Condition: "c3", ReplicateID: "r1",
				RecordKind: "initial", ExpectedState: "empty", IsPrimarySlot: true,
				PrimaryOutputRevision: s20R2Bundle.AnswerIdentity.OutputRevision,
				AnswerText:            s20R2Ans, AnswerIdentity: mustIDJSON(s20R2Bundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(s20R2Ref),
				V2EventRelpath: strPtr("events/s20_r2.json"),
				BundleRelpath:  strPtr("bundles/s20_r2.json"), BundleSHA256: strPtr(c3SHA256Hex(s20R2Canon)),
				BundleSizeBytes: i64Ptr(int64(len(s20R2Canon))), ScopeSummary: strPtr(s20R2Bundle.ScopeSummary),
			},
			{
				SlotID: "slot-s20-r1", QuestionID: "q-s20", Condition: "c3", ReplicateID: "r1",
				RecordKind: "initial", ExpectedState: "empty", IsPrimarySlot: false,
				PrimaryOutputRevision: s20R1Bundle.AnswerIdentity.OutputRevision,
				AnswerText:            s20R1Ans, AnswerIdentity: mustIDJSON(s20R1Bundle.AnswerIdentity),
				DeliveryState: "reference", EvidenceRef: mustRefJSON(s20R1Ref),
				V2EventRelpath: strPtr("events/s20_r1.json"),
				BundleRelpath:  strPtr("bundles/s20_r1.json"), BundleSHA256: strPtr(c3SHA256Hex(s20R1Canon)),
				BundleSizeBytes: i64Ptr(int64(len(s20R1Canon))), ScopeSummary: strPtr(s20R1Bundle.ScopeSummary),
			},
		},
		AuthorizedContexts: json.RawMessage(`{}`),
		S20OutOfOrderEvents: c3BotS20OutOfOrderEvents{
			ExecutionID:          s20R2Bundle.AnswerIdentity.ExecutionID,
			MessageID:            s20R2Bundle.AnswerIdentity.MessageID,
			ArrivalEventRelpaths: []string{"events/s20_r2.json", "events/s20_r1.json"},
			ActiveRevision:       2,
			ArchivedRevision:     1,
		},
		ExpectedMetrics:  json.RawMessage(`{}`),
		SecurityReceipts: json.RawMessage(`{}`),
	}
	if _, err := writeJSONNoEscapeIndented(filepath.Join(botDir, "bot_manifest.json"), manifest); err != nil {
		t.Fatal(err)
	}
}

func TestC3Exchange(t *testing.T) {
	exchangeDir := strings.TrimSpace(os.Getenv("C3_EXCHANGE_DIR"))
	expectedRunID := strings.TrimSpace(os.Getenv("C3_EXCHANGE_RUN_ID"))
	if exchangeDir == "" {
		exchangeDir = t.TempDir()
		buildStandaloneC3BotExchange(t, exchangeDir)
	}
	if err := runC3WebExchange(t, exchangeDir, expectedRunID); err != nil {
		t.Fatalf("C3 Web exchange failed: %v", err)
	}
	rawWebManifest, err := os.ReadFile(filepath.Join(exchangeDir, "web", "web_manifest.json"))
	if err != nil {
		t.Fatalf("read web_manifest.json: %v", err)
	}
	var wm c3WebManifest
	if err := json.Unmarshal(rawWebManifest, &wm); err != nil {
		t.Fatalf("unmarshal web_manifest.json: %v", err)
	}
	if wm.SchemaVersion != c3ExchangeSchemaVersion ||
		wm.G2ManifestSHA256 != c3ExpectedG2ManifestSHA ||
		!wm.S20LateRev1Archived ||
		wm.ExportedStreamRecords == 0 ||
		wm.ExportedStreamRecords != wm.ExportedHistoryRecords ||
		!wm.NegativeChecks.LastPageSwapRejected ||
		!wm.NegativeChecks.CrossRevisionSpliceRejected ||
		!wm.NegativeChecks.MissingCitationDigestRejected ||
		!wm.NegativeChecks.CrossOwnerRejected ||
		!wm.NegativeChecks.JointMissingArtifactRejected {
		t.Fatalf("unexpected web_manifest.json: %+v", wm)
	}
	exportBytes, err := os.ReadFile(filepath.Join(exchangeDir, "web", filepath.FromSlash(wm.ExportJSONLRelpath)))
	if err != nil {
		t.Fatalf("read combined export: %v", err)
	}
	if gotSHA := c3SHA256Hex(exportBytes); gotSHA != wm.ExportJSONLSHA256 {
		t.Fatalf("export_jsonl_sha256 mismatch: got %s want %s", gotSHA, wm.ExportJSONLSHA256)
	}
}
