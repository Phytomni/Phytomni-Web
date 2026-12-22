package api_service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
	"phytomni-server/utils"
)

func setupReliabilityLedgerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	setupExecutionRuntimeV2DB(t)
	gdb := model.Default()
	for _, stmt := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT, code TEXT, chat_limit INTEGER DEFAULT 10, delete_at DATETIME NULL)`,
		`CREATE TABLE tool_names (id INTEGER PRIMARY KEY, tool_name TEXT NOT NULL)`,
		`CREATE TABLE user_tool_names (id INTEGER PRIMARY KEY AUTOINCREMENT, code TEXT NOT NULL, tool_id TEXT NOT NULL)`,
	} {
		if err := gdb.Exec(stmt).Error; err != nil {
			t.Fatalf("create test table (%s): %v", stmt, err)
		}
	}
	if err := gdb.Exec(`INSERT INTO users (email, code, chat_limit) VALUES ('admin@example.com', 'admin', 100), ('alice@example.com', 'user', 100), ('bob@example.com', 'user', 100)`).Error; err != nil {
		t.Fatalf("seed users: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO tool_names (id, tool_name) VALUES (1, 'ChatAgent'), (2, 'DataAgent'), (3, 'KnowledgeAgent'), (4, 'ReviewAgent')`).Error; err != nil {
		t.Fatalf("seed tool_names: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO user_tool_names (code, tool_id) VALUES ('user', '1'), ('user', '2'), ('user', '3'), ('admin', '1'), ('admin', '2'), ('admin', '3'), ('admin', '4')`).Error; err != nil {
		t.Fatalf("seed user_tool_names: %v", err)
	}
	return gdb
}

type ledgerRuntimeClientFake struct {
	fakeExecutionRuntimeV2
	admitMeta    rxBot.ResponseMeta
	pageMeta     rxBot.ResponseMeta
	snapshotMeta rxBot.ResponseMeta
	actionMeta   rxBot.ResponseMeta
	cancelMeta   rxBot.ResponseMeta
	actionResp   *rxBot.ExecutionOperationResponseV2
	cancelResp   *rxBot.ExecutionOperationResponseV2
}

func (f *ledgerRuntimeClientFake) AdmitExecutionV2(ctx context.Context, req rxBot.ExecutionAdmissionRequestV2) (*rxBot.ExecutionAdmissionResponseV2, rxBot.ResponseMeta, error) {
	f.admitRequests = append(f.admitRequests, req)
	return f.admission, f.admitMeta, f.admitErr
}

func (f *ledgerRuntimeClientFake) GetExecutionSnapshotV2(context.Context, string, string) (*rxBot.ExecutionProjectionV2, rxBot.ResponseMeta, error) {
	return f.snapshot, f.snapshotMeta, f.pageErr
}

func (f *ledgerRuntimeClientFake) GetExecutionEventsV2(context.Context, string, string, int64, int) (*rxBot.ExecutionEventPageV2, rxBot.ResponseMeta, error) {
	return f.page, f.pageMeta, f.pageErr
}

func (f *ledgerRuntimeClientFake) PostExecutionActionV2(context.Context, string, string, rxBot.ExecutionActionRequestV2) (*rxBot.ExecutionOperationResponseV2, rxBot.ResponseMeta, error) {
	return f.actionResp, f.actionMeta, nil
}

func (f *ledgerRuntimeClientFake) CancelExecutionV2(context.Context, string, string, rxBot.ExecutionCancelRequestV2) (*rxBot.ExecutionOperationResponseV2, rxBot.ResponseMeta, error) {
	return f.cancelResp, f.cancelMeta, nil
}

type ledgerStreamEventClientFake struct {
	fakeExecutionEventClient
	streamData string
	streamErr  error
}

func (f *ledgerStreamEventClientFake) OpenExecutionEventStream(context.Context, string, int64) (io.ReadCloser, rxBot.ResponseMeta, error) {
	if f.streamErr != nil {
		return nil, rxBot.ResponseMeta{}, f.streamErr
	}
	return io.NopCloser(strings.NewReader(f.streamData)), rxBot.ResponseMeta{StatusCode: http.StatusOK, BotRequestID: "bot-stream-req-1"}, nil
}

type errAfterFirstReadCloser struct {
	sent bool
}

func (e *errAfterFirstReadCloser) Read(p []byte) (int, error) {
	if !e.sent {
		e.sent = true
		chunk := []byte("data: {\"type\":\"TextMessageContent\",\"delta\":\"partial\"}\n\n")
		copy(p, chunk)
		return len(chunk), nil
	}
	return 0, errors.New("stream reset")
}

func (e *errAfterFirstReadCloser) Close() error { return nil }

type ledgerInterruptedStreamClientFake struct {
	fakeExecutionEventClient
}

func (f *ledgerInterruptedStreamClientFake) OpenExecutionEventStream(context.Context, string, int64) (io.ReadCloser, rxBot.ResponseMeta, error) {
	return &errAfterFirstReadCloser{}, rxBot.ResponseMeta{StatusCode: http.StatusOK}, nil
}

