package bot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	GenomeDeliveryContractName       = "genome-delivery"
	GenomeDeliveryContractGeneration = 1
	GenomeDeliveryContractVersion    = "1.0.0"
	GenomeDeliveryLegacyVersion      = "0"

	GenomeDeliveryModeV2             = "v2"
	GenomeDeliveryModeLegacyReadonly = "legacy_readonly"

	GenomeDeliveryDeploymentProfileThreeRepoEnforced = "three_repo_enforced"
	GenomeDeliveryDeploymentProfileFullHardIsolated  = "full_hard_isolated"

	GenomeDeliveryContractHeader     = "X-Phyto-Delivery-Contract"
	GenomeDeliveryConfirmedHeader    = "X-Phyto-Delivery-Confirmed"
	GenomeDeliveryCapabilitiesHeader = "X-Phyto-Delivery-Capabilities"

	GenomeDeliveryFullCapabilities = "supports_correction_invalidation,supports_independent_axes,supports_late_delivery_link,supports_separated_groups"

	maxDeliveryReferenceIDs    = 64
	maxDeliveryIdentifierLen   = 128
	maxDeliveryStopReasonLen   = 512
	maxDeliveryResidualRisks   = 32
	maxDeliveryResidualRiskLen = 256
	maxDeliveryControlsBytes   = 16 * 1024
)

var (
	// ErrDeliveryForbiddenPrivateField signals that a delivery control or
	// readback payload attempted to pass one of the 25 forbidden private keys.
	ErrDeliveryForbiddenPrivateField = errors.New("delivery_controls: forbidden private field")
	// ErrUnsupportedDeliveryControl signals an action disallowed on the path
	// (such as stop_pending_late_delivery supplied on V2 admission).
	ErrUnsupportedDeliveryControl = errors.New("delivery_controls: unsupported delivery control")
	// ErrDeliveryControlConflict signals conflicting independent control intents.
	ErrDeliveryControlConflict = errors.New("delivery_controls: conflicting delivery controls")
	// ErrInvalidDeliveryControls signals malformed or unknown control fields.
	ErrInvalidDeliveryControls = errors.New("delivery_controls: invalid delivery controls")
)

// DeliveryControlsRequest carries validated, independent V2 admission controls
// (recompute, reference_ids, confirmation_id). Stop-pending-late-delivery uses
// its own dedicated endpoint and is rejected here.
type DeliveryControlsRequest struct {
	Recompute      bool     `json:"recompute,omitempty"`
	ReferenceIDs   []string `json:"reference_ids,omitempty"`
	ConfirmationID string   `json:"confirmation_id,omitempty"`
}

// ExecutionDeliveryReadbackRequestV2 confirms that Web persisted the delivery
// artifacts and verified owner readability.
type ExecutionDeliveryReadbackRequestV2 struct {
	WebOwnerReadable bool   `json:"web_owner_readable"`
	WebEffectiveAt   string `json:"web_effective_at,omitempty"`
}

// ExecutionDeliveryReadbackResponseV2 is Bot's authoritative response to
// POST /v2/executions/{execution_id}/delivery/readback.
type ExecutionDeliveryReadbackResponseV2 struct {
	SchemaVersion    int                 `json:"schema_version"`
	ExecutionID      string              `json:"execution_id"`
	RunID            string              `json:"run_id"`
	WebOwnerReadable bool                `json:"web_owner_readable"`
	WebEffectiveAt   string              `json:"web_effective_at"`
	IdempotentReplay bool                `json:"idempotent_replay"`
	DeliveryView     *GenomeDeliveryView `json:"delivery_view,omitempty"`
}

// ExecutionStopLateDeliveryRequestV2 requests stopping pending late delivery
// without rewriting historical service verdicts or terminal formal outputs.
type ExecutionStopLateDeliveryRequestV2 struct {
	StopPendingLateDelivery bool   `json:"stop_pending_late_delivery"`
	Reason                  string `json:"reason,omitempty"`
}

// ExecutionStopLateDeliveryResponseV2 is Bot's authoritative response to
// POST /v2/executions/{execution_id}/delivery/stop-late-delivery.
type ExecutionStopLateDeliveryResponseV2 struct {
	SchemaVersion              int                 `json:"schema_version"`
	ExecutionID                string              `json:"execution_id"`
	RunID                      string              `json:"run_id"`
	PendingLateDeliveryStopped bool                `json:"pending_late_delivery_stopped"`
	StopPendingLateDeliveryAt  string              `json:"stop_pending_late_delivery_at"`
	IdempotentReplay           bool                `json:"idempotent_replay"`
	DeliveryView               *GenomeDeliveryView `json:"delivery_view,omitempty"`
}

// DeliveryContractNegotiation configures outbound genome-delivery negotiation
// headers on /v2/executions/* Client requests. Nil on Client defaults to full
// confirmed v2 on V2 execution endpoints; legacy /v1/* routes never send these
// negotiation headers.
type DeliveryContractNegotiation struct {
	ContractVersion string
	Confirmed       bool
	Capabilities    []string
	OmitHeaders     bool
}

var genomeDeliveryForbiddenPrivateKeys = stringSet([]string{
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
})

var genomeDeliveryAccessScopes = stringSet([]string{
	"owner",
	"delegated_file",
	"denied",
})

var genomeDeliverySurfaces = stringSet([]string{
	"polling",
	"stream",
	"reconnect",
	"download",
})

var genomeDeliveryTargets = stringSet([]string{
	"bot",
	"web",
})

var genomeDeliveryControlActions = stringSet([]string{
	"recompute",
	"reference",
	"confirm",
	"stop_pending_late_delivery",
})

var genomeDeliveryControlSources = stringSet([]string{
	"parameter",
	"natural_language",
})

var genomeDeliveryDeploymentProfiles = stringSet([]string{
	GenomeDeliveryDeploymentProfileThreeRepoEnforced,
	GenomeDeliveryDeploymentProfileFullHardIsolated,
})

