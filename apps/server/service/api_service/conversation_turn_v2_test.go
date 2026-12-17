package api_service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"phytomni-server/model"

	"gorm.io/gorm"
)

func admitV2TurnForTest(
	t *testing.T,
	service *Service,
	in QueryInput,
	target v1SubmissionTarget,
	conversation bool,
) *v1Submission {
	t.Helper()
	result, err := service.admitExecutionCommand(
		context.Background(), "alice", in, target,
		AgentPermissionResolution{AllowedTools: []string{"ChatAgent"}},
		conversation, "chat",
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.turn == nil {
		t.Fatalf("missing canonical V2 turn: %#v", result)
	}
	return result
}

func TestConversationTurnV2PreservesFollowUpContextWithoutLegacyWrites(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	service := NewService()
	firstInput := QueryInput{
		Query: "first", Mode: "instant", Tool: "ChatAgent",
		ClientTurnID: "turn-context-first", Locale: "en-US", Surface: QuerySurfaceChat,
	}
	firstTarget := v1SubmissionTarget{
		dialogueID: "11111111-1111-4111-8111-111111111111", mode: "instant", operation: "append",
	}
	first := admitV2TurnForTest(t, service, firstInput, firstTarget, true)
	now := time.Now().UTC()
	if err := model.DB(context.Background()).Model(&model.ConversationTurnV2{}).
		Where("id = ?", first.turn.ID).
		Updates(map[string]any{"status": "succeeded", "updated_at": now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.DB(context.Background()).Model(&model.QuestionAgentExecutionAdmission{}).
		Where("user_name = ? AND execution_id = ?", "alice", firstInput.ClientTurnID).
		Updates(map[string]any{"status": "succeeded", "context_revision": 1, "terminal_status": "succeeded", "terminal_at": now}).Error; err != nil {
		t.Fatal(err)
	}

	secondInput := QueryInput{
		Id: first.turn.ID, Query: "second", Mode: "instant", Tool: "ChatAgent",
		ClientTurnID: "turn-context-second", Locale: "en-US", Surface: QuerySurfaceChat,
	}
	secondTarget, err := service.resolveExecutionSubmissionTarget(
		context.Background(), "alice", secondInput, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	second := admitV2TurnForTest(t, service, secondInput, secondTarget, true)
	if second.turn.ID <= first.turn.ID || second.turn.ParentID != first.turn.ID {
		t.Fatalf("first=%#v second=%#v", first.turn, second.turn)
	}
	if second.envelope == nil || second.envelope.BaseBusinessContextVersion != 1 || len(second.envelope.HistoryDelta) != 1 {
		t.Fatalf("follow-up envelope=%#v", second.envelope)
	}
	var legacyRows int64
	if err := model.DB(context.Background()).Model(&model.QuestionAgentLog{}).Count(&legacyRows).Error; err != nil {
		t.Fatal(err)
	}
	if legacyRows != 0 {
		t.Fatalf("V2 follow-up synthesized %d legacy rows", legacyRows)
	}
}

func TestConversationTurnV2RefreshReplacesVisibleShellInPlace(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	service := NewService()
	firstInput := QueryInput{
		Query: "before", Mode: "instant", Tool: "ChatAgent",
		ClientTurnID: "turn-refresh-before", Locale: "en-US", Surface: QuerySurfaceChat,
	}
	target := v1SubmissionTarget{dialogueID: "dialogue-refresh-v2", mode: "instant", operation: "append"}
	first := admitV2TurnForTest(t, service, firstInput, target, false)
	if err := model.DB(context.Background()).Model(&model.ConversationTurnV2{}).
		Where("id = ?", first.turn.ID).Update("status", "succeeded").Error; err != nil {
		t.Fatal(err)
	}

	refreshInput := QueryInput{
		RefreshId: first.turn.ID, Query: "after", Mode: "instant", Tool: "ChatAgent",
		ClientTurnID: "turn-refresh-after", Locale: "en-US", Surface: QuerySurfaceChat,
	}
	refreshTarget := v1SubmissionTarget{
		dialogueID: first.turn.DialogueID, parentID: first.turn.ParentID,
		mode: "instant", operation: "replace",
	}
	refreshed := admitV2TurnForTest(t, service, refreshInput, refreshTarget, false)
	if refreshed.turn.ID != first.turn.ID || refreshed.turn.Query != "after" {
		t.Fatalf("refresh changed logical turn: before=%#v after=%#v", first.turn, refreshed.turn)
	}
	var visible []model.ConversationMessageV2
	if err := model.DB(context.Background()).Where(
		"user_name = ? AND turn_id = ? AND delete_at IS NULL", "alice", first.turn.ID,
	).Order("message_index ASC").Find(&visible).Error; err != nil {
		t.Fatal(err)
	}
	if len(visible) != 2 || visible[0].Content != "after" || visible[1].ExecutionID != refreshInput.ClientTurnID {
		t.Fatalf("visible replacement timeline=%#v", visible)
	}
}

func TestConversationTurnV2ConversationListAndActionsUseCanonicalMetadata(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	service := NewService()
	in := QueryInput{
		Query: "canonical title", Mode: "instant", Tool: "ChatAgent",
		ClientTurnID: "turn-actions", Locale: "en-US", Surface: QuerySurfaceChat,
	}
	target := v1SubmissionTarget{dialogueID: "dialogue-actions-v2", mode: "instant", operation: "append"}
	turn := admitV2TurnForTest(t, service, in, target, false).turn

	list, err := service.QueryList(context.Background(), "alice")
	if err != nil || len(list) != 1 || list[0].Id != turn.ID || list[0].DialogueId != turn.DialogueID {
		t.Fatalf("list=%#v err=%v", list, err)
	}
	if _, err := service.QueryListRename(context.Background(), "alice", int(turn.ID), "renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.QueryReactionType(context.Background(), int(turn.ID), "1", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.QueryCollect(context.Background(), int(turn.ID), "1", "alice"); err != nil {
		t.Fatal(err)
	}
	favorites, err := service.QueryCollectList(context.Background(), "alice")
	if err != nil || len(favorites) != 1 || favorites[0].Id != turn.ID {
		t.Fatalf("favorites=%#v err=%v", favorites, err)
	}
	lifecycle, err := service.AgentTaskLifecycle(context.Background(), turn.ID, "alice")
	if err != nil || lifecycle.ID != turn.ID || lifecycle.Phase != "PREPARING" || lifecycle.Terminal {
		t.Fatalf("lifecycle=%#v err=%v", lifecycle, err)
	}
}

func TestConversationTurnV2ReplaceAcceptsFailedTurnsAndRejectsRunningOrCancelled(t *testing.T) {
	ctx := context.Background()
	permissions := AgentPermissionResolution{AllowedTools: []string{"ChatAgent"}}

	t.Run("v2 failed turn", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		service := NewService()
		firstInput := QueryInput{
			Query: "initial failed query", Mode: "instant", Tool: "ChatAgent",
			ClientTurnID: "turn-v2-failed-1", Locale: "en-US", Surface: QuerySurfaceChat,
		}
		target := v1SubmissionTarget{dialogueID: "dialogue-v2-failed", mode: "instant", operation: "append"}
		first := admitV2TurnForTest(t, service, firstInput, target, false)
		if err := model.DB(ctx).Model(&model.ConversationTurnV2{}).
			Where("id = ?", first.turn.ID).Update("status", "failed").Error; err != nil {
			t.Fatal(err)
		}

		refreshInput := QueryInput{
			RefreshId: first.turn.ID, Query: "retried query", Mode: "instant", Tool: "ChatAgent",
			ClientTurnID: "turn-v2-failed-retry", Locale: "en-US", Surface: QuerySurfaceChat,
		}
		refreshTarget := v1SubmissionTarget{
			dialogueID: first.turn.DialogueID, parentID: first.turn.ParentID,
			mode: "instant", operation: "replace",
		}
		refreshed, err := service.admitExecutionCommand(
			ctx, "alice", refreshInput, refreshTarget, permissions, false, "chat",
		)
		if err != nil {
			t.Fatalf("expected failed V2 turn replace to succeed, got err=%v", err)
		}
		if refreshed.turn == nil || refreshed.turn.ID != first.turn.ID {
			t.Fatalf("expected preserved turn ID %d, got %#v", first.turn.ID, refreshed.turn)
		}
		if refreshed.turn.Status != "admitted" || refreshed.turn.Query != "retried query" {
			t.Fatalf("unexpected refreshed turn state: %#v", refreshed.turn)
		}

		var softDeletedCount int64
		if err := model.DB(ctx).Model(&model.ConversationMessageV2{}).
			Where("user_name = ? AND turn_id = ? AND message_id IN ? AND delete_at IS NOT NULL",
				"alice", first.turn.ID, []string{first.userMessageID, first.assistantMessageID}).
			Count(&softDeletedCount).Error; err != nil {
			t.Fatal(err)
		}
		if softDeletedCount != 2 {
			t.Fatalf("expected 2 soft-deleted prior messages, got %d", softDeletedCount)
		}

		var visible []model.ConversationMessageV2
		if err := model.DB(ctx).Where(
			"user_name = ? AND turn_id = ? AND delete_at IS NULL", "alice", first.turn.ID,
		).Order("message_index ASC").Find(&visible).Error; err != nil {
			t.Fatal(err)
		}
		if len(visible) != 2 || visible[0].Role != "user" || visible[0].Content != "retried query" ||
			visible[1].Role != "assistant" || visible[1].ExecutionID != refreshInput.ClientTurnID {
			t.Fatalf("unexpected visible replacement messages: %#v", visible)
		}
	})

	t.Run("legacy failed row upgraded via v2 replace", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		service := NewService()
		now := time.Now().UTC()
		legacy := model.QuestionAgentLog{
			Id: 9001, DialogueId: "dialogue-legacy-failed", FId: 0, UserName: "alice",
			Query: "legacy failed query", ToolName: "ChatAgent", Mode: "instant",
			Status: "FAILED", ReactionType: "0", CollectType: "0",
			CreatedAt: now, UpdatedAt: now,
		}
		if err := model.DB(ctx).Create(&legacy).Error; err != nil {
			t.Fatal(err)
		}

		refreshInput := QueryInput{
			RefreshId: legacy.Id, Query: "legacy retry query", Mode: "instant", Tool: "ChatAgent",
			ClientTurnID: "turn-legacy-failed-retry", Locale: "en-US", Surface: QuerySurfaceChat,
		}
		refreshTarget := v1SubmissionTarget{
			dialogueID: legacy.DialogueId, parentID: legacy.FId,
			mode: "instant", operation: "replace",
		}
		upgraded, err := service.admitExecutionCommand(
			ctx, "alice", refreshInput, refreshTarget, permissions, false, "chat",
		)
		if err != nil {
			t.Fatalf("expected legacy failed row replace to succeed, got err=%v", err)
		}
		if upgraded.turn == nil || upgraded.turn.ID != legacy.Id || upgraded.turn.Status != "admitted" {
			t.Fatalf("unexpected upgraded turn: %#v", upgraded.turn)
		}
		var stored model.ConversationTurnV2
		if err := model.DB(ctx).Where("id = ?", legacy.Id).Take(&stored).Error; err != nil {
			t.Fatalf("expected ConversationTurnV2 row for legacy ID %d: %v", legacy.Id, err)
		}
		if stored.Query != "legacy retry query" || stored.Status != "admitted" {
			t.Fatalf("unexpected stored ConversationTurnV2: %#v", stored)
		}
	})

	t.Run("non-replaceable v2 statuses reject replace", func(t *testing.T) {
		setupExecutionRuntimeV2DB(t)
		service := NewService()
		nonReplaceable := []string{"admitted", "queued", "running", "cancelled", "timed_out"}
		for i, status := range nonReplaceable {
			dialogueID := fmt.Sprintf("dialogue-non-replaceable-%d", i)
			firstInput := QueryInput{
				Query: "active turn", Mode: "instant", Tool: "ChatAgent",
				ClientTurnID: fmt.Sprintf("turn-non-replaceable-init-%d", i), Locale: "en-US", Surface: QuerySurfaceChat,
			}
			first := admitV2TurnForTest(
				t, service, firstInput,
				v1SubmissionTarget{dialogueID: dialogueID, mode: "instant", operation: "append"},
				false,
			)
			if err := model.DB(ctx).Model(&model.ConversationTurnV2{}).
				Where("id = ?", first.turn.ID).Update("status", status).Error; err != nil {
				t.Fatal(err)
			}

			refreshInput := QueryInput{
				RefreshId: first.turn.ID, Query: "should fail", Mode: "instant", Tool: "ChatAgent",
				ClientTurnID: fmt.Sprintf("turn-non-replaceable-retry-%d", i), Locale: "en-US", Surface: QuerySurfaceChat,
			}
			refreshTarget := v1SubmissionTarget{
				dialogueID: dialogueID, parentID: first.turn.ParentID,
				mode: "instant", operation: "replace",
			}
			_, err := service.admitExecutionCommand(
				ctx, "alice", refreshInput, refreshTarget, permissions, false, "chat",
			)
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("status=%q: expected gorm.ErrRecordNotFound, got %v", status, err)
			}
		}

		now := time.Now().UTC()
		legacyRunning := model.QuestionAgentLog{
			Id: 9002, DialogueId: "dialogue-legacy-running", FId: 0, UserName: "alice",
			Query: "legacy running query", ToolName: "ChatAgent", Mode: "instant",
			Status: "RUNNING", ReactionType: "0", CollectType: "0",
			CreatedAt: now, UpdatedAt: now,
		}
		if err := model.DB(ctx).Create(&legacyRunning).Error; err != nil {
			t.Fatal(err)
		}
		_, err := service.admitExecutionCommand(
			ctx,
			"alice",
			QueryInput{
				RefreshId: legacyRunning.Id, Query: "should fail", Mode: "instant", Tool: "ChatAgent",
				ClientTurnID: "turn-legacy-running-retry", Locale: "en-US", Surface: QuerySurfaceChat,
			},
			v1SubmissionTarget{dialogueID: legacyRunning.DialogueId, parentID: 0, mode: "instant", operation: "replace"},
			permissions, false, "chat",
		)
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("legacy RUNNING: expected gorm.ErrRecordNotFound, got %v", err)
		}
	})
}

