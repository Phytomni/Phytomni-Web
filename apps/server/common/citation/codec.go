package citation

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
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

// IsC3V2Payload reports whether raw JSON is a C3 v2 object payload (delivery
// envelope, EvidenceBundle, or LegacyUncollectedEnvelope) rather than a legacy
// v1 flat array.
func IsC3V2Payload(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var probe struct {
		SchemaVersion  *int64 `json:"schema_version"`
		DeliveryState  string `json:"delivery_state"`
		ClaimInventory any    `json:"claim_inventory"`
		Status         string `json:"status"`
		Reason         string `json:"reason"`
		ClaimEvidence  any    `json:"claim_evidence"`
		Claims         any    `json:"claims"`
		EvidenceRef    any    `json:"claim_evidence_ref"`
		Unavailable    any    `json:"unavailable_reason"`
		TransportMeta  any    `json:"transport_metadata"`
	}
	if json.Unmarshal(trimmed, &probe) != nil {
		return false
	}
	return (probe.SchemaVersion != nil && *probe.SchemaVersion == 2) ||
		probe.DeliveryState != "" ||
		probe.ClaimInventory != nil ||
		probe.EvidenceRef != nil ||
		probe.Unavailable != nil ||
		probe.TransportMeta != nil ||
		(probe.Status == C3StatusUnverified && probe.Reason == C3ReasonLegacyNotCollected)
}

// ValidateC3V2Payload strictly validates a C3 v2 delivery envelope, bundle, or
// legacy uncollected object and returns the exact original raw bytes untouched.
func ValidateC3V2Payload(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	parsed, err := DecodeStrictC3JSON(trimmed, "root")
	if err != nil {
		return nil, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return nil, err
	}
	if _, hasClaims := obj["claims"]; hasClaims {
		return nil, newC3Error(C3ReasonInvalidFormat, "claims", "legacy alias claims is forbidden in C3 v2")
	}
	if _, hasDelivery := obj["delivery_state"]; hasDelivery {
		if _, err := DecodeDeliveryEnvelope(trimmed); err != nil {
			return nil, err
		}
		return append(json.RawMessage(nil), trimmed...), nil
	}
	if _, hasStatus := obj["status"]; hasStatus {
		if _, err := DecodeLegacyUncollectedEnvelope(trimmed); err != nil {
			return nil, err
		}
		return append(json.RawMessage(nil), trimmed...), nil
	}
	if _, err := DecodeEvidenceBundle(trimmed); err != nil {
		return nil, err
	}
	return append(json.RawMessage(nil), trimmed...), nil
}

// MarshalJSONNoEscape encodes v without escaping <, >, or & and without a trailing newline.
func MarshalJSONNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// MarshalObjectWithRawFields emits a JSON object in sorted key order while
// preserving each json.RawMessage value verbatim without whitespace compaction
// or HTML escaping.
func MarshalObjectWithRawFields(fields map[string]json.RawMessage) ([]byte, error) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		keyBytes, err := MarshalJSONNoEscape(k)
		if err != nil {
			return nil, err
		}
		buf.Write(keyBytes)
		buf.WriteByte(':')
		buf.Write(bytes.TrimSpace(fields[k]))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// C3V2EnvelopeKeys enumerates the outer C3 v2 fields that must be detached
// before running generic citation formatting or legacy v1 normalization.
var C3V2EnvelopeKeys = []string{
	"schema_version",
	"claim_inventory",
	"claim_evidence",
	"delivery_state",
	"claim_evidence_ref",
	"transport_metadata",
	"unavailable_reason",
	"claims",
}

// HasC3V2EnvelopeKeys reports whether raw is a JSON object carrying any C3 v2
// outer or sibling signal (including a nested C3 v2 claim_evidence object).
func HasC3V2EnvelopeKeys(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(trimmed, &fields) != nil || fields == nil {
		return false
	}
	if ce, ok := fields["claim_evidence"]; ok && IsC3V2Payload(ce) {
		return true
	}
	if _, ok := fields["claim_inventory"]; ok {
		return true
	}
	if _, ok := fields["delivery_state"]; ok {
		return true
	}
	if _, ok := fields["claim_evidence_ref"]; ok {
		return true
	}
	if _, ok := fields["transport_metadata"]; ok {
		return true
	}
	if _, ok := fields["unavailable_reason"]; ok {
		return true
	}
	if rawVer, ok := fields["schema_version"]; ok {
		var ver int64
		if json.Unmarshal(bytes.TrimSpace(rawVer), &ver) == nil && ver == 2 {
			return true
		}
	}
	if IsC3V2Payload(trimmed) {
		return true
	}
	return false
}

