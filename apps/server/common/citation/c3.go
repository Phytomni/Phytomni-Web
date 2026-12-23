package citation

import (
	"bytes"
	"fmt"
	"math"
	"unicode/utf8"
)

// C3AnswerIdentity represents the discriminated AnswerIdentity union (v2 or non_v2).
type C3AnswerIdentity struct {
	Kind           string
	AnswerID       string
	ExecutionID    string
	MessageID      string
	OutputRevision *int64
	AnswerSHA256   string
}

func (id C3AnswerIdentity) c3CanonicalObject() (map[string]any, error) {
	switch id.Kind {
	case "v2":
		if id.OutputRevision == nil {
			return nil, newC3Error(C3ReasonInvalidFormat, "answer_identity.output_revision", "output_revision is required for v2")
		}
		return map[string]any{
			"kind":            id.Kind,
			"execution_id":    id.ExecutionID,
			"message_id":      id.MessageID,
			"output_revision": *id.OutputRevision,
			"answer_sha256":   id.AnswerSHA256,
		}, nil
	case "non_v2":
		return map[string]any{
			"kind":          id.Kind,
			"answer_id":     id.AnswerID,
			"answer_sha256": id.AnswerSHA256,
		}, nil
	default:
		return nil, newC3Error(C3ReasonInvalidFormat, "answer_identity.kind", "invalid answer identity kind %q", id.Kind)
	}
}

// MarshalJSON encodes C3AnswerIdentity using canonical snake_case C3 v2 keys.
func (id C3AnswerIdentity) MarshalJSON() ([]byte, error) {
	obj, err := id.c3CanonicalObject()
	if err != nil {
		return nil, err
	}
	return CanonicalC3(obj)
}

// C3MaterialSummaryEntry summarizes one referenced or examined material version.
type C3MaterialSummaryEntry struct {
	DocID             string   `json:"doc_id"`
	Version           *string  `json:"version"`
	VersionSource     *string  `json:"version_source"`
	VersionByteLength *int64   `json:"version_byte_length"`
	MaterialType      string   `json:"material_type"`
	SourceChannels    []string `json:"source_channels"`
	AcquisitionScope  string   `json:"acquisition_scope"`
}

// C3CandidateLocator holds one candidate or unverified document locator.
type C3CandidateLocator struct {
	DocID             string  `json:"doc_id"`
	Version           *string `json:"version"`
	VersionSource     *string `json:"version_source"`
	VersionByteLength *int64  `json:"version_byte_length"`
	Locator           string  `json:"locator"`
	Status            string  `json:"status"`
}

// C3OriginalCitationCheck captures per-occurrence accessibility and judgment (D32).
type C3OriginalCitationCheck struct {
	CitationRef        string  `json:"citation_ref"`
	DocID              string  `json:"doc_id"`
	Version            *string `json:"version"`
	VersionSource      *string `json:"version_source"`
	VersionByteLength  *int64  `json:"version_byte_length"`
	Accessibility      string  `json:"accessibility"`
	InaccessibleReason *string `json:"inaccessible_reason"`
	Relation           *string `json:"relation"`
}

// C3ClaimOccurrence records one Unicode code-point span in an answer.
type C3ClaimOccurrence struct {
	OccurrenceID      string                    `json:"occurrence_id"`
	Quote             string                    `json:"quote"`
	Context           string                    `json:"context"`
	Start             int64                     `json:"start"`
	End               int64                     `json:"end"`
	SectionID         *string                   `json:"section_id"`
	CandidateLocators []C3CandidateLocator      `json:"candidate_locators"`
	OriginalCitations []C3OriginalCitationCheck `json:"original_citations"`
}

// C3ParentClaimBinding links a supplement/recheck claim to its parent record.
type C3ParentClaimBinding struct {
	ParentClaimID         string   `json:"parent_claim_id"`
	SelectedOccurrenceIDs []string `json:"selected_occurrence_ids"`
	AnswerSHA256          string   `json:"answer_sha256"`
}

// C3ClaimInventoryItem is one row in claim_inventory.
type C3ClaimInventoryItem struct {
	ClaimID          string                `json:"claim_id"`
	Text             string                `json:"text"`
	Qualifiers       []string              `json:"qualifiers"`
	InTargetScope    bool                  `json:"in_target_scope"`
	ScopeStatus      string                `json:"scope_status"`
	CheckStatus      string                `json:"check_status"`
	HasConflict      bool                  `json:"has_conflict"`
	IncompleteReason *string               `json:"incomplete_reason"`
	ParentBinding    *C3ParentClaimBinding `json:"parent_binding"`
	Occurrences      []C3ClaimOccurrence   `json:"occurrences"`
}

// C3EvidenceAssociation links an evidence row to an occurrence and source scope.
type C3EvidenceAssociation struct {
	OccurrenceID *string `json:"occurrence_id"`
	SourceScope  string  `json:"source_scope"`
}

// C3ClaimEvidenceRow is one row in claim_evidence.
type C3ClaimEvidenceRow struct {
	ClaimID            string                  `json:"claim_id"`
	Text               string                  `json:"text"`
	DocID              *string                 `json:"doc_id"`
	Version            *string                 `json:"version"`
	VersionSource      *string                 `json:"version_source"`
	VersionByteLength  *int64                  `json:"version_byte_length"`
	Locator            *string                 `json:"locator"`
	Relation           string                  `json:"relation"`
	Snippet            *string                 `json:"snippet"`
	DocTitle           *string                 `json:"doc_title"`
	VerificationOrigin *string                 `json:"verification_origin"`
	Associations       []C3EvidenceAssociation `json:"associations"`
}

// EvidenceBundle is the closed two-table claim-evidence/v2 payload.
type EvidenceBundle struct {
	SchemaVersion        int64                    `json:"schema_version"`
	AnswerIdentity       C3AnswerIdentity         `json:"answer_identity"`
	VerificationID       string                   `json:"verification_id"`
	RecordKind           string                   `json:"record_kind"`
	ParentVerificationID *string                  `json:"parent_verification_id"`
	ScopeSummary         string                   `json:"scope_summary"`
	InventoryStatus      string                   `json:"inventory_status"`
	VerificationStatus   string                   `json:"verification_status"`
	IncompleteReason     *string                  `json:"incomplete_reason"`
	ClaimCount           int64                    `json:"claim_count"`
	RowCount             int64                    `json:"row_count"`
	MaterialSummary      []C3MaterialSummaryEntry `json:"material_summary"`
	ClaimInventory       []C3ClaimInventoryItem   `json:"claim_inventory"`
	ClaimEvidence        []C3ClaimEvidenceRow     `json:"claim_evidence"`
}

// EvidenceRef references an external claim_evidence artifact.
type EvidenceRef struct {
	Kind           string           `json:"kind"`
	ID             string           `json:"id"`
	ArtifactType   string           `json:"artifact_type"`
	SchemaVersion  int64            `json:"schema_version"`
	AnswerIdentity C3AnswerIdentity `json:"answer_identity"`
	VerificationID string           `json:"verification_id"`
	ViewID         string           `json:"view_id"`
	ClaimCount     int64            `json:"claim_count"`
	RowCount       int64            `json:"row_count"`
	SizeBytes      int64            `json:"size_bytes"`
	ContentSHA256  string           `json:"content_sha256"`
}

// UnmarshalJSON strictly decodes and validates EvidenceRef via DecodeEvidenceRef.
func (r *EvidenceRef) UnmarshalJSON(raw []byte) error {
	decoded, err := DecodeEvidenceRef(raw)
	if err != nil {
		return err
	}
	*r = decoded
	return nil
}

// InlineTransportMetadata describes an inline non-V2 bundle payload.
type InlineTransportMetadata struct {
	SizeBytes     int64  `json:"size_bytes"`
	ContentSHA256 string `json:"content_sha256"`
	ClaimCount    int64  `json:"claim_count"`
	RowCount      int64  `json:"row_count"`
	ViewID        string `json:"view_id"`
}

// ClaimEvidenceDeliveryEnvelope represents the tri-state outer delivery wrapper.
type ClaimEvidenceDeliveryEnvelope struct {
	SchemaVersion     int64                    `json:"schema_version"`
	DeliveryState     string                   `json:"delivery_state"`
	Bundle            *EvidenceBundle          `json:"bundle"`
	TransportMetadata *InlineTransportMetadata `json:"transport_metadata"`
	ClaimEvidenceRef  *EvidenceRef             `json:"claim_evidence_ref"`
	UnavailableReason *string                  `json:"unavailable_reason"`
}

// LegacyUncollectedEnvelope marks pre-v2 messages outside EvidenceBundle (S6).
type LegacyUncollectedEnvelope struct {
	Status              string           `json:"status"`
	Reason              string           `json:"reason"`
	AnswerIdentity      C3AnswerIdentity `json:"answer_identity"`
	SourceSchemaVersion *int64           `json:"source_schema_version"`
}

// VerificationTargets scopes initial mode=selected requests (E3).
type VerificationTargets struct {
	SectionIDs []string `json:"section_ids"`
	Quotes     []string `json:"quotes"`
	ClaimIDs   []string `json:"claim_ids"`
}

// VerificationRequest distinguishes initial and recheck requests (E3).
type VerificationRequest struct {
	RequestKind string               `json:"request_kind"`
	Mode        *string              `json:"mode"`
	Targets     *VerificationTargets `json:"targets"`
	Supplement  *bool                `json:"supplement"`
	RecheckOf   *string              `json:"recheck_of"`
}

// EvidencePage represents one inventory or detail page with canonical page_sha256.
type EvidencePage struct {
	SchemaVersion  int64
	View           string
	ClaimID        *string
	AnswerIdentity C3AnswerIdentity
	VerificationID string
	ContentSHA256  string
	ViewID         string
	Offset         int64
	Limit          int64
	Total          int64
	InventoryItems []C3ClaimInventoryItem
	EvidenceItems  []C3ClaimEvidenceRow
	NextCursor     *string
	PageSHA256     string
}

// ViewRenewalResult carries a renewed authorized EvidenceRef and redaction summary.
type ViewRenewalResult struct {
	SchemaVersion          int64       `json:"schema_version"`
	VerificationID         string      `json:"verification_id"`
	ClaimEvidenceRef       EvidenceRef `json:"claim_evidence_ref"`
	RedactedMaterialCount  int64       `json:"redacted_material_count"`
	MissingMaterialReasons []string    `json:"missing_material_reasons"`
}

