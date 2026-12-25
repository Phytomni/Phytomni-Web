package api_service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

type deliveryAwareRuntimeFake struct {
	fakeExecutionRuntimeV2
	readbackResp   *rxBot.ExecutionDeliveryReadbackResponseV2
	readbackErr    error
	readbackCalls  []rxBot.ExecutionDeliveryReadbackRequestV2
	readbackOwners []string
	stopResp       *rxBot.ExecutionStopLateDeliveryResponseV2
	stopErr        error
	stopCalls      []rxBot.ExecutionStopLateDeliveryRequestV2
	stopOwners     []string
}

func (f *deliveryAwareRuntimeFake) ConfirmExecutionDeliveryReadbackV2(
	_ context.Context,
	owner, _ string,
	request rxBot.ExecutionDeliveryReadbackRequestV2,
) (*rxBot.ExecutionDeliveryReadbackResponseV2, rxBot.ResponseMeta, error) {
	f.readbackOwners = append(f.readbackOwners, owner)
	f.readbackCalls = append(f.readbackCalls, request)
	return f.readbackResp, rxBot.ResponseMeta{BotRequestID: "bot-rb-1"}, f.readbackErr
}

func (f *deliveryAwareRuntimeFake) StopPendingLateDeliveryV2(
	_ context.Context,
	owner, _ string,
	request rxBot.ExecutionStopLateDeliveryRequestV2,
) (*rxBot.ExecutionStopLateDeliveryResponseV2, rxBot.ResponseMeta, error) {
	f.stopOwners = append(f.stopOwners, owner)
	f.stopCalls = append(f.stopCalls, request)
	return f.stopResp, rxBot.ResponseMeta{BotRequestID: "bot-stop-1"}, f.stopErr
}

func sampleOwnerDeliveryViewV2(webOwnerReadable, complete, stopped bool) *rxBot.GenomeDeliveryView {
	service := "pending"
	deliveryAxis := "bot_ready_unconfirmed"
	if webOwnerReadable && complete {
		service = "success"
		deliveryAxis = "complete"
	}
	if stopped {
		deliveryAxis = "stopped"
	}
	return &rxBot.GenomeDeliveryView{
		ContractName:               rxBot.GenomeDeliveryContractName,
		ContractGeneration:         rxBot.GenomeDeliveryContractGeneration,
		ContractVersion:            rxBot.GenomeDeliveryContractVersion,
		ContractMode:               rxBot.GenomeDeliveryModeV2,
		Authorized:                 true,
		AccessScope:                "owner",
		Surface:                    "polling",
		RunID:                      "run-worker-1",
		OriginalRunStatus:          "succeeded",
		Files:                      []rxBot.GenomeDeliveryFile{},
		FormalFiles:                []rxBot.GenomeDeliveryFile{},
		FormalGroups:               []rxBot.GenomeDeliveryGroup{},
		Supplements:                []rxBot.GenomeDeliveryGroup{},
		FormalMissing:              []string{},
		OptionalMissing:            []string{},
		Candidates:                 []rxBot.GenomeDeliveryCandidate{},
		Complete:                   complete,
		ActualDeliveryTimes:        map[string]*int64{},
		BotReady:                   true,
		WebOwnerReadable:           webOwnerReadable,
		HistoricalService:          service,
		Service:                    service,
		CurrentGoalMet:             complete && webOwnerReadable,
		Reusable:                   complete && webOwnerReadable,
		ReusableReason:             "verified_complete",
		Axes:                       &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: deliveryAxis, Service: service, Goal: "met", Reproduction: "exact", Reuse: "eligible"},
		HistoricalBasis:            []string{},
		ReproductionDiff:           &rxBot.GenomeDeliveryReproductionDiff{PromisedItems: []string{}, ProvidedItems: []string{}, MissingItems: []string{}, Substitutions: []string{}},
		PendingLateDeliveryStopped: stopped,
		LateDeliveryEligible:       !stopped,
		CanControl:                 true,
		CanDownload:                true,
		ControlIntents:             []rxBot.GenomeDeliveryControlIntent{},
		RejectionReasons:           []string{},
	}
}