func TestSubmissionSurvivesMissingBotID(t *testing.T) {
	gdb := setupReliabilityLedgerTestDB(t)
	previousBotConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = previousBotConfig })

	fake := &ledgerRuntimeClientFake{
		fakeExecutionRuntimeV2: fakeExecutionRuntimeV2{
			admitErr: errors.New("bot unreachable before ack"),
			pageErr:  &rxBot.APIError{Status: http.StatusNotFound, Code: "execution_not_found"},
		},
	}
	service := &Service{
		catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()},
		runtimeClient: fake,
	}

	ctx := utils.WithRequestID(context.Background(), "web-req-missing-bot-1")
	out, err := service.Query(ctx, "alice@example.com", QueryInput{
		Query:        "Explain Os01g01010",
		Mode:         "instant",
		Tool:         "",
		ClientTurnID: "turn-missing-bot-id",
		Surface:      QuerySurfaceChat,
	})
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if out.ExecutionID != "turn-missing-bot-id" {
		t.Fatalf("execution_id=%q", out.ExecutionID)
	}

	// Verify ledger row persisted BEFORE any Bot HTTP call with bot_run_id == "".
	subID := SubmissionIDForExecution("alice@example.com", "turn-missing-bot-id")
	var row model.ReliabilityLedgerRecord
	if err := gdb.Where("submission_id = ?", subID).Take(&row).Error; err != nil {
		t.Fatalf("ledger row missing after admission: %v", err)
	}
	if row.WebRequestID != "web-req-missing-bot-1" || row.BotRunID != "" || !row.Accepted || row.RejectedAtEntry {
		t.Fatalf("unexpected pre-Bot ledger row: %+v", row)
	}
	if row.ComputeOutcome != ReliabilityComputeQueued || row.DeliveryOutcome != ReliabilityDeliveryPending || row.AttemptIndex != 1 {
		t.Fatalf("unexpected initial outcome: %+v", row)
	}

	// Exhaust dispatch retries into reconcile without receiving bot_run_id.
	if err := gdb.Model(&model.QuestionAgentExecutionOutbox{}).
		Where("execution_id = ?", "turn-missing-bot-id").
		Updates(map[string]any{
			"attempts":        executionDispatchMaxAttempts - 1,
			"next_attempt_at": time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
		}).Error; err != nil {
		t.Fatal(err)
	}
	stats, err := service.DispatchExecutionOutboxOnce(context.Background(), "worker-1")
	if err != nil || stats.Reconciled != 1 {
		t.Fatalf("dispatch stats=%+v err=%v", stats, err)
	}
	// Trigger projection reconcile against Bot 404 (no Bot run exists).
	_, _ = service.ProjectExecutionsOnce(context.Background())

	export, err := service.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{})
	if err != nil {
		t.Fatalf("GetReliabilityLedger: %v", err)
	}
	if len(export.Records) != 1 {
		t.Fatalf("records=%d, want 1", len(export.Records))
	}
	got := export.Records[0]
	if got.SubmissionID != subID || got.BotRunID != "" || got.ComputeOutcome != ReliabilityComputeUnmatched {
		t.Fatalf("survived missing bot_run_id record=%+v", got)
	}
	if export.Summary.TotalInitiated != 1 || export.Summary.Accepted != 1 || export.Summary.EntryRejected != 0 || export.Summary.UnmatchedBotRun != 1 {
		t.Fatalf("summary=%+v", export.Summary)
	}
}