// ReviewVerificationBinding binds draft approval to verification state (E2).
type ReviewVerificationBinding struct {
	SchemaVersion      int64            `json:"schema_version"`
	AnswerIdentity     C3AnswerIdentity `json:"answer_identity"`
	VerificationID     string           `json:"verification_id"`
	AnswerSHA256       string           `json:"answer_sha256"`
	DeliveryState      string           `json:"delivery_state"`
	ClaimEvidenceRef   *EvidenceRef     `json:"claim_evidence_ref"`
	UnavailableReason  *string          `json:"unavailable_reason"`
	VerificationStatus string           `json:"verification_status"`
	IncompleteReason   *string          `json:"incomplete_reason"`
}

// ClaimExportHeaderLine is the opening line of one JSONL export record.
type ClaimExportHeaderLine struct {
	SchemaVersion        int64
	BatchID              string
	RecordSeq            int64
	LineSeq              int64
	ProvenanceScope      string
	BundleState          string
	AnswerIdentity       C3AnswerIdentity
	VerificationID       *string
	RecordKind           *string
	ParentVerificationID *string
	InventoryStatus      string
	VerificationStatus   string
	IncompleteReason     *string
	ClaimCount           int64
	RowCount             int64
	ContentSHA256        *string
}

// ClaimExportEndLine is the closing line of one JSONL export record.
type ClaimExportEndLine struct {
	SchemaVersion   int64
	BatchID         string
	RecordSeq       int64
	LineSeq         int64
	ProvenanceScope string
	BundleState     string
	VerificationID  *string
	ClaimCount      int64
	RowCount        int64
	LineCount       int64
	ContentSHA256   *string
}

// ClaimExportRecord aggregates one validated JSONL record group.
type ClaimExportRecord struct {
	BatchID     string
	RecordSeq   int64
	BundleState string
	LineCount   int
	Header      ClaimExportHeaderLine
	Claims      []C3ClaimInventoryItem
	Evidence    []C3ClaimEvidenceRow
	End         ClaimExportEndLine
}

// DecodeEvidenceBundle strictly decodes and validates a claim-evidence/v2 bundle.
func DecodeEvidenceBundle(raw []byte) (EvidenceBundle, error) {
	parsed, err := DecodeStrictC3JSON(raw, "bundle")
	if err != nil {
		return EvidenceBundle{}, err
	}
	obj, err := c3AsObject(parsed, "bundle")
	if err != nil {
		return EvidenceBundle{}, err
	}
	return decodeEvidenceBundleObject(obj, "")
}

// ValidateEvidenceBundleAnswer checks answer_sha256 and occurrence spans against raw answer bytes.
func ValidateEvidenceBundleAnswer(bundle EvidenceBundle, answer string) error {
	gotSHA := c3SHA256Hex([]byte(answer))
	if gotSHA != bundle.AnswerIdentity.AnswerSHA256 {
		return newC3Error(C3ReasonInvalidFormat, "answer_identity.answer_sha256", "answer_sha256 does not match raw answer bytes")
	}
	answerRunes := []rune(answer)
	for i, claim := range bundle.ClaimInventory {
		for j, occ := range claim.Occurrences {
			occPath := fmt.Sprintf("claim_inventory[%d].occurrences[%d].quote", i, j)
			if occ.Start < 0 || occ.End <= occ.Start || occ.End > int64(len(answerRunes)) {
				return newC3Error(C3ReasonInvalidFormat, occPath, "occurrence span [%d,%d) out of range for answer", occ.Start, occ.End)
			}
			if string(answerRunes[occ.Start:occ.End]) != occ.Quote {
				return newC3Error(C3ReasonInvalidFormat, occPath, "occurrence quote does not match answer span")
			}
		}
	}
	return nil
}

// DecodeEvidenceRef strictly decodes and validates an EvidenceRef payload.
func DecodeEvidenceRef(raw []byte) (EvidenceRef, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return EvidenceRef{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return EvidenceRef{}, err
	}
	return decodeEvidenceRefObject(obj, "")
}

// DecodeDeliveryEnvelope strictly decodes and validates a tri-state delivery envelope.
func DecodeDeliveryEnvelope(raw []byte) (ClaimEvidenceDeliveryEnvelope, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return ClaimEvidenceDeliveryEnvelope{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return ClaimEvidenceDeliveryEnvelope{}, err
	}
	allowed := c3KeySet("schema_version", "delivery_state", "bundle", "transport_metadata", "claim_evidence_ref", "unavailable_reason")
	if err := c3RejectUnknownKeys(obj, "", allowed); err != nil {
		return ClaimEvidenceDeliveryEnvelope{}, err
	}
	schemaVer, err := c3ReqInt64(obj, "", "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		return ClaimEvidenceDeliveryEnvelope{}, newC3Error(C3ReasonInvalidFormat, "schema_version", "expected schema_version 2")
	}
	state, err := c3ReqEnum(obj, "", "delivery_state", "inline", "reference", "unavailable")
	if err != nil {
		return ClaimEvidenceDeliveryEnvelope{}, err
	}
	var env ClaimEvidenceDeliveryEnvelope
	env.SchemaVersion = schemaVer
	env.DeliveryState = state
	if rawBundle, ok := obj["bundle"]; ok && rawBundle != nil {
		bObj, err := c3AsObject(rawBundle, "bundle")
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		bundle, err := decodeEvidenceBundleObject(bObj, "bundle")
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		env.Bundle = &bundle
	}
	if rawMeta, ok := obj["transport_metadata"]; ok && rawMeta != nil {
		mObj, err := c3AsObject(rawMeta, "transport_metadata")
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		meta, err := decodeTransportMetadataObject(mObj, "transport_metadata")
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		env.TransportMetadata = &meta
	}
	if rawRef, ok := obj["claim_evidence_ref"]; ok && rawRef != nil {
		rObj, err := c3AsObject(rawRef, "claim_evidence_ref")
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		ref, err := decodeEvidenceRefObject(rObj, "claim_evidence_ref")
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		env.ClaimEvidenceRef = &ref
	}
	reason, err := c3OptNonBlankString(obj, "", "unavailable_reason", false)
	if err != nil {
		return ClaimEvidenceDeliveryEnvelope{}, err
	}
	env.UnavailableReason = reason

	switch state {
	case "inline":
		if env.Bundle == nil || env.TransportMetadata == nil || env.ClaimEvidenceRef != nil || env.UnavailableReason != nil {
			return ClaimEvidenceDeliveryEnvelope{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "inline requires bundle and transport_metadata only")
		}
		if env.Bundle.AnswerIdentity.Kind != "non_v2" {
			return ClaimEvidenceDeliveryEnvelope{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "Execution V2 forbids inline delivery")
		}
		canon, err := CanonicalC3(*env.Bundle)
		if err != nil {
			return ClaimEvidenceDeliveryEnvelope{}, err
		}
		if env.TransportMetadata.SizeBytes != int64(len(canon)) ||
			env.TransportMetadata.ContentSHA256 != c3SHA256Hex(canon) ||
			env.TransportMetadata.ClaimCount != env.Bundle.ClaimCount ||
			env.TransportMetadata.RowCount != env.Bundle.RowCount {
			return ClaimEvidenceDeliveryEnvelope{}, newC3Error(C3ReasonInvalidFormat, "transport_metadata", "inline transport_metadata does not match canonical bundle")
		}
	case "reference":
		if env.ClaimEvidenceRef == nil || env.Bundle != nil || env.TransportMetadata != nil || env.UnavailableReason != nil {
			return ClaimEvidenceDeliveryEnvelope{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "reference requires claim_evidence_ref only")
		}
	case "unavailable":
		if env.UnavailableReason == nil || env.Bundle != nil || env.TransportMetadata != nil || env.ClaimEvidenceRef != nil {
			return ClaimEvidenceDeliveryEnvelope{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "unavailable requires unavailable_reason only")
		}
	}
	return env, nil
}

// DecodeLegacyUncollectedEnvelope strictly decodes a legacy uncollected wrapper (S6).
func DecodeLegacyUncollectedEnvelope(raw []byte) (LegacyUncollectedEnvelope, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	allowed := c3KeySet("status", "reason", "answer_identity", "source_schema_version")
	if err := c3RejectUnknownKeys(obj, "", allowed); err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	status, err := c3ReqEnum(obj, "", "status", "unverified")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	reason, err := c3ReqEnum(obj, "", "reason", "legacy_not_collected")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	rawID, err := c3RequireKey(obj, "", "answer_identity")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	idObj, err := c3AsObject(rawID, "answer_identity")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	answerID, err := decodeAnswerIdentityObject(idObj, "answer_identity")
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	srcVer, err := c3OptInt64(obj, "", "source_schema_version", 1, false)
	if err != nil {
		return LegacyUncollectedEnvelope{}, err
	}
	if srcVer != nil && *srcVer != 1 {
		return LegacyUncollectedEnvelope{}, newC3Error(C3ReasonInvalidFormat, "source_schema_version", "expected 1 or null")
	}
	return LegacyUncollectedEnvelope{
		Status:              status,
		Reason:              reason,
		AnswerIdentity:      answerID,
		SourceSchemaVersion: srcVer,
	}, nil
}

