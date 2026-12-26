package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func int64Ptr(v int64) *int64 { return &v }
func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func sampleFormalFile(id, name, item string) GenomeDeliveryFile {
	return GenomeDeliveryFile{
		FileID:            id,
		Name:              name,
		Item:              item,
		Category:          "formal",
		GroupID:           "grp-formal-1",
		SourceExecutionID: "exec-genome-1",
		SourceAttemptSeq:  1,
		ContentDigest:     "sha256:" + strings.Repeat("a", 64),
		LogicalVersion:    1,
		FileVersion:       1,
		EffectiveAt:       int64Ptr(1735000100),
		DeliveredLate:     false,
		Target:            "web",
		OwnerReadable:     true,
		Visible:           true,
		Downloadable:      true,
		Invalidated:       false,
		HistoricalBasis:   false,
		LegacyRecord:      false,
		CompatibilityNote: nil,
	}
}

func sampleSupplementalFile(id, name, item string) GenomeDeliveryFile {
	return GenomeDeliveryFile{
		FileID:            id,
		Name:              name,
		Item:              item,
		Category:          "supplemental",
		GroupID:           "grp-supp-1",
		SourceExecutionID: "exec-genome-1",
		SourceAttemptSeq:  2,
		ContentDigest:     "sha256:" + strings.Repeat("b", 64),
		LogicalVersion:    1,
		FileVersion:       1,
		EffectiveAt:       int64Ptr(1735000900),
		DeliveredLate:     true,
		Target:            "web",
		OwnerReadable:     true,
		Visible:           true,
		Downloadable:      true,
		Invalidated:       false,
		HistoricalBasis:   false,
		LegacyRecord:      false,
		CompatibilityNote: strPtr("late_supplement"),
	}
}