func TestReliabilityLedgerMAN01FiveTaskScenario(t *testing.T) {
	gdb := setupReliabilityLedgerTestDB(t)
	service := NewService()
	now := time.Now().UTC()

	// 5 accepted tasks: 2 succeeded, 1 failed, 1 unknown, 1 running (+ 1 unmatched accepted missing bot_run_id)
	tasks := []struct {
		execID  string
		botRun  string
		compute string
		deliver string
	}{
		{"turn-man-s1", "bot-run-1", ReliabilityComputeSucceeded, ReliabilityDeliveryReady},
		{"turn-man-s2", "bot-run-2", ReliabilityComputeSucceeded, ReliabilityDeliveryReady},
		{"turn-man-f1", "bot-run-3", ReliabilityComputeFailed, ReliabilityDeliveryFailed},
		{"turn-man-u1", "", ReliabilityComputeUnknown, ReliabilityDeliveryPending},
		{"turn-man-r1", "bot-run-5", ReliabilityComputeRunning, ReliabilityDeliveryPending},
	}
	for _, tc := range tasks {
		subID := SubmissionIDForExecution("alice@example.com", tc.execID)
		if err := gdb.Create(&model.ReliabilityLedgerRecord{
			SubmissionID:      subID,
			WebRequestID:      "web-" + tc.execID,
			BotRunID:          tc.botRun,
			ExecutionID:       tc.execID,
			Pipeline:          ReliabilityPipelineV2,
			Mode:              "expert",
			RequestedTool:     "DataAgent",
			SelectedTool:      "DataAgent",
			AttemptIndex:      1,
			Accepted:          true,
			RejectedAtEntry:   false,
			ComputeOutcome:    tc.compute,
			DeliveryOutcome:   tc.deliver,
			HumanIntervention: ReliabilityInterventionNone,
			CutoffTS:          reliabilityLedgerUTC(now),
			CreatedAt:         reliabilityLedgerUTC(now),
			UpdatedAt:         reliabilityLedgerUTC(now),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Plus 2 separate entry rejections (rate limit + invalid input).
	for _, reason := range []string{"rate_limited", "invalid_input"} {
		if err := RecordReliabilityEntryRejection(context.Background(), ReliabilityEntryRejectionInput{
			WebRequestID:      "web-reject-" + reason,
			Pipeline:          ReliabilityPipelineV1,
			Mode:              "instant",
			RequestedTool:     "ChatAgent",
			EntryRejectReason: reason,
			ErrorCode:         reason,
			OccurredAt:        now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	export, err := service.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{})
	if err != nil {
		t.Fatalf("GetReliabilityLedger: %v", err)
	}
	if export.Summary.Accepted != 5 || export.Summary.EntryRejected != 2 || export.Summary.TotalInitiated != 7 {
		t.Fatalf("summary counts mismatch: %+v", export.Summary)
	}
	if export.Summary.TotalInitiated != export.Summary.Accepted+export.Summary.EntryRejected {
		t.Fatalf("invariant violated: total_initiated=%d != accepted(%d)+entry_rejected(%d)",
			export.Summary.TotalInitiated, export.Summary.Accepted, export.Summary.EntryRejected)
	}
	if export.Summary.UnmatchedBotRun != 1 {
		t.Fatalf("unmatched_bot_run=%d, want 1", export.Summary.UnmatchedBotRun)
	}
	counts := map[string]int{}
	for _, rec := range export.Records {
		counts[rec.ComputeOutcome]++
	}
	if counts[ReliabilityComputeSucceeded] != 2 || counts[ReliabilityComputeFailed] != 1 ||
		counts[ReliabilityComputeUnknown] != 1 || counts[ReliabilityComputeRunning] != 1 ||
		counts[ReliabilityComputeEntryRejected] != 2 {
		t.Fatalf("outcome distribution mismatch: %#v", counts)
	}
}

func TestReliabilityLedgerDuplicateCallbackAndRetryNonInflation(t *testing.T) {
	gdb := setupReliabilityLedgerTestDB(t)
	previousBotConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = previousBotConfig })

	fake := &ledgerRuntimeClientFake{
		fakeExecutionRuntimeV2: fakeExecutionRuntimeV2{
			admission: &rxBot.ExecutionAdmissionResponseV2{
				SchemaVersion: 2, ExecutionID: "turn-retry-1", RunID: "run-retry-1",
				AgentSlug: "data", Status: "queued", SupervisorRevision: 1,
			},
		},
		admitMeta: rxBot.ResponseMeta{StatusCode: http.StatusAccepted, BotRequestID: "bot-req-admit-1"},
	}
	service := &Service{
		catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()},
		runtimeClient: fake,
	}

	ctx := utils.WithRequestID(context.Background(), "web-req-retry-1")
	in := QueryInput{
		Query:        "List rice genes",
		Mode:         "expert",
		Tool:         "DataAgent",
		ClientTurnID: "turn-retry-1",
		Surface:      QuerySurfaceChat,
	}
	first, err := service.Query(ctx, "alice@example.com", in)
	if err != nil {
		t.Fatalf("first Query: %v", err)
	}
	// Idempotent client retry with same ClientTurnID must NOT create a second ledger row.
	replay, err := service.Query(ctx, "alice@example.com", in)
	if err != nil || replay.Id != first.Id {
		t.Fatalf("replay Query=%+v err=%v", replay, err)
	}

	// Simulate outbox retry then success, plus duplicate Bot callbacks.
	if err := gdb.Model(&model.QuestionAgentExecutionOutbox{}).
		Where("execution_id = ?", "turn-retry-1").
		Updates(map[string]any{"attempts": 2, "next_attempt_at": time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}).Error; err != nil {
		t.Fatal(err)
	}
	stats, err := service.DispatchExecutionOutboxOnce(context.Background(), "worker-retry")
	if err != nil || stats.Acknowledged != 1 {
		t.Fatalf("dispatch stats=%+v err=%v", stats, err)
	}

	// Duplicate terminal callbacks from Bot.
	for i := 0; i < 2; i++ {
		if err := RecordReliabilityCallback(context.Background(), ReliabilityCallbackInput{
			Username:        "alice@example.com",
			ExecutionID:     "turn-retry-1",
			BotRunID:        "run-retry-1",
			BotRequestID:    fmt.Sprintf("bot-cb-%d", i+1),
			SelectedTool:    "DataAgent",
			ComputeOutcome:  ReliabilityComputeSucceeded,
			DeliveryOutcome: ReliabilityDeliveryReady,
		}); err != nil {
			t.Fatal(err)
		}
	}

	export, err := service.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(export.Records) != 1 || export.Summary.Accepted != 1 || export.Summary.TotalInitiated != 1 {
		t.Fatalf("duplicate retry/callback inflated denominator: %+v", export)
	}
	rec := export.Records[0]
	if rec.AttemptIndex < 4 {
		t.Fatalf("attempt_index=%d, want >= 4 after admission + replay + outbox retry + duplicate callback", rec.AttemptIndex)
	}
	if rec.BotRunID != "run-retry-1" || rec.BotRequestID != "bot-cb-2" || rec.ComputeOutcome != ReliabilityComputeSucceeded {
		t.Fatalf("unexpected ledger record: %+v", rec)
	}

	// RefreshId != 0 allocates a brand-new logical submission_id (after marking turn succeeded).
	if err := gdb.Model(&model.ConversationTurnV2{}).Where("id = ?", first.Id).Update("status", "succeeded").Error; err != nil {
		t.Fatal(err)
	}
	refreshOut, err := service.Query(utils.WithRequestID(context.Background(), "web-req-refresh-1"), "alice@example.com", QueryInput{
		RefreshId:    first.Id,
		Query:        "List rice genes again",
		Mode:         "expert",
		Tool:         "DataAgent",
		ClientTurnID: "turn-retry-1-refresh",
		Surface:      QuerySurfaceChat,
	})
	if err != nil {
		t.Fatalf("refresh Query: %v", err)
	}
	if refreshOut.ExecutionID == first.ExecutionID {
		t.Fatalf("refresh reused execution_id=%q", refreshOut.ExecutionID)
	}
	exportAfterRefresh, err := service.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(exportAfterRefresh.Records) != 2 || exportAfterRefresh.Summary.Accepted != 2 {
		t.Fatalf("refresh should allocate a distinct submission_id row: %+v", exportAfterRefresh)
	}
	if exportAfterRefresh.Records[0].SubmissionID == exportAfterRefresh.Records[1].SubmissionID {
		t.Fatalf("refresh collided submission_id: %+v", exportAfterRefresh.Records)
	}
}

func TestReliabilityLedgerOutcomeSeparationAndHumanIntervention(t *testing.T) {
	gdb := setupReliabilityLedgerTestDB(t)
	now := time.Now().UTC()
	execID := "turn-partial-archive-fail"
	target := v1SubmissionTarget{dialogueID: "dlg-hi", mode: "expert", operation: "append"}
	admitted, err := NewService().admitExecutionCommand(
		utils.WithRequestID(context.Background(), "web-req-hi-1"),
		"alice@example.com",
		QueryInput{Query: "design experiment", Mode: "expert", Tool: "ReviewAgent", ClientTurnID: execID, Surface: QuerySurfaceChat},
		target,
		AgentPermissionResolution{AllowedTools: []string{"ReviewAgent"}},
		false,
		"review",
	)
	if err != nil {
		t.Fatal(err)
	}
	runID := "run-hi-1"
	if err := gdb.Model(&model.QuestionAgentExecutionAdmission{}).
		Where("execution_id = ?", execID).
		Updates(map[string]any{"bot_run_id": runID, "status": "waiting_input"}).Error; err != nil {
		t.Fatal(err)
	}

	answer := "partial review body"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(answer)))
	msgID := admitted.assistantMessageID
	fake := &ledgerRuntimeClientFake{
		fakeExecutionRuntimeV2: fakeExecutionRuntimeV2{
			page: &rxBot.ExecutionEventPageV2{
				SchemaVersion: 2, ExecutionID: execID, NextAfterSeq: 1,
				Items: []rxBot.ExecutionEventV2{{
					SchemaVersion: 2, ExecutionID: execID, EventID: "evt-input-req", Seq: 1,
					Type: "input.required", Status: "waiting_input", OccurredAt: now.Format(time.RFC3339),
					Source: "agent", SpanID: "span-1", Attempt: 1,
					Summary: rxBot.ExecutionSafeSummaryV2{Key: "input.required", Text: "Need confirmation"},
				}},
			},
			snapshot: &rxBot.ExecutionProjectionV2{
				SchemaVersion: 2, ExecutionID: execID, RunID: runID, AgentSlug: "review",
				Status: "waiting_input", LatestSeq: 1, TrackingHealth: "healthy",
				InputRequired: &rxBot.ExecutionInputRequiredV2{SurfaceID: "s1", Widget: "confirm", ActionRevision: 1},
				ActiveSpanIDs: []string{}, Todos: []rxBot.ExecutionTodoItemV2{}, Results: []rxBot.ExecutionResultItemV2{},
				Targets: []rxBot.ExecutionTargetV2{}, FailedWorkUnitIDs: []string{}, Warnings: []rxBot.ExecutionWarningV2{},
			},
		},
		snapshotMeta: rxBot.ResponseMeta{StatusCode: http.StatusOK, BotRequestID: "bot-req-wait-1"},
		actionResp: &rxBot.ExecutionOperationResponseV2{
			SchemaVersion: 2, ExecutionID: execID, OperationID: "act-1", Status: "running", SupervisorRevision: 2,
		},
		actionMeta: rxBot.ResponseMeta{StatusCode: http.StatusAccepted, BotRequestID: "bot-req-act-1"},
	}
	service := &Service{runtimeClient: fake}

	if _, err := service.ProjectExecutionsOnce(context.Background()); err != nil {
		t.Fatalf("project waiting_input: %v", err)
	}
	subID := SubmissionIDForExecution("alice@example.com", execID)
	var rec model.ReliabilityLedgerRecord
	if err := gdb.Where("submission_id = ?", subID).Take(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.ComputeOutcome != ReliabilityComputeWaitingInput || rec.HumanIntervention != ReliabilityInterventionRequired || rec.BotRequestID != "bot-req-wait-1" {
		t.Fatalf("waiting_input state mismatch: %+v", rec)
	}

	if _, err := service.ExecutionActionV2(context.Background(), "alice@example.com", execID, rxBot.ExecutionActionRequestV2{
		ActionID: "act-1", ExpectedRevision: 1, SurfaceID: "s1", Widget: "confirm",
	}); err != nil {
		t.Fatalf("ExecutionActionV2: %v", err)
	}

	// Now project partial compute + failed archive warning.
	if err := gdb.Model(&model.QuestionAgentExecutionAdmission{}).
		Where("execution_id = ?", execID).
		Update("next_projection_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	fake.page = &rxBot.ExecutionEventPageV2{
		SchemaVersion: 2, ExecutionID: execID, NextAfterSeq: 2,
		Items: []rxBot.ExecutionEventV2{{
			SchemaVersion: 2, ExecutionID: execID, EventID: "evt-msg-done", Seq: 2,
			Type: "message.completed", Status: "partial", OccurredAt: now.Format(time.RFC3339),
			Source: "message", SpanID: "span-1", Attempt: 1,
			Summary:       rxBot.ExecutionSafeSummaryV2{Key: "message.completed", Text: "Partial"},
			PublicPayload: messageContentPayload(msgID, answer, 1, 0, int64(len([]rune(answer))), 0, 1, digest),
		}},
	}
	fake.snapshot = &rxBot.ExecutionProjectionV2{
		SchemaVersion: 2, ExecutionID: execID, RunID: runID, AgentSlug: "review",
		Status: "partial", LatestSeq: 2, OutputRevision: 1, OutputOffset: int64(len([]rune(answer))),
		TrackingHealth: "healthy",
		Warnings:       []rxBot.ExecutionWarningV2{{Code: "result_archive_failed"}},
		Terminal:       &rxBot.ExecutionTerminalV2{Status: "partial", EventID: "evt-msg-done", ResultRevision: 1},
		ActiveSpanIDs:  []string{}, Todos: []rxBot.ExecutionTodoItemV2{}, Results: []rxBot.ExecutionResultItemV2{},
		Targets: []rxBot.ExecutionTargetV2{}, FailedWorkUnitIDs: []string{},
	}
	fake.snapshotMeta = rxBot.ResponseMeta{StatusCode: http.StatusOK, BotRequestID: "bot-req-partial-1"}

	if _, err := service.ProjectExecutionsOnce(context.Background()); err != nil {
		t.Fatalf("project partial+archive_failed: %v", err)
	}
	if err := gdb.Where("submission_id = ?", subID).Take(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.ComputeOutcome != ReliabilityComputePartial || rec.DeliveryOutcome != ReliabilityDeliveryFailed {
		t.Fatalf("expected compute=partial delivery=failed, got compute=%q delivery=%q", rec.ComputeOutcome, rec.DeliveryOutcome)
	}
	if rec.HumanIntervention != ReliabilityInterventionResolved {
		t.Fatalf("expected human_intervention=resolved, got %q", rec.HumanIntervention)
	}
	if rec.SelectedTool != "ReviewAgent" || rec.ErrorCode != "result_archive_failed" {
		t.Fatalf("unexpected tool/error_code: %+v", rec)
	}

	// Test local ExecutionCancelV2 updates ledger to cancelled.
	cancelExecID := "turn-local-cancel"
	_, err = service.admitExecutionCommand(
		context.Background(), "alice@example.com",
		QueryInput{Query: "cancel me", Mode: "instant", Tool: "ChatAgent", ClientTurnID: cancelExecID, Surface: QuerySurfaceChat},
		v1SubmissionTarget{dialogueID: "dlg-cancel", mode: "instant", operation: "append"},
		AgentPermissionResolution{AllowedTools: []string{"ChatAgent"}},
		false, "chat",
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ExecutionCancelV2(context.Background(), "alice@example.com", cancelExecID, rxBot.ExecutionCancelRequestV2{RequestID: "cancel-1"}); err != nil {
		t.Fatalf("ExecutionCancelV2: %v", err)
	}
	var cancelRec model.ReliabilityLedgerRecord
	if err := gdb.Where("submission_id = ?", SubmissionIDForExecution("alice@example.com", cancelExecID)).Take(&cancelRec).Error; err != nil {
		t.Fatal(err)
	}
	if cancelRec.ComputeOutcome != ReliabilityComputeCancelled || cancelRec.DeliveryOutcome != ReliabilityDeliveryNotApplicable {
		t.Fatalf("cancelled record mismatch: %+v", cancelRec)
	}
}

func TestReliabilityLedgerV1BlockingStreamingAndV2Parity(t *testing.T) {
	setupReliabilityLedgerTestDB(t)
	previousBotConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = previousBotConfig })
	useConversationV1(t)

	// 1) V1 blocking Query (omitted ClientTurnID -> pipeline = "v1")
	v1Svc := &Service{catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()}}
	v1Out, err := v1Svc.Query(utils.WithRequestID(context.Background(), "web-v1-block"), "alice@example.com", QueryInput{
		Query: "V1 blocking question", Mode: "instant", Surface: QuerySurfaceChat,
	})
	if err != nil {
		t.Fatalf("V1 Query: %v", err)
	}

	// 2) V1 streaming QueryStream (clean stream -> delivery_outcome = "ready")
	v1StreamSvc := &Service{
		catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()},
		eventClient:   &ledgerStreamEventClientFake{streamData: "data: {\"type\":\"TextMessageContent\",\"delta\":\"ok\"}\n\n"},
	}
	streamOut, err := v1StreamSvc.QueryStream(
		utils.WithRequestID(context.Background(), "web-v1-stream"),
		"alice@example.com",
		QueryInput{Query: "V1 stream question", Mode: "instant", ClientTurnID: "turn-v1-stream-1", Surface: QuerySurfaceChat},
		nil,
		func([]byte) error { return nil },
	)
	if err != nil {
		t.Fatalf("V1 QueryStream clean: %v", err)
	}

	// 3) V1 streaming QueryStream interrupted mid-stream -> delivery_outcome = "degraded"
	v1InterruptedSvc := &Service{
		catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()},
		eventClient:   &ledgerInterruptedStreamClientFake{},
	}
	interruptedOut, err := v1InterruptedSvc.QueryStream(
		utils.WithRequestID(context.Background(), "web-v1-stream-broken"),
		"alice@example.com",
		QueryInput{Query: "V1 stream broken", Mode: "instant", ClientTurnID: "turn-v1-stream-2", Surface: QuerySurfaceChat},
		nil,
		func([]byte) error { return nil },
	)
	if err == nil {
		t.Fatal("expected interrupted stream error")
	}

	// 4) V2 Query + Worker dispatch capturing BotRequestID
	fakeV2 := &ledgerRuntimeClientFake{
		fakeExecutionRuntimeV2: fakeExecutionRuntimeV2{
			admission: &rxBot.ExecutionAdmissionResponseV2{
				SchemaVersion: 2, ExecutionID: "turn-v2-parity", RunID: "run-v2-parity",
				AgentSlug: "data", Status: "running", SupervisorRevision: 1,
			},
		},
		admitMeta: rxBot.ResponseMeta{StatusCode: http.StatusAccepted, BotRequestID: "bot-req-v2-parity"},
	}
	v2Svc := &Service{
		catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()},
		runtimeClient: fakeV2,
	}
	if _, err := v2Svc.Query(utils.WithRequestID(context.Background(), "web-v2-parity"), "alice@example.com", QueryInput{
		Query: "V2 question", Mode: "expert", Tool: "DataAgent", ClientTurnID: "turn-v2-parity", Surface: QuerySurfaceChat,
	}); err != nil {
		t.Fatalf("V2 Query: %v", err)
	}
	if _, err := v2Svc.DispatchExecutionOutboxOnce(context.Background(), "worker-parity"); err != nil {
		t.Fatalf("DispatchExecutionOutboxOnce: %v", err)
	}

	// Verify pipeline filters & parity across V1 and V2.
	v1Export, err := v2Svc.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{Pipeline: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v1Export.Records) != 3 || v1Export.Summary.Accepted != 3 {
		t.Fatalf("v1 export=%+v, want 3", v1Export)
	}
	byExec := map[string]model.ReliabilityLedgerRecord{}
	for _, r := range v1Export.Records {
		byExec[r.ExecutionID] = r
	}
	if byExec[v1Out.ExecutionID].Pipeline != ReliabilityPipelineV1 {
		t.Fatalf("v1 blocking missing/wrong: %+v", byExec[v1Out.ExecutionID])
	}
	if byExec[streamOut.ExecutionID].DeliveryOutcome != ReliabilityDeliveryReady {
		t.Fatalf("v1 stream clean delivery=%q, want ready", byExec[streamOut.ExecutionID].DeliveryOutcome)
	}
	if byExec[interruptedOut.ExecutionID].DeliveryOutcome != ReliabilityDeliveryDegraded {
		t.Fatalf("v1 stream interrupted delivery=%q, want degraded", byExec[interruptedOut.ExecutionID].DeliveryOutcome)
	}

	v2Export, err := v2Svc.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{Pipeline: "v2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v2Export.Records) != 1 {
		t.Fatalf("v2 export=%+v, want 1", v2Export)
	}
	if v2Export.Records[0].BotRequestID != "bot-req-v2-parity" || v2Export.Records[0].BotRunID != "run-v2-parity" {
		t.Fatalf("v2 bot correlation mismatch: %+v", v2Export.Records[0])
	}
}