func TestProjectExecutionsReadbackAckFailClosedAndSuccess(t *testing.T) {
	t.Run("fail-closed when readback ack fails keeps web_owner_readable=false and non-ready ledger", func(t *testing.T) {
		service, baseFake, _ := admittedExecutionForWorker(t, "turn-rb-fail")
		fake := &deliveryAwareRuntimeFake{fakeExecutionRuntimeV2: *baseFake}
		service.runtimeClient = fake
		fake.admission = &rxBot.ExecutionAdmissionResponseV2{
			SchemaVersion: 2, ExecutionID: "turn-rb-fail", RunID: "run-worker-1",
			AgentSlug: "chat", Status: "running", SupervisorRevision: 1,
		}
		if _, err := service.DispatchExecutionOutboxOnce(context.Background(), "dispatcher-1"); err != nil {
			t.Fatal(err)
		}
		fake.page = &rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: "turn-rb-fail", Items: []rxBot.ExecutionEventV2{}, NextAfterSeq: 1,
		}
		fake.snapshot = &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: "turn-rb-fail", RunID: "run-worker-1",
			AgentSlug: "chat", Status: "succeeded", LatestSeq: 1,
			Terminal:     &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-1", ResultRevision: 0},
			DeliveryView: sampleOwnerDeliveryViewV2(false, false, false),
		}
		fake.readbackErr = errors.New("bot readback unavailable")

		stats, err := service.ProjectExecutionsOnce(context.Background())
		if err == nil || stats.Projected != 0 {
			t.Fatalf("expected projection error when readback fails; stats=%+v err=%v", stats, err)
		}
		if len(fake.readbackCalls) != 1 || !fake.readbackCalls[0].WebOwnerReadable {
			t.Fatalf("expected 1 readback ack call, got %+v", fake.readbackCalls)
		}

		var row model.QuestionAgentExecutionAdmission
		if err := model.DB(context.Background()).Where("execution_id = ?", "turn-rb-fail").Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.TerminalStatus != nil {
			t.Fatalf("terminal_status must remain nil before readback ack succeeds; got %q", *row.TerminalStatus)
		}
		cached := admissionSnapshot(&executionAdmission{
			ExecutionID: row.ExecutionID, Status: row.Status, ProjectionJSON: row.ProjectionJSON,
			TrackingHealth: row.TrackingHealth,
		})
		if cached.DeliveryView == nil || cached.DeliveryView.WebOwnerReadable {
			t.Fatalf("fail-closed violation: cached DeliveryView=%+v", cached.DeliveryView)
		}

		var ledger model.ReliabilityLedgerRecord
		if err := model.DB(context.Background()).Where("execution_id = ?", "turn-rb-fail").Take(&ledger).Error; err != nil {
			t.Fatal(err)
		}
		if ledger.DeliveryOutcome == ReliabilityDeliveryReady {
			t.Fatalf("ledger must NOT be Ready before Bot confirms readback: %+v", ledger)
		}
	})

	t.Run("readback ack transitions cached projection and ledger to Ready once Bot confirms", func(t *testing.T) {
		service, baseFake, _ := admittedExecutionForWorker(t, "turn-rb-ok")
		fake := &deliveryAwareRuntimeFake{fakeExecutionRuntimeV2: *baseFake}
		service.runtimeClient = fake
		fake.admission = &rxBot.ExecutionAdmissionResponseV2{
			SchemaVersion: 2, ExecutionID: "turn-rb-ok", RunID: "run-worker-1",
			AgentSlug: "chat", Status: "running", SupervisorRevision: 1,
		}
		if _, err := service.DispatchExecutionOutboxOnce(context.Background(), "dispatcher-1"); err != nil {
			t.Fatal(err)
		}
		fake.page = &rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: "turn-rb-ok", Items: []rxBot.ExecutionEventV2{}, NextAfterSeq: 1,
		}
		fake.snapshot = &rxBot.ExecutionProjectionV2{
			SchemaVersion: 2, ExecutionID: "turn-rb-ok", RunID: "run-worker-1",
			AgentSlug: "chat", Status: "succeeded", LatestSeq: 1,
			Terminal:     &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-1", ResultRevision: 0},
			DeliveryView: sampleOwnerDeliveryViewV2(false, false, false),
		}
		fake.readbackResp = &rxBot.ExecutionDeliveryReadbackResponseV2{
			SchemaVersion:    2,
			ExecutionID:      "turn-rb-ok",
			RunID:            "run-worker-1",
			WebOwnerReadable: true,
			WebEffectiveAt:   time.Now().UTC().Format(time.RFC3339),
			DeliveryView:     sampleOwnerDeliveryViewV2(true, true, false),
		}

		stats, err := service.ProjectExecutionsOnce(context.Background())
		if err != nil || stats.Projected != 1 {
			t.Fatalf("ProjectExecutionsOnce stats=%+v err=%v", stats, err)
		}
		if len(fake.readbackCalls) != 1 || fake.readbackOwners[0] != "alice" {
			t.Fatalf("unexpected readback calls: owners=%v calls=%+v", fake.readbackOwners, fake.readbackCalls)
		}
		var row model.QuestionAgentExecutionAdmission
		if err := model.DB(context.Background()).Where("execution_id = ?", "turn-rb-ok").Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.TerminalStatus == nil || *row.TerminalStatus != "succeeded" {
			t.Fatalf("expected terminal_status=succeeded after confirmed readback, got %v", row.TerminalStatus)
		}
		cached := admissionSnapshot(&executionAdmission{
			ExecutionID: row.ExecutionID, Status: row.Status, ProjectionJSON: row.ProjectionJSON,
		})
		if cached.DeliveryView == nil || !cached.DeliveryView.WebOwnerReadable || !cached.DeliveryView.Complete {
			t.Fatalf("cached DeliveryView not updated from Bot readback: %+v", cached.DeliveryView)
		}
		var ledger model.ReliabilityLedgerRecord
		if err := model.DB(context.Background()).Where("execution_id = ?", "turn-rb-ok").Take(&ledger).Error; err != nil {
			t.Fatal(err)
		}
		if ledger.DeliveryOutcome != ReliabilityDeliveryReady {
			t.Fatalf("DeliveryOutcome = %q, want %q", ledger.DeliveryOutcome, ReliabilityDeliveryReady)
		}
	})
}

