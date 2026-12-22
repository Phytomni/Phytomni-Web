package api_service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"phytomni-server/common/citation"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"

	"gorm.io/gorm"
)

const (
	claimExportSchemaVersion int64 = 2
	claimExportMaxPages            = 10000
	claimExportMaxPrealloc   int64 = 1024
)

func cappedSliceHint(count int64) int {
	if count <= 0 {
		return 0
	}
	if count > claimExportMaxPrealloc {
		return int(claimExportMaxPrealloc)
	}
	return int(count)
}

var (
	// ErrClaimExportDisallowedField signals an unauthorized or unknown extra
	// field was supplied to the controlled C3 v2 JSONL exporter.
	ErrClaimExportDisallowedField = errors.New("claim export contains disallowed field")
	claimExportIDPattern          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
)

// ExportBundleMeta carries the fixed authorized bundle metadata used when
// streaming a large claim-evidence/v2 record across inventory and detail pages.
type ExportBundleMeta struct {
	AnswerIdentity       citation.C3AnswerIdentity
	VerificationID       string
	RecordKind           string
	ParentVerificationID *string
	ScopeSummary         string
	InventoryStatus      string
	VerificationStatus   string
	IncompleteReason     *string
	ClaimCount           int64
	RowCount             int64
	MaterialSummary      []citation.C3MaterialSummaryEntry
	ContentSHA256        string
}

// ExportClaimPage is one authorized inventory page tagged with its provenance.
type ExportClaimPage struct {
	ProvenanceScope string
	VerificationID  string
	ContentSHA256   string
	Items           []citation.C3ClaimInventoryItem
	NextCursor      string
}

// ExportEvidencePage is one authorized detail page tagged with its provenance.
type ExportEvidencePage struct {
	ProvenanceScope string
	VerificationID  string
	ContentSHA256   string
	Items           []citation.C3ClaimEvidenceRow
	NextCursor      string
}

// ExportPagedBundleSource streams claims and evidence rows chunk-by-chunk from
// one single provenance source without buffering an entire export in advance.
//
// Ordering contract: NextClaimPage must yield claim_inventory in exact canonical
// bundle order, and NextEvidencePage must yield claim_evidence rows in exact
// canonical bundle order grouped by claimOrder so rebuilt canonical bytes match
// Meta.ContentSHA256. Bundles whose claim_evidence array interleaves rows across
// claims should stream via ExportRawBundleSource instead.
type ExportPagedBundleSource struct {
	Meta             ExportBundleMeta
	NextClaimPage    func(ctx context.Context, cursor string) (ExportClaimPage, error)
	NextEvidencePage func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error)
}

// ExportRawBundleSource streams one canonical claim-evidence/v2 bundle artifact
// lazily without imposing the 1 MiB inline resolution cap. Exactly one of Stream
// (pre-opened and header-verified by BuildClaimExportSnapshot) or Open must be
// non-nil; WriteClaimExport always closes the underlying reader.
type ExportRawBundleSource struct {
	Ref    citation.EvidenceRef
	Stream io.ReadCloser
	Open   func(ctx context.Context) (io.ReadCloser, error)
}

// ExportUnverifiedMeta describes an explicit non-collected or unavailable record
// exported as bundle_state="unverified" without fabricating an empty bundle.
type ExportUnverifiedMeta struct {
	AnswerIdentity     citation.C3AnswerIdentity
	VerificationStatus string
	IncompleteReason   *string
}

// ExportRecordSource holds exactly one authorized source for a single JSONL
// export record. Distinct provenance sources are never spliced together.
type ExportRecordSource struct {
	Owner                 string
	ProvenanceScope       string
	ExpectedContentSHA256 string
	Bundle                *citation.EvidenceBundle
	Paged                 *ExportPagedBundleSource
	Raw                   *ExportRawBundleSource
	Legacy                *citation.LegacyUncollectedEnvelope
	Unverified            *ExportUnverifiedMeta
	ExtraFields           map[string]any
}

// ExportSnapshot freezes the capture batch, current authorization, and the
// ordered independent stream/history record sources to emit.
type ExportSnapshot struct {
	BatchID    string
	Owner      string
	Authorized bool
	Records    []ExportRecordSource
}

// Close releases any unconsumed pre-opened raw artifact streams held by the snapshot.
func (s *ExportSnapshot) Close() error {
	if s == nil {
		return nil
	}
	var firstErr error
	for i := range s.Records {
		if s.Records[i].Raw != nil && s.Records[i].Raw.Stream != nil {
			if err := s.Records[i].Raw.Stream.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
			s.Records[i].Raw.Stream = nil
		}
	}
	return firstErr
}

// ClaimExportOptions configures owner-scoped snapshot selection for exports.
type ClaimExportOptions struct {
	Scope          string
	OutputRevision *int64
}

func exportSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeCanonicalJSONLine(dst io.Writer, value any) error {
	line, err := citation.CanonicalC3(value)
	if err != nil {
		return err
	}
	if _, err := dst.Write(line); err != nil {
		return err
	}
	_, err = dst.Write([]byte{'\n'})
	return err
}

func isValidExportProvenance(scope string) bool {
	return scope == "stream" || scope == "history"
}

