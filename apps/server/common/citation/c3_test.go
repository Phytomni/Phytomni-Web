package citation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

const (
	c3TestPackRel       = "../../external/bot/testdata/head/claim-evidence/v2"
	c3TestLockRel       = "../../external/bot/testdata/head/claim-evidence-v2.lock.json"
	c3TestSourceRel     = "../../external/bot/testdata/head/claim-evidence-v2.SOURCE"
	c3PinnedRepo        = "Phytomni-Bot"
	c3PinnedPackPath    = "docs/contracts/claim-evidence/v2"
	c3PinnedDefSHA      = "9c698a87818d3b60ac213666bd996e46ce3acc77"
	c3PinnedManifestSHA = "42256b0015f75e91e1ce9ef3236a4654595b23eb60b61e6b00cd4e3a2e1e1e38"
)

type c3LockFile struct {
	Repo           string `json:"repo"`
	PackPath       string `json:"pack_path"`
	DefSHA         string `json:"def_sha"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

type c3VectorsFile struct {
	Contract            string              `json:"contract"`
	SchemaVersion       int                 `json:"schema_version"`
	Status              string              `json:"status"`
	Answers             map[string]string   `json:"answers"`
	S21BenchmarkVectors []c3S21Benchmark    `json:"s21_benchmark_vectors"`
	S20Sequence         c3S20SequenceExpect `json:"s20_sequence"`
	S19RecipeExpected   c3S19RecipeExpect   `json:"s19_recipe_expected"`
	Vectors             []c3VectorEntry     `json:"vectors"`
}

type c3S21Benchmark struct {
	ID                    string `json:"id"`
	RawJSON               string `json:"raw_json"`
	ExpectedCanonicalUTF8 string `json:"expected_canonical_utf8"`
	ExpectedSHA256        string `json:"expected_sha256"`
}

type c3S20SequenceExpect struct {
	ArrivalOrder            []string `json:"arrival_order"`
	ActiveRevision          int64    `json:"active_revision"`
	ActiveVerificationID    string   `json:"active_verification_id"`
	ArchivedRevisions       []int64  `json:"archived_revisions"`
	ArchivedVerificationIDs []string `json:"archived_verification_ids"`
	OverwriteAllowed        bool     `json:"overwrite_allowed"`
}

type c3S19RecipeExpect struct {
	Fixture                     string `json:"fixture"`
	MinEventBoundaryBytes       int    `json:"min_event_boundary_bytes"`
	ExpectedClaimCount          int    `json:"expected_claim_count"`
	ExpectedRowCount            int    `json:"expected_row_count"`
	ExpectedSizeBytes           int    `json:"expected_size_bytes"`
	ExpectedContentSHA256       string `json:"expected_content_sha256"`
	SupportsRowCount            int    `json:"supports_row_count"`
	ContradictsRowCount         int    `json:"contradicts_row_count"`
	FirstContradictsByteOffsetG int    `json:"first_contradicts_byte_offset_gt"`
}

type c3VectorEntry struct {
	ID                    string   `json:"id"`
	Path                  string   `json:"path"`
	Kind                  string   `json:"kind"`
	Scenarios             []string `json:"scenarios"`
	ExpectedValid         bool     `json:"expected_valid"`
	ValidateAnswer        bool     `json:"validate_answer"`
	AnswerKey             string   `json:"answer_key"`
	ExpectedClaimCount    *int     `json:"expected_claim_count"`
	ExpectedRowCount      *int     `json:"expected_row_count"`
	ExpectedSizeBytes     *int     `json:"expected_size_bytes"`
	ExpectedContentSHA256 string   `json:"expected_content_sha256"`
	ExpectedRelations     []string `json:"expected_relations"`
	ExpectedDeliveryState string   `json:"expected_delivery_state"`
	ExpectedPageSHA256    string   `json:"expected_page_sha256"`
	ExpectedRecordCount   *int     `json:"expected_record_count"`
	ExpectedLineCount     *int     `json:"expected_line_count"`
	ExpectedBundleStates  []string `json:"expected_bundle_states"`
	ExpectedReasonCode    string   `json:"expected_reason_code"`
	ExpectedFieldPath     string   `json:"expected_field_path"`
}

type c3S19Recipe struct {
	RecipeVersion        int                      `json:"recipe_version"`
	SchemaVersion        int                      `json:"schema_version"`
	AnswerIdentityKind   string                   `json:"answer_identity_kind"`
	ExecutionID          string                   `json:"execution_id"`
	MessageID            string                   `json:"message_id"`
	OutputRevision       int64                    `json:"output_revision"`
	VerificationID       string                   `json:"verification_id"`
	RecordKind           string                   `json:"record_kind"`
	ParentVerificationID *string                  `json:"parent_verification_id"`
	ScopeSummary         string                   `json:"scope_summary"`
	InventoryStatus      string                   `json:"inventory_status"`
	VerificationStatus   string                   `json:"verification_status"`
	IncompleteReason     *string                  `json:"incomplete_reason"`
	MaterialSummary      []C3MaterialSummaryEntry `json:"material_summary"`
	AnswerText           string                   `json:"answer_text"`
	ClaimDefaults        c3S19ClaimDefaults       `json:"claim_defaults"`
	OccurrenceDefaults   c3S19OccurrenceDefaults  `json:"occurrence_defaults"`
	PadChar              string                   `json:"pad_char"`
	SnippetPadLength     int                      `json:"snippet_pad_length"`
	RowDefaults          c3S19RowDefaults         `json:"row_defaults"`
	RowGroups            []c3S19RowGroup          `json:"row_groups"`
}

type c3S19ClaimDefaults struct {
	ClaimID          string                `json:"claim_id"`
	Text             string                `json:"text"`
	Qualifiers       []string              `json:"qualifiers"`
	InTargetScope    bool                  `json:"in_target_scope"`
	ScopeStatus      string                `json:"scope_status"`
	CheckStatus      string                `json:"check_status"`
	HasConflict      bool                  `json:"has_conflict"`
	IncompleteReason *string               `json:"incomplete_reason"`
	ParentBinding    *C3ParentClaimBinding `json:"parent_binding"`
}

type c3S19OccurrenceDefaults struct {
	OccurrenceID      string                    `json:"occurrence_id"`
	Quote             string                    `json:"quote"`
	SectionID         *string                   `json:"section_id"`
	CandidateLocators []C3CandidateLocator      `json:"candidate_locators"`
	OriginalCitations []C3OriginalCitationCheck `json:"original_citations"`
}

type c3S19RowDefaults struct {
	Version            *string `json:"version"`
	VersionSource      *string `json:"version_source"`
	VersionByteLength  *int64  `json:"version_byte_length"`
	VerificationOrigin *string `json:"verification_origin"`
	SourceScope        string  `json:"source_scope"`
}

type c3S19RowGroup struct {
	Relation           string `json:"relation"`
	Count              int    `json:"count"`
	IndexBase          int    `json:"index_base"`
	IndexWidth         int    `json:"index_width"`
	LocatorIndexOffset int    `json:"locator_index_offset"`
	DocIDTemplate      string `json:"doc_id_template"`
	LocatorTemplate    string `json:"locator_template"`
	SnippetTemplate    string `json:"snippet_template"`
	DocTitleTemplate   string `json:"doc_title_template"`
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func verifyC3PackIntegrity(packDir, lockPath string) error {
	lockRaw, err := os.ReadFile(lockPath)
	if err != nil {
		return fmt.Errorf("read lock: %w", err)
	}
	var lock c3LockFile
	if err := json.Unmarshal(lockRaw, &lock); err != nil {
		return fmt.Errorf("decode lock: %w", err)
	}
	if lock.Repo != c3PinnedRepo || lock.PackPath != c3PinnedPackPath {
		return fmt.Errorf("unexpected lock source: %+v", lock)
	}
	if len(lock.DefSHA) != 40 || len(lock.ManifestSHA256) != 64 {
		return fmt.Errorf("invalid lock hashes: %+v", lock)
	}

	manifestPath := filepath.Join(packDir, "MANIFEST.sha256")
	manifestRaw, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	gotManifestSHA := sha256HexBytes(manifestRaw)
	if gotManifestSHA != lock.ManifestSHA256 {
		return fmt.Errorf("manifest sha256 mismatch: got %s want %s", gotManifestSHA, lock.ManifestSHA256)
	}

	expected := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(manifestRaw)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			return fmt.Errorf("malformed manifest line: %q", line)
		}
		hashHex, rel := parts[0], parts[1]
		if _, dup := expected[rel]; dup {
			return fmt.Errorf("duplicate manifest entry: %s", rel)
		}
		expected[rel] = hashHex
	}

	actual := map[string]string{}
	err = filepath.WalkDir(packDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(packDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "MANIFEST.sha256" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		actual[rel] = sha256HexBytes(raw)
		return nil
	})
	if err != nil {
		return fmt.Errorf("walk pack: %w", err)
	}

	for rel, wantHash := range expected {
		gotHash, ok := actual[rel]
		if !ok {
			return fmt.Errorf("missing pack file: %s", rel)
		}
		if gotHash != wantHash {
			return fmt.Errorf("digest mismatch for %s: got %s want %s", rel, gotHash, wantHash)
		}
	}
	for rel := range actual {
		if _, ok := expected[rel]; !ok {
			return fmt.Errorf("unexpected extra pack file: %s", rel)
		}
	}
	return nil
}

func copyDirForTest(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyDirForTest: %v", err)
	}
}

func assertC3Error(t *testing.T, err error, wantReason, wantField string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected C3Error(reason=%q, field=%q), got nil", wantReason, wantField)
	}
	var c3Err *C3Error
	if !errors.As(err, &c3Err) {
		t.Fatalf("expected *C3Error, got %T: %v", err, err)
	}
	if c3Err.ReasonCode != wantReason {
		t.Fatalf("reason_code = %q, want %q (field=%q, msg=%s)", c3Err.ReasonCode, wantReason, c3Err.FieldPath, c3Err.Message)
	}
	if wantField != "" && c3Err.FieldPath != wantField {
		t.Fatalf("field_path = %q, want %q (reason=%q, msg=%s)", c3Err.FieldPath, wantField, c3Err.ReasonCode, c3Err.Message)
	}
}

func reconstructS19Bundle(t *testing.T, recipeRaw []byte) []byte {
	t.Helper()
	var recipe c3S19Recipe
	if err := json.Unmarshal(recipeRaw, &recipe); err != nil {
		t.Fatalf("decode s19 recipe: %v", err)
	}
	pad := strings.Repeat(recipe.PadChar, recipe.SnippetPadLength)
	answerRunes := []rune(recipe.AnswerText)
	claim := C3ClaimInventoryItem{
		ClaimID:          recipe.ClaimDefaults.ClaimID,
		Text:             recipe.ClaimDefaults.Text,
		Qualifiers:       recipe.ClaimDefaults.Qualifiers,
		InTargetScope:    recipe.ClaimDefaults.InTargetScope,
		ScopeStatus:      recipe.ClaimDefaults.ScopeStatus,
		CheckStatus:      recipe.ClaimDefaults.CheckStatus,
		HasConflict:      recipe.ClaimDefaults.HasConflict,
		IncompleteReason: recipe.ClaimDefaults.IncompleteReason,
		ParentBinding:    recipe.ClaimDefaults.ParentBinding,
		Occurrences: []C3ClaimOccurrence{
			{
				OccurrenceID:      recipe.OccurrenceDefaults.OccurrenceID,
				Quote:             recipe.OccurrenceDefaults.Quote,
				Context:           recipe.AnswerText,
				Start:             0,
				End:               int64(len(answerRunes)),
				SectionID:         recipe.OccurrenceDefaults.SectionID,
				CandidateLocators: recipe.OccurrenceDefaults.CandidateLocators,
				OriginalCitations: recipe.OccurrenceDefaults.OriginalCitations,
			},
		},
	}

	var rows []C3ClaimEvidenceRow
	for _, group := range recipe.RowGroups {
		for i := 0; i < group.Count; i++ {
			idx := fmt.Sprintf("%0*d", group.IndexWidth, group.IndexBase+i)
			locIdx := fmt.Sprintf("%d", group.IndexBase+i+group.LocatorIndexOffset)
			replace := strings.NewReplacer("{index}", idx, "{locator_index}", locIdx, "{pad}", pad)
			docID := replace.Replace(group.DocIDTemplate)
			locator := replace.Replace(group.LocatorTemplate)
			snippet := replace.Replace(group.SnippetTemplate)
			docTitle := replace.Replace(group.DocTitleTemplate)
			occID := recipe.OccurrenceDefaults.OccurrenceID
			rows = append(rows, C3ClaimEvidenceRow{
				ClaimID:            recipe.ClaimDefaults.ClaimID,
				Text:               recipe.ClaimDefaults.Text,
				DocID:              &docID,
				Version:            recipe.RowDefaults.Version,
				VersionSource:      recipe.RowDefaults.VersionSource,
				VersionByteLength:  recipe.RowDefaults.VersionByteLength,
				Locator:            &locator,
				Relation:           group.Relation,
				Snippet:            &snippet,
				DocTitle:           &docTitle,
				VerificationOrigin: recipe.RowDefaults.VerificationOrigin,
				Associations: []C3EvidenceAssociation{
					{
						OccurrenceID: &occID,
						SourceScope:  recipe.RowDefaults.SourceScope,
					},
				},
			})
		}
	}

	bundle := EvidenceBundle{
		SchemaVersion: 2,
		AnswerIdentity: C3AnswerIdentity{
			Kind:           recipe.AnswerIdentityKind,
			ExecutionID:    recipe.ExecutionID,
			MessageID:      recipe.MessageID,
			OutputRevision: &recipe.OutputRevision,
			AnswerSHA256:   sha256HexBytes([]byte(recipe.AnswerText)),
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
		ClaimInventory:       []C3ClaimInventoryItem{claim},
		ClaimEvidence:        rows,
	}

	canon, err := CanonicalC3(bundle)
	if err != nil {
		t.Fatalf("CanonicalC3(s19): %v", err)
	}
	return canon
}

func TestC3Vectors(t *testing.T) {
	t.Run("PackIntegrityAndSOURCE", func(t *testing.T) {
		if err := verifyC3PackIntegrity(c3TestPackRel, c3TestLockRel); err != nil {
			t.Fatalf("vendored pack verification failed: %v", err)
		}
		lockRaw, err := os.ReadFile(c3TestLockRel)
		if err != nil {
			t.Fatalf("read lock: %v", err)
		}
		var lock c3LockFile
		if err := json.Unmarshal(lockRaw, &lock); err != nil {
			t.Fatalf("parse lock: %v", err)
		}
		if lock.DefSHA != c3PinnedDefSHA || lock.ManifestSHA256 != c3PinnedManifestSHA {
			t.Fatalf("lock drift: got %+v", lock)
		}
		sourceRaw, err := os.ReadFile(c3TestSourceRel)
		if err != nil {
			t.Fatalf("read SOURCE: %v", err)
		}
		sourceText := string(sourceRaw)
		for _, want := range []string{c3PinnedRepo, c3PinnedPackPath, c3PinnedDefSHA, c3PinnedManifestSHA} {
			if !strings.Contains(sourceText, want) {
				t.Fatalf("SOURCE missing %q: %s", want, sourceText)
			}
		}

		// Negative: missing pack file must fail.
		missingDir := filepath.Join(t.TempDir(), "pack")
		copyDirForTest(t, c3TestPackRel, missingDir)
		if err := os.Remove(filepath.Join(missingDir, "README.md")); err != nil {
			t.Fatal(err)
		}
		if err := verifyC3PackIntegrity(missingDir, c3TestLockRel); err == nil || !strings.Contains(err.Error(), "missing pack file") {
			t.Fatalf("expected missing pack file error, got %v", err)
		}

		// Negative: extra pack file must fail.
		extraDir := filepath.Join(t.TempDir(), "pack")
		copyDirForTest(t, c3TestPackRel, extraDir)
		if err := os.WriteFile(filepath.Join(extraDir, "SOURCE"), []byte("extra\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyC3PackIntegrity(extraDir, c3TestLockRel); err == nil || !strings.Contains(err.Error(), "extra pack file") {
			t.Fatalf("expected extra pack file error, got %v", err)
		}

		// Negative: tampered fixture must fail digest check.
		tamperDir := filepath.Join(t.TempDir(), "pack")
		copyDirForTest(t, c3TestPackRel, tamperDir)
		readmePath := filepath.Join(tamperDir, "README.md")
		if err := os.WriteFile(readmePath, []byte("tampered\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyC3PackIntegrity(tamperDir, c3TestLockRel); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
			t.Fatalf("expected digest mismatch error, got %v", err)
		}

		// Negative: tampered manifest vs out-of-pack lock must fail.
		tamperManifestDir := filepath.Join(t.TempDir(), "pack")
		copyDirForTest(t, c3TestPackRel, tamperManifestDir)
		manifestPath := filepath.Join(tamperManifestDir, "MANIFEST.sha256")
		mBytes, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(manifestPath, append(mBytes, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyC3PackIntegrity(tamperManifestDir, c3TestLockRel); err == nil || !strings.Contains(err.Error(), "manifest sha256 mismatch") {
			t.Fatalf("expected manifest sha256 mismatch error, got %v", err)
		}
	})

	vectorsRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, "expected", "vectors.json"))
	if err != nil {
		t.Fatalf("read vectors.json: %v", err)
	}
	var suite c3VectorsFile
	if err := json.Unmarshal(vectorsRaw, &suite); err != nil {
		t.Fatalf("parse vectors.json: %v", err)
	}
	if len(suite.Vectors) != 47 {
		t.Fatalf("expected 47 vectors (21 valid + 26 invalid), got %d", len(suite.Vectors))
	}

	t.Run("S21CanonicalBenchmarksAndEdgeCases", func(t *testing.T) {
		for _, bench := range suite.S21BenchmarkVectors {
			parsed, err := DecodeStrictC3JSON([]byte(bench.RawJSON), "root")
			if err != nil {
				t.Fatalf("%s decode failed: %v", bench.ID, err)
			}
			canon, err := CanonicalC3(parsed)
			if err != nil {
				t.Fatalf("%s canonical failed: %v", bench.ID, err)
			}
			if string(canon) != bench.ExpectedCanonicalUTF8 {
				t.Fatalf("%s canonical bytes:\n got: %q\nwant: %q", bench.ID, string(canon), bench.ExpectedCanonicalUTF8)
			}
			if gotSHA := sha256HexBytes(canon); gotSHA != bench.ExpectedSHA256 {
				t.Fatalf("%s sha256 = %s, want %s", bench.ID, gotSHA, bench.ExpectedSHA256)
			}
		}

		// Verify '/' and HTML chars are never escaped, and float formatting matches Python json.dumps.
		slashVal := map[string]any{
			"url":  "https://example.org/a<b>c&d",
			"f0":   math.Copysign(0, -1),
			"f1":   float64(1.0),
			"f600": float64(600.0),
			"fLow": float64(0.0001),
			"fSci": float64(0.00001),
			"fBig": float64(1e15),
			"fExp": float64(1e16),
			"i1":   int64(1),
		}
		got, err := CanonicalC3(slashVal)
		if err != nil {
			t.Fatalf("CanonicalC3 edge cases: %v", err)
		}
		want := `{"f0":-0.0,"f1":1.0,"f600":600.0,"fBig":1000000000000000.0,"fExp":1e+16,"fLow":0.0001,"fSci":1e-05,"i1":1,"url":"https://example.org/a<b>c&d"}`
		if string(got) != want {
			t.Fatalf("CanonicalC3 edge cases:\n got: %s\nwant: %s", string(got), want)
		}

		// Non-finite floats, invalid UTF-8, and lone surrogates must fail.
		for _, bad := range []any{math.NaN(), math.Inf(1), math.Inf(-1), string([]byte{0xff}), "\x00"} {
			if bad == "\x00" {
				out, err := CanonicalC3(bad)
				if err != nil || string(out) != `"\u0000"` {
					t.Fatalf("NUL escape got %q err %v", string(out), err)
				}
				continue
			}
			if _, err := CanonicalC3(bad); err == nil {
				t.Fatalf("expected CanonicalC3 error for %#v", bad)
			}
		}

		// Escaped duplicate object key and invalid UTF-8 bytes must fail strict JSON decoding.
		for _, raw := range [][]byte{
			[]byte(`{"a":1,"\u0061":2}`),
			{0x7b, 0x22, 0xff, 0x22, 0x3a, 0x31, 0x7d},
			[]byte(`{"x":"\uD800\u0041"}`),
			[]byte(`{"x":1e9999}`),
			[]byte(`{"x":01}`),
		} {
			_, err := DecodeStrictC3JSON(raw, "root")
			assertC3Error(t, err, C3ReasonInvalidFormat, "root")
		}
	})

	t.Run("AllPackVectors", func(t *testing.T) {
		validCount := 0
		invalidCount := 0
		for _, vec := range suite.Vectors {
			t.Run(vec.ID, func(t *testing.T) {
				raw, err := os.ReadFile(filepath.Join(c3TestPackRel, filepath.FromSlash(vec.Path)))
				if err != nil {
					t.Fatalf("read fixture %s: %v", vec.Path, err)
				}
				if vec.ExpectedValid {
					validCount++
					runValidC3Vector(t, vec, raw, suite)
				} else {
					invalidCount++
					runInvalidC3Vector(t, vec, raw, suite)
				}
			})
		}
		if validCount != 21 || invalidCount != 26 {
			t.Fatalf("executed valid=%d invalid=%d, want 21 and 26", validCount, invalidCount)
		}
	})

	t.Run("S20SequenceMetadata", func(t *testing.T) {
		if len(suite.S20Sequence.ArrivalOrder) != 2 {
			t.Fatalf("unexpected S20 arrival order: %+v", suite.S20Sequence)
		}
		firstRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, filepath.FromSlash(suite.S20Sequence.ArrivalOrder[0])))
		if err != nil {
			t.Fatal(err)
		}
		secondRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, filepath.FromSlash(suite.S20Sequence.ArrivalOrder[1])))
		if err != nil {
			t.Fatal(err)
		}
		first, err := DecodeEvidenceBundle(firstRaw)
		if err != nil {
			t.Fatalf("decode first S20 bundle: %v", err)
		}
		second, err := DecodeEvidenceBundle(secondRaw)
		if err != nil {
			t.Fatalf("decode second S20 bundle: %v", err)
		}
		if first.AnswerIdentity.OutputRevision == nil || *first.AnswerIdentity.OutputRevision != suite.S20Sequence.ActiveRevision || first.VerificationID != suite.S20Sequence.ActiveVerificationID {
			t.Fatalf("unexpected active S20 bundle: %+v", first)
		}
		if second.AnswerIdentity.OutputRevision == nil || *second.AnswerIdentity.OutputRevision != suite.S20Sequence.ArchivedRevisions[0] || second.VerificationID != suite.S20Sequence.ArchivedVerificationIDs[0] {
			t.Fatalf("unexpected archived S20 bundle: %+v", second)
		}
	})

	t.Run("UnlocatedContradictsPreserved", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(c3TestPackRel, "fixtures/valid/s5_contradict_and_unsupported_bundle.json"))
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		rows := doc["claim_evidence"].([]any)
		row := rows[2].(map[string]any)
		row["locator"] = nil
		if row["relation"] != "contradicts" {
			t.Fatalf("fixture row[2] relation = %v, want contradicts", row["relation"])
		}
		modified, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		bundle, err := DecodeEvidenceBundle(modified)
		if err != nil {
			t.Fatalf("unlocated contradicts row must remain valid: %v", err)
		}
		if bundle.ClaimEvidence[2].Locator != nil {
			t.Fatalf("expected nil locator, got %v", *bundle.ClaimEvidence[2].Locator)
		}
		if bundle.ClaimEvidence[2].Relation != "contradicts" {
			t.Fatalf("unlocated contradicts downgraded to %q", bundle.ClaimEvidence[2].Relation)
		}
	})

	t.Run("StrictRejectionsExtraCases", func(t *testing.T) {
		baseRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, "fixtures/valid/empty_inventory_bundle.json"))
		if err != nil {
			t.Fatal(err)
		}
		var base map[string]any
		if err := json.Unmarshal(baseRaw, &base); err != nil {
			t.Fatal(err)
		}

		// bool-as-int
		boolCase := cloneMapForTest(base)
		boolCase["claim_count"] = true
		raw, _ := json.Marshal(boolCase)
		_, err = DecodeEvidenceBundle(raw)
		assertC3Error(t, err, C3ReasonInvalidFormat, "claim_count")

		// float-as-int
		floatRaw := bytes.Replace(baseRaw, []byte(`"claim_count": 0`), []byte(`"claim_count": 0.0`), 1)
		_, err = DecodeEvidenceBundle(floatRaw)
		assertC3Error(t, err, C3ReasonInvalidFormat, "claim_count")

		// missing required field
		missingCase := cloneMapForTest(base)
		delete(missingCase, "scope_summary")
		raw, _ = json.Marshal(missingCase)
		_, err = DecodeEvidenceBundle(raw)
		assertC3Error(t, err, C3ReasonInvalidFormat, "scope_summary")

		// unknown field
		unknownCase := cloneMapForTest(base)
		unknownCase["extra_field"] = "nope"
		raw, _ = json.Marshal(unknownCase)
		_, err = DecodeEvidenceBundle(raw)
		assertC3Error(t, err, C3ReasonInvalidFormat, "extra_field")

		// tampered provenance in delivery envelope reference + tampered view renewal verification_id
		refRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, "fixtures/valid/view_renewal_v2.json"))
		if err != nil {
			t.Fatal(err)
		}
		var renewal map[string]any
		if err := json.Unmarshal(refRaw, &renewal); err != nil {
			t.Fatal(err)
		}
		renewal["verification_id"] = "ver-tampered"
		raw, _ = json.Marshal(renewal)
		_, err = DecodeViewRenewalResult(raw)
		assertC3Error(t, err, C3ReasonIdentifierConflict, "claim_evidence_ref.verification_id")

		// duplicate key in bundle rejected
		_, err = DecodeEvidenceBundle([]byte(`{"schema_version":2,"schema_version":2}`))
		assertC3Error(t, err, C3ReasonInvalidFormat, "bundle")
	})

	t.Run("ReviewFixRegressions", func(t *testing.T) {
		// Typed nil pointer implementing c3CanonicalObjectProvider must emit null without panicking.
		var nilIdentity *C3AnswerIdentity
		gotNil, err := CanonicalC3(nilIdentity)
		if err != nil || string(gotNil) != "null" {
			t.Fatalf("CanonicalC3(nil *C3AnswerIdentity) = %q, %v; want \"null\", nil", string(gotNil), err)
		}
		gotWrapped, err := CanonicalC3(map[string]any{"id": nilIdentity})
		if err != nil || string(gotWrapped) != `{"id":null}` {
			t.Fatalf("CanonicalC3(map with nil *C3AnswerIdentity) = %q, %v; want {\"id\":null}, nil", string(gotWrapped), err)
		}

		// Huge record_seq must fail cleanly without OOM slice allocation.
		hugeSeq := []byte(`{"record_seq":1000000000,"line_seq":1,"line_type":"header"}` + "\n" + `{"record_seq":1000000000,"line_seq":2,"line_type":"end"}`)
		_, err = DecodeClaimExportJSONL(hugeSeq)
		assertC3Error(t, err, C3ReasonInvalidFormat, "record_seq")

		// DecodeEvidencePage offset + len(items) must not overflow signed int64.
		pageRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, "fixtures/valid/evidence_page_inventory.json"))
		if err != nil {
			t.Fatal(err)
		}
		overflowPage := bytes.Replace(pageRaw, []byte(`"offset": 0`), []byte(fmt.Sprintf(`"offset": %d`, int64(math.MaxInt64))), 1)
		overflowPage = bytes.Replace(overflowPage, []byte(`"total": 6`), []byte(`"total": 0`), 1)
		_, err = DecodeEvidencePage(overflowPage)
		assertC3Error(t, err, C3ReasonInvalidFormat, "items")

		// Load valid JSONL export lines for mutation-based cross-row/order checks.
		exportRaw, err := os.ReadFile(filepath.Join(c3TestPackRel, "fixtures/valid/web_export_sequence.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		exportLines := strings.Split(strings.TrimSuffix(string(exportRaw), "\n"), "\n")
		if len(exportLines) != 10 {
			t.Fatalf("expected 10 lines in web_export_sequence.jsonl, got %d", len(exportLines))
		}
		rec1 := exportLines[0:6]
		rec2 := exportLines[6:8]

		// Interleaved record_seq blocks (1, 2, 1) must be rejected.
		interleaved := append([]string{rec1[0], rec2[0]}, rec1[1:]...)
		interleaved = append(interleaved, rec2[1])
		_, err = DecodeClaimExportJSONL([]byte(strings.Join(interleaved, "\n")))
		assertC3Error(t, err, C3ReasonInvalidFormat, "record_seq")

		// Out-of-order record_seq blocks (2, 1) must be rejected.
		outOfOrder := append(slices.Clone(rec2), rec1...)
		_, err = DecodeClaimExportJSONL([]byte(strings.Join(outOfOrder, "\n")))
		assertC3Error(t, err, C3ReasonInvalidFormat, "record_seq")

		// Duplicate claim_id inside one export record -> identifier_conflict.
		dupClaimLine := strings.Replace(rec1[2], `"claim_id":"claim-s4-002"`, `"claim_id":"claim-s4-001"`, 1)
		dupClaimRec := []string{rec1[0], rec1[1], dupClaimLine, rec1[3], rec1[4], rec1[5]}
		_, err = DecodeClaimExportJSONL([]byte(strings.Join(dupClaimRec, "\n")))
		assertC3Error(t, err, C3ReasonIdentifierConflict, "claim.claim.claim_id")

		// Orphan evidence row (claim_id missing from claim lines) -> invalid_format.
		orphanEvLine := strings.Replace(rec1[3], `"claim_id":"claim-s4-001"`, `"claim_id":"claim-orphan"`, 1)
		orphanRec := []string{rec1[0], rec1[1], rec1[2], orphanEvLine, rec1[4], rec1[5]}
		_, err = DecodeClaimExportJSONL([]byte(strings.Join(orphanRec, "\n")))
		assertC3Error(t, err, C3ReasonInvalidFormat, "evidence.evidence.claim_id")

		// Unsupported relation on non-complete claim -> invalid_format.
		incClaim := mustDecodeMapForTest(t, rec1[1])
		cObj := incClaim["claim"].(map[string]any)
		cObj["check_status"] = "incomplete"
		cObj["incomplete_reason"] = "timed_out"
		unsupEv := mustDecodeMapForTest(t, rec1[3])
		eObj := unsupEv["evidence"].(map[string]any)
		eObj["doc_id"] = nil
		eObj["version"] = nil
		eObj["version_source"] = nil
		eObj["version_byte_length"] = nil
		eObj["locator"] = nil
		eObj["snippet"] = nil
		eObj["doc_title"] = nil
		eObj["relation"] = "unsupported"
		hdr1 := mustDecodeMapForTest(t, rec1[0])
		hdr1["claim_count"] = 1
		hdr1["row_count"] = 1
		end1 := mustDecodeMapForTest(t, rec1[5])
		end1["claim_count"] = 1
		end1["row_count"] = 1
		end1["line_count"] = 4
		end1["line_seq"] = 4
		unsupEv["line_seq"] = 3
		unsupRec := []string{
			mustCanonicalForTest(t, hdr1),
			mustCanonicalForTest(t, incClaim),
			mustCanonicalForTest(t, unsupEv),
			mustCanonicalForTest(t, end1),
		}
		_, err = DecodeClaimExportJSONL([]byte(strings.Join(unsupRec, "\n")))
		assertC3Error(t, err, C3ReasonInvalidFormat, "evidence.evidence.relation")

		// Initial record with parent_verification_id -> invalid_format.
		end2 := mustDecodeMapForTest(t, rec2[1])
		end2["record_seq"] = 1
		end2Raw := mustCanonicalForTest(t, end2)
		badInitHdr := mustDecodeMapForTest(t, rec2[0])
		badInitHdr["record_seq"] = 1
		badInitHdr["parent_verification_id"] = "ver-parent-001"
		_, err = DecodeClaimExportJSONL([]byte(mustCanonicalForTest(t, badInitHdr) + "\n" + end2Raw))
		assertC3Error(t, err, C3ReasonInvalidFormat, "header.parent_verification_id")

		// Recheck record self-linking parent_verification_id == verification_id -> identifier_conflict.
		selfLinkHdr := mustDecodeMapForTest(t, rec2[0])
		selfLinkHdr["record_seq"] = 1
		selfLinkHdr["record_kind"] = "recheck"
		selfLinkHdr["parent_verification_id"] = selfLinkHdr["verification_id"]
		_, err = DecodeClaimExportJSONL([]byte(mustCanonicalForTest(t, selfLinkHdr) + "\n" + end2Raw))
		assertC3Error(t, err, C3ReasonIdentifierConflict, "header.parent_verification_id")

		// Incomplete inventory_status without incomplete_reason -> invalid_format.
		badIncHdr := mustDecodeMapForTest(t, rec2[0])
		badIncHdr["record_seq"] = 1
		badIncHdr["inventory_status"] = "incomplete"
		badIncHdr["incomplete_reason"] = nil
		_, err = DecodeClaimExportJSONL([]byte(mustCanonicalForTest(t, badIncHdr) + "\n" + end2Raw))
		assertC3Error(t, err, C3ReasonInvalidFormat, "header.incomplete_reason")
	})
}

func mustDecodeMapForTest(t *testing.T, raw string) map[string]any {
	t.Helper()
	val, err := DecodeStrictC3JSON([]byte(raw), "root")
	if err != nil {
		t.Fatalf("DecodeStrictC3JSON: %v", err)
	}
	return val.(map[string]any)
}

func mustCanonicalForTest(t *testing.T, v any) string {
	t.Helper()
	b, err := CanonicalC3(v)
	if err != nil {
		t.Fatalf("CanonicalC3: %v", err)
	}
	return string(b)
}

func cloneMapForTest(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func runValidC3Vector(t *testing.T, vec c3VectorEntry, raw []byte, suite c3VectorsFile) {
	t.Helper()
	switch vec.Kind {
	case "bundle":
		bundle, err := DecodeEvidenceBundle(raw)
		if err != nil {
			t.Fatalf("DecodeEvidenceBundle failed: %v", err)
		}
		if vec.ID == "s4_two_claims_same_doc_bundle" && len(bundle.ClaimEvidence) != 2 {
			t.Fatalf("S4 len(bundle.ClaimEvidence) = %d, want 2", len(bundle.ClaimEvidence))
		}
		if vec.ValidateAnswer {
			answer, ok := suite.Answers[vec.AnswerKey]
			if !ok {
				t.Fatalf("missing answer key %q", vec.AnswerKey)
			}
			if err := ValidateEvidenceBundleAnswer(bundle, answer); err != nil {
				t.Fatalf("ValidateEvidenceBundleAnswer failed: %v", err)
			}
		}
		canon, err := CanonicalC3(bundle)
		if err != nil {
			t.Fatalf("CanonicalC3(bundle) failed: %v", err)
		}
		if vec.ExpectedClaimCount != nil && len(bundle.ClaimInventory) != *vec.ExpectedClaimCount {
			t.Fatalf("claim_count = %d, want %d", len(bundle.ClaimInventory), *vec.ExpectedClaimCount)
		}
		if vec.ExpectedRowCount != nil && len(bundle.ClaimEvidence) != *vec.ExpectedRowCount {
			t.Fatalf("row_count = %d, want %d", len(bundle.ClaimEvidence), *vec.ExpectedRowCount)
		}
		if vec.ExpectedSizeBytes != nil && len(canon) != *vec.ExpectedSizeBytes {
			t.Fatalf("canonical size = %d, want %d", len(canon), *vec.ExpectedSizeBytes)
		}
		if vec.ExpectedContentSHA256 != "" && sha256HexBytes(canon) != vec.ExpectedContentSHA256 {
			t.Fatalf("canonical sha256 = %s, want %s", sha256HexBytes(canon), vec.ExpectedContentSHA256)
		}
		if vec.ExpectedRelations != nil {
			relSet := map[string]struct{}{}
			for _, row := range bundle.ClaimEvidence {
				relSet[row.Relation] = struct{}{}
			}
			gotRels := make([]string, 0, len(relSet))
			for rel := range relSet {
				gotRels = append(gotRels, rel)
			}
			sort.Strings(gotRels)
			wantRels := slices.Clone(vec.ExpectedRelations)
			sort.Strings(wantRels)
			if !reflect.DeepEqual(gotRels, wantRels) {
				t.Fatalf("relations = %v, want %v", gotRels, wantRels)
			}
		}
	case "ref":
		if _, err := DecodeEvidenceRef(raw); err != nil {
			t.Fatalf("DecodeEvidenceRef failed: %v", err)
		}
	case "delivery_envelope":
		env, err := DecodeDeliveryEnvelope(raw)
		if err != nil {
			t.Fatalf("DecodeDeliveryEnvelope failed: %v", err)
		}
		if vec.ExpectedDeliveryState != "" && env.DeliveryState != vec.ExpectedDeliveryState {
			t.Fatalf("delivery_state = %q, want %q", env.DeliveryState, vec.ExpectedDeliveryState)
		}
	case "legacy_uncollected":
		if _, err := DecodeLegacyUncollectedEnvelope(raw); err != nil {
			t.Fatalf("DecodeLegacyUncollectedEnvelope failed: %v", err)
		}
	case "verification_request":
		if _, err := DecodeVerificationRequest(raw); err != nil {
			t.Fatalf("DecodeVerificationRequest failed: %v", err)
		}
	case "evidence_page":
		page, err := DecodeEvidencePage(raw)
		if err != nil {
			t.Fatalf("DecodeEvidencePage failed: %v", err)
		}
		if vec.ExpectedPageSHA256 != "" && page.PageSHA256 != vec.ExpectedPageSHA256 {
			t.Fatalf("page_sha256 = %q, want %q", page.PageSHA256, vec.ExpectedPageSHA256)
		}
	case "view_renewal":
		if _, err := DecodeViewRenewalResult(raw); err != nil {
			t.Fatalf("DecodeViewRenewalResult failed: %v", err)
		}
	case "review_binding":
		if _, err := DecodeReviewVerificationBinding(raw); err != nil {
			t.Fatalf("DecodeReviewVerificationBinding failed: %v", err)
		}
	case "jsonl_export":
		records, err := DecodeClaimExportJSONL(raw)
		if err != nil {
			t.Fatalf("DecodeClaimExportJSONL failed: %v", err)
		}
		if vec.ExpectedRecordCount != nil && len(records) != *vec.ExpectedRecordCount {
			t.Fatalf("record_count = %d, want %d", len(records), *vec.ExpectedRecordCount)
		}
		lineTotal := 0
		states := make([]string, 0, len(records))
		for _, rec := range records {
			lineTotal += rec.LineCount
			states = append(states, rec.BundleState)
		}
		if vec.ExpectedLineCount != nil && lineTotal != *vec.ExpectedLineCount {
			t.Fatalf("line_count = %d, want %d", lineTotal, *vec.ExpectedLineCount)
		}
		if vec.ExpectedBundleStates != nil && !reflect.DeepEqual(states, vec.ExpectedBundleStates) {
			t.Fatalf("bundle_states = %v, want %v", states, vec.ExpectedBundleStates)
		}
	case "s19_recipe":
		canon := reconstructS19Bundle(t, raw)
		exp := suite.S19RecipeExpected
		bundle, err := DecodeEvidenceBundle(canon)
		if err != nil {
			t.Fatalf("reconstructed S19 bundle failed DecodeEvidenceBundle: %v", err)
		}
		if len(bundle.ClaimInventory) != exp.ExpectedClaimCount {
			t.Fatalf("S19 claim_count = %d, want %d", len(bundle.ClaimInventory), exp.ExpectedClaimCount)
		}
		if len(bundle.ClaimEvidence) != exp.ExpectedRowCount {
			t.Fatalf("S19 row_count = %d, want %d", len(bundle.ClaimEvidence), exp.ExpectedRowCount)
		}
		if len(canon) != exp.ExpectedSizeBytes {
			t.Fatalf("S19 size_bytes = %d, want %d", len(canon), exp.ExpectedSizeBytes)
		}
		if gotSHA := sha256HexBytes(canon); gotSHA != exp.ExpectedContentSHA256 {
			t.Fatalf("S19 content_sha256 = %s, want %s", gotSHA, exp.ExpectedContentSHA256)
		}
		supports, contradicts := 0, 0
		for _, row := range bundle.ClaimEvidence {
			switch row.Relation {
			case "supports":
				supports++
			case "contradicts":
				contradicts++
			}
		}
		if supports != exp.SupportsRowCount || contradicts != exp.ContradictsRowCount {
			t.Fatalf("S19 supports=%d contradicts=%d, want %d/%d", supports, contradicts, exp.SupportsRowCount, exp.ContradictsRowCount)
		}
		offset := bytes.Index(canon, []byte(`"contradicts"`))
		if offset <= exp.FirstContradictsByteOffsetG {
			t.Fatalf("S19 first contradicts offset = %d, want > %d", offset, exp.FirstContradictsByteOffsetG)
		}
	case "s21_vectors":
		var doc struct {
			Vectors []struct {
				ID      string `json:"id"`
				RawJSON string `json:"raw_json"`
			} `json:"vectors"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("decode s21 fixture: %v", err)
		}
		if len(doc.Vectors) != len(suite.S21BenchmarkVectors) {
			t.Fatalf("s21 fixture count = %d, want %d", len(doc.Vectors), len(suite.S21BenchmarkVectors))
		}
		for i, item := range doc.Vectors {
			bench := suite.S21BenchmarkVectors[i]
			parsed, err := DecodeStrictC3JSON([]byte(item.RawJSON), "root")
			if err != nil {
				t.Fatalf("%s decode failed: %v", item.ID, err)
			}
			canon, err := CanonicalC3(parsed)
			if err != nil {
				t.Fatalf("%s canonical failed: %v", item.ID, err)
			}
			if string(canon) != bench.ExpectedCanonicalUTF8 || sha256HexBytes(canon) != bench.ExpectedSHA256 {
				t.Fatalf("%s mismatch: got %q (%s)", item.ID, string(canon), sha256HexBytes(canon))
			}
		}
	default:
		t.Fatalf("unhandled valid vector kind %q", vec.Kind)
	}
}