func deliveryCaseFixtures() map[string]GenomeDeliveryView {
	formalTable := sampleFormalFile("file-table-1", "summary.csv", "table")
	formalFigure := sampleFormalFile("file-fig-1", "heatmap.png", "figure")
	formalReport := sampleFormalFile("file-rep-1", "report.md", "report")
	suppReport := sampleSupplementalFile("file-supp-1", "late-report.md", "report")

	formalPartialGroup := GenomeDeliveryGroup{
		GroupID:           "grp-formal-1",
		Category:          "formal",
		SourceExecutionID: "exec-genome-1",
		SourceAttemptSeq:  1,
		GroupRevision:     1,
		Target:            "web",
		EffectiveAt:       int64Ptr(1735000100),
		Files:             []GenomeDeliveryFile{formalTable, formalFigure},
		CompatibilityNote: "verified",
	}
	formalFullGroup := GenomeDeliveryGroup{
		GroupID:           "grp-formal-1",
		Category:          "formal",
		SourceExecutionID: "exec-genome-1",
		SourceAttemptSeq:  1,
		GroupRevision:     1,
		Target:            "web",
		EffectiveAt:       int64Ptr(1735000100),
		Files:             []GenomeDeliveryFile{formalTable, formalFigure, formalReport},
		CompatibilityNote: "verified",
	}
	suppGroup := GenomeDeliveryGroup{
		GroupID:           "grp-supp-1",
		Category:          "supplemental",
		SourceExecutionID: "exec-genome-1",
		SourceAttemptSeq:  2,
		GroupRevision:     1,
		Target:            "web",
		EffectiveAt:       int64Ptr(1735000900),
		DeliveredLate:     true,
		LinkedLate:        true,
		Files:             []GenomeDeliveryFile{suppReport},
		CompatibilityNote: "late_supplement",
		ScopeNote:         "late supplemental report does not fill formal gap",
	}

	return map[string]GenomeDeliveryView{
		"outsider_denied": {
			ContractName:        GenomeDeliveryContractName,
			ContractGeneration:  GenomeDeliveryContractGeneration,
			ContractVersion:     GenomeDeliveryContractVersion,
			ContractMode:        GenomeDeliveryModeV2,
			Authorized:          false,
			AccessScope:         "denied",
			Surface:             "polling",
			RunID:               "run-outsider-1",
			OriginalRunStatus:   "hidden",
			Files:               []GenomeDeliveryFile{},
			FormalFiles:         []GenomeDeliveryFile{},
			FormalGroups:        []GenomeDeliveryGroup{},
			Supplements:         []GenomeDeliveryGroup{},
			FormalMissing:       []string{},
			OptionalMissing:     []string{},
			Candidates:          []GenomeDeliveryCandidate{},
			ActualDeliveryTimes: map[string]*int64{},
			HistoricalService:   "unknown",
			Service:             "unknown",
			Reusable:            false,
			ReusableReason:      "unauthorized",
			Axes: &GenomeDeliveryAxes{
				Execution:    "unknown",
				Delivery:     "none",
				Service:      "unknown",
				Goal:         "unknown",
				Reproduction: "unverified",
				Reuse:        "ineligible",
			},
			HistoricalBasis:  []string{},
			ReproductionDiff: &GenomeDeliveryReproductionDiff{},
			ControlIntents:   []GenomeDeliveryControlIntent{},
			RejectionReasons: []string{"unauthorized_actor"},
		},
		"partial_formal_with_late_supplement": {
			ContractName:       GenomeDeliveryContractName,
			ContractGeneration: GenomeDeliveryContractGeneration,
			ContractVersion:    GenomeDeliveryContractVersion,
			ContractMode:       GenomeDeliveryModeV2,
			Authorized:         true,
			AccessScope:        "owner",
			Surface:            "polling",
			RunID:              "run-partial-late-1",
			OriginalRunStatus:  "failed",
			Files:              []GenomeDeliveryFile{formalTable, formalFigure},
			FormalFiles:        []GenomeDeliveryFile{formalTable, formalFigure},
			FormalGroups:       []GenomeDeliveryGroup{formalPartialGroup},
			Supplements:        []GenomeDeliveryGroup{suppGroup},
			FormalMissing:      []string{"report"},
			OptionalMissing:    []string{},
			Candidates:         []GenomeDeliveryCandidate{},
			Late:               true,
			Complete:           false,
			ActualDeliveryTimes: map[string]*int64{
				"grp-formal-1": int64Ptr(1735000100),
				"grp-supp-1":   int64Ptr(1735000900),
			},
			ParentDeadlineUTC: int64Ptr(1735000500),
			BotReady:          true,
			WebOwnerReadable:  true,
			HistoricalService: "failed",
			Service:           "failed",
			CurrentGoalMet:    false,
			Reusable:          false,
			ReusableReason:    "formal_incomplete",
			Axes: &GenomeDeliveryAxes{
				Execution:    "failed",
				Delivery:     "late_supplemented",
				Service:      "failed",
				Goal:         "unmet",
				Reproduction: "incomplete",
				Reuse:        "ineligible",
			},
			HistoricalBasis: []string{},
			ReproductionDiff: &GenomeDeliveryReproductionDiff{
				PromisedItems: []string{"figure", "report", "table"},
				ProvidedItems: []string{"figure", "table"},
				MissingItems:  []string{"report"},
				Substitutions: []string{},
				Incomplete:    true,
			},
			LateDeliveryEligible: true,
			CanControl:           true,
			CanDownload:          true,
			ControlIntents:       []GenomeDeliveryControlIntent{},
			RejectionReasons:     []string{},
		},
		"post_delivery_key_evidence_correction": {
			ContractName:       GenomeDeliveryContractName,
			ContractGeneration: GenomeDeliveryContractGeneration,
			ContractVersion:    GenomeDeliveryContractVersion,
			ContractMode:       GenomeDeliveryModeV2,
			Authorized:         true,
			AccessScope:        "owner",
			Surface:            "polling",
			RunID:              "run-corrected-1",
			OriginalRunStatus:  "succeeded",
			Files:              []GenomeDeliveryFile{formalTable, formalFigure, formalReport},
			FormalFiles:        []GenomeDeliveryFile{formalTable, formalFigure, formalReport},
			FormalGroups:       []GenomeDeliveryGroup{formalFullGroup},
			Supplements:        []GenomeDeliveryGroup{},
			FormalMissing:      []string{},
			OptionalMissing:    []string{},
			Candidates:         []GenomeDeliveryCandidate{},
			Complete:           true,
			ActualDeliveryTimes: map[string]*int64{
				"grp-formal-1": int64Ptr(1735000100),
			},
			BotReady:          true,
			WebOwnerReadable:  true,
			HistoricalService: "success",
			Service:           "success",
			CurrentGoalMet:    false,
			Reusable:          false,
			ReusableReason:    "key_evidence_corrected",
			Axes: &GenomeDeliveryAxes{
				Execution:    "succeeded",
				Delivery:     "complete",
				Service:      "success",
				Goal:         "unmet",
				Reproduction: "complete",
				Reuse:        "invalidated",
			},
			HistoricalBasis: []string{"evidence-corr-42"},
			ReproductionDiff: &GenomeDeliveryReproductionDiff{
				PromisedItems: []string{"figure", "report", "table"},
				ProvidedItems: []string{"figure", "report", "table"},
				MissingItems:  []string{},
				Substitutions: []string{},
				Incomplete:    false,
			},
			CurrentWorkReportVersion: intPtr(2),
			SingleRunReportRevision:  1,
			CanControl:               true,
			CanDownload:              true,
			ControlIntents:           []GenomeDeliveryControlIntent{},
			RejectionReasons:         []string{"key_evidence_corrected"},
		},
		"delegated_file_only": {
			ContractName:       GenomeDeliveryContractName,
			ContractGeneration: GenomeDeliveryContractGeneration,
			ContractVersion:    GenomeDeliveryContractVersion,
			ContractMode:       GenomeDeliveryModeV2,
			Authorized:         true,
			AccessScope:        "delegated_file",
			Surface:            "download",
			RunID:              "run-delegated-1",
			OriginalRunStatus:  "hidden",
			Files:              []GenomeDeliveryFile{formalTable},
			FormalFiles:        []GenomeDeliveryFile{formalTable},
			FormalGroups: []GenomeDeliveryGroup{{
				GroupID:           "grp-formal-1",
				Category:          "formal",
				SourceExecutionID: "exec-genome-1",
				SourceAttemptSeq:  1,
				GroupRevision:     1,
				Target:            "web",
				EffectiveAt:       int64Ptr(1735000100),
				Files:             []GenomeDeliveryFile{formalTable},
				CompatibilityNote: "verified",
			}},
			Supplements:         []GenomeDeliveryGroup{},
			FormalMissing:       []string{},
			OptionalMissing:     []string{},
			Candidates:          []GenomeDeliveryCandidate{},
			Complete:            false,
			ActualDeliveryTimes: map[string]*int64{"grp-formal-1": int64Ptr(1735000100)},
			HistoricalService:   "unknown",
			Service:             "unknown",
			CurrentGoalMet:      false,
			Reusable:            false,
			ReusableReason:      "delegated_access_not_reusable",
			Axes: &GenomeDeliveryAxes{
				Execution:    "unknown",
				Delivery:     "delegated_partial",
				Service:      "unknown",
				Goal:         "unknown",
				Reproduction: "unverified",
				Reuse:        "ineligible",
			},
			HistoricalBasis:  []string{},
			ReproductionDiff: &GenomeDeliveryReproductionDiff{},
			CanControl:       false,
			CanDownload:      true,
			ControlIntents:   []GenomeDeliveryControlIntent{},
			RejectionReasons: []string{},
		},
		"bot_ready_not_web_success": {
			ContractName:       GenomeDeliveryContractName,
			ContractGeneration: GenomeDeliveryContractGeneration,
			ContractVersion:    GenomeDeliveryContractVersion,
			ContractMode:       GenomeDeliveryModeV2,
			Authorized:         true,
			AccessScope:        "owner",
			Surface:            "polling",
			RunID:              "run-bot-only-1",
			OriginalRunStatus:  "succeeded",
			Files:              []GenomeDeliveryFile{formalTable},
			FormalFiles:        []GenomeDeliveryFile{formalTable},
			FormalGroups: []GenomeDeliveryGroup{{
				GroupID:           "grp-formal-1",
				Category:          "formal",
				SourceExecutionID: "exec-genome-1",
				SourceAttemptSeq:  1,
				GroupRevision:     1,
				Target:            "bot",
				Files:             []GenomeDeliveryFile{formalTable},
				CompatibilityNote: "bot_staged",
			}},
			Supplements:         []GenomeDeliveryGroup{},
			FormalMissing:       []string{},
			OptionalMissing:     []string{},
			Candidates:          []GenomeDeliveryCandidate{},
			Complete:            false,
			ActualDeliveryTimes: map[string]*int64{"grp-formal-1": nil},
			BotReady:            true,
			WebOwnerReadable:    false,
			HistoricalService:   "unknown",
			Service:             "unknown",
			CurrentGoalMet:      false,
			Reusable:            false,
			ReusableReason:      "formal_incomplete",
			Axes: &GenomeDeliveryAxes{
				Execution:    "succeeded",
				Delivery:     "partial",
				Service:      "unknown",
				Goal:         "unmet",
				Reproduction: "not_promised",
				Reuse:        "ineligible",
			},
			HistoricalBasis:  []string{},
			ReproductionDiff: &GenomeDeliveryReproductionDiff{},
			CanControl:       true,
			CanDownload:      false,
			ControlIntents:   []GenomeDeliveryControlIntent{},
			RejectionReasons: []string{},
		},
		"unconfirmed_consumer_downgraded": {
			ContractVersion:  GenomeDeliveryLegacyVersion,
			ContractMode:     GenomeDeliveryModeLegacyReadonly,
			Authorized:       true,
			RunID:            "run-downgraded-1",
			Status:           "failed",
			Service:          "failed",
			Complete:         false,
			FormalMissing:    []string{"report"},
			Reusable:         false,
			RejectionReasons: []string{"consumer_unconfirmed"},
		},
		"legacy_pre_isolation_readonly": {
			ContractName:       GenomeDeliveryContractName,
			ContractGeneration: GenomeDeliveryContractGeneration,
			ContractVersion:    GenomeDeliveryContractVersion,
			ContractMode:       GenomeDeliveryModeV2,
			Authorized:         true,
			AccessScope:        "owner",
			Surface:            "polling",
			RunID:              "run-legacy-1",
			OriginalRunStatus:  "succeeded",
			Files:              []GenomeDeliveryFile{formalTable, formalFigure, formalReport},
			FormalFiles:        []GenomeDeliveryFile{formalTable, formalFigure, formalReport},
			FormalGroups:       []GenomeDeliveryGroup{formalFullGroup},
			Supplements:        []GenomeDeliveryGroup{},
			FormalMissing:      []string{},
			OptionalMissing:    []string{},
			Candidates:         []GenomeDeliveryCandidate{},
			Complete:           true,
			ActualDeliveryTimes: map[string]*int64{
				"grp-formal-1": int64Ptr(1735000100),
			},
			BotReady:          true,
			WebOwnerReadable:  true,
			HistoricalService: "success",
			Service:           "success",
			CurrentGoalMet:    true,
			Reusable:          false,
			ReusableReason:    "legacy_environment_not_reusable",
			Axes: &GenomeDeliveryAxes{
				Execution:    "succeeded",
				Delivery:     "complete",
				Service:      "success",
				Goal:         "met",
				Reproduction: "not_promised",
				Reuse:        "historical_only",
			},
			HistoricalBasis:  []string{},
			ReproductionDiff: &GenomeDeliveryReproductionDiff{},
			LegacyRecord:     true,
			CanControl:       true,
			CanDownload:      true,
			ControlIntents:   []GenomeDeliveryControlIntent{},
			RejectionReasons: []string{},
		},
	}
}

