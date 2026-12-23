package api_service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/citation"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

func TestClaimEvidenceRoundTrip(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	oldBotConfig := rxBot.BotConfig
	rxBot.BotConfig = nil
	t.Cleanup(func() { rxBot.BotConfig = oldBotConfig })

	// 2 distinct assertions targeting 2 distinct locators on the same doc_id,
	// plus conflicts/related/unlocated, plus a duplicate entry and claim_text alias.
	rawClaims := []any{
		map[string]any{
			"claim_id":         "c1",
			"claim_text":       "OsDREB2A enhances drought tolerance.",
			"doc_id":           "doc-rice-1",
			"version":          "v2",
			"locator":          "sec. 2",
			"relation":         "supports",
			"evidence_excerpt": "Secret corpus snippet alpha",
			"ref_index":        1,
		},
		map[string]any{
			"claim_id":         "c1",
			"text":             "OsDREB2A enhances drought tolerance.",
			"doc_id":           "doc-rice-1",
			"version":          "v2",
			"locator":          "table 1",
			"relation":         "conflicts",
			"evidence_excerpt": "Secret corpus snippet beta",
			"ref_index":        1,
		},
		map[string]any{
			"claim_id":         "c2",
			"text":             "Root biomass correlates with expression.",
			"doc_id":           "doc-rice-1",
			"version":          "v2",
			"locator":          "fig. 3",
			"relation":         "related",
			"evidence_excerpt": "Secret corpus snippet gamma",
			"ref_index":        1,
		},
		map[string]any{
			"claim_id":  "c3",
			"text":      "Unlocated background statement.",
			"doc_id":    "doc-rice-2",
			"version":   "v1",
			"locator":   "",
			"relation":  "supports",
			"ref_index": 2,
		},
		// Exact composite-key duplicate of c1@sec.2 (must deduplicate without collapsing c1@table 1 or c2@fig. 3).
		map[string]any{
			"claim_id":         "c1",
			"text":             "OsDREB2A enhances drought tolerance.",
			"doc_id":           "doc-rice-1",
			"version":          "v2",
			"locator":          "sec. 2",
			"relation":         "supports",
			"evidence_excerpt": "Secret corpus snippet alpha",
			"ref_index":        1,
		},
	}
	rawClaimsJSON, err := json.Marshal(rawClaims)
	if err != nil {
		t.Fatal(err)
	}
	rawRefs := json.RawMessage(`[{"title":"Rice drought study","di":"10.1000/rice.1"},{"title":"Background review"}]`)

	// 1) V1 blocking (ShapeAnswer -> QuestionAgentLog -> AnswerCheck).
	shapedV1, err := rxBot.ShapeAnswer("knowledge", "Drought tolerance [1].", &rxBot.Formatted{
		References:    rawRefs,
		ClaimEvidence: rawClaimsJSON,
	})
	if err != nil {
		t.Fatalf("ShapeAnswer failed: %v", err)
	}
	gdb := model.DB(ctx)
	if err := gdb.Create(&model.QuestionAgentLog{
		Id: 101, DialogueId: "dlg-roundtrip-v1", FId: 0, UserName: "alice",
		Query: "drought?", Answer: shapedV1, ToolName: "KnowledgeAgent", Status: statusSucceeded, TaskId: "task-rt-1",
	}).Error; err != nil {
		t.Fatal(err)
	}
	v1Result, err := NewService().AnswerCheckWithMode(ctx, "alice", "dlg-roundtrip-v1", HistoryReadModeLegacy)
	if err != nil || len(v1Result.Rows) != 1 {
		t.Fatalf("AnswerCheck failed: rows=%d err=%v", len(v1Result.Rows), err)
	}
	var v1Envelope struct {
		Content       string                       `json:"content"`
		DocList       []map[string]any             `json:"doc_list"`
		ClaimEvidence []citation.ClaimEvidenceItem `json:"claim_evidence"`
	}
	if err := json.Unmarshal([]byte(v1Result.Rows[0].Answer), &v1Envelope); err != nil {
		t.Fatalf("unmarshal V1 blocking answer: %v", err)
	}
	expected := v1Envelope.ClaimEvidence
	if len(expected) != 4 {
		t.Fatalf("expected 4 deduplicated claims, got %d: %#v", len(expected), expected)
	}
	if expected[0].Locator != "sec. 2" || expected[1].Locator != "table 1" ||
		expected[1].Relation != citation.ClaimRelationConflicts ||
		expected[2].Relation != citation.ClaimRelationRelated ||
		expected[3].Relation != citation.ClaimRelationUnlocated {
		t.Fatalf("unexpected claim evidence structure: %#v", expected)
	}
	for _, secret := range []string{"Secret corpus snippet alpha", "Secret corpus snippet beta", "Secret corpus snippet gamma"} {
		if strings.Contains(v1Result.Rows[0].Answer, secret) {
			t.Fatalf("V1 blocking answer leaked unauthorized excerpt %q: %s", secret, v1Result.Rows[0].Answer)
		}
	}

	// 2) V1 AG-UI stream (QueryStream with duplicate phyto.claim_evidence frames).
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true}
	streamPayload1, _ := json.Marshal(map[string]any{"claim_evidence": rawClaims[:2]})
	streamPayload2, _ := json.Marshal(map[string]any{"claim_evidence": rawClaims[2:]})
	streamBody := strings.Join([]string{
		`event: RunStarted` + "\n" + `data: {"type":"RunStarted","run_id":"run-stream-rt"}`,
		`event: TextMessageContent` + "\n" + `data: {"type":"TextMessageContent","delta":"Drought tolerance [1]."}`,
		`event: Custom` + "\n" + `data: {"type":"Custom","name":"phyto.references","value":{"doc_list":[{"title":"Rice drought study","di":"10.1000/rice.1"},{"title":"Background review"}]}}`,
		`event: Custom` + "\n" + `data: {"type":"Custom","name":"phyto.claim_evidence","value":` + string(streamPayload1) + `}`,
		`event: Custom` + "\n" + `data: {"type":"Custom","name":"phyto.claim_evidence","value":` + string(streamPayload2) + `}`,
		`event: RunFinished` + "\n" + `data: {"type":"RunFinished","run_id":"run-stream-rt"}`,
		"",
	}, "\n\n")
	if err := gdb.Exec(`CREATE TABLE IF NOT EXISTS users (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT, code TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`CREATE TABLE IF NOT EXISTS tool_names (id INTEGER PRIMARY KEY, tool_name TEXT NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`CREATE TABLE IF NOT EXISTS user_tool_names (id INTEGER PRIMARY KEY AUTOINCREMENT, code TEXT NOT NULL, tool_id TEXT NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	_ = gdb.Exec(`INSERT INTO users (email, code) VALUES ('alice', 'user')`)
	_ = gdb.Exec(`INSERT INTO tool_names (id, tool_name) VALUES (1, 'ChatAgent'), (2, 'KnowledgeAgent')`)
	_ = gdb.Exec(`INSERT INTO user_tool_names (code, tool_id) VALUES ('user', '1'), ('user', '2')`)

	streamSvc := &Service{
		eventClient: &fakeStreamExecutionEventClient{streamBody: streamBody},
	}
	var forwardedFrames [][]byte
	acc := rxBot.NewAGUIAccumulator("")
	_, err = streamSvc.QueryStream(ctx, "alice", QueryInput{
		Query: "drought?", Mode: "expert", Tool: "KnowledgeAgent", ClientTurnID: "turn-stream-roundtrip",
	}, nil, func(frame []byte) error {
		forwardedFrames = append(forwardedFrames, append([]byte(nil), frame...))
		if ev, ok := rxBot.ParseAGUIFrame(frame); ok {
			acc.Observe(ev)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("QueryStream failed: %v", err)
	}
	for _, f := range forwardedFrames {
		for _, secret := range []string{"Secret corpus snippet alpha", "Secret corpus snippet beta", "Secret corpus snippet gamma"} {
			if bytes.Contains(f, []byte(secret)) {
				t.Fatalf("AG-UI SSE frame leaked unauthorized excerpt %q: %s", secret, f)
			}
		}
	}
	var streamClaims []citation.ClaimEvidenceItem
	if err := json.Unmarshal(acc.ClaimEvidenceJSON(), &streamClaims); err != nil {
		t.Fatalf("unmarshal streamed ClaimEvidenceJSON: %v", err)
	}
	if !reflect.DeepEqual(streamClaims, expected) {
		t.Fatalf("stream claim_evidence = %#v, want %#v", streamClaims, expected)
	}

	// 3) V2 outbox projection + 4) V2 events + 5) History reload.
	setupExecutionRuntimeV2DB(t)
	gdb = model.DB(ctx)
	v2ID := "turn-v2-roundtrip"
	inV2 := QueryInput{Query: "drought?", Mode: "expert", Tool: "KnowledgeAgent", ClientTurnID: v2ID, Locale: "en-US"}
	targetV2 := v1SubmissionTarget{dialogueID: "dlg-roundtrip-v2", mode: "expert", operation: "append"}
	admittedV2, err := NewService().admitExecutionCommand(ctx, "alice", inV2, targetV2, AgentPermissionResolution{AllowedTools: []string{"KnowledgeAgent"}}, false, "knowledge")
	if err != nil {
		t.Fatalf("admitExecutionCommand failed: %v", err)
	}
	answerText := "Drought tolerance [1]."
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(answerText)))
	payload := messageContentPayload(admittedV2.assistantMessageID, answerText, 1, 0, int64(len([]rune(answerText))), 0, 1, digest)
	payload["references"] = []any{
		map[string]any{"title": "Rice drought study", "di": "10.1000/rice.1"},
		map[string]any{"title": "Background review"},
	}
	payload["claim_evidence"] = rawClaims
	now := time.Now().UTC()
	fakeRuntime := &fakeExecutionRuntimeV2{
		admission: &rxBot.ExecutionAdmissionResponseV2{
			SchemaVersion: 2, ExecutionID: v2ID, RunID: "run-v2-rt", AgentSlug: "knowledge",
			Status: "queued", SupervisorRevision: 1,
		},
		page: &rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: v2ID, NextAfterSeq: 2,
			Items: []rxBot.ExecutionEventV2{
				{
					SchemaVersion: 2, ExecutionID: v2ID, EventID: "evt-msg-rt", Seq: 1,
					Type: "message.completed", Status: "succeeded", OccurredAt: now.Format(time.RFC3339Nano),
					Source: "message", SpanID: "root", Attempt: 1,
					Summary:       rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Completed"},
					PublicPayload: payload,
				},
				{
					SchemaVersion: 2, ExecutionID: v2ID, EventID: "evt-term-rt", Seq: 2,
					Type: "execution.succeeded", Status: "succeeded", OccurredAt: now.Format(time.RFC3339Nano),
					Source: "runtime", SpanID: "root", Attempt: 1,
					Summary:       rxBot.ExecutionSafeSummaryV2{Key: "execution.succeeded", Text: "Succeeded"},
					PublicPayload: map[string]any{},
				},
			},
		},
		snapshot: &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: v2ID, RunID: "run-v2-rt", AgentSlug: "knowledge",
			Status: "succeeded", LatestSeq: 2, OutputRevision: 1, OutputOffset: int64(len([]rune(answerText))),
			TrackingHealth: "healthy",
			Terminal:       &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-term-rt", ResultRevision: 1},
		},
	}
	workerSvc := &Service{runtimeClient: fakeRuntime}
	if stats, err := workerSvc.DispatchExecutionOutboxOnce(ctx, "worker-rt"); err != nil || stats.Acknowledged != 1 {
		t.Fatalf("dispatch stats=%#v err=%v", stats, err)
	}
	if stats, err := workerSvc.ProjectExecutionsOnce(ctx); err != nil || stats.Projected != 1 {
		t.Fatalf("project stats=%#v err=%v", stats, err)
	}

	// Verify persisted EventJSON never stores unredacted excerpts.
	var rawEventJSON string
	if err := gdb.Raw(`SELECT event_json FROM question_agent_execution_events_v2 WHERE user_name = ? AND execution_id = ? AND seq = 1`, "alice", v2ID).Row().Scan(&rawEventJSON); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Secret corpus snippet alpha", "Secret corpus snippet beta", "Secret corpus snippet gamma"} {
		if strings.Contains(rawEventJSON, secret) {
			t.Fatalf("persisted EventJSON leaked unauthorized excerpt %q: %s", secret, rawEventJSON)
		}
	}

	// Verify ExecutionEventsPageV2 (live & cached).
	livePage, err := workerSvc.ExecutionEventsPageV2(ctx, "alice", v2ID, 0, 50)
	if err != nil || len(livePage.Items) != 2 {
		t.Fatalf("live ExecutionEventsPageV2 failed: page=%#v err=%v", livePage, err)
	}
	liveClaims, ok := livePage.Items[0].PublicPayload["claim_evidence"].([]citation.ClaimEvidenceItem)
	if !ok || !reflect.DeepEqual(liveClaims, expected) {
		t.Fatalf("live V2 event claim_evidence = %#v, want %#v", livePage.Items[0].PublicPayload["claim_evidence"], expected)
	}
	fakeRuntime.pageErr = context.DeadlineExceeded
	cachedPage, err := workerSvc.ExecutionEventsPageV2(ctx, "alice", v2ID, 0, 50)
	if err != nil || len(cachedPage.Items) != 2 {
		t.Fatalf("cached ExecutionEventsPageV2 failed: page=%#v err=%v", cachedPage, err)
	}
	cachedClaims, ok := cachedPage.Items[0].PublicPayload["claim_evidence"].([]citation.ClaimEvidenceItem)
	if !ok || !reflect.DeepEqual(cachedClaims, expected) {
		t.Fatalf("cached V2 event claim_evidence = %#v, want %#v", cachedPage.Items[0].PublicPayload["claim_evidence"], expected)
	}

	// Verify ConversationHistoryV2 reload matches identically.
	history, err := workerSvc.ConversationHistoryV2(ctx, "alice", "dlg-roundtrip-v2")
	if err != nil || len(history.Messages) < 2 || len(history.Executions) != 1 {
		t.Fatalf("ConversationHistoryV2 failed: history=%#v err=%v", history, err)
	}
	if !reflect.DeepEqual(history.Messages[1].ClaimEvidence, expected) {
		t.Fatalf("history message claim_evidence = %#v, want %#v", history.Messages[1].ClaimEvidence, expected)
	}
	histEventClaims, ok := history.Executions[0].Events[0].PublicPayload["claim_evidence"].([]citation.ClaimEvidenceItem)
	if !ok || !reflect.DeepEqual(histEventClaims, expected) {
		t.Fatalf("history event claim_evidence = %#v, want %#v", history.Executions[0].Events[0].PublicPayload["claim_evidence"], expected)
	}
}

func TestClaimEvidenceLegacyDocListOnlyUnchanged(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	oldBotConfig := rxBot.BotConfig
	rxBot.BotConfig = nil
	t.Cleanup(func() { rxBot.BotConfig = oldBotConfig })

	// V1 doc_list-only.
	shaped, err := rxBot.ShapeAnswer("review", "Legacy [1].", &rxBot.Formatted{
		References: json.RawMessage(`[{"title":"Legacy Study","di":"10.1000/legacy"}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(shaped, "claim_evidence") {
		t.Fatalf("doc_list-only shaped answer contained claim_evidence: %s", shaped)
	}
	gdb := model.DB(ctx)
	if err := gdb.Create(&model.QuestionAgentLog{
		Id: 201, DialogueId: "dlg-legacy-only", FId: 0, UserName: "alice",
		Answer: shaped, ToolName: "ReviewAgent", Status: statusSucceeded, TaskId: "task-legacy",
	}).Error; err != nil {
		t.Fatal(err)
	}
	v1Rows, err := NewService().AnswerCheck(ctx, "alice", "dlg-legacy-only")
	if err != nil || len(v1Rows) != 1 || strings.Contains(v1Rows[0].Answer, "claim_evidence") {
		t.Fatalf("legacy AnswerCheck changed: rows=%#v err=%v", v1Rows, err)
	}

	// V2 doc_list-only.
	v2ID := "turn-legacy-v2"
	admitted, err := NewService().admitExecutionCommand(ctx, "alice",
		QueryInput{Query: "legacy?", Mode: "expert", Tool: "ReviewAgent", ClientTurnID: v2ID},
		v1SubmissionTarget{dialogueID: "dlg-legacy-v2", mode: "expert", operation: "append"},
		AgentPermissionResolution{AllowedTools: []string{"ReviewAgent"}}, false, "review",
	)
	if err != nil {
		t.Fatal(err)
	}
	text := "Legacy [1]."
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	payload := messageContentPayload(admitted.assistantMessageID, text, 1, 0, int64(len(text)), 0, 1, digest)
	payload["references"] = []any{map[string]any{"title": "Legacy Study"}}
	now := time.Now().UTC()
	workerSvc := &Service{runtimeClient: &fakeExecutionRuntimeV2{
		admission: &rxBot.ExecutionAdmissionResponseV2{SchemaVersion: 2, ExecutionID: v2ID, RunID: "run-leg", AgentSlug: "review", Status: "queued", SupervisorRevision: 1},
		page: &rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: v2ID, NextAfterSeq: 1,
			Items: []rxBot.ExecutionEventV2{{
				SchemaVersion: 2, ExecutionID: v2ID, EventID: "evt-leg", Seq: 1, Type: "message.completed", Status: "succeeded",
				OccurredAt: now.Format(time.RFC3339Nano), Source: "message", SpanID: "root", Attempt: 1,
				Summary: rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Done"}, PublicPayload: payload,
			}},
		},
		snapshot: &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: v2ID, RunID: "run-leg", AgentSlug: "review", Status: "succeeded", LatestSeq: 1,
			OutputRevision: 1, OutputOffset: int64(len(text)), TrackingHealth: "healthy",
			Terminal: &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-leg", ResultRevision: 1},
		},
	}}
	if _, err := workerSvc.DispatchExecutionOutboxOnce(ctx, "w"); err != nil {
		t.Fatal(err)
	}
	if _, err := workerSvc.ProjectExecutionsOnce(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := workerSvc.ConversationHistoryV2(ctx, "alice", "dlg-legacy-v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages[1].References) != 1 || len(history.Messages[1].ClaimEvidence) != 0 {
		t.Fatalf("legacy V2 message drifted: %#v", history.Messages[1])
	}
	encodedHist, _ := json.Marshal(history)
	if strings.Contains(string(encodedHist), "claim_evidence") {
		t.Fatalf("legacy V2 history JSON emitted claim_evidence: %s", encodedHist)
	}
}

func TestClaimEvidenceUnknownDocNeverLinksFirstRef(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	rawClaims := json.RawMessage(`[
		{"claim_id":"c-empty","text":"No doc id","doc_id":"","locator":"p. 2","relation":"supports","ref_index":1},
		{"claim_id":"c-unknown","text":"Unknown doc id","doc_id":"unknown","locator":"p. 3","relation":"related","ref_index":1}
	]`)
	shaped, err := rxBot.ShapeAnswer("knowledge", "Answer [1].", &rxBot.Formatted{
		References:    json.RawMessage(`[{"title":"First Ref"}]`),
		ClaimEvidence: rawClaims,
	})
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		ClaimEvidence []citation.ClaimEvidenceItem `json:"claim_evidence"`
	}
	if err := json.Unmarshal([]byte(shaped), &env); err != nil {
		t.Fatal(err)
	}
	for _, item := range env.ClaimEvidence {
		if item.RefIndex != nil {
			t.Fatalf("unknown doc_id linked to ref_index=%d: %#v", *item.RefIndex, item)
		}
	}

	// Verify V2 history & projection also keep RefIndex nil.
	v2ID := "turn-unknown-doc"
	admitted, err := NewService().admitExecutionCommand(ctx, "alice",
		QueryInput{Query: "q", Mode: "expert", Tool: "KnowledgeAgent", ClientTurnID: v2ID},
		v1SubmissionTarget{dialogueID: "dlg-unknown-doc", mode: "expert", operation: "append"},
		AgentPermissionResolution{AllowedTools: []string{"KnowledgeAgent"}}, false, "knowledge",
	)
	if err != nil {
		t.Fatal(err)
	}
	text := "Answer [1]."
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	payload := messageContentPayload(admitted.assistantMessageID, text, 1, 0, int64(len(text)), 0, 1, digest)
	payload["references"] = []any{map[string]any{"title": "First Ref"}}
	var decodedClaims []any
	_ = json.Unmarshal(rawClaims, &decodedClaims)
	payload["claim_evidence"] = decodedClaims
	now := time.Now().UTC()
	workerSvc := &Service{runtimeClient: &fakeExecutionRuntimeV2{
		admission: &rxBot.ExecutionAdmissionResponseV2{SchemaVersion: 2, ExecutionID: v2ID, RunID: "run-unk", AgentSlug: "knowledge", Status: "queued", SupervisorRevision: 1},
		page: &rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: v2ID, NextAfterSeq: 1,
			Items: []rxBot.ExecutionEventV2{{
				SchemaVersion: 2, ExecutionID: v2ID, EventID: "evt-unk", Seq: 1, Type: "message.completed", Status: "succeeded",
				OccurredAt: now.Format(time.RFC3339Nano), Source: "message", SpanID: "root", Attempt: 1,
				Summary: rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Done"}, PublicPayload: payload,
			}},
		},
		snapshot: &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: v2ID, RunID: "run-unk", AgentSlug: "knowledge", Status: "succeeded", LatestSeq: 1,
			OutputRevision: 1, OutputOffset: int64(len(text)), TrackingHealth: "healthy",
			Terminal: &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-unk", ResultRevision: 1},
		},
	}}
	if _, err := workerSvc.DispatchExecutionOutboxOnce(ctx, "w"); err != nil {
		t.Fatal(err)
	}
	if _, err := workerSvc.ProjectExecutionsOnce(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := workerSvc.ConversationHistoryV2(ctx, "alice", "dlg-unknown-doc")
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages[1].ClaimEvidence) != 2 {
		t.Fatalf("expected 2 claims, got %#v", history.Messages[1].ClaimEvidence)
	}
	for _, item := range history.Messages[1].ClaimEvidence {
		if item.RefIndex != nil {
			t.Fatalf("V2 unknown doc_id linked ref_index=%d: %#v", *item.RefIndex, item)
		}
	}
}