// ValidateC3V2TransportMetadata strictly decodes InlineTransportMetadata using
// the claim-evidence/v2 contract decoder.
func ValidateC3V2TransportMetadata(raw json.RawMessage) (InlineTransportMetadata, error) {
	parsed, err := DecodeStrictC3JSON(bytes.TrimSpace(raw), "transport_metadata")
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	obj, err := c3AsObject(parsed, "transport_metadata")
	if err != nil {
		return InlineTransportMetadata{}, err
	}
	return decodeTransportMetadataObject(obj, "transport_metadata")
}

// ValidateC3V2SiblingTables strictly validates sibling claim_inventory and
// claim_evidence arrays against Task 03's closed v2 row decoders and cross-row
// FK, uniqueness, text-consistency, and unsupported-row invariants.
func ValidateC3V2SiblingTables(
	rawInventory, rawEvidence json.RawMessage,
) ([]C3ClaimInventoryItem, []C3ClaimEvidenceRow, error) {
	invParsed, err := DecodeStrictC3JSON(bytes.TrimSpace(rawInventory), "claim_inventory")
	if err != nil {
		return nil, nil, err
	}
	invArr, ok := invParsed.([]any)
	if !ok {
		return nil, nil, newC3Error(C3ReasonInvalidFormat, "claim_inventory", "expected array")
	}
	claims := make([]C3ClaimInventoryItem, 0, len(invArr))
	for i, elem := range invArr {
		cPath := c3JoinPath("claim_inventory", "["+stringInt(i)+"]")
		cObj, err := c3AsObject(elem, cPath)
		if err != nil {
			return nil, nil, err
		}
		item, err := decodeClaimInventoryItem(cObj, cPath)
		if err != nil {
			return nil, nil, err
		}
		claims = append(claims, item)
	}
	evParsed, err := DecodeStrictC3JSON(bytes.TrimSpace(rawEvidence), "claim_evidence")
	if err != nil {
		return nil, nil, err
	}
	evArr, ok := evParsed.([]any)
	if !ok {
		return nil, nil, newC3Error(C3ReasonInvalidFormat, "claim_evidence", "expected array")
	}
	rows := make([]C3ClaimEvidenceRow, 0, len(evArr))
	for i, elem := range evArr {
		rPath := c3JoinPath("claim_evidence", "["+stringInt(i)+"]")
		rObj, err := c3AsObject(elem, rPath)
		if err != nil {
			return nil, nil, err
		}
		row, err := decodeClaimEvidenceRow(rObj, rPath)
		if err != nil {
			return nil, nil, err
		}
		rows = append(rows, row)
	}
	if err := validateClaimEvidenceTables("", claims, rows, "claim_inventory", "claim_evidence", true); err != nil {
		return nil, nil, err
	}
	return claims, rows, nil
}

func stringInt(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for n := i; n > 0; n /= 10 {
		pos--
		buf[pos] = byte('0' + n%10)
	}
	return string(buf[pos:])
}