// DecodeVerificationRequest strictly decodes an initial or recheck request (E3).
func DecodeVerificationRequest(raw []byte) (VerificationRequest, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return VerificationRequest{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return VerificationRequest{}, err
	}
	allowed := c3KeySet("request_kind", "mode", "targets", "supplement", "recheck_of")
	if err := c3RejectUnknownKeys(obj, "", allowed); err != nil {
		return VerificationRequest{}, err
	}
	kind, err := c3ReqEnum(obj, "", "request_kind", "initial", "recheck")
	if err != nil {
		return VerificationRequest{}, err
	}
	mode, err := c3OptEnum(obj, "", "mode", false, "auto", "all", "selected")
	if err != nil {
		return VerificationRequest{}, err
	}
	supplement, err := c3OptBool(obj, "", "supplement", false)
	if err != nil {
		return VerificationRequest{}, err
	}
	recheckOf, err := c3OptID(obj, "", "recheck_of", false)
	if err != nil {
		return VerificationRequest{}, err
	}
	var targets *VerificationTargets
	if rawTargets, ok := obj["targets"]; ok && rawTargets != nil {
		tObj, err := c3AsObject(rawTargets, "targets")
		if err != nil {
			return VerificationRequest{}, err
		}
		tAllowed := c3KeySet("section_ids", "quotes", "claim_ids")
		if err := c3RejectUnknownKeys(tObj, "targets", tAllowed); err != nil {
			return VerificationRequest{}, err
		}
		secIDs, err := c3OptTargetList(tObj, "targets", "section_ids", true)
		if err != nil {
			return VerificationRequest{}, err
		}
		quotes, err := c3OptTargetList(tObj, "targets", "quotes", false)
		if err != nil {
			return VerificationRequest{}, err
		}
		claimIDs, err := c3OptTargetList(tObj, "targets", "claim_ids", true)
		if err != nil {
			return VerificationRequest{}, err
		}
		targets = &VerificationTargets{SectionIDs: secIDs, Quotes: quotes, ClaimIDs: claimIDs}
	}
	switch kind {
	case "initial":
		if recheckOf != nil {
			return VerificationRequest{}, newC3Error(C3ReasonInvalidFormat, "request_kind", "initial request forbids recheck_of")
		}
		if mode == nil {
			return VerificationRequest{}, newC3Error(C3ReasonInvalidFormat, "mode", "initial request requires mode")
		}
		if *mode == "selected" {
			if targets == nil || len(targets.SectionIDs)+len(targets.Quotes)+len(targets.ClaimIDs) == 0 {
				return VerificationRequest{}, newC3Error(C3ReasonInvalidFormat, "targets", "selected mode requires non-empty targets")
			}
		} else if targets != nil && len(targets.SectionIDs)+len(targets.Quotes)+len(targets.ClaimIDs) > 0 {
			return VerificationRequest{}, newC3Error(C3ReasonInvalidFormat, "targets", "targets are only permitted when mode is selected")
		}
	case "recheck":
		if recheckOf == nil || mode != nil || targets != nil || supplement != nil {
			return VerificationRequest{}, newC3Error(C3ReasonInvalidFormat, "request_kind", "recheck request requires recheck_of only")
		}
	}
	return VerificationRequest{
		RequestKind: kind,
		Mode:        mode,
		Targets:     targets,
		Supplement:  supplement,
		RecheckOf:   recheckOf,
	}, nil
}

// DecodeEvidencePage strictly decodes a paginated inventory or detail view and checks page_sha256.
func DecodeEvidencePage(raw []byte) (EvidencePage, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return EvidencePage{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return EvidencePage{}, err
	}
	allowed := c3KeySet("schema_version", "view", "claim_id", "answer_identity", "verification_id", "content_sha256", "view_id", "offset", "limit", "total", "items", "next_cursor", "page_sha256")
	if err := c3RejectUnknownKeys(obj, "", allowed); err != nil {
		return EvidencePage{}, err
	}
	schemaVer, err := c3ReqInt64(obj, "", "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return EvidencePage{}, err
		}
		return EvidencePage{}, newC3Error(C3ReasonInvalidFormat, "schema_version", "expected schema_version 2")
	}
	view, err := c3ReqEnum(obj, "", "view", "inventory", "detail")
	if err != nil {
		return EvidencePage{}, err
	}
	claimID, err := c3OptID(obj, "", "claim_id", false)
	if err != nil {
		return EvidencePage{}, err
	}
	rawID, err := c3RequireKey(obj, "", "answer_identity")
	if err != nil {
		return EvidencePage{}, err
	}
	idObj, err := c3AsObject(rawID, "answer_identity")
	if err != nil {
		return EvidencePage{}, err
	}
	answerID, err := decodeAnswerIdentityObject(idObj, "answer_identity")
	if err != nil {
		return EvidencePage{}, err
	}
	verificationID, err := c3ReqID(obj, "", "verification_id")
	if err != nil {
		return EvidencePage{}, err
	}
	contentSHA, err := c3ReqSHA256(obj, "", "content_sha256")
	if err != nil {
		return EvidencePage{}, err
	}
	viewID, err := c3ReqID(obj, "", "view_id")
	if err != nil {
		return EvidencePage{}, err
	}
	offset, err := c3ReqInt64(obj, "", "offset", 0)
	if err != nil {
		return EvidencePage{}, err
	}
	limit, err := c3ReqInt64(obj, "", "limit", 1)
	if err != nil {
		return EvidencePage{}, err
	}
	total, err := c3ReqInt64(obj, "", "total", 0)
	if err != nil {
		return EvidencePage{}, err
	}
	rawItems, err := c3ReqArray(obj, "", "items")
	if err != nil {
		return EvidencePage{}, err
	}
	nextCursor, err := c3OptNonBlankString(obj, "", "next_cursor", true)
	if err != nil {
		return EvidencePage{}, err
	}
	pageSHA, err := c3ReqSHA256(obj, "", "page_sha256")
	if err != nil {
		return EvidencePage{}, err
	}
	itemCount := int64(len(rawItems))
	if offset > total || itemCount > total-offset {
		return EvidencePage{}, newC3Error(C3ReasonInvalidFormat, "items", "offset + len(items) exceeds total")
	}
	if (total-offset == itemCount) != (nextCursor == nil) {
		return EvidencePage{}, newC3Error(C3ReasonInvalidFormat, "next_cursor", "next_cursor must be null iff offset + len(items) == total")
	}

	page := EvidencePage{
		SchemaVersion:  schemaVer,
		View:           view,
		ClaimID:        claimID,
		AnswerIdentity: answerID,
		VerificationID: verificationID,
		ContentSHA256:  contentSHA,
		ViewID:         viewID,
		Offset:         offset,
		Limit:          limit,
		Total:          total,
		NextCursor:     nextCursor,
		PageSHA256:     pageSHA,
	}
	if view == "inventory" {
		if claimID != nil {
			return EvidencePage{}, newC3Error(C3ReasonInvalidFormat, "claim_id", "inventory page forbids claim_id")
		}
		items := make([]C3ClaimInventoryItem, 0, len(rawItems))
		for i, rawItem := range rawItems {
			itemPath := fmt.Sprintf("items[%d]", i)
			iObj, err := c3AsObject(rawItem, itemPath)
			if err != nil {
				return EvidencePage{}, err
			}
			item, err := decodeClaimInventoryItem(iObj, itemPath)
			if err != nil {
				return EvidencePage{}, err
			}
			items = append(items, item)
		}
		page.InventoryItems = items
	} else {
		if claimID == nil {
			return EvidencePage{}, newC3Error(C3ReasonInvalidFormat, "claim_id", "detail page requires claim_id")
		}
		items := make([]C3ClaimEvidenceRow, 0, len(rawItems))
		for i, rawItem := range rawItems {
			itemPath := fmt.Sprintf("items[%d]", i)
			iObj, err := c3AsObject(rawItem, itemPath)
			if err != nil {
				return EvidencePage{}, err
			}
			item, err := decodeClaimEvidenceRow(iObj, itemPath)
			if err != nil {
				return EvidencePage{}, err
			}
			if item.ClaimID != *claimID {
				return EvidencePage{}, newC3Error(C3ReasonIdentifierConflict, c3JoinPath(itemPath, "claim_id"), "detail row claim_id does not match page claim_id")
			}
			items = append(items, item)
		}
		page.EvidenceItems = items
	}

	withoutSHA := make(map[string]any, len(obj)-1)
	for k, v := range obj {
		if k != "page_sha256" {
			withoutSHA[k] = v
		}
	}
	canon, err := CanonicalC3(withoutSHA)
	if err != nil {
		return EvidencePage{}, err
	}
	if c3SHA256Hex(canon) != pageSHA {
		return EvidencePage{}, newC3Error(C3ReasonInvalidFormat, "page_sha256", "page_sha256 does not match canonical page digest")
	}
	return page, nil
}

// DecodeViewRenewalResult strictly decodes a ViewRenewalResult payload.
func DecodeViewRenewalResult(raw []byte) (ViewRenewalResult, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return ViewRenewalResult{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return ViewRenewalResult{}, err
	}
	allowed := c3KeySet("schema_version", "verification_id", "claim_evidence_ref", "redacted_material_count", "missing_material_reasons")
	if err := c3RejectUnknownKeys(obj, "", allowed); err != nil {
		return ViewRenewalResult{}, err
	}
	schemaVer, err := c3ReqInt64(obj, "", "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return ViewRenewalResult{}, err
		}
		return ViewRenewalResult{}, newC3Error(C3ReasonInvalidFormat, "schema_version", "expected schema_version 2")
	}
	verificationID, err := c3ReqID(obj, "", "verification_id")
	if err != nil {
		return ViewRenewalResult{}, err
	}
	rawRef, err := c3RequireKey(obj, "", "claim_evidence_ref")
	if err != nil {
		return ViewRenewalResult{}, err
	}
	rObj, err := c3AsObject(rawRef, "claim_evidence_ref")
	if err != nil {
		return ViewRenewalResult{}, err
	}
	ref, err := decodeEvidenceRefObject(rObj, "claim_evidence_ref")
	if err != nil {
		return ViewRenewalResult{}, err
	}
	if ref.VerificationID != verificationID {
		return ViewRenewalResult{}, newC3Error(C3ReasonIdentifierConflict, "claim_evidence_ref.verification_id", "renewed ref verification_id mismatch")
	}
	redactedCount, err := c3ReqInt64(obj, "", "redacted_material_count", 0)
	if err != nil {
		return ViewRenewalResult{}, err
	}
	reasons, err := c3ReqStringArray(obj, "", "missing_material_reasons", true, false)
	if err != nil {
		return ViewRenewalResult{}, err
	}
	return ViewRenewalResult{
		SchemaVersion:          schemaVer,
		VerificationID:         verificationID,
		ClaimEvidenceRef:       ref,
		RedactedMaterialCount:  redactedCount,
		MissingMaterialReasons: reasons,
	}, nil
}