func TestClaimEvidenceFailClosedExcerptRedaction(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	gdb := model.DB(ctx)
	now := time.Now().UTC()

	const secretExcerpt = "TOP_SECRET_CORPUS_EXCERPT_DO_NOT_LEAK"

	// Pre-populate unredacted DB rows (simulating legacy/raw storage) for V2 history & web_cache event reads.
	rawClaimsJSON := fmt.Sprintf(`[{"claim_id":"c1","claim_text":"Claim","doc_id":"doc-secret","version":"v1","locator":"sec. 1","relation":"supports","evidence_excerpt":%q,"ref_index":1}]`, secretExcerpt)
	assistantID := "msg-assistant-redact"
	if err := gdb.Create(&model.ConversationMessageV2{
		MessageID: assistantID, UserName: "alice", DialogueID: "dlg-redact-v2", MessageIndex: 1,
		ExecutionID: "turn-redact-v2", SourceMessageID: assistantID, MessageType: "assistant", Role: "assistant",
		Visibility: "user", ContentRevision: 1, ContentOffset: 6, ContentLength: 6, Content: "answer",
		ClaimEvidenceJSON: rawClaimsJSON, Status: "succeeded", OccurredAt: now, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
		UserName: "alice", ExecutionID: "turn-redact-v2", RequestFingerprint: strings.Repeat("f", 64),
		FingerprintVersion: 2, DialogueID: stringPtr("dlg-redact-v2"), AssistantMessageID: &assistantID,
		Status: "succeeded", LatestCursor: 1, TrackingHealth: "healthy", CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	rawEventJSON := fmt.Sprintf(`{"schema_version":2,"event_id":"evt-redact","execution_id":"turn-redact-v2","seq":1,"type":"message.completed","status":"succeeded","occurred_at":"2026-08-21T00:00:00Z","source":"message","span_id":"root","attempt":1,"summary":{"key":"message.completed","text":"Done"},"public_payload":{"output_revision":1,"message_id":"msg-assistant-redact","source_message_id":"msg-assistant-redact","base_offset":0,"offset":6,"total_length":6,"chunk_index":0,"chunk_count":1,"content_sha256":"%x","text":"answer","claim_evidence":%s}}`, sha256.Sum256([]byte("answer")), rawClaimsJSON)
	if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
		UserName: "alice", ExecutionID: "turn-redact-v2", Seq: 1,
		EventID: "evt-redact", EventType: "message.completed", EventJSON: rawEventJSON,
		OccurredAt: now, CreatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	history, err := svc.ConversationHistoryV2(ctx, "alice", "dlg-redact-v2")
	if err != nil {
		t.Fatal(err)
	}
	histBytes, _ := json.Marshal(history)
	if strings.Contains(string(histBytes), secretExcerpt) {
		t.Fatalf("ConversationHistoryV2 leaked secret excerpt: %s", histBytes)
	}
	if len(history.Messages[0].ClaimEvidence) != 1 || !history.Messages[0].ClaimEvidence[0].ExcerptRedacted || history.Messages[0].ClaimEvidence[0].EvidenceExcerpt != "" {
		t.Fatalf("ConversationHistoryV2 message not fail-closed redacted: %#v", history.Messages[0].ClaimEvidence)
	}

	page, err := svc.ExecutionEventsPageV2(ctx, "alice", "turn-redact-v2", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	pageBytes, _ := json.Marshal(page)
	if strings.Contains(string(pageBytes), secretExcerpt) {
		t.Fatalf("ExecutionEventsPageV2 leaked secret excerpt: %s", pageBytes)
	}

	detail, err := svc.ExecutionEventDetailV2(ctx, "alice", "turn-redact-v2", "evt-redact")
	if err != nil {
		t.Fatal(err)
	}
	detailBytes, _ := json.Marshal(detail)
	if strings.Contains(string(detailBytes), secretExcerpt) {
		t.Fatalf("ExecutionEventDetailV2 leaked secret excerpt: %s", detailBytes)
	}

	// Verify ExecutionEventStream redacts both AG-UI phyto.claim_evidence and V2 execution_event frames.
	streamSvc := &Service{
		eventClient: &fakeStreamExecutionEventClient{
			streamBody: "event: Custom\ndata: {\"type\":\"Custom\",\"name\":\"phyto.claim_evidence\",\"value\":{\"claim_evidence\":" + rawClaimsJSON + "}}\n\n" +
				"event: execution_event\ndata: " + rawEventJSON + "\n\n",
		},
	}
	stream, _, err := streamSvc.ExecutionEventStream(ctx, "alice", "turn-redact-v2", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	streamed, err := io.ReadAll(stream)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(streamed, []byte(secretExcerpt)) {
		t.Fatalf("ExecutionEventStream leaked secret excerpt: %s", streamed)
	}
	if bytes.Count(streamed, []byte(`"excerpt_redacted":true`)) != 2 {
		t.Fatalf("expected 2 redacted frames in stream output: %s", streamed)
	}
}

func stringPtr(value string) *string { return &value }

func readVendoredC3Fixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "external", "bot", "testdata", "head", "claim-evidence", "v2", "fixtures", "valid", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read vendored fixture %s: %v", name, err)
	}
	return raw
}

type fakeClaimEvidenceRuntimeV2 struct {
	*fakeExecutionRuntimeV2
	queryCalls  []rxBot.ClaimEvidenceContentQuery
	queryOwners []string
	queryBody   string
	queryMeta   rxBot.ExecutionTargetContentMetadataV2
	queryErr    error
	nonV2Body   string
	nonV2Meta   rxBot.ExecutionTargetContentMetadataV2
	nonV2Err    error
	nonV2IDs    []string
}

func (f *fakeClaimEvidenceRuntimeV2) OpenExecutionTargetContentWithQueryV2(
	_ context.Context,
	owner, _, _, _ string,
	query rxBot.ClaimEvidenceContentQuery,
) (io.ReadCloser, rxBot.ExecutionTargetContentMetadataV2, rxBot.ResponseMeta, error) {
	f.queryOwners = append(f.queryOwners, owner)
	f.queryCalls = append(f.queryCalls, query)
	if f.queryErr != nil {
		return nil, rxBot.ExecutionTargetContentMetadataV2{}, rxBot.ResponseMeta{}, f.queryErr
	}
	body := f.queryBody
	meta := f.queryMeta
	if body == "" {
		body = f.targetBody
		meta = f.targetMeta
	}
	return io.NopCloser(strings.NewReader(body)), meta, rxBot.ResponseMeta{}, nil
}

func (f *fakeClaimEvidenceRuntimeV2) OpenNonV2ClaimEvidenceArtifact(
	_ context.Context,
	artifactID string,
	query rxBot.ClaimEvidenceContentQuery,
) (io.ReadCloser, rxBot.ExecutionTargetContentMetadataV2, rxBot.ResponseMeta, error) {
	f.nonV2IDs = append(f.nonV2IDs, artifactID)
	f.queryCalls = append(f.queryCalls, query)
	if f.nonV2Err != nil {
		return nil, rxBot.ExecutionTargetContentMetadataV2{}, rxBot.ResponseMeta{}, f.nonV2Err
	}
	return io.NopCloser(strings.NewReader(f.nonV2Body)), f.nonV2Meta, rxBot.ResponseMeta{}, nil
}

func buildCanonicalEvidenceRef(t *testing.T, id, viewID string, b citation.EvidenceBundle) (citation.EvidenceRef, []byte, map[string]any) {
	t.Helper()
	canon, err := citation.CanonicalC3(b)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(canon))
	ref := citation.EvidenceRef{
		Kind: "artifact", ID: id, ArtifactType: "claim_evidence", SchemaVersion: 2,
		AnswerIdentity: b.AnswerIdentity, VerificationID: b.VerificationID, ViewID: viewID,
		ClaimCount: b.ClaimCount, RowCount: b.RowCount, SizeBytes: int64(len(canon)), ContentSHA256: digest,
	}
	rawRef, err := citation.CanonicalC3(ref)
	if err != nil {
		t.Fatal(err)
	}
	var refMap map[string]any
	if err := json.Unmarshal(rawRef, &refMap); err != nil {
		t.Fatal(err)
	}
	return ref, canon, refMap
}

func buildS19LargeBundle(t *testing.T) (citation.EvidenceBundle, []byte, string) {
	t.Helper()
	answer := "🌾水稻 OsSYN1 modulates drought tolerance across studies."
	answerSHA := fmt.Sprintf("%x", sha256.Sum256([]byte(answer)))
	rev := int64(1)
	pad := strings.Repeat("x", 200)
	rows := make([]citation.C3ClaimEvidenceRow, 0, 56)
	for i := 0; i < 48; i++ {
		docID := fmt.Sprintf("doc-s19-sup-%03d", i)
		loc := fmt.Sprintf("section:results#p%d", i+1)
		ver, vs := "v1", "upstream"
		snip := fmt.Sprintf("Support %03d 稻: %s", i, pad)
		title := fmt.Sprintf("Synthetic Support Study %03d", i)
		origin := "auto_suggested"
		occID := "occ-s19-001"
		rows = append(rows, citation.C3ClaimEvidenceRow{
			ClaimID: "claim-s19-001", Text: "OsSYN1 modulates drought tolerance.",
			DocID: &docID, Version: &ver, VersionSource: &vs, Locator: &loc,
			Relation: citation.C3RelationSupports, Snippet: &snip, DocTitle: &title,
			VerificationOrigin: &origin,
			Associations:       []citation.C3EvidenceAssociation{{OccurrenceID: &occID, SourceScope: "same_round_other"}},
		})
	}
	for i := 0; i < 8; i++ {
		docID := fmt.Sprintf("doc-s19-con-%03d", i)
		loc := fmt.Sprintf("section:results#c%d", i+1)
		ver, vs := "v1", "upstream"
		snip := fmt.Sprintf("Contradict %03d 稻: %s", i, pad)
		title := fmt.Sprintf("Synthetic Contradict Study %03d", i)
		origin := "auto_suggested"
		occID := "occ-s19-001"
		rows = append(rows, citation.C3ClaimEvidenceRow{
			ClaimID: "claim-s19-001", Text: "OsSYN1 modulates drought tolerance.",
			DocID: &docID, Version: &ver, VersionSource: &vs, Locator: &loc,
			Relation: citation.C3RelationContradicts, Snippet: &snip, DocTitle: &title,
			VerificationOrigin: &origin,
			Associations:       []citation.C3EvidenceAssociation{{OccurrenceID: &occID, SourceScope: "same_round_other"}},
		})
	}
	sec := "sec-results"
	bundle := citation.EvidenceBundle{
		SchemaVersion: 2,
		AnswerIdentity: citation.C3AnswerIdentity{
			Kind: "v2", ExecutionID: "exec-s19-001", MessageID: "msg-s19-001",
			OutputRevision: &rev, AnswerSHA256: answerSHA,
		},
		VerificationID: "ver-s19-001", RecordKind: "initial",
		ScopeSummary:    "Deterministic S19 >16 KiB boundary bundle.",
		InventoryStatus: "complete", VerificationStatus: "complete",
		ClaimCount: 1, RowCount: int64(len(rows)),
		MaterialSummary: []citation.C3MaterialSummaryEntry{},
		ClaimInventory: []citation.C3ClaimInventoryItem{{
			ClaimID: "claim-s19-001", Text: "OsSYN1 modulates drought tolerance.",
			Qualifiers: []string{}, InTargetScope: true, ScopeStatus: "in_scope",
			CheckStatus: "complete", HasConflict: true,
			Occurrences: []citation.C3ClaimOccurrence{{
				OccurrenceID: "occ-s19-001", Quote: answer, Context: answer,
				Start: 0, End: int64(len([]rune(answer))), SectionID: &sec,
				CandidateLocators: []citation.C3CandidateLocator{},
				OriginalCitations: []citation.C3OriginalCitationCheck{},
			}},
		}},
		ClaimEvidence: rows,
	}
	canon, err := citation.CanonicalC3(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if len(canon) <= 16384 {
		t.Fatalf("expected S19 canonical bundle > 16384 bytes, got %d", len(canon))
	}
	if err := citation.ValidateEvidenceBundleAnswer(bundle, answer); err != nil {
		t.Fatal(err)
	}
	return bundle, canon, answer
}

func TestClaimEvidenceRevisionAndScope(t *testing.T) {
	t.Run("request_scope_forwarding_and_recheck_without_splicing_brief_gene_id", func(t *testing.T) {
		modeAll := "all"
		supp := true
		verAll := &citation.VerificationRequest{RequestKind: "initial", Mode: &modeAll, Supplement: &supp}
		modeSel := "selected"
		verSel := &citation.VerificationRequest{
			RequestKind: "initial",
			Mode:        &modeSel,
			Targets: &citation.VerificationTargets{
				SectionIDs: []string{"sec-abstract"},
				Quotes:     []string{"OsSYN1 boosts stem length [1]."},
				ClaimIDs:   []string{"claim-001"},
			},
		}
		recheckID := "ver-orig-001"
		verRecheck := &citation.VerificationRequest{RequestKind: "recheck", RecheckOf: &recheckID}

		// BriefGene retains pure gene ID without splicing verification options.
		bgCmd, err := canonicalExecutionCommand(
			"alice",
			QueryInput{Query: "Os01g0177400", Mode: "expert", Tool: "BriefGeneAgent", ClientTurnID: "turn-bg-ver", Locale: "zh-CN", Verification: verSel},
			v1SubmissionTarget{dialogueID: "dlg-bg", mode: "expert", operation: "append"},
			"brief_gene",
			[]string{"BriefGeneAgent"},
			nil,
		)
		if err != nil {
			t.Fatalf("canonicalExecutionCommand brief_gene failed: %v", err)
		}
		bgArgs, err := botArgumentsForCommand(bgCmd)
		if err != nil {
			t.Fatalf("botArgumentsForCommand brief_gene failed: %v", err)
		}
		if bgArgs["user_query"] != "Os01g0177400" {
			t.Fatalf("brief_gene user_query spliced verification options: %#v", bgArgs["user_query"])
		}
		forwardedVer, ok := bgArgs["verification"].(*citation.VerificationRequest)
		if !ok || forwardedVer.Mode == nil || *forwardedVer.Mode != "selected" ||
			forwardedVer.Targets == nil || len(forwardedVer.Targets.ClaimIDs) != 1 || forwardedVer.Targets.ClaimIDs[0] != "claim-001" {
			t.Fatalf("verification scope dropped or altered: %#v", bgArgs["verification"])
		}

		// Changing verification scope must change command fingerprint.
		bgAllCmd, err := canonicalExecutionCommand(
			"alice",
			QueryInput{Query: "Os01g0177400", Mode: "expert", Tool: "BriefGeneAgent", ClientTurnID: "turn-bg-ver", Locale: "zh-CN", Verification: verAll},
			v1SubmissionTarget{dialogueID: "dlg-bg", mode: "expert", operation: "append"},
			"brief_gene",
			[]string{"BriefGeneAgent"},
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if bgCmd.Fingerprint == bgAllCmd.Fingerprint {
			t.Fatal("different verification scopes collapsed to identical execution fingerprint")
		}

		// Recheck forwards strictly {"verification", "locale"} with no fake query/gene ID.
		recheckCmd, err := canonicalExecutionCommand(
			"alice",
			QueryInput{Query: "", Mode: "expert", Tool: "ReviewAgent", ClientTurnID: "turn-recheck", Locale: "zh-CN", Verification: verRecheck},
			v1SubmissionTarget{dialogueID: "dlg-recheck", mode: "expert", operation: "append"},
			"review",
			[]string{"ReviewAgent"},
			nil,
		)
		if err != nil {
			t.Fatalf("canonicalExecutionCommand recheck failed: %v", err)
		}
		recheckArgs, err := botArgumentsForCommand(recheckCmd)
		if err != nil {
			t.Fatalf("botArgumentsForCommand recheck failed: %v", err)
		}
		if len(recheckArgs) != 2 || recheckArgs["locale"] != "zh-CN" {
			t.Fatalf("recheck args leaked extra/fake fields: %#v", recheckArgs)
		}
		if _, hasQuery := recheckArgs["user_query"]; hasQuery {
			t.Fatalf("recheck args fabricated user_query: %#v", recheckArgs)
		}
		rcVer, ok := recheckArgs["verification"].(*citation.VerificationRequest)
		if !ok || rcVer.RequestKind != "recheck" || rcVer.RecheckOf == nil || *rcVer.RecheckOf != recheckID {
			t.Fatalf("recheck verification altered: %#v", recheckArgs["verification"])
		}

		// Uncovered agent and mixed recheck inputs must fail closed.
		if _, err := rxBot.BuildAgentArguments("data", rxBot.AgentArgumentInput{UserQuery: "q", Verification: verAll}); err == nil {
			t.Fatal("BuildAgentArguments accepted verification for uncovered agent data")
		}
		if _, err := rxBot.BuildAgentArguments("review", rxBot.AgentArgumentInput{UserQuery: "extra query", Verification: verRecheck}); err == nil {
			t.Fatal("BuildAgentArguments accepted mixed business query with recheck_of")
		}
	})

	t.Run("admit_empty_query_recheck_skips_conversation_v1_envelope", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		ctx := context.Background()
		recheckID := "ver-orig-recheck-v1"
		verRecheck := &citation.VerificationRequest{RequestKind: "recheck", RecheckOf: &recheckID}
		admitted, err := NewService().admitExecutionCommand(
			ctx,
			"alice",
			QueryInput{
				Query:        "",
				Mode:         "expert",
				Tool:         "KnowledgeAgent",
				ClientTurnID: "turn-recheck-conv-v1",
				Locale:       "en-US",
				Verification: verRecheck,
			},
			v1SubmissionTarget{dialogueID: "dlg-recheck-conv-v1", mode: "expert", operation: "append"},
			AgentPermissionResolution{AllowedTools: []string{"KnowledgeAgent"}},
			true,
			"knowledge",
		)
		if err != nil {
			t.Fatalf("admitExecutionCommand empty-query recheck with conversationV1=true failed: %v", err)
		}
		if admitted.envelope != nil {
			t.Fatalf("recheck admission unexpectedly attached conversation envelope: %#v", admitted.envelope)
		}
		var outboxRow model.QuestionAgentExecutionOutbox
		if err := model.DB(ctx).Where("user_name = ? AND execution_id = ?", "alice", "turn-recheck-conv-v1").Take(&outboxRow).Error; err != nil {
			t.Fatalf("load outbox row: %v", err)
		}
		var persistedCmd canonicalMessageExecutionCommand
		if err := json.Unmarshal([]byte(outboxRow.CommandJSON), &persistedCmd); err != nil {
			t.Fatalf("unmarshal CommandJSON: %v", err)
		}
		if persistedCmd.Conversation != nil {
			t.Fatalf("persisted recheck command attached conversation envelope: %#v", persistedCmd.Conversation)
		}
		args, err := botArgumentsForCommand(persistedCmd)
		if err != nil {
			t.Fatalf("botArgumentsForCommand failed: %v", err)
		}
		if _, hasQuery := args["user_query"]; hasQuery {
			t.Fatalf("recheck leaked user_query: %#v", args)
		}
		if _, hasConv := args["conversation"]; hasConv {
			t.Fatalf("recheck leaked conversation: %#v", args)
		}
	})

	t.Run("v2_message_frame_accepts_c3_reference_and_rejects_inline_legacy_mix", func(t *testing.T) {
		rawRef := readVendoredC3Fixture(t, "evidence_ref_v2.json")
		var refMap map[string]any
		if err := json.Unmarshal(rawRef, &refMap); err != nil {
			t.Fatal(err)
		}
		answerID := refMap["answer_identity"].(map[string]any)
		execID := answerID["execution_id"].(string)
		msgID := answerID["message_id"].(string)
		digest := answerID["answer_sha256"].(string)
		answer := "OsSYN1 boosts stem length [1]. OsSYN1 inhibits root growth. OsSYN1 binds OsSYN9 directly. OsSYN1 doubles yield [2]. OsSYN1 maps to locus LOC1. Background note on rice."
		payload := messageContentPayload(msgID, answer, 1, 0, int64(len([]rune(answer))), 0, 1, digest)
		payload["claim_evidence_state"] = "reference"
		payload["claim_evidence_ref"] = refMap
		eventJSON, err := json.Marshal(map[string]any{
			"schema_version": 2, "event_id": "evt-c3-ref-1", "execution_id": execID,
			"seq": 1, "type": "message.completed", "status": "succeeded",
			"occurred_at": "2026-12-21T00:00:00Z", "source": "message",
			"span_id": "root", "attempt": 1,
			"summary":        map[string]any{"key": "message.completed", "text": "Done"},
			"public_payload": payload,
		})
		if err != nil {
			t.Fatal(err)
		}
		frame := append([]byte("event: execution_event\ndata: "), append(eventJSON, '\n', '\n')...)
		out, err := rxBot.NormalizeExecutionEventFrameV2(frame, execID)
		if err != nil {
			t.Fatalf("NormalizeExecutionEventFrameV2 rejected valid C3 v2 reference frame: %v", err)
		}
		if !bytes.Contains(out, []byte(`"claim_evidence_state":"reference"`)) || !bytes.Contains(out, []byte(`"ver-s5-001"`)) {
			t.Fatalf("normalized frame lost C3 v2 reference fields: %s", out)
		}

		// Mixing legacy inline claim_evidence array with C3 v2 fields must fail closed.
		payload["claim_evidence"] = []any{}
		mixJSON, _ := json.Marshal(map[string]any{
			"schema_version": 2, "event_id": "evt-c3-mix", "execution_id": execID,
			"seq": 2, "type": "message.completed", "status": "succeeded",
			"occurred_at": "2026-12-21T00:00:00Z", "source": "message",
			"span_id": "root", "attempt": 1,
			"summary":        map[string]any{"key": "message.completed", "text": "Done"},
			"public_payload": payload,
		})
		if _, err := rxBot.NormalizeExecutionEventFrameV2(append([]byte("event: execution_event\ndata: "), append(mixJSON, '\n', '\n')...), execID); err == nil {
			t.Fatal("NormalizeExecutionEventFrameV2 accepted mixed legacy claim_evidence + C3 v2 fields")
		}

		// Strict integer rejection on wire (6949.0 must be rejected inside claim_evidence_ref).
		floatRefFrame := bytes.Replace(frame, []byte(`"size_bytes":6949`), []byte(`"size_bytes":6949.0`), 1)
		if bytes.Equal(floatRefFrame, frame) {
			t.Fatal("failed to inject float into claim_evidence_ref")
		}
		if _, err := rxBot.NormalizeExecutionEventFrameV2(floatRefFrame, execID); err == nil {
			t.Fatal("NormalizeExecutionEventFrameV2 accepted float size_bytes inside claim_evidence_ref")
		}
	})

	t.Run("non_v2_agui_and_shape_preserve_c3_v2_envelope_bytes_and_relations", func(t *testing.T) {
		rawDelivery := readVendoredC3Fixture(t, "delivery_inline_non_v2.json")
		frame := append([]byte("event: Custom\ndata: "), append([]byte(fmt.Sprintf(`{"type":"Custom","name":"phyto.claim_evidence","value":%s}`, rawDelivery)), '\n', '\n')...)
		out, err := rxBot.NormalizeClaimEvidenceFrame(frame)
		if err != nil {
			t.Fatalf("NormalizeClaimEvidenceFrame failed on C3 v2 delivery envelope: %v", err)
		}
		if !bytes.Equal(out, frame) {
			t.Fatalf("NormalizeClaimEvidenceFrame mutated C3 v2 envelope bytes:\ngot=%s\nwant=%s", out, frame)
		}

		// Legacy alias "claims" inside C3 v2 envelope must be rejected.
		badAlias := []byte("event: Custom\ndata: {\"type\":\"Custom\",\"name\":\"phyto.claim_evidence\",\"value\":{\"schema_version\":2,\"delivery_state\":\"inline\",\"claims\":[]}}\n\n")
		if _, err := rxBot.NormalizeClaimEvidenceFrame(badAlias); err == nil {
			t.Fatal("NormalizeClaimEvidenceFrame accepted legacy claims alias in C3 v2 payload")
		}

		// ShapeAnswer preserves explicit empty C3 v2 bundle (S4/empty) vs S6 legacy uncollected.
		rawEmpty := readVendoredC3Fixture(t, "empty_inventory_bundle.json")
		shapedEmpty, err := rxBot.ShapeAnswer("knowledge", "Brief conceptual definition with no key claim.", &rxBot.Formatted{
			References:    json.RawMessage(`[]`),
			ClaimEvidence: rawEmpty,
		})
		if err != nil {
			t.Fatalf("ShapeAnswer failed on explicit empty C3 v2 bundle: %v", err)
		}
		if !strings.Contains(shapedEmpty, string(bytes.TrimSpace(rawEmpty))) || !strings.Contains(shapedEmpty, `"claim_inventory": []`) || !strings.Contains(shapedEmpty, `"inventory_status": "complete"`) {
			t.Fatalf("ShapeAnswer dropped explicit empty C3 v2 fields: %s", shapedEmpty)
		}

		rawS6 := readVendoredC3Fixture(t, "s6_legacy_uncollected.json")
		shapedS6, err := rxBot.ShapeAnswer("knowledge", "Legacy answer.", &rxBot.Formatted{
			References:    json.RawMessage(`[]`),
			ClaimEvidence: rawS6,
		})
		if err != nil {
			t.Fatalf("ShapeAnswer failed on S6 legacy uncollected envelope: %v", err)
		}
		if !strings.Contains(shapedS6, string(bytes.TrimSpace(rawS6))) || !strings.Contains(shapedS6, `"status": "unverified"`) || !strings.Contains(shapedS6, `"reason": "legacy_not_collected"`) {
			t.Fatalf("ShapeAnswer altered S6 legacy uncollected envelope: %s", shapedS6)
		}

		// ShapeAnswer and normalizeAndRedactCitationAnswerForTool preserve all exact S5 relations untouched.
		rawS5 := readVendoredC3Fixture(t, "s5_contradict_and_unsupported_bundle.json")
		shapedS5, err := rxBot.ShapeAnswer("review", "S5 answer.", &rxBot.Formatted{
			References:    json.RawMessage(`[{"title":"Rice Growth Pathways","di":"10.1000/rice.1"}]`),
			ClaimEvidence: rawS5,
		})
		if err != nil {
			t.Fatalf("ShapeAnswer failed on S5 C3 v2 bundle: %v", err)
		}
		reNormalized, err := NewService().normalizeAndRedactCitationAnswerForTool(context.Background(), "alice", "ReviewAgent", shapedS5)
		if err != nil {
			t.Fatalf("normalizeAndRedactCitationAnswerForTool failed on S5 C3 v2 bundle: %v", err)
		}
		if !strings.Contains(reNormalized, string(bytes.TrimSpace(rawS5))) {
			t.Fatalf("citation normalization altered raw S5 C3 v2 bytes: %s", reNormalized)
		}
		for _, rel := range []string{`"relation": "supports"`, `"relation": "contradicts"`, `"relation": "unsupported"`} {
			if !strings.Contains(reNormalized, rel) {
				t.Fatalf("citation normalization altered/dropped S5 relation %s: %s", rel, reNormalized)
			}
		}
		// Verify related_only is also preserved verbatim without coercion by ShapeAnswer/normalize.
		rawWithRelatedOnly := bytes.Replace(rawS5, []byte(`"relation": "supports"`), []byte(`"relation": "related_only"`), -1)
		// Also align original_citations relation in claim_inventory if replaced, then verify via canonical round-trip.
		relBundle, err := citation.DecodeEvidenceBundle(rawWithRelatedOnly)
		if err != nil {
			t.Fatalf("DecodeEvidenceBundle related_only bundle failed: %v", err)
		}
		relCanon, err := citation.CanonicalC3(relBundle)
		if err != nil {
			t.Fatal(err)
		}
		shapedRel, err := rxBot.ShapeAnswer("review", "S5 related_only.", &rxBot.Formatted{
			References:    json.RawMessage(`[{"title":"Rice Growth Pathways","di":"10.1000/rice.1"}]`),
			ClaimEvidence: relCanon,
		})
		if err != nil || !strings.Contains(shapedRel, `"relation":"related_only"`) {
			t.Fatalf("ShapeAnswer altered related_only: err=%v out=%s", err, shapedRel)
		}
		// Generic citation relation helper must preserve all 4 C3 v2 relations and reject legacy aliases.
		for _, rel := range []string{"supports", "contradicts", "related_only", "unsupported"} {
			if got, err := citation.PreserveC3Relation(rel); err != nil || got != rel {
				t.Fatalf("PreserveC3Relation(%q) = %q, %v", rel, got, err)
			}
		}
		for _, legacy := range []string{"conflicts", "related", "unlocated"} {
			if _, err := citation.PreserveC3Relation(legacy); err == nil {
				t.Fatalf("PreserveC3Relation accepted legacy alias %q", legacy)
			}
		}
	})

	t.Run("f4_s20_late_older_revision_never_overwrites_newer_c3_ref_and_conflicts_fail", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		ctx := context.Background()
		gdb := model.DB(ctx)
		rawR1 := readVendoredC3Fixture(t, "s20_cross_revision_bundle_rev1.json")
		rawR2 := readVendoredC3Fixture(t, "s20_cross_revision_bundle_rev2.json")
		b1, err := citation.DecodeEvidenceBundle(rawR1)
		if err != nil {
			t.Fatal(err)
		}
		b2, err := citation.DecodeEvidenceBundle(rawR2)
		if err != nil {
			t.Fatal(err)
		}
		ans1 := "Draft revision 1 summary."
		ans2 := "Revised revision 2 summary."
		ref1, _, refMap1 := buildCanonicalEvidenceRef(t, "art-s20-r1", "view-r1", b1)
		ref2, _, refMap2 := buildCanonicalEvidenceRef(t, "art-s20-r2", "view-r2", b2)
		execID := b1.AnswerIdentity.ExecutionID
		msgID := b1.AnswerIdentity.MessageID

		admitted, err := NewService().admitExecutionCommand(
			ctx, "alice",
			QueryInput{Query: "s20?", Mode: "expert", Tool: "ReviewAgent", ClientTurnID: execID},
			v1SubmissionTarget{dialogueID: "dlg-s20", mode: "expert", operation: "append"},
			AgentPermissionResolution{AllowedTools: []string{"ReviewAgent"}}, false, "review",
		)
		if err != nil {
			t.Fatal(err)
		}
		// Force assistant message_id to match fixture identity so strict checks pass.
		if err := gdb.Model(&model.ConversationMessageV2{}).
			Where("message_id = ?", admitted.assistantMessageID).
			Updates(map[string]any{"message_id": msgID, "source_message_id": msgID}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Model(&model.QuestionAgentExecutionAdmission{}).
			Where("user_name = ? AND execution_id = ?", "alice", execID).
			Update("assistant_message_id", msgID).Error; err != nil {
			t.Fatal(err)
		}

		// Rev 2 arrives at seq=1; older Rev 1 arrives late at seq=2!
		p2 := messageContentPayload(msgID, ans2, 2, 0, int64(len([]rune(ans2))), 0, 1, b2.AnswerIdentity.AnswerSHA256)
		p2["claim_evidence_state"] = "reference"
		p2["claim_evidence_ref"] = refMap2
		p1 := messageContentPayload(msgID, ans1, 1, 0, int64(len([]rune(ans1))), 0, 1, b1.AnswerIdentity.AnswerSHA256)
		p1["claim_evidence_state"] = "reference"
		p1["claim_evidence_ref"] = refMap1

		fakeRT := &fakeExecutionRuntimeV2{
			admission: &rxBot.ExecutionAdmissionResponseV2{SchemaVersion: 2, ExecutionID: execID, RunID: "run-s20", AgentSlug: "review", Status: "queued", SupervisorRevision: 1},
			page: &rxBot.ExecutionEventPageV2{
				SchemaVersion: 2, ExecutionID: execID, NextAfterSeq: 2,
				Items: []rxBot.ExecutionEventV2{
					{
						SchemaVersion: 2, ExecutionID: execID, EventID: "evt-s20-r2", Seq: 1,
						Type: "message.completed", Status: "succeeded", OccurredAt: "2026-12-21T00:00:02Z",
						Source: "message", SpanID: "root", Attempt: 1,
						Summary: rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Rev 2"}, PublicPayload: p2,
					},
					{
						SchemaVersion: 2, ExecutionID: execID, EventID: "evt-s20-r1-late", Seq: 2,
						Type: "message.completed", Status: "succeeded", OccurredAt: "2026-12-21T00:00:03Z",
						Source: "message", SpanID: "root", Attempt: 1,
						Summary: rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Rev 1 late"}, PublicPayload: p1,
					},
				},
			},
			snapshot: &rxBot.ExecutionProjectionV2{
				SchemaVersion: 2, ExecutionID: execID, RunID: "run-s20", AgentSlug: "review",
				Status: "succeeded", LatestSeq: 2, OutputRevision: 2, OutputOffset: int64(len([]rune(ans2))),
				TrackingHealth: "healthy",
				Terminal:       &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-s20-r2", ResultRevision: 2},
			},
		}
		workerSvc := &Service{runtimeClient: fakeRT}
		if stats, err := workerSvc.DispatchExecutionOutboxOnce(ctx, "w-s20"); err != nil || stats.Acknowledged != 1 {
			t.Fatalf("dispatch stats=%#v err=%v", stats, err)
		}
		if stats, err := workerSvc.ProjectExecutionsOnce(ctx); err != nil || stats.Projected != 1 {
			t.Fatalf("project stats=%#v err=%v", stats, err)
		}
		history, err := workerSvc.ConversationHistoryV2(ctx, "alice", "dlg-s20")
		if err != nil {
			t.Fatalf("ConversationHistoryV2 failed: %v", err)
		}
		active, ok := history.ClaimEvidenceV2[msgID]
		if !ok || active.OutputRevision != 2 || active.ClaimEvidenceRef == nil || active.ClaimEvidenceRef.VerificationID != ref2.VerificationID {
			t.Fatalf("F4 violated: late rev 1 overwrote active rev 2: %#v (want %s)", active, ref2.VerificationID)
		}
		// Rev 1 event remains archived in events without clobbering active rev 2.
		if len(history.Executions) != 1 || len(history.Executions[0].Events) != 2 {
			t.Fatalf("expected both rev2 and archived late rev1 events, got %#v", history.Executions)
		}
		// Persisted ClaimEvidenceJSON must store only rev 2 ref metadata (never raw private document text).
		var persisted model.ConversationMessageV2
		if err := gdb.Where("message_id = ?", msgID).Take(&persisted).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(persisted.ClaimEvidenceJSON, ref2.VerificationID) || strings.Contains(persisted.ClaimEvidenceJSON, ref1.VerificationID) {
			t.Fatalf("persisted ClaimEvidenceJSON wrong revision: %s", persisted.ClaimEvidenceJSON)
		}

		// Same-key different-bundle conflict on rev 2 must be rejected.
		_, _, refMapConflict := buildCanonicalEvidenceRef(t, "art-s20-conflict", "view-conflict", b2)
		p2Conflict := messageContentPayload(msgID, ans2, 2, 0, int64(len([]rune(ans2))), 0, 1, b2.AnswerIdentity.AnswerSHA256)
		p2Conflict["claim_evidence_state"] = "reference"
		p2Conflict["claim_evidence_ref"] = refMapConflict
		_, err = reconstructProjectedMessage([]rxBot.ExecutionEventV2{
			fakeRT.page.Items[0],
			{
				SchemaVersion: 2, ExecutionID: execID, EventID: "evt-s20-r2-conflict", Seq: 3,
				Type: "message.completed", Status: "succeeded", OccurredAt: "2026-12-21T00:00:04Z",
				Source: "message", SpanID: "root", Attempt: 1,
				Summary: rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Rev 2 conflict"}, PublicPayload: p2Conflict,
			},
		}, execID, msgID)
		if !errors.Is(err, ErrClaimEvidenceConflict) {
			t.Fatalf("expected ErrClaimEvidenceConflict for same-key different-bundle, got %v", err)
		}
	})

	t.Run("resolve_paging_renewal_s19_utf8_cross_account_and_revoked_replay", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		ctx := context.Background()
		gdb := model.DB(ctx)
		s19Bundle, s19Canon, _ := buildS19LargeBundle(t)
		s19Ref, _, _ := buildCanonicalEvidenceRef(t, "art-s19-001", "view-s19-owner", s19Bundle)
		execID := s19Bundle.AnswerIdentity.ExecutionID
		runID := "run-s19"
		now := time.Now().UTC()
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: execID, RequestFingerprint: strings.Repeat("b", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		baseFake := &fakeExecutionRuntimeV2{
			target: &rxBot.ExecutionTargetResolutionV2{
				SchemaVersion: 2, ExecutionID: execID,
				Target:     rxBot.ExecutionTargetV2{Kind: "artifact", ID: s19Ref.ID},
				Resolution: "authorized", DeliveryAvailable: true,
				Name: "claim-evidence.json", MediaType: "application/json", SizeBytes: s19Ref.SizeBytes,
			},
			targetBody: string(s19Canon),
			targetMeta: rxBot.ExecutionTargetContentMetadataV2{
				MediaType: "application/json", FileName: "claim-evidence.json",
				HasContentLength: true, ContentLength: s19Ref.SizeBytes,
				ClaimEvidenceSHA256: s19Ref.ContentSHA256, ClaimEvidenceViewID: s19Ref.ViewID,
			},
		}
		fake := &fakeClaimEvidenceRuntimeV2{fakeExecutionRuntimeV2: baseFake}
		svc := &Service{runtimeClient: fake}

		// Bounded inline ResolveClaimEvidence succeeds for >16 KiB S19 UTF-8 bundle.
		resolved, err := svc.ResolveClaimEvidence(ctx, "alice", s19Ref)
		if err != nil {
			t.Fatalf("ResolveClaimEvidence failed on valid S19 bundle: %v", err)
		}
		if resolved.RowCount != 56 || resolved.ClaimCount != 1 {
			t.Fatalf("unexpected resolved S19 counts: %d/%d", resolved.ClaimCount, resolved.RowCount)
		}

		// Cross-account ResolveClaimEvidence and ReadClaimPage rejected.
		if _, err := svc.ResolveClaimEvidence(ctx, "mallory", s19Ref); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("cross-account ResolveClaimEvidence err=%v, want ErrExecutionRunOwnership", err)
		}
		if _, err := svc.ReadClaimPage(ctx, "mallory", execID, s19Ref, "", "", 10); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("cross-account ReadClaimPage err=%v, want ErrExecutionRunOwnership", err)
		}

		// Oversized bundle (> MaxInlineClaimEvidenceBytes) rejected before buffering.
		tooBigRef := s19Ref
		tooBigRef.SizeBytes = MaxInlineClaimEvidenceBytes + 1
		if _, err := svc.ResolveClaimEvidence(ctx, "alice", tooBigRef); !errors.Is(err, ErrClaimEvidenceTooLarge) {
			t.Fatalf("oversized ref err=%v, want ErrClaimEvidenceTooLarge", err)
		}

		// Tampered / truncated / wrong-digest payloads rejected before projection.
		tampered := append([]byte(nil), s19Canon...)
		tampered[len(tampered)-2] = '!'
		baseFake.targetBody = string(tampered)
		if _, err := svc.ResolveClaimEvidence(ctx, "alice", s19Ref); !errors.Is(err, ErrClaimEvidenceIntegrity) {
			t.Fatalf("tampered bundle err=%v, want ErrClaimEvidenceIntegrity", err)
		}
		baseFake.targetBody = string(s19Canon[:len(s19Canon)-10])
		if _, err := svc.ResolveClaimEvidence(ctx, "alice", s19Ref); !errors.Is(err, ErrClaimEvidenceIntegrity) {
			t.Fatalf("truncated bundle err=%v, want ErrClaimEvidenceIntegrity", err)
		}
		baseFake.targetBody = string(s19Canon)

		// Authorized paging with vendored S5 inventory page.
		rawS5Inv := readVendoredC3Fixture(t, "evidence_page_inventory.json")
		rawS5Ref := readVendoredC3Fixture(t, "evidence_ref_v2.json")
		s5Ref, err := citation.DecodeEvidenceRef(rawS5Ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: s5Ref.AnswerIdentity.ExecutionID, RequestFingerprint: strings.Repeat("c", 64),
			FingerprintVersion: 2, BotRunID: stringPtr("run-s5"), Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		baseFake.target = &rxBot.ExecutionTargetResolutionV2{
			SchemaVersion: 2, ExecutionID: s5Ref.AnswerIdentity.ExecutionID,
			Target:     rxBot.ExecutionTargetV2{Kind: "artifact", ID: s5Ref.ID},
			Resolution: "authorized", DeliveryAvailable: true,
			Name: "claim-evidence.json", MediaType: "application/json", SizeBytes: s5Ref.SizeBytes,
		}
		fake.queryBody = string(rawS5Inv)
		page, err := svc.ReadClaimPage(ctx, "alice", s5Ref.AnswerIdentity.ExecutionID, s5Ref, "", "", 2)
		if err != nil {
			t.Fatalf("ReadClaimPage failed: %v", err)
		}
		if page.View != "inventory" || len(page.InventoryItems) != 2 || page.Total != 6 {
			t.Fatalf("unexpected inventory page: %#v", page)
		}

		// Permission-revoked replay returns 403 error; view renewal succeeds with renewed ref.
		fake.queryErr = &rxBot.APIError{Status: http.StatusForbidden, Code: "claim_view_authorization_changed"}
		if _, err := svc.ReadClaimPage(ctx, "alice", s5Ref.AnswerIdentity.ExecutionID, s5Ref, "", "", 2); err == nil {
			t.Fatal("expected error on permission-revoked page replay")
		}
		fake.queryErr = nil
		fake.queryBody = string(readVendoredC3Fixture(t, "view_renewal_v2.json"))
		renewed, err := svc.RenewClaimEvidenceView(ctx, "alice", s5Ref.AnswerIdentity.ExecutionID, s5Ref.ID, s5Ref.VerificationID)
		if err != nil {
			t.Fatalf("RenewClaimEvidenceView failed: %v", err)
		}
		if renewed.RedactedMaterialCount != 1 || renewed.ClaimEvidenceRef.ViewID != "view-s5-redacted" {
			t.Fatalf("unexpected renewal result: %#v", renewed)
		}
		if _, err := svc.RenewClaimEvidenceView(ctx, "mallory", s5Ref.AnswerIdentity.ExecutionID, s5Ref.ID, s5Ref.VerificationID); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("cross-account RenewClaimEvidenceView err=%v, want ErrExecutionRunOwnership", err)
		}

		// Non-V2 inline resolution verifies digest & exact canonical bytes.
		rawDelivery := readVendoredC3Fixture(t, "delivery_inline_non_v2.json")
		env, err := citation.DecodeDeliveryEnvelope(rawDelivery)
		if err != nil {
			t.Fatal(err)
		}
		nonV2Canon, err := citation.CanonicalC3(*env.Bundle)
		if err != nil {
			t.Fatal(err)
		}
		nonV2Ref, _, _ := buildCanonicalEvidenceRef(t, "art-nonv2-001", env.TransportMetadata.ViewID, *env.Bundle)
		nonV2RefJSON, err := citation.CanonicalC3(nonV2Ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentLog{
			Id: 901, DialogueId: "dlg-nonv2-owner", FId: 0, UserName: "alice",
			ToolName: "KnowledgeAgent", Status: statusSucceeded, TaskId: "task-nonv2-1",
			Answer: fmt.Sprintf(`{"content":"ok","doc_list":[],"delivery_state":"reference","claim_evidence_ref":%s}`, nonV2RefJSON),
		}).Error; err != nil {
			t.Fatal(err)
		}
		fake.nonV2Body = string(nonV2Canon)
		fake.nonV2Meta = rxBot.ExecutionTargetContentMetadataV2{
			MediaType: "application/json", FileName: "claim-evidence.json",
			HasContentLength: true, ContentLength: nonV2Ref.SizeBytes,
			ClaimEvidenceSHA256: nonV2Ref.ContentSHA256, ClaimEvidenceViewID: nonV2Ref.ViewID,
		}
		nonV2Resolved, err := svc.ResolveClaimEvidence(ctx, "alice", nonV2Ref)
		if err != nil || nonV2Resolved.ClaimCount != 2 || nonV2Resolved.RowCount != 2 {
			t.Fatalf("non-V2 ResolveClaimEvidence failed: bundle=%#v err=%v", nonV2Resolved, err)
		}
	})
}

