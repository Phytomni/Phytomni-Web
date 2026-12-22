package api_service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"phytomni-server/common/citation"
)

const (
	// MaxClaimExportBundleBytes bounds raw canonical bundle spooling during
	// controlled JSONL export, well above MaxInlineClaimEvidenceBytes (1 MiB).
	MaxClaimExportBundleBytes  int64 = 64 << 20
	maxClaimExportElementBytes int64 = 4 << 20
	claimExportSpoolChunkBytes       = 32 << 10
	claimExportMaxJSONDepth          = 128
)

type jsonSpan struct {
	offset int64
	length int64
}

type rawExportClaimMeta struct {
	text        string
	checkStatus string
	occIDs      map[string]struct{}
}

type rawExportRowKey struct {
	claimID string
	docID   string
	version string
	locator string
}

type offsetByteReader struct {
	r      *bufio.Reader
	offset int64
}

func (o *offsetByteReader) readByte() (byte, error) {
	b, err := o.r.ReadByte()
	if err == nil {
		o.offset++
	}
	return b, err
}

func (o *offsetByteReader) peekByte() (byte, error) {
	bs, err := o.r.Peek(1)
	if err != nil {
		return 0, err
	}
	return bs[0], nil
}

func skipJSONString(o *offsetByteReader) error {
	b, err := o.readByte()
	if err != nil || b != '"' {
		return fmt.Errorf("%w: expected json string", ErrClaimEvidenceIntegrity)
	}
	for {
		b, err = o.readByte()
		if err != nil {
			return fmt.Errorf("%w: unterminated json string", ErrClaimEvidenceIntegrity)
		}
		if b == '"' {
			return nil
		}
		if b < 0x20 {
			return fmt.Errorf("%w: unescaped control byte in json string", ErrClaimEvidenceIntegrity)
		}
		if b == '\\' {
			if _, err := o.readByte(); err != nil {
				return fmt.Errorf("%w: unterminated json escape", ErrClaimEvidenceIntegrity)
			}
		}
	}
}

func skipJSONValue(o *offsetByteReader, depth int) error {
	if depth > claimExportMaxJSONDepth {
		return fmt.Errorf("%w: json nesting exceeds limit", ErrClaimEvidenceIntegrity)
	}
	b, err := o.peekByte()
	if err != nil {
		return fmt.Errorf("%w: unexpected end of json", ErrClaimEvidenceIntegrity)
	}
	switch b {
	case '{':
		_, _ = o.readByte()
		next, err := o.peekByte()
		if err != nil {
			return fmt.Errorf("%w: unterminated json object", ErrClaimEvidenceIntegrity)
		}
		if next == '}' {
			_, _ = o.readByte()
			return nil
		}
		for {
			if err := skipJSONString(o); err != nil {
				return err
			}
			colon, err := o.readByte()
			if err != nil || colon != ':' {
				return fmt.Errorf("%w: non-canonical object separator", ErrClaimEvidenceIntegrity)
			}
			if err := skipJSONValue(o, depth+1); err != nil {
				return err
			}
			sep, err := o.readByte()
			if err != nil {
				return fmt.Errorf("%w: unterminated json object", ErrClaimEvidenceIntegrity)
			}
			if sep == '}' {
				return nil
			}
			if sep != ',' {
				return fmt.Errorf("%w: non-canonical object delimiter", ErrClaimEvidenceIntegrity)
			}
		}
	case '[':
		_, _ = o.readByte()
		next, err := o.peekByte()
		if err != nil {
			return fmt.Errorf("%w: unterminated json array", ErrClaimEvidenceIntegrity)
		}
		if next == ']' {
			_, _ = o.readByte()
			return nil
		}
		for {
			if err := skipJSONValue(o, depth+1); err != nil {
				return err
			}
			sep, err := o.readByte()
			if err != nil {
				return fmt.Errorf("%w: unterminated json array", ErrClaimEvidenceIntegrity)
			}
			if sep == ']' {
				return nil
			}
			if sep != ',' {
				return fmt.Errorf("%w: non-canonical array delimiter", ErrClaimEvidenceIntegrity)
			}
		}
	case '"':
		return skipJSONString(o)
	case 't':
		return expectJSONLiteral(o, "true")
	case 'f':
		return expectJSONLiteral(o, "false")
	case 'n':
		return expectJSONLiteral(o, "null")
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return skipJSONNumber(o)
	default:
		return fmt.Errorf("%w: invalid json token", ErrClaimEvidenceIntegrity)
	}
}