// DecodeReviewVerificationBinding strictly decodes a draft approval binding (E2).
func DecodeReviewVerificationBinding(raw []byte) (ReviewVerificationBinding, error) {
	parsed, err := DecodeStrictC3JSON(raw, "root")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	allowed := c3KeySet("schema_version", "answer_identity", "verification_id", "answer_sha256", "delivery_state", "claim_evidence_ref", "unavailable_reason", "verification_status", "incomplete_reason")
	if err := c3RejectUnknownKeys(obj, "", allowed); err != nil {
		return ReviewVerificationBinding{}, err
	}
	schemaVer, err := c3ReqInt64(obj, "", "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return ReviewVerificationBinding{}, err
		}
		return ReviewVerificationBinding{}, newC3Error(C3ReasonInvalidFormat, "schema_version", "expected schema_version 2")
	}
	rawID, err := c3RequireKey(obj, "", "answer_identity")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	idObj, err := c3AsObject(rawID, "answer_identity")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	answerID, err := decodeAnswerIdentityObject(idObj, "answer_identity")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	verificationID, err := c3ReqID(obj, "", "verification_id")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	answerSHA, err := c3ReqSHA256(obj, "", "answer_sha256")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	if answerSHA != answerID.AnswerSHA256 {
		return ReviewVerificationBinding{}, newC3Error(C3ReasonIdentifierConflict, "answer_sha256", "answer_sha256 does not match answer_identity.answer_sha256")
	}
	deliveryState, err := c3ReqEnum(obj, "", "delivery_state", "inline", "reference", "unavailable")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	var ref *EvidenceRef
	if rawRef, ok := obj["claim_evidence_ref"]; ok && rawRef != nil {
		rObj, err := c3AsObject(rawRef, "claim_evidence_ref")
		if err != nil {
			return ReviewVerificationBinding{}, err
		}
		decodedRef, err := decodeEvidenceRefObject(rObj, "claim_evidence_ref")
		if err != nil {
			return ReviewVerificationBinding{}, err
		}
		ref = &decodedRef
	}
	unavailableReason, err := c3OptNonBlankString(obj, "", "unavailable_reason", false)
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	verStatus, err := c3ReqEnum(obj, "", "verification_status", "not_requested", "running", "complete", "incomplete")
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	incompleteReason, err := c3OptNonBlankString(obj, "", "incomplete_reason", false)
	if err != nil {
		return ReviewVerificationBinding{}, err
	}
	if verStatus == "incomplete" && incompleteReason == nil {
		return ReviewVerificationBinding{}, newC3Error(C3ReasonInvalidFormat, "incomplete_reason", "incomplete verification requires incomplete_reason")
	}
	switch deliveryState {
	case "inline":
		if answerID.Kind == "v2" {
			return ReviewVerificationBinding{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "Execution V2 forbids inline review binding")
		}
		if ref != nil || unavailableReason != nil {
			return ReviewVerificationBinding{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "inline binding forbids ref and unavailable_reason")
		}
	case "reference":
		if ref == nil || unavailableReason != nil {
			return ReviewVerificationBinding{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "reference binding requires claim_evidence_ref only")
		}
		if ref.VerificationID != verificationID {
			return ReviewVerificationBinding{}, newC3Error(C3ReasonIdentifierConflict, "claim_evidence_ref.verification_id", "ref verification_id mismatch")
		}
		if !c3AnswerIdentityEqual(ref.AnswerIdentity, answerID) {
			return ReviewVerificationBinding{}, newC3Error(C3ReasonIdentifierConflict, "claim_evidence_ref.answer_identity", "ref answer_identity mismatch")
		}
	case "unavailable":
		if unavailableReason == nil || ref != nil {
			return ReviewVerificationBinding{}, newC3Error(C3ReasonInvalidFormat, "delivery_state", "unavailable binding requires unavailable_reason only")
		}
	}
	return ReviewVerificationBinding{
		SchemaVersion:      schemaVer,
		AnswerIdentity:     answerID,
		VerificationID:     verificationID,
		AnswerSHA256:       answerSHA,
		DeliveryState:      deliveryState,
		ClaimEvidenceRef:   ref,
		UnavailableReason:  unavailableReason,
		VerificationStatus: verStatus,
		IncompleteReason:   incompleteReason,
	}, nil
}

// DecodeClaimExportJSONL strictly decodes and validates a multi-line Web JSONL export.
func DecodeClaimExportJSONL(raw []byte) ([]ClaimExportRecord, error) {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return nil, newC3Error(C3ReasonInvalidFormat, "root", "UTF-8 BOM is forbidden")
	}
	if !utf8.Valid(raw) {
		return nil, newC3Error(C3ReasonInvalidFormat, "root", "JSONL export is not valid UTF-8")
	}
	trimmed := bytes.TrimSuffix(raw, []byte("\n"))
	if len(trimmed) == 0 {
		return nil, newC3Error(C3ReasonInvalidFormat, "root", "JSONL export is empty")
	}
	rawLines := bytes.Split(trimmed, []byte("\n"))
	type lineEntry struct {
		obj       map[string]any
		recordSeq int64
		lineSeq   int64
		lineType  string
	}
	var groups [][]lineEntry
	var expectedSeq int64
	for i, lineBytes := range rawLines {
		lineBytes = bytes.TrimSuffix(lineBytes, []byte("\r"))
		if len(lineBytes) == 0 {
			return nil, newC3Error(C3ReasonInvalidFormat, "root", "blank line at line %d", i+1)
		}
		parsed, err := DecodeStrictC3JSON(lineBytes, "root")
		if err != nil {
			return nil, err
		}
		obj, err := c3AsObject(parsed, "root")
		if err != nil {
			return nil, err
		}
		recSeq, err := c3ReqInt64(obj, "", "record_seq", 1)
		if err != nil {
			return nil, err
		}
		lineSeq, err := c3ReqInt64(obj, "", "line_seq", 1)
		if err != nil {
			return nil, err
		}
		lineType, err := c3ReqEnum(obj, "", "line_type", "header", "claim", "evidence", "end")
		if err != nil {
			return nil, err
		}
		entry := lineEntry{obj: obj, recordSeq: recSeq, lineSeq: lineSeq, lineType: lineType}
		if len(groups) == 0 {
			if recSeq != 1 {
				return nil, newC3Error(C3ReasonInvalidFormat, "record_seq", "export must start at record_seq 1, got %d", recSeq)
			}
			expectedSeq = 1
			groups = append(groups, []lineEntry{entry})
			continue
		}
		if recSeq == expectedSeq {
			groups[len(groups)-1] = append(groups[len(groups)-1], entry)
			continue
		}
		if expectedSeq < math.MaxInt64 && recSeq == expectedSeq+1 {
			expectedSeq = recSeq
			groups = append(groups, []lineEntry{entry})
			continue
		}
		return nil, newC3Error(C3ReasonInvalidFormat, "record_seq", "non-contiguous or interleaved record_seq %d", recSeq)
	}
	records := make([]ClaimExportRecord, 0, len(groups))
	for groupIdx, entries := range groups {
		seq := int64(groupIdx + 1)
		if len(entries) < 2 {
			return nil, newC3Error(C3ReasonInvalidFormat, "record_seq", "incomplete record_seq %d", seq)
		}
		for idx, entry := range entries {
			if entry.lineSeq != int64(idx+1) {
				return nil, newC3Error(C3ReasonInvalidFormat, "line_seq", "non-contiguous line_seq in record %d", seq)
			}
		}
		if entries[0].lineType != "header" {
			return nil, newC3Error(C3ReasonInvalidFormat, "line_type", "record %d must start with header", seq)
		}
		if entries[len(entries)-1].lineType != "end" {
			return nil, newC3Error(C3ReasonInvalidFormat, "line_type", "record %d must end with end", seq)
		}
		header, err := decodeExportHeaderLine(entries[0].obj)
		if err != nil {
			return nil, err
		}
		end, err := decodeExportEndLine(entries[len(entries)-1].obj)
		if err != nil {
			return nil, err
		}
		if header.BatchID != end.BatchID ||
			!c3PtrStrEqual(header.VerificationID, end.VerificationID) ||
			header.ProvenanceScope != end.ProvenanceScope ||
			header.BundleState != end.BundleState ||
			header.ClaimCount != end.ClaimCount ||
			header.RowCount != end.RowCount ||
			!c3PtrStrEqual(header.ContentSHA256, end.ContentSHA256) {
			return nil, newC3Error(C3ReasonInvalidFormat, "end", "header and end metadata disagree in record %d", seq)
		}
		claims := make([]C3ClaimInventoryItem, 0)
		evidence := make([]C3ClaimEvidenceRow, 0)
		sawEvidence := false
		for _, entry := range entries[1 : len(entries)-1] {
			switch entry.lineType {
			case "claim":
				if header.BundleState != "present" {
					return nil, newC3Error(C3ReasonInvalidFormat, "claim.bundle_state", "claim line forbidden when bundle_state is %q", header.BundleState)
				}
				if sawEvidence {
					return nil, newC3Error(C3ReasonInvalidFormat, "line_type", "claim line appeared after evidence line")
				}
				claim, err := decodeExportClaimLine(entry.obj, header)
				if err != nil {
					return nil, err
				}
				claims = append(claims, claim)
			case "evidence":
				if header.BundleState != "present" {
					return nil, newC3Error(C3ReasonInvalidFormat, "evidence.bundle_state", "evidence line forbidden when bundle_state is %q", header.BundleState)
				}
				sawEvidence = true
				row, err := decodeExportEvidenceLine(entry.obj, header)
				if err != nil {
					return nil, err
				}
				evidence = append(evidence, row)
			default:
				return nil, newC3Error(C3ReasonInvalidFormat, "line_type", "unexpected middle line type %q", entry.lineType)
			}
		}
		if int64(len(claims)) != header.ClaimCount || int64(len(evidence)) != header.RowCount {
			return nil, newC3Error(C3ReasonInvalidFormat, "counts", "claim/evidence line counts do not match header counts")
		}
		if end.LineCount != 2+header.ClaimCount+header.RowCount || end.LineCount != int64(len(entries)) {
			return nil, newC3Error(C3ReasonInvalidFormat, "counts", "line_count does not match record lines")
		}
		if header.BundleState == "present" {
			if err := validateClaimEvidenceTables(*header.RecordKind, claims, evidence, "claim.claim", "evidence.evidence", false); err != nil {
				return nil, err
			}
		}
		records = append(records, ClaimExportRecord{
			BatchID:     header.BatchID,
			RecordSeq:   seq,
			BundleState: header.BundleState,
			LineCount:   len(entries),
			Header:      header,
			Claims:      claims,
			Evidence:    evidence,
			End:         end,
		})
	}
	return records, nil
}

