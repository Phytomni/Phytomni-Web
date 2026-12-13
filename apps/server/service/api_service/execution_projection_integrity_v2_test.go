package api_service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"

	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

func expertProjectionFixture(t *testing.T, forced string, conversation bool) (*Service, *fakeExecutionRuntimeV2) {
	t.Helper()
	setupExecutionRuntimeV2DB(t)
	ctx := context.Background()
	const executionID = "turn-project-expert"
	slug := expertRouterAgentSlug
	if forced != "" {
		slug, _ = rxBot.SlugFor(forced)
	}
	fake := &fakeExecutionRuntimeV2{admission: &rxBot.ExecutionAdmissionResponseV2{
		SchemaVersion: 2, ExecutionID: executionID, AgentSlug: slug, RunID: "run-project", Status: "queued",
	}}
	service := &Service{runtimeClient: fake}
	submission, err := service.admitExecutionCommand(ctx, "alice",
		QueryInput{Mode: "expert", Tool: forced, Query: "synthetic request", ClientTurnID: executionID},
		v1SubmissionTarget{dialogueID: "018fdf9e-1f0b-7a63-a5a3-5e4625b43ad6", mode: "expert", operation: "append"},
		AgentPermissionResolution{AllowedTools: []string{"DataAgent", "DeepGenomeAgent"}}, conversation, slug,
	)
	if err != nil {
		t.Fatal(err)
	}
	if stats, err := service.DispatchExecutionOutboxOnce(ctx, "dispatcher"); err != nil || stats.Acknowledged != 1 {
		t.Fatalf("dispatch: %+v, %v", stats, err)
	}
	answer := "final answer"
	length := int64(len(answer))
	target := rxBot.ExecutionTargetV2{Kind: "artifact", ID: "artifact-1"}
	fake.page = &rxBot.ExecutionEventPageV2{
		SchemaVersion: 2, ExecutionID: executionID, NextAfterSeq: 3,
		Items: []rxBot.ExecutionEventV2{
			{EventID: "preview", Type: "message.snapshot",
				Status: "running", Source: "message", PublicPayload: messageContentPayload(
					submission.assistantMessageID, "draft", 1, 0, 5, 0, 1, fmt.Sprintf("%x", sha256.Sum256([]byte("draft"))))},
			{EventID: "answer", Type: "message.completed",
				Status: "succeeded", Source: "message", PublicPayload: messageContentPayload(
					submission.assistantMessageID, answer, 2, 0, length, 0, 1, fmt.Sprintf("%x", sha256.Sum256([]byte(answer))))},
			{EventID: "published", Type: "result.published", Status: "succeeded", Source: "artifact", Target: &target},
		},
	}
	for i := range fake.page.Items {
		event := &fake.page.Items[i]
		event.SchemaVersion, event.ExecutionID, event.Seq = 2, executionID, int64(i+1)
		event.SpanID, event.Attempt, event.OccurredAt = "root", 1, "2026-01-01T00:00:00Z"
		event.Summary = rxBot.ExecutionSafeSummaryV2{Key: event.Type, Text: "DataAgent"}
	}
	fake.snapshot = &rxBot.ExecutionProjectionV2{
		SchemaVersion: 2, ExecutionID: executionID, RunID: "run-project", AgentSlug: "data",
		Status: "succeeded", LatestSeq: 3, OutputRevision: 2, OutputOffset: length, TrackingHealth: "healthy",
		Results:  []rxBot.ExecutionResultItemV2{{ID: "result-1", Name: "result.txt", MediaType: "text/plain", Target: target}},
		Terminal: &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "published", ResultRevision: 1},
	}
	if conversation {
		fake.snapshot.ContextStage = &rxBot.ExecutionContextStageV2{
			SchemaVersion: 1, TurnID: submission.envelope.TurnID, SelectedAgentID: "DataAgent",
			RouteSource: "router", RouteReasonCode: "ROUTER_SELECTED", ProposedBusinessContextVersion: 1,
		}
		if forced != "" {
			fake.snapshot.ContextStage.RouteSource = "explicit_selection"
		}
	}
	return service, fake
}