func TestStopExecutionPendingLateDeliveryV2OwnerOnlyAndImmutableTerminal(t *testing.T) {
	service, baseFake, _ := admittedExecutionForWorker(t, "turn-stop-late")
	fake := &deliveryAwareRuntimeFake{fakeExecutionRuntimeV2: *baseFake}
	service.runtimeClient = fake
	fake.admission = &rxBot.ExecutionAdmissionResponseV2{
		SchemaVersion: 2, ExecutionID: "turn-stop-late", RunID: "run-worker-1",
		AgentSlug: "chat", Status: "running", SupervisorRevision: 1,
	}
	if _, err := service.DispatchExecutionOutboxOnce(context.Background(), "dispatcher-1"); err != nil {
		t.Fatal(err)
	}
	initialProjection, _ := json.Marshal(rxBot.ExecutionProjectionV2{
		SchemaVersion: 2, ExecutionID: "turn-stop-late", RunID: "run-worker-1",
		Status: "succeeded", DeliveryView: sampleOwnerDeliveryViewV2(true, true, false),
	})
	if err := model.DB(context.Background()).Model(&model.QuestionAgentExecutionAdmission{}).
		Where("execution_id = ?", "turn-stop-late").
		Updates(map[string]any{"projection_json": string(initialProjection), "terminal_status": "succeeded"}).Error; err != nil {
		t.Fatal(err)
	}

	// Outsider is rejected with ErrExecutionRunOwnership and zero Bot calls.
	if _, err := service.StopExecutionPendingLateDeliveryV2(context.Background(), "mallory", "turn-stop-late", rxBot.ExecutionStopLateDeliveryRequestV2{
		StopPendingLateDelivery: true,
	}); !errors.Is(err, ErrExecutionRunOwnership) {
		t.Fatalf("outsider err = %v, want ErrExecutionRunOwnership", err)
	}
	if len(fake.stopCalls) != 0 {
		t.Fatalf("outsider reached Bot %d times", len(fake.stopCalls))
	}

	// Owner succeeds and updates cached delivery_view without altering terminal_status.
	fake.stopResp = &rxBot.ExecutionStopLateDeliveryResponseV2{
		SchemaVersion:              2,
		ExecutionID:                "turn-stop-late",
		RunID:                      "run-worker-1",
		PendingLateDeliveryStopped: true,
		StopPendingLateDeliveryAt:  "2026-12-25T12:10:00Z",
		DeliveryView:               sampleOwnerDeliveryViewV2(true, true, true),
	}
	resp, err := service.StopExecutionPendingLateDeliveryV2(context.Background(), "alice", "turn-stop-late", rxBot.ExecutionStopLateDeliveryRequestV2{
		StopPendingLateDelivery: true,
		Reason:                  "done",
	})
	if err != nil {
		t.Fatalf("owner StopExecutionPendingLateDeliveryV2: %v", err)
	}
	if !resp.PendingLateDeliveryStopped || len(fake.stopOwners) != 1 || fake.stopOwners[0] != "alice" {
		t.Fatalf("unexpected stop result: resp=%+v owners=%v", resp, fake.stopOwners)
	}
	var row model.QuestionAgentExecutionAdmission
	if err := model.DB(context.Background()).Where("execution_id = ?", "turn-stop-late").Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.TerminalStatus == nil || *row.TerminalStatus != "succeeded" {
		t.Fatalf("terminal_status mutated: %v", row.TerminalStatus)
	}
	cached := admissionSnapshot(&executionAdmission{
		ExecutionID: row.ExecutionID, Status: row.Status, ProjectionJSON: row.ProjectionJSON,
	})
	if cached.DeliveryView == nil || !cached.DeliveryView.PendingLateDeliveryStopped {
		t.Fatalf("cached DeliveryView not updated with pending_late_delivery_stopped: %+v", cached.DeliveryView)
	}
}

func TestBotArgumentsForCommandForwardsValidatedDeliveryControls(t *testing.T) {
	cmd := canonicalMessageExecutionCommand{
		OwnerRef:           "alice",
		ExecutionID:        "turn-dc-args",
		AgentSlug:          "analyst",
		Mode:               "expert",
		Query:              "Recompute table",
		Locale:             "en-US",
		UserMessageID:      "msg-u",
		AssistantMessageID: "msg-a",
		DeliveryControls: &rxBot.DeliveryControlsRequest{
			Recompute:      true,
			ReferenceIDs:   []string{"file-1"},
			ConfirmationID: "confirm-9",
		},
	}
	args, err := botArgumentsForCommand(cmd)
	if err != nil {
		t.Fatalf("botArgumentsForCommand: %v", err)
	}
	dc, ok := args["delivery_controls"].(*rxBot.DeliveryControlsRequest)
	if !ok || dc == nil || !dc.Recompute || len(dc.ReferenceIDs) != 1 || dc.ReferenceIDs[0] != "file-1" || dc.ConfirmationID != "confirm-9" {
		t.Fatalf("unexpected delivery_controls in args: %#v", args["delivery_controls"])
	}
}