var genomeDeliveryLegacyReadonlyKeys = stringSet([]string{
	"contract_version",
	"contract_mode",
	"authorized",
	"run_id",
	"status",
	"service",
	"complete",
	"formal_missing",
	"reusable",
	"rejection_reasons",
})

var genomeDeliveryV2Keys = stringSet([]string{
	"contract_name",
	"contract_generation",
	"contract_version",
	"contract_mode",
	"authorized",
	"access_scope",
	"surface",
	"run_id",
	"original_run_status",
	"files",
	"formal_files",
	"formal_groups",
	"supplements",
	"formal_missing",
	"optional_missing",
	"candidates",
	"late",
	"complete",
	"actual_delivery_times",
	"parent_deadline_utc",
	"bot_ready",
	"web_owner_readable",
	"historical_service",
	"service",
	"current_goal_met",
	"reusable",
	"reusable_reason",
	"axes",
	"historical_basis",
	"reproduction_diff",
	"current_work_report_version",
	"single_run_report_revision",
	"pending_late_delivery_stopped",
	"late_delivery_eligible",
	"legacy_record",
	"retracted",
	"can_control",
	"can_download",
	"control_intents",
	"rejection_reasons",
	"deployment_profile",
	"residual_risks",
})

// GenomeDeliveryAxes carries the six independent outcome axes without conflation.
type GenomeDeliveryAxes struct {
	Execution    string `json:"execution"`
	Delivery     string `json:"delivery"`
	Service      string `json:"service"`
	Goal         string `json:"goal"`
	Reproduction string `json:"reproduction"`
	Reuse        string `json:"reuse"`
}

// GenomeDeliveryFile represents one verified artifact bound to a formal or supplemental group.
type GenomeDeliveryFile struct {
	FileID            string  `json:"file_id"`
	Name              string  `json:"name"`
	Item              string  `json:"item"`
	Category          string  `json:"category"`
	GroupID           string  `json:"group_id"`
	SourceExecutionID string  `json:"source_execution_id"`
	SourceAttemptSeq  int     `json:"source_attempt_seq"`
	ContentDigest     string  `json:"content_digest"`
	LogicalVersion    int     `json:"logical_version"`
	FileVersion       int     `json:"file_version"`
	EffectiveAt       *int64  `json:"effective_at"`
	DeliveredLate     bool    `json:"delivered_late"`
	Target            string  `json:"target"`
	OwnerReadable     bool    `json:"owner_readable"`
	Visible           bool    `json:"visible"`
	Downloadable      bool    `json:"downloadable"`
	Invalidated       bool    `json:"invalidated"`
	HistoricalBasis   bool    `json:"historical_basis"`
	LegacyRecord      bool    `json:"legacy_record"`
	CompatibilityNote *string `json:"compatibility_note"`
}

// GenomeDeliveryGroup represents provenance for one formal or supplemental output group.
type GenomeDeliveryGroup struct {
	GroupID           string               `json:"group_id"`
	Category          string               `json:"category"`
	SourceExecutionID string               `json:"source_execution_id"`
	SourceAttemptSeq  int                  `json:"source_attempt_seq"`
	GroupRevision     int                  `json:"group_revision"`
	Target            string               `json:"target"`
	EffectiveAt       *int64               `json:"effective_at"`
	DeliveredLate     bool                 `json:"delivered_late"`
	LinkedLate        bool                 `json:"linked_late"`
	Files             []GenomeDeliveryFile `json:"files"`
	CompatibilityNote string               `json:"compatibility_note"`
	ScopeNote         string               `json:"scope_note"`
}

// GenomeDeliveryCandidate represents an unpublished candidate visible only to the owner.
type GenomeDeliveryCandidate struct {
	CandidateID       string `json:"candidate_id"`
	Item              string `json:"item"`
	SourceExecutionID string `json:"source_execution_id"`
	Status            string `json:"status"`
	Reason            string `json:"reason"`
}

// GenomeDeliveryReproductionDiff summarizes promised vs provided reproduction items.
type GenomeDeliveryReproductionDiff struct {
	PromisedItems []string `json:"promised_items"`
	ProvidedItems []string `json:"provided_items"`
	MissingItems  []string `json:"missing_items"`
	Substitutions []string `json:"substitutions"`
	Incomplete    bool     `json:"incomplete"`
}

// GenomeDeliveryControlIntent captures one independent control intent.
type GenomeDeliveryControlIntent struct {
	Action                string   `json:"action"`
	Source                string   `json:"source"`
	ForceRecompute        bool     `json:"force_recompute"`
	ReferenceIDs          []string `json:"reference_ids"`
	ConfirmationID        *string  `json:"confirmation_id"`
	StopLateDelivery      bool     `json:"stop_late_delivery"`
	Ambiguous             bool     `json:"ambiguous"`
	ClarificationRequired bool     `json:"clarification_required"`
	RawConflicts          []string `json:"raw_conflicts"`
}