func expectJSONLiteral(o *offsetByteReader, lit string) error {
	for i := 0; i < len(lit); i++ {
		b, err := o.readByte()
		if err != nil || b != lit[i] {
			return fmt.Errorf("%w: invalid json literal", ErrClaimEvidenceIntegrity)
		}
	}
	return nil
}

func skipJSONNumber(o *offsetByteReader) error {
	b, err := o.readByte()
	if err != nil {
		return fmt.Errorf("%w: invalid json number", ErrClaimEvidenceIntegrity)
	}
	if b == '-' {
		b, err = o.readByte()
		if err != nil {
			return fmt.Errorf("%w: invalid json number", ErrClaimEvidenceIntegrity)
		}
	}
	if b < '0' || b > '9' {
		return fmt.Errorf("%w: invalid json number", ErrClaimEvidenceIntegrity)
	}
	for {
		next, err := o.peekByte()
		if err != nil {
			return nil
		}
		if (next >= '0' && next <= '9') || next == '.' || next == 'e' || next == 'E' || next == '+' || next == '-' {
			_, _ = o.readByte()
			continue
		}
		return nil
	}
}

func readJSONSpanBytes(f *os.File, span jsonSpan, maxBytes int64) ([]byte, error) {
	if span.length < 0 || span.length > maxBytes {
		return nil, fmt.Errorf("%w: json element exceeds %d bytes", ErrClaimEvidenceIntegrity, maxBytes)
	}
	buf := make([]byte, span.length)
	if _, err := f.ReadAt(buf, span.offset); err != nil {
		return nil, err
	}
	return buf, nil
}

func readCanonicalObjectKey(f *os.File, o *offsetByteReader) (string, error) {
	start := o.offset
	if err := skipJSONString(o); err != nil {
		return "", err
	}
	raw, err := readJSONSpanBytes(f, jsonSpan{offset: start, length: o.offset - start}, 1024)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("%w: invalid UTF-8 object key", ErrClaimEvidenceIntegrity)
	}
	var key string
	if err := json.Unmarshal(raw, &key); err != nil {
		return "", fmt.Errorf("%w: invalid object key", ErrClaimEvidenceIntegrity)
	}
	return key, nil
}

func scanCanonicalBundleTopLevel(f *os.File, size int64) (map[string]jsonSpan, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	o := &offsetByteReader{r: bufio.NewReaderSize(f, claimExportSpoolChunkBytes)}
	b, err := o.readByte()
	if err != nil || b != '{' {
		return nil, fmt.Errorf("%w: bundle must be canonical json object", ErrClaimEvidenceIntegrity)
	}
	spans := make(map[string]jsonSpan, 14)
	prevKey := ""
	hasPrev := false
	for {
		key, err := readCanonicalObjectKey(f, o)
		if err != nil {
			return nil, err
		}
		if hasPrev && key <= prevKey {
			return nil, fmt.Errorf("%w: bundle keys not strictly canonical sorted", ErrClaimEvidenceIntegrity)
		}
		prevKey = key
		hasPrev = true
		colon, err := o.readByte()
		if err != nil || colon != ':' {
			return nil, fmt.Errorf("%w: expected ':' in canonical bundle", ErrClaimEvidenceIntegrity)
		}
		valStart := o.offset
		if err := skipJSONValue(o, 1); err != nil {
			return nil, err
		}
		spans[key] = jsonSpan{offset: valStart, length: o.offset - valStart}
		sep, err := o.readByte()
		if err != nil {
			return nil, fmt.Errorf("%w: unterminated canonical bundle", ErrClaimEvidenceIntegrity)
		}
		if sep == '}' {
			break
		}
		if sep != ',' {
			return nil, fmt.Errorf("%w: non-canonical bundle separator", ErrClaimEvidenceIntegrity)
		}
	}
	if o.offset != size {
		return nil, fmt.Errorf("%w: unexpected trailing bytes in bundle", ErrClaimEvidenceIntegrity)
	}
	required := []string{
		"answer_identity",
		"claim_count",
		"claim_evidence",
		"claim_inventory",
		"incomplete_reason",
		"inventory_status",
		"material_summary",
		"parent_verification_id",
		"record_kind",
		"row_count",
		"schema_version",
		"scope_summary",
		"verification_id",
		"verification_status",
	}
	if len(spans) != len(required) {
		return nil, fmt.Errorf("%w: unexpected top-level bundle key count", ErrClaimEvidenceIntegrity)
	}
	for _, k := range required {
		if _, ok := spans[k]; !ok {
			return nil, fmt.Errorf("%w: missing bundle key %q", ErrClaimEvidenceIntegrity, k)
		}
	}
	return spans, nil
}