func TestGenomeDeliverySevenContractCasesRoundTrip(t *testing.T) {
	fixtures := deliveryCaseFixtures()
	if len(fixtures) != 7 {
		t.Fatalf("expected 7 delivery.json fixtures, got %d", len(fixtures))
	}
	for name, fixture := range fixtures {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(fixture)
			if err != nil {
				t.Fatalf("marshal %s: %v", name, err)
			}
			decoded, err := DecodeGenomeDeliveryView(raw)
			if err != nil {
				t.Fatalf("decode %s failed: %v\nraw=%s", name, err, string(raw))
			}
			if decoded.ContractMode != fixture.ContractMode || decoded.RunID != fixture.RunID {
				t.Fatalf("round-trip mismatch: got %+v", decoded)
			}
			if name == "unconfirmed_consumer_downgraded" {
				var obj map[string]any
				if err := json.Unmarshal(raw, &obj); err != nil {
					t.Fatalf("unmarshal legacy_readonly map: %v", err)
				}
				if len(obj) != 10 {
					t.Fatalf("legacy_readonly emitted %d keys, want exact 10: %s", len(obj), string(raw))
				}
				if _, hasAxes := obj["axes"]; hasAxes {
					t.Fatalf("legacy_readonly leaked v2 field axes: %s", string(raw))
				}
			}
		})
	}
}