func decodeAnswerIdentityObject(obj map[string]any, path string) (C3AnswerIdentity, error) {
	kind, err := c3ReqEnum(obj, path, "kind", "v2", "non_v2")
	if err != nil {
		return C3AnswerIdentity{}, err
	}
	if kind == "v2" {
		allowed := c3KeySet("kind", "execution_id", "message_id", "output_revision", "answer_sha256")
		if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
			return C3AnswerIdentity{}, err
		}
		execID, err := c3ReqID(obj, path, "execution_id")
		if err != nil {
			return C3AnswerIdentity{}, err
		}
		msgID, err := c3ReqID(obj, path, "message_id")
		if err != nil {
			return C3AnswerIdentity{}, err
		}
		rev, err := c3ReqInt64(obj, path, "output_revision", 0)
		if err != nil {
			return C3AnswerIdentity{}, err
		}
		sha, err := c3ReqSHA256(obj, path, "answer_sha256")
		if err != nil {
			return C3AnswerIdentity{}, err
		}
		return C3AnswerIdentity{Kind: kind, ExecutionID: execID, MessageID: msgID, OutputRevision: &rev, AnswerSHA256: sha}, nil
	}
	allowed := c3KeySet("kind", "answer_id", "answer_sha256")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3AnswerIdentity{}, err
	}
	ansID, err := c3ReqID(obj, path, "answer_id")
	if err != nil {
		return C3AnswerIdentity{}, err
	}
	sha, err := c3ReqSHA256(obj, path, "answer_sha256")
	if err != nil {
		return C3AnswerIdentity{}, err
	}
	return C3AnswerIdentity{Kind: kind, AnswerID: ansID, AnswerSHA256: sha}, nil
}

func decodeTransportMetadataObject(obj map[string]any, path string) (InlineTransportMetadata, error) {
	allowed := c3KeySet("size_bytes", "content_sha256", "claim_count", "row_count", "view_id")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return InlineTransportMetadata{}, err
	}
	sizeBytes, err := c3ReqInt64(obj, path, "size_bytes", 0)
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	contentSHA, err := c3ReqSHA256(obj, path, "content_sha256")
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	claimCount, err := c3ReqInt64(obj, path, "claim_count", 0)
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	rowCount, err := c3ReqInt64(obj, path, "row_count", 0)
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	viewID, err := c3ReqID(obj, path, "view_id")
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	return InlineTransportMetadata{SizeBytes: sizeBytes, ContentSHA256: contentSHA, ClaimCount: claimCount, RowCount: rowCount, ViewID: viewID}, nil
}

func decodeEvidenceRefObject(obj map[string]any, path string) (EvidenceRef, error) {
	allowed := c3KeySet("kind", "id", "artifact_type", "schema_version", "answer_identity", "verification_id", "view_id", "claim_count", "row_count", "size_bytes", "content_sha256")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return EvidenceRef{}, err
	}
	kind, err := c3ReqEnum(obj, path, "kind", "artifact")
	if err != nil {
		return EvidenceRef{}, err
	}
	id, err := c3ReqID(obj, path, "id")
	if err != nil {
		return EvidenceRef{}, err
	}
	artifactType, err := c3ReqEnum(obj, path, "artifact_type", "claim_evidence")
	if err != nil {
		return EvidenceRef{}, err
	}
	schemaVer, err := c3ReqInt64(obj, path, "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return EvidenceRef{}, err
		}
		return EvidenceRef{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "schema_version"), "expected schema_version 2")
	}
	rawID, err := c3RequireKey(obj, path, "answer_identity")
	if err != nil {
		return EvidenceRef{}, err
	}
	idPath := c3JoinPath(path, "answer_identity")
	idObj, err := c3AsObject(rawID, idPath)
	if err != nil {
		return EvidenceRef{}, err
	}
	answerID, err := decodeAnswerIdentityObject(idObj, idPath)
	if err != nil {
		return EvidenceRef{}, err
	}
	verificationID, err := c3ReqID(obj, path, "verification_id")
	if err != nil {
		return EvidenceRef{}, err
	}
	viewID, err := c3ReqID(obj, path, "view_id")
	if err != nil {
		return EvidenceRef{}, err
	}
	claimCount, err := c3ReqInt64(obj, path, "claim_count", 0)
	if err != nil {
		return EvidenceRef{}, err
	}
	rowCount, err := c3ReqInt64(obj, path, "row_count", 0)
	if err != nil {
		return EvidenceRef{}, err
	}
	sizeBytes, err := c3ReqInt64(obj, path, "size_bytes", 0)
	if err != nil {
		return EvidenceRef{}, err
	}
	contentSHA, err := c3ReqSHA256(obj, path, "content_sha256")
	if err != nil {
		return EvidenceRef{}, err
	}
	return EvidenceRef{
		Kind:           kind,
		ID:             id,
		ArtifactType:   artifactType,
		SchemaVersion:  schemaVer,
		AnswerIdentity: answerID,
		VerificationID: verificationID,
		ViewID:         viewID,
		ClaimCount:     claimCount,
		RowCount:       rowCount,
		SizeBytes:      sizeBytes,
		ContentSHA256:  contentSHA,
	}, nil
}

func decodeEvidenceBundleObject(obj map[string]any, path string) (EvidenceBundle, error) {
	allowed := c3KeySet("schema_version", "answer_identity", "verification_id", "record_kind", "parent_verification_id", "scope_summary", "inventory_status", "verification_status", "incomplete_reason", "claim_count", "row_count", "material_summary", "claim_inventory", "claim_evidence")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return EvidenceBundle{}, err
	}
	schemaVer, err := c3ReqInt64(obj, path, "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return EvidenceBundle{}, err
		}
		return EvidenceBundle{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "schema_version"), "expected schema_version 2")
	}
	rawID, err := c3RequireKey(obj, path, "answer_identity")
	if err != nil {
		return EvidenceBundle{}, err
	}
	idPath := c3JoinPath(path, "answer_identity")
	idObj, err := c3AsObject(rawID, idPath)
	if err != nil {
		return EvidenceBundle{}, err
	}
	answerID, err := decodeAnswerIdentityObject(idObj, idPath)
	if err != nil {
		return EvidenceBundle{}, err
	}
	verificationID, err := c3ReqID(obj, path, "verification_id")
	if err != nil {
		return EvidenceBundle{}, err
	}
	recordKind, err := c3ReqEnum(obj, path, "record_kind", "initial", "supplement", "recheck")
	if err != nil {
		return EvidenceBundle{}, err
	}
	parentVerID, err := c3OptID(obj, path, "parent_verification_id", true)
	if err != nil {
		return EvidenceBundle{}, err
	}
	scopeSummary, err := c3ReqNonBlankString(obj, path, "scope_summary")
	if err != nil {
		return EvidenceBundle{}, err
	}
	invStatus, err := c3ReqEnum(obj, path, "inventory_status", "complete", "incomplete", "not_collected")
	if err != nil {
		return EvidenceBundle{}, err
	}
	verStatus, err := c3ReqEnum(obj, path, "verification_status", "not_requested", "running", "complete", "incomplete")
	if err != nil {
		return EvidenceBundle{}, err
	}
	incompleteReason, err := c3OptNonBlankString(obj, path, "incomplete_reason", true)
	if err != nil {
		return EvidenceBundle{}, err
	}
	if err := validateRecordLineage(path, recordKind, verificationID, parentVerID, invStatus, verStatus, incompleteReason); err != nil {
		return EvidenceBundle{}, err
	}
	claimCount, err := c3ReqInt64(obj, path, "claim_count", 0)
	if err != nil {
		return EvidenceBundle{}, err
	}
	rowCount, err := c3ReqInt64(obj, path, "row_count", 0)
	if err != nil {
		return EvidenceBundle{}, err
	}
	rawMaterials, err := c3ReqArray(obj, path, "material_summary")
	if err != nil {
		return EvidenceBundle{}, err
	}
	materials := make([]C3MaterialSummaryEntry, 0, len(rawMaterials))
	for i, rm := range rawMaterials {
		mPath := c3JoinPath(path, fmt.Sprintf("material_summary[%d]", i))
		mObj, err := c3AsObject(rm, mPath)
		if err != nil {
			return EvidenceBundle{}, err
		}
		mat, err := decodeMaterialSummaryEntry(mObj, mPath)
		if err != nil {
			return EvidenceBundle{}, err
		}
		materials = append(materials, mat)
	}
	rawClaims, err := c3ReqArray(obj, path, "claim_inventory")
	if err != nil {
		return EvidenceBundle{}, err
	}
	claims := make([]C3ClaimInventoryItem, 0, len(rawClaims))
	for i, rc := range rawClaims {
		cPath := c3JoinPath(path, fmt.Sprintf("claim_inventory[%d]", i))
		cObj, err := c3AsObject(rc, cPath)
		if err != nil {
			return EvidenceBundle{}, err
		}
		item, err := decodeClaimInventoryItem(cObj, cPath)
		if err != nil {
			return EvidenceBundle{}, err
		}
		claims = append(claims, item)
	}
	rawRows, err := c3ReqArray(obj, path, "claim_evidence")
	if err != nil {
		return EvidenceBundle{}, err
	}
	if claimCount != int64(len(claims)) {
		return EvidenceBundle{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "claim_count"), "claim_count %d != len(claim_inventory) %d", claimCount, len(claims))
	}
	if rowCount != int64(len(rawRows)) {
		return EvidenceBundle{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "row_count"), "row_count %d != len(claim_evidence) %d", rowCount, len(rawRows))
	}
	rows := make([]C3ClaimEvidenceRow, 0, len(rawRows))
	for i, rr := range rawRows {
		rPath := c3JoinPath(path, fmt.Sprintf("claim_evidence[%d]", i))
		rObj, err := c3AsObject(rr, rPath)
		if err != nil {
			return EvidenceBundle{}, err
		}
		row, err := decodeClaimEvidenceRow(rObj, rPath)
		if err != nil {
			return EvidenceBundle{}, err
		}
		rows = append(rows, row)
	}
	if err := validateClaimEvidenceTables(recordKind, claims, rows, c3JoinPath(path, "claim_inventory"), c3JoinPath(path, "claim_evidence"), true); err != nil {
		return EvidenceBundle{}, err
	}
	return EvidenceBundle{
		SchemaVersion:        schemaVer,
		AnswerIdentity:       answerID,
		VerificationID:       verificationID,
		RecordKind:           recordKind,
		ParentVerificationID: parentVerID,
		ScopeSummary:         scopeSummary,
		InventoryStatus:      invStatus,
		VerificationStatus:   verStatus,
		IncompleteReason:     incompleteReason,
		ClaimCount:           claimCount,
		RowCount:             rowCount,
		MaterialSummary:      materials,
		ClaimInventory:       claims,
		ClaimEvidence:        rows,
	}, nil
}