func projectionRecord(t *testing.T, executionID string) model.QuestionAgentExecutionAdmission {
	t.Helper()
	var row model.QuestionAgentExecutionAdmission
	if err := model.DB(context.Background()).Where("user_name = ? AND execution_id = ?", "alice", executionID).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func TestExecutionProjectorDefersContextUntilLastPage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hasMore bool
		split   int
	}{
		{"more pages", true, 1},
		{"snapshot advanced after page read", false, 2},
		{"more even at snapshot cursor", true, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			service, fake := expertProjectionFixture(t, "", true)
			items := fake.page.Items
			fake.page.Items, fake.page.HasMore, fake.page.NextAfterSeq = items[:tc.split], tc.hasMore, int64(tc.split)
			// Claim a single page: the batch worker can drain HasMore immediately.
			lease, command, err := service.claimProjectionAdmission(ctx, "projector")
			if err != nil {
				t.Fatal(err)
			}
			if err := service.projectAdmission(ctx, *lease, command); err != nil {
				t.Fatal(err)
			}
			pending := projectionRecord(t, lease.ExecutionID)
			if len(fake.settled) != 0 || pending.ContextRevision != 0 || pending.TerminalStatus != nil ||
				pending.TerminalAt != nil || pending.LatestCursor != int64(tc.split) {
				t.Fatalf("early settlement: calls=%d context=%d terminal=%q cursor=%d",
					len(fake.settled), pending.ContextRevision, stringValue(pending.TerminalStatus), pending.LatestCursor)
			}
			history, err := service.ConversationHistoryV2(ctx, lease.UserName, *lease.DialogueID)
			if err != nil {
				t.Fatal(err)
			}
			execution := history.Executions[0]
			if execution.Status == "succeeded" || history.Messages[1].Status == "succeeded" ||
				execution.Projection != nil && execution.Projection.Terminal != nil {
				t.Fatal("history closed before the journal was caught up")
			}
			fake.page.Items, fake.page.HasMore, fake.page.NextAfterSeq = items[tc.split:], false, 3
			fake.settleObserve = func() {
				var message model.ConversationMessageV2
				if err := model.DB(ctx).Where("message_id = ?", *lease.AssistantMessageID).Take(&message).Error; err != nil {
					t.Fatal(err)
				}
				if message.Content != "final answer" || message.ContentRevision != 2 || message.Status != "succeeded" {
					t.Fatal("context settlement preceded the committed final response")
				}
			}
			if err := model.DB(ctx).Model(&pending).Update("next_projection_at", nil).Error; err != nil {
				t.Fatal(err)
			}
			if stats, err := service.ProjectExecutionsOnce(ctx); err != nil || stats.Projected != 1 {
				t.Fatalf("last page: %+v, %v", stats, err)
			}
			final := projectionRecord(t, lease.ExecutionID)
			if len(fake.settled) != 1 || final.ContextRevision != 1 || stringValue(final.TerminalStatus) != "succeeded" || final.LatestCursor != 3 {
				t.Fatalf("last page: calls=%d context=%d status=%q cursor=%d",
					len(fake.settled), final.ContextRevision, stringValue(final.TerminalStatus), final.LatestCursor)
			}
		})
	}
}

