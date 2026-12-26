package bot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	genomeDeliveryPackRel            = "testdata/head/genome-delivery/v1"
	genomeDeliveryLockRel            = "testdata/head/genome-delivery-v1.lock.json"
	genomeDeliverySourceRel          = "testdata/head/genome-delivery-v1.SOURCE"
	genomeDeliveryPinnedRepo         = "Phytomni-Bot"
	genomeDeliveryPinnedPath         = "docs/contracts/genome-delivery/v1"
	genomeDeliveryPinnedDefSHA       = "6e101fed2e440a1e54badf4f6257000bbbdcdf3e"
	genomeDeliveryPinnedHashSHA      = "bdf3daeae19ba60351b42d52dfa830db3b9bbeed3c4e5ab7191860e0befd2959"
	genomeDeliveryProbeDigest        = "06930f267f56d5afd1717dae5a22ea0eae246f71ad56414cd00a9a60036c5c06"
	genomeDeliveryLiveAcceptanceHash = "5bff8556640ce7a4ae9e134c7dd57114c1cb6fcd46e4c98da575c99152512cef"
)

type genomeDeliveryLockFile struct {
	Repo           string `json:"repo"`
	PackPath       string `json:"pack_path"`
	DefSHA         string `json:"def_sha"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

func TestGenomeDeliveryVendoredPackManifestAndLockPin(t *testing.T) {
	lockBytes, err := os.ReadFile(genomeDeliveryLockRel)
	if err != nil {
		t.Fatalf("read lock file: %v", err)
	}
	var lock genomeDeliveryLockFile
	if err := json.Unmarshal(lockBytes, &lock); err != nil {
		t.Fatalf("decode lock file: %v", err)
	}
	if lock.Repo != genomeDeliveryPinnedRepo ||
		lock.PackPath != genomeDeliveryPinnedPath ||
		lock.DefSHA != genomeDeliveryPinnedDefSHA ||
		lock.ManifestSHA256 != genomeDeliveryPinnedHashSHA {
		t.Fatalf("lock mismatch: %+v", lock)
	}

	sourceBytes, err := os.ReadFile(genomeDeliverySourceRel)
	if err != nil {
		t.Fatalf("read SOURCE file: %v", err)
	}
	sourceText := string(sourceBytes)
	for _, want := range []string{
		"repo: " + genomeDeliveryPinnedRepo,
		"pack_path: " + genomeDeliveryPinnedPath,
		"def_sha: " + genomeDeliveryPinnedDefSHA,
		"manifest_sha256: " + genomeDeliveryPinnedHashSHA,
	} {
		if !strings.Contains(sourceText, want) {
			t.Fatalf("SOURCE missing %q", want)
		}
	}

	manifestPath := filepath.Join(genomeDeliveryPackRel, "MANIFEST.sha256")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read MANIFEST.sha256: %v", err)
	}
	manifestDigest := sha256.Sum256(manifestBytes)
	if got := hex.EncodeToString(manifestDigest[:]); got != genomeDeliveryPinnedHashSHA {
		t.Fatalf("MANIFEST.sha256 digest = %s, want %s", got, genomeDeliveryPinnedHashSHA)
	}

	lines := strings.Split(strings.TrimSpace(string(manifestBytes)), "\n")
	if len(lines) != 11 {
		t.Fatalf("manifest entry count = %d, want 11", len(lines))
	}
	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) != 2 {
			t.Fatalf("malformed manifest line %q", line)
		}
		wantSHA, relPath := parts[0], parts[1]
		content, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, filepath.FromSlash(relPath)))
		if err != nil {
			t.Fatalf("read vendored %s: %v", relPath, err)
		}
		got := sha256.Sum256(content)
		if hex.EncodeToString(got[:]) != wantSHA {
			t.Fatalf("SHA mismatch for %s: got %x, want %s", relPath, got, wantSHA)
		}
	}
}

func TestGenomeDeliveryVendoredPackDeploymentProfilesContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "delivery.json"))
	if err != nil {
		t.Fatalf("read delivery.json: %v", err)
	}
	if err := ValidateNoForbiddenDeliveryJSONKeys(raw); err != nil {
		t.Fatalf("delivery.json contains forbidden private key: %v", err)
	}

	var doc struct {
		SignOffStatus struct {
			WebConsumer         string `json:"web_consumer"`
			ManuscriptConsumer  string `json:"manuscript_consumer"`
			PlatformEnforcement string `json:"platform_enforcement"`
			ReleaseOwner        string `json:"release_owner"`
		} `json:"sign_off_status"`
		DeploymentProfiles struct {
			DefaultProfile    string   `json:"default_profile"`
			SupportedProfiles []string `json:"supported_profiles"`
			FullHardIsolated  struct {
				A20HardIsolationStatus         string   `json:"a20_hard_isolation_status"`
				PlatformEnforcement            string   `json:"platform_enforcement"`
				FullHardIsolatedReleaseAllowed bool     `json:"full_hard_isolated_release_allowed"`
				RequiresSignoffs               []string `json:"requires_signoffs"`
			} `json:"full_hard_isolated"`
			ThreeRepoEnforced struct {
				A20HardIsolationStatus         string            `json:"a20_hard_isolation_status"`
				A20ThreeRepoDeliveryStatus     string            `json:"a20_three_repo_delivery_status"`
				FullHardIsolatedReleaseAllowed bool              `json:"full_hard_isolated_release_allowed"`
				ThreeRepoReleaseAllowed        bool              `json:"three_repo_release_allowed"`
				PlatformEnforcement            string            `json:"platform_enforcement"`
				EmpiricalProbeDigest           string            `json:"empirical_probe_digest"`
				LiveAcceptanceDigest           string            `json:"live_acceptance_digest"`
				ContinuationStrategy           string            `json:"continuation_strategy"`
				AnalysisTimeUnit               string            `json:"analysis_time_unit"`
				StopReserveSecondsMin          int               `json:"stop_reserve_seconds_min"`
				ResidualRisksAcknowledged      bool              `json:"residual_risks_acknowledged"`
				ResidualRisks                  []string          `json:"residual_risks"`
				SignOffStatus                  map[string]string `json:"sign_off_status"`
				RequiresSignoffs               []string          `json:"requires_signoffs"`
			} `json:"three_repo_enforced"`
		} `json:"deployment_profiles"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode delivery.json: %v", err)
	}

	if doc.SignOffStatus.PlatformEnforcement != "unverified" ||
		doc.SignOffStatus.WebConsumer != "signed" ||
		doc.SignOffStatus.ManuscriptConsumer != "signed" ||
		doc.SignOffStatus.ReleaseOwner != "pending_signoff" {
		t.Fatalf("sign_off_status drifted: %+v", doc.SignOffStatus)
	}

	dp := doc.DeploymentProfiles
	if dp.DefaultProfile != "legacy" {
		t.Fatalf("default_profile = %q, want legacy", dp.DefaultProfile)
	}
	if strings.Join(dp.SupportedProfiles, ",") != "legacy,three_repo_enforced,full_hard_isolated" {
		t.Fatalf("supported_profiles = %v", dp.SupportedProfiles)
	}

	// full_hard_isolated remains strictly unverified and blocked.
	if dp.FullHardIsolated.A20HardIsolationStatus != "unverified" ||
		dp.FullHardIsolated.PlatformEnforcement != "unverified" ||
		dp.FullHardIsolated.FullHardIsolatedReleaseAllowed {
		t.Fatalf("full_hard_isolated weakened: %+v", dp.FullHardIsolated)
	}
	if strings.Join(dp.FullHardIsolated.RequiresSignoffs, ",") != "web_consumer,manuscript_consumer,ops_owner,platform_owner" {
		t.Fatalf("full_hard_isolated requires_signoffs = %v", dp.FullHardIsolated.RequiresSignoffs)
	}

	// three_repo_enforced pins the empirical probe and live acceptance digests,
	// records three-party signoff, and never falsifies hard isolation.
	tr := dp.ThreeRepoEnforced
	if tr.A20HardIsolationStatus != "unverified" ||
		tr.A20ThreeRepoDeliveryStatus != "verified" ||
		tr.FullHardIsolatedReleaseAllowed ||
		!tr.ThreeRepoReleaseAllowed ||
		tr.PlatformEnforcement != "empirically_probed_partial" ||
		tr.EmpiricalProbeDigest != genomeDeliveryProbeDigest ||
		tr.LiveAcceptanceDigest != genomeDeliveryLiveAcceptanceHash ||
		tr.ContinuationStrategy != "fresh_start_artifact_seeded" ||
		tr.AnalysisTimeUnit != "minutes" ||
		tr.StopReserveSecondsMin != 60 ||
		!tr.ResidualRisksAcknowledged {
		t.Fatalf("three_repo_enforced contract drifted: %+v", tr)
	}
	if tr.SignOffStatus["web_consumer"] != "signed" ||
		tr.SignOffStatus["manuscript_consumer"] != "signed" ||
		tr.SignOffStatus["release_owner"] != "signed" ||
		len(tr.SignOffStatus) != 3 {
		t.Fatalf("three_repo_enforced sign_off_status drifted: %+v", tr.SignOffStatus)
	}
	if strings.Join(tr.RequiresSignoffs, ",") != "web_consumer,manuscript_consumer,release_owner" {
		t.Fatalf("three_repo_enforced requires_signoffs = %v", tr.RequiresSignoffs)
	}
	if err := validateGenomeDeliveryResidualRisks(tr.ResidualRisks); err != nil {
		t.Fatalf("three_repo_enforced residual_risks failed strict validation: %v", err)
	}
	riskSet := stringSet(tr.ResidualRisks)
	for _, wantRisk := range []string{
		"logical_subdir_shared_pvc",
		"unsupported_frozen_ga_load_round",
		"platform_backfill_10s_window",
		"pfs_no_worm",
	} {
		if _, ok := riskSet[wantRisk]; !ok {
			t.Fatalf("three_repo_enforced residual_risks missing %q: %v", wantRisk, tr.ResidualRisks)
		}
	}

	// Canonical owner v2 fixture decorated with delivery.json's three_repo_enforced metadata decodes cleanly.
	ownerRaw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", "partial_formal_with_late_supplement.json"))
	if err != nil {
		t.Fatalf("read owner fixture: %v", err)
	}
	var decorated map[string]any
	if err := json.Unmarshal(ownerRaw, &decorated); err != nil {
		t.Fatalf("unmarshal owner fixture: %v", err)
	}
	decorated["deployment_profile"] = GenomeDeliveryDeploymentProfileThreeRepoEnforced
	decorated["residual_risks"] = tr.ResidualRisks
	decoratedBytes, err := json.Marshal(decorated)
	if err != nil {
		t.Fatalf("marshal decorated fixture: %v", err)
	}
	decoded, err := DecodeGenomeDeliveryView(decoratedBytes)
	if err != nil {
		t.Fatalf("DecodeGenomeDeliveryView decorated owner fixture: %v", err)
	}
	if decoded.DeploymentProfile != GenomeDeliveryDeploymentProfileThreeRepoEnforced || len(decoded.ResidualRisks) != len(tr.ResidualRisks) {
		t.Fatalf("decoded deployment metadata mismatch: profile=%q risks=%v", decoded.DeploymentProfile, decoded.ResidualRisks)
	}
}

