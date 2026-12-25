package api_service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"phytomni-server/common/citation"
	rxBot "phytomni-server/external/bot"
	rxLog "phytomni-server/log"
	"phytomni-server/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	executionWorkerLease         = 30 * time.Second
	executionWorkerBatch         = 25
	executionDispatchMaxAttempts = 6
)

type ExecutionWorkerStats struct {
	Claimed      int
	Acknowledged int
	Retried      int
	Reconciled   int
	Rejected     int
	DeadLettered int
	Projected    int
	Error        error
}

func botArgumentsForCommand(command canonicalMessageExecutionCommand) (map[string]any, error) {
	verification, err := rxBot.ValidateVerificationRequest(command.Verification)
	if err != nil {
		return nil, err
	}
	deliveryControls, err := rxBot.ValidateDeliveryControls(command.DeliveryControls)
	if err != nil {
		return nil, err
	}
	if verification != nil && verification.RequestKind == "recheck" {
		if command.AgentSlug != expertRouterAgentSlug && !rxBot.IsCoveredClaimVerificationAgent(command.AgentSlug) {
			return nil, fmt.Errorf("verification controls are not supported for %s", command.AgentSlug)
		}
		if strings.TrimSpace(command.Query) != "" || len(command.Attachments) > 0 ||
			command.GeneID != "" || command.ToID != "" || command.SpeciesCode != "" ||
			(command.InteropMode != "" && command.InteropMode != "off") ||
			len(command.InteropTargets) > 0 ||
			deliveryControls != nil {
			return nil, errors.New("recheck verification forbids mixing business inputs")
		}
		args := map[string]any{"verification": verification}
		if command.Locale == "en-US" || command.Locale == "zh-CN" {
			args["locale"] = command.Locale
		}
		return args, nil
	}
	if command.AgentSlug == expertRouterAgentSlug {
		args := map[string]any{
			"__query":                command.Query,
			"__allowed_tools":        append([]string(nil), command.AllowedTools...),
			"__dialogue_id":          command.DialogueID,
			"locale":                 command.Locale,
			"__user_message_id":      command.UserMessageID,
			"__assistant_message_id": command.AssistantMessageID,
		}
		if command.Conversation != nil {
			args["__conversation"] = command.Conversation
		}
		if len(command.Attachments) > 0 {
			args["__attachments"] = append([]rxBot.AssetAttachmentRef(nil), command.Attachments...)
			args["__attachment_owner"] = command.OwnerRef
		}
		if verification != nil {
			args["verification"] = verification
		}
		if deliveryControls != nil {
			args["delivery_controls"] = deliveryControls
		}
		return args, nil
	}
	args, err := rxBot.BuildAgentArguments(command.AgentSlug, rxBot.AgentArgumentInput{
		UserQuery: command.Query, HasAttachments: len(command.Attachments) > 0,
		GeneID: command.GeneID, ToID: command.ToID, SpeciesCode: command.SpeciesCode,
		InteropMode: command.InteropMode, InteropTargets: command.InteropTargets,
		Verification: verification, DeliveryControls: deliveryControls,
	})
	if err != nil {
		return nil, err
	}
	args["locale"] = command.Locale
	args["__user_message_id"] = command.UserMessageID
	args["__assistant_message_id"] = command.AssistantMessageID
	if command.Conversation != nil {
		args["__conversation"] = command.Conversation
		args["__query"] = command.Query
		args["__allowed_tools"] = append([]string(nil), command.AllowedTools...)
		args["__dialogue_id"] = command.DialogueID
		if command.RequestedTool != "" {
			args["__forced_tool"] = command.RequestedTool
		}
	}
	// Native upload resolution remains Bot-owned. These opaque identities are
	// private dispatcher metadata and are never accepted as paths by a tool.
	if len(command.Attachments) > 0 {
		args["__attachments"] = append([]rxBot.AssetAttachmentRef(nil), command.Attachments...)
		args["__attachment_owner"] = command.OwnerRef
		args["__agent_slug"] = command.AgentSlug
	}
	return args, nil
}

// Mask any ambient actor on queue scans. Item SQL overrides just the two
// SqlLogger keys, preserving worker cancellation and deadlines.
type executionAuditContext struct {
	context.Context
	username string
	userID   int64
}

func (c executionAuditContext) Value(key any) any {
	switch key {
	case "username":
		return c.username
	case "user_id":
		return c.userID
	}
	return c.Context.Value(key)
}

func decodeExecutionCommand(raw, owner, executionID string) *canonicalMessageExecutionCommand {
	var command canonicalMessageExecutionCommand
	if err := json.Unmarshal([]byte(raw), &command); err != nil ||
		owner == "" || executionID == "" || command.OwnerRef != owner || command.ExecutionID != executionID {
		return nil
	}
	return &command
}

func (command *canonicalMessageExecutionCommand) auditContext(worker context.Context) context.Context {
	ctx := executionAuditContext{Context: worker}
	if command != nil && command.AuditUserID > 0 {
		ctx.username, ctx.userID = command.OwnerRef, command.AuditUserID
	}
	return ctx
}