// GenomeDeliveryView models Bot's genome-delivery 1.0.0 wire view for both
// confirmed v2 and downgraded legacy_readonly payloads.
type GenomeDeliveryView struct {
	ContractName               string                          `json:"contract_name,omitempty"`
	ContractGeneration         int                             `json:"contract_generation,omitempty"`
	ContractVersion            string                          `json:"contract_version"`
	ContractMode               string                          `json:"contract_mode"`
	Authorized                 bool                            `json:"authorized"`
	AccessScope                string                          `json:"access_scope,omitempty"`
	Surface                    string                          `json:"surface,omitempty"`
	RunID                      string                          `json:"run_id"`
	OriginalRunStatus          string                          `json:"original_run_status,omitempty"`
	Status                     string                          `json:"status,omitempty"`
	Files                      []GenomeDeliveryFile            `json:"files,omitempty"`
	FormalFiles                []GenomeDeliveryFile            `json:"formal_files,omitempty"`
	FormalGroups               []GenomeDeliveryGroup           `json:"formal_groups,omitempty"`
	Supplements                []GenomeDeliveryGroup           `json:"supplements,omitempty"`
	FormalMissing              []string                        `json:"formal_missing"`
	OptionalMissing            []string                        `json:"optional_missing,omitempty"`
	Candidates                 []GenomeDeliveryCandidate       `json:"candidates,omitempty"`
	Late                       bool                            `json:"late,omitempty"`
	Complete                   bool                            `json:"complete"`
	ActualDeliveryTimes        map[string]*int64               `json:"actual_delivery_times,omitempty"`
	ParentDeadlineUTC          *int64                          `json:"parent_deadline_utc,omitempty"`
	BotReady                   bool                            `json:"bot_ready,omitempty"`
	WebOwnerReadable           bool                            `json:"web_owner_readable,omitempty"`
	HistoricalService          string                          `json:"historical_service,omitempty"`
	Service                    string                          `json:"service"`
	CurrentGoalMet             bool                            `json:"current_goal_met,omitempty"`
	Reusable                   bool                            `json:"reusable"`
	ReusableReason             string                          `json:"reusable_reason,omitempty"`
	Axes                       *GenomeDeliveryAxes             `json:"axes,omitempty"`
	HistoricalBasis            []string                        `json:"historical_basis,omitempty"`
	ReproductionDiff           *GenomeDeliveryReproductionDiff `json:"reproduction_diff,omitempty"`
	CurrentWorkReportVersion   *int                            `json:"current_work_report_version,omitempty"`
	SingleRunReportRevision    int                             `json:"single_run_report_revision,omitempty"`
	PendingLateDeliveryStopped bool                            `json:"pending_late_delivery_stopped,omitempty"`
	LateDeliveryEligible       bool                            `json:"late_delivery_eligible,omitempty"`
	LegacyRecord               bool                            `json:"legacy_record,omitempty"`
	Retracted                  bool                            `json:"retracted,omitempty"`
	CanControl                 bool                            `json:"can_control,omitempty"`
	CanDownload                bool                            `json:"can_download,omitempty"`
	ControlIntents             []GenomeDeliveryControlIntent   `json:"control_intents,omitempty"`
	RejectionReasons           []string                        `json:"rejection_reasons"`
	DeploymentProfile          string                          `json:"deployment_profile,omitempty"`
	ResidualRisks              []string                        `json:"residual_risks,omitempty"`
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func nonNilDeliveryFiles(values []GenomeDeliveryFile) []GenomeDeliveryFile {
	if values == nil {
		return []GenomeDeliveryFile{}
	}
	return values
}

func normalizedDeliveryGroups(values []GenomeDeliveryGroup) []GenomeDeliveryGroup {
	if values == nil {
		return []GenomeDeliveryGroup{}
	}
	out := make([]GenomeDeliveryGroup, len(values))
	for i, group := range values {
		group.Files = nonNilDeliveryFiles(group.Files)
		out[i] = group
	}
	return out
}

func nonNilCandidates(values []GenomeDeliveryCandidate) []GenomeDeliveryCandidate {
	if values == nil {
		return []GenomeDeliveryCandidate{}
	}
	return values
}

func normalizedControlIntents(values []GenomeDeliveryControlIntent) []GenomeDeliveryControlIntent {
	if values == nil {
		return []GenomeDeliveryControlIntent{}
	}
	out := make([]GenomeDeliveryControlIntent, len(values))
	for i, intent := range values {
		intent.ReferenceIDs = nonNilStrings(intent.ReferenceIDs)
		intent.RawConflicts = nonNilStrings(intent.RawConflicts)
		out[i] = intent
	}
	return out
}

// MarshalJSON preserves exact v2 vs legacy_readonly wire shapes without
// dropping explicit false booleans or empty arrays on v2 or leaking v2 keys
// onto legacy_readonly envelopes.
func (v GenomeDeliveryView) MarshalJSON() ([]byte, error) {
	if v.ContractMode == GenomeDeliveryModeLegacyReadonly {
		type legacyWire struct {
			ContractVersion  string   `json:"contract_version"`
			ContractMode     string   `json:"contract_mode"`
			Authorized       bool     `json:"authorized"`
			RunID            string   `json:"run_id"`
			Status           string   `json:"status"`
			Service          string   `json:"service"`
			Complete         bool     `json:"complete"`
			FormalMissing    []string `json:"formal_missing"`
			Reusable         bool     `json:"reusable"`
			RejectionReasons []string `json:"rejection_reasons"`
		}
		return json.Marshal(legacyWire{
			ContractVersion:  v.ContractVersion,
			ContractMode:     v.ContractMode,
			Authorized:       v.Authorized,
			RunID:            v.RunID,
			Status:           v.Status,
			Service:          v.Service,
			Complete:         v.Complete,
			FormalMissing:    nonNilStrings(v.FormalMissing),
			Reusable:         v.Reusable,
			RejectionReasons: nonNilStrings(v.RejectionReasons),
		})
	}
	deliveryTimes := v.ActualDeliveryTimes
	if deliveryTimes == nil {
		deliveryTimes = map[string]*int64{}
	}
	diff := GenomeDeliveryReproductionDiff{
		PromisedItems: []string{},
		ProvidedItems: []string{},
		MissingItems:  []string{},
		Substitutions: []string{},
	}
	if v.ReproductionDiff != nil {
		diff = GenomeDeliveryReproductionDiff{
			PromisedItems: nonNilStrings(v.ReproductionDiff.PromisedItems),
			ProvidedItems: nonNilStrings(v.ReproductionDiff.ProvidedItems),
			MissingItems:  nonNilStrings(v.ReproductionDiff.MissingItems),
			Substitutions: nonNilStrings(v.ReproductionDiff.Substitutions),
			Incomplete:    v.ReproductionDiff.Incomplete,
		}
	}
	axes := GenomeDeliveryAxes{}
	if v.Axes != nil {
		axes = *v.Axes
	}
	type v2Wire struct {
		ContractName               string                         `json:"contract_name"`
		ContractGeneration         int                            `json:"contract_generation"`
		ContractVersion            string                         `json:"contract_version"`
		ContractMode               string                         `json:"contract_mode"`
		Authorized                 bool                           `json:"authorized"`
		AccessScope                string                         `json:"access_scope"`
		Surface                    string                         `json:"surface"`
		RunID                      string                         `json:"run_id"`
		OriginalRunStatus          string                         `json:"original_run_status"`
		Files                      []GenomeDeliveryFile           `json:"files"`
		FormalFiles                []GenomeDeliveryFile           `json:"formal_files"`
		FormalGroups               []GenomeDeliveryGroup          `json:"formal_groups"`
		Supplements                []GenomeDeliveryGroup          `json:"supplements"`
		FormalMissing              []string                       `json:"formal_missing"`
		OptionalMissing            []string                       `json:"optional_missing"`
		Candidates                 []GenomeDeliveryCandidate      `json:"candidates"`
		Late                       bool                           `json:"late"`
		Complete                   bool                           `json:"complete"`
		ActualDeliveryTimes        map[string]*int64              `json:"actual_delivery_times"`
		ParentDeadlineUTC          *int64                         `json:"parent_deadline_utc"`
		BotReady                   bool                           `json:"bot_ready"`
		WebOwnerReadable           bool                           `json:"web_owner_readable"`
		HistoricalService          string                         `json:"historical_service"`
		Service                    string                         `json:"service"`
		CurrentGoalMet             bool                           `json:"current_goal_met"`
		Reusable                   bool                           `json:"reusable"`
		ReusableReason             string                         `json:"reusable_reason"`
		Axes                       GenomeDeliveryAxes             `json:"axes"`
		HistoricalBasis            []string                       `json:"historical_basis"`
		ReproductionDiff           GenomeDeliveryReproductionDiff `json:"reproduction_diff"`
		CurrentWorkReportVersion   *int                           `json:"current_work_report_version"`
		SingleRunReportRevision    int                            `json:"single_run_report_revision"`
		PendingLateDeliveryStopped bool                           `json:"pending_late_delivery_stopped"`
		LateDeliveryEligible       bool                           `json:"late_delivery_eligible"`
		LegacyRecord               bool                           `json:"legacy_record"`
		Retracted                  bool                           `json:"retracted"`
		CanControl                 bool                           `json:"can_control"`
		CanDownload                bool                           `json:"can_download"`
		ControlIntents             []GenomeDeliveryControlIntent  `json:"control_intents"`
		RejectionReasons           []string                       `json:"rejection_reasons"`
		DeploymentProfile          string                         `json:"deployment_profile,omitempty"`
		ResidualRisks              []string                       `json:"residual_risks,omitempty"`
	}
	return json.Marshal(v2Wire{
		ContractName:               v.ContractName,
		ContractGeneration:         v.ContractGeneration,
		ContractVersion:            v.ContractVersion,
		ContractMode:               v.ContractMode,
		Authorized:                 v.Authorized,
		AccessScope:                v.AccessScope,
		Surface:                    v.Surface,
		RunID:                      v.RunID,
		OriginalRunStatus:          v.OriginalRunStatus,
		Files:                      nonNilDeliveryFiles(v.Files),
		FormalFiles:                nonNilDeliveryFiles(v.FormalFiles),
		FormalGroups:               normalizedDeliveryGroups(v.FormalGroups),
		Supplements:                normalizedDeliveryGroups(v.Supplements),
		FormalMissing:              nonNilStrings(v.FormalMissing),
		OptionalMissing:            nonNilStrings(v.OptionalMissing),
		Candidates:                 nonNilCandidates(v.Candidates),
		Late:                       v.Late,
		Complete:                   v.Complete,
		ActualDeliveryTimes:        deliveryTimes,
		ParentDeadlineUTC:          v.ParentDeadlineUTC,
		BotReady:                   v.BotReady,
		WebOwnerReadable:           v.WebOwnerReadable,
		HistoricalService:          v.HistoricalService,
		Service:                    v.Service,
		CurrentGoalMet:             v.CurrentGoalMet,
		Reusable:                   v.Reusable,
		ReusableReason:             v.ReusableReason,
		Axes:                       axes,
		HistoricalBasis:            nonNilStrings(v.HistoricalBasis),
		ReproductionDiff:           diff,
		CurrentWorkReportVersion:   v.CurrentWorkReportVersion,
		SingleRunReportRevision:    v.SingleRunReportRevision,
		PendingLateDeliveryStopped: v.PendingLateDeliveryStopped,
		LateDeliveryEligible:       v.LateDeliveryEligible,
		LegacyRecord:               v.LegacyRecord,
		Retracted:                  v.Retracted,
		CanControl:                 v.CanControl,
		CanDownload:                v.CanDownload,
		ControlIntents:             normalizedControlIntents(v.ControlIntents),
		RejectionReasons:           nonNilStrings(v.RejectionReasons),
		DeploymentProfile:          v.DeploymentProfile,
		ResidualRisks:              v.ResidualRisks,
	})
}

// applyDeliveryContractHeaders attaches the full confirmed genome-delivery
// 1.0.0 negotiation headers to an outbound Web→Bot /v2/executions/* request.
func applyDeliveryContractHeaders(req *http.Request) {
	if req == nil {
		return
	}
	req.Header.Set(GenomeDeliveryContractHeader, GenomeDeliveryContractVersion)
	req.Header.Set(GenomeDeliveryConfirmedHeader, "true")
	req.Header.Set(GenomeDeliveryCapabilitiesHeader, GenomeDeliveryFullCapabilities)
}

func (c *Client) applyDeliveryHeaders(req *http.Request) {
	if req == nil {
		return
	}
	if c == nil || c.deliveryNegotiation == nil {
		applyDeliveryContractHeaders(req)
		return
	}
	cfg := c.deliveryNegotiation
	if cfg.OmitHeaders {
		return
	}
	if strings.TrimSpace(cfg.ContractVersion) != "" {
		req.Header.Set(GenomeDeliveryContractHeader, strings.TrimSpace(cfg.ContractVersion))
	}
	if cfg.Confirmed {
		req.Header.Set(GenomeDeliveryConfirmedHeader, "true")
	} else {
		req.Header.Set(GenomeDeliveryConfirmedHeader, "false")
	}
	if len(cfg.Capabilities) > 0 {
		req.Header.Set(GenomeDeliveryCapabilitiesHeader, strings.Join(cfg.Capabilities, ","))
	} else {
		req.Header.Set(GenomeDeliveryCapabilitiesHeader, "none")
	}
}

func isForbiddenGenomeDeliveryKey(key string) bool {
	_, forbidden := genomeDeliveryForbiddenPrivateKeys[strings.ToLower(strings.TrimSpace(key))]
	return forbidden
}

// MentionsForbiddenGenomeDeliveryKey reports whether text references any of
// the 25 forbidden private genome-delivery field names.
func MentionsForbiddenGenomeDeliveryKey(text string) bool {
	lower := strings.ToLower(text)
	for key := range genomeDeliveryForbiddenPrivateKeys {
		if strings.Contains(lower, key) {
			return true
		}
	}
	return false
}

func scanRawDeliveryJSONKeys(decoder *json.Decoder, depth int, topLevelKeys map[string]struct{}) error {
	if depth > 32 {
		return errors.New("delivery_view nesting exceeds limit")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("delivery_view key is not a string")
			}
			if _, duplicate := seen[key]; duplicate {
				return fmt.Errorf("%w: %q", errDuplicateJSONKey, key)
			}
			seen[key] = struct{}{}
			if isForbiddenGenomeDeliveryKey(key) {
				return fmt.Errorf("delivery_view: forbidden private field %q", key)
			}
			if depth == 0 && topLevelKeys != nil {
				topLevelKeys[key] = struct{}{}
			}
			if err := scanRawDeliveryJSONKeys(decoder, depth+1, nil); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim('}') {
			return errors.New("delivery_view object did not close")
		}
	case '[':
		for decoder.More() {
			if err := scanRawDeliveryJSONKeys(decoder, depth+1, nil); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim(']') {
			return errors.New("delivery_view array did not close")
		}
	default:
		return errors.New("delivery_view unexpected JSON delimiter")
	}
	return nil
}

// ValidateRawGenomeDeliveryView rejects duplicate keys, all 25 forbidden
// private keys at any depth, and mismatched top-level keys for v2 vs
// legacy_readonly envelopes before or alongside struct decoding.
func ValidateRawGenomeDeliveryView(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("delivery_view must be a JSON object")
	}
	topLevelKeys := make(map[string]struct{})
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := scanRawDeliveryJSONKeys(decoder, 0, topLevelKeys); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("delivery_view trailing JSON data")
		}
		return err
	}
	var modeHeader struct {
		ContractMode *string `json:"contract_mode"`
	}
	if err := json.Unmarshal(trimmed, &modeHeader); err != nil || modeHeader.ContractMode == nil {
		return errors.New("delivery_view: contract_mode is required")
	}
	switch *modeHeader.ContractMode {
	case GenomeDeliveryModeLegacyReadonly:
		for key := range topLevelKeys {
			if _, ok := genomeDeliveryLegacyReadonlyKeys[key]; !ok {
				return fmt.Errorf("delivery_view: disallowed legacy_readonly field %q", key)
			}
		}
		for required := range genomeDeliveryLegacyReadonlyKeys {
			if _, ok := topLevelKeys[required]; !ok {
				return fmt.Errorf("delivery_view: missing legacy_readonly field %q", required)
			}
		}
	case GenomeDeliveryModeV2:
		for key := range topLevelKeys {
			if _, ok := genomeDeliveryV2Keys[key]; !ok {
				return fmt.Errorf("delivery_view: disallowed v2 field %q", key)
			}
		}
		for _, required := range []string{
			"contract_name", "contract_generation", "contract_version", "contract_mode",
			"authorized", "access_scope", "surface", "run_id", "original_run_status",
			"axes", "reproduction_diff",
		} {
			if _, ok := topLevelKeys[required]; !ok {
				return fmt.Errorf("delivery_view: missing v2 field %q", required)
			}
		}
		if err := validateRawOptionalDeploymentMetadata(trimmed, topLevelKeys); err != nil {
			return err
		}
	default:
		return errors.New("delivery_view: unsupported contract_mode")
	}
	return nil
}