func TestGenomeDeliveryVendoredPackCanonicalCasesAndDualCutoff(t *testing.T) {
	canonicalFiles := []struct {
		file             string
		wantMode         string
		wantAuthorized   bool
		wantComplete     bool
		wantReusable     bool
		wantBotReady     bool
		wantOwnerRead    bool
		wantCanControl   bool
		wantFormalMissGT int
	}{
		{"outsider_denied.json", GenomeDeliveryModeV2, false, false, false, false, false, false, -1},
		{"delegated_file_only.json", GenomeDeliveryModeV2, true, false, false, false, false, false, -1},
		{"bot_ready_not_web_success.json", GenomeDeliveryModeV2, true, false, false, true, false, true, -1},
		{"partial_formal_with_late_supplement.json", GenomeDeliveryModeV2, true, false, false, true, true, true, 0},
		{"post_delivery_key_evidence_correction.json", GenomeDeliveryModeV2, true, true, false, true, true, true, -1},
		{"legacy_pre_isolation_readonly.json", GenomeDeliveryModeV2, true, true, false, true, true, true, -1},
		{"unconfirmed_consumer_downgraded.json", GenomeDeliveryModeLegacyReadonly, true, false, false, false, false, false, -1},
	}

	for _, tc := range canonicalFiles {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", tc.file))
			if err != nil {
				t.Fatalf("read %s: %v", tc.file, err)
			}
			if err := ValidateNoForbiddenDeliveryJSONKeys(raw); err != nil {
				t.Fatalf("forbidden key in %s: %v", tc.file, err)
			}
			dv, err := DecodeGenomeDeliveryView(raw)
			if err != nil {
				t.Fatalf("DecodeGenomeDeliveryView(%s): %v", tc.file, err)
			}
			if dv.ContractMode != tc.wantMode || dv.Authorized != tc.wantAuthorized ||
				dv.Complete != tc.wantComplete || dv.Reusable != tc.wantReusable {
				t.Fatalf("%s mismatch: mode=%q auth=%v complete=%v reusable=%v",
					tc.file, dv.ContractMode, dv.Authorized, dv.Complete, dv.Reusable)
			}
			if tc.wantMode == GenomeDeliveryModeV2 {
				if dv.BotReady != tc.wantBotReady || dv.WebOwnerReadable != tc.wantOwnerRead || dv.CanControl != tc.wantCanControl {
					t.Fatalf("%s flags mismatch: bot_ready=%v web_owner_readable=%v can_control=%v",
						tc.file, dv.BotReady, dv.WebOwnerReadable, dv.CanControl)
				}
			}
			if tc.wantFormalMissGT >= 0 && len(dv.FormalMissing) <= tc.wantFormalMissGT {
				t.Fatalf("%s formal_missing = %v, want > %d", tc.file, dv.FormalMissing, tc.wantFormalMissGT)
			}
			reencoded, err := json.Marshal(dv)
			if err != nil {
				t.Fatalf("MarshalJSON(%s): %v", tc.file, err)
			}
			if _, err := DecodeGenomeDeliveryView(reencoded); err != nil {
				t.Fatalf("round-trip decode(%s): %v", tc.file, err)
			}
		})
	}

	t.Run("dual_cutoff_replay", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", "dual_cutoff_replay.json"))
		if err != nil {
			t.Fatalf("read dual_cutoff_replay.json: %v", err)
		}
		if err := ValidateNoForbiddenDeliveryJSONKeys(raw); err != nil {
			t.Fatalf("forbidden key in dual_cutoff_replay: %v", err)
		}
		var replay struct {
			PreCutoff  []json.RawMessage `json:"pre_cutoff"`
			PostCutoff []json.RawMessage `json:"post_cutoff"`
		}
		if err := json.Unmarshal(raw, &replay); err != nil {
			t.Fatalf("decode dual_cutoff_replay: %v", err)
		}
		if len(replay.PreCutoff) == 0 || len(replay.PostCutoff) == 0 {
			t.Fatalf("expected non-empty pre/post cutoff views")
		}
		for i, item := range replay.PreCutoff {
			if _, err := DecodeGenomeDeliveryView(item); err != nil {
				t.Fatalf("pre_cutoff[%d]: %v", i, err)
			}
		}
		for i, item := range replay.PostCutoff {
			if _, err := DecodeGenomeDeliveryView(item); err != nil {
				t.Fatalf("post_cutoff[%d]: %v", i, err)
			}
		}
	})
}