func (ps *Service) claimExecutionOutbox(ctx context.Context, workerID string) (*model.QuestionAgentExecutionOutbox, *canonicalMessageExecutionCommand, error) {
	now := time.Now().UTC()
	var claimed model.QuestionAgentExecutionOutbox
	var command *canonicalMessageExecutionCommand
	err := model.DB(ctx).Transaction(func(tx *gorm.DB) error {
		var row model.QuestionAgentExecutionOutbox
		err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("(state IN ? AND next_attempt_at <= ?) OR (state = ? AND lease_until < ?)", []string{"pending", "retry"}, now, "processing", now).
			Order("next_attempt_at ASC, id ASC").Take(&row).Error
		if err != nil {
			return err
		}
		wasExpiredLease := row.State == "processing" && row.LeaseUntil != nil && row.LeaseUntil.Before(now)
		leaseUntil := now.Add(executionWorkerLease)
		command = decodeExecutionCommand(row.CommandJSON, row.UserName, row.ExecutionID)
		result := tx.WithContext(command.auditContext(ctx)).Model(&model.QuestionAgentExecutionOutbox{}).
			Where("user_name = ? AND execution_id = ? AND revision = ?", row.UserName, row.ExecutionID, row.Revision).
			Updates(map[string]any{
				"state": "processing", "attempts": row.Attempts + 1,
				"lease_owner": workerID, "lease_until": leaseUntil, "revision": row.Revision + 1, "updated_at": now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		row.State, row.Attempts, row.Revision, row.UpdatedAt = "processing", row.Attempts+1, row.Revision+1, now
		row.LeaseOwner, row.LeaseUntil = &workerID, &leaseUntil
		if wasExpiredLease {
			observeExecutionMetricV2(metricLeaseStolen)
		}
		claimed = row
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &claimed, command, nil
}

type dispatchClassification string

const (
	dispatchRetry     dispatchClassification = "retry"
	dispatchReconcile dispatchClassification = "reconcile"
	dispatchReject    dispatchClassification = "reject"
)

type dispatchBoundaryState string

const (
	dispatchBoundaryNotEntered     dispatchBoundaryState = "not_entered"
	dispatchBoundaryEntered        dispatchBoundaryState = "entered"
	dispatchBoundaryDurablyClaimed dispatchBoundaryState = "durably_claimed"
)

type classifiedDispatchFailure struct {
	Classification dispatchClassification
	Code           string
	BoundaryState  dispatchBoundaryState
}

func classifyDispatchFailure(err error, boundary dispatchBoundaryState) classifiedDispatchFailure {
	if errors.Is(err, rxBot.ErrExecutionServiceTokenMissing) {
		return classifiedDispatchFailure{dispatchRetry, "service_auth_unavailable", dispatchBoundaryNotEntered}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, rxBot.ErrBotTimeout) {
		return classifiedDispatchFailure{dispatchRetry, "transport_timeout", boundary}
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return classifiedDispatchFailure{dispatchRetry, "transport_connection_failed", boundary}
	}
	var apiErr *rxBot.APIError
	if errors.As(err, &apiErr) {
		code := boundedDispatchCode(apiErr.Code)
		if code == "conversation_context_turn_in_progress" || code == "execution_already_reserved" {
			return classifiedDispatchFailure{dispatchReconcile, code, dispatchBoundaryDurablyClaimed}
		}
		if apiErr.Status == 429 {
			return classifiedDispatchFailure{dispatchRetry, "provider_rate_limited", boundary}
		}
		if apiErr.Status == 408 || apiErr.Status == 425 || apiErr.Status >= 500 || apiErr.Retryable {
			return classifiedDispatchFailure{dispatchRetry, "provider_unavailable", boundary}
		}
		if apiErr.Status >= 400 && apiErr.Status < 500 {
			if code == "" {
				code = "invalid_command"
			}
			return classifiedDispatchFailure{dispatchReject, code, boundary}
		}
	}
	return classifiedDispatchFailure{dispatchReconcile, "dispatch_unknown_after_boundary", boundary}
}

func boundedDispatchCode(code string) string {
	code = strings.TrimSpace(code)
	if len(code) > 64 {
		code = code[:64]
	}
	return code
}

func dispatchBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Second << min(attempt-1, 6)
	if delay > time.Minute {
		return time.Minute
	}
	return delay
}

func (ps *Service) settleDispatchFailureWithMeta(
	ctx context.Context,
	workerCtx context.Context,
	row *model.QuestionAgentExecutionOutbox,
	failure classifiedDispatchFailure,
	botRequestID string,
) (string, error) {
	now := time.Now().UTC()
	state := string(failure.Classification)
	if failure.Classification == dispatchReject {
		state = "rejected"
	}
	if failure.Classification == dispatchRetry && row.Attempts >= executionDispatchMaxAttempts {
		state = "reconcile"
	}
	updates := map[string]any{
		"state":              state,
		"classification":     string(failure.Classification),
		"boundary_state":     string(failure.BoundaryState),
		"first_error_code":   gorm.Expr("COALESCE(first_error_code, ?)", nullableString(failure.Code)),
		"last_error_code":    nullableString(failure.Code),
		"last_error_message": nil, "lease_owner": nil, "lease_until": nil, "updated_at": now,
		"revision": row.Revision + 1,
	}
	if state == "retry" {
		updates["next_attempt_at"] = now.Add(dispatchBackoff(row.Attempts))
	} else if state == "reconcile" {
		updates["next_reconcile_at"] = now
	}
	err := model.DB(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.WithContext(ctx).Model(&model.QuestionAgentExecutionOutbox{}).
			Where("user_name = ? AND execution_id = ? AND state = ? AND lease_owner = ? AND revision = ?", row.UserName, row.ExecutionID, "processing", *row.LeaseOwner, row.Revision).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		admissionUpdates := map[string]any{"tracking_health": "degraded", "updated_at": now}
		if state == "rejected" {
			terminal := "failed"
			admissionUpdates["status"] = terminal
			admissionUpdates["terminal_status"] = terminal
			admissionUpdates["terminal_at"] = now
		}
		if err := tx.WithContext(ctx).Model(&model.QuestionAgentExecutionAdmission{}).
			Where("user_name = ? AND execution_id = ?", row.UserName, row.ExecutionID).
			Updates(admissionUpdates).Error; err != nil {
			return err
		}
		if state == "rejected" {
			if err := tx.WithContext(ctx).Model(&model.ConversationTurnV2{}).
				Where("user_name = ? AND execution_id = ? AND delete_at IS NULL", row.UserName, row.ExecutionID).
				Updates(map[string]any{"status": "failed", "updated_at": now}).Error; err != nil {
				return err
			}
			if err := tx.WithContext(ctx).Model(&model.ConversationMessageV2{}).
				Where("user_name = ? AND execution_id = ? AND message_type = ?", row.UserName, row.ExecutionID, "assistant").
				Updates(map[string]any{"status": "failed", "updated_at": now}).Error; err != nil {
				return err
			}
		}
		ledgerCompute := ReliabilityComputeDegraded
		ledgerDelivery := ReliabilityDeliveryPending
		switch state {
		case "rejected":
			ledgerCompute = ReliabilityComputeFailed
			ledgerDelivery = ReliabilityDeliveryFailed
		case "reconcile":
			ledgerCompute = ReliabilityComputeUnknown
		}
		return updateReliabilityLedgerTx(workerCtx, tx, ReliabilityLedgerUpdate{
			Username:        row.UserName,
			ExecutionID:     row.ExecutionID,
			BotRequestID:    botRequestID,
			MinAttemptIndex: row.Attempts,
			ComputeOutcome:  ledgerCompute,
			DeliveryOutcome: ledgerDelivery,
			ErrorCode:       failure.Code,
			OccurredAt:      now,
		})
	})
	return state, err
}

func (ps *Service) DispatchExecutionOutboxOnce(ctx context.Context, workerID string) (ExecutionWorkerStats, error) {
	ctx = executionAuditContext{Context: ctx}
	stats := ExecutionWorkerStats{}
	for stats.Claimed < executionWorkerBatch {
		row, command, err := ps.claimExecutionOutbox(ctx, workerID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return stats, nil
		}
		if err != nil {
			return stats, err
		}
		stats.Claimed++
		observeExecutionMetricV2(metricDispatchClaimed)
		itemCtx := command.auditContext(ctx)
		if command == nil {
			state, settleErr := ps.settleDispatchFailureWithMeta(itemCtx, ctx, row, classifiedDispatchFailure{
				Classification: dispatchReject, Code: "poison_command", BoundaryState: dispatchBoundaryNotEntered,
			}, "")
			if settleErr != nil {
				return stats, settleErr
			}
			if state == "rejected" {
				stats.Rejected++
				observeExecutionMetricV2(metricDispatchRejected)
			}
			continue
		}
		arguments, err := botArgumentsForCommand(*command)
		if err != nil {
			state, settleErr := ps.settleDispatchFailureWithMeta(itemCtx, ctx, row, classifiedDispatchFailure{
				Classification: dispatchReject, Code: "invalid_command", BoundaryState: dispatchBoundaryNotEntered,
			}, "")
			if settleErr != nil {
				return stats, settleErr
			}
			if state == "rejected" {
				stats.Rejected++
				observeExecutionMetricV2(metricDispatchRejected)
			}
			continue
		}
		response, meta, err := ps.executionRuntimeClient().AdmitExecutionV2(ctx, rxBot.ExecutionAdmissionRequestV2{
			SchemaVersion: 2, OwnerRef: row.UserName, ExecutionID: row.ExecutionID,
			FingerprintVersion: command.FingerprintVersion, Fingerprint: command.Fingerprint,
			AgentSlug: command.AgentSlug, Arguments: arguments,
		})
		if err != nil {
			failure := classifyDispatchFailure(err, dispatchBoundaryEntered)
			state, settleErr := ps.settleDispatchFailureWithMeta(itemCtx, ctx, row, failure, meta.BotRequestID)
			if settleErr != nil {
				return stats, settleErr
			}
			switch state {
			case "retry":
				stats.Retried++
				observeExecutionMetricV2(metricDispatchRetried)
			case "reconcile":
				stats.Reconciled++
				observeExecutionMetricV2(metricDispatchReconciled)
			case "rejected":
				stats.Rejected++
				observeExecutionMetricV2(metricDispatchRejected)
			}
			continue
		}
		now := time.Now().UTC()
		err = model.DB(itemCtx).Transaction(func(tx *gorm.DB) error {
			result := tx.Model(&model.QuestionAgentExecutionOutbox{}).
				Where("user_name = ? AND execution_id = ? AND state = ? AND lease_owner = ? AND revision = ?", row.UserName, row.ExecutionID, "processing", *row.LeaseOwner, row.Revision).
				Updates(map[string]any{"state": "acknowledged", "acknowledged_at": now, "lease_owner": nil, "lease_until": nil, "revision": row.Revision + 1, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
			if err := tx.Model(&model.QuestionAgentExecutionAdmission{}).
				Where("user_name = ? AND execution_id = ? AND request_fingerprint = ?", row.UserName, row.ExecutionID, command.Fingerprint).
				Updates(map[string]any{
					"bot_run_id": nullableString(response.RunID), "status": response.Status,
					"dispatch_revision": response.SupervisorRevision, "last_bot_contact_at": now,
					"tracking_health": "healthy", "updated_at": now,
				}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.ConversationTurnV2{}).
				Where("user_name = ? AND execution_id = ? AND delete_at IS NULL", row.UserName, row.ExecutionID).
				Updates(map[string]any{"status": response.Status, "updated_at": now}).Error; err != nil {
				return err
			}
			return updateReliabilityLedgerTx(ctx, tx, ReliabilityLedgerUpdate{
				SubmissionID:    command.SubmissionID,
				Username:        row.UserName,
				ExecutionID:     row.ExecutionID,
				WebRequestID:    command.WebRequestID,
				BotRunID:        response.RunID,
				BotRequestID:    meta.BotRequestID,
				Pipeline:        command.Pipeline,
				Mode:            command.Mode,
				RequestedTool:   command.RequestedTool,
				SelectedTool:    sanitizeLedgerToolName(response.AgentSlug),
				MinAttemptIndex: row.Attempts,
				ComputeOutcome:  normalizeComputeOutcome(response.Status),
				ClearErrorCode:  true,
				OccurredAt:      now,
			})
		})
		if err != nil {
			return stats, err
		}
		stats.Acknowledged++
		observeExecutionMetricV2(metricDispatchAcknowledged)
	}
	return stats, nil
}

func parseEventTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Now().UTC()
	}
	return parsed.UTC()
}

// C3MessageClaimEvidenceRecord stores the revision-bound authorized C3 v2
// reference or unavailable state inside ConversationMessageV2.ClaimEvidenceJSON.
// Raw document text and snippets are never copied into this column.
type C3MessageClaimEvidenceRecord struct {
	SchemaVersion     int64                 `json:"schema_version"`
	OutputRevision    int64                 `json:"output_revision"`
	AnswerSHA256      string                `json:"answer_sha256"`
	DeliveryState     string                `json:"delivery_state"`
	ClaimEvidenceRef  *citation.EvidenceRef `json:"claim_evidence_ref,omitempty"`
	UnavailableReason *string               `json:"unavailable_reason,omitempty"`
}

func isC3MessageClaimEvidenceRecordJSON(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func isLowerHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// DecodeC3MessageClaimEvidenceRecord strictly decodes a persisted C3 v2 message record.
func DecodeC3MessageClaimEvidenceRecord(raw []byte) (*C3MessageClaimEvidenceRecord, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, ErrClaimEvidenceIntegrity
	}
	parsed, err := citation.DecodeStrictC3JSON(trimmed, "record")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj == nil {
		return nil, ErrClaimEvidenceIntegrity
	}
	allowed := map[string]struct{}{
		"schema_version":     {},
		"output_revision":    {},
		"answer_sha256":      {},
		"delivery_state":     {},
		"claim_evidence_ref": {},
		"unavailable_reason": {},
	}
	for key := range obj {
		if _, exists := allowed[key]; !exists {
			return nil, fmt.Errorf("%w: unknown field %q", ErrClaimEvidenceIntegrity, key)
		}
	}
	schemaVer, ok := obj["schema_version"].(int64)
	if !ok || schemaVer != 2 {
		return nil, ErrClaimEvidenceIntegrity
	}
	outputRevision, ok := obj["output_revision"].(int64)
	if !ok || outputRevision < 0 {
		return nil, ErrClaimEvidenceIntegrity
	}
	answerSHA256, ok := obj["answer_sha256"].(string)
	if !ok || !isLowerHex64(answerSHA256) {
		return nil, ErrClaimEvidenceIntegrity
	}
	deliveryState, ok := obj["delivery_state"].(string)
	if !ok {
		return nil, ErrClaimEvidenceIntegrity
	}
	rec := &C3MessageClaimEvidenceRecord{
		SchemaVersion:  schemaVer,
		OutputRevision: outputRevision,
		AnswerSHA256:   answerSHA256,
		DeliveryState:  deliveryState,
	}
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawFields); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	switch deliveryState {
	case citation.C3DeliveryReference:
		if reasonVal, hasReason := obj["unavailable_reason"]; hasReason && reasonVal != nil {
			return nil, ErrClaimEvidenceIntegrity
		}
		rawRef, hasRef := rawFields["claim_evidence_ref"]
		refTrimmed := bytes.TrimSpace(rawRef)
		if !hasRef || len(refTrimmed) == 0 || bytes.Equal(refTrimmed, []byte("null")) {
			return nil, ErrClaimEvidenceIntegrity
		}
		ref, err := citation.DecodeEvidenceRef(refTrimmed)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
		}
		id := ref.AnswerIdentity
		if id.Kind != "v2" || id.OutputRevision == nil ||
			*id.OutputRevision != rec.OutputRevision || id.AnswerSHA256 != rec.AnswerSHA256 {
			return nil, ErrClaimEvidenceIntegrity
		}
		rec.ClaimEvidenceRef = &ref
	case citation.C3DeliveryUnavailable:
		if refVal, hasRef := obj["claim_evidence_ref"]; hasRef && refVal != nil {
			return nil, ErrClaimEvidenceIntegrity
		}
		reason, ok := obj["unavailable_reason"].(string)
		if !ok || strings.TrimSpace(reason) == "" || utf8.RuneCountInString(reason) > 256 {
			return nil, ErrClaimEvidenceIntegrity
		}
		rec.UnavailableReason = &reason
	default:
		return nil, ErrClaimEvidenceIntegrity
	}
	return rec, nil
}

