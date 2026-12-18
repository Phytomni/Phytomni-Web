package bot

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"phytomni-server/common/citation"
)

func TestShapeAnswer_Cited(t *testing.T) {
	f := &Formatted{References: json.RawMessage(`[{"file_id":"f1","title":"Doc A"},{"file_id":42,"title":""}]`)}
	got, err := ShapeAnswer("knowledge", "body [1]", f)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Content string                   `json:"content"`
		DocList []map[string]interface{} `json:"doc_list"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v (%s)", err, got)
	}
	if parsed.Content != "body [1]" {
		t.Errorf("content = %q", parsed.Content)
	}
	if len(parsed.DocList) != 2 {
		t.Fatalf("doc_list len = %d", len(parsed.DocList))
	}
	if parsed.DocList[0]["title"] != "Doc A" {
		t.Errorf("doc[0].title = %v", parsed.DocList[0]["title"])
	}
	if parsed.DocList[1]["title"] != "" {
		t.Errorf("file identity must not become title = %v", parsed.DocList[1]["title"])
	}
}

func TestShapeAnswer_CitedEnriched(t *testing.T) {
	refs := `[
		{"file_id":"f1","title":"Doc A","au":"Murai, M. et al","ti":"Pleiotropic effect","so":"PLANT BREEDING","vl":"122","bp":"410","ep":"415","py":"2003","di":"10.1/x","dl":"http://dx.doi.org/10.1/x","pm":null},
		{"file_id":"f2","title":"Doc B"}
	]`
	f := &Formatted{References: json.RawMessage(refs)}
	got, err := ShapeAnswer("knowledge", "body [1][2]", f)
	if err != nil {
		t.Fatal(err)
	}

	var parsed struct {
		Content string                   `json:"content"`
		DocList []map[string]interface{} `json:"doc_list"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v (%s)", err, got)
	}
	if len(parsed.DocList) != 2 {
		t.Fatalf("doc_list len = %d", len(parsed.DocList))
	}
	// enriched element carries the bibliographic keys
	if parsed.DocList[0]["title"] != "Doc A" {
		t.Errorf("doc[0].title = %v", parsed.DocList[0]["title"])
	}
	if parsed.DocList[0]["au"] != "Murai, M. et al" {
		t.Errorf("doc[0].au = %v", parsed.DocList[0]["au"])
	}
	if parsed.DocList[0]["so"] != "PLANT BREEDING" {
		t.Errorf("doc[0].so = %v", parsed.DocList[0]["so"])
	}
	// pm was JSON null -> the key must be absent (not written)
	if _, ok := parsed.DocList[0]["pm"]; ok {
		t.Errorf("doc[0].pm should be absent for null, got %v", parsed.DocList[0]["pm"])
	}
	// title-only element stays title-only (no enriched keys leak in)
	if parsed.DocList[1]["title"] != "Doc B" {
		t.Errorf("doc[1].title = %v", parsed.DocList[1]["title"])
	}
	if _, ok := parsed.DocList[1]["au"]; ok {
		t.Errorf("doc[1] should be title-only, au present = %v", parsed.DocList[1]["au"])
	}
}

func TestShapeAnswer_CitedEmptyRefs(t *testing.T) {
	got, err := ShapeAnswer("review", "md", &Formatted{})
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Content string        `json:"content"`
		DocList []interface{} `json:"doc_list"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if parsed.Content != "md" || parsed.DocList == nil || len(parsed.DocList) != 0 {
		t.Errorf("got %s", got)
	}
}

func TestShapeAnswer_BriefGeneCited(t *testing.T) {
	f := &Formatted{References: json.RawMessage(`[{"file_id":"f1","title":"Brief A"}]`)}
	got, err := ShapeAnswer("brief_gene", "summary [1]", f)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Content string                   `json:"content"`
		DocList []map[string]interface{} `json:"doc_list"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("brief_gene should reshape to cited JSON: %v (%s)", err, got)
	}
	if parsed.Content != "summary [1]" {
		t.Errorf("content = %q", parsed.Content)
	}
	if len(parsed.DocList) != 1 || parsed.DocList[0]["title"] != "Brief A" {
		t.Errorf("doc_list = %v", parsed.DocList)
	}
}