func TestGenomeDeliveryVendoredPackAll11R5R6CrossScenarios(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", "r5_r6_cross_cases.json"))
	if err != nil {
		t.Fatalf("read r5_r6_cross_cases.json: %v", err)
	}
	if err := ValidateNoForbiddenDeliveryJSONKeys(raw); err != nil {
		t.Fatalf("forbidden private key in r5_r6_cross_cases.json: %v", err)
	}
	var suite struct {
		ContractName    string `json:"contract_name"`
		ContractVersion string `json:"contract_version"`
		ScenarioCount   int    `json:"scenario_count"`
		Scenarios       []struct {
			ID             string                     `json:"id"`
			AcceptanceRefs []string                   `json:"acceptance_refs"`
			DeliveryView   json.RawMessage            `json:"delivery_view"`
			Companions     map[string]json.RawMessage `json:"companions"`
			Expected       map[string]any             `json:"expected"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatalf("decode r5_r6_cross_cases.json: %v", err)
	}
	if suite.ScenarioCount != 11 || len(suite.Scenarios) != 11 {
		t.Fatalf("scenario count = %d/%d, want 11", suite.ScenarioCount, len(suite.Scenarios))
	}

	for _, sc := range suite.Scenarios {
		t.Run(sc.ID, func(t *testing.T) {
			primary, err := DecodeGenomeDeliveryView(sc.DeliveryView)
			if err != nil {
				t.Fatalf("primary DecodeGenomeDeliveryView: %v", err)
			}
			reencoded, err := json.Marshal(primary)
			if err != nil {
				t.Fatalf("primary MarshalJSON: %v", err)
			}
			if _, err := DecodeGenomeDeliveryView(reencoded); err != nil {
				t.Fatalf("primary round-trip DecodeGenomeDeliveryView: %v", err)
			}

			companions := make(map[string]*GenomeDeliveryView, len(sc.Companions))
			for cname, craw := range sc.Companions {
				if err := ValidateNoForbiddenDeliveryJSONKeys(craw); err != nil {
					t.Fatalf("companion %s forbidden key: %v", cname, err)
				}
				cv, err := DecodeGenomeDeliveryView(craw)
				if err != nil {
					t.Fatalf("companion %s DecodeGenomeDeliveryView: %v", cname, err)
				}
				companions[cname] = cv
			}

			if wantComplete, ok := sc.Expected["primary_complete"].(bool); ok && primary.Complete != wantComplete {
				t.Errorf("primary.Complete = %v, want %v", primary.Complete, wantComplete)
			}
			if wantLate, ok := sc.Expected["primary_late"].(bool); ok && primary.Late != wantLate {
				t.Errorf("primary.Late = %v, want %v", primary.Late, wantLate)
			}
			if wantEligible, ok := sc.Expected["primary_late_delivery_eligible"].(bool); ok && primary.LateDeliveryEligible != wantEligible {
				t.Errorf("primary.LateDeliveryEligible = %v, want %v", primary.LateDeliveryEligible, wantEligible)
			}
			if wantReusable, ok := sc.Expected["primary_reusable"].(bool); ok && primary.Reusable != wantReusable {
				t.Errorf("primary.Reusable = %v, want %v", primary.Reusable, wantReusable)
			}
			if wantGoalMet, ok := sc.Expected["primary_current_goal_met"].(bool); ok && primary.CurrentGoalMet != wantGoalMet {
				t.Errorf("primary.CurrentGoalMet = %v, want %v", primary.CurrentGoalMet, wantGoalMet)
			}
			if wantHistSvc, ok := sc.Expected["primary_historical_service"].(string); ok && primary.HistoricalService != wantHistSvc {
				t.Errorf("primary.HistoricalService = %q, want %q", primary.HistoricalService, wantHistSvc)
			}
			if primary.Axes != nil {
				if wantAxis, ok := sc.Expected["primary_delivery_axis"].(string); ok && primary.Axes.Delivery != wantAxis {
					t.Errorf("primary.Axes.Delivery = %q, want %q", primary.Axes.Delivery, wantAxis)
				}
				if wantAxis, ok := sc.Expected["primary_service_axis"].(string); ok && primary.Axes.Service != wantAxis {
					t.Errorf("primary.Axes.Service = %q, want %q", primary.Axes.Service, wantAxis)
				}
				if wantAxis, ok := sc.Expected["primary_reuse_axis"].(string); ok && primary.Axes.Reuse != wantAxis {
					t.Errorf("primary.Axes.Reuse = %q, want %q", primary.Axes.Reuse, wantAxis)
				}
			}
			if wantSupps, ok := sc.Expected["primary_supplements"].(float64); ok && len(primary.Supplements) != int(wantSupps) {
				t.Errorf("len(primary.Supplements) = %d, want %d", len(primary.Supplements), int(wantSupps))
			}
			if wantFiles, ok := sc.Expected["primary_formal_files"].(float64); ok && len(primary.FormalFiles) != int(wantFiles) {
				t.Errorf("len(primary.FormalFiles) = %d, want %d", len(primary.FormalFiles), int(wantFiles))
			}
			if wantCands, ok := sc.Expected["primary_candidates"].(float64); ok && len(primary.Candidates) != int(wantCands) {
				t.Errorf("len(primary.Candidates) = %d, want %d", len(primary.Candidates), int(wantCands))
			}
			if stopped, ok := companions["stop_pending_blocks_unsent"]; ok {
				if wantAxis, ok := sc.Expected["stopped_delivery_axis"].(string); ok && stopped.Axes.Delivery != wantAxis {
					t.Errorf("stopped companion delivery axis = %q, want %q", stopped.Axes.Delivery, wantAxis)
				}
			}
		})
	}
}

func TestGenomeDeliveryFourSurfacesOwnerDelegatedAndOutsiderBoundaries(t *testing.T) {
	surfaces := []string{"polling", "stream", "reconnect", "download"}
	outsiderRaw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", "outsider_denied.json"))
	if err != nil {
		t.Fatal(err)
	}
	delegatedRaw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", "delegated_file_only.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, surface := range surfaces {
		t.Run(surface, func(t *testing.T) {
			var outsider GenomeDeliveryView
			if err := json.Unmarshal(outsiderRaw, &outsider); err != nil {
				t.Fatal(err)
			}
			outsider.Surface = surface
			if err := ValidateGenomeDeliveryView(&outsider); err != nil {
				t.Fatalf("valid outsider on %s rejected: %v", surface, err)
			}
			outsiderLeak := outsider
			outsiderLeak.Candidates = []GenomeDeliveryCandidate{{CandidateID: "c1", Item: "report", SourceExecutionID: "e1", Status: "staged"}}
			if err := ValidateGenomeDeliveryView(&outsiderLeak); err == nil {
				t.Fatalf("outsider with leaked candidate accepted on %s", surface)
			}
			outsiderProfileLeak := outsider
			outsiderProfileLeak.DeploymentProfile = GenomeDeliveryDeploymentProfileThreeRepoEnforced
			outsiderProfileLeak.ResidualRisks = []string{"logical_subdir_shared_pvc"}
			if err := ValidateGenomeDeliveryView(&outsiderProfileLeak); err == nil {
				t.Fatalf("outsider with leaked deployment_profile/residual_risks accepted on %s", surface)
			}

			var delegated GenomeDeliveryView
			if err := json.Unmarshal(delegatedRaw, &delegated); err != nil {
				t.Fatal(err)
			}
			delegated.Surface = surface
			if err := ValidateGenomeDeliveryView(&delegated); err != nil {
				t.Fatalf("valid delegated on %s rejected: %v", surface, err)
			}
			delegatedLeak := delegated
			delegatedLeak.CanControl = true
			if err := ValidateGenomeDeliveryView(&delegatedLeak); err == nil {
				t.Fatalf("delegated_file with can_control=true accepted on %s", surface)
			}
		})
	}
}

func TestV2ClientDeliveryReadbackStopLateAndAdmissionControls(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")

	t.Run("ConfirmExecutionDeliveryReadbackV2 sends headers and validates view", func(t *testing.T) {
		dvRaw, err := os.ReadFile(filepath.Join(genomeDeliveryPackRel, "fixtures", "partial_formal_with_late_supplement.json"))
		if err != nil {
			t.Fatal(err)
		}
		var gotHeaders http.Header
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v2/executions/exec-rb-1/delivery/readback" {
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			}
			gotHeaders = r.Header.Clone()
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-rb-1","run_id":"run-rb-1","web_owner_readable":true,"web_effective_at":"2026-12-25T12:00:00Z","idempotent_replay":false,"delivery_view":` + string(dvRaw) + `}`))
		}))
		defer srv.Close()

		client := &Client{http: srv.Client(), baseURL: srv.URL}
		resp, _, err := client.ConfirmExecutionDeliveryReadbackV2(context.Background(), "alice", "exec-rb-1", ExecutionDeliveryReadbackRequestV2{
			WebOwnerReadable: true,
			WebEffectiveAt:   "2026-12-25T12:00:00Z",
		})
		if err != nil {
			t.Fatalf("ConfirmExecutionDeliveryReadbackV2: %v", err)
		}
		if gotHeaders.Get("X-Service-Token") != "test-service-token" ||
			gotHeaders.Get("X-Phyto-Owner") != "alice" ||
			gotHeaders.Get(GenomeDeliveryContractHeader) != GenomeDeliveryContractVersion ||
			gotHeaders.Get(GenomeDeliveryConfirmedHeader) != "true" {
			t.Fatalf("unexpected headers: %v", gotHeaders)
		}
		if gotBody["web_owner_readable"] != true || gotBody["web_effective_at"] != "2026-12-25T12:00:00Z" {
			t.Fatalf("unexpected body: %#v", gotBody)
		}
		if !resp.WebOwnerReadable || resp.DeliveryView == nil || resp.DeliveryView.RunID == "" {
			t.Fatalf("unexpected response: %+v", resp)
		}
	})

	t.Run("ConfirmExecutionDeliveryReadbackV2 rejects forbidden private key in response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-rb-2","run_id":"run-rb-2","web_owner_readable":true,"web_effective_at":"2026-12-25T12:00:00Z","idempotent_replay":false,"owner_secret":"leaked"}`))
		}))
		defer srv.Close()
		client := &Client{http: srv.Client(), baseURL: srv.URL}
		if _, _, err := client.ConfirmExecutionDeliveryReadbackV2(context.Background(), "alice", "exec-rb-2", ExecutionDeliveryReadbackRequestV2{WebOwnerReadable: true}); err == nil {
			t.Fatal("expected forbidden private key response to fail")
		}
	})

	t.Run("StopPendingLateDeliveryV2 sends headers and decodes response", func(t *testing.T) {
		var gotHeaders http.Header
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v2/executions/exec-stop-1/delivery/stop-late-delivery" {
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			}
			gotHeaders = r.Header.Clone()
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-stop-1","run_id":"run-stop-1","pending_late_delivery_stopped":true,"stop_pending_late_delivery_at":"2026-12-25T12:05:00Z","idempotent_replay":false}`))
		}))
		defer srv.Close()

		client := &Client{http: srv.Client(), baseURL: srv.URL}
		resp, _, err := client.StopPendingLateDeliveryV2(context.Background(), "alice", "exec-stop-1", ExecutionStopLateDeliveryRequestV2{
			StopPendingLateDelivery: true,
			Reason:                  "owner closed late window",
		})
		if err != nil {
			t.Fatalf("StopPendingLateDeliveryV2: %v", err)
		}
		if gotHeaders.Get("X-Phyto-Owner") != "alice" || gotHeaders.Get(GenomeDeliveryContractHeader) != GenomeDeliveryContractVersion {
			t.Fatalf("missing headers: %v", gotHeaders)
		}
		if gotBody["stop_pending_late_delivery"] != true || gotBody["reason"] != "owner closed late window" {
			t.Fatalf("unexpected body: %#v", gotBody)
		}
		if !resp.PendingLateDeliveryStopped || resp.StopPendingLateDeliveryAt != "2026-12-25T12:05:00Z" {
			t.Fatalf("unexpected response: %+v", resp)
		}
	})

	t.Run("AdmitExecutionV2 passes delivery_controls and decodes 202 response", func(t *testing.T) {
		var gotReq map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&gotReq)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-dc-1","run_id":"run-dc-1","agent_slug":"analyst","status":"admitted","event_cursor":0,"supervisor_revision":1,"idempotent_replay":false,"delivery_controls":{"recompute":true,"reference_ids":["f-1"],"confirmation_id":"conf-1"}}`))
		}))
		defer srv.Close()

		client := &Client{http: srv.Client(), baseURL: srv.URL}
		args, err := BuildAgentArguments("analyst", AgentArgumentInput{
			UserQuery: "Recompute table",
			DeliveryControls: &DeliveryControlsRequest{
				Recompute:      true,
				ReferenceIDs:   []string{"f-1"},
				ConfirmationID: "conf-1",
			},
		})
		if err != nil {
			t.Fatalf("BuildAgentArguments: %v", err)
		}
		resp, _, err := client.AdmitExecutionV2(context.Background(), ExecutionAdmissionRequestV2{
			SchemaVersion: 2, OwnerRef: "alice", ExecutionID: "exec-dc-1",
			FingerprintVersion: 2, Fingerprint: "fp-1", AgentSlug: "analyst", Arguments: args,
		})
		if err != nil {
			t.Fatalf("AdmitExecutionV2: %v", err)
		}
		if resp.DeliveryControls == nil || !resp.DeliveryControls.Recompute || resp.DeliveryControls.ConfirmationID != "conf-1" {
			t.Fatalf("unexpected response delivery_controls: %+v", resp.DeliveryControls)
		}
	})

	t.Run("DecodeDeliveryControlsJSON rejects forbidden keys and stop_pending_late_delivery", func(t *testing.T) {
		if _, err := DecodeDeliveryControlsJSON([]byte(`{"owner_secret":"x"}`)); !errors.Is(err, ErrDeliveryForbiddenPrivateField) {
			t.Fatalf("want ErrDeliveryForbiddenPrivateField, got %v", err)
		}
		if _, err := DecodeDeliveryControlsJSON([]byte(`{"stop_pending_late_delivery":true}`)); !errors.Is(err, ErrUnsupportedDeliveryControl) {
			t.Fatalf("want ErrUnsupportedDeliveryControl, got %v", err)
		}
		if _, err := DecodeStopLateDeliveryRequestJSON([]byte(`{"owner_subject":"spoof"}`)); !errors.Is(err, ErrDeliveryForbiddenPrivateField) {
			t.Fatalf("want ErrDeliveryForbiddenPrivateField on stop payload, got %v", err)
		}
		if _, err := DecodeStopLateDeliveryRequestJSON([]byte(`{"owner_ref":"spoof"}`)); !errors.Is(err, ErrInvalidDeliveryControls) {
			t.Fatalf("want ErrInvalidDeliveryControls for unknown owner_ref, got %v", err)
		}
	})
}