func TestGenomeDeliveryRejectsAll25ForbiddenPrivateKeys(t *testing.T) {
	forbiddenKeys := []string{
		"__parent_id",
		"agent_thread_id",
		"attempts_claimed",
		"auth_generation",
		"capability_token",
		"claim_generation",
		"claim_worker_id",
		"conversation_messages",
		"delivery_internal",
		"internal_db_key",
		"inventory_ref",
		"last_error_code",
		"lease_token",
		"maintenance_generation",
		"owner_secret",
		"owner_subject",
		"prebind_proof",
		"prebind_token",
		"private_agent_state",
		"raw_dispatch_key",
		"service_token",
		"staging_path",
		"storage_credential",
		"workspace_path",
		"x_phyto_owner",
	}
	if len(forbiddenKeys) != 25 {
		t.Fatalf("expected 25 forbidden keys, got %d", len(forbiddenKeys))
	}

	base := deliveryCaseFixtures()["legacy_pre_isolation_readonly"]
	baseRaw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range forbiddenKeys {
		t.Run("top_level/"+key, func(t *testing.T) {
			var obj map[string]any
			if err := json.Unmarshal(baseRaw, &obj); err != nil {
				t.Fatal(err)
			}
			obj[key] = "leaked-value"
			mutated, _ := json.Marshal(obj)
			if _, err := DecodeGenomeDeliveryView(mutated); err == nil {
				t.Fatalf("accepted forbidden top-level key %q", key)
			}
		})
		t.Run("actual_delivery_times/"+key, func(t *testing.T) {
			var obj map[string]any
			if err := json.Unmarshal(baseRaw, &obj); err != nil {
				t.Fatal(err)
			}
			obj["actual_delivery_times"] = map[string]any{key: 1735000100}
			mutated, _ := json.Marshal(obj)
			if _, err := DecodeGenomeDeliveryView(mutated); err == nil {
				t.Fatalf("accepted forbidden key %q inside actual_delivery_times", key)
			}
		})
		t.Run("nested_file/"+key, func(t *testing.T) {
			var obj map[string]any
			if err := json.Unmarshal(baseRaw, &obj); err != nil {
				t.Fatal(err)
			}
			groups := obj["formal_groups"].([]any)
			group := groups[0].(map[string]any)
			files := group["files"].([]any)
			files[0].(map[string]any)[key] = "nested-leak"
			mutated, _ := json.Marshal(obj)
			if _, err := DecodeGenomeDeliveryView(mutated); err == nil {
				t.Fatalf("accepted forbidden nested key %q", key)
			}
		})
	}
}

func TestGenomeDeliveryRejectsAntiConflationViolations(t *testing.T) {
	fixtures := deliveryCaseFixtures()

	cases := []struct {
		name   string
		mutate func() GenomeDeliveryView
	}{
		{
			name: "supplemental inside files",
			mutate: func() GenomeDeliveryView {
				v := fixtures["partial_formal_with_late_supplement"]
				v.Files = append(append([]GenomeDeliveryFile{}, v.Files...), sampleSupplementalFile("s1", "supp.md", "report"))
				return v
			},
		},
		{
			name: "supplemental inside formal_files",
			mutate: func() GenomeDeliveryView {
				v := fixtures["partial_formal_with_late_supplement"]
				v.FormalFiles = append(append([]GenomeDeliveryFile{}, v.FormalFiles...), sampleSupplementalFile("s1", "supp.md", "report"))
				return v
			},
		},
		{
			name: "supplemental inside formal_groups",
			mutate: func() GenomeDeliveryView {
				v := fixtures["partial_formal_with_late_supplement"]
				v.FormalGroups = append(append([]GenomeDeliveryGroup{}, v.FormalGroups...), v.Supplements[0])
				return v
			},
		},
		{
			name: "formal inside supplements",
			mutate: func() GenomeDeliveryView {
				v := fixtures["partial_formal_with_late_supplement"]
				v.Supplements = append(append([]GenomeDeliveryGroup{}, v.Supplements...), v.FormalGroups[0])
				return v
			},
		},
		{
			name: "bot_ready without web_owner_readable marked service success",
			mutate: func() GenomeDeliveryView {
				v := fixtures["bot_ready_not_web_success"]
				v.Service = "success"
				return v
			},
		},
		{
			name: "bot_ready without web_owner_readable marked axes.service success",
			mutate: func() GenomeDeliveryView {
				v := fixtures["bot_ready_not_web_success"]
				axes := *v.Axes
				axes.Service = "success"
				v.Axes = &axes
				return v
			},
		},
		{
			name: "bot_ready without web_owner_readable marked complete",
			mutate: func() GenomeDeliveryView {
				v := fixtures["bot_ready_not_web_success"]
				v.Complete = true
				return v
			},
		},
		{
			name: "supplements filling formal_missing marked complete",
			mutate: func() GenomeDeliveryView {
				v := fixtures["partial_formal_with_late_supplement"]
				v.Complete = true
				return v
			},
		},
		{
			name: "legacy_record marked reusable",
			mutate: func() GenomeDeliveryView {
				v := fixtures["legacy_pre_isolation_readonly"]
				v.Reusable = true
				return v
			},
		},
		{
			name: "legacy_readonly marked reusable",
			mutate: func() GenomeDeliveryView {
				v := fixtures["unconfirmed_consumer_downgraded"]
				v.Reusable = true
				return v
			},
		},
		{
			name: "outsider_denied leaks candidate",
			mutate: func() GenomeDeliveryView {
				v := fixtures["outsider_denied"]
				v.Candidates = []GenomeDeliveryCandidate{{
					CandidateID:       "cand-1",
					Item:              "report",
					SourceExecutionID: "exec-1",
					Status:            "pending",
				}}
				return v
			},
		},
		{
			name: "delegated_file leaks control",
			mutate: func() GenomeDeliveryView {
				v := fixtures["delegated_file_only"]
				v.CanControl = true
				return v
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.mutate()
			if err := ValidateGenomeDeliveryView(&v); err == nil {
				t.Fatalf("ValidateGenomeDeliveryView accepted violation %q", tc.name)
			}
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal mutated view: %v", err)
			}
			if _, err := DecodeGenomeDeliveryView(raw); err == nil {
				t.Fatalf("DecodeGenomeDeliveryView accepted violation %q", tc.name)
			}
		})
	}
}

