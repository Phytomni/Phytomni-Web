package bot

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/citation"
)

func TestNormalizeExecutionEventFrameV2CanonicalizesReferences(t *testing.T) {
	text := "durable answer"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	event := ExecutionEventV2{
		SchemaVersion: 2, EventID: "event-citation", ExecutionID: "turn-citation", Seq: 1,
		Type: "message.completed", Status: "succeeded", OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "message", SpanID: "root", Attempt: 1,
		Summary: ExecutionSafeSummaryV2{Key: "message.completed", Text: "Answer completed"},
		PublicPayload: map[string]any{
			"output_revision": float64(1), "message_id": "msg-citation", "source_message_id": "msg-citation",
			"base_offset": float64(0), "offset": float64(len([]rune(text))), "total_length": float64(len([]rune(text))),
			"chunk_index": float64(0), "chunk_count": float64(1), "content_sha256": digest, "text": text,
			"references": []any{map[string]any{"title": "A study", "di": "10.1000/safe", "citation": map[string]any{"runs": []any{map[string]any{"text": "forged"}}, "links": []any{map[string]any{"label": "Article", "href": "https://evil.example"}}}}},
		},
	}
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	frame := []byte("id: 1\nevent: execution_event\ndata: " + string(raw) + "\n\n")
	normalized, err := NormalizeExecutionEventFrameV2(frame, "turn-citation")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(normalized, []byte("id: 1\n")) || bytes.Contains(normalized, []byte("forged")) || bytes.Contains(normalized, []byte("evil.example")) || !bytes.Contains(normalized, []byte("https://doi.org/10.1000/safe")) {
		t.Fatalf("unsafe or incomplete canonical frame: %s", normalized)
	}

	for _, executionID := range []string{"", "turn-other"} {
		event.ExecutionID = executionID
		raw, _ = json.Marshal(event)
		if got, err := NormalizeExecutionEventFrameV2([]byte("event: execution_event\ndata: "+string(raw)+"\n\n"), "turn-citation"); err == nil || len(got) != 0 {
			t.Fatalf("execution identity %q did not fail closed: %s %v", executionID, got, err)
		}
	}
	event.ExecutionID = "turn-citation"
	event.PublicPayload["references"] = []any{map[string]any{"title": "A study", "file_id": "private"}}
	raw, _ = json.Marshal(event)
	if got, err := NormalizeExecutionEventFrameV2([]byte("event: execution_event\ndata: "+string(raw)+"\n\n"), "turn-citation"); err == nil || len(got) != 0 {
		t.Fatalf("private reference frame did not fail closed: %s %v", got, err)
	}

	heartbeat := []byte(": heartbeat\n\n")
	got, err := NormalizeExecutionEventFrameV2(heartbeat, "turn-citation")
	if err != nil || !bytes.Equal(got, heartbeat) {
		t.Fatalf("heartbeat changed: %q %v", got, err)
	}
	if strings.Count(string(normalized), "data:") != 1 {
		t.Fatalf("execution frame data lines changed: %q", normalized)
	}
}

func TestCitationFrameKeepsTransportIdentity(t *testing.T) {
	_, refs, canonical := reviewedBotCitationFixture(t)
	payload, err := json.Marshal(map[string]any{"doc_list": refs, "extra": json.RawMessage(`9007199254740993`)})
	if err != nil {
		t.Fatal(err)
	}
	for _, ending := range []string{"", "\n", "\n\n", "\r\n\r\n"} {
		frame := []byte(": keep\nid: 17\nevent: Custom\nretry: 200\ndata: {\"type\":\"Custom\",\n: between\ndata: \"name\":\"phyto.references\",\"value\":" + string(payload) + "}" + ending)
		got, err := NormalizeReferenceFrame(frame)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range [][]byte{[]byte(": keep\n"), []byte("id: 17\n"), []byte("event: Custom\n"), []byte("retry: 200\n"), []byte(": between\n")} {
			if !bytes.Contains(got, line) {
				t.Fatalf("missing transport line %q: %s", line, got)
			}
		}
		if !bytes.HasSuffix(got, []byte(ending)) || bytes.Count(got, []byte("data:")) != 1 {
			t.Fatalf("delimiter/data lines: %q", got)
		}
		ev, ok := ParseAGUIFrame(got)
		if !ok {
			t.Fatal("normalized frame did not parse")
		}
		var value struct {
			DocList []json.RawMessage `json:"doc_list"`
			Extra   json.RawMessage   `json:"extra"`
		}
		if err := json.Unmarshal(ev.Data["value"], &value); err != nil {
			t.Fatal(err)
		}
		actual, err := json.Marshal(value.DocList)
		if err != nil || !bytes.Equal(actual, canonical) || string(value.Extra) != "9007199254740993" {
			t.Fatalf("slots/extensions: %s", ev.Raw)
		}
		for _, row := range value.DocList {
			if !bytes.Contains(row, []byte(`"citation"`)) {
				t.Fatalf("not canonical: %s", row)
			}
		}
		second, err := NormalizeReferenceFrame(got)
		if err != nil || !bytes.Equal(got, second) {
			t.Fatalf("not idempotent: %s %v", second, err)
		}
	}
}