func iterCanonicalArraySpans(
	ctx context.Context,
	f *os.File,
	arrSpan jsonSpan,
	fn func(elem jsonSpan) error,
) error {
	if _, err := f.Seek(arrSpan.offset, io.SeekStart); err != nil {
		return err
	}
	o := &offsetByteReader{r: bufio.NewReaderSize(io.LimitReader(f, arrSpan.length), claimExportSpoolChunkBytes)}
	b, err := o.readByte()
	if err != nil || b != '[' {
		return fmt.Errorf("%w: expected json array", ErrClaimEvidenceIntegrity)
	}
	next, err := o.peekByte()
	if err != nil {
		return fmt.Errorf("%w: unterminated json array", ErrClaimEvidenceIntegrity)
	}
	if next == ']' {
		_, _ = o.readByte()
		if o.offset != arrSpan.length {
			return fmt.Errorf("%w: trailing bytes after array", ErrClaimEvidenceIntegrity)
		}
		return nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		elemStart := arrSpan.offset + o.offset
		if err := skipJSONValue(o, 1); err != nil {
			return err
		}
		elemLen := (arrSpan.offset + o.offset) - elemStart
		sep, err := o.readByte()
		if err != nil {
			return fmt.Errorf("%w: unterminated json array", ErrClaimEvidenceIntegrity)
		}
		if sep != ',' && sep != ']' {
			return fmt.Errorf("%w: non-canonical array delimiter", ErrClaimEvidenceIntegrity)
		}
		if err := fn(jsonSpan{offset: elemStart, length: elemLen}); err != nil {
			return err
		}
		if sep == ']' {
			if o.offset != arrSpan.length {
				return fmt.Errorf("%w: trailing bytes after array", ErrClaimEvidenceIntegrity)
			}
			return nil
		}
	}
}

func spoolAndHashCanonicalBundle(
	ctx context.Context,
	rc io.ReadCloser,
	wantSize int64,
	wantSHA string,
) (*os.File, func(), error) {
	if wantSize < 0 || wantSize > MaxClaimExportBundleBytes {
		return nil, func() {}, fmt.Errorf("%w: bundle size %d out of range", ErrClaimEvidenceIntegrity, wantSize)
	}
	tmp, err := os.CreateTemp("", "phytomni-c3-export-*")
	if err != nil {
		return nil, func() {}, err
	}
	cleanup := func() {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	hasher := sha256.New()
	buf := make([]byte, claimExportSpoolChunkBytes)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			cleanup()
			return nil, func() {}, err
		}
		n, readErr := rc.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > wantSize {
				cleanup()
				return nil, func() {}, fmt.Errorf("%w: bundle exceeds declared size_bytes", ErrClaimEvidenceIntegrity)
			}
			if _, err := hasher.Write(buf[:n]); err != nil {
				cleanup()
				return nil, func() {}, err
			}
			if _, err := tmp.Write(buf[:n]); err != nil {
				cleanup()
				return nil, func() {}, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			cleanup()
			return nil, func() {}, readErr
		}
	}
	if written != wantSize {
		cleanup()
		return nil, func() {}, fmt.Errorf("%w: bundle byte length %d != %d", ErrClaimEvidenceIntegrity, written, wantSize)
	}
	if hex.EncodeToString(hasher.Sum(nil)) != wantSHA {
		cleanup()
		return nil, func() {}, fmt.Errorf("%w: bundle digest mismatch", ErrClaimEvidenceIntegrity)
	}
	if wantSize >= 3 {
		var bom [3]byte
		if _, err := tmp.ReadAt(bom[:], 0); err != nil {
			cleanup()
			return nil, func() {}, err
		}
		if bom[0] == 0xEF && bom[1] == 0xBB && bom[2] == 0xBF {
			cleanup()
			return nil, func() {}, fmt.Errorf("%w: UTF-8 BOM is forbidden", ErrClaimEvidenceIntegrity)
		}
	}
	return tmp, cleanup, nil
}