func validateGenomeDeliveryResidualRisks(risks []string) error {
	if len(risks) > maxDeliveryResidualRisks {
		return errors.New("delivery_view: residual_risks exceeds limit")
	}
	for _, risk := range risks {
		cleaned := strings.TrimSpace(risk)
		if cleaned == "" ||
			utf8.RuneCountInString(cleaned) > maxDeliveryResidualRiskLen ||
			strings.ContainsAny(risk, "\x00\r\n\t") {
			return errors.New("delivery_view: invalid residual_risks entry")
		}
		if MentionsForbiddenGenomeDeliveryKey(risk) {
			return fmt.Errorf("%w: residual_risks entry references forbidden key", ErrDeliveryForbiddenPrivateField)
		}
	}
	return nil
}

func validateRawOptionalDeploymentMetadata(trimmed []byte, topLevelKeys map[string]struct{}) error {
	_, hasProfile := topLevelKeys["deployment_profile"]
	_, hasRisks := topLevelKeys["residual_risks"]
	if !hasProfile && !hasRisks {
		return nil
	}
	var optional struct {
		DeploymentProfile json.RawMessage `json:"deployment_profile"`
		ResidualRisks     json.RawMessage `json:"residual_risks"`
	}
	if err := json.Unmarshal(trimmed, &optional); err != nil {
		return errors.New("delivery_view: invalid deployment metadata")
	}
	if hasProfile {
		rawProfile := bytes.TrimSpace(optional.DeploymentProfile)
		if len(rawProfile) == 0 || rawProfile[0] != '"' {
			return errors.New("delivery_view: invalid deployment_profile")
		}
		var profile string
		if err := json.Unmarshal(rawProfile, &profile); err != nil {
			return errors.New("delivery_view: invalid deployment_profile")
		}
		if _, ok := genomeDeliveryDeploymentProfiles[profile]; !ok {
			return errors.New("delivery_view: invalid deployment_profile")
		}
	}
	if hasRisks {
		rawRisks := bytes.TrimSpace(optional.ResidualRisks)
		if len(rawRisks) == 0 || rawRisks[0] != '[' {
			return errors.New("delivery_view: invalid residual_risks")
		}
		var rawItems []json.RawMessage
		if err := json.Unmarshal(rawRisks, &rawItems); err != nil {
			return errors.New("delivery_view: invalid residual_risks")
		}
		if len(rawItems) > maxDeliveryResidualRisks {
			return errors.New("delivery_view: residual_risks exceeds limit")
		}
		risks := make([]string, 0, len(rawItems))
		for _, item := range rawItems {
			trimmedItem := bytes.TrimSpace(item)
			if len(trimmedItem) == 0 || trimmedItem[0] != '"' {
				return errors.New("delivery_view: invalid residual_risks entry")
			}
			var decoded string
			if err := json.Unmarshal(trimmedItem, &decoded); err != nil {
				return errors.New("delivery_view: invalid residual_risks entry")
			}
			risks = append(risks, decoded)
		}
		if err := validateGenomeDeliveryResidualRisks(risks); err != nil {
			return err
		}
	}
	return nil
}