func decodeMaterialSummaryEntry(obj map[string]any, path string) (C3MaterialSummaryEntry, error) {
	allowed := c3KeySet("doc_id", "version", "version_source", "version_byte_length", "material_type", "source_channels", "acquisition_scope")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	docID, err := c3ReqNonBlankString(obj, path, "doc_id")
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	if len([]rune(docID)) > 256 {
		return C3MaterialSummaryEntry{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "doc_id"), "doc_id exceeds 256 code points")
	}
	ver, err := c3OptNonBlankString(obj, path, "version", true)
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	if ver != nil && len([]rune(*ver)) > 256 {
		return C3MaterialSummaryEntry{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version"), "version exceeds 256 code points")
	}
	verSrc, err := c3OptEnum(obj, path, "version_source", true, "upstream", "content_hash")
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	verLen, err := c3OptInt64(obj, path, "version_byte_length", 1, true)
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	if err := c3ValidateVersionTriplet(ver, verSrc, verLen, path); err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	matType, err := c3ReqEnum(obj, path, "material_type", "paper", "preprint", "patent", "book", "database_annotation", "uploaded_document")
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	channels, err := c3ReqStringArray(obj, path, "source_channels", false, false)
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	for i, ch := range channels {
		if err := c3CheckEnum(ch, c3JoinPath(path, fmt.Sprintf("source_channels[%d]", i)), "retrieval", "upload", "database", "supplement"); err != nil {
			return C3MaterialSummaryEntry{}, err
		}
	}
	acqScope, err := c3ReqEnum(obj, path, "acquisition_scope", "full_text", "excerpt", "metadata_only")
	if err != nil {
		return C3MaterialSummaryEntry{}, err
	}
	return C3MaterialSummaryEntry{
		DocID:             docID,
		Version:           ver,
		VersionSource:     verSrc,
		VersionByteLength: verLen,
		MaterialType:      matType,
		SourceChannels:    channels,
		AcquisitionScope:  acqScope,
	}, nil
}

func decodeClaimInventoryItem(obj map[string]any, path string) (C3ClaimInventoryItem, error) {
	allowed := c3KeySet("claim_id", "text", "qualifiers", "in_target_scope", "scope_status", "check_status", "has_conflict", "incomplete_reason", "parent_binding", "occurrences")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3ClaimInventoryItem{}, err
	}
	claimID, err := c3ReqID(obj, path, "claim_id")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	text, err := c3ReqNonBlankString(obj, path, "text")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	qualifiers, err := c3ReqStringArray(obj, path, "qualifiers", true, false)
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	inTargetScope, err := c3ReqBool(obj, path, "in_target_scope")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	scopeStatus, err := c3ReqEnum(obj, path, "scope_status", "in_scope", "out_of_scope")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	checkStatus, err := c3ReqEnum(obj, path, "check_status", "not_requested", "out_of_scope", "running", "complete", "incomplete", "no_checkable_material")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	hasConflict, err := c3ReqBool(obj, path, "has_conflict")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	incompleteReason, err := c3OptNonBlankString(obj, path, "incomplete_reason", true)
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	if (scopeStatus == "in_scope") != inTargetScope {
		return C3ClaimInventoryItem{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "scope_status"), "scope_status disagrees with in_target_scope")
	}
	if (scopeStatus == "out_of_scope") != (checkStatus == "out_of_scope") {
		return C3ClaimInventoryItem{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "check_status"), "out_of_scope status mismatch")
	}
	if (checkStatus == "incomplete" || checkStatus == "no_checkable_material") && incompleteReason == nil {
		return C3ClaimInventoryItem{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "incomplete_reason"), "check_status %q requires incomplete_reason", checkStatus)
	}
	var parentBinding *C3ParentClaimBinding
	if rawPB, ok := obj["parent_binding"]; ok && rawPB != nil {
		pbPath := c3JoinPath(path, "parent_binding")
		pbObj, err := c3AsObject(rawPB, pbPath)
		if err != nil {
			return C3ClaimInventoryItem{}, err
		}
		pb, err := decodeParentClaimBinding(pbObj, pbPath)
		if err != nil {
			return C3ClaimInventoryItem{}, err
		}
		parentBinding = &pb
	}
	rawOccs, err := c3ReqArray(obj, path, "occurrences")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	if len(rawOccs) == 0 {
		return C3ClaimInventoryItem{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "occurrences"), "occurrences must not be empty")
	}
	occs := make([]C3ClaimOccurrence, 0, len(rawOccs))
	for i, ro := range rawOccs {
		oPath := c3JoinPath(path, fmt.Sprintf("occurrences[%d]", i))
		oObj, err := c3AsObject(ro, oPath)
		if err != nil {
			return C3ClaimInventoryItem{}, err
		}
		occ, err := decodeClaimOccurrence(oObj, oPath)
		if err != nil {
			return C3ClaimInventoryItem{}, err
		}
		occs = append(occs, occ)
	}
	return C3ClaimInventoryItem{
		ClaimID:          claimID,
		Text:             text,
		Qualifiers:       qualifiers,
		InTargetScope:    inTargetScope,
		ScopeStatus:      scopeStatus,
		CheckStatus:      checkStatus,
		HasConflict:      hasConflict,
		IncompleteReason: incompleteReason,
		ParentBinding:    parentBinding,
		Occurrences:      occs,
	}, nil
}

func decodeParentClaimBinding(obj map[string]any, path string) (C3ParentClaimBinding, error) {
	allowed := c3KeySet("parent_claim_id", "selected_occurrence_ids", "answer_sha256")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3ParentClaimBinding{}, err
	}
	parentClaimID, err := c3ReqID(obj, path, "parent_claim_id")
	if err != nil {
		return C3ParentClaimBinding{}, err
	}
	occIDs, err := c3ReqStringArray(obj, path, "selected_occurrence_ids", false, true)
	if err != nil {
		return C3ParentClaimBinding{}, err
	}
	seen := make(map[string]struct{}, len(occIDs))
	for _, id := range occIDs {
		if _, dup := seen[id]; dup {
			return C3ParentClaimBinding{}, newC3Error(C3ReasonIdentifierConflict, c3JoinPath(path, "selected_occurrence_ids"), "duplicate selected occurrence_id %q", id)
		}
		seen[id] = struct{}{}
	}
	ansSHA, err := c3ReqSHA256(obj, path, "answer_sha256")
	if err != nil {
		return C3ParentClaimBinding{}, err
	}
	return C3ParentClaimBinding{
		ParentClaimID:         parentClaimID,
		SelectedOccurrenceIDs: occIDs,
		AnswerSHA256:          ansSHA,
	}, nil
}

func decodeClaimOccurrence(obj map[string]any, path string) (C3ClaimOccurrence, error) {
	allowed := c3KeySet("occurrence_id", "quote", "context", "start", "end", "section_id", "candidate_locators", "original_citations")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3ClaimOccurrence{}, err
	}
	occID, err := c3ReqID(obj, path, "occurrence_id")
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	quote, err := c3ReqNonBlankString(obj, path, "quote")
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	context, err := c3ReqString(obj, path, "context")
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	start, err := c3ReqInt64(obj, path, "start", 0)
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	end, err := c3ReqInt64(obj, path, "end", 1)
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	contextRunes := []rune(context)
	if end <= start || end > int64(len(contextRunes)) || string(contextRunes[start:end]) != quote {
		return C3ClaimOccurrence{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "quote"), "quote does not match context Unicode code-point span [%d,%d)", start, end)
	}
	sectionID, err := c3OptID(obj, path, "section_id", true)
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	rawCands, err := c3ReqArray(obj, path, "candidate_locators")
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	cands := make([]C3CandidateLocator, 0, len(rawCands))
	for i, rc := range rawCands {
		clPath := c3JoinPath(path, fmt.Sprintf("candidate_locators[%d]", i))
		clObj, err := c3AsObject(rc, clPath)
		if err != nil {
			return C3ClaimOccurrence{}, err
		}
		cl, err := decodeCandidateLocator(clObj, clPath)
		if err != nil {
			return C3ClaimOccurrence{}, err
		}
		cands = append(cands, cl)
	}
	rawCites, err := c3ReqArray(obj, path, "original_citations")
	if err != nil {
		return C3ClaimOccurrence{}, err
	}
	cites := make([]C3OriginalCitationCheck, 0, len(rawCites))
	for i, rc := range rawCites {
		ocPath := c3JoinPath(path, fmt.Sprintf("original_citations[%d]", i))
		ocObj, err := c3AsObject(rc, ocPath)
		if err != nil {
			return C3ClaimOccurrence{}, err
		}
		oc, err := decodeOriginalCitationCheck(ocObj, ocPath)
		if err != nil {
			return C3ClaimOccurrence{}, err
		}
		cites = append(cites, oc)
	}
	return C3ClaimOccurrence{
		OccurrenceID:      occID,
		Quote:             quote,
		Context:           context,
		Start:             start,
		End:               end,
		SectionID:         sectionID,
		CandidateLocators: cands,
		OriginalCitations: cites,
	}, nil
}

func decodeCandidateLocator(obj map[string]any, path string) (C3CandidateLocator, error) {
	allowed := c3KeySet("doc_id", "version", "version_source", "version_byte_length", "locator", "status")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3CandidateLocator{}, err
	}
	docID, err := c3ReqNonBlankString(obj, path, "doc_id")
	if err != nil {
		return C3CandidateLocator{}, err
	}
	if len([]rune(docID)) > 256 {
		return C3CandidateLocator{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "doc_id"), "doc_id exceeds 256 code points")
	}
	ver, err := c3OptNonBlankString(obj, path, "version", true)
	if err != nil {
		return C3CandidateLocator{}, err
	}
	if ver != nil && len([]rune(*ver)) > 256 {
		return C3CandidateLocator{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version"), "version exceeds 256 code points")
	}
	verSrc, err := c3OptEnum(obj, path, "version_source", true, "upstream", "content_hash")
	if err != nil {
		return C3CandidateLocator{}, err
	}
	verLen, err := c3OptInt64(obj, path, "version_byte_length", 1, true)
	if err != nil {
		return C3CandidateLocator{}, err
	}
	if err := c3ValidateVersionTriplet(ver, verSrc, verLen, path); err != nil {
		return C3CandidateLocator{}, err
	}
	locator, err := c3ReqNonBlankString(obj, path, "locator")
	if err != nil {
		return C3CandidateLocator{}, err
	}
	if len([]rune(locator)) > 512 {
		return C3CandidateLocator{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "locator"), "locator exceeds 512 code points")
	}
	status, err := c3ReqEnum(obj, path, "status", "candidate", "unverified")
	if err != nil {
		return C3CandidateLocator{}, err
	}
	return C3CandidateLocator{
		DocID:             docID,
		Version:           ver,
		VersionSource:     verSrc,
		VersionByteLength: verLen,
		Locator:           locator,
		Status:            status,
	}, nil
}