func TestReliabilityLedgerAdminAuthzZeroRawPromptAndEntryRejections(t *testing.T) {
	gdb := setupReliabilityLedgerTestDB(t)
	previousBotConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = previousBotConfig })

	// Static struct guard: zero raw prompt/PII fields on ReliabilityLedgerRecord.
	recType := reflect.TypeOf(model.ReliabilityLedgerRecord{})
	for _, forbidden := range []string{"Query", "Content", "Prompt", "RawBody", "UserName", "Email", "Headers", "Cookies", "Tokens"} {
		if _, exists := recType.FieldByName(forbidden); exists {
			t.Fatalf("ReliabilityLedgerRecord must not expose field %q", forbidden)
		}
	}

	const sentinelPrompt = "TOP_SECRET_PROMPT_MARKER_987654321"
	const sentinelRejectPrompt = "INVALID_REJECTED_PROMPT_MARKER_123456"

	service := &Service{catalogReader: staticResearchCatalogReader{response: validResearchCapabilityCatalog()}}
	if _, err := service.Query(utils.WithRequestID(context.Background(), "web-req-secret"), "alice@example.com", QueryInput{
		Query:        sentinelPrompt,
		Mode:         "instant",
		ClientTurnID: "turn-secret-check",
		Surface:      QuerySurfaceChat,
	}); err != nil {
		t.Fatalf("Query accepted: %v", err)
	}

	// Pre-service entry rejections inside Service.Query (unauthorized tool + invalid routing).
	if _, err := service.Query(utils.WithRequestID(context.Background(), "web-req-forbidden"), "alice@example.com", QueryInput{
		Query:        sentinelRejectPrompt,
		Mode:         "expert",
		Tool:         "ReviewAgent",
		ClientTurnID: "turn-forbidden-tool",
		Surface:      QuerySurfaceChat,
	}); err == nil {
		t.Fatal("expected permission error for ungranted ReviewAgent")
	}

	// Non-admin must receive ErrExecutionOperatorForbidden (mapped to 403 by handler).
	if _, err := service.GetReliabilityLedger(context.Background(), "alice@example.com", ReliabilityLedgerQuery{}); !errors.Is(err, ErrExecutionOperatorForbidden) {
		t.Fatalf("non-admin err=%v, want ErrExecutionOperatorForbidden", err)
	}
	if _, err := service.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{Pipeline: "v9"}); !errors.Is(err, ErrInvalidReliabilityLedgerFilter) {
		t.Fatalf("invalid pipeline err=%v", err)
	}

	export, err := service.GetReliabilityLedger(context.Background(), "admin@example.com", ReliabilityLedgerQuery{
		Since: time.Now().UTC().Add(-time.Hour).Format(time.RFC3339),
		Until: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("admin GetReliabilityLedger: %v", err)
	}
	if export.Summary.Accepted != 1 || export.Summary.EntryRejected != 1 || export.Summary.TotalInitiated != 2 {
		t.Fatalf("summary=%+v", export.Summary)
	}

	encoded, err := json.Marshal(export)
	if err != nil {
		t.Fatal(err)
	}
	rawJSON := string(encoded)
	for _, leak := range []string{sentinelPrompt, sentinelRejectPrompt, "alice@example.com", "admin@example.com"} {
		if strings.Contains(rawJSON, leak) {
			t.Fatalf("reliability ledger export leaked %q: %s", leak, rawJSON)
		}
	}

	// Verify DB rows directly contain zero raw prompt or email strings.
	var dbRows []model.ReliabilityLedgerRecord
	if err := gdb.Find(&dbRows).Error; err != nil {
		t.Fatal(err)
	}
	dbBytes, _ := json.Marshal(dbRows)
	for _, leak := range []string{sentinelPrompt, sentinelRejectPrompt, "alice@example.com"} {
		if strings.Contains(string(dbBytes), leak) {
			t.Fatalf("reliability_ledger_records DB leaked %q", leak)
		}
	}
}