func validateGenomeDeliveryFile(entry GenomeDeliveryFile, expectedCategory string) error {
	if strings.TrimSpace(entry.FileID) == "" ||
		strings.TrimSpace(entry.Name) == "" ||
		strings.TrimSpace(entry.Item) == "" ||
		strings.TrimSpace(entry.GroupID) == "" ||
		strings.TrimSpace(entry.SourceExecutionID) == "" {
		return errors.New("delivery_view: invalid file identity")
	}
	if entry.Category != expectedCategory {
		return fmt.Errorf("delivery_view: file category %q violates %s boundary", entry.Category, expectedCategory)
	}
	if _, ok := genomeDeliveryTargets[entry.Target]; !ok {
		return errors.New("delivery_view: invalid file target")
	}
	if entry.SourceAttemptSeq < 0 || entry.LogicalVersion < 1 || entry.FileVersion < 1 {
		return errors.New("delivery_view: invalid file versioning")
	}
	return nil
}

func validateGenomeDeliveryGroup(group GenomeDeliveryGroup, expectedCategory string) error {
	if strings.TrimSpace(group.GroupID) == "" || strings.TrimSpace(group.SourceExecutionID) == "" {
		return errors.New("delivery_view: invalid group identity")
	}
	if group.Category != expectedCategory {
		return fmt.Errorf("delivery_view: group category %q violates %s boundary", group.Category, expectedCategory)
	}
	if _, ok := genomeDeliveryTargets[group.Target]; !ok {
		return errors.New("delivery_view: invalid group target")
	}
	if group.SourceAttemptSeq < 0 || group.GroupRevision < 1 {
		return errors.New("delivery_view: invalid group revision")
	}
	for _, entry := range group.Files {
		if err := validateGenomeDeliveryFile(entry, expectedCategory); err != nil {
			return err
		}
	}
	return nil
}