func assertNoDeliveryNegotiationHeaders(t *testing.T, label string, hdr http.Header) {
	t.Helper()
	for _, name := range []string{
		GenomeDeliveryContractHeader,
		GenomeDeliveryConfirmedHeader,
		GenomeDeliveryCapabilitiesHeader,
	} {
		if vals := hdr.Values(name); len(vals) > 0 {
			t.Errorf("%s unexpectedly sent %s = %q", label, name, vals)
		}
	}
}

func assertConfirmedV2DeliveryNegotiationHeaders(t *testing.T, label string, hdr http.Header) {
	t.Helper()
	if got := hdr.Get(GenomeDeliveryContractHeader); got != GenomeDeliveryContractVersion {
		t.Errorf("%s %s = %q, want %q", label, GenomeDeliveryContractHeader, got, GenomeDeliveryContractVersion)
	}
	if got := hdr.Get(GenomeDeliveryConfirmedHeader); got != "true" {
		t.Errorf("%s %s = %q, want true", label, GenomeDeliveryConfirmedHeader, got)
	}
	if got := hdr.Get(GenomeDeliveryCapabilitiesHeader); got != GenomeDeliveryFullCapabilities {
		t.Errorf("%s %s = %q, want %q", label, GenomeDeliveryCapabilitiesHeader, got, GenomeDeliveryFullCapabilities)
	}
}

func TestClientSendsDeliveryNegotiationHeadersOnV2ExecutionRoutes(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "svc-test-token")

	type capturedReq struct {
		path string
		hdr  http.Header
	}
	var captured []capturedReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = append(captured, capturedReq{path: r.URL.Path, hdr: r.Header.Clone()})
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/executions":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-1","run_id":"run-1","agent_slug":"deep_genome","status":"admitted","event_cursor":0,"supervisor_revision":1,"idempotent_replay":false}`))
		case r.URL.Path == "/v2/executions/exec-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-1","agent_slug":"deep_genome","status":"running","latest_seq":1,"output_revision":0,"output_offset":0,"operation_revision":0,"operations":[],"execution_stage":null,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"context_stage":null,"terminal":null}`))
		case r.URL.Path == "/v2/executions/exec-1/targets/artifact/art-1/content":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Disposition", `attachment; filename="out.txt"`)
			_, _ = w.Write([]byte("ok"))
		case r.URL.Path == "/v2/executions/exec-1/events/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(": heartbeat\n\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := newTestClient(srv.URL)
	if _, _, err := client.AdmitExecutionV2(context.Background(), ExecutionAdmissionRequestV2{
		SchemaVersion:      ExecutionRuntimeSchemaV2,
		OwnerRef:           "alice",
		ExecutionID:        "exec-1",
		FingerprintVersion: 1,
		Fingerprint:        strings.Repeat("a", 64),
		AgentSlug:          "deep_genome",
		Arguments:          map[string]any{"query": "check"},
	}); err != nil {
		t.Fatalf("AdmitExecutionV2: %v", err)
	}
	if _, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "exec-1"); err != nil {
		t.Fatalf("GetExecutionSnapshotV2: %v", err)
	}
	body, _, _, err := client.OpenExecutionTargetContentWithQueryV2(
		context.Background(), "alice", "exec-1", "artifact", "art-1", ClaimEvidenceContentQuery{},
	)
	if err != nil {
		t.Fatalf("OpenExecutionTargetContentWithQueryV2: %v", err)
	}
	_ = body.Close()
	stream, _, err := client.OpenExecutionStreamV2(context.Background(), "alice", "exec-1", 0, 0, 0)
	if err != nil {
		t.Fatalf("OpenExecutionStreamV2: %v", err)
	}
	_ = stream.Close()

	if len(captured) != 4 {
		t.Fatalf("captured %d requests, want 4", len(captured))
	}
	for _, req := range captured {
		assertConfirmedV2DeliveryNegotiationHeaders(t, req.path, req.hdr)
	}

	// Verify testable partial/legacy override on V2 execution endpoints.
	captured = nil
	legacyClient := newTestClient(srv.URL)
	legacyClient.deliveryNegotiation = &DeliveryContractNegotiation{
		ContractVersion: GenomeDeliveryLegacyVersion,
		Confirmed:       false,
		Capabilities:    nil,
	}
	if _, _, err := legacyClient.GetExecutionSnapshotV2(context.Background(), "alice", "exec-1"); err != nil {
		t.Fatalf("legacy GetExecutionSnapshotV2: %v", err)
	}
	if len(captured) != 1 ||
		captured[0].hdr.Get(GenomeDeliveryContractHeader) != GenomeDeliveryLegacyVersion ||
		captured[0].hdr.Get(GenomeDeliveryConfirmedHeader) != "false" ||
		captured[0].hdr.Get(GenomeDeliveryCapabilitiesHeader) != "none" {
		t.Fatalf("unexpected legacy headers: %#v", captured)
	}

	// Verify OmitHeaders suppresses delivery negotiation headers on V2 endpoints.
	captured = nil
	omittedClient := newTestClient(srv.URL)
	omittedClient.deliveryNegotiation = &DeliveryContractNegotiation{OmitHeaders: true}
	if _, _, err := omittedClient.GetExecutionSnapshotV2(context.Background(), "alice", "exec-1"); err != nil {
		t.Fatalf("omitted GetExecutionSnapshotV2: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("captured %d omitted requests, want 1", len(captured))
	}
	assertNoDeliveryNegotiationHeaders(t, "omitted "+captured[0].path, captured[0].hdr)
}

