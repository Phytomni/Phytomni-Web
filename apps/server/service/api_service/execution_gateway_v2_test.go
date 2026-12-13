package api_service

import (
	"context"
	"errors"
	"testing"

	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"

	"gorm.io/gorm"
)

func TestExecutionCancelBeforeDispatch(t *testing.T) {
	const id = "cancel-before-dispatch"
	ctx := context.Background()
	service, fake, turnID := admittedExecutionForWorker(t, id)
	request := rxBot.ExecutionCancelRequestV2{RequestID: "cancel-pending"}
	if _, err := service.ExecutionCancelV2(ctx, "bob", id, request); !errors.Is(err, ErrExecutionRunOwnership) {
		t.Fatalf("cross-owner cancellation: %v", err)
	}
	for range 2 {
		response, err := service.ExecutionCancelV2(ctx, "alice", id, request)
		if err != nil || response == nil || response.CancellationOutcome != "confirmed" {
			t.Fatalf("cancel pending: response=%#v err=%v", response, err)
		}
	}
	stats, err := service.DispatchExecutionOutboxOnce(ctx, "worker")
	if err != nil || stats.Claimed != 0 || len(fake.admitRequests) != 0 {
		t.Fatalf("cancelled execution dispatched: stats=%#v calls=%d err=%v", stats, len(fake.admitRequests), err)
	}
	var turn model.ConversationTurnV2
	if err := model.DB(ctx).Where("id = ?", turnID).Take(&turn).Error; err != nil || turn.Status != "cancelled" {
		t.Fatalf("turn status=%q err=%v", turn.Status, err)
	}
}

func TestExecutionCancelConcurrentDuplicate(t *testing.T) {
	const id = "cancel-overlap"
	ctx := context.Background()
	service, _, _ := admittedExecutionForWorker(t, id)
	// Finish a competing cancellation after the initial read but before the claim.
	competed := false
	err := model.Default().Callback().Query().After("gorm:query").Register("test:overlap_cancel", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*executionAdmission); !ok || competed {
			return
		}
		competed = true
		if _, err := service.ExecutionCancelV2(ctx, "alice", id, rxBot.ExecutionCancelRequestV2{RequestID: "winner"}); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := service.ExecutionCancelV2(ctx, "alice", id, rxBot.ExecutionCancelRequestV2{RequestID: "duplicate"})
	if err != nil || !competed || reply == nil || reply.RequestID != "duplicate" || reply.CancellationOutcome != "confirmed" {
		t.Fatalf("overlapping cancellation: response=%#v err=%v", reply, err)
	}
}

func TestExecutionCancelRetryBeforeContact(t *testing.T) {
	const id = "cancel-before-contact"
	ctx := context.Background()
	service, fake, _ := admittedExecutionForWorker(t, id)
	fake.admitErr = rxBot.ErrExecutionServiceTokenMissing
	if stats, err := service.DispatchExecutionOutboxOnce(ctx, "worker"); err != nil || stats.Retried != 1 {
		t.Fatalf("retry before contact: stats=%#v err=%v", stats, err)
	}
	response, err := service.ExecutionCancelV2(ctx, "alice", id, rxBot.ExecutionCancelRequestV2{RequestID: "cancel"})
	if err != nil || response == nil || response.CancellationOutcome != "confirmed" {
		t.Fatalf("cancel before contact: response=%#v err=%v", response, err)
	}
}

func TestExecutionCancelDoesNotConfirmUncertainDispatch(t *testing.T) {
	for _, state := range []string{"processing", "retry", "rejected"} {
		t.Run(state, func(t *testing.T) {
			const id = "cancel-after-claim"
			ctx := context.Background()
			service, fake, _ := admittedExecutionForWorker(t, id)
			want := "admitted"
			if state == "processing" {
				if _, _, err := service.claimExecutionOutbox(ctx, "worker"); err != nil {
					t.Fatal(err)
				}
			} else {
				fake.admitErr = context.DeadlineExceeded
				if state == "rejected" {
					fake.admitErr = &rxBot.APIError{Status: 400}
					want = "failed"
				}
				if _, err := service.DispatchExecutionOutboxOnce(ctx, "worker"); err != nil {
					t.Fatal(err)
				}
			}
			response, err := service.ExecutionCancelV2(ctx, "alice", id, rxBot.ExecutionCancelRequestV2{RequestID: "cancel"})
			if !errors.Is(err, ErrExecutionCancelConflict) || response != nil {
				t.Errorf("false cancellation: response=%#v err=%v", response, err)
			}
			admission, err := authorizeExecution(ctx, "alice", id)
			if err != nil || admission.Status != want {
				t.Fatalf("admission=%#v err=%v, want %s", admission, err, want)
			}
			var message model.ConversationMessageV2
			if err := model.DB(ctx).Where("execution_id = ? AND message_type = ?", id, "assistant").Take(&message).Error; err != nil || message.Status != want {
				t.Fatalf("message status=%q err=%v, want %s", message.Status, err, want)
			}
		})
	}
}