func rawJSONAbsentOrNull(raw json.RawMessage, exists bool) bool {
	if !exists {
		return true
	}
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

// ValidateC3V2EnvelopeObject inspects an outer JSON object (such as a shaped
// answer envelope or AG-UI custom value) for C3 v2 fields. It returns
// (false, nil) when no C3 v2 signal is present. When present, it validates the
// entire C3 v2 surface strictly without mutating raw bytes and rejects legacy
// aliases or mixed states.
func ValidateC3V2EnvelopeObject(raw json.RawMessage) (bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if !HasC3V2EnvelopeKeys(trimmed) {
		return false, nil
	}
	parsed, err := DecodeStrictC3JSON(trimmed, "root")
	if err != nil {
		return true, err
	}
	obj, err := c3AsObject(parsed, "root")
	if err != nil {
		return true, err
	}
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawFields); err != nil {
		return true, err
	}
	if _, hasClaims := obj["claims"]; hasClaims {
		return true, newC3Error(C3ReasonInvalidFormat, "claims", "legacy alias claims is forbidden in C3 v2")
	}
	if ceRaw, hasCE := rawFields["claim_evidence"]; hasCE && IsC3V2Payload(ceRaw) {
		for _, k := range []string{"schema_version", "claim_inventory", "delivery_state", "claim_evidence_ref", "transport_metadata", "unavailable_reason"} {
			if !rawJSONAbsentOrNull(rawFields[k], rawFields[k] != nil) {
				return true, newC3Error(C3ReasonInvalidFormat, k, "cannot mix sibling %s with nested C3 v2 claim_evidence object", k)
			}
		}
		if _, err := ValidateC3V2Payload(ceRaw); err != nil {
			return true, err
		}
		return true, nil
	}
	// Full standalone bundle / delivery envelope / legacy uncollected payload.
	if _, hasBundle := obj["bundle"]; hasBundle {
		_, err := ValidateC3V2Payload(trimmed)
		return true, err
	}
	if _, hasID := obj["answer_identity"]; hasID {
		_, err := ValidateC3V2Payload(trimmed)
		return true, err
	}
	if status, _ := obj["status"].(string); status == C3StatusUnverified {
		if reason, _ := obj["reason"].(string); reason == C3ReasonLegacyNotCollected {
			_, err := ValidateC3V2Payload(trimmed)
			return true, err
		}
	}
	if verVal, hasVer := obj["schema_version"]; hasVer && verVal != nil {
		ver, ok := verVal.(int64)
		if !ok || ver != 2 {
			return true, newC3Error(C3ReasonInvalidFormat, "schema_version", "expected schema_version 2")
		}
	}
	state, err := c3OptEnum(obj, "", "delivery_state", false, C3DeliveryInline, C3DeliveryReference, C3DeliveryUnavailable)
	if err != nil {
		return true, err
	}
	stateVal := ""
	if state != nil {
		stateVal = *state
	}
	switch stateVal {
	case C3DeliveryReference:
		for _, k := range []string{"claim_evidence", "claim_inventory", "transport_metadata", "unavailable_reason"} {
			if v, ok := obj[k]; ok && v != nil {
				return true, newC3Error(C3ReasonInvalidFormat, k, "reference forbids %s", k)
			}
		}
		refRaw, hasRef := rawFields["claim_evidence_ref"]
		if rawJSONAbsentOrNull(refRaw, hasRef) {
			return true, newC3Error(C3ReasonInvalidFormat, "claim_evidence_ref", "reference requires claim_evidence_ref")
		}
		if _, err := DecodeEvidenceRef(bytes.TrimSpace(refRaw)); err != nil {
			return true, err
		}
		return true, nil
	case C3DeliveryUnavailable:
		for _, k := range []string{"claim_evidence", "claim_inventory", "transport_metadata", "claim_evidence_ref"} {
			if v, ok := obj[k]; ok && v != nil {
				return true, newC3Error(C3ReasonInvalidFormat, k, "unavailable forbids %s", k)
			}
		}
		reason, err := c3OptNonBlankString(obj, "", "unavailable_reason", true)
		if err != nil || reason == nil {
			if err != nil {
				return true, err
			}
			return true, newC3Error(C3ReasonInvalidFormat, "unavailable_reason", "unavailable requires non-blank unavailable_reason")
		}
		return true, nil
	case "", C3DeliveryInline:
		for _, k := range []string{"claim_evidence_ref", "unavailable_reason"} {
			if v, ok := obj[k]; ok && v != nil {
				return true, newC3Error(C3ReasonInvalidFormat, k, "inline forbids %s", k)
			}
		}
		verVal, hasVer := obj["schema_version"]
		if !hasVer || verVal != int64(2) {
			return true, newC3Error(C3ReasonInvalidFormat, "schema_version", "inline sibling C3 v2 requires schema_version 2")
		}
		invRaw, hasInv := rawFields["claim_inventory"]
		evRaw, hasEv := rawFields["claim_evidence"]
		if rawJSONAbsentOrNull(invRaw, hasInv) || rawJSONAbsentOrNull(evRaw, hasEv) {
			return true, newC3Error(C3ReasonInvalidFormat, "claim_inventory", "inline sibling C3 v2 requires claim_inventory and claim_evidence arrays")
		}
		claims, rows, err := ValidateC3V2SiblingTables(invRaw, evRaw)
		if err != nil {
			return true, err
		}
		if metaRaw, hasMeta := rawFields["transport_metadata"]; !rawJSONAbsentOrNull(metaRaw, hasMeta) {
			meta, err := ValidateC3V2TransportMetadata(metaRaw)
			if err != nil {
				return true, err
			}
			if meta.ClaimCount != int64(len(claims)) || meta.RowCount != int64(len(rows)) {
				return true, newC3Error(C3ReasonInvalidFormat, "transport_metadata", "transport_metadata counts do not match sibling tables")
			}
		}
		return true, nil
	default:
		return true, newC3Error(C3ReasonInvalidFormat, "delivery_state", "invalid delivery_state %q", stateVal)
	}
}