func decodeStrictObjectSpan[T any](raw []byte, path string) (T, error) {
	var zero T
	if _, err := citation.DecodeStrictC3JSON(raw, path); err != nil {
		return zero, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	var out T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return zero, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	canon, err := citation.CanonicalC3(out)
	if err != nil {
		return zero, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if !bytes.Equal(raw, canon) {
		return zero, fmt.Errorf("%w: non-canonical bytes at %s", ErrClaimEvidenceIntegrity, path)
	}
	return out, nil
}

func decodeRawBundleAnswerIdentity(raw []byte) (citation.C3AnswerIdentity, error) {
	parsed, err := citation.DecodeStrictC3JSON(raw, "answer_identity")
	if err != nil {
		return citation.C3AnswerIdentity{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj == nil {
		return citation.C3AnswerIdentity{}, fmt.Errorf("%w: answer_identity must be object", ErrClaimEvidenceIntegrity)
	}
	kind, _ := obj["kind"].(string)
	var id citation.C3AnswerIdentity
	switch kind {
	case "v2":
		if len(obj) != 5 {
			return citation.C3AnswerIdentity{}, fmt.Errorf("%w: invalid v2 answer_identity keys", ErrClaimEvidenceIntegrity)
		}
		execID, ok1 := obj["execution_id"].(string)
		msgID, ok2 := obj["message_id"].(string)
		rev, ok3 := obj["output_revision"].(int64)
		sha, ok4 := obj["answer_sha256"].(string)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return citation.C3AnswerIdentity{}, fmt.Errorf("%w: invalid v2 answer_identity field types", ErrClaimEvidenceIntegrity)
		}
		id = citation.C3AnswerIdentity{Kind: "v2", ExecutionID: execID, MessageID: msgID, OutputRevision: &rev, AnswerSHA256: sha}
	case "non_v2":
		if len(obj) != 3 {
			return citation.C3AnswerIdentity{}, fmt.Errorf("%w: invalid non_v2 answer_identity keys", ErrClaimEvidenceIntegrity)
		}
		ansID, ok1 := obj["answer_id"].(string)
		sha, ok2 := obj["answer_sha256"].(string)
		if !ok1 || !ok2 {
			return citation.C3AnswerIdentity{}, fmt.Errorf("%w: invalid non_v2 answer_identity field types", ErrClaimEvidenceIntegrity)
		}
		id = citation.C3AnswerIdentity{Kind: "non_v2", AnswerID: ansID, AnswerSHA256: sha}
	default:
		return citation.C3AnswerIdentity{}, fmt.Errorf("%w: invalid answer_identity kind", ErrClaimEvidenceIntegrity)
	}
	canon, err := citation.CanonicalC3(id)
	if err != nil {
		return citation.C3AnswerIdentity{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if !bytes.Equal(raw, canon) {
		return citation.C3AnswerIdentity{}, fmt.Errorf("%w: non-canonical answer_identity bytes", ErrClaimEvidenceIntegrity)
	}
	return id, nil
}

func decodeRawBundleMeta(f *os.File, spans map[string]jsonSpan, ref citation.EvidenceRef) (ExportBundleMeta, error) {
	read := func(key string) ([]byte, error) {
		return readJSONSpanBytes(f, spans[key], maxClaimExportElementBytes)
	}
	verRaw, err := read("schema_version")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	verVal, err := citation.DecodeStrictC3JSON(verRaw, "schema_version")
	if err != nil || verVal != int64(claimExportSchemaVersion) {
		return ExportBundleMeta{}, fmt.Errorf("%w: invalid bundle schema_version", ErrClaimEvidenceIntegrity)
	}
	ansRaw, err := read("answer_identity")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	ansID, err := decodeRawBundleAnswerIdentity(ansRaw)
	if err != nil {
		return ExportBundleMeta{}, err
	}
	if !exportAnswerIdentityEqual(ansID, ref.AnswerIdentity) {
		return ExportBundleMeta{}, fmt.Errorf("%w: bundle answer_identity mismatch", ErrClaimEvidenceIntegrity)
	}
	decodeStr := func(key string) (string, error) {
		raw, err := read(key)
		if err != nil {
			return "", err
		}
		v, err := citation.DecodeStrictC3JSON(raw, key)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
		}
		s, ok := v.(string)
		if !ok {
			return "", fmt.Errorf("%w: %s must be string", ErrClaimEvidenceIntegrity, key)
		}
		return s, nil
	}
	decodeOptStr := func(key string) (*string, error) {
		raw, err := read(key)
		if err != nil {
			return nil, err
		}
		v, err := citation.DecodeStrictC3JSON(raw, key)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
		}
		if v == nil {
			return nil, nil
		}
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("%w: %s must be string or null", ErrClaimEvidenceIntegrity, key)
		}
		return &s, nil
	}
	decodeInt := func(key string) (int64, error) {
		raw, err := read(key)
		if err != nil {
			return 0, err
		}
		v, err := citation.DecodeStrictC3JSON(raw, key)
		if err != nil {
			return 0, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
		}
		i, ok := v.(int64)
		if !ok {
			return 0, fmt.Errorf("%w: %s must be integer", ErrClaimEvidenceIntegrity, key)
		}
		return i, nil
	}
	verID, err := decodeStr("verification_id")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	if verID != ref.VerificationID {
		return ExportBundleMeta{}, fmt.Errorf("%w: bundle verification_id mismatch", ErrClaimEvidenceIntegrity)
	}
	recKind, err := decodeStr("record_kind")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	parentVerID, err := decodeOptStr("parent_verification_id")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	scopeSummary, err := decodeStr("scope_summary")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	invStatus, err := decodeStr("inventory_status")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	verStatus, err := decodeStr("verification_status")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	incReason, err := decodeOptStr("incomplete_reason")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	claimCount, err := decodeInt("claim_count")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	rowCount, err := decodeInt("row_count")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	if claimCount != ref.ClaimCount || rowCount != ref.RowCount {
		return ExportBundleMeta{}, fmt.Errorf("%w: bundle counts mismatch ref", ErrClaimEvidenceIntegrity)
	}
	matRaw, err := read("material_summary")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	materials, err := decodeStrictObjectSpan[[]citation.C3MaterialSummaryEntry](matRaw, "material_summary")
	if err != nil {
		return ExportBundleMeta{}, err
	}
	if materials == nil {
		return ExportBundleMeta{}, fmt.Errorf("%w: material_summary must be array", ErrClaimEvidenceIntegrity)
	}
	meta := ExportBundleMeta{
		AnswerIdentity:       ansID,
		VerificationID:       verID,
		RecordKind:           recKind,
		ParentVerificationID: parentVerID,
		ScopeSummary:         scopeSummary,
		InventoryStatus:      invStatus,
		VerificationStatus:   verStatus,
		IncompleteReason:     incReason,
		ClaimCount:           claimCount,
		RowCount:             rowCount,
		MaterialSummary:      materials,
		ContentSHA256:        ref.ContentSHA256,
	}
	if err := validateExportPagedMeta(meta); err != nil {
		return ExportBundleMeta{}, err
	}
	// Validate MaterialSummary entries using DecodeEvidenceBundle on an empty stub.
	stub := citation.EvidenceBundle{
		SchemaVersion:        claimExportSchemaVersion,
		AnswerIdentity:       meta.AnswerIdentity,
		VerificationID:       meta.VerificationID,
		RecordKind:           meta.RecordKind,
		ParentVerificationID: meta.ParentVerificationID,
		ScopeSummary:         meta.ScopeSummary,
		InventoryStatus:      meta.InventoryStatus,
		VerificationStatus:   meta.VerificationStatus,
		IncompleteReason:     meta.IncompleteReason,
		ClaimCount:           0,
		RowCount:             0,
		MaterialSummary:      meta.MaterialSummary,
		ClaimInventory:       []citation.C3ClaimInventoryItem{},
		ClaimEvidence:        []citation.C3ClaimEvidenceRow{},
	}
	stubBytes, err := citation.CanonicalC3(stub)
	if err != nil {
		return ExportBundleMeta{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if _, err := citation.DecodeEvidenceBundle(stubBytes); err != nil {
		return ExportBundleMeta{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return meta, nil
}

func validateSingleRawClaimItem(meta ExportBundleMeta, item citation.C3ClaimInventoryItem) error {
	stub := citation.EvidenceBundle{
		SchemaVersion:        claimExportSchemaVersion,
		AnswerIdentity:       meta.AnswerIdentity,
		VerificationID:       meta.VerificationID,
		RecordKind:           meta.RecordKind,
		ParentVerificationID: meta.ParentVerificationID,
		ScopeSummary:         meta.ScopeSummary,
		InventoryStatus:      meta.InventoryStatus,
		VerificationStatus:   meta.VerificationStatus,
		IncompleteReason:     meta.IncompleteReason,
		ClaimCount:           1,
		RowCount:             0,
		MaterialSummary:      []citation.C3MaterialSummaryEntry{},
		ClaimInventory:       []citation.C3ClaimInventoryItem{item},
		ClaimEvidence:        []citation.C3ClaimEvidenceRow{},
	}
	raw, err := citation.CanonicalC3(stub)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if _, err := citation.DecodeEvidenceBundle(raw); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return nil
}

func validateSingleRawEvidenceRow(
	meta ExportBundleMeta,
	claimMeta rawExportClaimMeta,
	row citation.C3ClaimEvidenceRow,
) error {
	seenOcc := make(map[string]struct{}, len(row.Associations))
	stubOccs := make([]citation.C3ClaimOccurrence, 0, len(row.Associations))
	for _, assoc := range row.Associations {
		if assoc.OccurrenceID == nil {
			continue
		}
		if _, ok := claimMeta.occIDs[*assoc.OccurrenceID]; !ok {
			return fmt.Errorf("%w: unknown occurrence_id %q", ErrClaimEvidenceIntegrity, *assoc.OccurrenceID)
		}
		if _, dup := seenOcc[*assoc.OccurrenceID]; dup {
			continue
		}
		seenOcc[*assoc.OccurrenceID] = struct{}{}
		stubOccs = append(stubOccs, citation.C3ClaimOccurrence{
			OccurrenceID:      *assoc.OccurrenceID,
			Quote:             "x",
			Context:           "x",
			Start:             0,
			End:               1,
			CandidateLocators: []citation.C3CandidateLocator{},
			OriginalCitations: []citation.C3OriginalCitationCheck{},
		})
	}
	if len(stubOccs) == 0 {
		stubOccs = []citation.C3ClaimOccurrence{{
			OccurrenceID:      "stub-occ",
			Quote:             "x",
			Context:           "x",
			Start:             0,
			End:               1,
			CandidateLocators: []citation.C3CandidateLocator{},
			OriginalCitations: []citation.C3OriginalCitationCheck{},
		}}
	}
	var incReason *string
	if claimMeta.checkStatus == "incomplete" || claimMeta.checkStatus == "no_checkable_material" {
		r := "stub"
		incReason = &r
	}
	scopeStatus := "in_scope"
	inTarget := true
	if claimMeta.checkStatus == "out_of_scope" {
		scopeStatus = "out_of_scope"
		inTarget = false
	}
	stubClaim := citation.C3ClaimInventoryItem{
		ClaimID:          row.ClaimID,
		Text:             claimMeta.text,
		Qualifiers:       []string{},
		InTargetScope:    inTarget,
		ScopeStatus:      scopeStatus,
		CheckStatus:      claimMeta.checkStatus,
		IncompleteReason: incReason,
		Occurrences:      stubOccs,
	}
	stub := citation.EvidenceBundle{
		SchemaVersion:        claimExportSchemaVersion,
		AnswerIdentity:       meta.AnswerIdentity,
		VerificationID:       meta.VerificationID,
		RecordKind:           meta.RecordKind,
		ParentVerificationID: meta.ParentVerificationID,
		ScopeSummary:         meta.ScopeSummary,
		InventoryStatus:      meta.InventoryStatus,
		VerificationStatus:   meta.VerificationStatus,
		IncompleteReason:     meta.IncompleteReason,
		ClaimCount:           1,
		RowCount:             1,
		MaterialSummary:      []citation.C3MaterialSummaryEntry{},
		ClaimInventory:       []citation.C3ClaimInventoryItem{stubClaim},
		ClaimEvidence:        []citation.C3ClaimEvidenceRow{row},
	}
	raw, err := citation.CanonicalC3(stub)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if _, err := citation.DecodeEvidenceBundle(raw); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return nil
}

func ptrStrOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func exportAnswerIdentityEqual(a, b citation.C3AnswerIdentity) bool {
	if a.Kind != b.Kind || a.AnswerSHA256 != b.AnswerSHA256 {
		return false
	}
	if a.Kind == "non_v2" {
		return a.AnswerID == b.AnswerID
	}
	if a.ExecutionID != b.ExecutionID || a.MessageID != b.MessageID {
		return false
	}
	if a.OutputRevision == nil || b.OutputRevision == nil {
		return a.OutputRevision == b.OutputRevision
	}
	return *a.OutputRevision == *b.OutputRevision
}

func writeExportRawBundleRecord(
	ctx context.Context,
	dst io.Writer,
	batchID string,
	recordSeq int64,
	scope string,
	src *ExportRawBundleSource,
) error {
	rc := src.Stream
	src.Stream = nil
	if rc == nil {
		var err error
		rc, err = src.Open(ctx)
		if err != nil {
			return err
		}
	}
	defer func() { _ = rc.Close() }()

	tmp, cleanup, err := spoolAndHashCanonicalBundle(ctx, rc, src.Ref.SizeBytes, src.Ref.ContentSHA256)
	if err != nil {
		return err
	}
	defer cleanup()
	// Close the upstream reader promptly once spooled locally.
	_ = rc.Close()

	spans, err := scanCanonicalBundleTopLevel(tmp, src.Ref.SizeBytes)
	if err != nil {
		return err
	}
	meta, err := decodeRawBundleMeta(tmp, spans, src.Ref)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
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

	claimMetaByID := make(map[string]rawExportClaimMeta, cappedSliceHint(meta.ClaimCount))
	seenOccs := make(map[string]struct{}, cappedSliceHint(meta.ClaimCount))
	var claimCount int64
	var lineSeq int64 = 1

	err = iterCanonicalArraySpans(ctx, tmp, spans["claim_inventory"], func(elem jsonSpan) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if claimCount >= meta.ClaimCount {
			return fmt.Errorf("%w: claim_inventory exceeds claim_count", ErrClaimEvidenceIntegrity)
		}
		raw, err := readJSONSpanBytes(tmp, elem, maxClaimExportElementBytes)
		if err != nil {
			return err
		}
		item, err := decodeStrictObjectSpan[citation.C3ClaimInventoryItem](raw, "claim")
		if err != nil {
			return err
		}
		if err := validateSingleRawClaimItem(meta, item); err != nil {
			return err
		}
		if _, dup := claimMetaByID[item.ClaimID]; dup {
			return fmt.Errorf("%w: duplicate claim_id %q", ErrClaimEvidenceIntegrity, item.ClaimID)
		}
		occSet := make(map[string]struct{}, len(item.Occurrences))
		for _, occ := range item.Occurrences {
			if _, dup := seenOccs[occ.OccurrenceID]; dup {
				return fmt.Errorf("%w: duplicate occurrence_id %q", ErrClaimEvidenceIntegrity, occ.OccurrenceID)
			}
			seenOccs[occ.OccurrenceID] = struct{}{}
			occSet[occ.OccurrenceID] = struct{}{}
		}
		claimMetaByID[item.ClaimID] = rawExportClaimMeta{
			text:        item.Text,
			checkStatus: item.CheckStatus,
			occIDs:      occSet,
		}
		claimCount++
		lineSeq++
		return writeCanonicalJSONLine(dst, exportClaimLine(batchID, recordSeq, lineSeq, scope, bundleState, meta.VerificationID, item))
	})
	if err != nil {
		return err
	}
	if claimCount != meta.ClaimCount {
		return fmt.Errorf("%w: claim_count %d != decoded %d", ErrClaimEvidenceIntegrity, meta.ClaimCount, claimCount)
	}

	seenKeys := make(map[rawExportRowKey]struct{}, cappedSliceHint(meta.RowCount))
	rowCounts := make(map[string]int, cappedSliceHint(meta.ClaimCount))
	unsupportedClaims := make(map[string]bool)
	var rowCount int64

	err = iterCanonicalArraySpans(ctx, tmp, spans["claim_evidence"], func(elem jsonSpan) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rowCount >= meta.RowCount {
			return fmt.Errorf("%w: claim_evidence exceeds row_count", ErrClaimEvidenceIntegrity)
		}
		raw, err := readJSONSpanBytes(tmp, elem, maxClaimExportElementBytes)
		if err != nil {
			return err
		}
		row, err := decodeStrictObjectSpan[citation.C3ClaimEvidenceRow](raw, "evidence")
		if err != nil {
			return err
		}
		cm, ok := claimMetaByID[row.ClaimID]
		if !ok {
			return fmt.Errorf("%w: orphan claim_id %q", ErrClaimEvidenceIntegrity, row.ClaimID)
		}
		if row.Text != cm.text {
			return fmt.Errorf("%w: evidence row text mismatch", ErrClaimEvidenceIntegrity)
		}
		if err := validateSingleRawEvidenceRow(meta, cm, row); err != nil {
			return err
		}
		rk := rawExportRowKey{
			claimID: row.ClaimID,
			docID:   ptrStrOrEmpty(row.DocID),
			version: ptrStrOrEmpty(row.Version),
			locator: ptrStrOrEmpty(row.Locator),
		}
		if _, dup := seenKeys[rk]; dup {
			return fmt.Errorf("%w: duplicate claim_evidence key", ErrClaimEvidenceIntegrity)
		}
		seenKeys[rk] = struct{}{}
		rowCounts[row.ClaimID]++
		if row.Relation == "unsupported" {
			unsupportedClaims[row.ClaimID] = true
		}
		if unsupportedClaims[row.ClaimID] && rowCounts[row.ClaimID] > 1 {
			return fmt.Errorf("%w: unsupported row cannot coexist with other rows", ErrClaimEvidenceIntegrity)
		}
		rowCount++
		lineSeq++
		return writeCanonicalJSONLine(dst, exportEvidenceLine(batchID, recordSeq, lineSeq, scope, bundleState, meta.VerificationID, row))
	})
	if err != nil {
		return err
	}
	if rowCount != meta.RowCount {
		return fmt.Errorf("%w: row_count %d != decoded %d", ErrClaimEvidenceIntegrity, meta.RowCount, rowCount)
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