func TestCitationFrameUnrelatedBytesAndMalformedRoot(t *testing.T) {
	for _, plain := range []string{
		": keepalive\nid: 18\ndata: {\"type\":\"TextMessageContent\",\"delta\":\"  x doc_list  \"}\r\n\r\n",
		"event: Custom\ndata: {\"name\":\"other\",\"value\":{\"doc_list\":\"bad\"}}\n\n",
		"data: [DONE]\n\n",
	} {
		got, err := NormalizeReferenceFrame([]byte(plain))
		if err != nil || string(got) != plain {
			t.Fatalf("unrelated frame rewritten: %q %v", got, err)
		}
	}
	for _, value := range []string{`{"doc_list":"private bad source"}`, `{"doc_list":{}}`, `"bad envelope"`, `[]`} {
		got, err := NormalizeReferenceFrame([]byte("event: Custom\ndata: {\"name\":\"phyto.references\",\"value\":" + value + "}\n\n"))
		if !errors.Is(err, citation.ErrInvalidReferences) || len(got) != 0 {
			t.Fatalf("malformed frame: %s %v", got, err)
		}
	}
}

func TestCitationFrameActionReferences(t *testing.T) {
	raw := json.RawMessage(`{"status":"succeeded","run_id":"r","report_revision":9007199254740993,"extension":{"x":true},"result":{"a2ui":{"widget":"confirm"},"formatted":{"answer":"body [3]","references":[{"title":"First"},null,{"title":"Third"}],"extra":9007199254740993}}}`)
	got, err := NormalizeActionReferences(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte(`"citation"`)) || !bytes.Contains(got, []byte(`"widget":"confirm"`)) || !bytes.Contains(got, []byte(`9007199254740993`)) {
		t.Fatalf("normalized action: %s", got)
	}
	for _, root := range []string{`{}`, `"private source"`} {
		_, err := NormalizeActionReferences(json.RawMessage(`{"result":{"formatted":{"references":` + root + `}}}`))
		if !errors.Is(err, citation.ErrInvalidReferences) {
			t.Fatalf("malformed root: %v", err)
		}
	}
}