func TestClientOmitsDeliveryNegotiationHeadersOnV1Routes(t *testing.T) {
	type capturedReq struct {
		method string
		path   string
		hdr    http.Header
	}
	var captured []capturedReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = append(captured, capturedReq{method: r.Method, path: r.URL.Path, hdr: r.Header.Clone()})
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			var req ChatCompletionRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err == nil && req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"chat-1","choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/runs/run-1/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(": heartbeat\n\n"))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/agents/deep_genome/runs":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_id":"run-1","agent":"deep_genome","status":"running","result":{}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/query/route":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_id":"run-1","agent":"deep_genome","status":"running","result":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/runs":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/runs/run-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_id":"run-1","agent":"deep_genome","status":"running","result":{}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/run-1/cancel":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_id":"run-1","agent":"deep_genome","status":"cancelled","result":{}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/run-1/delivery/retry":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":1,"required":true,"status":"pending","revision":2,"inventory_digest":"` + testArchiveDigest + `","archive":null,"error_code":null,"retryable":false}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/runs/run-1/logs":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_id":"run-1","logs":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/agents":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/claim-evidence/art-1":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="evidence.json"`)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := newTestClient(srv.URL)
	if _, err := client.ChatCompletion(context.Background(), ChatCompletionRequest{Model: "phytomni-chat"}); err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	chatStream, _, err := client.ChatCompletionStreamWithMeta(context.Background(), ChatCompletionRequest{Model: "phytomni-chat"})
	if err != nil {
		t.Fatalf("ChatCompletionStreamWithMeta: %v", err)
	}
	_ = chatStream.Close()
	runStream, _, err := client.RunStreamWithMeta(context.Background(), "run-1", 0)
	if err != nil {
		t.Fatalf("RunStreamWithMeta: %v", err)
	}
	_ = runStream.Close()
	if _, err := client.InvokeAgent(context.Background(), "deep_genome", AgentRunRequest{}); err != nil {
		t.Fatalf("InvokeAgent: %v", err)
	}
	if _, err := client.RouteQuery(context.Background(), RouteQueryRequest{}); err != nil {
		t.Fatalf("RouteQuery: %v", err)
	}
	if _, err := client.ListRuns(context.Background(), "dlg-1"); err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if _, err := client.GetRun(context.Background(), "run-1"); err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if _, err := client.CancelRun(context.Background(), "run-1"); err != nil {
		t.Fatalf("CancelRun: %v", err)
	}
	if _, err := client.RetryRunDelivery(context.Background(), "run-1"); err != nil {
		t.Fatalf("RetryRunDelivery: %v", err)
	}
	if _, err := client.GetRunLogs(context.Background(), "run-1"); err != nil {
		t.Fatalf("GetRunLogs: %v", err)
	}
	if _, err := client.GetAgents(context.Background()); err != nil {
		t.Fatalf("GetAgents: %v", err)
	}
	artifactBody, _, _, err := client.OpenNonV2ClaimEvidenceArtifact(context.Background(), "art-1", ClaimEvidenceContentQuery{})
	if err != nil {
		t.Fatalf("OpenNonV2ClaimEvidenceArtifact: %v", err)
	}
	_ = artifactBody.Close()

	if len(captured) != 12 {
		t.Fatalf("captured %d V1 requests, want 12", len(captured))
	}
	for _, req := range captured {
		assertNoDeliveryNegotiationHeaders(t, req.method+" "+req.path, req.hdr)
	}
}

