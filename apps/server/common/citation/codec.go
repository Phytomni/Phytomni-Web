package citation

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

var (
	ErrInvalidReferences    = errors.New("invalid reference payload")
	ErrInvalidClaimEvidence = errors.New("invalid claim evidence payload")
)

type Row struct {
	// FileID retains the existing source identity only for internal mapping.
	FileID   json.RawMessage `json:"-"`
	Source   Source
	Citation Presentation
}

// DecodeRows decodes members independently so malformed sources keep their slot.
func DecodeRows(raw json.RawMessage) ([]Row, error) {
	raw = bytes.TrimSpace(raw)
	rows := []Row{}
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return rows, nil
	}
	var members []json.RawMessage
	if raw[0] != '[' || json.Unmarshal(raw, &members) != nil {
		return nil, ErrInvalidReferences
	}
	for _, member := range members {
		var fields map[string]json.RawMessage
		if json.Unmarshal(member, &fields) != nil {
			fields = nil
		}
		source := Source{}
		for key, target := range sourceFields(&source) {
			*target = bibliographicScalar(fields[key])
		}
		rows = append(rows, Row{FileID: referenceFileID(fields["file_id"]), Source: source, Citation: Format(source)})
	}
	return rows, nil
}

// NormalizeRows publishes only bibliographic inputs and their regenerated presentation.
func NormalizeRows(raw json.RawMessage) (json.RawMessage, error) {
	rows, err := DecodeRows(raw)
	if err != nil {
		return nil, err
	}
	public := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		fields := map[string]any{"title": row.Source.Title, "citation": row.Citation}
		for key, value := range sourceFields(&row.Source) {
			if *value != "" {
				fields[key] = *value
			}
		}
		public = append(public, fields)
	}
	encoded, err := json.Marshal(public)
	if err != nil {
		return nil, ErrInvalidReferences
	}
	return encoded, nil
}

func referenceFileID(raw json.RawMessage) json.RawMessage {
	// Members have already passed JSON decoding. Keep only string/number
	// identities, retaining escapes and numeric precision without coercion.
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == '"' || raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9' {
		return append(json.RawMessage(nil), raw...)
	}
	return nil
}

func sourceFields(source *Source) map[string]*string {
	return map[string]*string{
		"title": &source.Title, "au": &source.AU, "ti": &source.TI,
		"so": &source.SO, "vl": &source.VL, "bp": &source.BP, "ep": &source.EP,
		"ar": &source.AR, "py": &source.PY, "di": &source.DI, "dl": &source.DL,
		"pm": &source.PM, "formatted_citation": &source.Formatted,
	}
}

func bibliographicScalar(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	var number json.Number
	if len(raw) > 0 && raw[0] != '"' && json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

// DecodeClaimEvidenceRows decodes claim-evidence items while normalizing Bot's
// claim_text alias, relation vocabulary, and 1-based ref_index validation.
func DecodeClaimEvidenceRows(raw json.RawMessage) ([]ClaimEvidenceItem, error) {
	raw = bytes.TrimSpace(raw)
	items := []ClaimEvidenceItem{}
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return items, nil
	}
	var members []json.RawMessage
	if raw[0] != '[' || json.Unmarshal(raw, &members) != nil {
		return nil, ErrInvalidClaimEvidence
	}
	for _, member := range members {
		trimmed := bytes.TrimSpace(member)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return nil, ErrInvalidClaimEvidence
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(trimmed, &fields) != nil || fields == nil {
			return nil, ErrInvalidClaimEvidence
		}
		claimID, err := optionalClaimString(fields["claim_id"])
		if err != nil {
			return nil, err
		}
		text, err := optionalClaimString(fields["text"])
		if err != nil {
			return nil, err
		}
		claimText, err := optionalClaimString(fields["claim_text"])
		if err != nil {
			return nil, err
		}
		if text == "" {
			text = claimText
		}
		if claimID == "" || text == "" {
			return nil, ErrInvalidClaimEvidence
		}
		docID, err := optionalClaimString(fields["doc_id"])
		if err != nil {
			return nil, err
		}
		version, err := optionalClaimString(fields["version"])
		if err != nil {
			return nil, err
		}
		locator, err := optionalClaimString(fields["locator"])
		if err != nil {
			return nil, err
		}
		rawRelation, err := optionalClaimString(fields["relation"])
		if err != nil {
			return nil, err
		}
		excerpt, err := optionalClaimString(fields["evidence_excerpt"])
		if err != nil {
			return nil, err
		}
		redacted, err := optionalClaimBool(fields["excerpt_redacted"])
		if err != nil {
			return nil, err
		}
		refIndex, err := optionalClaimRefIndex(fields["ref_index"])
		if err != nil {
			return nil, err
		}
		if isUnknownClaimDocID(docID) {
			refIndex = nil
		}
		if redacted {
			excerpt = ""
		}
		items = append(items, ClaimEvidenceItem{
			ClaimID:         claimID,
			Text:            text,
			DocID:           docID,
			Version:         version,
			Locator:         locator,
			Relation:        NormalizeClaimRelation(rawRelation, locator),
			EvidenceExcerpt: excerpt,
			ExcerptRedacted: redacted,
			RefIndex:        refIndex,
		})
	}
	return items, nil
}