func c3MessageRecordEqual(a, b *C3MessageClaimEvidenceRecord) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.SchemaVersion != b.SchemaVersion ||
		a.OutputRevision != b.OutputRevision ||
		a.AnswerSHA256 != b.AnswerSHA256 ||
		a.DeliveryState != b.DeliveryState {
		return false
	}
	if (a.ClaimEvidenceRef == nil) != (b.ClaimEvidenceRef == nil) {
		return false
	}
	if a.ClaimEvidenceRef != nil && !citation.EvidenceRefEqual(*a.ClaimEvidenceRef, *b.ClaimEvidenceRef) {
		return false
	}
	if (a.UnavailableReason == nil) != (b.UnavailableReason == nil) {
		return false
	}
	if a.UnavailableReason != nil && *a.UnavailableReason != *b.UnavailableReason {
		return false
	}
	return true
}

func c3RecordFromEventState(state *rxBot.ExecutionClaimEvidenceStateV2, revision int64, digest string) *C3MessageClaimEvidenceRecord {
	if state == nil {
		return nil
	}
	rec := &C3MessageClaimEvidenceRecord{
		SchemaVersion:  2,
		OutputRevision: revision,
		AnswerSHA256:   digest,
		DeliveryState:  state.State,
	}
	if state.Ref != nil {
		refCopy := *state.Ref
		rec.ClaimEvidenceRef = &refCopy
	}
	if state.UnavailableReason != nil {
		reasonCopy := *state.UnavailableReason
		rec.UnavailableReason = &reasonCopy
	}
	return rec
}

type projectedMessageContent struct {
	MessageID          string
	Text               string
	Revision           int64
	Offset             int64
	TotalLength        int64
	ContentSHA         string
	Complete           bool
	SourceEvent        *string
	References         []model.ConversationCitationReferenceV2
	ClaimEvidence      []citation.ClaimEvidenceItem
	ClaimEvidenceState *C3MessageClaimEvidenceRecord
}

type projectedMessageChunk struct {
	index       int64
	baseOffset  int64
	offset      int64
	count       int64
	totalLength int64
	text        string
	digest      string
	eventID     string
	completed   bool
}

func payloadInt64(payload map[string]any, key string) (int64, bool) {
	value, ok := payload[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		converted := int64(typed)
		return converted, float64(converted) == typed
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case json.Number:
		converted, err := typed.Int64()
		return converted, err == nil
	default:
		return 0, false
	}
}

func legacyDerivedAssistantMessageID(executionID string) string {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(executionID)))
	return "msg:assistant:" + digest[:32]
}