func TestShapeAnswer_DataPositional(t *testing.T) {
	f := &Formatted{Tabular: json.RawMessage(`{"headers":["gene","len"],"rows":[["g1",100],["g2",200]]}`)}
	got, err := ShapeAnswer("data", "2 rows x 2 columns", f)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Headers []string        `json:"headers"`
		Rows    [][]interface{} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if len(parsed.Headers) != 2 || len(parsed.Rows) != 2 || parsed.Rows[0][0] != "g1" {
		t.Errorf("got %s", got)
	}
}

func TestShapeAnswer_DataObjectRows(t *testing.T) {
	f := &Formatted{Tabular: json.RawMessage(`{"headers":["gene","len"],"rows":[{"gene":"g1","len":100}]}`)}
	got, err := ShapeAnswer("data", "1 row x 2 columns", f)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Rows [][]interface{} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if len(parsed.Rows) != 1 || parsed.Rows[0][0] != "g1" {
		t.Errorf("object rows not projected positionally: %s", got)
	}
}

func TestShapeAnswer_DataTitle(t *testing.T) {
	f := &Formatted{Tabular: json.RawMessage(`{"title":"Proteins interacting with Os04g0269100","headers":["gene"],"rows":[["g1"]]}`)}
	got, err := ShapeAnswer("data", "1 row x 1 column", f)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Title   string          `json:"title"`
		Headers []string        `json:"headers"`
		Rows    [][]interface{} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if parsed.Title != "Proteins interacting with Os04g0269100" {
		t.Errorf("title = %q from %s", parsed.Title, got)
	}
	if len(parsed.Headers) != 1 || parsed.Rows[0][0] != "g1" {
		t.Errorf("table body dropped: %s", got)
	}
}

func TestShapeAnswer_DataBlankTitleOmitted(t *testing.T) {
	f := &Formatted{Tabular: json.RawMessage(`{"title":"  ","headers":["gene"],"rows":[]}`)}
	got, err := ShapeAnswer("data", "0 rows", f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, `"title"`) {
		t.Errorf("blank title leaked: %s", got)
	}
}

func TestShapeAnswer_DataAnswerTextIsNotTitle(t *testing.T) {
	f := &Formatted{Tabular: json.RawMessage(`{"headers":["gene"],"rows":[["g1"]]}`)}
	got, err := ShapeAnswer("data", "1 row x 1 column", f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, `"title"`) {
		t.Errorf("count sentence leaked as title: %s", got)
	}
}

func TestShapeAnswer_DataEmptyTabular(t *testing.T) {
	got, err := ShapeAnswer("data", "0 rows", &Formatted{})
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Headers []string        `json:"headers"`
		Rows    [][]interface{} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("data must always emit valid JSON, got %q: %v", got, err)
	}
	if parsed.Headers == nil || parsed.Rows == nil {
		t.Errorf("expected empty arrays not null: %s", got)
	}
}

func TestShapeAnswer_Plain(t *testing.T) {
	if got, err := ShapeAnswer("chat", "hello", &Formatted{}); err != nil || got != "hello" {
		t.Errorf("chat passthrough = %q", got)
	}
	if got, err := ShapeAnswer("analyst", "Task created: x", nil); err != nil || got != "Task created: x" {
		t.Errorf("analyst passthrough = %q", got)
	}
}

func TestChatAnswerText(t *testing.T) {
	withChoice := &ChatCompletionResponse{
		Choices:   []Choice{{Message: ChatMessage{Role: "assistant", Content: "from content"}}},
		Formatted: Formatted{Answer: ""},
	}
	if got := ChatAnswerText(withChoice); got != "from content" {
		t.Errorf("expected message.content, got %q", got)
	}
	debugMode := &ChatCompletionResponse{Formatted: Formatted{Answer: "from formatted"}}
	if got := ChatAnswerText(debugMode); got != "from formatted" {
		t.Errorf("expected formatted.answer fallback, got %q", got)
	}
	if got := ChatAnswerText(nil); got != "" {
		t.Errorf("nil resp = %q", got)
	}
}

