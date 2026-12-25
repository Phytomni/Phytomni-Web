package api_service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	rxBot "phytomni-server/external/bot"
)

func testGenomeFormalFile() rxBot.GenomeDeliveryFile {
	ts := int64(1735000100)
	return rxBot.GenomeDeliveryFile{
		FileID:            "file-formal-1",
		Name:              "summary.csv",
		Item:              "table",
		Category:          "formal",
		GroupID:           "grp-formal-1",
		SourceExecutionID: "exec-gd-1",
		SourceAttemptSeq:  1,
		ContentDigest:     "sha256:" + strings.Repeat("a", 64),
		LogicalVersion:    1,
		FileVersion:       1,
		EffectiveAt:       &ts,
		Target:            "web",
		OwnerReadable:     true,
		Visible:           true,
		Downloadable:      true,
	}
}

func testGenomeSuppGroup() rxBot.GenomeDeliveryGroup {
	ts := int64(1735000900)
	return rxBot.GenomeDeliveryGroup{
		GroupID:           "grp-supp-1",
		Category:          "supplemental",
		SourceExecutionID: "exec-gd-1",
		SourceAttemptSeq:  2,
		GroupRevision:     1,
		Target:            "web",
		EffectiveAt:       &ts,
		DeliveredLate:     true,
		LinkedLate:        true,
		Files: []rxBot.GenomeDeliveryFile{{
			FileID:            "file-supp-1",
			Name:              "late-report.md",
			Item:              "report",
			Category:          "supplemental",
			GroupID:           "grp-supp-1",
			SourceExecutionID: "exec-gd-1",
			SourceAttemptSeq:  2,
			ContentDigest:     "sha256:" + strings.Repeat("b", 64),
			LogicalVersion:    1,
			FileVersion:       1,
			EffectiveAt:       &ts,
			DeliveredLate:     true,
			Target:            "web",
			OwnerReadable:     true,
			Visible:           true,
			Downloadable:      true,
		}},
		CompatibilityNote: "late_supplement",
	}
}