func TestReliabilityLedgerAutoMigrateIdempotencyAndMissingTableTolerance(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	db.Set("phytomni-server", gdb)

	// Missing table must not break best-effort ledger hooks.
	if err := RecordReliabilityEntryRejection(context.Background(), ReliabilityEntryRejectionInput{
		EntryRejectReason: "rate_limited",
	}); err != nil {
		t.Fatalf("missing table should be tolerated, got %v", err)
	}

	// Idempotent AutoMigrate twice.
	if err := gdb.AutoMigrate(&model.ReliabilityLedgerRecord{}); err != nil {
		t.Fatalf("first AutoMigrate: %v", err)
	}
	if err := gdb.AutoMigrate(&model.ReliabilityLedgerRecord{}); err != nil {
		t.Fatalf("second AutoMigrate (idempotency): %v", err)
	}
	if !gdb.Migrator().HasTable(&model.ReliabilityLedgerRecord{}) {
		t.Fatal("reliability_ledger_records missing after AutoMigrate")
	}
}

func TestReliabilityLedgerConcurrentUpsertAndCallbackSafety(t *testing.T) {
	gdb := setupReliabilityLedgerTestDB(t)
	const execID = "turn-concurrent-upsert"
	const owner = "alice@example.com"
	subID := SubmissionIDForExecution(owner, execID)

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)

	// Concurrent initial admission + state updates + terminal callbacks on the same submission_id.
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%3 == 0 {
				errs <- gdb.Transaction(func(tx *gorm.DB) error {
					return upsertReliabilityAdmissionTx(context.Background(), tx, ReliabilityAdmissionInput{
						SubmissionID:  subID,
						WebRequestID:  fmt.Sprintf("web-conc-%d", idx),
						ExecutionID:   execID,
						Pipeline:      ReliabilityPipelineV2,
						Mode:          "expert",
						RequestedTool: "DataAgent",
					})
				})
				return
			}
			if idx%3 == 1 {
				errs <- UpdateReliabilityLedger(context.Background(), ReliabilityLedgerUpdate{
					SubmissionID:     subID,
					Username:         owner,
					ExecutionID:      execID,
					BotRunID:         "bot-run-conc",
					BotRequestID:     fmt.Sprintf("bot-req-%d", idx),
					Pipeline:         ReliabilityPipelineV2,
					IncrementAttempt: true,
					ComputeOutcome:   ReliabilityComputeRunning,
					DeliveryOutcome:  ReliabilityDeliveryPending,
				})
				return
			}
			errs <- RecordReliabilityCallback(context.Background(), ReliabilityCallbackInput{
				SubmissionID:    subID,
				Username:        owner,
				ExecutionID:     execID,
				BotRunID:        "bot-run-conc",
				BotRequestID:    fmt.Sprintf("bot-cb-conc-%d", idx),
				SelectedTool:    "DataAgent",
				ComputeOutcome:  ReliabilityComputeSucceeded,
				DeliveryOutcome: ReliabilityDeliveryReady,
			})
		}(i)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ledger operation failed: %v", err)
		}
	}

	var rows []model.ReliabilityLedgerRecord
	if err := gdb.Where("submission_id = ?", subID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("concurrent upserts created %d rows, want 1", len(rows))
	}
	got := rows[0]
	if got.ComputeOutcome != ReliabilityComputeSucceeded || got.DeliveryOutcome != ReliabilityDeliveryReady {
		t.Fatalf("final monotonic outcome lost: %+v", got)
	}
	if got.BotRunID != "bot-run-conc" {
		t.Fatalf("bot_run_id lost: %+v", got)
	}
	// First transition to succeeded does not double-increment AttemptIndex, while every
	// duplicate terminal callback / upsert / IncrementAttempt does: expect >= workers-1.
	if got.AttemptIndex < workers-1 || got.AttemptIndex > workers {
		t.Fatalf("attempt_index=%d, want in [%d,%d]", got.AttemptIndex, workers-1, workers)
	}

	// Deterministic exact-count check: 10 concurrent terminal callbacks on one new submission_id.
	const cbCount = 10
	const cbExec = "turn-concurrent-callbacks"
	cbSubID := SubmissionIDForExecution(owner, cbExec)
	var cbWG sync.WaitGroup
	cbErrs := make(chan error, cbCount)
	for i := 0; i < cbCount; i++ {
		cbWG.Add(1)
		go func(idx int) {
			defer cbWG.Done()
			cbErrs <- RecordReliabilityCallback(context.Background(), ReliabilityCallbackInput{
				SubmissionID:    cbSubID,
				Username:        owner,
				ExecutionID:     cbExec,
				BotRunID:        "bot-run-cb-exact",
				BotRequestID:    fmt.Sprintf("bot-cb-exact-%d", idx),
				SelectedTool:    "DataAgent",
				ComputeOutcome:  ReliabilityComputeSucceeded,
				DeliveryOutcome: ReliabilityDeliveryReady,
			})
		}(i)
	}
	cbWG.Wait()
	close(cbErrs)
	for err := range cbErrs {
		if err != nil {
			t.Fatalf("concurrent callback failed: %v", err)
		}
	}
	var cbRows []model.ReliabilityLedgerRecord
	if err := gdb.Where("submission_id = ?", cbSubID).Find(&cbRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(cbRows) != 1 || cbRows[0].AttemptIndex != cbCount {
		t.Fatalf("concurrent callbacks rows=%+v, want 1 row with attempt_index=%d", cbRows, cbCount)
	}
}