func decodeOriginalCitationCheck(obj map[string]any, path string) (C3OriginalCitationCheck, error) {
	allowed := c3KeySet("citation_ref", "doc_id", "version", "version_source", "version_byte_length", "accessibility", "inaccessible_reason", "relation")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3OriginalCitationCheck{}, err
	}
	citeRef, err := c3ReqNonBlankString(obj, path, "citation_ref")
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	if len([]rune(citeRef)) > 128 {
		return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "citation_ref"), "citation_ref exceeds 128 code points")
	}
	docID, err := c3ReqNonBlankString(obj, path, "doc_id")
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	if len([]rune(docID)) > 256 {
		return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "doc_id"), "doc_id exceeds 256 code points")
	}
	ver, err := c3OptNonBlankString(obj, path, "version", true)
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	if ver != nil && len([]rune(*ver)) > 256 {
		return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version"), "version exceeds 256 code points")
	}
	verSrc, err := c3OptEnum(obj, path, "version_source", true, "upstream", "content_hash")
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	verLen, err := c3OptInt64(obj, path, "version_byte_length", 1, true)
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	if err := c3ValidateVersionTriplet(ver, verSrc, verLen, path); err != nil {
		return C3OriginalCitationCheck{}, err
	}
	accessibility, err := c3ReqEnum(obj, path, "accessibility", "accessible", "inaccessible", "unattempted", "transient_failure")
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	inaccReason, err := c3OptNonBlankString(obj, path, "inaccessible_reason", true)
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	relation, err := c3OptEnum(obj, path, "relation", true, "supports", "contradicts", "related_only")
	if err != nil {
		return C3OriginalCitationCheck{}, err
	}
	if accessibility == "inaccessible" {
		if inaccReason == nil {
			return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "inaccessible_reason"), "inaccessible citation requires inaccessible_reason")
		}
		if relation != nil {
			return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "relation"), "inaccessible citation must keep relation null")
		}
	} else if accessibility == "accessible" {
		if inaccReason != nil {
			return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "inaccessible_reason"), "accessible citation forbids inaccessible_reason")
		}
	} else if relation != nil {
		return C3OriginalCitationCheck{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "relation"), "%s citation must keep relation null", accessibility)
	}
	return C3OriginalCitationCheck{
		CitationRef:        citeRef,
		DocID:              docID,
		Version:            ver,
		VersionSource:      verSrc,
		VersionByteLength:  verLen,
		Accessibility:      accessibility,
		InaccessibleReason: inaccReason,
		Relation:           relation,
	}, nil
}

func decodeClaimEvidenceRow(obj map[string]any, path string) (C3ClaimEvidenceRow, error) {
	allowed := c3KeySet("claim_id", "text", "doc_id", "version", "version_source", "version_byte_length", "locator", "relation", "snippet", "doc_title", "verification_origin", "associations")
	if err := c3RejectUnknownKeys(obj, path, allowed); err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	claimID, err := c3ReqID(obj, path, "claim_id")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	text, err := c3ReqNonBlankString(obj, path, "text")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	docID, err := c3OptNonBlankString(obj, path, "doc_id", true)
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if docID != nil && len([]rune(*docID)) > 256 {
		return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "doc_id"), "doc_id exceeds 256 code points")
	}
	ver, err := c3OptNonBlankString(obj, path, "version", true)
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if ver != nil && len([]rune(*ver)) > 256 {
		return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version"), "version exceeds 256 code points")
	}
	verSrc, err := c3OptEnum(obj, path, "version_source", true, "upstream", "content_hash")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	verLen, err := c3OptInt64(obj, path, "version_byte_length", 1, true)
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if err := c3ValidateVersionTriplet(ver, verSrc, verLen, path); err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	locator, err := c3OptNonBlankString(obj, path, "locator", true)
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if locator != nil && len([]rune(*locator)) > 512 {
		return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "locator"), "locator exceeds 512 code points")
	}
	// Preserve relation verbatim (including unlocated contradicts); never coerce to unlocated.
	relation, err := c3ReqEnum(obj, path, "relation", "supports", "contradicts", "related_only", "unsupported")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	snippet, err := c3OptNonBlankString(obj, path, "snippet", false)
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if snippet != nil && utf8.RuneCountInString(*snippet) > 280 {
		return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "snippet"), "snippet exceeds 280 code points")
	}
	docTitle, err := c3OptNonBlankString(obj, path, "doc_title", false)
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	verOrigin, err := c3OptEnum(obj, path, "verification_origin", false, "auto_suggested", "human_verified")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if relation == "unsupported" {
		if docID != nil {
			return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "doc_id"), "unsupported row requires doc_id null")
		}
		if ver != nil || verSrc != nil || verLen != nil || locator != nil || snippet != nil || docTitle != nil {
			return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, path, "unsupported row requires all document fields null")
		}
	} else if docID == nil {
		return C3ClaimEvidenceRow{}, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "doc_id"), "%s row requires non-null doc_id", relation)
	}
	rawAssocs, err := c3ReqArray(obj, path, "associations")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	assocs := make([]C3EvidenceAssociation, 0, len(rawAssocs))
	for i, ra := range rawAssocs {
		aPath := c3JoinPath(path, fmt.Sprintf("associations[%d]", i))
		aObj, err := c3AsObject(ra, aPath)
		if err != nil {
			return C3ClaimEvidenceRow{}, err
		}
		aAllowed := c3KeySet("occurrence_id", "source_scope")
		if err := c3RejectUnknownKeys(aObj, aPath, aAllowed); err != nil {
			return C3ClaimEvidenceRow{}, err
		}
		occID, err := c3OptID(aObj, aPath, "occurrence_id", true)
		if err != nil {
			return C3ClaimEvidenceRow{}, err
		}
		scope, err := c3ReqEnum(aObj, aPath, "source_scope", "original_citation", "same_round_other", "supplement")
		if err != nil {
			return C3ClaimEvidenceRow{}, err
		}
		assocs = append(assocs, C3EvidenceAssociation{OccurrenceID: occID, SourceScope: scope})
	}
	return C3ClaimEvidenceRow{
		ClaimID:            claimID,
		Text:               text,
		DocID:              docID,
		Version:            ver,
		VersionSource:      verSrc,
		VersionByteLength:  verLen,
		Locator:            locator,
		Relation:           relation,
		Snippet:            snippet,
		DocTitle:           docTitle,
		VerificationOrigin: verOrigin,
		Associations:       assocs,
	}, nil
}

func c3OptTargetList(obj map[string]any, path, key string, idPattern bool) ([]string, error) {
	if _, exists := obj[key]; !exists {
		return []string{}, nil
	}
	return c3ReqStringArray(obj, path, key, true, idPattern)
}

func decodeExportHeaderLine(obj map[string]any) (ClaimExportHeaderLine, error) {
	allowed := c3KeySet("schema_version", "batch_id", "record_seq", "line_seq", "provenance_scope", "bundle_state", "line_type", "answer_identity", "verification_id", "record_kind", "parent_verification_id", "inventory_status", "verification_status", "incomplete_reason", "claim_count", "row_count", "content_sha256")
	if err := c3RejectUnknownKeys(obj, "header", allowed); err != nil {
		return ClaimExportHeaderLine{}, err
	}
	schemaVer, err := c3ReqInt64(obj, "header", "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return ClaimExportHeaderLine{}, err
		}
		return ClaimExportHeaderLine{}, newC3Error(C3ReasonInvalidFormat, "header.schema_version", "expected schema_version 2")
	}
	batchID, err := c3ReqID(obj, "header", "batch_id")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	recSeq, err := c3ReqInt64(obj, "header", "record_seq", 1)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	lineSeq, err := c3ReqInt64(obj, "header", "line_seq", 1)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	provScope, err := c3ReqEnum(obj, "header", "provenance_scope", "stream", "history")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	bundleState, err := c3ReqEnum(obj, "header", "bundle_state", "present", "empty", "unverified")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	rawID, err := c3RequireKey(obj, "header", "answer_identity")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	idObj, err := c3AsObject(rawID, "header.answer_identity")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	answerID, err := decodeAnswerIdentityObject(idObj, "header.answer_identity")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	verID, err := c3OptID(obj, "header", "verification_id", true)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	recKind, err := c3OptEnum(obj, "header", "record_kind", true, "initial", "supplement", "recheck")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	parentVerID, err := c3OptID(obj, "header", "parent_verification_id", true)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	invStatus, err := c3ReqEnum(obj, "header", "inventory_status", "complete", "incomplete", "not_collected")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	verStatus, err := c3ReqEnum(obj, "header", "verification_status", "not_requested", "running", "complete", "incomplete")
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	incReason, err := c3OptNonBlankString(obj, "header", "incomplete_reason", true)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	claimCount, err := c3ReqInt64(obj, "header", "claim_count", 0)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	rowCount, err := c3ReqInt64(obj, "header", "row_count", 0)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	contentSHA, err := c3OptSHA256(obj, "header", "content_sha256", true)
	if err != nil {
		return ClaimExportHeaderLine{}, err
	}
	switch bundleState {
	case "present":
		if claimCount+rowCount == 0 || verID == nil || recKind == nil || contentSHA == nil {
			return ClaimExportHeaderLine{}, newC3Error(C3ReasonInvalidFormat, "header.bundle_state", "present record requires metadata and positive counts")
		}
		if err := validateRecordLineage("header", *recKind, *verID, parentVerID, invStatus, verStatus, incReason); err != nil {
			return ClaimExportHeaderLine{}, err
		}
	case "empty":
		if claimCount != 0 || rowCount != 0 || verID == nil || recKind == nil || contentSHA == nil {
			return ClaimExportHeaderLine{}, newC3Error(C3ReasonInvalidFormat, "header.bundle_state", "empty record requires metadata and zero counts")
		}
		if err := validateRecordLineage("header", *recKind, *verID, parentVerID, invStatus, verStatus, incReason); err != nil {
			return ClaimExportHeaderLine{}, err
		}
	case "unverified":
		if invStatus != "not_collected" || verStatus == "complete" || verStatus == "running" ||
			verID != nil || recKind != nil || parentVerID != nil || contentSHA != nil ||
			claimCount != 0 || rowCount != 0 {
			return ClaimExportHeaderLine{}, newC3Error(C3ReasonInvalidFormat, "header.bundle_state", "unverified header violates uncollected invariants")
		}
		if verStatus == "incomplete" && incReason == nil {
			return ClaimExportHeaderLine{}, newC3Error(C3ReasonInvalidFormat, "header.incomplete_reason", "incomplete status requires incomplete_reason")
		}
	}
	return ClaimExportHeaderLine{
		SchemaVersion:        schemaVer,
		BatchID:              batchID,
		RecordSeq:            recSeq,
		LineSeq:              lineSeq,
		ProvenanceScope:      provScope,
		BundleState:          bundleState,
		AnswerIdentity:       answerID,
		VerificationID:       verID,
		RecordKind:           recKind,
		ParentVerificationID: parentVerID,
		InventoryStatus:      invStatus,
		VerificationStatus:   verStatus,
		IncompleteReason:     incReason,
		ClaimCount:           claimCount,
		RowCount:             rowCount,
		ContentSHA256:        contentSHA,
	}, nil
}