func TestParseRunFormatted(t *testing.T) {
	raw := json.RawMessage(`{"formatted":{"answer":"md","references":[{"file_id":"f1","title":"T"}]}}`)
	f, ans, ok := ParseRunFormatted(raw)
	if !ok || f == nil || ans != "md" {
		t.Fatalf("ok=%v ans=%q", ok, ans)
	}
	if _, _, ok := ParseRunFormatted(json.RawMessage(`{"raw":"x"}`)); ok {
		t.Error("expected ok=false when no formatted")
	}
	if _, _, ok := ParseRunFormatted(nil); ok {
		t.Error("expected ok=false for nil")
	}
}

func TestParseRunFinalReport(t *testing.T) {
	report := "deep genome report body"
	raw := json.RawMessage(`{"final_report":"deep genome report body","task_results":[]}`)
	got, ok := ParseRunFinalReport(raw)
	if !ok || got != report {
		t.Fatalf("ok=%v got=%q", ok, got)
	}
	if _, ok := ParseRunFinalReport(json.RawMessage(`{"task_results":[]}`)); ok {
		t.Error("expected ok=false when final_report absent")
	}
	if _, ok := ParseRunFinalReport(json.RawMessage(`{"final_report":""}`)); ok {
		t.Error("expected ok=false for empty final_report")
	}
	if _, ok := ParseRunFinalReport(json.RawMessage(`not json`)); ok {
		t.Error("expected ok=false for malformed JSON")
	}
	if _, ok := ParseRunFinalReport(nil); ok {
		t.Error("expected ok=false for nil")
	}
}