func runInvalidC3Vector(t *testing.T, vec c3VectorEntry, raw []byte, suite c3VectorsFile) {
	t.Helper()
	var err error
	switch vec.Kind {
	case "bundle":
		var bundle EvidenceBundle
		bundle, err = DecodeEvidenceBundle(raw)
		if err == nil && vec.ValidateAnswer {
			err = ValidateEvidenceBundleAnswer(bundle, suite.Answers[vec.AnswerKey])
		}
	case "ref":
		_, err = DecodeEvidenceRef(raw)
	case "delivery_envelope":
		_, err = DecodeDeliveryEnvelope(raw)
	case "legacy_uncollected":
		_, err = DecodeLegacyUncollectedEnvelope(raw)
	case "verification_request":
		_, err = DecodeVerificationRequest(raw)
	case "evidence_page":
		_, err = DecodeEvidencePage(raw)
	case "view_renewal":
		_, err = DecodeViewRenewalResult(raw)
	case "review_binding":
		_, err = DecodeReviewVerificationBinding(raw)
	case "jsonl_export":
		_, err = DecodeClaimExportJSONL(raw)
	case "s21_invalid_json":
		_, err = DecodeStrictC3JSON(raw, "root")
	default:
		t.Fatalf("unhandled invalid vector kind %q", vec.Kind)
	}
	assertC3Error(t, err, vec.ExpectedReasonCode, vec.ExpectedFieldPath)
}