func decodeExportEndLine(obj map[string]any) (ClaimExportEndLine, error) {
	allowed := c3KeySet("schema_version", "batch_id", "record_seq", "line_seq", "provenance_scope", "bundle_state", "line_type", "verification_id", "claim_count", "row_count", "line_count", "content_sha256")
	if err := c3RejectUnknownKeys(obj, "end", allowed); err != nil {
		return ClaimExportEndLine{}, err
	}
	schemaVer, err := c3ReqInt64(obj, "end", "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return ClaimExportEndLine{}, err
		}
		return ClaimExportEndLine{}, newC3Error(C3ReasonInvalidFormat, "end.schema_version", "expected schema_version 2")
	}
	batchID, err := c3ReqID(obj, "end", "batch_id")
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	recSeq, err := c3ReqInt64(obj, "end", "record_seq", 1)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	lineSeq, err := c3ReqInt64(obj, "end", "line_seq", 1)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	provScope, err := c3ReqEnum(obj, "end", "provenance_scope", "stream", "history")
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	bundleState, err := c3ReqEnum(obj, "end", "bundle_state", "present", "empty", "unverified")
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	verID, err := c3OptID(obj, "end", "verification_id", true)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	claimCount, err := c3ReqInt64(obj, "end", "claim_count", 0)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	rowCount, err := c3ReqInt64(obj, "end", "row_count", 0)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	lineCount, err := c3ReqInt64(obj, "end", "line_count", 1)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	contentSHA, err := c3OptSHA256(obj, "end", "content_sha256", true)
	if err != nil {
		return ClaimExportEndLine{}, err
	}
	return ClaimExportEndLine{
		SchemaVersion:   schemaVer,
		BatchID:         batchID,
		RecordSeq:       recSeq,
		LineSeq:         lineSeq,
		ProvenanceScope: provScope,
		BundleState:     bundleState,
		VerificationID:  verID,
		ClaimCount:      claimCount,
		RowCount:        rowCount,
		LineCount:       lineCount,
		ContentSHA256:   contentSHA,
	}, nil
}

func decodeExportClaimLine(obj map[string]any, header ClaimExportHeaderLine) (C3ClaimInventoryItem, error) {
	allowed := c3KeySet("schema_version", "batch_id", "record_seq", "line_seq", "provenance_scope", "bundle_state", "line_type", "verification_id", "claim")
	if err := c3RejectUnknownKeys(obj, "claim", allowed); err != nil {
		return C3ClaimInventoryItem{}, err
	}
	if err := checkExportLineEnvelope(obj, "claim", header); err != nil {
		return C3ClaimInventoryItem{}, err
	}
	rawClaim, err := c3RequireKey(obj, "claim", "claim")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	cObj, err := c3AsObject(rawClaim, "claim.claim")
	if err != nil {
		return C3ClaimInventoryItem{}, err
	}
	return decodeClaimInventoryItem(cObj, "claim.claim")
}

func decodeExportEvidenceLine(obj map[string]any, header ClaimExportHeaderLine) (C3ClaimEvidenceRow, error) {
	allowed := c3KeySet("schema_version", "batch_id", "record_seq", "line_seq", "provenance_scope", "bundle_state", "line_type", "verification_id", "evidence")
	if err := c3RejectUnknownKeys(obj, "evidence", allowed); err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	if err := checkExportLineEnvelope(obj, "evidence", header); err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	rawEv, err := c3RequireKey(obj, "evidence", "evidence")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	eObj, err := c3AsObject(rawEv, "evidence.evidence")
	if err != nil {
		return C3ClaimEvidenceRow{}, err
	}
	return decodeClaimEvidenceRow(eObj, "evidence.evidence")
}

func checkExportLineEnvelope(obj map[string]any, path string, header ClaimExportHeaderLine) error {
	schemaVer, err := c3ReqInt64(obj, path, "schema_version", 2)
	if err != nil || schemaVer != 2 {
		if err != nil {
			return err
		}
		return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "schema_version"), "expected schema_version 2")
	}
	batchID, err := c3ReqID(obj, path, "batch_id")
	if err != nil {
		return err
	}
	provScope, err := c3ReqEnum(obj, path, "provenance_scope", "stream", "history")
	if err != nil {
		return err
	}
	bundleState, err := c3ReqEnum(obj, path, "bundle_state", "present", "empty", "unverified")
	if err != nil {
		return err
	}
	verID, err := c3ReqID(obj, path, "verification_id")
	if err != nil {
		return err
	}
	if batchID != header.BatchID || provScope != header.ProvenanceScope || bundleState != header.BundleState || !c3PtrStrEqual(&verID, header.VerificationID) {
		return newC3Error(C3ReasonInvalidFormat, path, "export line envelope disagrees with header")
	}
	return nil
}

func validateRecordLineage(path, recordKind, verificationID string, parentVerID *string, invStatus, verStatus string, incompleteReason *string) error {
	if recordKind == "initial" && parentVerID != nil {
		return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "parent_verification_id"), "initial record forbids parent_verification_id")
	}
	if recordKind != "initial" {
		if parentVerID == nil {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "parent_verification_id"), "%s record requires parent_verification_id", recordKind)
		}
		if *parentVerID == verificationID {
			return newC3Error(C3ReasonIdentifierConflict, c3JoinPath(path, "parent_verification_id"), "parent_verification_id cannot self-link")
		}
	}
	if (invStatus == "incomplete" || verStatus == "incomplete") && incompleteReason == nil {
		return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "incomplete_reason"), "incomplete status requires incomplete_reason")
	}
	return nil
}

func validateClaimEvidenceTables(recordKind string, claims []C3ClaimInventoryItem, rows []C3ClaimEvidenceRow, claimsPath, rowsPath string, indexed bool) error {
	claimMap := make(map[string]C3ClaimInventoryItem, len(claims))
	occOwner := make(map[string]string)
	claimOccs := make(map[string]map[string]struct{}, len(claims))
	for i, item := range claims {
		cPath := claimsPath
		if indexed {
			cPath = fmt.Sprintf("%s[%d]", claimsPath, i)
		}
		if recordKind == "initial" && item.ParentBinding != nil {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(cPath, "parent_binding"), "initial record forbids parent_binding")
		}
		if _, exists := claimMap[item.ClaimID]; exists {
			return newC3Error(C3ReasonIdentifierConflict, c3JoinPath(cPath, "claim_id"), "duplicate claim_id %q", item.ClaimID)
		}
		claimMap[item.ClaimID] = item
		occSet := make(map[string]struct{}, len(item.Occurrences))
		for j, occ := range item.Occurrences {
			if _, exists := occOwner[occ.OccurrenceID]; exists {
				return newC3Error(C3ReasonIdentifierConflict, c3JoinPath(cPath, fmt.Sprintf("occurrences[%d].occurrence_id", j)), "duplicate occurrence_id %q", occ.OccurrenceID)
			}
			occOwner[occ.OccurrenceID] = item.ClaimID
			occSet[occ.OccurrenceID] = struct{}{}
		}
		claimOccs[item.ClaimID] = occSet
	}

	type rowKey struct {
		claimID string
		docID   string
		version string
		locator string
	}
	seenKeys := make(map[rowKey]struct{}, len(rows))
	rowCountsByClaim := make(map[string]int)
	unsupportedClaims := make(map[string]bool)
	for i, row := range rows {
		rPath := rowsPath
		if indexed {
			rPath = fmt.Sprintf("%s[%d]", rowsPath, i)
		}
		claim, ok := claimMap[row.ClaimID]
		if !ok {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(rPath, "claim_id"), "orphan claim_id %q", row.ClaimID)
		}
		if row.Text != claim.Text {
			return newC3Error(C3ReasonIdentifierConflict, c3JoinPath(rPath, "text"), "row text does not match claim_inventory text")
		}
		if claim.CheckStatus == "not_requested" || claim.CheckStatus == "out_of_scope" || claim.CheckStatus == "no_checkable_material" {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(rPath, "claim_id"), "evidence row forbidden for check_status %q", claim.CheckStatus)
		}
		if row.Relation == "unsupported" {
			if claim.CheckStatus != "complete" {
				return newC3Error(C3ReasonInvalidFormat, c3JoinPath(rPath, "relation"), "unsupported requires claim check_status complete")
			}
			unsupportedClaims[row.ClaimID] = true
		}
		rk := rowKey{
			claimID: row.ClaimID,
			docID:   c3PtrStrVal(row.DocID),
			version: c3PtrStrVal(row.Version),
			locator: c3PtrStrVal(row.Locator),
		}
		if _, dup := seenKeys[rk]; dup {
			return newC3Error(C3ReasonIdentifierConflict, rPath, "duplicate claim_evidence key")
		}
		seenKeys[rk] = struct{}{}
		rowCountsByClaim[row.ClaimID]++
		for j, assoc := range row.Associations {
			if recordKind == "initial" && assoc.SourceScope == "supplement" {
				return newC3Error(C3ReasonInvalidFormat, c3JoinPath(rPath, fmt.Sprintf("associations[%d].source_scope", j)), "initial record forbids supplement source_scope")
			}
			if assoc.OccurrenceID != nil {
				if _, ok := claimOccs[row.ClaimID][*assoc.OccurrenceID]; !ok {
					return newC3Error(C3ReasonInvalidFormat, c3JoinPath(rPath, fmt.Sprintf("associations[%d].occurrence_id", j)), "unknown occurrence_id %q for claim %q", *assoc.OccurrenceID, row.ClaimID)
				}
			}
		}
	}
	for i, row := range rows {
		if unsupportedClaims[row.ClaimID] && rowCountsByClaim[row.ClaimID] > 1 {
			rPath := rowsPath
			if indexed {
				rPath = fmt.Sprintf("%s[%d]", rowsPath, i)
			}
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(rPath, "claim_id"), "unsupported row cannot coexist with other rows for claim %q", row.ClaimID)
		}
	}
	return nil
}