func reconstructProjectedMessage(events []rxBot.ExecutionEventV2, executionID, expectedMessageID string) (*projectedMessageContent, error) {
	chunksByRevision := map[int64]map[int64]projectedMessageChunk{}
	claimEvidenceByRevision := map[int64][]citation.ClaimEvidenceItem{}
	claimEvidenceStateByRevision := map[int64]*C3MessageClaimEvidenceRecord{}
	var latestRevision int64
	var projectedMessageID string
	var projectedReferences []model.ConversationCitationReferenceV2
	for _, event := range events {
		if event.Type != "message.snapshot" && event.Type != "message.completed" {
			continue
		}
		if event.ExecutionID != executionID {
			return nil, errors.New("message event execution identity mismatch")
		}
		payload := event.PublicPayload
		messageID, _ := payload["message_id"].(string)
		if messageID == "" {
			messageID = expectedMessageID
		}
		if messageID == "" || expectedMessageID != "" && messageID != expectedMessageID && messageID != legacyDerivedAssistantMessageID(executionID) {
			return nil, errors.New("message event identity mismatch")
		}
		if projectedMessageID == "" {
			projectedMessageID = messageID
			if expectedMessageID != "" {
				projectedMessageID = expectedMessageID
			}
		}
		sourceMessageID, _ := payload["source_message_id"].(string)
		if sourceMessageID == "" {
			sourceMessageID = messageID
		}
		if sourceMessageID != messageID {
			return nil, errors.New("message event source identity mismatch")
		}
		text, ok := payload["text"].(string)
		if !ok {
			return nil, errors.New("message event text missing")
		}
		revision, ok := payloadInt64(payload, "output_revision")
		if !ok || revision < 1 {
			return nil, errors.New("message event revision invalid")
		}
		baseOffset, hasBase := payloadInt64(payload, "base_offset")
		offset, hasOffset := payloadInt64(payload, "offset")
		totalLength, hasTotal := payloadInt64(payload, "total_length")
		chunkIndex, hasIndex := payloadInt64(payload, "chunk_index")
		chunkCount, hasCount := payloadInt64(payload, "chunk_count")
		digest, hasDigest := payload["content_sha256"].(string)
		c3State, err := rxBot.ExtractExecutionClaimEvidenceStateV2(event)
		if err != nil {
			return nil, err
		}
		if c3State != nil {
			rec := c3RecordFromEventState(c3State, revision, digest)
			if existingRec, exists := claimEvidenceStateByRevision[revision]; exists && !c3MessageRecordEqual(existingRec, rec) {
				return nil, fmt.Errorf("%w: conflicting claim evidence state for revision %d", ErrClaimEvidenceConflict, revision)
			}
			claimEvidenceStateByRevision[revision] = rec
		}
		if event.Type == "message.completed" {
			if rawReferences, present := payload["references"]; present {
				references, err := decodeProjectedCitationReferences(rawReferences)
				if err != nil {
					return nil, err
				}
				projectedReferences = references
			}
			if rawClaims, present := payload["claim_evidence"]; present {
				claims, err := decodeProjectedClaimEvidence(rawClaims)
				if err != nil {
					return nil, err
				}
				if len(claims) > 0 {
					claimEvidenceByRevision[revision] = citation.DeduplicateClaimEvidence(
						append(claimEvidenceByRevision[revision], claims...),
					)
				}
			}
		}
		if !hasBase && hasOffset && !hasTotal && !hasIndex && !hasCount && !hasDigest {
			// Compatibility with bounded V2 events emitted before reconstructible
			// message facts were introduced. This path is read-only and does not
			// create a second projection model.
			baseOffset, totalLength, chunkIndex, chunkCount = 0, int64(len([]rune(text))), 0, 1
			digest = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
			hasBase, hasTotal, hasIndex, hasCount, hasDigest = true, true, true, true, true
		}
		if !hasBase || !hasOffset || !hasTotal || !hasIndex || !hasCount || !hasDigest ||
			baseOffset < 0 || offset != baseOffset+int64(len([]rune(text))) || totalLength < offset ||
			chunkIndex < 0 || chunkCount < 1 || chunkIndex >= chunkCount || len(digest) != 64 {
			return nil, errors.New("message event chunk metadata invalid")
		}
		if chunksByRevision[revision] == nil {
			chunksByRevision[revision] = map[int64]projectedMessageChunk{}
		}
		chunk := projectedMessageChunk{index: chunkIndex, baseOffset: baseOffset, offset: offset, count: chunkCount, totalLength: totalLength, text: text, digest: digest, eventID: event.EventID, completed: event.Type == "message.completed"}
		if existing, exists := chunksByRevision[revision][chunkIndex]; exists && existing != chunk {
			return nil, errors.New("conflicting message event chunk")
		}
		chunksByRevision[revision][chunkIndex] = chunk
		if revision > latestRevision {
			latestRevision = revision
		}
	}
	if latestRevision == 0 {
		return nil, nil
	}
	chunks := chunksByRevision[latestRevision]
	indices := make([]int64, 0, len(chunks))
	for index := range chunks {
		indices = append(indices, index)
	}
	sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
	var builder strings.Builder
	var offset, totalLength, chunkCount int64
	var expectedIndex int64
	var digest string
	var finalEvent *string
	for _, index := range indices {
		chunk := chunks[index]
		if chunk.index != expectedIndex {
			break
		}
		if chunk.baseOffset != offset {
			break
		}
		if digest == "" {
			digest, totalLength, chunkCount = chunk.digest, chunk.totalLength, chunk.count
		} else if digest != chunk.digest || totalLength != chunk.totalLength || chunkCount != chunk.count {
			return nil, errors.New("message event chunk contract drift")
		}
		builder.WriteString(chunk.text)
		offset = chunk.offset
		expectedIndex++
		if chunk.completed {
			eventID := chunk.eventID
			finalEvent = &eventID
		}
	}
	text := builder.String()
	complete := finalEvent != nil && int64(len(chunks)) == chunkCount && offset == totalLength
	if complete && fmt.Sprintf("%x", sha256.Sum256([]byte(text))) != digest {
		return nil, errors.New("message content digest mismatch")
	}
	return &projectedMessageContent{
		MessageID: projectedMessageID, Text: text, Revision: latestRevision,
		Offset: offset, TotalLength: totalLength, ContentSHA: digest,
		Complete: complete, SourceEvent: finalEvent, References: projectedReferences,
		ClaimEvidence:      claimEvidenceByRevision[latestRevision],
		ClaimEvidenceState: claimEvidenceStateByRevision[latestRevision],
	}, nil
}

func decodeProjectedClaimEvidence(value any) ([]citation.ClaimEvidenceItem, error) {
	normalized, err := rxBot.NormalizeExecutionClaimEvidenceV2(value)
	if err != nil {
		return nil, errors.New("invalid projected claim evidence")
	}
	return citation.RedactClaimEvidence(normalized, nil), nil
}

