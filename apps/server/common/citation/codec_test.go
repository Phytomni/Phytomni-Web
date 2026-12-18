package citation

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestRowsReviewedContract(t *testing.T) {
	data, err := os.ReadFile("../document_format/testdata/cited-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		References json.RawMessage `json:"references"`
		Expected   struct {
			Sentences []string `json:"sentences"`
			Emphasis  []struct {
				Index int `json:"index"`
				Run
			} `json:"emphasis"`
			Links []struct {
				Index int `json:"index"`
				Link
			} `json:"links"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	original := append([]byte(nil), fixture.References...)
	normalized, err := NormalizeRows(fixture.References)
	if err != nil {
		t.Fatal(err)
	}
	again, err := NormalizeRows(normalized)
	if err != nil || !bytes.Equal(normalized, again) || !bytes.Equal(original, fixture.References) {
		t.Fatal("normalization changed source or was not idempotent")
	}
	rows, err := DecodeRows(normalized)
	if err != nil {
		t.Fatal(err)
	}
	var observed struct {
		Sentences []string `json:"sentences"`
		Emphasis  []struct {
			Index int `json:"index"`
			Run
		} `json:"emphasis"`
		Links []struct {
			Index int `json:"index"`
			Link
		} `json:"links"`
	}
	for i, row := range rows {
		observed.Sentences = append(observed.Sentences, PlainText(row.Citation))
		for _, run := range row.Citation.Runs {
			if run.Bold || run.Italic {
				observed.Emphasis = append(observed.Emphasis, struct {
					Index int `json:"index"`
					Run
				}{i + 1, run})
			}
		}
		for _, link := range row.Citation.Links {
			observed.Links = append(observed.Links, struct {
				Index int `json:"index"`
				Link
			}{i + 1, link})
		}
	}
	if !reflect.DeepEqual(observed, fixture.Expected) {
		t.Fatalf("reviewed oracle mismatch: got %+v want %+v", observed, fixture.Expected)
	}
	frontend, err := os.ReadFile("../../../web/tests/fixtures/cited-contract.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(frontend, normalized) {
		t.Fatal("frontend fixture drift: regenerate from report-fixture references.json, never update the oracle")
	}
}

func TestRowsPreserveMalformedSlots(t *testing.T) {
	raw := json.RawMessage(`[{"title":"First"},null,{"title":"Third","ar":"e123","formatted_citation":"Rich *citation*."},42,[],{"title":{"private":"value"},"file_id":"secret-id"}]`)
	one, err := NormalizeRows(raw)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(one, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 {
		t.Fatalf("shifted reference slots: %d", len(rows))
	}
	two, err := NormalizeRows(one)
	if err != nil || !bytes.Equal(one, two) {
		t.Fatal("normalization is not idempotent")
	}
	if string(rows[2]["ar"]) != `"e123"` || string(rows[2]["formatted_citation"]) != `"Rich *citation*."` {
		t.Fatal("source fields lost")
	}
	decoded, err := DecodeRows(one)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{1, 3, 4, 5} {
		if PlainText(decoded[i].Citation) != "Reference details unavailable." {
			t.Fatalf("slot %d not neutral: %+v", i, decoded[i])
		}
	}
	if bytes.Contains(one, []byte("secret-id")) || bytes.Contains(one, []byte("private")) {
		t.Fatal("arbitrary source data exposed")
	}
}

func TestRowsRootAndScalarFields(t *testing.T) {
	for _, raw := range []string{"", "null", "[]"} {
		got, err := NormalizeRows(json.RawMessage(raw))
		if err != nil || string(got) != "[]" {
			t.Fatalf("empty %q: %s %v", raw, got, err)
		}
	}
	for _, raw := range []string{`{"bad":"private-source"}`, `"secret"`, `123`, `[`} {
		_, err := NormalizeRows(json.RawMessage(raw))
		if !errors.Is(err, ErrInvalidReferences) || err.Error() != "invalid reference payload" {
			t.Fatalf("root error: %v", err)
		}
	}
	got, err := NormalizeRows(json.RawMessage(`[{"title":"T","vl":12,"py":2026,"pm":12345,"citation":{"runs":[{"text":"forged"}]}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(got, []byte("forged")) || !bytes.Contains(got, []byte(`"vl":"12"`)) {
		t.Fatalf("bad canonical row: %s", got)
	}
}

func TestRowsInternalIdentity(t *testing.T) {
	raw := json.RawMessage(`[{"file_id":"private\\path\u002did"},{"file_id":123456789012345678901234567890},{"file_id":1.2300e+42},{"file_id":{"private":"object"}},{"file_id":["array"]},{"file_id":true},{"file_id":null},{}]`)
	rows, err := DecodeRows(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`"private\\path\u002did"`, "123456789012345678901234567890", "1.2300e+42", "", "", "", "", ""}
	if len(rows) != len(want) {
		t.Fatal("identity slots shifted")
	}
	for i, row := range rows {
		if string(row.FileID) != want[i] {
			t.Errorf("slot %d identity = %s, want %s", i, row.FileID, want[i])
		}
		if row.Source.Title != "" || PlainText(row.Citation) != "Reference details unavailable." || Markdown(row.Citation) != "Reference details unavailable." {
			t.Errorf("identity became presentation in slot %d", i)
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(encoded, []byte("file_id")) || bytes.Contains(encoded, []byte("FileID")) || bytes.Contains(encoded, []byte("private")) {
			t.Errorf("internal identity exposed: %s", encoded)
		}
	}
	public, err := NormalizeRows(raw)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(public, []byte("file_id")) || bytes.Contains(public, []byte("private")) || bytes.Contains(public, []byte("123456789012345678901234567890")) || bytes.Contains(public, []byte("1.2300e+42")) {
		t.Fatal("identity exposed in public rows")
	}
}

func TestClaimEvidenceDecodeNormalizeDeduplicateAndRedact(t *testing.T) {
	for _, raw := range []string{"", "null", "[]"} {
		items, err := NormalizeClaimEvidenceRows(json.RawMessage(raw))
		if err != nil || len(items) != 0 || items == nil {
			t.Fatalf("empty %q: items=%#v err=%v", raw, items, err)
		}
	}

	for _, bad := range []string{`{"bad":"object"}`, `"str"`, `[null]`, `[42]`, `[{"claim_id":"","text":"t"}]`, `[{"claim_id":"c1"}]`, `[{"claim_id":"c1","text":"t","ref_index":0}]`, `[{"claim_id":"c1","text":"t","ref_index":-1}]`, `[{"claim_id":"c1","text":"t","ref_index":"1"}]`, `[{"claim_id":"c1","text":123}]`} {
		if _, err := NormalizeClaimEvidenceRows(json.RawMessage(bad)); !errors.Is(err, ErrInvalidClaimEvidence) {
			t.Fatalf("expected ErrInvalidClaimEvidence for %s, got %v", bad, err)
		}
	}

	raw := json.RawMessage(`[
		{"claim_id":"c1","claim_text":"Claim 1 via alias","doc_id":"doc-1","version":"v1","locator":"sec. 2","relation":"supports","evidence_excerpt":"Raw excerpt A","ref_index":2},
		{"claim_id":"c1","text":"Claim 1 duplicate","doc_id":"doc-1","version":"v1","locator":"sec. 2","relation":"supports","excerpt_redacted":true},
		{"claim_id":"c1","text":"Claim 1 second locator","doc_id":"doc-1","version":"v1","locator":"table 1","relation":"conflicts","evidence_excerpt":"Raw excerpt B"},
		{"claim_id":"c2","text":"Claim 2 same doc same locator","doc_id":"doc-1","version":"v1","locator":"sec. 2","relation":"related","evidence_excerpt":"Raw excerpt C"},
		{"claim_id":"c3","text":"Unknown doc must not link first ref","doc_id":"","locator":"p. 3","relation":"supports","ref_index":1},
		{"claim_id":"c4","text":"Empty locator becomes unlocated","doc_id":"doc-2","version":null,"locator":"","relation":"supports","evidence_excerpt":null,"ref_index":null},
		{"claim_id":"c5","text":"Unrecognized relation becomes unlocated","doc_id":"doc-2","locator":"p. 5","relation":"bogus"}
	]`)

	decoded, err := DecodeClaimEvidenceRows(raw)
	if err != nil {
		t.Fatalf("DecodeClaimEvidenceRows failed: %v", err)
	}
	if len(decoded) != 7 {
		t.Fatalf("decoded len = %d, want 7", len(decoded))
	}
	if decoded[0].Text != "Claim 1 via alias" || decoded[0].RefIndex == nil || *decoded[0].RefIndex != 2 {
		t.Fatalf("decoded[0] = %#v", decoded[0])
	}
	if decoded[4].RefIndex != nil {
		t.Fatalf("absent doc_id fabricated/retained ref_index: %#v", decoded[4])
	}
	if decoded[5].Relation != ClaimRelationUnlocated || decoded[6].Relation != ClaimRelationUnlocated {
		t.Fatalf("relation normalization failed: %#v %#v", decoded[5], decoded[6])
	}

	normalized, err := NormalizeClaimEvidenceRows(raw)
	if err != nil {
		t.Fatalf("NormalizeClaimEvidenceRows failed: %v", err)
	}
	if len(normalized) != 6 {
		t.Fatalf("normalized len = %d, want 6 (only exact composite key collapsed)", len(normalized))
	}
	// Duplicate merged fail-closed because second duplicate had excerpt_redacted=true.
	if !normalized[0].ExcerptRedacted || normalized[0].EvidenceExcerpt != "" {
		t.Fatalf("duplicate did not preserve fail-closed redaction: %#v", normalized[0])
	}
	// Two distinct locators on same doc_id & same claim_id stay separate.
	if normalized[1].ClaimID != "c1" || normalized[1].Locator != "table 1" || normalized[1].Relation != ClaimRelationConflicts {
		t.Fatalf("second locator collapsed: %#v", normalized[1])
	}
	// Distinct claim on same doc_id & same locator stays separate.
	if normalized[2].ClaimID != "c2" || normalized[2].DocID != "doc-1" || normalized[2].Locator != "sec. 2" {
		t.Fatalf("distinct claim collapsed: %#v", normalized[2])
	}

	// Fail-closed redaction with nil policy.
	redacted := RedactClaimEvidence(normalized, nil)
	if len(redacted) != 6 {
		t.Fatalf("redacted len = %d", len(redacted))
	}
	if redacted[1].EvidenceExcerpt != "" || !redacted[1].ExcerptRedacted || redacted[1].ClaimID != "c1" || redacted[1].Locator != "table 1" {
		t.Fatalf("fail-closed nil policy failed: %#v", redacted[1])
	}
	if redacted[2].EvidenceExcerpt != "" || !redacted[2].ExcerptRedacted {
		t.Fatalf("fail-closed nil policy leaked excerpt: %#v", redacted[2])
	}
	// Metadata-only item without excerpt stays unredacted-flagged when there was no excerpt.
	if redacted[5].ExcerptRedacted || redacted[5].EvidenceExcerpt != "" {
		t.Fatalf("metadata-only item unexpectedly flagged redacted: %#v", redacted[5])
	}
	// Original slice not mutated.
	if normalized[1].EvidenceExcerpt != "Raw excerpt B" {
		t.Fatalf("RedactClaimEvidence mutated input slice: %#v", normalized[1])
	}

	// Selective authorization preserves authorized excerpt while redacting unauthorized and already-redacted items.
	selective := RedactClaimEvidence(normalized, func(docID string) bool {
		return docID == "doc-1"
	})
	if selective[0].EvidenceExcerpt != "" || !selective[0].ExcerptRedacted {
		t.Fatalf("already-redacted item unredacted: %#v", selective[0])
	}
	if selective[1].EvidenceExcerpt != "Raw excerpt B" || selective[1].ExcerptRedacted {
		t.Fatalf("authorized item wrongly redacted: %#v", selective[1])
	}
}