// deep_genome reshapes its final_report through the cited family (f == nil),
// yielding {content, doc_list: []} — the JSON the Web app's DeepGenomeResultViewer parses.
func TestShapeAnswer_DeepGenomeFinalReport(t *testing.T) {
	got, err := ShapeAnswer("deep_genome", "report md", nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Content string        `json:"content"`
		DocList []interface{} `json:"doc_list"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v (%s)", err, got)
	}
	if parsed.Content != "report md" {
		t.Errorf("content = %q", parsed.Content)
	}
	if parsed.DocList == nil || len(parsed.DocList) != 0 {
		t.Errorf("expected empty doc_list array, got %s", got)
	}
}

func TestParseRunArtifacts(t *testing.T) {
	raw := json.RawMessage(`{"artifacts":[
		{"task_id":"t1","output_dir":"/obs/p/r1","paths":["/obs/p/r1/a.png","/obs/p/r1/t.csv"]},
		{"task_id":"t2","output_dir":"/obs/p/r2","paths":["/obs/p/r2/b.png"]}
	]}`)
	dirs, paths, ok := ParseRunArtifacts(raw)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if len(dirs) != 2 || dirs[0] != "/obs/p/r1" || dirs[1] != "/obs/p/r2" {
		t.Errorf("dirs = %v", dirs)
	}
	if len(paths) != 3 || paths[0] != "/obs/p/r1/a.png" || paths[2] != "/obs/p/r2/b.png" {
		t.Errorf("paths = %v", paths)
	}
}

func TestParseRunArtifacts_EmptyPathsTask(t *testing.T) {
	// a task whose OBS glob failed contributes its dir but no paths
	raw := json.RawMessage(`{"artifacts":[{"task_id":"t1","output_dir":"/obs/p/r1","paths":[]}]}`)
	dirs, paths, ok := ParseRunArtifacts(raw)
	if !ok || len(dirs) != 1 || dirs[0] != "/obs/p/r1" {
		t.Errorf("dirs=%v ok=%v", dirs, ok)
	}
	if len(paths) != 0 {
		t.Errorf("expected no paths, got %v", paths)
	}
}

func TestParseRunArtifacts_NoneOrMalformed(t *testing.T) {
	if _, _, ok := ParseRunArtifacts(json.RawMessage(`{"final_report":"x"}`)); ok {
		t.Error("expected ok=false when no artifacts key")
	}
	if _, _, ok := ParseRunArtifacts(json.RawMessage(`{"artifacts":[]}`)); ok {
		t.Error("expected ok=false for empty artifacts array")
	}
	if _, _, ok := ParseRunArtifacts(json.RawMessage(`not json`)); ok {
		t.Error("expected ok=false for malformed JSON")
	}
	if _, _, ok := ParseRunArtifacts(nil); ok {
		t.Error("expected ok=false for nil")
	}
}

func TestShapeAnswer_DataNormalizesRaggedDuplicateAndScalarRows(t *testing.T) {
	t.Run("array rows ragged null and duplicate headers", func(t *testing.T) {
		f := &Formatted{Tabular: json.RawMessage(`{
			"headers": ["Gene ID", "Gene ID", "Score", "Confirmed"],
			"rows": [
				["Os01g0101000"],
				["Os02g0202000", null, 12.5, false, "extra_ignored"],
				null,
				["", "LOC_Os03g03030", 0, true]
			]
		}`)}
		got, err := ShapeAnswer("data", "4 rows", f)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct {
			Headers []string        `json:"headers"`
			Rows    [][]interface{} `json:"rows"`
		}
		if err := json.Unmarshal([]byte(got), &parsed); err != nil {
			t.Fatalf("invalid JSON: %v (%s)", err, got)
		}
		if len(parsed.Headers) != 4 || parsed.Headers[0] != "Gene ID" || parsed.Headers[1] != "Gene ID" {
			t.Fatalf("headers = %#v", parsed.Headers)
		}
		if len(parsed.Rows) != 4 {
			t.Fatalf("rows len = %d, want 4 (%s)", len(parsed.Rows), got)
		}
		for i, row := range parsed.Rows {
			if row == nil || len(row) != 4 {
				t.Fatalf("row[%d] = %#v, want non-nil len 4", i, row)
			}
		}
		if parsed.Rows[0][0] != "Os01g0101000" || parsed.Rows[0][1] != "" || parsed.Rows[0][2] != "" || parsed.Rows[0][3] != "" {
			t.Errorf("short row not padded with empty string: %#v", parsed.Rows[0])
		}
		if parsed.Rows[1][0] != "Os02g0202000" || parsed.Rows[1][1] != nil || parsed.Rows[1][2] != 12.5 || parsed.Rows[1][3] != false {
			t.Errorf("mixed scalar/nil row altered: %#v", parsed.Rows[1])
		}
		if parsed.Rows[2][0] != "" || parsed.Rows[2][1] != "" || parsed.Rows[2][2] != "" || parsed.Rows[2][3] != "" {
			t.Errorf("null row not normalized to empty cells: %#v", parsed.Rows[2])
		}
		if parsed.Rows[3][0] != "" || parsed.Rows[3][1] != "LOC_Os03g03030" || parsed.Rows[3][2] != float64(0) || parsed.Rows[3][3] != true {
			t.Errorf("empty/zero/bool cells altered: %#v", parsed.Rows[3])
		}
	})

	t.Run("object rows missing keys and duplicate headers", func(t *testing.T) {
		f := &Formatted{Tabular: json.RawMessage(`{
			"headers": ["Gene ID", "Gene ID", "Confirmed", "Note"],
			"rows": [
				{"Gene ID": "Os01g0101000", "Confirmed": false},
				{"Gene ID": "Os02g0202000", "Note": null}
			]
		}`)}
		got, err := ShapeAnswer("data", "2 rows", f)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct {
			Rows [][]interface{} `json:"rows"`
		}
		if err := json.Unmarshal([]byte(got), &parsed); err != nil {
			t.Fatalf("invalid JSON: %v (%s)", err, got)
		}
		if len(parsed.Rows) != 2 || len(parsed.Rows[0]) != 4 || len(parsed.Rows[1]) != 4 {
			t.Fatalf("unexpected rows: %#v", parsed.Rows)
		}
		if parsed.Rows[0][0] != "Os01g0101000" || parsed.Rows[0][1] != "Os01g0101000" || parsed.Rows[0][2] != false || parsed.Rows[0][3] != "" {
			t.Errorf("object row[0] = %#v", parsed.Rows[0])
		}
		if parsed.Rows[1][0] != "Os02g0202000" || parsed.Rows[1][1] != "Os02g0202000" || parsed.Rows[1][2] != "" || parsed.Rows[1][3] != nil {
			t.Errorf("object row[1] = %#v", parsed.Rows[1])
		}
	})

	t.Run("null rows becomes empty array", func(t *testing.T) {
		f := &Formatted{Tabular: json.RawMessage(`{"headers":["gene"],"rows":null}`)}
		got, err := ShapeAnswer("data", "0 rows", f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, `"rows":[]`) {
			t.Errorf("expected rows:[], got %s", got)
		}
	})
}

func TestShapeAnswer_CitedWithClaimEvidence(t *testing.T) {
	f := &Formatted{
		References: json.RawMessage(`[{"title":"Study A","di":"10.1000/a"}]`),
		ClaimEvidence: json.RawMessage(`[
			{"claim_id":"c1","claim_text":"Assertion 1","doc_id":"doc-1","version":"v1","locator":"sec. 1","relation":"supports","ref_index":1},
			{"claim_id":"c1","text":"Assertion 1","doc_id":"doc-1","version":"v1","locator":"table 2","relation":"conflicts","ref_index":1},
			{"claim_id":"c1","text":"Assertion 1","doc_id":"doc-1","version":"v1","locator":"sec. 1","relation":"supports","ref_index":1},
			{"claim_id":"c2","text":"Unmatched","doc_id":"","locator":"p. 4","relation":"related","ref_index":1},
			{"claim_id":"c3","text":"No loc","doc_id":"doc-1","locator":"","relation":"supports"}
		]`),
	}
	got, err := ShapeAnswer("knowledge", "Body [1].", f)
	if err != nil {
		t.Fatalf("ShapeAnswer failed: %v", err)
	}
	var parsed struct {
		Content       string                       `json:"content"`
		DocList       []map[string]any             `json:"doc_list"`
		ClaimEvidence []citation.ClaimEvidenceItem `json:"claim_evidence"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, got)
	}
	if parsed.Content != "Body [1]." || len(parsed.DocList) != 1 {
		t.Fatalf("unexpected content/doc_list: %#v", parsed)
	}
	if len(parsed.ClaimEvidence) != 4 {
		t.Fatalf("claim_evidence len = %d, want 4: %#v", len(parsed.ClaimEvidence), parsed.ClaimEvidence)
	}
	if parsed.ClaimEvidence[0].Text != "Assertion 1" || parsed.ClaimEvidence[0].Locator != "sec. 1" || parsed.ClaimEvidence[0].Relation != citation.ClaimRelationSupports {
		t.Fatalf("claim[0] = %#v", parsed.ClaimEvidence[0])
	}
	if parsed.ClaimEvidence[1].Locator != "table 2" || parsed.ClaimEvidence[1].Relation != citation.ClaimRelationConflicts {
		t.Fatalf("claim[1] = %#v", parsed.ClaimEvidence[1])
	}
	if parsed.ClaimEvidence[2].RefIndex != nil {
		t.Fatalf("unknown doc_id must not link first doc_list entry: %#v", parsed.ClaimEvidence[2])
	}
	if parsed.ClaimEvidence[3].Relation != citation.ClaimRelationUnlocated {
		t.Fatalf("empty locator relation = %q, want unlocated", parsed.ClaimEvidence[3].Relation)
	}

	// Legacy doc_list-only remains free of claim_evidence key.
	legacy, err := ShapeAnswer("knowledge", "Legacy [1].", &Formatted{References: f.References})
	if err != nil {
		t.Fatalf("legacy ShapeAnswer failed: %v", err)
	}
	if strings.Contains(legacy, "claim_evidence") {
		t.Fatalf("legacy doc_list-only envelope unexpectedly emitted claim_evidence: %s", legacy)
	}

	// Malformed claim_evidence fails closed.
	if _, err := ShapeAnswer("review", "Body", &Formatted{ClaimEvidence: json.RawMessage(`{"bad":true}`)}); !errors.Is(err, citation.ErrInvalidClaimEvidence) {
		t.Fatalf("expected ErrInvalidClaimEvidence, got %v", err)
	}
}