func TestGetExecutionSnapshotV2DecodesAndValidatesDeliveryView(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "svc-test-token")

	fixtures := deliveryCaseFixtures()
	for _, caseName := range []string{"partial_formal_with_late_supplement", "unconfirmed_consumer_downgraded"} {
		t.Run("valid/"+caseName, func(t *testing.T) {
			dvBytes, err := json.Marshal(fixtures[caseName])
			if err != nil {
				t.Fatal(err)
			}
			body := `{"schema_version":2,"execution_id":"exec-dv","agent_slug":"deep_genome","status":"failed","latest_seq":3,"output_revision":1,"output_offset":10,"operation_revision":1,"operations":[],"execution_stage":null,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"context_stage":null,"terminal":{"status":"failed","event_id":"evt-3","result_revision":1},"delivery_view":` + string(dvBytes) + `}`
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertConfirmedV2DeliveryNegotiationHeaders(t, r.URL.Path, r.Header)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			snap, _, err := newTestClient(srv.URL).GetExecutionSnapshotV2(context.Background(), "alice", "exec-dv")
			if err != nil {
				t.Fatalf("GetExecutionSnapshotV2(%s): %v", caseName, err)
			}
			if snap.DeliveryView == nil || snap.DeliveryView.ContractMode != fixtures[caseName].ContractMode {
				t.Fatalf("DeliveryView = %#v", snap.DeliveryView)
			}
		})
	}

	t.Run("rejects forbidden private key in delivery_view actual_delivery_times", func(t *testing.T) {
		dv := fixtures["legacy_pre_isolation_readonly"]
		dv.ActualDeliveryTimes = map[string]*int64{"lease_token": int64Ptr(1)}
		dvBytes, _ := json.Marshal(dv)
		body := `{"schema_version":2,"execution_id":"exec-dv","agent_slug":"deep_genome","status":"succeeded","latest_seq":3,"output_revision":1,"output_offset":10,"operation_revision":1,"operations":[],"execution_stage":null,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"context_stage":null,"terminal":null,"delivery_view":` + string(dvBytes) + `}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		defer srv.Close()

		if _, _, err := newTestClient(srv.URL).GetExecutionSnapshotV2(context.Background(), "alice", "exec-dv"); err == nil {
			t.Fatal("expected snapshot with forbidden private key in delivery_view to fail closed")
		}
	})
}

func TestRetryRunDeliveryAcceptsOptionalDeliveryViewAndKeepsStrictChecks(t *testing.T) {
	fixtures := deliveryCaseFixtures()

	t.Run("omits v2 negotiation headers on V1 retry route and accepts optional delivery_view", func(t *testing.T) {
		for _, caseName := range []string{"unconfirmed_consumer_downgraded", "partial_formal_with_late_supplement"} {
			t.Run(caseName, func(t *testing.T) {
				dvBytes, err := json.Marshal(fixtures[caseName])
				if err != nil {
					t.Fatal(err)
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodPost || r.URL.Path != "/v1/runs/run-1/delivery/retry" {
						t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					}
					assertNoDeliveryNegotiationHeaders(t, r.Method+" "+r.URL.Path, r.Header)
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"schema_version":1,"required":true,"status":"pending","revision":2,"inventory_digest":"` + testArchiveDigest + `","archive":null,"error_code":null,"retryable":false,"delivery_view":` + string(dvBytes) + `}`))
				}))
				defer srv.Close()

				got, err := newTestClient(srv.URL).RetryRunDelivery(context.Background(), "run-1")
				if err != nil {
					t.Fatalf("RetryRunDelivery with delivery_view(%s) failed: %v", caseName, err)
				}
				if got.Status != "pending" || got.Revision != 2 || got.DeliveryView == nil || got.DeliveryView.RunID != fixtures[caseName].RunID {
					t.Fatalf("unexpected RetryRunDelivery result: %#v", got)
				}
			})
		}
	})

	t.Run("rejects delivery_view with forbidden private field", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":1,"required":true,"status":"pending","revision":2,"inventory_digest":"` + testArchiveDigest + `","archive":null,"error_code":null,"retryable":false,"delivery_view":{"contract_version":"0","contract_mode":"legacy_readonly","authorized":true,"run_id":"r1","status":"failed","service":"failed","complete":false,"formal_missing":[],"reusable":false,"rejection_reasons":[],"owner_secret":"leak"}}`))
		}))
		defer srv.Close()

		if _, err := newTestClient(srv.URL).RetryRunDelivery(context.Background(), "run-1"); err == nil {
			t.Fatal("expected RetryRunDelivery to reject delivery_view containing owner_secret")
		}
	})

	t.Run("still rejects other unknown top-level fields", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":1,"required":true,"status":"pending","revision":2,"inventory_digest":"` + testArchiveDigest + `","archive":null,"error_code":null,"retryable":false,"provider_error":"private"}`))
		}))
		defer srv.Close()

		if _, err := newTestClient(srv.URL).RetryRunDelivery(context.Background(), "run-1"); err == nil {
			t.Fatal("expected RetryRunDelivery to reject unrelated unknown top-level field")
		}
	})
}