// NormalizeClaimEvidenceRows decodes claim-evidence items and deduplicates them
// by composite key (claim_id, doc_id, version, locator) while preserving order.
func NormalizeClaimEvidenceRows(raw json.RawMessage) ([]ClaimEvidenceItem, error) {
	items, err := DecodeClaimEvidenceRows(raw)
	if err != nil {
		return nil, err
	}
	return DeduplicateClaimEvidence(items), nil
}

type claimEvidenceKey struct {
	claimID string
	docID   string
	version string
	locator string
}

// DeduplicateClaimEvidence preserves order and merges duplicates keyed by
// (claim_id, doc_id, version, locator), never collapsing distinct claims or locators.
func DeduplicateClaimEvidence(items []ClaimEvidenceItem) []ClaimEvidenceItem {
	out := make([]ClaimEvidenceItem, 0, len(items))
	indexByKey := make(map[claimEvidenceKey]int, len(items))
	for _, item := range items {
		normalized := normalizeSingleClaimEvidence(item)
		key := claimEvidenceKey{
			claimID: normalized.ClaimID,
			docID:   normalized.DocID,
			version: normalized.Version,
			locator: normalized.Locator,
		}
		if existingIdx, seen := indexByKey[key]; seen {
			existing := &out[existingIdx]
			if normalized.ExcerptRedacted {
				existing.ExcerptRedacted = true
				existing.EvidenceExcerpt = ""
			} else if existing.EvidenceExcerpt == "" && !existing.ExcerptRedacted && normalized.EvidenceExcerpt != "" {
				existing.EvidenceExcerpt = normalized.EvidenceExcerpt
			}
			if existing.RefIndex == nil && normalized.RefIndex != nil {
				idx := *normalized.RefIndex
				existing.RefIndex = &idx
			}
			if existing.Relation == ClaimRelationUnlocated && normalized.Relation != ClaimRelationUnlocated {
				existing.Relation = normalized.Relation
			}
			continue
		}
		indexByKey[key] = len(out)
		out = append(out, normalized)
	}
	return out
}

// RedactClaimEvidence enforces fail-closed source excerpt redaction while
// keeping claim verification metadata intact.
func RedactClaimEvidence(items []ClaimEvidenceItem, canViewSourceExcerpt func(docID string) bool) []ClaimEvidenceItem {
	out := make([]ClaimEvidenceItem, 0, len(items))
	for _, item := range items {
		normalized := normalizeSingleClaimEvidence(item)
		authorized := canViewSourceExcerpt != nil &&
			!isUnknownClaimDocID(normalized.DocID) &&
			!normalized.ExcerptRedacted &&
			canViewSourceExcerpt(normalized.DocID)
		if !authorized {
			if normalized.EvidenceExcerpt != "" || normalized.ExcerptRedacted {
				normalized.ExcerptRedacted = true
			}
			normalized.EvidenceExcerpt = ""
		}
		out = append(out, normalized)
	}
	return out
}

func normalizeSingleClaimEvidence(item ClaimEvidenceItem) ClaimEvidenceItem {
	item.ClaimID = strings.TrimSpace(item.ClaimID)
	item.Text = strings.TrimSpace(item.Text)
	item.DocID = strings.TrimSpace(item.DocID)
	item.Version = strings.TrimSpace(item.Version)
	item.Locator = strings.TrimSpace(item.Locator)
	item.EvidenceExcerpt = strings.TrimSpace(item.EvidenceExcerpt)
	item.Relation = NormalizeClaimRelation(item.Relation, item.Locator)
	if isUnknownClaimDocID(item.DocID) {
		item.RefIndex = nil
	} else if item.RefIndex != nil {
		if *item.RefIndex < 1 {
			item.RefIndex = nil
		} else {
			idx := *item.RefIndex
			item.RefIndex = &idx
		}
	}
	if item.ExcerptRedacted {
		item.EvidenceExcerpt = ""
	}
	return item
}

func isUnknownClaimDocID(docID string) bool {
	trimmed := strings.TrimSpace(docID)
	return trimmed == "" || strings.EqualFold(trimmed, "unknown")
}

func optionalClaimString(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	var value string
	if json.Unmarshal(trimmed, &value) != nil {
		return "", ErrInvalidClaimEvidence
	}
	return strings.TrimSpace(value), nil
}

func optionalClaimBool(raw json.RawMessage) (bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false, nil
	}
	var value bool
	if json.Unmarshal(trimmed, &value) != nil {
		return false, ErrInvalidClaimEvidence
	}
	return value, nil
}

func optionalClaimRefIndex(raw json.RawMessage) (*int, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var value int
	if json.Unmarshal(trimmed, &value) != nil || value < 1 {
		return nil, ErrInvalidClaimEvidence
	}
	return &value, nil
}