func TestClaimEvidenceReviewFixRegressions(t *testing.T) {
	t.Run("finding1_non_v2_resolve_requires_server_owner_binding", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		ctx := context.Background()
		gdb := model.DB(ctx)
		rawDelivery := readVendoredC3Fixture(t, "delivery_inline_non_v2.json")
		env, err := citation.DecodeDeliveryEnvelope(rawDelivery)
		if err != nil {
			t.Fatal(err)
		}
		nonV2Canon, err := citation.CanonicalC3(*env.Bundle)
		if err != nil {
			t.Fatal(err)
		}
		nonV2Ref, _, _ := buildCanonicalEvidenceRef(t, "art-nonv2-acl", env.TransportMetadata.ViewID, *env.Bundle)
		nonV2RefJSON, err := citation.CanonicalC3(nonV2Ref)
		if err != nil {
			t.Fatal(err)
		}
		// Only alice owns the row binding art-nonv2-acl.
		if err := gdb.Create(&model.QuestionAgentLog{
			Id: 902, DialogueId: "dlg-nonv2-acl", FId: 0, UserName: "alice",
			ToolName: "KnowledgeAgent", Status: statusSucceeded, TaskId: "task-nonv2-acl",
			Answer: fmt.Sprintf(`{"content":"ok","doc_list":[],"delivery_state":"reference","claim_evidence_ref":%s}`, nonV2RefJSON),
		}).Error; err != nil {
			t.Fatal(err)
		}
		fake := &fakeClaimEvidenceRuntimeV2{
			fakeExecutionRuntimeV2: &fakeExecutionRuntimeV2{},
			nonV2Body:              string(nonV2Canon),
			nonV2Meta: rxBot.ExecutionTargetContentMetadataV2{
				MediaType: "application/json", FileName: "claim-evidence.json",
				HasContentLength: true, ContentLength: nonV2Ref.SizeBytes,
				ClaimEvidenceSHA256: nonV2Ref.ContentSHA256, ClaimEvidenceViewID: nonV2Ref.ViewID,
			},
		}
		svc := &Service{runtimeClient: fake}

		// Cross-account caller mallory must be denied BEFORE calling Bot.
		if _, err := svc.ResolveClaimEvidence(ctx, "mallory", nonV2Ref); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("cross-account non-V2 err=%v, want ErrExecutionRunOwnership", err)
		}
		if len(fake.nonV2IDs) != 0 {
			t.Fatalf("cross-account non-V2 called Bot: %v", fake.nonV2IDs)
		}
		// Unbound artifact id must also fail closed even for alice.
		unboundRef := nonV2Ref
		unboundRef.ID = "art-nonv2-unbound"
		if _, err := svc.ResolveClaimEvidence(ctx, "alice", unboundRef); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("unbound non-V2 err=%v, want ErrExecutionRunOwnership", err)
		}
		if len(fake.nonV2IDs) != 0 {
			t.Fatalf("unbound non-V2 called Bot: %v", fake.nonV2IDs)
		}
		// Bound owner alice succeeds.
		if got, err := svc.ResolveClaimEvidence(ctx, "alice", nonV2Ref); err != nil || got.ClaimCount != 2 {
			t.Fatalf("owner non-V2 ResolveClaimEvidence err=%v got=%#v", err, got)
		}
	})

	t.Run("finding2_and_3_sibling_c3_v2_and_raw_html_bytes_preserved", func(t *testing.T) {
		rawS5 := readVendoredC3Fixture(t, "s5_contradict_and_unsupported_bundle.json")
		bundle, err := citation.DecodeEvidenceBundle(rawS5)
		if err != nil {
			t.Fatal(err)
		}
		// Inject HTML chars (<, >, &) and related_only into a sibling C3 v2 payload.
		specialClaim := bundle.ClaimInventory[0]
		specialClaim.Text = "OsSYN1 yields p < 0.05 & biomass > 10%."
		specialOcc := specialClaim.Occurrences[0]
		specialOcc.OriginalCitations = []citation.C3OriginalCitationCheck{}
		specialClaim.Occurrences = []citation.C3ClaimOccurrence{specialOcc}
		supRow := bundle.ClaimEvidence[0]
		supRow.Text = specialClaim.Text
		snip := "Effect was p < 0.05 & gain > 10%."
		supRow.Snippet = &snip
		conRow := bundle.ClaimEvidence[1]
		conRow.Text = specialClaim.Text
		relClaim := bundle.ClaimInventory[1]
		relClaim.CheckStatus = "complete"
		relRow := bundle.ClaimEvidence[2]
		relRow.Relation = citation.C3RelationRelatedOnly
		unsupClaim := bundle.ClaimInventory[2]
		unsupRow := bundle.ClaimEvidence[3]

		invBytes, _ := json.Marshal([]citation.C3ClaimInventoryItem{specialClaim, relClaim, unsupClaim})
		evBytes, _ := json.Marshal([]citation.C3ClaimEvidenceRow{supRow, conRow, relRow, unsupRow})
		// Replace escaped HTML from json.Marshal to test verbatim preservation of raw <, >, &.
		invRaw := bytes.ReplaceAll(bytes.ReplaceAll(bytes.ReplaceAll(invBytes, []byte(`\u003c`), []byte("<")), []byte(`\u003e`), []byte(">")), []byte(`\u0026`), []byte("&"))
		evRaw := bytes.ReplaceAll(bytes.ReplaceAll(bytes.ReplaceAll(evBytes, []byte(`\u003c`), []byte("<")), []byte(`\u003e`), []byte(">")), []byte(`\u0026`), []byte("&"))
		ver2 := int64(2)
		shaped, err := rxBot.ShapeAnswer("review", "Sibling answer.", &rxBot.Formatted{
			References:                 json.RawMessage(`[{"title":"Study A","di":"10.1000/a"}]`),
			ClaimEvidenceSchemaVersion: &ver2,
			ClaimEvidenceInventory:     invRaw,
			ClaimEvidence:              evRaw,
		})
		if err != nil {
			t.Fatalf("ShapeAnswer sibling C3 v2 failed: %v", err)
		}
		if strings.Contains(shaped, `\u003c`) || strings.Contains(shaped, `\u003e`) || strings.Contains(shaped, `\u0026`) {
			t.Fatalf("ShapeAnswer HTML-escaped C3 v2 bytes: %s", shaped)
		}
		if !strings.Contains(shaped, "p < 0.05 & biomass > 10%") {
			t.Fatalf("ShapeAnswer altered C3 v2 text bytes: %s", shaped)
		}

		// agent_task.go normalization must NOT downgrade sibling C3 v2 rows to legacy v1 "unlocated".
		svc := NewService()
		renorm, err := svc.normalizeAndRedactCitationAnswerForTool(context.Background(), "alice", "ReviewAgent", shaped)
		if err != nil {
			t.Fatalf("normalizeAndRedactCitationAnswerForTool downgraded/failed sibling C3 v2: %v", err)
		}
		for _, want := range []string{`"relation":"supports"`, `"relation":"contradicts"`, `"relation":"related_only"`, `"relation":"unsupported"`, `"Effect was p < 0.05 & gain > 10%."`} {
			if !strings.Contains(renorm, want) {
				t.Fatalf("normalizeAndRedactCitationAnswerForTool lost %s: %s", want, renorm)
			}
		}
		if strings.Contains(renorm, `"unlocated"`) || strings.Contains(renorm, `\u003c`) {
			t.Fatalf("normalizeAndRedactCitationAnswerForTool mutated sibling C3 v2: %s", renorm)
		}

		// applyBotProjectionToHistoryRowWithFormatted must preserve sibling C3 v2 fields.
		row := &model.QuestionAgentLog{UserName: "alice", BotRunId: "run-sib", ToolName: "ReviewAgent", Status: statusSucceeded}
		proj := BotRunProjection{RunID: "run-sib", Agent: "review", Status: statusSucceeded, FinalReport: "Sibling answer."}
		ok, err := applyBotProjectionToHistoryRowWithFormatted(row, proj, &rxBot.Formatted{
			References:                 json.RawMessage(`[{"title":"Study A","di":"10.1000/a"}]`),
			ClaimEvidenceSchemaVersion: &ver2,
			ClaimEvidenceInventory:     invRaw,
			ClaimEvidence:              evRaw,
		})
		if err != nil || !ok {
			t.Fatalf("applyBotProjectionToHistoryRowWithFormatted failed: ok=%v err=%v", ok, err)
		}
		if !strings.Contains(row.Answer, `"relation":"contradicts"`) || !strings.Contains(row.Answer, `"relation":"related_only"`) || !strings.Contains(row.Answer, `"relation":"unsupported"`) || strings.Contains(row.Answer, `"unlocated"`) {
			t.Fatalf("applyBotProjectionToHistoryRowWithFormatted downgraded sibling C3 v2: %s", row.Answer)
		}

		// NormalizeClaimEvidenceFrame must validate sibling C3 v2 without downgrading or rejecting valid payloads.
		sibFrame := []byte(fmt.Sprintf("event: Custom\ndata: {\"type\":\"Custom\",\"name\":\"phyto.claim_evidence\",\"value\":{\"schema_version\":2,\"claim_inventory\":%s,\"claim_evidence\":%s}}\n\n", invRaw, evRaw))
		outFrame, err := rxBot.NormalizeClaimEvidenceFrame(sibFrame)
		if err != nil || !bytes.Equal(outFrame, sibFrame) {
			t.Fatalf("NormalizeClaimEvidenceFrame mutated or failed sibling C3 v2: err=%v out=%s", err, outFrame)
		}
		// Whitespace + HTML chars in inline delivery envelope must stay byte-identical.
		origPretty := readVendoredC3Fixture(t, "delivery_inline_non_v2.json")
		envObj, err := citation.DecodeDeliveryEnvelope(origPretty)
		if err != nil {
			t.Fatalf("DecodeDeliveryEnvelope original fixture failed: %v", err)
		}
		htmlSnippet := "OsSYN1 p < 0.05 & gain > 10%."
		envObj.Bundle.ClaimEvidence[0].Snippet = &htmlSnippet
		canonBody, err := citation.CanonicalC3(*envObj.Bundle)
		if err != nil {
			t.Fatal(err)
		}
		rawPrettyHTML := bytes.Replace(origPretty, []byte("OsSYN1 increased internode elongation."), []byte(htmlSnippet), 1)
		rawPrettyHTML = bytes.Replace(rawPrettyHTML, []byte(`"size_bytes": 2971`), []byte(fmt.Sprintf(`"size_bytes": %d`, len(canonBody))), 1)
		rawPrettyHTML = bytes.Replace(rawPrettyHTML, []byte(`"content_sha256": "0b2a52ffc2cc374e3c0e8178b2ffe87410309345a392d0ea23e4f527e3fc65a1"`), []byte(fmt.Sprintf(`"content_sha256": "%x"`, sha256.Sum256(canonBody))), 1)
		shapedPretty, err := rxBot.ShapeAnswer("knowledge", "HTML answer.", &rxBot.Formatted{
			References:    json.RawMessage(`[]`),
			ClaimEvidence: rawPrettyHTML,
		})
		if err != nil {
			t.Fatalf("ShapeAnswer pretty HTML C3 v2 failed: %v", err)
		}
		if !strings.Contains(shapedPretty, string(bytes.TrimSpace(rawPrettyHTML))) {
			t.Fatalf("ShapeAnswer compacted or HTML-escaped raw C3 v2 envelope bytes:\n%s", shapedPretty)
		}
	})

	t.Run("finding4_duplicate_keys_and_float_ref_rejected_on_sse_and_polling", func(t *testing.T) {
		rawRef := readVendoredC3Fixture(t, "evidence_ref_v2.json")
		var refMap map[string]any
		if err := json.Unmarshal(rawRef, &refMap); err != nil {
			t.Fatal(err)
		}
		answerID := refMap["answer_identity"].(map[string]any)
		execID := answerID["execution_id"].(string)
		msgID := answerID["message_id"].(string)
		digest := answerID["answer_sha256"].(string)
		answer := "OsSYN1 boosts stem length [1]. OsSYN1 inhibits root growth. OsSYN1 binds OsSYN9 directly. OsSYN1 doubles yield [2]. OsSYN1 maps to locus LOC1. Background note on rice."
		payload := messageContentPayload(msgID, answer, 1, 0, int64(len([]rune(answer))), 0, 1, digest)
		payload["claim_evidence_state"] = "reference"
		payload["claim_evidence_ref"] = refMap
		validEvent, _ := json.Marshal(map[string]any{
			"schema_version": 2, "event_id": "evt-dup-1", "execution_id": execID,
			"seq": 1, "type": "message.completed", "status": "succeeded",
			"occurred_at": "2026-12-21T00:00:00Z", "source": "message",
			"span_id": "root", "attempt": 1,
			"summary":        map[string]any{"key": "message.completed", "text": "Done"},
			"public_payload": payload,
		})
		// Duplicate top-level public_payload key on SSE must be rejected.
		dupTop := bytes.Replace(validEvent, []byte(`"public_payload":{`), []byte(`"public_payload":{},"public_payload":{`), 1)
		dupFrame := append([]byte("event: execution_event\ndata: "), append(dupTop, '\n', '\n')...)
		if _, err := rxBot.NormalizeExecutionEventFrameV2(dupFrame, execID); err == nil {
			t.Fatal("NormalizeExecutionEventFrameV2 accepted duplicate public_payload key")
		}
		// Duplicate claim_evidence_ref key inside public_payload must be rejected.
		dupRef := bytes.Replace(validEvent, []byte(`"claim_evidence_ref":{`), []byte(`"claim_evidence_ref":null,"claim_evidence_ref":{`), 1)
		dupRefFrame := append([]byte("event: execution_event\ndata: "), append(dupRef, '\n', '\n')...)
		if _, err := rxBot.NormalizeExecutionEventFrameV2(dupRefFrame, execID); err == nil {
			t.Fatal("NormalizeExecutionEventFrameV2 accepted duplicate claim_evidence_ref key")
		}

		// Polling paths (GetExecutionEventV2 & GetExecutionEventsV2) must enforce the same raw strictness.
		t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "poll-test-token")
		floatEvent := bytes.Replace(validEvent, []byte(`"size_bytes":6949`), []byte(`"size_bytes":6949.0`), 1)
		for _, tc := range []struct {
			name string
			body []byte
		}{
			{"float_size_bytes", floatEvent},
			{"dup_public_payload", dupTop},
			{"dup_claim_evidence_ref", dupRef},
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/events") {
					_, _ = w.Write([]byte(fmt.Sprintf(`{"schema_version":2,"execution_id":%q,"items":[%s],"next_after_seq":1,"has_more":false,"gaps":[]}`, execID, tc.body)))
					return
				}
				_, _ = w.Write(tc.body)
			}))
			prevCfg := rxBot.BotConfig
			rxBot.BotConfig = &rxBot.Config{BaseURL: srv.URL, ProxyEnabled: true, TimeoutSeconds: 5}
			client := rxBot.NewClient()
			_, _, pageErr := client.GetExecutionEventsV2(context.Background(), "alice", execID, 0, 50)
			_, _, detailErr := client.GetExecutionEventV2(context.Background(), "alice", execID, "evt-dup-1")
			rxBot.BotConfig = prevCfg
			srv.Close()
			if pageErr == nil {
				t.Fatalf("GetExecutionEventsV2 accepted %s", tc.name)
			}
			if detailErr == nil {
				t.Fatalf("GetExecutionEventV2 accepted %s", tc.name)
			}
		}
	})

	t.Run("finding5_strict_sibling_and_ref_unavailable_validation", func(t *testing.T) {
		badVer := int64(1)
		rawRef := readVendoredC3Fixture(t, "evidence_ref_v2.json")
		if _, err := rxBot.ShapeAnswer("knowledge", "a", &rxBot.Formatted{
			ClaimEvidenceSchemaVersion: &badVer,
			ClaimEvidenceDeliveryState: "reference",
			ClaimEvidenceRef:           rawRef,
		}); err == nil {
			t.Fatal("ShapeAnswer accepted schema_version=1 on reference")
		}
		blank := "   "
		if _, err := rxBot.ShapeAnswer("knowledge", "a", &rxBot.Formatted{
			ClaimEvidenceDeliveryState: "unavailable",
			ClaimEvidenceUnavailable:   &blank,
		}); err == nil {
			t.Fatal("ShapeAnswer accepted blank unavailable_reason")
		}
		ver2 := int64(2)
		if _, err := rxBot.ShapeAnswer("knowledge", "a", &rxBot.Formatted{
			ClaimEvidenceSchemaVersion: &ver2,
			ClaimEvidenceInventory:     json.RawMessage(`[{"bad":"item"}]`),
			ClaimEvidence:              json.RawMessage(`[]`),
		}); err == nil {
			t.Fatal("ShapeAnswer accepted invalid claim_inventory element")
		}
		if _, err := rxBot.ShapeAnswer("knowledge", "a", &rxBot.Formatted{
			ClaimEvidenceSchemaVersion: &ver2,
			ClaimEvidenceInventory:     json.RawMessage(`[]`),
			ClaimEvidence:              json.RawMessage(`[]`),
			ClaimEvidenceTransportMeta: json.RawMessage(`{"rogue":true}`),
		}); err == nil {
			t.Fatal("ShapeAnswer accepted arbitrary transport_metadata")
		}
	})

	t.Run("finding7_strict_record_decode_and_history_binding", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		ctx := context.Background()
		gdb := model.DB(ctx)
		rawRef := readVendoredC3Fixture(t, "evidence_ref_v2.json")
		ref, err := citation.DecodeEvidenceRef(rawRef)
		if err != nil {
			t.Fatal(err)
		}
		validRec := C3MessageClaimEvidenceRecord{
			SchemaVersion: 2, OutputRevision: 1, AnswerSHA256: ref.AnswerIdentity.AnswerSHA256,
			DeliveryState: citation.C3DeliveryReference, ClaimEvidenceRef: &ref,
		}
		validBytes, _ := json.Marshal(validRec)
		// Trailing token and duplicate key must fail DecodeC3MessageClaimEvidenceRecord.
		if _, err := DecodeC3MessageClaimEvidenceRecord(append(append([]byte(nil), validBytes...), []byte(" {}")...)); err == nil {
			t.Fatal("DecodeC3MessageClaimEvidenceRecord accepted trailing token")
		}
		dupBytes := bytes.Replace(validBytes, []byte(`"output_revision":1`), []byte(`"output_revision":1,"output_revision":1`), 1)
		if _, err := DecodeC3MessageClaimEvidenceRecord(dupBytes); err == nil {
			t.Fatal("DecodeC3MessageClaimEvidenceRecord accepted duplicate key")
		}
		floatRecBytes := bytes.Replace(validBytes, []byte(`"output_revision":1`), []byte(`"output_revision":1.0`), 1)
		if _, err := DecodeC3MessageClaimEvidenceRecord(floatRecBytes); err == nil {
			t.Fatal("DecodeC3MessageClaimEvidenceRecord accepted float output_revision")
		}

		// History must reject mismatched AnswerSHA256/ExecutionID/MessageID in ClaimEvidenceJSON.
		now := time.Now().UTC()
		if err := gdb.Create(&model.ConversationMessageV2{
			MessageID: "msg-mismatch", UserName: "alice", DialogueID: "dlg-bind-bad", MessageIndex: 1,
			ExecutionID: "exec-other", SourceMessageID: "msg-mismatch", MessageType: "assistant", Role: "assistant",
			Visibility: "user", ContentRevision: 1, ContentOffset: 4, ContentLength: 4, Content: "text",
			ContentSHA256: strings.Repeat("0", 64), ClaimEvidenceJSON: string(validBytes),
			Status: "succeeded", OccurredAt: now, CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := NewService().ConversationHistoryV2(ctx, "alice", "dlg-bind-bad"); err == nil {
			t.Fatal("ConversationHistoryV2 accepted C3 record bound to wrong execution/message/sha256")
		}

		// Events for hidden/internal/deleted messages must never leak into history.ClaimEvidenceV2.
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: ref.AnswerIdentity.ExecutionID, RequestFingerprint: strings.Repeat("e", 64),
			FingerprintVersion: 2, DialogueID: stringPtr("dlg-hidden-msg"), Status: "succeeded",
			TrackingHealth: "healthy", CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.ConversationMessageV2{
			MessageID: ref.AnswerIdentity.MessageID, UserName: "alice", DialogueID: "dlg-hidden-msg", MessageIndex: 1,
			ExecutionID: ref.AnswerIdentity.ExecutionID, SourceMessageID: ref.AnswerIdentity.MessageID,
			MessageType: "assistant", Role: "assistant", Visibility: "internal",
			ContentRevision: 1, ContentOffset: 4, ContentLength: 4, Content: "text",
			ContentSHA256: ref.AnswerIdentity.AnswerSHA256, Status: "succeeded",
			OccurredAt: now, CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		var refMap map[string]any
		_ = json.Unmarshal(rawRef, &refMap)
		ans := "OsSYN1 boosts stem length [1]. OsSYN1 inhibits root growth. OsSYN1 binds OsSYN9 directly. OsSYN1 doubles yield [2]. OsSYN1 maps to locus LOC1. Background note on rice."
		hiddenPayload := messageContentPayload(ref.AnswerIdentity.MessageID, ans, 1, 0, int64(len([]rune(ans))), 0, 1, ref.AnswerIdentity.AnswerSHA256)
		hiddenPayload["claim_evidence_state"] = "reference"
		hiddenPayload["claim_evidence_ref"] = refMap
		hiddenEventJSON, _ := json.Marshal(map[string]any{
			"schema_version": 2, "event_id": "evt-hidden-1", "execution_id": ref.AnswerIdentity.ExecutionID,
			"seq": 1, "type": "message.completed", "status": "succeeded",
			"occurred_at": now.Format(time.RFC3339Nano), "source": "message",
			"span_id": "root", "attempt": 1,
			"summary":        map[string]any{"key": "message.completed", "text": "Done"},
			"public_payload": hiddenPayload,
		})
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: ref.AnswerIdentity.ExecutionID, Seq: 1,
			EventID: "evt-hidden-1", EventType: "message.completed", EventJSON: string(hiddenEventJSON),
			OccurredAt: now, CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		hiddenHist, err := NewService().ConversationHistoryV2(ctx, "alice", "dlg-hidden-msg")
		if err != nil {
			t.Fatalf("ConversationHistoryV2 failed on hidden msg: %v", err)
		}
		if _, leaked := hiddenHist.ClaimEvidenceV2[ref.AnswerIdentity.MessageID]; leaked {
			t.Fatalf("ConversationHistoryV2 leaked hidden/internal message C3 state: %#v", hiddenHist.ClaimEvidenceV2)
		}
	})
}

func TestClaimEvidenceFixRound2Regressions(t *testing.T) {
	t.Run("escape_like_pattern_uses_portable_bang_escape", func(t *testing.T) {
		got := escapeLikePattern(`a!b%c_d`)
		want := `a!!b!%c!_d`
		if got != want {
			t.Fatalf("escapeLikePattern = %q, want %q", got, want)
		}
		setupExecutionRuntimeV2DB(t)
		ctx := context.Background()
		gdb := model.DB(ctx)
		rawDelivery := readVendoredC3Fixture(t, "delivery_inline_non_v2.json")
		env, err := citation.DecodeDeliveryEnvelope(rawDelivery)
		if err != nil {
			t.Fatal(err)
		}
		canon, err := citation.CanonicalC3(*env.Bundle)
		if err != nil {
			t.Fatal(err)
		}
		// Alice owns art_nonv2_1; artXnonv2X1 must NOT match via unescaped '_' wildcard.
		ownedRef, _, _ := buildCanonicalEvidenceRef(t, "art_nonv2_1", env.TransportMetadata.ViewID, *env.Bundle)
		ownedRefJSON, err := citation.CanonicalC3(ownedRef)
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentLog{
			Id: 903, DialogueId: "dlg-like-bang", FId: 0, UserName: "alice",
			ToolName: "KnowledgeAgent", Status: statusSucceeded, TaskId: "task-like-1",
			Answer: fmt.Sprintf(`{"content":"ok","doc_list":[],"delivery_state":"reference","claim_evidence_ref":%s}`, ownedRefJSON),
		}).Error; err != nil {
			t.Fatal(err)
		}
		fake := &fakeClaimEvidenceRuntimeV2{
			fakeExecutionRuntimeV2: &fakeExecutionRuntimeV2{},
			nonV2Body:              string(canon),
			nonV2Meta: rxBot.ExecutionTargetContentMetadataV2{
				MediaType: "application/json", FileName: "claim-evidence.json",
				HasContentLength: true, ContentLength: ownedRef.SizeBytes,
				ClaimEvidenceSHA256: ownedRef.ContentSHA256, ClaimEvidenceViewID: ownedRef.ViewID,
			},
		}
		svc := &Service{runtimeClient: fake}
		if gotBundle, err := svc.ResolveClaimEvidence(ctx, "alice", ownedRef); err != nil || gotBundle.ClaimCount != 2 {
			t.Fatalf("owned underscore ref ResolveClaimEvidence err=%v bundle=%#v", err, gotBundle)
		}
		// Check SQLite literal wildcard escaping with '!' directly (including '!', '%', '_').
		if err := gdb.Create(&model.QuestionAgentLog{
			Id: 904, DialogueId: "dlg-like-bang", FId: 0, UserName: "alice",
			ToolName: "KnowledgeAgent", Status: statusSucceeded, TaskId: "task-like-2",
			Answer: `marker=a!b%c_d`,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentLog{
			Id: 905, DialogueId: "dlg-like-bang", FId: 0, UserName: "alice",
			ToolName: "KnowledgeAgent", Status: statusSucceeded, TaskId: "task-like-3",
			Answer: `marker=a!bXYZcQd`,
		}).Error; err != nil {
			t.Fatal(err)
		}
		var count int64
		pat := "%" + escapeLikePattern("a!b%c_d") + "%"
		if err := gdb.WithContext(ctx).Table("question_agent_logs").
			Where("user_name = ? AND delete_at IS NULL AND answer LIKE ? ESCAPE '!'", "alice", pat).
			Count(&count).Error; err != nil {
			t.Fatalf("ESCAPE '!' query failed on SQLite: %v", err)
		}
		if count != 1 {
			t.Fatalf("ESCAPE '!' matched %d rows, want 1", count)
		}
	})

	t.Run("standalone_s6_legacy_not_collected_envelope", func(t *testing.T) {
		rawS6 := bytes.TrimSpace(readVendoredC3Fixture(t, "s6_legacy_uncollected.json"))
		frame := append([]byte("event: Custom\ndata: {\"type\":\"Custom\",\"name\":\"phyto.claim_evidence\",\"value\":"), rawS6...)
		frame = append(frame, []byte("}\n\n")...)
		out, err := rxBot.NormalizeClaimEvidenceFrame(frame)
		if err != nil || !bytes.Equal(out, frame) {
			t.Fatalf("NormalizeClaimEvidenceFrame failed on standalone S6 envelope: err=%v out=%s", err, out)
		}
		// Malformed standalone S6 (missing answer_identity) must fail via LegacyUncollectedEnvelope validation.
		badS6 := []byte(`{"status":"unverified","reason":"legacy_not_collected"}`)
		_, err = citation.ValidateC3V2EnvelopeObject(badS6)
		if err == nil || !strings.Contains(err.Error(), "answer_identity") {
			t.Fatalf("ValidateC3V2EnvelopeObject malformed S6 err=%v, want answer_identity error", err)
		}
	})

	t.Run("malformed_sibling_json_fails_closed_even_without_visible_report", func(t *testing.T) {
		ver2 := int64(2)
		malformed := &rxBot.Formatted{
			ClaimEvidenceSchemaVersion: &ver2,
			ClaimEvidenceInventory:     json.RawMessage(`{bad`),
			ClaimEvidence:              json.RawMessage(`[]`),
		}
		if isV2, err := rxBot.ValidateFormattedClaimEvidence(malformed); err == nil || !isV2 {
			t.Fatalf("ValidateFormattedClaimEvidence malformed sibling got isV2=%v err=%v, want true + error", isV2, err)
		}
		malformedRef := &rxBot.Formatted{
			ClaimEvidenceDeliveryState: "reference",
			ClaimEvidenceRef:           json.RawMessage(`{not-json`),
		}
		if isV2, err := rxBot.ValidateFormattedClaimEvidence(malformedRef); err == nil || !isV2 {
			t.Fatalf("ValidateFormattedClaimEvidence malformed ref got isV2=%v err=%v, want true + error", isV2, err)
		}
		row := &model.QuestionAgentLog{UserName: "alice", BotRunId: "run-bad-sib", ToolName: "ReviewAgent", Status: statusSucceeded}
		proj := BotRunProjection{RunID: "run-bad-sib", Agent: "review", Status: statusSucceeded, FinalReport: ""}
		if ok, err := applyBotProjectionToHistoryRowWithFormatted(row, proj, malformed); err == nil || ok {
			t.Fatalf("applyBotProjectionToHistoryRowWithFormatted accepted malformed sibling JSON with empty report: ok=%v err=%v", ok, err)
		}
	})

	t.Run("unicode_escaped_claim_evidence_ref_key_rejected_on_sse_and_polling", func(t *testing.T) {
		rawRef := readVendoredC3Fixture(t, "evidence_ref_v2.json")
		var refMap map[string]any
		if err := json.Unmarshal(rawRef, &refMap); err != nil {
			t.Fatal(err)
		}
		answerID := refMap["answer_identity"].(map[string]any)
		execID := answerID["execution_id"].(string)
		msgID := answerID["message_id"].(string)
		digest := answerID["answer_sha256"].(string)
		answer := "OsSYN1 boosts stem length [1]. OsSYN1 inhibits root growth. OsSYN1 binds OsSYN9 directly. OsSYN1 doubles yield [2]. OsSYN1 maps to locus LOC1. Background note on rice."
		payload := messageContentPayload(msgID, answer, 1, 0, int64(len([]rune(answer))), 0, 1, digest)
		payload["claim_evidence_state"] = "reference"
		payload["claim_evidence_ref"] = refMap
		validEvent, _ := json.Marshal(map[string]any{
			"schema_version": 2, "event_id": "evt-uesc-1", "execution_id": execID,
			"seq": 1, "type": "message.completed", "status": "succeeded",
			"occurred_at": "2026-12-21T00:00:00Z", "source": "message",
			"span_id": "root", "attempt": 1,
			"summary":        map[string]any{"key": "message.completed", "text": "Done"},
			"public_payload": payload,
		})
		// Escape 'c' in claim_evidence_ref and 'c' in claim_evidence_state, plus float size_bytes 6949.0.
		escapedFloat := bytes.Replace(validEvent, []byte(`"claim_evidence_ref"`), []byte(`"\u0063laim_evidence_ref"`), 1)
		escapedFloat = bytes.Replace(escapedFloat, []byte(`"claim_evidence_state"`), []byte(`"\u0063laim_evidence_state"`), 1)
		escapedFloat = bytes.Replace(escapedFloat, []byte(`"size_bytes":6949`), []byte(`"size_bytes":6949.0`), 1)
		// Also test unicode-escaped duplicate key without any literal key name.
		escapedDupOnly := bytes.Replace(validEvent, []byte(`"claim_evidence_ref":{`), []byte(`"\u0063laim_evidence_ref":null,"\u0063laim_evidence_ref":{`), 1)
		escapedDupOnly = bytes.Replace(escapedDupOnly, []byte(`"claim_evidence_state"`), []byte(`"\u0063laim_evidence_state"`), 1)
		sseFloatFrame := append([]byte("event: execution_event\ndata: "), append(escapedFloat, '\n', '\n')...)
		if _, err := rxBot.NormalizeExecutionEventFrameV2(sseFloatFrame, execID); err == nil {
			t.Fatal("NormalizeExecutionEventFrameV2 accepted unicode-escaped claim_evidence_ref with float size_bytes")
		}
		sseDupFrame := append([]byte("event: execution_event\ndata: "), append(escapedDupOnly, '\n', '\n')...)
		if _, err := rxBot.NormalizeExecutionEventFrameV2(sseDupFrame, execID); err == nil {
			t.Fatal("NormalizeExecutionEventFrameV2 accepted unicode-escaped duplicate claim_evidence_ref")
		}
		t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "poll-test-token")
		for _, tc := range []struct {
			name string
			body []byte
		}{
			{"unicode_escaped_float", escapedFloat},
			{"unicode_escaped_dup", escapedDupOnly},
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/events") {
					_, _ = w.Write([]byte(fmt.Sprintf(`{"schema_version":2,"execution_id":%q,"items":[%s],"next_after_seq":1,"has_more":false,"gaps":[]}`, execID, tc.body)))
					return
				}
				_, _ = w.Write(tc.body)
			}))
			prevCfg := rxBot.BotConfig
			rxBot.BotConfig = &rxBot.Config{BaseURL: srv.URL, ProxyEnabled: true, TimeoutSeconds: 5}
			client := rxBot.NewClient()
			_, _, pageErr := client.GetExecutionEventsV2(context.Background(), "alice", execID, 0, 50)
			_, _, detailErr := client.GetExecutionEventV2(context.Background(), "alice", execID, "evt-uesc-1")
			rxBot.BotConfig = prevCfg
			srv.Close()
			if pageErr == nil {
				t.Fatalf("GetExecutionEventsV2 accepted %s", tc.name)
			}
			if detailErr == nil {
				t.Fatalf("GetExecutionEventV2 accepted %s", tc.name)
			}
		}
	})
}