// ValidateGenomeDeliveryView enforces semantic validity and all
// anti-conflation invariants on a decoded GenomeDeliveryView.
func ValidateGenomeDeliveryView(dv *GenomeDeliveryView) error {
	if dv == nil {
		return errors.New("delivery_view is required")
	}
	switch dv.ContractMode {
	case GenomeDeliveryModeLegacyReadonly:
		if strings.TrimSpace(dv.ContractVersion) == "" ||
			strings.TrimSpace(dv.Status) == "" ||
			strings.TrimSpace(dv.Service) == "" {
			return errors.New("delivery_view: invalid legacy_readonly metadata")
		}
		if dv.Reusable {
			return errors.New("delivery_view: legacy_readonly cannot be reusable")
		}
		if len(dv.FormalMissing) > 0 && dv.Complete {
			return errors.New("delivery_view: formal_missing cannot be complete")
		}
		if dv.Axes != nil || dv.ReproductionDiff != nil ||
			len(dv.Files) > 0 || len(dv.FormalFiles) > 0 ||
			len(dv.FormalGroups) > 0 || len(dv.Supplements) > 0 ||
			len(dv.Candidates) > 0 || len(dv.ControlIntents) > 0 ||
			strings.TrimSpace(dv.DeploymentProfile) != "" || len(dv.ResidualRisks) > 0 {
			return errors.New("delivery_view: legacy_readonly must not carry v2 fields")
		}
		return nil

	case GenomeDeliveryModeV2:
		if dv.ContractName != GenomeDeliveryContractName ||
			dv.ContractGeneration != GenomeDeliveryContractGeneration ||
			dv.ContractVersion != GenomeDeliveryContractVersion {
			return errors.New("delivery_view: invalid v2 contract header")
		}
		if strings.TrimSpace(dv.Status) != "" {
			return errors.New("delivery_view: v2 must not set legacy status field")
		}
		if _, ok := genomeDeliveryAccessScopes[dv.AccessScope]; !ok {
			return errors.New("delivery_view: invalid access_scope")
		}
		if _, ok := genomeDeliverySurfaces[dv.Surface]; !ok {
			return errors.New("delivery_view: invalid surface")
		}
		if strings.TrimSpace(dv.OriginalRunStatus) == "" ||
			strings.TrimSpace(dv.HistoricalService) == "" ||
			strings.TrimSpace(dv.Service) == "" {
			return errors.New("delivery_view: missing required status or service")
		}
		if dv.Axes == nil {
			return errors.New("delivery_view: axes is required")
		}
		if strings.TrimSpace(dv.Axes.Execution) == "" ||
			strings.TrimSpace(dv.Axes.Delivery) == "" ||
			strings.TrimSpace(dv.Axes.Service) == "" ||
			strings.TrimSpace(dv.Axes.Goal) == "" ||
			strings.TrimSpace(dv.Axes.Reproduction) == "" ||
			strings.TrimSpace(dv.Axes.Reuse) == "" {
			return errors.New("delivery_view: all six verdict axes are required")
		}
		if dv.ReproductionDiff == nil {
			return errors.New("delivery_view: reproduction_diff is required")
		}
		for key := range dv.ActualDeliveryTimes {
			if isForbiddenGenomeDeliveryKey(key) {
				return fmt.Errorf("delivery_view: forbidden private field %q", key)
			}
		}
		// Anti-conflation 1 & 2: strict formal vs supplemental separation.
		for _, entry := range dv.Files {
			if err := validateGenomeDeliveryFile(entry, "formal"); err != nil {
				return err
			}
		}
		for _, entry := range dv.FormalFiles {
			if err := validateGenomeDeliveryFile(entry, "formal"); err != nil {
				return err
			}
		}
		for _, group := range dv.FormalGroups {
			if err := validateGenomeDeliveryGroup(group, "formal"); err != nil {
				return err
			}
		}
		for _, group := range dv.Supplements {
			if err := validateGenomeDeliveryGroup(group, "supplemental"); err != nil {
				return err
			}
		}
		// Anti-conflation 3: Bot-side readiness without Web owner readback
		// never maps to Web service success or complete.
		if dv.BotReady && !dv.WebOwnerReadable {
			if dv.Service == "success" || dv.Axes.Service == "success" {
				return errors.New("delivery_view: bot_completion_mapped_to_web_success")
			}
			if dv.Complete {
				return errors.New("delivery_view: bot_completion_marked_complete")
			}
		}
		// Anti-conflation 4: Supplements or missing formal deliverables can never be complete.
		if len(dv.FormalMissing) > 0 && dv.Complete {
			if len(dv.Supplements) > 0 {
				return errors.New("delivery_view: supplemental_filled_formal_gap")
			}
			return errors.New("delivery_view: formal_missing cannot be complete")
		}
		// Anti-conflation 5: Pre-isolation legacy records are never reusable.
		if dv.LegacyRecord && dv.Reusable {
			return errors.New("delivery_view: legacy_record cannot be reusable")
		}
		// Surface/actor isolation invariants.
		if !dv.Authorized || dv.AccessScope == "denied" {
			if dv.Authorized || dv.AccessScope != "denied" ||
				len(dv.Files) > 0 || len(dv.FormalFiles) > 0 ||
				len(dv.FormalGroups) > 0 || len(dv.Supplements) > 0 ||
				len(dv.Candidates) > 0 || dv.CanControl || dv.CanDownload ||
				dv.DeploymentProfile != "" || len(dv.ResidualRisks) > 0 {
				return errors.New("delivery_view: denied scope leaked files, candidates, or capabilities")
			}
		}
		if dv.AccessScope == "delegated_file" && (len(dv.Candidates) > 0 || dv.CanControl) {
			return errors.New("delivery_view: delegated scope leaked candidates or control")
		}
		for _, candidate := range dv.Candidates {
			if strings.TrimSpace(candidate.CandidateID) == "" ||
				strings.TrimSpace(candidate.Item) == "" ||
				strings.TrimSpace(candidate.SourceExecutionID) == "" ||
				strings.TrimSpace(candidate.Status) == "" {
				return errors.New("delivery_view: invalid candidate entry")
			}
		}
		for _, intent := range dv.ControlIntents {
			if _, ok := genomeDeliveryControlActions[intent.Action]; !ok {
				return errors.New("delivery_view: invalid control_intent action")
			}
			if _, ok := genomeDeliveryControlSources[intent.Source]; !ok {
				return errors.New("delivery_view: invalid control_intent source")
			}
		}
		if dv.DeploymentProfile != "" {
			if _, ok := genomeDeliveryDeploymentProfiles[dv.DeploymentProfile]; !ok {
				return errors.New("delivery_view: invalid deployment_profile")
			}
		}
		if len(dv.ResidualRisks) > 0 {
			if err := validateGenomeDeliveryResidualRisks(dv.ResidualRisks); err != nil {
				return err
			}
		}
		return nil

	default:
		return errors.New("delivery_view: unsupported contract_mode")
	}
}