func TestGenomeDeliveryOptionalDeploymentProfileAndResidualRisks(t *testing.T) {
	fixtures := deliveryCaseFixtures()

	t.Run("accepts three_repo_enforced with bounded residual_risks and round-trips", func(t *testing.T) {
		v := fixtures["partial_formal_with_late_supplement"]
		v.DeploymentProfile = GenomeDeliveryDeploymentProfileThreeRepoEnforced
		v.ResidualRisks = []string{
			"logical_subdir_shared_pvc",
			"unsupported_frozen_ga_load_round",
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		decoded, err := DecodeGenomeDeliveryView(raw)
		if err != nil {
			t.Fatalf("DecodeGenomeDeliveryView: %v", err)
		}
		if decoded.DeploymentProfile != GenomeDeliveryDeploymentProfileThreeRepoEnforced {
			t.Fatalf("DeploymentProfile = %q, want %q", decoded.DeploymentProfile, GenomeDeliveryDeploymentProfileThreeRepoEnforced)
		}
		if len(decoded.ResidualRisks) != 2 || decoded.ResidualRisks[0] != "logical_subdir_shared_pvc" {
			t.Fatalf("ResidualRisks = %v", decoded.ResidualRisks)
		}
	})

	t.Run("accepts full_hard_isolated and omits optional fields when unset", func(t *testing.T) {
		v := fixtures["post_delivery_key_evidence_correction"]
		v.DeploymentProfile = GenomeDeliveryDeploymentProfileFullHardIsolated
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		decoded, err := DecodeGenomeDeliveryView(raw)
		if err != nil {
			t.Fatalf("DecodeGenomeDeliveryView: %v", err)
		}
		if decoded.DeploymentProfile != GenomeDeliveryDeploymentProfileFullHardIsolated || len(decoded.ResidualRisks) != 0 {
			t.Fatalf("unexpected decoded metadata: profile=%q risks=%v", decoded.DeploymentProfile, decoded.ResidualRisks)
		}

		baseRaw, err := json.Marshal(fixtures["post_delivery_key_evidence_correction"])
		if err != nil {
			t.Fatalf("marshal base: %v", err)
		}
		var obj map[string]any
		if err := json.Unmarshal(baseRaw, &obj); err != nil {
			t.Fatalf("unmarshal base: %v", err)
		}
		if _, hasProfile := obj["deployment_profile"]; hasProfile {
			t.Fatalf("unset deployment_profile should be omitted from wire JSON")
		}
		if _, hasRisks := obj["residual_risks"]; hasRisks {
			t.Fatalf("unset residual_risks should be omitted from wire JSON")
		}
	})

	t.Run("rejects invalid deployment_profile and malformed residual_risks", func(t *testing.T) {
		baseRaw, err := json.Marshal(fixtures["legacy_pre_isolation_readonly"])
		if err != nil {
			t.Fatal(err)
		}
		badCases := []struct {
			name   string
			mutate func(map[string]any)
		}{
			{"unknown profile", func(m map[string]any) { m["deployment_profile"] = "legacy" }},
			{"empty profile", func(m map[string]any) { m["deployment_profile"] = "" }},
			{"null profile", func(m map[string]any) { m["deployment_profile"] = nil }},
			{"non-string profile", func(m map[string]any) { m["deployment_profile"] = 42 }},
			{"null residual_risks", func(m map[string]any) { m["residual_risks"] = nil }},
			{"non-array residual_risks", func(m map[string]any) { m["residual_risks"] = "logical_subdir_shared_pvc" }},
			{"non-string entry", func(m map[string]any) { m["residual_risks"] = []any{123} }},
			{"null entry", func(m map[string]any) { m["residual_risks"] = []any{nil} }},
			{"blank entry", func(m map[string]any) { m["residual_risks"] = []any{"   "} }},
			{"control char entry", func(m map[string]any) { m["residual_risks"] = []any{"line1\nline2"} }},
			{"oversized entry", func(m map[string]any) { m["residual_risks"] = []any{strings.Repeat("a", maxDeliveryResidualRiskLen+1)} }},
			{"too many entries", func(m map[string]any) {
				many := make([]string, maxDeliveryResidualRisks+1)
				for i := range many {
					many[i] = "logical_subdir_shared_pvc"
				}
				m["residual_risks"] = many
			}},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				var obj map[string]any
				if err := json.Unmarshal(baseRaw, &obj); err != nil {
					t.Fatal(err)
				}
				tc.mutate(obj)
				mutated, _ := json.Marshal(obj)
				if _, err := DecodeGenomeDeliveryView(mutated); err == nil {
					t.Fatalf("expected %s to be rejected", tc.name)
				}
			})
		}
	})

	t.Run("rejects all 25 forbidden private keys inside residual_risks", func(t *testing.T) {
		baseRaw, err := json.Marshal(fixtures["legacy_pre_isolation_readonly"])
		if err != nil {
			t.Fatal(err)
		}
		for key := range genomeDeliveryForbiddenPrivateKeys {
			var obj map[string]any
			if err := json.Unmarshal(baseRaw, &obj); err != nil {
				t.Fatal(err)
			}
			obj["deployment_profile"] = GenomeDeliveryDeploymentProfileThreeRepoEnforced
			obj["residual_risks"] = []string{"shared_boundary_with_" + key}
			mutated, _ := json.Marshal(obj)
			if _, err := DecodeGenomeDeliveryView(mutated); err == nil {
				t.Fatalf("accepted forbidden key %q inside residual_risks", key)
			}
		}
	})

	t.Run("rejects deployment_profile or residual_risks on legacy_readonly", func(t *testing.T) {
		legacy := fixtures["unconfirmed_consumer_downgraded"]
		legacy.DeploymentProfile = GenomeDeliveryDeploymentProfileThreeRepoEnforced
		if err := ValidateGenomeDeliveryView(&legacy); err == nil {
			t.Fatal("expected legacy_readonly with deployment_profile to fail validation")
		}
		legacyRaw, err := json.Marshal(fixtures["unconfirmed_consumer_downgraded"])
		if err != nil {
			t.Fatal(err)
		}
		var obj map[string]any
		if err := json.Unmarshal(legacyRaw, &obj); err != nil {
			t.Fatal(err)
		}
		obj["deployment_profile"] = GenomeDeliveryDeploymentProfileThreeRepoEnforced
		mutated, _ := json.Marshal(obj)
		if _, err := DecodeGenomeDeliveryView(mutated); err == nil {
			t.Fatal("expected legacy_readonly raw payload with deployment_profile to fail decoding")
		}
	})

	t.Run("rejects deployment_profile or residual_risks leaked on outsider_denied", func(t *testing.T) {
		denied := fixtures["outsider_denied"]
		denied.DeploymentProfile = GenomeDeliveryDeploymentProfileThreeRepoEnforced
		if err := ValidateGenomeDeliveryView(&denied); err == nil {
			t.Fatal("expected outsider_denied with deployment_profile to fail validation")
		}
		deniedRisks := fixtures["outsider_denied"]
		deniedRisks.ResidualRisks = []string{"logical_subdir_shared_pvc"}
		if err := ValidateGenomeDeliveryView(&deniedRisks); err == nil {
			t.Fatal("expected outsider_denied with residual_risks to fail validation")
		}
	})
}