func TestProjectionDeliveryOutcomeV2GenomeDeliveryAntiConflation(t *testing.T) {
	succeededTerminal := &rxBot.ExecutionTerminalV2{Status: "succeeded", EventID: "evt-term", ResultRevision: 1}
	msgComplete := &projectedMessageContent{Complete: true, Text: "done"}

	cases := []struct {
		name           string
		trackingHealth string
		terminal       *rxBot.ExecutionTerminalV2
		dv             *rxBot.GenomeDeliveryView
		wantOutcome    string
		wantCode       string
	}{
		{
			name:           "outsider_denied maps to failed",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         false,
				AccessScope:        "denied",
				Surface:            "polling",
				RunID:              "run-1",
				OriginalRunStatus:  "hidden",
				HistoricalService:  "unknown",
				Service:            "unknown",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "unknown", Delivery: "none", Service: "unknown", Goal: "unknown", Reproduction: "unverified", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
				RejectionReasons:   []string{"unauthorized_actor"},
			},
			wantOutcome: ReliabilityDeliveryFailed,
			wantCode:    "unauthorized_actor",
		},
		{
			name:           "retracted maps to failed",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-retracted",
				OriginalRunStatus:  "succeeded",
				HistoricalService:  "success",
				Service:            "success",
				Retracted:          true,
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: "missing", Service: "success", Goal: "unmet", Reproduction: "not_promised", Reuse: "invalidated"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryFailed,
			wantCode:    "delivery_retracted",
		},
		{
			name:           "partial_formal_with_late_supplement never maps to ready even with succeeded terminal",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-partial-late",
				OriginalRunStatus:  "failed",
				Files:              []rxBot.GenomeDeliveryFile{testGenomeFormalFile()},
				FormalFiles:        []rxBot.GenomeDeliveryFile{testGenomeFormalFile()},
				Supplements:        []rxBot.GenomeDeliveryGroup{testGenomeSuppGroup()},
				FormalMissing:      []string{"report"},
				Late:               true,
				Complete:           false,
				BotReady:           true,
				WebOwnerReadable:   true,
				HistoricalService:  "failed",
				Service:            "failed",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "failed", Delivery: "late_supplemented", Service: "failed", Goal: "unmet", Reproduction: "incomplete", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{Incomplete: true},
			},
			wantOutcome: ReliabilityDeliveryFailed,
			wantCode:    "formal_deliverables_missing",
		},
		{
			name:           "partial formal missing without failure status maps to degraded, never ready",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-partial-degraded",
				OriginalRunStatus:  "partial",
				Supplements:        []rxBot.GenomeDeliveryGroup{testGenomeSuppGroup()},
				FormalMissing:      []string{"report"},
				Complete:           false,
				BotReady:           true,
				WebOwnerReadable:   true,
				HistoricalService:  "partial",
				Service:            "partial",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "partial", Delivery: "late_supplemented", Service: "partial", Goal: "unmet", Reproduction: "incomplete", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{Incomplete: true},
			},
			wantOutcome: ReliabilityDeliveryDegraded,
			wantCode:    "formal_deliverables_missing",
		},
		{
			name:           "bot_ready_not_web_success maps to pending when healthy",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-bot-only",
				OriginalRunStatus:  "succeeded",
				Complete:           false,
				BotReady:           true,
				WebOwnerReadable:   false,
				HistoricalService:  "unknown",
				Service:            "unknown",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: "partial", Service: "unknown", Goal: "unmet", Reproduction: "not_promised", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryPending,
			wantCode:    "web_owner_readback_pending",
		},
		{
			name:           "bot_ready_not_web_success maps to degraded when tracking degraded",
			trackingHealth: "degraded",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-bot-only-degraded",
				OriginalRunStatus:  "succeeded",
				Complete:           false,
				BotReady:           true,
				WebOwnerReadable:   false,
				HistoricalService:  "unknown",
				Service:            "unknown",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: "partial", Service: "unknown", Goal: "unmet", Reproduction: "not_promised", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryDegraded,
			wantCode:    "web_owner_readback_pending",
		},
		{
			name:           "bot_ready_not_web_success maps to failed when web delivery closed failed",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-bot-only-failed",
				OriginalRunStatus:  "succeeded",
				Complete:           false,
				BotReady:           true,
				WebOwnerReadable:   false,
				HistoricalService:  "failed",
				Service:            "failed",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: "partial", Service: "failed", Goal: "unmet", Reproduction: "not_promised", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryFailed,
			wantCode:    "web_owner_readback_failed",
		},
		{
			name:           "post_delivery_key_evidence_correction keeps delivery ready while goal/reuse stay independent",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-corrected",
				OriginalRunStatus:  "succeeded",
				Complete:           true,
				BotReady:           true,
				WebOwnerReadable:   true,
				HistoricalService:  "success",
				Service:            "success",
				CurrentGoalMet:     false,
				Reusable:           false,
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: "complete", Service: "success", Goal: "unmet", Reproduction: "complete", Reuse: "invalidated"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryReady,
			wantCode:    "",
		},
		{
			name:           "delegated_file_only stays pending without owner readback completeness",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "delegated_file",
				Surface:            "download",
				RunID:              "run-delegated",
				OriginalRunStatus:  "hidden",
				Complete:           false,
				WebOwnerReadable:   false,
				HistoricalService:  "unknown",
				Service:            "unknown",
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "unknown", Delivery: "delegated_partial", Service: "unknown", Goal: "unknown", Reproduction: "unverified", Reuse: "ineligible"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryPending,
			wantCode:    "",
		},
		{
			name:           "unconfirmed_consumer_downgraded never maps to ready",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractVersion:  rxBot.GenomeDeliveryLegacyVersion,
				ContractMode:     rxBot.GenomeDeliveryModeLegacyReadonly,
				Authorized:       true,
				RunID:            "run-downgraded",
				Status:           "succeeded",
				Service:          "success",
				Complete:         true,
				FormalMissing:    []string{},
				Reusable:         false,
				RejectionReasons: []string{"consumer_unconfirmed"},
			},
			wantOutcome: ReliabilityDeliveryDegraded,
			wantCode:    "legacy_readonly_delivery",
		},
		{
			name:           "legacy_pre_isolation_readonly owner readable complete maps to ready",
			trackingHealth: "healthy",
			terminal:       succeededTerminal,
			dv: &rxBot.GenomeDeliveryView{
				ContractName:       rxBot.GenomeDeliveryContractName,
				ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
				ContractVersion:    rxBot.GenomeDeliveryContractVersion,
				ContractMode:       rxBot.GenomeDeliveryModeV2,
				Authorized:         true,
				AccessScope:        "owner",
				Surface:            "polling",
				RunID:              "run-legacy",
				OriginalRunStatus:  "succeeded",
				Complete:           true,
				BotReady:           true,
				WebOwnerReadable:   true,
				HistoricalService:  "success",
				Service:            "success",
				LegacyRecord:       true,
				Reusable:           false,
				Axes:               &rxBot.GenomeDeliveryAxes{Execution: "succeeded", Delivery: "complete", Service: "success", Goal: "met", Reproduction: "not_promised", Reuse: "historical_only"},
				ReproductionDiff:   &rxBot.GenomeDeliveryReproductionDiff{},
			},
			wantOutcome: ReliabilityDeliveryReady,
			wantCode:    "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := &rxBot.ExecutionProjectionV2{
				SchemaVersion:  2,
				ExecutionID:    "exec-test",
				Status:         "succeeded",
				TrackingHealth: tc.trackingHealth,
				Terminal:       tc.terminal,
				DeliveryView:   tc.dv,
			}
			gotOutcome, gotCode := projectionDeliveryOutcomeV2(snap, msgComplete, true)
			if gotOutcome != tc.wantOutcome || gotCode != tc.wantCode {
				t.Fatalf("projectionDeliveryOutcomeV2() = (%q, %q), want (%q, %q)", gotOutcome, gotCode, tc.wantOutcome, tc.wantCode)
			}
		})
	}
}