func decodeProjectedCitationReferences(value any) ([]model.ConversationCitationReferenceV2, error) {
	normalized, err := rxBot.NormalizeExecutionCitationReferencesV2(value)
	if err != nil {
		return nil, errors.New("invalid projected citation references")
	}
	encoded, err := json.Marshal(normalized)
	if err != nil || len(encoded) > 64*1024 {
		return nil, errors.New("invalid projected citation references")
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var references []model.ConversationCitationReferenceV2
	if err := decoder.Decode(&references); err != nil || len(references) > 64 {
		return nil, errors.New("invalid projected citation references")
	}
	return references, nil
}

func normalizeProjectedEventCitationReferences(event *rxBot.ExecutionEventV2) error {
	return normalizeProjectedEventCitationReferencesWithPolicy(event, nil)
}

func normalizeProjectedEventCitationReferencesWithPolicy(event *rxBot.ExecutionEventV2, canViewSourceExcerpt func(docID string) bool) error {
	if event == nil || (event.Type != "message.snapshot" && event.Type != "message.completed") {
		return nil
	}
	if references, present := event.PublicPayload["references"]; present {
		normalized, err := rxBot.NormalizeExecutionCitationReferencesV2(references)
		if err != nil {
			return err
		}
		event.PublicPayload["references"] = normalized
	}
	if claims, present := event.PublicPayload["claim_evidence"]; present {
		normalizedClaims, err := rxBot.NormalizeExecutionClaimEvidenceV2(claims)
		if err != nil {
			return err
		}
		event.PublicPayload["claim_evidence"] = citation.RedactClaimEvidence(normalizedClaims, canViewSourceExcerpt)
	}
	if _, err := rxBot.ExtractExecutionClaimEvidenceStateV2(*event); err != nil {
		return err
	}
	return nil
}

func projectedTimelineFactType(event rxBot.ExecutionEventV2) string {
	switch event.Type {
	case "todo.snapshot":
		return "todo"
	case "reasoning.summary", "decision.note":
		return "public_summary"
	case "artifact.published", "result.published":
		return "result"
	default:
		if event.Source == "tool" || event.WorkUnitID != nil {
			return "tool"
		}
		return "activity"
	}
}

func timelineFactContent(event rxBot.ExecutionEventV2) string {
	if event.Type == "reasoning.summary" || event.Type == "decision.note" {
		if text, ok := event.PublicPayload["text"].(string); ok && text != "" {
			return text
		}
	}
	return event.Summary.Text
}

func materializeProjectedTimelineFact(
	ctx context.Context,
	tx *gorm.DB,
	admission model.QuestionAgentExecutionAdmission,
	event rxBot.ExecutionEventV2,
	now time.Time,
) error {
	if event.Type == "message.snapshot" || event.Type == "message.completed" || admission.DialogueID == nil {
		return nil
	}
	var existing int64
	if err := tx.WithContext(ctx).Model(&model.ConversationMessageV2{}).
		Where("user_name = ? AND execution_id = ? AND source_event_id = ?", admission.UserName, admission.ExecutionID, event.EventID).
		Count(&existing).Error; err != nil || existing > 0 {
		return err
	}
	var currentIndex struct{ Value int64 }
	if err := tx.WithContext(ctx).Model(&model.ConversationMessageV2{}).
		Select("COALESCE(MAX(message_index), -1) AS value").
		Where("user_name = ? AND dialogue_id = ? AND delete_at IS NULL", admission.UserName, *admission.DialogueID).
		Take(&currentIndex).Error; err != nil {
		return err
	}
	identity := fmt.Sprintf("%x", sha256.Sum256([]byte(admission.UserName+"\x00"+admission.ExecutionID+"\x00"+event.EventID)))
	messageID := "evtmsg-" + identity[:40]
	content := timelineFactContent(event)
	contentLength := int64(len([]rune(content)))
	sourceEventID := event.EventID
	var parentMessageID *string
	if admission.AssistantMessageID != nil {
		parent := *admission.AssistantMessageID
		parentMessageID = &parent
	}
	var toolCallID *string
	if event.WorkUnitID != nil {
		value := *event.WorkUnitID
		toolCallID = &value
	}
	targetJSON := ""
	if event.Target != nil {
		encoded, err := json.Marshal(event.Target)
		if err != nil {
			return err
		}
		targetJSON = string(encoded)
	}
	item := model.ConversationMessageV2{
		MessageID: messageID, UserName: admission.UserName, DialogueID: *admission.DialogueID,
		MessageIndex: currentIndex.Value + 1, ExecutionID: admission.ExecutionID,
		SourceMessageID: event.EventID, ParentMessageID: parentMessageID,
		MessageType: projectedTimelineFactType(event), Role: "tool", Visibility: "collapsed",
		SourceEventID: &sourceEventID, ToolCallID: toolCallID,
		ContentRevision: event.Seq, ContentOffset: contentLength, ContentLength: contentLength,
		Content: content, TargetJSON: targetJSON, Status: event.Status,
		OccurredAt: parseEventTime(event.OccurredAt), CreatedAt: now, UpdatedAt: now,
	}
	return tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&item).Error
}