func TestDetachGinContextPreventsWrappedGinPoolDataRace(t *testing.T) {
	setupReliabilityLedgerTestDB(t)
	prevMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(prevMode) })

	deadline := time.Now().Add(time.Hour)
	parent, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	ginCtx, engine := gin.CreateTestContext(httptest.NewRecorder())
	engine.ContextWithFallback = true
	ginCtx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/conversations/0/messages", nil).WithContext(parent)
	ginCtx.Set("username", "alice@example.com")
	ginCtx.Set("user_id", int64(42))
	ginCtx.Set("x-request-id", "req-gin-snapshot-1")

	wrapped := WithReliabilityPipeline(
		utils.WithRequestID(DetachGinContext(ginCtx), "req-gin-snapshot-1"),
		ReliabilityPipelineV2,
	)

	if got := wrapped.Value("username"); got != "alice@example.com" {
		t.Fatalf("username = %v, want alice@example.com", got)
	}
	if got := wrapped.Value("user_id"); got != int64(42) {
		t.Fatalf("user_id = %v, want 42", got)
	}
	if got := wrapped.Value("x-request-id"); got != "req-gin-snapshot-1" {
		t.Fatalf("x-request-id = %v, want req-gin-snapshot-1", got)
	}
	if id, ok := utils.RequestID(wrapped); !ok || id != "req-gin-snapshot-1" {
		t.Fatalf("utils.RequestID = (%q, %v), want (req-gin-snapshot-1, true)", id, ok)
	}
	if got, ok := wrapped.Deadline(); !ok || !got.Equal(deadline) {
		t.Fatalf("deadline = (%v, %v), want (%v, true)", got, ok, deadline)
	}
	if wrapped.Done() != parent.Done() {
		t.Fatal("detached context lost parent request cancellation channel")
	}

	// Simulate Gin's sync.Pool reusing ginCtx concurrently while SQL queries
	// execute with the wrapped context under -race.
	var wg sync.WaitGroup
	wg.Add(2)
	errCh := make(chan error, 1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			ginCtx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/conversations/0/messages", nil)
			ginCtx.Set("username", fmt.Sprintf("other-%d@example.com", i))
			ginCtx.Set("user_id", int64(100+i))
			ginCtx.Set("x-request-id", fmt.Sprintf("req-reused-%d", i))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			if err := RecordReliabilityEntryRejection(wrapped, ReliabilityEntryRejectionInput{
				WebRequestID:      fmt.Sprintf("req-gin-race-%d", i),
				ExecutionID:       fmt.Sprintf("turn-gin-race-%d", i),
				Pipeline:          ReliabilityPipelineV2,
				Mode:              "instant",
				RequestedTool:     "KnowledgeAgent",
				EntryRejectReason: "gateway_disabled",
				ErrorCode:         "gateway_disabled",
			}); err != nil {
				errCh <- err
				return
			}
			var count int64
			if err := model.DB(wrapped).Model(&model.ReliabilityLedgerRecord{}).Count(&count).Error; err != nil {
				errCh <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("wrapped detached context SQL failed: %v", err)
		}
	}
	if got := wrapped.Value("username"); got != "alice@example.com" {
		t.Fatalf("username mutated after ginCtx reuse: got %v, want alice@example.com", got)
	}
	cancel()
	if !errors.Is(wrapped.Err(), context.Canceled) {
		t.Fatalf("wrapped.Err() = %v, want context.Canceled", wrapped.Err())
	}
}