func validateExportBundleSource(src ExportRecordSource) (string, error) {
	canon, err := citation.CanonicalC3(*src.Bundle)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if _, err := citation.DecodeEvidenceBundle(canon); err != nil {
		return "", fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	gotSHA := exportSHA256Hex(canon)
	if src.ExpectedContentSHA256 != "" && src.ExpectedContentSHA256 != gotSHA {
		return "", fmt.Errorf("%w: content_sha256 mismatch", ErrClaimEvidenceIntegrity)
	}
	return gotSHA, nil
}

func validateExportPagedMeta(meta ExportBundleMeta) error {
	if !claimExportIDPattern.MatchString(meta.VerificationID) {
		return fmt.Errorf("%w: invalid verification_id", ErrClaimEvidenceIntegrity)
	}
	if !isLowerHex64(meta.ContentSHA256) {
		return fmt.Errorf("%w: invalid content_sha256", ErrClaimEvidenceIntegrity)
	}
	if strings.TrimSpace(meta.ScopeSummary) == "" {
		return fmt.Errorf("%w: blank scope_summary", ErrClaimEvidenceIntegrity)
	}
	if meta.MaterialSummary == nil {
		return fmt.Errorf("%w: material_summary must be non-nil slice", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimCount < 0 || meta.RowCount < 0 {
		return fmt.Errorf("%w: negative counts", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimCount == 0 && meta.RowCount > 0 {
		return fmt.Errorf("%w: row_count must be zero when claim_count is zero", ErrClaimEvidenceIntegrity)
	}
	if meta.InventoryStatus != "complete" && meta.InventoryStatus != "incomplete" && meta.InventoryStatus != "not_collected" {
		return fmt.Errorf("%w: invalid inventory_status %q", ErrClaimEvidenceIntegrity, meta.InventoryStatus)
	}
	if meta.VerificationStatus != "not_requested" && meta.VerificationStatus != "running" && meta.VerificationStatus != "complete" && meta.VerificationStatus != "incomplete" {
		return fmt.Errorf("%w: invalid verification_status %q", ErrClaimEvidenceIntegrity, meta.VerificationStatus)
	}
	// Always validate answer_identity, lineage, record_kind, parent_verification_id,
	// statuses, and incomplete_reason through the locked G2 header decoder using an
	// empty-state header probe (even when ClaimCount+RowCount > 0).
	probeHeader := map[string]any{
		"schema_version":         claimExportSchemaVersion,
		"batch_id":               "preflight",
		"record_seq":             int64(1),
		"line_seq":               int64(1),
		"provenance_scope":       "stream",
		"bundle_state":           "empty",
		"line_type":              "header",
		"answer_identity":        meta.AnswerIdentity,
		"verification_id":        meta.VerificationID,
		"record_kind":            meta.RecordKind,
		"parent_verification_id": meta.ParentVerificationID,
		"inventory_status":       meta.InventoryStatus,
		"verification_status":    meta.VerificationStatus,
		"incomplete_reason":      meta.IncompleteReason,
		"claim_count":            int64(0),
		"row_count":              int64(0),
		"content_sha256":         meta.ContentSHA256,
	}
	probeEnd := map[string]any{
		"schema_version":   claimExportSchemaVersion,
		"batch_id":         "preflight",
		"record_seq":       int64(1),
		"line_seq":         int64(2),
		"provenance_scope": "stream",
		"bundle_state":     "empty",
		"line_type":        "end",
		"verification_id":  meta.VerificationID,
		"claim_count":      int64(0),
		"row_count":        int64(0),
		"line_count":       int64(2),
		"content_sha256":   meta.ContentSHA256,
	}
	hdrBytes, err := citation.CanonicalC3(probeHeader)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	endBytes, err := citation.CanonicalC3(probeEnd)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	raw := append(append(hdrBytes, '\n'), endBytes...)
	if _, err := citation.DecodeClaimExportJSONL(raw); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return nil
}

func validateExportUnverified(answerID citation.C3AnswerIdentity, verStatus string, incompleteReason *string) error {
	if verStatus != "not_requested" && verStatus != "incomplete" {
		return fmt.Errorf("%w: invalid unverified verification_status %q", ErrClaimEvidenceIntegrity, verStatus)
	}
	if verStatus == "incomplete" && (incompleteReason == nil || strings.TrimSpace(*incompleteReason) == "") {
		return fmt.Errorf("%w: incomplete unverified record requires incomplete_reason", ErrClaimEvidenceIntegrity)
	}
	hdr := exportUnverifiedHeader("preflight", 1, "history", answerID, verStatus, incompleteReason)
	end := exportEndLine("preflight", 1, 2, "history", "unverified", nil, 0, 0, nil)
	hdrBytes, err := citation.CanonicalC3(hdr)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	endBytes, err := citation.CanonicalC3(end)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	raw := append(append(hdrBytes, '\n'), endBytes...)
	if _, err := citation.DecodeClaimExportJSONL(raw); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return nil
}

func preflightExportSnapshot(snapshot ExportSnapshot) ([]string, error) {
	if !snapshot.Authorized || strings.TrimSpace(snapshot.Owner) == "" {
		return nil, ErrExecutionRunOwnership
	}
	if !claimExportIDPattern.MatchString(snapshot.BatchID) {
		return nil, fmt.Errorf("%w: invalid batch_id", ErrClaimEvidenceIntegrity)
	}
	if len(snapshot.Records) == 0 {
		return nil, fmt.Errorf("%w: export requires at least one record", ErrClaimEvidenceIntegrity)
	}
	digests := make([]string, len(snapshot.Records))
	for i, src := range snapshot.Records {
		if strings.TrimSpace(src.Owner) == "" || src.Owner != snapshot.Owner {
			return nil, ErrExecutionRunOwnership
		}
		if len(src.ExtraFields) > 0 {
			return nil, ErrClaimExportDisallowedField
		}
		if !isValidExportProvenance(src.ProvenanceScope) {
			return nil, fmt.Errorf("%w: invalid provenance_scope %q", ErrClaimEvidenceIntegrity, src.ProvenanceScope)
		}
		kindCount := 0
		if src.Bundle != nil {
			kindCount++
		}
		if src.Paged != nil {
			kindCount++
		}
		if src.Raw != nil {
			kindCount++
		}
		if src.Legacy != nil {
			kindCount++
		}
		if src.Unverified != nil {
			kindCount++
		}
		if kindCount != 1 {
			return nil, fmt.Errorf("%w: record %d must specify exactly one source", ErrClaimEvidenceIntegrity, i+1)
		}
		switch {
		case src.Bundle != nil:
			sha, err := validateExportBundleSource(src)
			if err != nil {
				return nil, err
			}
			digests[i] = sha
		case src.Paged != nil:
			if src.Paged.NextClaimPage == nil || src.Paged.NextEvidencePage == nil {
				return nil, fmt.Errorf("%w: paged source missing page reader", ErrClaimEvidenceIntegrity)
			}
			if err := validateExportPagedMeta(src.Paged.Meta); err != nil {
				return nil, err
			}
			digests[i] = src.Paged.Meta.ContentSHA256
		case src.Raw != nil:
			if err := citation.ValidateEvidenceRef(src.Raw.Ref); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
			}
			if src.Raw.Ref.SizeBytes > MaxClaimExportBundleBytes {
				return nil, ErrClaimEvidenceTooLarge
			}
			if (src.Raw.Stream == nil) == (src.Raw.Open == nil) {
				return nil, fmt.Errorf("%w: raw source requires exactly one of Stream or Open", ErrClaimEvidenceIntegrity)
			}
			digests[i] = src.Raw.Ref.ContentSHA256
		case src.Legacy != nil:
			canon, err := citation.CanonicalC3(*src.Legacy)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
			}
			decoded, err := citation.DecodeLegacyUncollectedEnvelope(canon)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
			}
			reason := decoded.Reason
			if err := validateExportUnverified(decoded.AnswerIdentity, "not_requested", &reason); err != nil {
				return nil, err
			}
		case src.Unverified != nil:
			if err := validateExportUnverified(src.Unverified.AnswerIdentity, src.Unverified.VerificationStatus, src.Unverified.IncompleteReason); err != nil {
				return nil, err
			}
		}
	}
	return digests, nil
}

func exportBundleState(claimCount, rowCount int64) string {
	if claimCount == 0 && rowCount == 0 {
		return "empty"
	}
	return "present"
}

func exportHeaderLine(
	batchID string,
	recordSeq int64,
	scope string,
	bundleState string,
	answerID citation.C3AnswerIdentity,
	verID string,
	recordKind string,
	parentVerID *string,
	invStatus string,
	verStatus string,
	incReason *string,
	claimCount, rowCount int64,
	contentSHA string,
) map[string]any {
	return map[string]any{
		"schema_version":         claimExportSchemaVersion,
		"batch_id":               batchID,
		"record_seq":             recordSeq,
		"line_seq":               int64(1),
		"provenance_scope":       scope,
		"bundle_state":           bundleState,
		"line_type":              "header",
		"answer_identity":        answerID,
		"verification_id":        verID,
		"record_kind":            recordKind,
		"parent_verification_id": parentVerID,
		"inventory_status":       invStatus,
		"verification_status":    verStatus,
		"incomplete_reason":      incReason,
		"claim_count":            claimCount,
		"row_count":              rowCount,
		"content_sha256":         contentSHA,
	}
}

func exportUnverifiedHeader(
	batchID string,
	recordSeq int64,
	scope string,
	answerID citation.C3AnswerIdentity,
	verStatus string,
	incReason *string,
) map[string]any {
	return map[string]any{
		"schema_version":         claimExportSchemaVersion,
		"batch_id":               batchID,
		"record_seq":             recordSeq,
		"line_seq":               int64(1),
		"provenance_scope":       scope,
		"bundle_state":           "unverified",
		"line_type":              "header",
		"answer_identity":        answerID,
		"verification_id":        nil,
		"record_kind":            nil,
		"parent_verification_id": nil,
		"inventory_status":       "not_collected",
		"verification_status":    verStatus,
		"incomplete_reason":      incReason,
		"claim_count":            int64(0),
		"row_count":              int64(0),
		"content_sha256":         nil,
	}
}

func exportEndLine(
	batchID string,
	recordSeq, lineSeq int64,
	scope, bundleState string,
	verID *string,
	claimCount, rowCount int64,
	contentSHA *string,
) map[string]any {
	return map[string]any{
		"schema_version":   claimExportSchemaVersion,
		"batch_id":         batchID,
		"record_seq":       recordSeq,
		"line_seq":         lineSeq,
		"provenance_scope": scope,
		"bundle_state":     bundleState,
		"line_type":        "end",
		"verification_id":  verID,
		"claim_count":      claimCount,
		"row_count":        rowCount,
		"line_count":       lineSeq,
		"content_sha256":   contentSHA,
	}
}

func exportClaimLine(
	batchID string,
	recordSeq, lineSeq int64,
	scope, bundleState, verID string,
	claim citation.C3ClaimInventoryItem,
) map[string]any {
	return map[string]any{
		"schema_version":   claimExportSchemaVersion,
		"batch_id":         batchID,
		"record_seq":       recordSeq,
		"line_seq":         lineSeq,
		"provenance_scope": scope,
		"bundle_state":     bundleState,
		"line_type":        "claim",
		"verification_id":  verID,
		"claim":            claim,
	}
}

func exportEvidenceLine(
	batchID string,
	recordSeq, lineSeq int64,
	scope, bundleState, verID string,
	row citation.C3ClaimEvidenceRow,
) map[string]any {
	return map[string]any{
		"schema_version":   claimExportSchemaVersion,
		"batch_id":         batchID,
		"record_seq":       recordSeq,
		"line_seq":         lineSeq,
		"provenance_scope": scope,
		"bundle_state":     bundleState,
		"line_type":        "evidence",
		"verification_id":  verID,
		"evidence":         row,
	}
}

func writeExportBundleRecord(
	ctx context.Context,
	dst io.Writer,
	batchID string,
	recordSeq int64,
	scope string,
	bundle citation.EvidenceBundle,
	contentSHA string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bundleState := exportBundleState(bundle.ClaimCount, bundle.RowCount)
	hdr := exportHeaderLine(
		batchID, recordSeq, scope, bundleState,
		bundle.AnswerIdentity, bundle.VerificationID, bundle.RecordKind,
		bundle.ParentVerificationID, bundle.InventoryStatus, bundle.VerificationStatus,
		bundle.IncompleteReason, bundle.ClaimCount, bundle.RowCount, contentSHA,
	)
	if err := writeCanonicalJSONLine(dst, hdr); err != nil {
		return err
	}
	var lineSeq int64 = 1
	for _, claim := range bundle.ClaimInventory {
		if err := ctx.Err(); err != nil {
			return err
		}
		lineSeq++
		if err := writeCanonicalJSONLine(dst, exportClaimLine(batchID, recordSeq, lineSeq, scope, bundleState, bundle.VerificationID, claim)); err != nil {
			return err
		}
	}
	for _, row := range bundle.ClaimEvidence {
		if err := ctx.Err(); err != nil {
			return err
		}
		lineSeq++
		if err := writeCanonicalJSONLine(dst, exportEvidenceLine(batchID, recordSeq, lineSeq, scope, bundleState, bundle.VerificationID, row)); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lineSeq++
	verID := bundle.VerificationID
	end := exportEndLine(batchID, recordSeq, lineSeq, scope, bundleState, &verID, bundle.ClaimCount, bundle.RowCount, &contentSHA)
	return writeCanonicalJSONLine(dst, end)
}

func checkExportPageProvenance(wantScope, wantVerID, wantSHA, gotScope, gotVerID, gotSHA string) error {
	if gotScope != wantScope {
		return fmt.Errorf("%w: page provenance_scope %q != %q", ErrClaimEvidenceIntegrity, gotScope, wantScope)
	}
	if gotVerID != wantVerID {
		return fmt.Errorf("%w: page verification_id %q != %q", ErrClaimEvidenceIntegrity, gotVerID, wantVerID)
	}
	if gotSHA != wantSHA {
		return fmt.Errorf("%w: page content_sha256 mismatch", ErrClaimEvidenceIntegrity)
	}
	return nil
}

func writeExportPagedRecord(
	ctx context.Context,
	dst io.Writer,
	batchID string,
	recordSeq int64,
	scope string,
	src *ExportPagedBundleSource,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	meta := src.Meta
	bundleState := exportBundleState(meta.ClaimCount, meta.RowCount)
	hdr := exportHeaderLine(
		batchID, recordSeq, scope, bundleState,
		meta.AnswerIdentity, meta.VerificationID, meta.RecordKind,
		meta.ParentVerificationID, meta.InventoryStatus, meta.VerificationStatus,
		meta.IncompleteReason, meta.ClaimCount, meta.RowCount, meta.ContentSHA256,
	)
	if err := writeCanonicalJSONLine(dst, hdr); err != nil {
		return err
	}

	rebuiltClaims := make([]citation.C3ClaimInventoryItem, 0, cappedSliceHint(meta.ClaimCount))
	rebuiltEvidence := make([]citation.C3ClaimEvidenceRow, 0, cappedSliceHint(meta.RowCount))
	claimOrder := make([]string, 0, cappedSliceHint(meta.ClaimCount))
	seenClaims := make(map[string]struct{}, cappedSliceHint(meta.ClaimCount))
	var lineSeq int64 = 1

	if meta.ClaimCount > 0 {
		cursor := ""
		seenCursors := make(map[string]struct{})
		for pageNum := 0; pageNum < claimExportMaxPages; pageNum++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			page, err := src.NextClaimPage(ctx, cursor)
			if err != nil {
				return err
			}
			if err := checkExportPageProvenance(scope, meta.VerificationID, meta.ContentSHA256, page.ProvenanceScope, page.VerificationID, page.ContentSHA256); err != nil {
				return err
			}
			for _, claim := range page.Items {
				if err := ctx.Err(); err != nil {
					return err
				}
				if _, dup := seenClaims[claim.ClaimID]; dup {
					return fmt.Errorf("%w: duplicate claim_id %q", ErrClaimEvidenceIntegrity, claim.ClaimID)
				}
				if int64(len(rebuiltClaims)) >= meta.ClaimCount {
					return fmt.Errorf("%w: streamed claims exceed declared claim_count", ErrClaimEvidenceIntegrity)
				}
				seenClaims[claim.ClaimID] = struct{}{}
				claimOrder = append(claimOrder, claim.ClaimID)
				rebuiltClaims = append(rebuiltClaims, claim)
				lineSeq++
				if err := writeCanonicalJSONLine(dst, exportClaimLine(batchID, recordSeq, lineSeq, scope, bundleState, meta.VerificationID, claim)); err != nil {
					return err
				}
			}
			if page.NextCursor == "" {
				break
			}
			if _, dup := seenCursors[page.NextCursor]; dup || pageNum == claimExportMaxPages-1 {
				return fmt.Errorf("%w: claim pagination cursor stalled", ErrClaimEvidenceIntegrity)
			}
			seenCursors[page.NextCursor] = struct{}{}
			cursor = page.NextCursor
		}
	}
	if int64(len(rebuiltClaims)) != meta.ClaimCount {
		return fmt.Errorf("%w: claim_count %d != streamed %d", ErrClaimEvidenceIntegrity, meta.ClaimCount, len(rebuiltClaims))
	}

	if meta.RowCount > 0 {
		for _, claimID := range claimOrder {
			cursor := ""
			seenCursors := make(map[string]struct{})
			for pageNum := 0; pageNum < claimExportMaxPages; pageNum++ {
				if err := ctx.Err(); err != nil {
					return err
				}
				page, err := src.NextEvidencePage(ctx, claimID, cursor)
				if err != nil {
					return err
				}
				if err := checkExportPageProvenance(scope, meta.VerificationID, meta.ContentSHA256, page.ProvenanceScope, page.VerificationID, page.ContentSHA256); err != nil {
					return err
				}
				for _, row := range page.Items {
					if err := ctx.Err(); err != nil {
						return err
					}
					if row.ClaimID != claimID {
						return fmt.Errorf("%w: evidence row claim_id %q != %q", ErrClaimEvidenceIntegrity, row.ClaimID, claimID)
					}
					if int64(len(rebuiltEvidence)) >= meta.RowCount {
						return fmt.Errorf("%w: streamed evidence rows exceed declared row_count", ErrClaimEvidenceIntegrity)
					}
					rebuiltEvidence = append(rebuiltEvidence, row)
					lineSeq++
					if err := writeCanonicalJSONLine(dst, exportEvidenceLine(batchID, recordSeq, lineSeq, scope, bundleState, meta.VerificationID, row)); err != nil {
						return err
					}
				}
				if page.NextCursor == "" {
					break
				}
				if _, dup := seenCursors[page.NextCursor]; dup || pageNum == claimExportMaxPages-1 {
					return fmt.Errorf("%w: evidence pagination cursor stalled", ErrClaimEvidenceIntegrity)
				}
				seenCursors[page.NextCursor] = struct{}{}
				cursor = page.NextCursor
			}
		}
	}
	if int64(len(rebuiltEvidence)) != meta.RowCount {
		return fmt.Errorf("%w: row_count %d != streamed %d", ErrClaimEvidenceIntegrity, meta.RowCount, len(rebuiltEvidence))
	}

	rebuilt := citation.EvidenceBundle{
		SchemaVersion:        claimExportSchemaVersion,
		AnswerIdentity:       meta.AnswerIdentity,
		VerificationID:       meta.VerificationID,
		RecordKind:           meta.RecordKind,
		ParentVerificationID: meta.ParentVerificationID,
		ScopeSummary:         meta.ScopeSummary,
		InventoryStatus:      meta.InventoryStatus,
		VerificationStatus:   meta.VerificationStatus,
		IncompleteReason:     meta.IncompleteReason,
		ClaimCount:           meta.ClaimCount,
		RowCount:             meta.RowCount,
		MaterialSummary:      meta.MaterialSummary,
		ClaimInventory:       rebuiltClaims,
		ClaimEvidence:        rebuiltEvidence,
	}
	canon, err := citation.CanonicalC3(rebuilt)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if _, err := citation.DecodeEvidenceBundle(canon); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if exportSHA256Hex(canon) != meta.ContentSHA256 {
		return fmt.Errorf("%w: rebuilt content_sha256 mismatch", ErrClaimEvidenceIntegrity)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lineSeq++
	verID := meta.VerificationID
	sha := meta.ContentSHA256
	end := exportEndLine(batchID, recordSeq, lineSeq, scope, bundleState, &verID, meta.ClaimCount, meta.RowCount, &sha)
	return writeCanonicalJSONLine(dst, end)
}

func writeExportUnverifiedRecord(
	ctx context.Context,
	dst io.Writer,
	batchID string,
	recordSeq int64,
	scope string,
	answerID citation.C3AnswerIdentity,
	verStatus string,
	incReason *string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	hdr := exportUnverifiedHeader(batchID, recordSeq, scope, answerID, verStatus, incReason)
	if err := writeCanonicalJSONLine(dst, hdr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	end := exportEndLine(batchID, recordSeq, 2, scope, "unverified", nil, 0, 0, nil)
	return writeCanonicalJSONLine(dst, end)
}

// ValidateClaimExportSnapshot verifies context liveness, authorization, and
// snapshot preflight invariants without consuming any streaming reader or
// writing output bytes.
func ValidateClaimExportSnapshot(ctx context.Context, snapshot ExportSnapshot) error {
	if ctx == nil {
		return errors.New("claim export context is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := preflightExportSnapshot(snapshot)
	return err
}

// WriteClaimExport streams authorized claim-evidence/v2 records as canonical
// UTF-8 JSONL conforming to the locked G2 export schema. Any mid-stream read
// failure, integrity mismatch, or context cancellation aborts immediately
// without writing a closing end line.
func WriteClaimExport(
	ctx context.Context,
	dst io.Writer,
	snapshot ExportSnapshot,
) error {
	defer func() { _ = snapshot.Close() }()
	if ctx == nil {
		return errors.New("claim export context is nil")
	}
	if dst == nil {
		return errors.New("claim export writer is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	digests, err := preflightExportSnapshot(snapshot)
	if err != nil {
		return err
	}
	for i, src := range snapshot.Records {
		recordSeq := int64(i + 1)
		switch {
		case src.Bundle != nil:
			err = writeExportBundleRecord(ctx, dst, snapshot.BatchID, recordSeq, src.ProvenanceScope, *src.Bundle, digests[i])
		case src.Paged != nil:
			err = writeExportPagedRecord(ctx, dst, snapshot.BatchID, recordSeq, src.ProvenanceScope, src.Paged)
		case src.Raw != nil:
			err = writeExportRawBundleRecord(ctx, dst, snapshot.BatchID, recordSeq, src.ProvenanceScope, src.Raw)
		case src.Legacy != nil:
			reason := src.Legacy.Reason
			err = writeExportUnverifiedRecord(ctx, dst, snapshot.BatchID, recordSeq, src.ProvenanceScope, src.Legacy.AnswerIdentity, "not_requested", &reason)
		case src.Unverified != nil:
			err = writeExportUnverifiedRecord(ctx, dst, snapshot.BatchID, recordSeq, src.ProvenanceScope, src.Unverified.AnswerIdentity, src.Unverified.VerificationStatus, src.Unverified.IncompleteReason)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func makeClaimExportBatchID(executionID, scope string, revision *int64) string {
	revText := "latest"
	if revision != nil {
		revText = fmt.Sprintf("%d", *revision)
	}
	sum := sha256.Sum256([]byte(executionID + "|" + scope + "|" + revText))
	return "c3exp-" + hex.EncodeToString(sum[:12])
}

func (ps *Service) openRawReferenceExportSource(
	ctx context.Context,
	owner, executionID, scope string,
	ref citation.EvidenceRef,
) (*ExportRecordSource, error) {
	if err := citation.ValidateEvidenceRef(ref); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if ref.SizeBytes > MaxClaimExportBundleBytes {
		return nil, ErrClaimEvidenceTooLarge
	}
	body, meta, err := ps.OpenExecutionTargetContentV2(ctx, owner, executionID, "artifact", ref.ID)
	if err != nil {
		return nil, err
	}
	if err := checkClaimEvidenceHeaders(ref, meta); err != nil {
		_ = body.Close()
		return nil, err
	}
	return &ExportRecordSource{
		Owner:                 owner,
		ProvenanceScope:       scope,
		ExpectedContentSHA256: ref.ContentSHA256,
		Raw: &ExportRawBundleSource{
			Ref:    ref,
			Stream: body,
		},
	}, nil
}

func (ps *Service) buildStreamExportRecord(
	ctx context.Context,
	owner, executionID string,
	targetRevision *int64,
) (*ExportRecordSource, error) {
	var eventRows []model.QuestionAgentExecutionEventV2
	if err := model.DB(ctx).WithContext(ctx).
		Where("user_name = ? AND execution_id = ?", owner, executionID).
		Order("seq ASC").Find(&eventRows).Error; err != nil {
		return nil, err
	}
	var selectedRec *C3MessageClaimEvidenceRecord
	var selectedMsgID string
	var latestFinalRev int64 = -1
	var latestFinalMsgID string
	var latestFinalDigest string
	sawAnyC3 := false
	for _, row := range eventRows {
		var event rxBot.ExecutionEventV2
		if err := json.Unmarshal([]byte(row.EventJSON), &event); err != nil {
			return nil, fmt.Errorf("%w: invalid execution event json", ErrClaimEvidenceIntegrity)
		}
		if event.ExecutionID != executionID || event.EventID != row.EventID || event.Seq != row.Seq {
			return nil, ErrClaimEvidenceIntegrity
		}
		c3State, err := rxBot.ExtractExecutionClaimEvidenceStateV2(event)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
		}
		isFinalMsg := false
		if event.PublicPayload != nil && (event.Type == "message.snapshot" || event.Type == "message.completed") {
			chunkIdx, idxOK := payloadInt64(event.PublicPayload, "chunk_index")
			chunkCnt, cntOK := payloadInt64(event.PublicPayload, "chunk_count")
			if idxOK && cntOK && chunkCnt >= 1 && chunkIdx == chunkCnt-1 {
				isFinalMsg = true
			}
		}
		if c3State == nil {
			if targetRevision == nil && isFinalMsg {
				if rev, ok := payloadInt64(event.PublicPayload, "output_revision"); ok && rev > latestFinalRev {
					latestFinalRev = rev
					latestFinalMsgID, _ = event.PublicPayload["message_id"].(string)
					latestFinalDigest, _ = event.PublicPayload["content_sha256"].(string)
					selectedRec = nil
					selectedMsgID = ""
				}
			}
			continue
		}
		sawAnyC3 = true
		rev, ok := payloadInt64(event.PublicPayload, "output_revision")
		if !ok || rev < 0 {
			return nil, ErrClaimEvidenceIntegrity
		}
		if targetRevision != nil && rev != *targetRevision {
			continue
		}
		msgID, _ := event.PublicPayload["message_id"].(string)
		digest, _ := event.PublicPayload["content_sha256"].(string)
		rec := c3RecordFromEventState(c3State, rev, digest)
		if rec == nil {
			continue
		}
		if targetRevision == nil && rev > latestFinalRev {
			latestFinalRev = rev
			latestFinalMsgID = msgID
			latestFinalDigest = digest
		}
		if selectedRec == nil || rev > selectedRec.OutputRevision {
			if targetRevision == nil && rev < latestFinalRev {
				continue
			}
			selectedRec = rec
			selectedMsgID = msgID
		} else if rev == selectedRec.OutputRevision {
			if msgID != selectedMsgID || !c3MessageRecordEqual(selectedRec, rec) {
				return nil, ErrClaimEvidenceConflict
			}
		}
	}
	if selectedRec == nil {
		if targetRevision == nil && sawAnyC3 && latestFinalRev >= 0 {
			if !isLowerHex64(latestFinalDigest) || !claimExportIDPattern.MatchString(latestFinalMsgID) {
				return nil, ErrClaimEvidenceIntegrity
			}
			rev := latestFinalRev
			reason := "newer_revision_missing_verification"
			return &ExportRecordSource{
				Owner:           owner,
				ProvenanceScope: "stream",
				Unverified: &ExportUnverifiedMeta{
					AnswerIdentity: citation.C3AnswerIdentity{
						Kind:           "v2",
						ExecutionID:    executionID,
						MessageID:      latestFinalMsgID,
						OutputRevision: &rev,
						AnswerSHA256:   latestFinalDigest,
					},
					VerificationStatus: "incomplete",
					IncompleteReason:   &reason,
				},
			}, nil
		}
		return nil, nil
	}
	if selectedRec.DeliveryState == citation.C3DeliveryReference && selectedRec.ClaimEvidenceRef != nil {
		ref := *selectedRec.ClaimEvidenceRef
		if ref.AnswerIdentity.Kind != "v2" ||
			ref.AnswerIdentity.ExecutionID != executionID ||
			selectedMsgID == "" || ref.AnswerIdentity.MessageID != selectedMsgID ||
			ref.AnswerIdentity.OutputRevision == nil || *ref.AnswerIdentity.OutputRevision != selectedRec.OutputRevision ||
			ref.AnswerIdentity.AnswerSHA256 != selectedRec.AnswerSHA256 {
			return nil, ErrClaimEvidenceIntegrity
		}
		return ps.openRawReferenceExportSource(ctx, owner, executionID, "stream", ref)
	}
	if selectedRec.DeliveryState == citation.C3DeliveryUnavailable && selectedRec.UnavailableReason != nil {
		rev := selectedRec.OutputRevision
		if !isLowerHex64(selectedRec.AnswerSHA256) || !claimExportIDPattern.MatchString(selectedMsgID) {
			return nil, ErrClaimEvidenceIntegrity
		}
		return &ExportRecordSource{
			Owner:           owner,
			ProvenanceScope: "stream",
			Unverified: &ExportUnverifiedMeta{
				AnswerIdentity: citation.C3AnswerIdentity{
					Kind:           "v2",
					ExecutionID:    executionID,
					MessageID:      selectedMsgID,
					OutputRevision: &rev,
					AnswerSHA256:   selectedRec.AnswerSHA256,
				},
				VerificationStatus: "incomplete",
				IncompleteReason:   selectedRec.UnavailableReason,
			},
		}, nil
	}
	return nil, ErrClaimEvidenceIntegrity
}

func (ps *Service) buildHistoryExportRecord(
	ctx context.Context,
	owner, executionID string,
	targetRevision *int64,
) (*ExportRecordSource, error) {
	query := model.DB(ctx).WithContext(ctx).
		Where("user_name = ? AND execution_id = ? AND delete_at IS NULL AND visibility <> ? AND message_type = ?", owner, executionID, "internal", "assistant")
	if targetRevision != nil {
		query = query.Where("content_revision = ?", *targetRevision)
	}
	var msg model.ConversationMessageV2
	err := query.Order("content_revision DESC, message_index DESC").Take(&msg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if msg.ContentRevision < 0 ||
		!claimExportIDPattern.MatchString(executionID) ||
		!claimExportIDPattern.MatchString(msg.MessageID) {
		return nil, ErrClaimEvidenceIntegrity
	}
	if msg.ContentSHA256 != "" && !isLowerHex64(msg.ContentSHA256) {
		return nil, ErrClaimEvidenceIntegrity
	}
	rev := msg.ContentRevision
	ansSHA := msg.ContentSHA256
	if ansSHA == "" {
		ansSHA = exportSHA256Hex([]byte(msg.Content))
	}
	answerID := citation.C3AnswerIdentity{
		Kind:           "v2",
		ExecutionID:    executionID,
		MessageID:      msg.MessageID,
		OutputRevision: &rev,
		AnswerSHA256:   ansSHA,
	}
	trimmed := strings.TrimSpace(msg.ClaimEvidenceJSON)
	if trimmed == "" || trimmed == "null" {
		return &ExportRecordSource{
			Owner:           owner,
			ProvenanceScope: "history",
			Legacy: &citation.LegacyUncollectedEnvelope{
				Status:         citation.C3StatusUnverified,
				Reason:         citation.C3ReasonLegacyNotCollected,
				AnswerIdentity: answerID,
			},
		}, nil
	}
	if !isC3MessageClaimEvidenceRecordJSON(trimmed) {
		if trimmed[0] != '[' {
			return nil, ErrClaimEvidenceIntegrity
		}
		if _, decErr := citation.DecodeClaimEvidenceRows(json.RawMessage(trimmed)); decErr != nil {
			return nil, ErrClaimEvidenceIntegrity
		}
		return &ExportRecordSource{
			Owner:           owner,
			ProvenanceScope: "history",
			Legacy: &citation.LegacyUncollectedEnvelope{
				Status:         citation.C3StatusUnverified,
				Reason:         citation.C3ReasonLegacyNotCollected,
				AnswerIdentity: answerID,
			},
		}, nil
	}
	rec, err := DecodeC3MessageClaimEvidenceRecord([]byte(trimmed))
	if err != nil {
		return nil, err
	}
	if rec.OutputRevision > msg.ContentRevision {
		return nil, ErrClaimEvidenceIntegrity
	}
	if rec.OutputRevision == msg.ContentRevision && msg.ContentSHA256 != "" && rec.AnswerSHA256 != msg.ContentSHA256 {
		return nil, ErrClaimEvidenceIntegrity
	}
	if rec.OutputRevision < msg.ContentRevision {
		reason := "stale_verification_record"
		return &ExportRecordSource{
			Owner:           owner,
			ProvenanceScope: "history",
			Unverified: &ExportUnverifiedMeta{
				AnswerIdentity:     answerID,
				VerificationStatus: "incomplete",
				IncompleteReason:   &reason,
			},
		}, nil
	}
	if rec.DeliveryState == citation.C3DeliveryReference && rec.ClaimEvidenceRef != nil {
		ref := *rec.ClaimEvidenceRef
		if ref.AnswerIdentity.Kind != "v2" ||
			ref.AnswerIdentity.ExecutionID != executionID ||
			ref.AnswerIdentity.MessageID != msg.MessageID ||
			ref.AnswerIdentity.OutputRevision == nil || *ref.AnswerIdentity.OutputRevision != msg.ContentRevision ||
			ref.AnswerIdentity.AnswerSHA256 != rec.AnswerSHA256 {
			return nil, ErrClaimEvidenceIntegrity
		}
		return ps.openRawReferenceExportSource(ctx, owner, executionID, "history", ref)
	}
	if rec.DeliveryState == citation.C3DeliveryUnavailable && rec.UnavailableReason != nil {
		return &ExportRecordSource{
			Owner:           owner,
			ProvenanceScope: "history",
			Unverified: &ExportUnverifiedMeta{
				AnswerIdentity:     answerID,
				VerificationStatus: "incomplete",
				IncompleteReason:   rec.UnavailableReason,
			},
		}, nil
	}
	return nil, ErrClaimEvidenceIntegrity
}

// BuildClaimExportSnapshot authorizes owner access to executionID and loads
// independent stream and history sources for the requested scope and revision.
// Reference bundles are opened lazily for streaming without buffering full
// bundles in memory or enforcing the 1 MiB inline resolution limit.
func (ps *Service) BuildClaimExportSnapshot(
	ctx context.Context,
	owner, executionID string,
	opts ClaimExportOptions,
) (ExportSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return ExportSnapshot{}, err
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(executionID) == "" {
		return ExportSnapshot{}, ErrExecutionRunOwnership
	}
	scope := strings.TrimSpace(opts.Scope)
	if scope == "" {
		scope = "both"
	}
	if scope != "both" && scope != "stream" && scope != "history" {
		return ExportSnapshot{}, fmt.Errorf("%w: invalid export scope %q", ErrClaimEvidenceIntegrity, scope)
	}
	if opts.OutputRevision != nil && *opts.OutputRevision < 0 {
		return ExportSnapshot{}, fmt.Errorf("%w: negative output_revision", ErrClaimEvidenceIntegrity)
	}
	if _, err := authorizeExecution(ctx, owner, executionID); err != nil {
		return ExportSnapshot{}, err
	}

	var snapshot ExportSnapshot
	var records []ExportRecordSource
	cleanup := func() {
		snapshot.Records = records
		_ = snapshot.Close()
	}
	if scope == "both" || scope == "stream" {
		rec, err := ps.buildStreamExportRecord(ctx, owner, executionID, opts.OutputRevision)
		if err != nil {
			cleanup()
			return ExportSnapshot{}, err
		}
		if rec != nil {
			records = append(records, *rec)
		}
	}
	if scope == "both" || scope == "history" {
		rec, err := ps.buildHistoryExportRecord(ctx, owner, executionID, opts.OutputRevision)
		if err != nil {
			cleanup()
			return ExportSnapshot{}, err
		}
		if rec != nil {
			records = append(records, *rec)
		}
	}
	if len(records) == 0 {
		return ExportSnapshot{}, ErrExecutionRunOwnership
	}
	snapshot = ExportSnapshot{
		BatchID:    makeClaimExportBatchID(executionID, scope, opts.OutputRevision),
		Owner:      owner,
		Authorized: true,
		Records:    records,
	}
	return snapshot, nil
}