func TestExecutionProjectorRetriesSettlementAfterUnchangedAssistantUpdate(t *testing.T) {
	ctx := context.Background()
	service, fake := expertProjectionFixture(t, "", true)
	fake.settleErr = errors.New("settlement unavailable")
	if _, err := service.ProjectExecutionsOnce(ctx); !errors.Is(err, fake.settleErr) || len(fake.settled) != 1 {
		t.Fatalf("initial settlement: calls=%d err=%v", len(fake.settled), err)
	}
	// Simulate MySQL reporting zero changed rows for a same-second replay.
	if err := model.DB(ctx).Exec(`CREATE TRIGGER unchanged_assistant BEFORE UPDATE OF content ON conversation_messages_v2
		WHEN OLD.message_type = 'assistant' BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
		t.Fatal(err)
	}
	pending := projectionRecord(t, fake.page.ExecutionID)
	if err := model.DB(ctx).Model(&pending).Update("next_projection_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	fake.page.Items, fake.settleErr = nil, nil
	stats, err := service.ProjectExecutionsOnce(ctx)
	row := projectionRecord(t, fake.page.ExecutionID)
	if err != nil || stats.Projected != 1 || len(fake.settled) != 2 || row.ContextRevision != 1 || stringValue(row.TerminalStatus) != "succeeded" {
		t.Fatalf("unchanged assistant: calls=%d context=%d stats=%+v err=%v", len(fake.settled), row.ContextRevision, stats, err)
	}
}

func TestExecutionProjectorRequiresPersistedFinalResponseForContext(t *testing.T) {
	for _, failure := range []string{"missing message", "preview only", "stale revision", "stale offset", "missing assistant", "assistant update skipped"} {
		t.Run(failure, func(t *testing.T) {
			ctx := context.Background()
			service, fake := expertProjectionFixture(t, "", true)
			switch failure {
			case "missing message":
				fake.page.Items = fake.page.Items[2:]
			case "preview only":
				fake.page.Items[1].Type = "message.snapshot"
			case "stale revision":
				fake.snapshot.OutputRevision++
			case "stale offset":
				fake.snapshot.OutputOffset++
			case "missing assistant":
				if err := model.DB(ctx).Model(&model.ConversationMessageV2{}).
					Where("execution_id = ? AND message_type = ?", fake.page.ExecutionID, "assistant").
					Update("message_id", "different-message").Error; err != nil {
					t.Fatal(err)
				}
			case "assistant update skipped":
				if err := model.DB(ctx).Model(&model.ConversationMessageV2{}).
					Where("execution_id = ? AND message_type = ?", fake.page.ExecutionID, "assistant").
					Update("content_revision", 3).Error; err != nil {
					t.Fatal(err)
				}
			}
			stats, err := service.ProjectExecutionsOnce(ctx)
			row := projectionRecord(t, fake.page.ExecutionID)
			if err == nil || stats.Projected != 0 || row.TerminalStatus != nil || row.ContextRevision != 0 ||
				len(fake.settled) != 0 || row.LatestCursor != 0 {
				t.Fatalf("uncommitted answer: calls=%d context=%d cursor=%d stats=%+v err=%v",
					len(fake.settled), row.ContextRevision, row.LatestCursor, stats, err)
			}
		})
	}
}

func TestExecutionProjectorRejectsInvalidExpertSelectionBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, slug, selected, forced string
	}{
		{"outside frozen tools without context", "analyst", "", ""},
		{"outside frozen tools with context", "analyst", "AnalystAgent", ""},
		{"unauthorized stage alone", "", "AnalystAgent", ""},
		{"contradictory allowed agents", "data", "DeepGenomeAgent", ""},
		{"forced mismatch", "deep_genome", "DeepGenomeAgent", "DataAgent"},
		{"unknown slug", "unknown", "", ""},
		{"malformed slug", " data ", "", ""},
		{"unresolved result", expertRouterAgentSlug, "", ""},
		{"missing identity despite summary", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			service, fake := expertProjectionFixture(t, tc.forced, tc.selected != "")
			fake.snapshot.AgentSlug = tc.slug
			if fake.snapshot.ContextStage != nil {
				fake.snapshot.ContextStage.SelectedAgentID = tc.selected
			}
			stats, err := service.ProjectExecutionsOnce(ctx)
			if !errors.Is(err, ErrExpertRouteContract) || stats.Projected != 0 {
				t.Fatalf("invalid selection: %+v, %v", stats, err)
			}
			row := projectionRecord(t, fake.page.ExecutionID)
			history, err := service.ConversationHistoryV2(ctx, row.UserName, *row.DialogueID)
			if err != nil {
				t.Fatal(err)
			}
			execution := history.Executions[0]
			if len(fake.settled) != 0 || row.ContextRevision != 0 || row.TerminalStatus != nil || row.TrackingHealth != "degraded" ||
				execution.Projection != nil || len(execution.Events) != 0 || execution.EventCursor != 0 ||
				len(history.Messages) != 2 || history.Messages[1].Content != "" {
				t.Fatal("invalid selection reached history or settled context")
			}
		})
	}
}

func TestExecutionProjectorAcceptsFrozenExpertSelection(t *testing.T) {
	for _, tc := range []struct {
		name, slug, forced string
		staged             bool
	}{
		{"routed without stage", "data", "", false},
		{"staged identity alone", "", "", true},
		{"explicit selection", "data", "DataAgent", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, fake := expertProjectionFixture(t, tc.forced, tc.staged)
			fake.snapshot.AgentSlug = tc.slug
			ctx := context.Background()
			stats, err := service.ProjectExecutionsOnce(ctx)
			wantCalls := 0
			if tc.staged {
				wantCalls = 1
			}
			if err != nil || stats.Projected != 1 || len(fake.settled) != wantCalls {
				t.Fatalf("valid selection: %+v, calls=%d err=%v", stats, len(fake.settled), err)
			}
			row := projectionRecord(t, fake.page.ExecutionID)
			if stringValue(row.TerminalStatus) != "succeeded" || row.LatestCursor != 3 {
				t.Fatalf("valid result: status=%q cursor=%d", stringValue(row.TerminalStatus), row.LatestCursor)
			}
			history, err := service.ConversationHistoryV2(ctx, row.UserName, *row.DialogueID)
			if err != nil {
				t.Fatal(err)
			}
			if len(history.Messages) != 3 || history.Messages[1].Content != "final answer" || history.Messages[2].MessageType != "result" ||
				history.Executions[0].Projection == nil || len(history.Executions[0].Projection.Results) != 1 {
				t.Fatal("authorized answer or result missing from history")
			}
		})
	}
}

func TestExecutionProjectorValidatesRunningExpertPreview(t *testing.T) {
	for _, slug := range []string{"deep_genome", "analyst", expertRouterAgentSlug} {
		t.Run(slug, func(t *testing.T) {
			ctx := context.Background()
			service, fake := expertProjectionFixture(t, "", false)
			fake.page.Items, fake.page.NextAfterSeq = fake.page.Items[:1], 1
			fake.snapshot = &rxBot.ExecutionProjectionV2{
				SchemaVersion: 2, ExecutionID: fake.page.ExecutionID, AgentSlug: slug,
				Status: "running", LatestSeq: 1, TrackingHealth: "healthy",
			}
			stats, err := service.ProjectExecutionsOnce(ctx)
			var message model.ConversationMessageV2
			if readErr := model.DB(ctx).Where("execution_id = ? AND message_type = ?", fake.page.ExecutionID, "assistant").Take(&message).Error; readErr != nil {
				t.Fatal(readErr)
			}
			if slug == "deep_genome" {
				if err != nil || stats.Projected != 1 || message.Content != "draft" || message.Status != "running" {
					t.Fatalf("authorized preview: %+v, %v", stats, err)
				}
			} else if !errors.Is(err, ErrExpertRouteContract) || stats.Projected != 0 || message.Content != "" {
				t.Fatalf("unauthorized preview: %+v, %v", stats, err)
			}
		})
	}
}

func TestExecutionProjectorDoesNotSettleContextWithoutSuccessfulOutput(t *testing.T) {
	for _, tc := range []struct {
		status, slug string
		terminal     bool
	}{
		{"queued", expertRouterAgentSlug, false},
		{"failed", expertRouterAgentSlug, true},
		{"running", "data", false},
		{"failed", "data", true},
		{"cancelled", "data", true},
	} {
		t.Run(tc.slug+"/"+tc.status, func(t *testing.T) {
			service, fake := expertProjectionFixture(t, "", tc.slug == "data")
			fake.page.Items, fake.page.NextAfterSeq = fake.page.Items[:1], 1
			event := &fake.page.Items[0]
			if tc.status != "running" {
				event.Type, event.Status, event.Source, event.PublicPayload = "execution."+tc.status, tc.status, "runtime", nil
			}
			fake.snapshot.AgentSlug, fake.snapshot.Status, fake.snapshot.LatestSeq = tc.slug, tc.status, 1
			fake.snapshot.OutputRevision, fake.snapshot.OutputOffset, fake.snapshot.Results = 0, 0, nil
			fake.snapshot.Terminal = nil
			if tc.terminal {
				fake.snapshot.Terminal = &rxBot.ExecutionTerminalV2{Status: tc.status, EventID: event.EventID}
			}
			stats, err := service.ProjectExecutionsOnce(context.Background())
			row := projectionRecord(t, fake.page.ExecutionID)
			if err != nil || stats.Projected != 1 || row.Status != tc.status || (row.TerminalStatus != nil) != tc.terminal ||
				len(fake.settled) != 0 || row.ContextRevision != 0 {
				t.Fatalf("lifecycle: %+v, status=%q calls=%d err=%v", stats, row.Status, len(fake.settled), err)
			}
		})
	}
}

func TestExecutionProjectorRejectsUnboundCommandBeforeCaching(t *testing.T) {
	ctx := context.Background()
	service, fake := expertProjectionFixture(t, "", true)
	if err := model.DB(ctx).Model(&model.QuestionAgentExecutionAdmission{}).
		Where("execution_id = ?", fake.page.ExecutionID).Update("request_fingerprint", "different").Error; err != nil {
		t.Fatal(err)
	}
	stats, err := service.ProjectExecutionsOnce(ctx)
	row := projectionRecord(t, fake.page.ExecutionID)
	if err == nil || stats.Projected != 0 || len(fake.settled) != 0 || row.ProjectionJSON != "" || row.LatestCursor != 0 {
		t.Fatalf("unbound command: %+v, calls=%d cursor=%d err=%v", stats, len(fake.settled), row.LatestCursor, err)
	}
}