func (ps *Service) claimProjectionAdmission(ctx context.Context, workerID string) (*model.QuestionAgentExecutionAdmission, *canonicalMessageExecutionCommand, error) {
	// Read the immutable command in the existing claim, without extending
	// the locking read to the outbox or dropping admissions without a command.
	const outbox = "FROM question_agent_execution_outbox o WHERE o.user_name = a.user_name AND o.execution_id = a.execution_id"
	now := time.Now().UTC()
	var row struct {
		model.QuestionAgentExecutionAdmission
		CommandJSON string
	}
	var command *canonicalMessageExecutionCommand
	err := model.DB(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Table("question_agent_execution_admissions AS a").
			Select("a.*, (SELECT o.command_json "+outbox+") AS command_json").
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("terminal_status IS NULL AND (bot_run_id IS NOT NULL OR EXISTS (SELECT 1 "+outbox+" AND o.state = ?))", "reconcile").
			Where("(next_projection_at IS NULL OR next_projection_at <= ?) AND (projection_lease_until IS NULL OR projection_lease_until < ?)", now, now).
			Order("updated_at ASC").Take(&row).Error
		if err != nil {
			return err
		}
		leaseUntil := now.Add(executionWorkerLease)
		command = decodeExecutionCommand(row.CommandJSON, row.UserName, row.ExecutionID)
		result := tx.WithContext(command.auditContext(ctx)).Model(&model.QuestionAgentExecutionAdmission{}).
			Where("user_name = ? AND execution_id = ? AND projection_attempts = ? AND (next_projection_at IS NULL OR next_projection_at <= ?) AND (projection_lease_until IS NULL OR projection_lease_until < ?)", row.UserName, row.ExecutionID, row.ProjectionAttempts, now, now).
			Updates(map[string]any{
				"projection_lease_owner": workerID,
				"projection_lease_until": leaseUntil,
				"projection_attempts":    row.ProjectionAttempts + 1,
				"updated_at":             now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		row.ProjectionLeaseOwner = &workerID
		row.ProjectionLeaseUntil = &leaseUntil
		row.ProjectionAttempts++
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &row.QuestionAgentExecutionAdmission, command, nil
}

func validateProjectionSelection(
	command *canonicalMessageExecutionCommand,
	admission model.QuestionAgentExecutionAdmission,
	snapshot *rxBot.ExecutionProjectionV2,
	page *rxBot.ExecutionEventPageV2,
) error {
	// Only command-backed turns carry a frozen selection contract.
	if admission.TurnID == nil && admission.FingerprintVersion != executionFingerprintVersion && snapshot.ContextStage == nil {
		return nil
	}
	if command == nil || command.OwnerRef != admission.UserName || command.ExecutionID != admission.ExecutionID ||
		command.FingerprintVersion != admission.FingerprintVersion || command.Fingerprint != admission.RequestFingerprint {
		return errors.New("invalid projection command binding")
	}
	envelope := command.Conversation
	slug := snapshot.AgentSlug
	if stage := snapshot.ContextStage; stage != nil {
		if envelope == nil || envelope.TurnID != stage.TurnID {
			return errors.New("invalid projected context binding")
		}
		if slug == "" || slug == expertRouterAgentSlug {
			slug, _ = rxBot.SlugFor(stage.SelectedAgentID)
		}
		if stage.SelectedAgentID == "" || slugToToolName[slug] != stage.SelectedAgentID {
			return ErrExpertRouteContract
		}
	}
	if command.AgentSlug != expertRouterAgentSlug && slug != "" && slug != command.AgentSlug {
		return ErrExpertRouteContract
	}
	if command.Mode != "expert" && command.AgentSlug != expertRouterAgentSlug {
		return nil
	}
	// A router can queue or fail before selecting an agent. Its lifecycle
	// is not evidence of a selection and must not carry any agent output.
	if slug == "" || slug == expertRouterAgentSlug {
		if snapshot.OutputRevision != 0 || snapshot.OutputOffset != 0 || len(snapshot.Results) != 0 ||
			len(snapshot.Targets) != 0 || snapshot.Status == "succeeded" || snapshot.Status == "partial" {
			return ErrExpertRouteContract
		}
		for _, event := range page.Items {
			if !strings.HasPrefix(event.Type, "execution.") || event.Target != nil {
				return ErrExpertRouteContract
			}
		}
		return nil
	}
	tool, err := validateExpertResolvedTool(slug, command.AllowedTools, command.RequestedTool)
	if err != nil {
		return err
	}
	if envelope != nil && (!containsAgentTool(envelope.AllowedAgentIDs, tool) ||
		envelope.RequestedAgentID != nil && *envelope.RequestedAgentID != tool) {
		return ErrExpertRouteContract
	}
	return nil
}

func (ps *Service) projectAdmission(worker context.Context, admission model.QuestionAgentExecutionAdmission, command *canonicalMessageExecutionCommand) error {
	page, pageMeta, err := ps.executionRuntimeClient().GetExecutionEventsV2(worker, admission.UserName, admission.ExecutionID, admission.LatestCursor, 200)
	if err != nil {
		return err
	}
	snapshot, snapshotMeta, err := ps.executionRuntimeClient().GetExecutionSnapshotV2(worker, admission.UserName, admission.ExecutionID)
	if err != nil {
		return err
	}
	botRequestID := snapshotMeta.BotRequestID
	if botRequestID == "" {
		botRequestID = pageMeta.BotRequestID
	}
	if admission.BotRunID != nil && snapshot.RunID != "" && *admission.BotRunID != snapshot.RunID {
		return errors.New("execution Bot correlation changed")
	}
	if err := validateProjectionSelection(command, admission, snapshot, page); err != nil {
		return err
	}
	projectionJSON, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	caughtUp := !page.HasMore && page.NextAfterSeq >= snapshot.LatestSeq
	finalResponse := caughtUp && snapshot.Terminal != nil &&
		(snapshot.Terminal.Status == "succeeded" || snapshot.Terminal.Status == "partial")
	settleContext := finalResponse && snapshot.ContextStage != nil &&
		snapshot.ContextStage.ProposedBusinessContextVersion > admission.ContextRevision
	needsReadbackAck := caughtUp && shouldConfirmDeliveryReadbackV2(snapshot)
	ctx := command.auditContext(worker)
	var persistedMessageContent *projectedMessageContent
	err = model.DB(ctx).Transaction(func(tx *gorm.DB) error {
		for index := range page.Items {
			if err := normalizeProjectedEventCitationReferencesWithPolicy(&page.Items[index], ps.sourceExcerptPolicy(worker, admission.UserName)); err != nil {
				return err
			}
			event := page.Items[index]
			encoded, err := json.Marshal(event)
			if err != nil {
				return err
			}
			cached := model.QuestionAgentExecutionEventV2{
				UserName: admission.UserName, ExecutionID: admission.ExecutionID,
				Seq: event.Seq, EventID: event.EventID, EventType: event.Type,
				EventJSON: string(encoded), OccurredAt: parseEventTime(event.OccurredAt), CreatedAt: now,
			}
			if err := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&cached).Error; err != nil {
				return err
			}
			if err := materializeProjectedTimelineFact(ctx, tx, admission, event, now); err != nil {
				return err
			}
		}
		var cachedRows []model.QuestionAgentExecutionEventV2
		if err := tx.WithContext(ctx).
			Where("user_name = ? AND execution_id = ?", admission.UserName, admission.ExecutionID).
			Order("seq ASC").Find(&cachedRows).Error; err != nil {
			return err
		}
		cachedEvents := make([]rxBot.ExecutionEventV2, 0, len(cachedRows))
		for _, cached := range cachedRows {
			var event rxBot.ExecutionEventV2
			if err := json.Unmarshal([]byte(cached.EventJSON), &event); err != nil {
				return fmt.Errorf("decode cached execution event %s: %w", cached.EventID, err)
			}
			cachedEvents = append(cachedEvents, event)
		}
		expectedAssistantID := ""
		if admission.AssistantMessageID != nil {
			expectedAssistantID = *admission.AssistantMessageID
		}
		messageContent, err := reconstructProjectedMessage(cachedEvents, admission.ExecutionID, expectedAssistantID)
		if err != nil {
			return err
		}
		persistedMessageContent = messageContent
		var messageRevision, messageOffset int64
		if messageContent != nil {
			messageRevision, messageOffset = messageContent.Revision, messageContent.Offset
		}
		requireMessage := finalResponse && (settleContext || snapshot.OutputRevision > 0 || snapshot.OutputOffset > 0 || messageContent != nil)
		if requireMessage && (expectedAssistantID == "" || messageContent == nil || !messageContent.Complete ||
			messageRevision < snapshot.OutputRevision || messageOffset < snapshot.OutputOffset) {
			return errors.New("final projected response incomplete")
		}
		updates := map[string]any{
			"latest_cursor": page.NextAfterSeq,
			"dispatch_revision": gorm.Expr(
				"CASE WHEN dispatch_revision < ? THEN ? ELSE dispatch_revision END",
				snapshot.OperationRevision,
				snapshot.OperationRevision,
			),
			"tracking_health": snapshot.TrackingHealth, "last_bot_contact_at": now,
			"projection_lease_owner": nil, "projection_lease_until": nil, "updated_at": now,
		}
		status := snapshot.Status
		if snapshot.Terminal != nil && !caughtUp {
			// The snapshot can already be terminal while the journal is still paginating.
			status = admission.Status
			updates["content_revision"] = max(admission.ContentRevision, messageRevision)
			updates["content_offset"] = max(admission.ContentOffset, messageOffset)
		} else {
			updates["projection_revision"], updates["projection_json"] = snapshot.LatestSeq, string(projectionJSON)
			updates["content_revision"] = max(snapshot.OutputRevision, messageRevision)
			updates["content_offset"] = max(snapshot.OutputOffset, messageOffset)
		}
		updates["status"] = status
		if snapshot.RunID != "" {
			updates["bot_run_id"] = gorm.Expr("COALESCE(bot_run_id, ?)", snapshot.RunID)
		}
		nextProjectionAt := now.Add(500 * time.Millisecond)
		if page.HasMore {
			nextProjectionAt = now
		}
		updates["next_projection_at"] = nextProjectionAt
		if snapshot.Terminal != nil && caughtUp && !settleContext && !needsReadbackAck {
			updates["terminal_status"] = snapshot.Terminal.Status
			updates["terminal_at"] = now
		}
		result := tx.WithContext(ctx).Model(&model.QuestionAgentExecutionAdmission{}).
			Where("user_name = ? AND execution_id = ? AND latest_cursor <= ? AND projection_lease_owner = ? AND projection_attempts = ?", admission.UserName, admission.ExecutionID, page.NextAfterSeq, *admission.ProjectionLeaseOwner, admission.ProjectionAttempts).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		if admission.AssistantMessageID != nil {
			timelineUpdates := map[string]any{
				"status":     status,
				"updated_at": now,
			}
			timelineQuery := tx.WithContext(ctx).Model(&model.ConversationMessageV2{}).
				Where("user_name = ? AND execution_id = ? AND message_id = ? AND message_type = ? AND delete_at IS NULL", admission.UserName, admission.ExecutionID, *admission.AssistantMessageID, "assistant")
			if messageContent != nil {
				timelineUpdates["content"] = messageContent.Text
				timelineUpdates["content_revision"] = messageContent.Revision
				timelineUpdates["content_offset"] = messageContent.Offset
				timelineUpdates["content_length"] = messageContent.TotalLength
				timelineUpdates["content_sha256"] = messageContent.ContentSHA
				if messageContent.References != nil {
					encodedReferences, err := json.Marshal(messageContent.References)
					if err != nil {
						return err
					}
					timelineUpdates["references_json"] = string(encodedReferences)
				}
				if messageContent.ClaimEvidenceState != nil {
					var existingMsg model.ConversationMessageV2
					if err := tx.WithContext(ctx).
						Select("content_revision", "claim_evidence_json").
						Where("user_name = ? AND execution_id = ? AND message_id = ? AND message_type = ? AND delete_at IS NULL", admission.UserName, admission.ExecutionID, *admission.AssistantMessageID, "assistant").
						Take(&existingMsg).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
						return err
					}
					if existingMsg.ContentRevision == messageContent.Revision && isC3MessageClaimEvidenceRecordJSON(existingMsg.ClaimEvidenceJSON) {
						existingRec, decErr := DecodeC3MessageClaimEvidenceRecord([]byte(existingMsg.ClaimEvidenceJSON))
						if decErr != nil {
							return decErr
						}
						if !c3MessageRecordEqual(existingRec, messageContent.ClaimEvidenceState) {
							return fmt.Errorf("%w: persisted claim evidence conflicts with revision %d", ErrClaimEvidenceConflict, messageContent.Revision)
						}
					}
					encodedState, err := citation.MarshalJSONNoEscape(messageContent.ClaimEvidenceState)
					if err != nil {
						return err
					}
					timelineUpdates["claim_evidence_json"] = string(encodedState)
					if messageContent.ClaimEvidenceState.DeliveryState == citation.C3DeliveryReference &&
						messageContent.ClaimEvidenceState.ClaimEvidenceRef != nil {
						targetJSON, err := json.Marshal(rxBot.ExecutionTargetV2{
							Kind: "artifact",
							ID:   messageContent.ClaimEvidenceState.ClaimEvidenceRef.ID,
						})
						if err != nil {
							return err
						}
						timelineUpdates["target_json"] = string(targetJSON)
					} else {
						timelineUpdates["target_json"] = ""
					}
				} else if len(messageContent.ClaimEvidence) > 0 {
					redactedClaims := citation.RedactClaimEvidence(messageContent.ClaimEvidence, ps.sourceExcerptPolicy(worker, admission.UserName))
					encodedClaims, err := json.Marshal(redactedClaims)
					if err != nil {
						return err
					}
					timelineUpdates["claim_evidence_json"] = string(encodedClaims)
				} else {
					var existingMsg model.ConversationMessageV2
					if err := tx.WithContext(ctx).
						Select("content_revision", "claim_evidence_json").
						Where("user_name = ? AND execution_id = ? AND message_id = ? AND message_type = ? AND delete_at IS NULL", admission.UserName, admission.ExecutionID, *admission.AssistantMessageID, "assistant").
						Take(&existingMsg).Error; err == nil &&
						existingMsg.ContentRevision < messageContent.Revision &&
						isC3MessageClaimEvidenceRecordJSON(existingMsg.ClaimEvidenceJSON) {
						timelineUpdates["claim_evidence_json"] = ""
						timelineUpdates["target_json"] = ""
					}
				}
				timelineQuery = timelineQuery.Where("content_revision < ? OR (content_revision = ? AND content_offset <= ?)", messageContent.Revision, messageContent.Revision, messageContent.Offset)
			}
			result := timelineQuery.Session(&gorm.Session{}).Updates(timelineUpdates)
			if result.Error != nil {
				return result.Error
			}
			if requireMessage && result.RowsAffected == 0 {
				// MySQL reports no changes on an identical same-second settlement retry.
				delete(timelineUpdates, "updated_at")
				var matched int64
				if err := timelineQuery.Where(timelineUpdates).Count(&matched).Error; err != nil {
					return err
				}
				if matched != 1 {
					return errors.New("final projected response not persisted")
				}
			}
		}
		if err := tx.WithContext(ctx).Model(&model.ConversationTurnV2{}).
			Where("user_name = ? AND execution_id = ? AND delete_at IS NULL", admission.UserName, admission.ExecutionID).
			Updates(map[string]any{"status": status, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Model(&model.QuestionAgentExecutionOutbox{}).
			Where("user_name = ? AND execution_id = ? AND state = ?", admission.UserName, admission.ExecutionID, "reconcile").
			Updates(map[string]any{
				"state": "acknowledged", "acknowledged_at": now,
				"next_reconcile_at": nil, "updated_at": now,
				"revision": gorm.Expr("revision + 1"),
			}).Error; err != nil {
			return err
		}
		botRunID := snapshot.RunID
		if botRunID == "" && admission.BotRunID != nil {
			botRunID = *admission.BotRunID
		}
		computeOutcome := normalizeComputeOutcome(status)
		if snapshot.Terminal != nil && caughtUp && !settleContext {
			computeOutcome = normalizeComputeOutcome(snapshot.Terminal.Status)
			if botRunID == "" {
				computeOutcome = ReliabilityComputeUnmatched
			}
		}
		deliveryOutcome, deliveryErrCode := projectionDeliveryOutcomeV2(snapshot, messageContent, caughtUp)
		selectedTool := projectionSelectedToolV2(snapshot, command)
		humanIntervention := projectionHumanInterventionV2(snapshot, page, computeOutcome)
		ledgerErrCode := deliveryErrCode
		if computeOutcome == ReliabilityComputeUnmatched {
			ledgerErrCode = "bot_run_unmatched"
		} else if ledgerErrCode == "" && (computeOutcome == ReliabilityComputeFailed || computeOutcome == ReliabilityComputeTimedOut) && len(snapshot.Warnings) > 0 {
			ledgerErrCode = sanitizeLedgerCode(snapshot.Warnings[0].Code)
		}
		var subID, webReqID, pipeline, mode, requestedTool string
		if command != nil {
			subID = command.SubmissionID
			webReqID = command.WebRequestID
			pipeline = command.Pipeline
			mode = command.Mode
			requestedTool = command.RequestedTool
		}
		return updateReliabilityLedgerTx(worker, tx, ReliabilityLedgerUpdate{
			SubmissionID:      subID,
			Username:          admission.UserName,
			ExecutionID:       admission.ExecutionID,
			WebRequestID:      webReqID,
			BotRunID:          botRunID,
			BotRequestID:      botRequestID,
			Pipeline:          pipeline,
			Mode:              mode,
			RequestedTool:     requestedTool,
			SelectedTool:      selectedTool,
			ComputeOutcome:    computeOutcome,
			DeliveryOutcome:   deliveryOutcome,
			HumanIntervention: humanIntervention,
			ErrorCode:         ledgerErrCode,
			ClearErrorCode:    ledgerErrCode == "" && computeOutcome == ReliabilityComputeSucceeded && deliveryOutcome == ReliabilityDeliveryReady,
			OccurredAt:        now,
		})
	})
	if err != nil {
		return err
	}
	if needsReadbackAck {
		if err := ps.acknowledgeProjectedDeliveryReadback(
			worker, admission, snapshot, command, persistedMessageContent, caughtUp, settleContext, now,
		); err != nil {
			return err
		}
	}
	if !settleContext {
		return nil
	}
	return ps.acknowledgeProjectedContext(worker, admission, snapshot, command)
}

func shouldConfirmDeliveryReadbackV2(snapshot *rxBot.ExecutionProjectionV2) bool {
	if snapshot == nil || snapshot.DeliveryView == nil {
		return false
	}
	dv := snapshot.DeliveryView
	return dv.ContractMode == rxBot.GenomeDeliveryModeV2 &&
		dv.Authorized &&
		dv.AccessScope == "owner" &&
		dv.BotReady &&
		!dv.WebOwnerReadable &&
		!dv.Retracted &&
		!dv.LegacyRecord
}

func (ps *Service) acknowledgeProjectedDeliveryReadback(
	worker context.Context,
	admission model.QuestionAgentExecutionAdmission,
	snapshot *rxBot.ExecutionProjectionV2,
	command *canonicalMessageExecutionCommand,
	messageContent *projectedMessageContent,
	caughtUp bool,
	settleContext bool,
	persistedAt time.Time,
) error {
	ctx := command.auditContext(worker)
	verified, err := authorizeExecution(ctx, admission.UserName, admission.ExecutionID)
	if err != nil || strings.TrimSpace(verified.ProjectionJSON) == "" {
		return errors.New("delivery readback owner verification failed")
	}
	client, ok := ps.executionRuntimeClient().(executionDeliveryClient)
	if !ok {
		return errors.New("delivery readback client unavailable")
	}
	response, meta, err := client.ConfirmExecutionDeliveryReadbackV2(
		worker,
		admission.UserName,
		admission.ExecutionID,
		rxBot.ExecutionDeliveryReadbackRequestV2{
			WebOwnerReadable: true,
			WebEffectiveAt:   persistedAt.UTC().Format(time.RFC3339),
		},
	)
	if err != nil {
		return err
	}
	if response == nil || !response.WebOwnerReadable {
		return errors.New("bot did not confirm web_owner_readable")
	}
	updatedSnapshot := *snapshot
	// Never fabricate web_owner_readable=true locally: only persist Bot's
	// authoritative validated delivery_view returned by the readback ack.
	if response.DeliveryView == nil || !response.DeliveryView.WebOwnerReadable {
		return errors.New("bot readback response missing confirmed delivery_view")
	}
	updatedSnapshot.DeliveryView = response.DeliveryView
	encoded, err := json.Marshal(&updatedSnapshot)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"projection_json": string(encoded),
		"updated_at":      now,
	}
	if snapshot.Terminal != nil && caughtUp && !settleContext {
		updates["terminal_status"] = snapshot.Terminal.Status
		updates["terminal_at"] = now
	}
	return model.DB(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.WithContext(ctx).Model(&model.QuestionAgentExecutionAdmission{}).
			Where("user_name = ? AND execution_id = ?", admission.UserName, admission.ExecutionID).
			Updates(updates).Error; err != nil {
			return err
		}
		computeOutcome := normalizeComputeOutcome(updatedSnapshot.Status)
		if updatedSnapshot.Terminal != nil && caughtUp && !settleContext {
			computeOutcome = normalizeComputeOutcome(updatedSnapshot.Terminal.Status)
		}
		deliveryOutcome, deliveryErrCode := projectionDeliveryOutcomeV2(&updatedSnapshot, messageContent, caughtUp)
		return updateReliabilityLedgerTx(worker, tx, ReliabilityLedgerUpdate{
			Username:        admission.UserName,
			ExecutionID:     admission.ExecutionID,
			BotRequestID:    meta.BotRequestID,
			ComputeOutcome:  computeOutcome,
			DeliveryOutcome: deliveryOutcome,
			ErrorCode:       deliveryErrCode,
			ClearErrorCode:  deliveryErrCode == "" && computeOutcome == ReliabilityComputeSucceeded && deliveryOutcome == ReliabilityDeliveryReady,
			OccurredAt:      now,
		})
	})
}

func (ps *Service) acknowledgeProjectedContext(
	ctx context.Context,
	admission model.QuestionAgentExecutionAdmission,
	snapshot *rxBot.ExecutionProjectionV2,
	command *canonicalMessageExecutionCommand,
) error {
	stage := snapshot.ContextStage
	if stage == nil || stage.ProposedBusinessContextVersion <= admission.ContextRevision {
		return nil
	}
	if command == nil || command.Conversation == nil || command.Conversation.TurnID != stage.TurnID {
		return errors.New("invalid projected context binding")
	}
	envelope := command.Conversation
	if _, err := ps.executionRuntimeClient().SettleConversationContext(
		ctx,
		rxBot.ContextSettlementRequest{
			SchemaVersion: 1, ConversationKey: envelope.ConversationKey,
			TurnID: envelope.TurnID, LedgerVersion: envelope.LedgerVersion,
		},
	); err != nil {
		return err
	}
	updates := map[string]any{
		"context_revision": stage.ProposedBusinessContextVersion,
		"updated_at":       time.Now().UTC(),
	}
	if snapshot.Terminal != nil {
		updates["terminal_status"] = snapshot.Terminal.Status
		updates["terminal_at"] = time.Now().UTC()
	}
	return model.DB(command.auditContext(ctx)).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.QuestionAgentExecutionAdmission{}).
			Where("user_name = ? AND execution_id = ? AND context_revision < ?",
				admission.UserName, admission.ExecutionID, stage.ProposedBusinessContextVersion).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		var turn model.ConversationTurnV2
		if err := tx.Where("user_name = ? AND execution_id = ? AND delete_at IS NULL", admission.UserName, admission.ExecutionID).
			Take(&turn).Error; err != nil {
			return err
		}
		private, err := decodeConversationTurnContext(turn.ContextJSON)
		if err != nil {
			return err
		}
		if private == nil {
			private = &persistedConversationContext{}
		}
		next := private.clone()
		next.Stage = &rxBot.ContextStageMetadata{
			SchemaVersion: stage.SchemaVersion, TurnID: stage.TurnID,
			SelectedAgentID: stage.SelectedAgentID, RouteSource: stage.RouteSource,
			RouteReasonCode:                stage.RouteReasonCode,
			BaseBusinessContextVersion:     stage.BaseBusinessContextVersion,
			ProposedBusinessContextVersion: stage.ProposedBusinessContextVersion,
			LastAppliedLedgerCursor:        stage.LastAppliedLedgerCursor,
			ContextTruncated:               stage.ContextTruncated, ContextRebuilt: stage.ContextRebuilt,
		}
		next.SettlementState = conversationSettlementAcked
		next.ModeLockState = "locked"
		encoded, err := json.Marshal(next)
		if err != nil {
			return err
		}
		return tx.Model(&model.ConversationTurnV2{}).
			Where("id = ? AND user_name = ? AND execution_id = ?", turn.ID, admission.UserName, admission.ExecutionID).
			Updates(map[string]any{"context_json": string(encoded), "updated_at": time.Now().UTC()}).Error
	})
}