// ValidateEvidenceRef checks an in-memory EvidenceRef against the closed v2 schema.
func ValidateEvidenceRef(ref EvidenceRef) error {
	canon, err := CanonicalC3(ref)
	if err != nil {
		return err
	}
	decoded, err := DecodeEvidenceRef(canon)
	if err != nil {
		return err
	}
	if !EvidenceRefEqual(ref, decoded) {
		return newC3Error(C3ReasonInvalidFormat, "claim_evidence_ref", "evidence ref failed canonical round-trip")
	}
	return nil
}

// EvidenceRefEqual reports exact field equality between two EvidenceRef values.
func EvidenceRefEqual(a, b EvidenceRef) bool {
	return a.Kind == b.Kind &&
		a.ID == b.ID &&
		a.ArtifactType == b.ArtifactType &&
		a.SchemaVersion == b.SchemaVersion &&
		c3AnswerIdentityEqual(a.AnswerIdentity, b.AnswerIdentity) &&
		a.VerificationID == b.VerificationID &&
		a.ViewID == b.ViewID &&
		a.ClaimCount == b.ClaimCount &&
		a.RowCount == b.RowCount &&
		a.SizeBytes == b.SizeBytes &&
		a.ContentSHA256 == b.ContentSHA256
}

// VerifyEvidenceBundleBytes validates canonical bundle bytes against ref before
// returning the decoded EvidenceBundle. It rejects size, digest, canonical-byte,
// schema, identity, and row/claim count mismatches without mutating raw bytes.
func VerifyEvidenceBundleBytes(ref EvidenceRef, raw []byte) (EvidenceBundle, error) {
	if err := ValidateEvidenceRef(ref); err != nil {
		return EvidenceBundle{}, err
	}
	if int64(len(raw)) != ref.SizeBytes {
		return EvidenceBundle{}, newC3Error(
			C3ReasonInvalidFormat,
			"size_bytes",
			"bundle byte length %d != ref size_bytes %d",
			len(raw),
			ref.SizeBytes,
		)
	}
	if gotSHA := c3SHA256Hex(raw); gotSHA != ref.ContentSHA256 {
		return EvidenceBundle{}, newC3Error(
			C3ReasonInvalidFormat,
			"content_sha256",
			"bundle digest mismatch",
		)
	}
	bundle, err := DecodeEvidenceBundle(raw)
	if err != nil {
		return EvidenceBundle{}, err
	}
	canon, err := CanonicalC3(bundle)
	if err != nil {
		return EvidenceBundle{}, err
	}
	if !bytes.Equal(raw, canon) {
		return EvidenceBundle{}, newC3Error(
			C3ReasonInvalidFormat,
			"bundle",
			"bundle bytes are not canonical UTF-8 JSON",
		)
	}
	if bundle.SchemaVersion != ref.SchemaVersion {
		return EvidenceBundle{}, newC3Error(C3ReasonIdentifierConflict, "schema_version", "bundle schema_version mismatch")
	}
	if bundle.VerificationID != ref.VerificationID {
		return EvidenceBundle{}, newC3Error(C3ReasonIdentifierConflict, "verification_id", "bundle verification_id mismatch")
	}
	if !c3AnswerIdentityEqual(bundle.AnswerIdentity, ref.AnswerIdentity) {
		return EvidenceBundle{}, newC3Error(C3ReasonIdentifierConflict, "answer_identity", "bundle answer_identity mismatch")
	}
	if bundle.ClaimCount != ref.ClaimCount {
		return EvidenceBundle{}, newC3Error(C3ReasonInvalidFormat, "claim_count", "bundle claim_count mismatch")
	}
	if bundle.RowCount != ref.RowCount {
		return EvidenceBundle{}, newC3Error(C3ReasonInvalidFormat, "row_count", "bundle row_count mismatch")
	}
	return bundle, nil
}