func TestNormalizeClaimEvidenceFrameAndRedaction(t *testing.T) {
	payload, err := json.Marshal(map[string]any{
		"claim_evidence": []any{
			map[string]any{
				"claim_id":         "c1",
				"claim_text":       "Normalized from alias",
				"doc_id":           "doc-1",
				"version":          "v2",
				"locator":          "table 1",
				"relation":         "supports",
				"evidence_excerpt": "Sensitive source excerpt",
				"ref_index":        1,
			},
			map[string]any{
				"claim_id":         "c1",
				"text":             "Normalized from alias",
				"doc_id":           "doc-1",
				"version":          "v2",
				"locator":          "table 1",
				"relation":         "supports",
				"evidence_excerpt": "Sensitive source excerpt",
			},
		},
		"extra": json.RawMessage(`9007199254740993`),
	})
	if err != nil {
		t.Fatal(err)
	}
	frame := []byte(": keep\nid: 21\nevent: Custom\ndata: {\"type\":\"Custom\",\"name\":\"phyto.claim_evidence\",\"value\":" + string(payload) + "}\n\n")
	got, err := NormalizeClaimEvidenceFrame(frame)
	if err != nil {
		t.Fatalf("NormalizeClaimEvidenceFrame failed: %v", err)
	}
	if bytes.Contains(got, []byte("Sensitive source excerpt")) || !bytes.Contains(got, []byte(`"excerpt_redacted":true`)) || !bytes.Contains(got, []byte(`9007199254740993`)) {
		t.Fatalf("frame not normalized/redacted properly: %s", got)
	}
	ev, ok := ParseAGUIFrame(got)
	if !ok {
		t.Fatal("normalized frame did not parse")
	}
	var value struct {
		ClaimEvidence []citation.ClaimEvidenceItem `json:"claim_evidence"`
	}
	if err := json.Unmarshal(ev.Data["value"], &value); err != nil {
		t.Fatal(err)
	}
	if len(value.ClaimEvidence) != 1 || value.ClaimEvidence[0].Text != "Normalized from alias" || value.ClaimEvidence[0].EvidenceExcerpt != "" || !value.ClaimEvidence[0].ExcerptRedacted {
		t.Fatalf("claim_evidence = %#v", value.ClaimEvidence)
	}
	again, err := NormalizeClaimEvidenceFrame(got)
	if err != nil || !bytes.Equal(got, again) {
		t.Fatalf("not idempotent: %s %v", again, err)
	}

	// Unrelated frames pass through untouched.
	unrelated := []byte("event: Custom\ndata: {\"name\":\"phyto.references\",\"value\":{\"doc_list\":[{\"title\":\"Doc\"}]}}\n\n")
	untouched, err := NormalizeClaimEvidenceFrame(unrelated)
	if err != nil || !bytes.Equal(untouched, unrelated) {
		t.Fatalf("unrelated frame changed: %s %v", untouched, err)
	}

	// Malformed claim_evidence root fails closed.
	if _, err := NormalizeClaimEvidenceFrame([]byte("event: Custom\ndata: {\"name\":\"phyto.claim_evidence\",\"value\":{\"claim_evidence\":\"bad\"}}\n\n")); !errors.Is(err, citation.ErrInvalidClaimEvidence) {
		t.Fatalf("expected ErrInvalidClaimEvidence, got %v", err)
	}
}

func TestNormalizeExecutionEventFrameV2RedactsClaimEvidence(t *testing.T) {
	text := "durable answer"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	longClaim := strings.Repeat("c", 600)
	event := ExecutionEventV2{
		SchemaVersion: 2, EventID: "event-claims", ExecutionID: "turn-claims", Seq: 1,
		Type: "message.completed", Status: "succeeded", OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: "message", SpanID: "root", Attempt: 1,
		Summary: ExecutionSafeSummaryV2{Key: "message.completed", Text: "Answer completed"},
		PublicPayload: map[string]any{
			"output_revision": float64(1), "message_id": "msg-claims", "source_message_id": "msg-claims",
			"base_offset": float64(0), "offset": float64(len([]rune(text))), "total_length": float64(len([]rune(text))),
			"chunk_index": float64(0), "chunk_count": float64(1), "content_sha256": digest, "text": text,
			"claim_evidence": []any{
				map[string]any{
					"claim_id": "c1", "claim_text": longClaim, "doc_id": "doc-1", "version": "v1",
					"locator": "sec. 3", "relation": "supports", "evidence_excerpt": "Secret corpus text",
				},
			},
		},
	}
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NormalizeExecutionEventFrameV2([]byte("event: execution_event\ndata: "+string(raw)+"\n\n"), "turn-claims")
	if err != nil {
		t.Fatalf("NormalizeExecutionEventFrameV2 failed: %v", err)
	}
	if bytes.Contains(got, []byte("Secret corpus text")) || !bytes.Contains(got, []byte(`"excerpt_redacted":true`)) || !bytes.Contains(got, []byte(longClaim)) {
		t.Fatalf("V2 frame not properly normalized/redacted: %s", got)
	}
}