func TestDecodeEvidenceBundleAndPageAllowAnswerOffsetsBeyondLocalContext(t *testing.T) {
	prefix := strings.Repeat("Introductory context sentence about rice epigenetics. ", 4)
	quote := "DNA methylation improves drought yield by 25% [1]."
	localContext := "In field trials, " + quote
	fullAnswer := prefix + localContext
	start := len([]rune(prefix)) + len([]rune("In field trials, "))
	end := start + len([]rune(quote))
	if end <= len([]rune(localContext)) {
		t.Fatalf("test setup expected end=%d > len(localContext)=%d", end, len([]rune(localContext)))
	}
	answerSHA := sha256HexBytes([]byte(fullAnswer))

	occ := map[string]any{
		"occurrence_id":      "occ-multi-1",
		"quote":              quote,
		"context":            localContext,
		"start":              start,
		"end":                end,
		"section_id":         nil,
		"candidate_locators": []any{},
		"original_citations": []any{},
	}
	claimItem := map[string]any{
		"claim_id":          "clm-multi-1",
		"text":              "DNA methylation improves drought yield by 25%.",
		"qualifiers":        []any{},
		"in_target_scope":   true,
		"scope_status":      "in_scope",
		"check_status":      "no_checkable_material",
		"has_conflict":      false,
		"incomplete_reason": "no_checkable_material",
		"parent_binding":    nil,
		"occurrences":       []any{occ},
	}
	bundleObj := map[string]any{
		"schema_version": 2,
		"answer_identity": map[string]any{
			"kind":            "v2",
			"execution_id":    "exec-multi-1",
			"message_id":      "msg-multi-1",
			"output_revision": 1,
			"answer_sha256":   answerSHA,
		},
		"verification_id":        "ver-multi-1",
		"record_kind":            "initial",
		"parent_verification_id": nil,
		"scope_summary":          "all_key_claims",
		"inventory_status":       "complete",
		"verification_status":    "complete",
		"incomplete_reason":      nil,
		"claim_count":            1,
		"row_count":              0,
		"material_summary":       []any{},
		"claim_inventory":        []any{claimItem},
		"claim_evidence":         []any{},
	}

	rawBundle, err := CanonicalC3(bundleObj)
	if err != nil {
		t.Fatalf("CanonicalC3(bundle): %v", err)
	}
	bundle, err := DecodeEvidenceBundle(rawBundle)
	if err != nil {
		t.Fatalf("DecodeEvidenceBundle rejected multi-sentence occurrence: %v", err)
	}
	if err := ValidateEvidenceBundleAnswer(bundle, fullAnswer); err != nil {
		t.Fatalf("ValidateEvidenceBundleAnswer failed on matching full answer: %v", err)
	}
	if err := ValidateEvidenceBundleAnswer(bundle, strings.Replace(fullAnswer, "25%", "99%", 1)); err == nil {
		t.Fatal("ValidateEvidenceBundleAnswer accepted mismatched answer")
	}

	pageItems := []any{claimItem}
	pageWithoutSHA := map[string]any{
		"schema_version":  2,
		"view":            "inventory",
		"claim_id":        nil,
		"answer_identity": bundleObj["answer_identity"],
		"verification_id": "ver-multi-1",
		"content_sha256":  sha256HexBytes(rawBundle),
		"view_id":         "view-multi-1",
		"offset":          0,
		"limit":           50,
		"total":           1,
		"items":           pageItems,
		"next_cursor":     nil,
	}
	pageCanonNoSHA, err := CanonicalC3(pageWithoutSHA)
	if err != nil {
		t.Fatalf("CanonicalC3(pageWithoutSHA): %v", err)
	}
	pageObj := cloneMapForTest(pageWithoutSHA)
	pageObj["page_sha256"] = sha256HexBytes(pageCanonNoSHA)
	rawPage, err := CanonicalC3(pageObj)
	if err != nil {
		t.Fatalf("CanonicalC3(page): %v", err)
	}
	if _, err := DecodeEvidencePage(rawPage); err != nil {
		t.Fatalf("DecodeEvidencePage rejected multi-sentence occurrence: %v", err)
	}

	badOcc := cloneMapForTest(occ)
	badOcc["end"] = end + 1
	badClaim := cloneMapForTest(claimItem)
	badClaim["occurrences"] = []any{badOcc}
	badBundle := cloneMapForTest(bundleObj)
	badBundle["claim_inventory"] = []any{badClaim}
	rawBad, err := CanonicalC3(badBundle)
	if err != nil {
		t.Fatalf("CanonicalC3(badBundle): %v", err)
	}
	_, err = DecodeEvidenceBundle(rawBad)
	assertC3Error(t, err, C3ReasonInvalidFormat, "claim_inventory[0].occurrences[0].quote")
}