// DecodeGenomeDeliveryView strictly decodes and validates one genome-delivery
// wire object (v2 or legacy_readonly), rejecting unknown fields, duplicate
// keys, forbidden private keys, and anti-conflation violations.
func DecodeGenomeDeliveryView(raw json.RawMessage) (*GenomeDeliveryView, error) {
	if err := ValidateRawGenomeDeliveryView(raw); err != nil {
		return nil, err
	}
	var view GenomeDeliveryView
	if err := decodeStrictResultJSON(raw, &view); err != nil {
		return nil, fmt.Errorf("delivery_view: %w", err)
	}
	if err := ValidateGenomeDeliveryView(&view); err != nil {
		return nil, err
	}
	return &view, nil
}

func validateRawExecutionProjectionDeliveryViewV2(projectionJSON []byte) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(projectionJSON, &envelope); err != nil {
		return errors.New("invalid execution projection v2")
	}
	rawDeliveryView, present := envelope["delivery_view"]
	if !present {
		return nil
	}
	trimmed := bytes.TrimSpace(rawDeliveryView)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return ValidateRawGenomeDeliveryView(trimmed)
}

// ValidateNoForbiddenDeliveryJSONKeys scans a raw JSON payload recursively and
// rejects duplicate object keys or any of the 25 forbidden private field names.
func ValidateNoForbiddenDeliveryJSONKeys(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errors.New("delivery payload: empty json")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := scanRawDeliveryJSONKeys(decoder, 0, nil); err != nil {
		if strings.Contains(err.Error(), "forbidden private field") {
			return fmt.Errorf("%w: %v", ErrDeliveryForbiddenPrivateField, err)
		}
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("delivery payload: trailing json token")
	}
	return nil
}

