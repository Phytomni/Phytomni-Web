package api_service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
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