func TestAllocateOwnerSubmissionReplaceAcceptsFailedAndRejectsRunning(t *testing.T) {
	setupExecutionRuntimeV2DB(t)
	service := NewService()
	ctx := context.Background()
	gdb := model.DB(ctx)
	now := time.Now().UTC()
	permissions := AgentPermissionResolution{AllowedTools: []string{"ChatAgent"}}

	failedRow := model.QuestionAgentLog{
		Id: 9101, DialogueId: "dialogue-owner-failed", FId: 0, UserName: "alice",
		Query: "failed owner query", ToolName: "ChatAgent", Mode: "instant",
		Status: "FAILED", ReactionType: "0", CollectType: "0",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(&failedRow).Error; err != nil {
		t.Fatal(err)
	}

	sub, err := service.allocateOwnerSubmissionWithDB(
		ctx, gdb, "alice",
		QueryInput{
			RefreshId: failedRow.Id, Query: "owner retry", Mode: "instant", Tool: "ChatAgent",
			ClientTurnID: "owner-failed-retry", Locale: "en-US", Surface: QuerySurfaceChat,
		},
		v1SubmissionTarget{dialogueID: failedRow.DialogueId, parentID: 0, mode: "instant", operation: "replace"},
		permissions, false, false,
	)
	if err != nil {
		t.Fatalf("expected legacy owner replace on FAILED row to succeed, got err=%v", err)
	}
	if !sub.replacement || sub.row.Id != failedRow.Id {
		t.Fatalf("unexpected replacement submission: %#v", sub)
	}

	runningRow := model.QuestionAgentLog{
		Id: 9102, DialogueId: "dialogue-owner-running", FId: 0, UserName: "alice",
		Query: "running owner query", ToolName: "ChatAgent", Mode: "instant",
		Status: "RUNNING", ReactionType: "0", CollectType: "0",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(&runningRow).Error; err != nil {
		t.Fatal(err)
	}

	_, err = service.allocateOwnerSubmissionWithDB(
		ctx, gdb, "alice",
		QueryInput{
			RefreshId: runningRow.Id, Query: "owner retry running", Mode: "instant", Tool: "ChatAgent",
			ClientTurnID: "owner-running-retry", Locale: "en-US", Surface: QuerySurfaceChat,
		},
		v1SubmissionTarget{dialogueID: runningRow.DialogueId, parentID: 0, mode: "instant", operation: "replace"},
		permissions, false, false,
	)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected gorm.ErrRecordNotFound for RUNNING row, got %v", err)
	}
}