func validateDeliveryIdentifier(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" ||
		utf8.RuneCountInString(trimmed) > maxDeliveryIdentifierLen ||
		strings.ContainsAny(trimmed, "\x00\r\n\t") ||
		MentionsForbiddenGenomeDeliveryKey(trimmed) {
		return "", ErrInvalidDeliveryControls
	}
	return trimmed, nil
}

// ValidateDeliveryControls deep-copies and strictly validates independent V2
// admission delivery controls. Empty controls normalize to (nil, nil).
func ValidateDeliveryControls(controls *DeliveryControlsRequest) (*DeliveryControlsRequest, error) {
	if controls == nil {
		return nil, nil
	}
	if len(controls.ReferenceIDs) > maxDeliveryReferenceIDs {
		return nil, ErrInvalidDeliveryControls
	}
	var refs []string
	if len(controls.ReferenceIDs) > 0 {
		seen := make(map[string]struct{}, len(controls.ReferenceIDs))
		refs = make([]string, 0, len(controls.ReferenceIDs))
		for _, item := range controls.ReferenceIDs {
			cleaned, err := validateDeliveryIdentifier(item)
			if err != nil {
				return nil, err
			}
			if _, dup := seen[cleaned]; dup {
				continue
			}
			seen[cleaned] = struct{}{}
			refs = append(refs, cleaned)
		}
	}
	confirmationID := ""
	if strings.TrimSpace(controls.ConfirmationID) != "" {
		cleaned, err := validateDeliveryIdentifier(controls.ConfirmationID)
		if err != nil {
			return nil, err
		}
		confirmationID = cleaned
	} else if controls.ConfirmationID != "" {
		return nil, ErrInvalidDeliveryControls
	}
	if !controls.Recompute && len(refs) == 0 && confirmationID == "" {
		return nil, nil
	}
	return &DeliveryControlsRequest{
		Recompute:      controls.Recompute,
		ReferenceIDs:   refs,
		ConfirmationID: confirmationID,
	}, nil
}

// DecodeDeliveryControlsJSON strictly decodes V2 admission delivery_controls,
// rejecting forbidden private fields, stop_pending_late_delivery on admission,
// unknown keys, duplicate keys, and invalid identifiers.
func DecodeDeliveryControlsJSON(raw []byte) (*DeliveryControlsRequest, error) {
	if len(raw) > maxDeliveryControlsBytes {
		return nil, ErrInvalidDeliveryControls
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return nil, ErrInvalidDeliveryControls
	}
	topLevelKeys := make(map[string]struct{})
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := scanRawDeliveryJSONKeys(decoder, 0, topLevelKeys); err != nil {
		if strings.Contains(err.Error(), "forbidden private field") {
			return nil, ErrDeliveryForbiddenPrivateField
		}
		return nil, ErrInvalidDeliveryControls
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, ErrInvalidDeliveryControls
	}
	if _, hasStop := topLevelKeys["stop_pending_late_delivery"]; hasStop {
		return nil, ErrUnsupportedDeliveryControl
	}
	var decoded DeliveryControlsRequest
	if err := decodeStrictResultJSON(trimmed, &decoded); err != nil {
		return nil, ErrInvalidDeliveryControls
	}
	return ValidateDeliveryControls(&decoded)
}

// ValidateReadbackTimestampUTC parses an optional RFC3339 UTC timestamp and
// returns its canonical "...Z" string representation.
func ValidateReadbackTimestampUTC(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, cleaned)
	if err != nil {
		return "", errors.New("delivery_readback: web_effective_at must be an ISO-8601 UTC timestamp")
	}
	_, offset := parsed.Zone()
	if offset != 0 {
		return "", errors.New("delivery_readback: web_effective_at must use UTC offset")
	}
	return parsed.UTC().Format(time.RFC3339Nano), nil
}

// DecodeStopLateDeliveryRequestJSON strictly decodes optional JSON for
// POST /api/v1/executions/:execution_id/delivery/stop-late-delivery.
func DecodeStopLateDeliveryRequestJSON(raw []byte) (ExecutionStopLateDeliveryRequestV2, error) {
	if len(raw) > maxDeliveryControlsBytes {
		return ExecutionStopLateDeliveryRequestV2{}, ErrInvalidDeliveryControls
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ExecutionStopLateDeliveryRequestV2{StopPendingLateDelivery: true}, nil
	}
	if trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return ExecutionStopLateDeliveryRequestV2{}, ErrInvalidDeliveryControls
	}
	if err := ValidateNoForbiddenDeliveryJSONKeys(trimmed); err != nil {
		if errors.Is(err, ErrDeliveryForbiddenPrivateField) {
			return ExecutionStopLateDeliveryRequestV2{}, ErrDeliveryForbiddenPrivateField
		}
		return ExecutionStopLateDeliveryRequestV2{}, ErrInvalidDeliveryControls
	}
	var body struct {
		StopPendingLateDelivery *bool   `json:"stop_pending_late_delivery"`
		Reason                  *string `json:"reason"`
	}
	if err := decodeStrictResultJSON(trimmed, &body); err != nil {
		return ExecutionStopLateDeliveryRequestV2{}, ErrInvalidDeliveryControls
	}
	if body.StopPendingLateDelivery != nil && !*body.StopPendingLateDelivery {
		return ExecutionStopLateDeliveryRequestV2{}, ErrInvalidDeliveryControls
	}
	reason := ""
	if body.Reason != nil {
		cleaned := strings.TrimSpace(*body.Reason)
		if cleaned == "" ||
			utf8.RuneCountInString(cleaned) > maxDeliveryStopReasonLen ||
			strings.ContainsAny(cleaned, "\x00\r\n\t") ||
			MentionsForbiddenGenomeDeliveryKey(cleaned) {
			return ExecutionStopLateDeliveryRequestV2{}, ErrInvalidDeliveryControls
		}
		reason = cleaned
	}
	return ExecutionStopLateDeliveryRequestV2{
		StopPendingLateDelivery: true,
		Reason:                  reason,
	}, nil
}