func TestWebExecutionSnapshotV2DeliveryViewCacheRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	dv := &rxBot.GenomeDeliveryView{
		ContractName:       rxBot.GenomeDeliveryContractName,
		ContractGeneration: rxBot.GenomeDeliveryContractGeneration,
		ContractVersion:    rxBot.GenomeDeliveryContractVersion,
		ContractMode:       rxBot.GenomeDeliveryModeV2,
		Authorized:         true,
		AccessScope:        "owner",
		Surface:            "polling",
		RunID:              "run-cache-1",
		OriginalRunStatus:  "failed",
		Files:              []rxBot.GenomeDeliveryFile{testGenomeFormalFile()},
		FormalFiles:        []rxBot.GenomeDeliveryFile{testGenomeFormalFile()},
		FormalGroups: []rxBot.GenomeDeliveryGroup{{
			GroupID:           "grp-formal-1",
			Category:          "formal",
			SourceExecutionID: "exec-gd-1",
			SourceAttemptSeq:  1,
			GroupRevision:     1,
			Target:            "web",
			Files:             []rxBot.GenomeDeliveryFile{testGenomeFormalFile()},
		}},
		Supplements:       []rxBot.GenomeDeliveryGroup{testGenomeSuppGroup()},
		FormalMissing:     []string{"report"},
		Late:              true,
		Complete:          false,
		BotReady:          true,
		WebOwnerReadable:  true,
		HistoricalService: "failed",
		Service:           "failed",
		Axes: &rxBot.GenomeDeliveryAxes{
			Execution:    "failed",
			Delivery:     "late_supplemented",
			Service:      "failed",
			Goal:         "unmet",
			Reproduction: "incomplete",
			Reuse:        "ineligible",
		},
		ReproductionDiff: &rxBot.GenomeDeliveryReproductionDiff{Incomplete: true},
		CanControl:       true,
		CanDownload:      true,
	}

	proj := rxBot.ExecutionProjectionV2{
		SchemaVersion:  2,
		ExecutionID:    "turn-cache-1",
		RunID:          "run-cache-1",
		AgentSlug:      "deep_genome",
		Status:         "failed",
		LatestSeq:      5,
		TrackingHealth: "healthy",
		DeliveryView:   dv,
	}
	encoded, err := json.Marshal(proj)
	if err != nil {
		t.Fatalf("marshal projection: %v", err)
	}

	admission := &executionAdmission{
		ExecutionID:      "turn-cache-1",
		Status:           "failed",
		LatestCursor:     5,
		TrackingHealth:   "healthy",
		ProjectionJSON:   string(encoded),
		LastBotContactAt: &now,
	}

	cached := admissionSnapshot(admission)
	if cached.DeliveryView == nil {
		t.Fatal("cached WebExecutionSnapshotV2 lost DeliveryView")
	}
	if cached.DeliveryView.RunID != "run-cache-1" ||
		len(cached.DeliveryView.FormalGroups) != 1 ||
		len(cached.DeliveryView.Supplements) != 1 ||
		len(cached.DeliveryView.FormalMissing) != 1 ||
		cached.DeliveryView.Complete {
		t.Fatalf("cached DeliveryView drifted: %+v", cached.DeliveryView)
	}

	wire, err := json.Marshal(cached)
	if err != nil {
		t.Fatalf("marshal WebExecutionSnapshotV2: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatalf("unmarshal WebExecutionSnapshotV2 wire: %v", err)
	}
	if _, err := rxBot.DecodeGenomeDeliveryView(decoded["delivery_view"]); err != nil {
		t.Fatalf("WebExecutionSnapshotV2 wire delivery_view failed strict decode: %v", err)
	}

	// Corrupted cached delivery_view (legacy_record && reusable) must fail closed.
	corrupted := *dv
	corrupted.LegacyRecord = true
	corrupted.Reusable = true
	corrupted.FormalMissing = []string{}
	corrupted.Supplements = []rxBot.GenomeDeliveryGroup{}
	corrupted.Complete = true
	proj.DeliveryView = &corrupted
	corruptedJSON, _ := json.Marshal(proj)
	badAdmission := &executionAdmission{
		ExecutionID:    "turn-cache-bad",
		Status:         "succeeded",
		TrackingHealth: "healthy",
		ProjectionJSON: string(corruptedJSON),
	}
	badSnap := admissionSnapshot(badAdmission)
	if badSnap.DeliveryView != nil || badSnap.TrackingHealth != "contract_degraded" {
		t.Fatalf("corrupted cached DeliveryView did not fail closed: dv=%#v health=%q", badSnap.DeliveryView, badSnap.TrackingHealth)
	}

	// Cached raw JSON containing a forbidden private key inside delivery_view must also fail closed.
	var rawObj map[string]any
	if err := json.Unmarshal(encoded, &rawObj); err != nil {
		t.Fatalf("unmarshal encoded projection: %v", err)
	}
	dvObj, ok := rawObj["delivery_view"].(map[string]any)
	if !ok {
		t.Fatalf("expected delivery_view map in encoded projection")
	}
	dvObj["owner_secret"] = "leak"
	forbiddenJSON, _ := json.Marshal(rawObj)
	forbiddenAdmission := &executionAdmission{
		ExecutionID:    "turn-cache-forbidden",
		Status:         "succeeded",
		TrackingHealth: "healthy",
		ProjectionJSON: string(forbiddenJSON),
	}
	forbiddenSnap := admissionSnapshot(forbiddenAdmission)
	if forbiddenSnap.DeliveryView != nil || forbiddenSnap.TrackingHealth != "contract_degraded" {
		t.Fatalf("forbidden cached DeliveryView did not fail closed: dv=%#v health=%q", forbiddenSnap.DeliveryView, forbiddenSnap.TrackingHealth)
	}
}