// VerifyEvidencePageMatchesRef ensures a decoded EvidencePage belongs strictly
// to the requested EvidenceRef, view, and optional claim_id.
func VerifyEvidencePageMatchesRef(ref EvidenceRef, page EvidencePage, wantView, wantClaimID string) error {
	if err := ValidateEvidenceRef(ref); err != nil {
		return err
	}
	if page.View != wantView {
		return newC3Error(C3ReasonInvalidFormat, "view", "page view %q != %q", page.View, wantView)
	}
	if wantView == "inventory" && page.ClaimID != nil {
		return newC3Error(C3ReasonInvalidFormat, "claim_id", "inventory page returned claim_id")
	}
	if wantView == "detail" && (page.ClaimID == nil || *page.ClaimID != wantClaimID) {
		return newC3Error(C3ReasonIdentifierConflict, "claim_id", "detail page claim_id mismatch")
	}
	if page.VerificationID != ref.VerificationID {
		return newC3Error(C3ReasonIdentifierConflict, "verification_id", "page verification_id mismatch")
	}
	if page.ViewID != ref.ViewID {
		return newC3Error(C3ReasonIdentifierConflict, "view_id", "page view_id mismatch")
	}
	if page.ContentSHA256 != ref.ContentSHA256 {
		return newC3Error(C3ReasonIdentifierConflict, "content_sha256", "page content_sha256 mismatch")
	}
	if !c3AnswerIdentityEqual(page.AnswerIdentity, ref.AnswerIdentity) {
		return newC3Error(C3ReasonIdentifierConflict, "answer_identity", "page answer_identity mismatch")
	}
	return nil
}

// NormalizeVerificationRequest deep-copies req, normalizes nil target slices to
// empty slices, and validates it strictly against VerificationRequest v2 rules.
func NormalizeVerificationRequest(req *VerificationRequest) (*VerificationRequest, error) {
	if req == nil {
		return nil, nil
	}
	copied := VerificationRequest{
		RequestKind: req.RequestKind,
	}
	if req.Mode != nil {
		mode := *req.Mode
		copied.Mode = &mode
	}
	if req.Supplement != nil {
		supp := *req.Supplement
		copied.Supplement = &supp
	}
	if req.RecheckOf != nil {
		recheck := *req.RecheckOf
		copied.RecheckOf = &recheck
	}
	if req.Targets != nil {
		sec := make([]string, len(req.Targets.SectionIDs))
		copy(sec, req.Targets.SectionIDs)
		quotes := make([]string, len(req.Targets.Quotes))
		copy(quotes, req.Targets.Quotes)
		claims := make([]string, len(req.Targets.ClaimIDs))
		copy(claims, req.Targets.ClaimIDs)
		copied.Targets = &VerificationTargets{
			SectionIDs: sec,
			Quotes:     quotes,
			ClaimIDs:   claims,
		}
	}
	canon, err := CanonicalC3(copied)
	if err != nil {
		return nil, err
	}
	validated, err := DecodeVerificationRequest(canon)
	if err != nil {
		return nil, err
	}
	return &validated, nil
}