func (ps *Service) ProjectExecutionsOnce(ctx context.Context) (ExecutionWorkerStats, error) {
	ctx = executionAuditContext{Context: ctx}
	stats := ExecutionWorkerStats{}
	workerID := fmt.Sprintf("projector-%d", time.Now().UnixNano())
	for stats.Claimed < executionWorkerBatch {
		admission, command, err := ps.claimProjectionAdmission(ctx, workerID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return stats, stats.Error
		}
		if err != nil {
			return stats, err
		}
		stats.Claimed++
		observeExecutionMetricV2(metricProjectionClaimed)
		if err := ps.projectAdmission(ctx, *admission, command); err != nil {
			rxLog.SugarContext(ctx).Warnw(
				"execution projection retry deferred",
				"execution_id", admission.ExecutionID,
				"projection_attempt", admission.ProjectionAttempts,
				"error", err,
			)
			_ = model.DB(command.auditContext(ctx)).Model(&model.QuestionAgentExecutionAdmission{}).
				Where("user_name = ? AND execution_id = ? AND projection_lease_owner = ? AND projection_attempts = ?", admission.UserName, admission.ExecutionID, workerID, admission.ProjectionAttempts).
				Updates(map[string]any{"tracking_health": "degraded", "projection_lease_owner": nil, "projection_lease_until": nil, "next_projection_at": time.Now().UTC().Add(dispatchBackoff(admission.ProjectionAttempts)), "updated_at": time.Now().UTC()}).Error
			if admission.BotRunID == nil {
				var apiErr *rxBot.APIError
				if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
					_ = UpdateReliabilityLedger(ctx, ReliabilityLedgerUpdate{
						Username:       admission.UserName,
						ExecutionID:    admission.ExecutionID,
						ComputeOutcome: ReliabilityComputeUnmatched,
						ErrorCode:      "bot_run_unmatched",
					})
				} else {
					_ = UpdateReliabilityLedger(ctx, ReliabilityLedgerUpdate{
						Username:        admission.UserName,
						ExecutionID:     admission.ExecutionID,
						DeliveryOutcome: ReliabilityDeliveryDegraded,
						ErrorCode:       "projection_retry_deferred",
					})
				}
			}
			stats.Error = fmt.Errorf("project %s: %w", admission.ExecutionID, err)
			observeExecutionMetricV2(metricProjectionFailed)
			continue
		}
		stats.Projected++
		observeExecutionMetricV2(metricProjectionCommitted)
	}
	return stats, stats.Error
}

func RunExecutionWorkers(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	workerID := fmt.Sprintf("web-%d", time.Now().UnixNano())
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	service := NewService()
	for {
		_, _ = service.DispatchExecutionOutboxOnce(ctx, workerID)
		_, _ = service.ProjectExecutionsOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
