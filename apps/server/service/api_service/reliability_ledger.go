package api_service

import (
	"context"
	"errors"
	"strings"
	"time"

	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
	"phytomni-server/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ReliabilityPipelineV1 = "v1"
	ReliabilityPipelineV2 = "v2"

	ReliabilityComputeQueued        = "queued"
	ReliabilityComputeRunning       = "running"
	ReliabilityComputeWaitingInput  = "waiting_input"
	ReliabilityComputeSucceeded     = "succeeded"
	ReliabilityComputePartial       = "partial"
	ReliabilityComputeFailed        = "failed"
	ReliabilityComputeTimedOut      = "timed_out"
	ReliabilityComputeCancelled     = "cancelled"
	ReliabilityComputeDegraded      = "degraded"
	ReliabilityComputeUnknown       = "unknown"
	ReliabilityComputeUnmatched     = "unmatched"
	ReliabilityComputeEntryRejected = "entry_rejected"

	ReliabilityDeliveryNotApplicable = "not_applicable"
	ReliabilityDeliveryPending       = "pending"
	ReliabilityDeliveryReady         = "ready"
	ReliabilityDeliveryDegraded      = "degraded"
	ReliabilityDeliveryFailed        = "failed"

	ReliabilityInterventionNone     = "none"
	ReliabilityInterventionRequired = "required"
	ReliabilityInterventionResolved = "resolved"
	ReliabilityInterventionTimedOut = "timed_out"

	defaultReliabilityLedgerLimit = 200
	maxReliabilityLedgerLimit     = 2000
)

var (
	ErrInvalidReliabilityLedgerFilter = errors.New("invalid reliability ledger filter")
	errReliabilityCASRetry            = errors.New("reliability ledger concurrent cas retry")

	reliabilityLedgerAllowedTools = map[string]struct{}{
		"ChatAgent":             {},
		"KnowledgeAgent":        {},
		"DataAgent":             {},
		"AnalystAgent":          {},
		"ReviewAgent":           {},
		"DeepGenomeAgent":       {},
		"BriefGeneAgent":        {},
		"InSilicoResearchAgent": {},
		"DigitalDesignAgent":    {},
		"GeneNetworkAgent":      {},
		expertRouterAgentSlug:   {},
	}
)

type reliabilityPipelineContextKey struct{}
type reliabilityEntryRecordedContextKey struct{}

func WithReliabilityPipeline(ctx context.Context, pipeline string) context.Context {
	ctx = DetachGinContext(ctx)
	return context.WithValue(ctx, reliabilityPipelineContextKey{}, sanitizeLedgerPipeline(pipeline))
}

func ReliabilityPipelineFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(reliabilityPipelineContextKey{}).(string); ok {
		return sanitizeLedgerPipeline(v)
	}
	return ""
}

func WithReliabilityEntryRecorded(ctx context.Context) context.Context {
	ctx = DetachGinContext(ctx)
	return context.WithValue(ctx, reliabilityEntryRecordedContextKey{}, true)
}

func ReliabilityEntryRecorded(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(reliabilityEntryRecordedContextKey{}).(bool)
	return v
}

// SubmissionIDForExecution derives a stable, PII-free submission identifier
// scoped to (owner, execution_id) so idempotent retries converge on one row
// without exposing usernames.
func SubmissionIDForExecution(username, executionID string) string {
	cleanExec := sanitizeLedgerCorrelationID(executionID)
	sum := sha256Hex([]byte(username + "\x00" + cleanExec))
	return "sub-" + sum[:32]
}

// NewEntryRejectionSubmissionID allocates a unique identifier for a request
// rejected before durable execution admission.
func NewEntryRejectionSubmissionID() string {
	return "sub-entry-" + uuid.NewString()
}

func webRequestIDFromContext(ctx context.Context) string {
	if id := requestIDFromContext(ctx); id != "" {
		return sanitizeLedgerCorrelationID(id)
	}
	if ctx != nil {
		if raw, ok := ctx.Value("x-request-id").(string); ok {
			if clean := sanitizeLedgerCorrelationID(raw); clean != "" {
				return clean
			}
		}
	}
	return ""
}

func EnsureWebRequestID(ctx context.Context) (context.Context, string) {
	ctx = DetachGinContext(ctx)
	if id := webRequestIDFromContext(ctx); id != "" {
		return ctx, id
	}
	id := "req-" + uuid.NewString()
	return utils.WithRequestID(ctx, id), id
}

func sanitizeLedgerCorrelationID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), 128))
	for i := 0; i < len(raw) && b.Len() < 128; i++ {
		ch := raw[i]
		if (ch >= 'A' && ch <= 'Z') ||
			(ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '.' || ch == '_' || ch == ':' || ch == '-' {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func sanitizeLedgerCode(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), 64))
	for i := 0; i < len(raw) && b.Len() < 64; i++ {
		ch := raw[i]
		if (ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '_' || ch == '.' || ch == ':' || ch == '-' {
			b.WriteByte(ch)
		} else if ch == ' ' {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func sanitizeLedgerPipeline(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ReliabilityPipelineV1:
		return ReliabilityPipelineV1
	case ReliabilityPipelineV2:
		return ReliabilityPipelineV2
	default:
		return ReliabilityPipelineV2
	}
}

func sanitizeLedgerMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "instant":
		return "instant"
	case "expert":
		return "expert"
	default:
		return ""
	}
}

func sanitizeLedgerToolName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if _, ok := reliabilityLedgerAllowedTools[raw]; ok {
		return raw
	}
	if canonical, ok := slugToToolName[strings.ToLower(raw)]; ok {
		return canonical
	}
	if slug, ok := rxBot.SlugFor(raw); ok {
		if canonical, exists := slugToToolName[slug]; exists {
			return canonical
		}
		return slug
	}
	return ""
}

func normalizeComputeOutcome(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "admitted", "queued", "pending", "accepted":
		return ReliabilityComputeQueued
	case "running", "finalizing", "dispatching", "submitted", "acknowledged":
		return ReliabilityComputeRunning
	case "waiting_input", "input_required":
		return ReliabilityComputeWaitingInput
	case "succeeded", "completed":
		return ReliabilityComputeSucceeded
	case "partial":
		return ReliabilityComputePartial
	case "failed", "error":
		return ReliabilityComputeFailed
	case "timed_out", "timeout":
		return ReliabilityComputeTimedOut
	case "cancelled", "canceled", "cancellation_requested":
		return ReliabilityComputeCancelled
	case "degraded", "retry_scheduled":
		return ReliabilityComputeDegraded
	case "unknown":
		return ReliabilityComputeUnknown
	case "unmatched":
		return ReliabilityComputeUnmatched
	case "entry_rejected":
		return ReliabilityComputeEntryRejected
	default:
		return ReliabilityComputeUnknown
	}
}

func normalizeDeliveryOutcome(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case ReliabilityDeliveryNotApplicable:
		return ReliabilityDeliveryNotApplicable
	case ReliabilityDeliveryPending:
		return ReliabilityDeliveryPending
	case ReliabilityDeliveryReady:
		return ReliabilityDeliveryReady
	case ReliabilityDeliveryDegraded:
		return ReliabilityDeliveryDegraded
	case ReliabilityDeliveryFailed:
		return ReliabilityDeliveryFailed
	default:
		return ""
	}
}

func normalizeHumanIntervention(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case ReliabilityInterventionNone:
		return ReliabilityInterventionNone
	case ReliabilityInterventionRequired:
		return ReliabilityInterventionRequired
	case ReliabilityInterventionResolved:
		return ReliabilityInterventionResolved
	case ReliabilityInterventionTimedOut:
		return ReliabilityInterventionTimedOut
	default:
		return ""
	}
}

func isTerminalComputeOutcome(status string) bool {
	switch status {
	case ReliabilityComputeSucceeded,
		ReliabilityComputePartial,
		ReliabilityComputeFailed,
		ReliabilityComputeTimedOut,
		ReliabilityComputeCancelled:
		return true
	default:
		return false
	}
}

func EntryRejectReasonForError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrChatQuotaExhausted):
		return "quota_exhausted"
	case errors.Is(err, ErrGatewayDisabled):
		return "gateway_disabled"
	case errors.Is(err, ErrQueryLimitExceeded):
		return "body_too_large"
	case errors.Is(err, ErrQueryEmpty):
		return "invalid_input"
	case errors.Is(err, ErrInvalidClientTurnID):
		return "invalid_client_turn_id"
	case errors.Is(err, ErrInvalidQueryAttachments):
		return "invalid_attachments"
	case errors.Is(err, ErrInvalidAgentResolver):
		return "invalid_resolver"
	case errors.Is(err, ErrConversationModeConflict):
		return "mode_conflict"
	case errors.Is(err, ErrConversationLedgerNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		return "conversation_not_found"
	case errors.Is(err, ErrConversationArtifactOwnership):
		return "invalid_artifact_ids"
	case errors.Is(err, ErrDuplicateClientTurn):
		return "duplicate_client_turn"
	case errors.Is(err, ErrAgentToolForbidden), errors.Is(err, ErrNoExecutableAgentTools), errors.Is(err, ErrRemoteProductForbidden):
		return "permission_denied"
	case errors.Is(err, ErrAgentToolsUnavailable), errors.Is(err, ErrRemoteProductDisabled), errors.Is(err, ErrResearchInputIncompatible):
		return "remote_product_disabled"
	case errors.Is(err, ErrInteropRequired), errors.Is(err, ErrInteropTargetForbidden):
		return "interop_rejected"
	case errors.Is(err, ErrUnknownTool):
		return "unknown_tool"
	case errors.Is(err, ErrInvalidChatRouting):
		return "invalid_routing"
	case errors.Is(err, ErrStreamUnsupported):
		return "stream_unsupported"
	case errors.Is(err, ErrQueryAuthentication):
		return "unauthenticated"
	default:
		return "entry_rejected"
	}
}

func reliabilityLedgerUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func hasReliabilityLedgerTable(gdb *gorm.DB) bool {
	return gdb != nil && gdb.Migrator().HasTable(&model.ReliabilityLedgerRecord{})
}

type ginSnapshotContext struct {
	context.Context
	keys map[string]any
}

func (c ginSnapshotContext) Value(key any) any {
	if name, ok := key.(string); ok {
		if val, exists := c.keys[name]; exists {
			return val
		}
	}
	return c.Context.Value(key)
}

// DetachGinContext snapshots Gin middleware metadata onto the underlying HTTP
// request lifetime so SQL drivers, outbound HTTP transports, and child
// context.WithValue wrappers never retain a pooled *gin.Context after ServeHTTP.
func DetachGinContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	if ginCtx, ok := ctx.(*gin.Context); ok {
		snapshot := ginCtx.Copy()
		reqCtx := context.Background()
		if snapshot.Request != nil && snapshot.Request.Context() != nil {
			reqCtx = snapshot.Request.Context()
		}
		if reqID := webRequestIDFromContext(ginCtx); reqID != "" {
			if _, hasTyped := utils.RequestID(reqCtx); !hasTyped {
				reqCtx = utils.WithRequestID(reqCtx, reqID)
			}
		}
		return ginSnapshotContext{Context: reqCtx, keys: snapshot.Keys}
	}
	return ctx
}

func safeSQLContext(ctx context.Context) context.Context {
	return DetachGinContext(ctx)
}

func isReliabilityRetryableTxErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errReliabilityCASRetry) || errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database table is locked") ||
		strings.Contains(msg, "deadlock")
}

func runReliabilityLedgerTx(ctx context.Context, gdb *gorm.DB, fn func(tx *gorm.DB) error) error {
	safeCtx := safeSQLContext(ctx)
	const maxAttempts = 12
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		err := gdb.WithContext(safeCtx).Transaction(fn)
		if err == nil {
			return nil
		}
		if !isReliabilityRetryableTxErr(err) {
			return err
		}
		lastErr = err
		time.Sleep(time.Duration(attempt+1) * time.Millisecond)
	}
	return lastErr
}

func reliabilityLedgerDB(ctx context.Context) (*gorm.DB, bool) {
	if _, ok := db.Get("phytomni-server"); !ok {
		return nil, false
	}
	safeCtx := safeSQLContext(ctx)
	gdb := model.DB(safeCtx)
	if !hasReliabilityLedgerTable(gdb) {
		return nil, false
	}
	return gdb, true
}

type ReliabilityEntryRejectionInput struct {
	SubmissionID      string
	WebRequestID      string
	ExecutionID       string
	Pipeline          string
	Mode              string
	RequestedTool     string
	EntryRejectReason string
	ErrorCode         string
	OccurredAt        time.Time
}

func RecordReliabilityEntryRejection(ctx context.Context, in ReliabilityEntryRejectionInput) error {
	gdb, ok := reliabilityLedgerDB(ctx)
	if !ok {
		return nil
	}
	nowTime := in.OccurredAt
	if nowTime.IsZero() {
		nowTime = time.Now().UTC()
	}
	now := reliabilityLedgerUTC(nowTime)
	subID := sanitizeLedgerCorrelationID(in.SubmissionID)
	if subID == "" {
		subID = NewEntryRejectionSubmissionID()
	}
	webReqID := sanitizeLedgerCorrelationID(in.WebRequestID)
	if webReqID == "" {
		_, webReqID = EnsureWebRequestID(ctx)
	}
	reason := sanitizeLedgerCode(in.EntryRejectReason)
	if reason == "" {
		reason = "entry_rejected"
	}
	errCode := sanitizeLedgerCode(in.ErrorCode)
	if errCode == "" {
		errCode = reason
	}
	rec := model.ReliabilityLedgerRecord{
		SubmissionID:      subID,
		WebRequestID:      webReqID,
		BotRunID:          "",
		BotRequestID:      "",
		ExecutionID:       sanitizeLedgerCorrelationID(in.ExecutionID),
		Pipeline:          sanitizeLedgerPipeline(in.Pipeline),
		Mode:              sanitizeLedgerMode(in.Mode),
		RequestedTool:     sanitizeLedgerToolName(in.RequestedTool),
		SelectedTool:      "",
		AttemptIndex:      0,
		Accepted:          false,
		RejectedAtEntry:   true,
		EntryRejectReason: reason,
		ComputeOutcome:    ReliabilityComputeEntryRejected,
		DeliveryOutcome:   ReliabilityDeliveryNotApplicable,
		HumanIntervention: ReliabilityInterventionNone,
		ErrorCode:         errCode,
		CutoffTS:          now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	safeCtx := safeSQLContext(ctx)
	return gdb.WithContext(safeCtx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rec).Error
}

func upsertOrUpdateReliabilityLedgerTx(
	ctx context.Context,
	tx *gorm.DB,
	subID string,
	createFn func() model.ReliabilityLedgerRecord,
	updateFn func(existing *model.ReliabilityLedgerRecord) (map[string]any, bool),
) error {
	safeCtx := safeSQLContext(ctx)
	for attempt := 0; attempt < 6; attempt++ {
		var existing model.ReliabilityLedgerRecord
		err := tx.WithContext(safeCtx).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("submission_id = ?", subID).
			Take(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			rec := createFn()
			res := tx.WithContext(safeCtx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rec)
			if res.Error != nil {
				if isReliabilityRetryableTxErr(res.Error) {
					continue
				}
				return res.Error
			}
			if res.RowsAffected == 1 {
				return nil
			}
			continue
		}
		if err != nil {
			return err
		}
		prevAttempt := existing.AttemptIndex
		prevCompute := existing.ComputeOutcome
		prevDelivery := existing.DeliveryOutcome
		prevHI := existing.HumanIntervention
		updates, changed := updateFn(&existing)
		if !changed || len(updates) == 0 {
			return nil
		}
		res := tx.WithContext(safeCtx).Model(&model.ReliabilityLedgerRecord{}).
			Where(
				"submission_id = ? AND attempt_index = ? AND compute_outcome = ? AND delivery_outcome = ? AND human_intervention = ?",
				subID, prevAttempt, prevCompute, prevDelivery, prevHI,
			).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			return nil
		}
	}
	return errReliabilityCASRetry
}

type ReliabilityAdmissionInput struct {
	SubmissionID  string
	WebRequestID  string
	ExecutionID   string
	Pipeline      string
	Mode          string
	RequestedTool string
	OccurredAt    time.Time
}

func upsertReliabilityAdmissionTx(ctx context.Context, tx *gorm.DB, in ReliabilityAdmissionInput) error {
	safeCtx := safeSQLContext(ctx)
	if !hasReliabilityLedgerTable(tx.WithContext(safeCtx)) {
		return nil
	}
	nowTime := in.OccurredAt
	if nowTime.IsZero() {
		nowTime = time.Now().UTC()
	}
	now := reliabilityLedgerUTC(nowTime)
	subID := sanitizeLedgerCorrelationID(in.SubmissionID)
	if subID == "" {
		return nil
	}
	webReqID := sanitizeLedgerCorrelationID(in.WebRequestID)
	if webReqID == "" {
		_, webReqID = EnsureWebRequestID(safeCtx)
	}
	return upsertOrUpdateReliabilityLedgerTx(
		safeCtx,
		tx,
		subID,
		func() model.ReliabilityLedgerRecord {
			return model.ReliabilityLedgerRecord{
				SubmissionID:      subID,
				WebRequestID:      webReqID,
				BotRunID:          "",
				BotRequestID:      "",
				ExecutionID:       sanitizeLedgerCorrelationID(in.ExecutionID),
				Pipeline:          sanitizeLedgerPipeline(in.Pipeline),
				Mode:              sanitizeLedgerMode(in.Mode),
				RequestedTool:     sanitizeLedgerToolName(in.RequestedTool),
				SelectedTool:      "",
				AttemptIndex:      1,
				Accepted:          true,
				RejectedAtEntry:   false,
				EntryRejectReason: "",
				ComputeOutcome:    ReliabilityComputeQueued,
				DeliveryOutcome:   ReliabilityDeliveryPending,
				HumanIntervention: ReliabilityInterventionNone,
				ErrorCode:         "",
				CutoffTS:          now,
				CreatedAt:         now,
				UpdatedAt:         now,
			}
		},
		func(existing *model.ReliabilityLedgerRecord) (map[string]any, bool) {
			updates := map[string]any{
				"attempt_index": existing.AttemptIndex + 1,
				"updated_at":    now,
			}
			if existing.WebRequestID == "" && webReqID != "" {
				updates["web_request_id"] = webReqID
			}
			return updates, true
		},
	)
}

func incrementReliabilityRetryTx(ctx context.Context, tx *gorm.DB, username, executionID, webRequestID string) error {
	safeCtx := safeSQLContext(ctx)
	if !hasReliabilityLedgerTable(tx.WithContext(safeCtx)) {
		return nil
	}
	subID := SubmissionIDForExecution(username, executionID)
	now := reliabilityLedgerUTC(time.Now().UTC())
	for attempt := 0; attempt < 6; attempt++ {
		var existing model.ReliabilityLedgerRecord
		err := tx.WithContext(safeCtx).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("submission_id = ?", subID).
			Take(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		updates := map[string]any{
			"attempt_index": existing.AttemptIndex + 1,
			"updated_at":    now,
		}
		if existing.WebRequestID == "" {
			if clean := sanitizeLedgerCorrelationID(webRequestID); clean != "" {
				updates["web_request_id"] = clean
			}
		}
		res := tx.WithContext(safeCtx).Model(&model.ReliabilityLedgerRecord{}).
			Where("submission_id = ? AND attempt_index = ?", subID, existing.AttemptIndex).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			return nil
		}
	}
	return errReliabilityCASRetry
}

func IncrementReliabilityRetry(ctx context.Context, username, executionID, webRequestID string) error {
	gdb, ok := reliabilityLedgerDB(ctx)
	if !ok {
		return nil
	}
	return runReliabilityLedgerTx(ctx, gdb, func(tx *gorm.DB) error {
		return incrementReliabilityRetryTx(ctx, tx, username, executionID, webRequestID)
	})
}

type ReliabilityLedgerUpdate struct {
	SubmissionID                 string
	Username                     string
	ExecutionID                  string
	WebRequestID                 string
	BotRunID                     string
	BotRequestID                 string
	Pipeline                     string
	Mode                         string
	RequestedTool                string
	SelectedTool                 string
	MinAttemptIndex              int
	IncrementAttempt             bool
	IncrementOnDuplicateTerminal bool
	ComputeOutcome               string
	DeliveryOutcome              string
	AllowPendingDeliveryReset    bool
	HumanIntervention            string
	ForceIntervention            bool
	ErrorCode                    string
	ClearErrorCode               bool
	OccurredAt                   time.Time
}

func applyReliabilityLedgerUpdate(rec *model.ReliabilityLedgerRecord, in ReliabilityLedgerUpdate, now string) {
	rec.Accepted = true
	rec.RejectedAtEntry = false
	rec.EntryRejectReason = ""
	if rec.Pipeline == "" {
		rec.Pipeline = sanitizeLedgerPipeline(in.Pipeline)
	}
	if v := sanitizeLedgerMode(in.Mode); v != "" && rec.Mode == "" {
		rec.Mode = v
	}
	if v := sanitizeLedgerToolName(in.RequestedTool); v != "" && rec.RequestedTool == "" {
		rec.RequestedTool = v
	}
	if v := sanitizeLedgerToolName(in.SelectedTool); v != "" {
		rec.SelectedTool = v
	}
	if v := sanitizeLedgerCorrelationID(in.WebRequestID); v != "" && rec.WebRequestID == "" {
		rec.WebRequestID = v
	}
	if v := sanitizeLedgerCorrelationID(in.ExecutionID); v != "" && rec.ExecutionID == "" {
		rec.ExecutionID = v
	}
	if v := sanitizeLedgerCorrelationID(in.BotRunID); v != "" {
		rec.BotRunID = v
	}
	if v := sanitizeLedgerCorrelationID(in.BotRequestID); v != "" {
		rec.BotRequestID = v
	}
	created := rec.AttemptIndex == 0
	if rec.AttemptIndex < 1 {
		rec.AttemptIndex = 1
	}
	if in.MinAttemptIndex > rec.AttemptIndex {
		rec.AttemptIndex = in.MinAttemptIndex
	}
	if !created {
		if in.IncrementAttempt {
			rec.AttemptIndex++
		} else if in.IncrementOnDuplicateTerminal && in.ComputeOutcome != "" {
			next := normalizeComputeOutcome(in.ComputeOutcome)
			if isTerminalComputeOutcome(rec.ComputeOutcome) && isTerminalComputeOutcome(next) {
				rec.AttemptIndex++
			}
		}
	}

	if in.ComputeOutcome != "" {
		nextCompute := normalizeComputeOutcome(in.ComputeOutcome)
		if !isTerminalComputeOutcome(rec.ComputeOutcome) || isTerminalComputeOutcome(nextCompute) {
			rec.ComputeOutcome = nextCompute
		}
	}
	if rec.ComputeOutcome == "" {
		rec.ComputeOutcome = ReliabilityComputeQueued
	}

	if in.DeliveryOutcome != "" {
		if nextDelivery := normalizeDeliveryOutcome(in.DeliveryOutcome); nextDelivery != "" {
			if nextDelivery != ReliabilityDeliveryPending ||
				in.AllowPendingDeliveryReset ||
				(rec.DeliveryOutcome != ReliabilityDeliveryReady && rec.DeliveryOutcome != ReliabilityDeliveryFailed) {
				rec.DeliveryOutcome = nextDelivery
			}
		}
	}
	if rec.DeliveryOutcome == "" {
		rec.DeliveryOutcome = ReliabilityDeliveryPending
	}

	if in.HumanIntervention != "" {
		if nextHI := normalizeHumanIntervention(in.HumanIntervention); nextHI != "" {
			switch nextHI {
			case ReliabilityInterventionRequired:
				if rec.HumanIntervention == "" || rec.HumanIntervention == ReliabilityInterventionNone {
					rec.HumanIntervention = ReliabilityInterventionRequired
				}
			case ReliabilityInterventionResolved, ReliabilityInterventionTimedOut:
				if rec.HumanIntervention == ReliabilityInterventionRequired || in.ForceIntervention {
					rec.HumanIntervention = nextHI
				}
			}
		}
	}
	if rec.HumanIntervention == ReliabilityInterventionRequired {
		switch rec.ComputeOutcome {
		case ReliabilityComputeTimedOut:
			rec.HumanIntervention = ReliabilityInterventionTimedOut
		case ReliabilityComputeSucceeded, ReliabilityComputePartial, ReliabilityComputeFailed, ReliabilityComputeCancelled:
			rec.HumanIntervention = ReliabilityInterventionResolved
		}
	}
	if rec.HumanIntervention == "" {
		rec.HumanIntervention = ReliabilityInterventionNone
	}

	if in.ClearErrorCode {
		rec.ErrorCode = ""
	} else if v := sanitizeLedgerCode(in.ErrorCode); v != "" {
		rec.ErrorCode = v
	}

	if rec.CutoffTS == "" {
		rec.CutoffTS = now
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
}

func reliabilityLedgerUpdatesMap(existing *model.ReliabilityLedgerRecord) map[string]any {
	return map[string]any{
		"web_request_id":     existing.WebRequestID,
		"bot_run_id":         existing.BotRunID,
		"bot_request_id":     existing.BotRequestID,
		"execution_id":       existing.ExecutionID,
		"pipeline":           existing.Pipeline,
		"mode":               existing.Mode,
		"requested_tool":     existing.RequestedTool,
		"selected_tool":      existing.SelectedTool,
		"attempt_index":      existing.AttemptIndex,
		"accepted":           existing.Accepted,
		"rejected_at_entry":  existing.RejectedAtEntry,
		"compute_outcome":    existing.ComputeOutcome,
		"delivery_outcome":   existing.DeliveryOutcome,
		"human_intervention": existing.HumanIntervention,
		"error_code":         existing.ErrorCode,
		"updated_at":         existing.UpdatedAt,
	}
}

func updateReliabilityLedgerTx(ctx context.Context, tx *gorm.DB, in ReliabilityLedgerUpdate) error {
	safeCtx := safeSQLContext(ctx)
	if !hasReliabilityLedgerTable(tx.WithContext(safeCtx)) {
		return nil
	}
	subID := sanitizeLedgerCorrelationID(in.SubmissionID)
	if subID == "" && in.ExecutionID != "" {
		subID = SubmissionIDForExecution(in.Username, in.ExecutionID)
	}
	if subID == "" {
		return nil
	}
	nowTime := in.OccurredAt
	if nowTime.IsZero() {
		nowTime = time.Now().UTC()
	}
	now := reliabilityLedgerUTC(nowTime)
	return upsertOrUpdateReliabilityLedgerTx(
		safeCtx,
		tx,
		subID,
		func() model.ReliabilityLedgerRecord {
			rec := model.ReliabilityLedgerRecord{
				SubmissionID:      subID,
				ComputeOutcome:    ReliabilityComputeQueued,
				DeliveryOutcome:   ReliabilityDeliveryPending,
				HumanIntervention: ReliabilityInterventionNone,
			}
			applyReliabilityLedgerUpdate(&rec, in, now)
			return rec
		},
		func(existing *model.ReliabilityLedgerRecord) (map[string]any, bool) {
			applyReliabilityLedgerUpdate(existing, in, now)
			return reliabilityLedgerUpdatesMap(existing), true
		},
	)
}

func UpdateReliabilityLedger(ctx context.Context, in ReliabilityLedgerUpdate) error {
	gdb, ok := reliabilityLedgerDB(ctx)
	if !ok {
		return nil
	}
	return runReliabilityLedgerTx(ctx, gdb, func(tx *gorm.DB) error {
		return updateReliabilityLedgerTx(ctx, tx, in)
	})
}

type ReliabilityCallbackInput struct {
	SubmissionID      string
	Username          string
	ExecutionID       string
	BotRunID          string
	BotRequestID      string
	SelectedTool      string
	ComputeOutcome    string
	DeliveryOutcome   string
	HumanIntervention string
	ErrorCode         string
	OccurredAt        time.Time
}

// RecordReliabilityCallback records an incoming Bot callback or reconciliation
// update onto the existing submission_id row without creating a duplicate row.
func RecordReliabilityCallback(ctx context.Context, in ReliabilityCallbackInput) error {
	gdb, ok := reliabilityLedgerDB(ctx)
	if !ok {
		return nil
	}
	subID := sanitizeLedgerCorrelationID(in.SubmissionID)
	if subID == "" && in.ExecutionID != "" {
		subID = SubmissionIDForExecution(in.Username, in.ExecutionID)
	}
	if subID == "" {
		return nil
	}
	nowTime := in.OccurredAt
	if nowTime.IsZero() {
		nowTime = time.Now().UTC()
	}
	now := reliabilityLedgerUTC(nowTime)
	return runReliabilityLedgerTx(ctx, gdb, func(tx *gorm.DB) error {
		return upsertOrUpdateReliabilityLedgerTx(
			ctx,
			tx,
			subID,
			func() model.ReliabilityLedgerRecord {
				rec := model.ReliabilityLedgerRecord{
					SubmissionID:      subID,
					ComputeOutcome:    ReliabilityComputeUnmatched,
					DeliveryOutcome:   ReliabilityDeliveryPending,
					HumanIntervention: ReliabilityInterventionNone,
				}
				applyReliabilityLedgerUpdate(&rec, ReliabilityLedgerUpdate{
					SubmissionID:      subID,
					Username:          in.Username,
					ExecutionID:       in.ExecutionID,
					BotRunID:          in.BotRunID,
					BotRequestID:      in.BotRequestID,
					SelectedTool:      in.SelectedTool,
					ComputeOutcome:    in.ComputeOutcome,
					DeliveryOutcome:   in.DeliveryOutcome,
					HumanIntervention: in.HumanIntervention,
					ErrorCode:         in.ErrorCode,
					OccurredAt:        nowTime,
				}, now)
				return rec
			},
			func(existing *model.ReliabilityLedgerRecord) (map[string]any, bool) {
				applyReliabilityLedgerUpdate(existing, ReliabilityLedgerUpdate{
					SubmissionID:                 subID,
					Username:                     in.Username,
					ExecutionID:                  in.ExecutionID,
					BotRunID:                     in.BotRunID,
					BotRequestID:                 in.BotRequestID,
					SelectedTool:                 in.SelectedTool,
					IncrementOnDuplicateTerminal: true,
					ComputeOutcome:               in.ComputeOutcome,
					DeliveryOutcome:              in.DeliveryOutcome,
					HumanIntervention:            in.HumanIntervention,
					ErrorCode:                    in.ErrorCode,
					ClearErrorCode:               in.ErrorCode == "" && normalizeComputeOutcome(in.ComputeOutcome) == ReliabilityComputeSucceeded,
					OccurredAt:                   nowTime,
				}, now)
				return reliabilityLedgerUpdatesMap(existing), true
			},
		)
	})
}

func projectionDeliveryOutcomeV2(snapshot *rxBot.ExecutionProjectionV2, message *projectedMessageContent, caughtUp bool) (string, string) {
	if snapshot == nil {
		return ReliabilityDeliveryPending, ""
	}
	var warningCode string
	for _, w := range snapshot.Warnings {
		code := sanitizeLedgerCode(w.Code)
		if strings.Contains(code, "delivery_failed") ||
			strings.Contains(code, "archive_failed") ||
			strings.Contains(code, "result_archive_failed") ||
			code == "archive_inventory_limit_exceeded" ||
			code == "artifact_manifest_invalid" {
			return ReliabilityDeliveryFailed, code
		}
		if warningCode == "" && code != "" {
			warningCode = code
		}
	}
	if dv := snapshot.DeliveryView; dv != nil {
		return genomeDeliveryOutcomeV2(snapshot, dv, caughtUp, warningCode)
	}
	if snapshot.Terminal != nil && caughtUp {
		switch snapshot.Terminal.Status {
		case ReliabilityComputeSucceeded, ReliabilityComputePartial:
			if strings.Contains(warningCode, "delivery") || strings.Contains(warningCode, "archive") ||
				snapshot.TrackingHealth == "degraded" || snapshot.TrackingHealth == "stale" {
				return ReliabilityDeliveryDegraded, warningCode
			}
			if (message != nil && message.Complete) ||
				len(snapshot.Results) > 0 ||
				len(snapshot.Targets) > 0 ||
				snapshot.OutputOffset > 0 ||
				snapshot.Terminal.Status == ReliabilityComputeSucceeded {
				return ReliabilityDeliveryReady, ""
			}
			return ReliabilityDeliveryPending, ""
		case ReliabilityComputeFailed, ReliabilityComputeCancelled, ReliabilityComputeTimedOut:
			return ReliabilityDeliveryFailed, warningCode
		}
	}
	if snapshot.TrackingHealth == "degraded" || snapshot.TrackingHealth == "stale" || snapshot.TrackingHealth == "contract_degraded" {
		return ReliabilityDeliveryDegraded, warningCode
	}
	return ReliabilityDeliveryPending, ""
}

func genomeDeliveryOutcomeV2(
	snapshot *rxBot.ExecutionProjectionV2,
	dv *rxBot.GenomeDeliveryView,
	caughtUp bool,
	warningCode string,
) (string, string) {
	if !dv.Authorized {
		code := "delivery_unauthorized"
		if len(dv.RejectionReasons) > 0 {
			if sanitized := sanitizeLedgerCode(dv.RejectionReasons[0]); sanitized != "" {
				code = sanitized
			}
		}
		return ReliabilityDeliveryFailed, code
	}
	if dv.Retracted {
		return ReliabilityDeliveryFailed, "delivery_retracted"
	}
	axisService := ""
	axisDelivery := ""
	if dv.Axes != nil {
		axisService = dv.Axes.Service
		axisDelivery = dv.Axes.Delivery
	}
	serviceFailed := dv.Service == "failed" || axisService == "failed"
	nonCompletableDeliveryAxis := axisDelivery == "late_supplemented" ||
		axisDelivery == "stopped" ||
		axisDelivery == "missing" ||
		axisDelivery == "none" ||
		axisDelivery == "delegated_partial"
	runStatus := dv.OriginalRunStatus
	if runStatus == "" {
		runStatus = dv.Status
	}
	trackingDegraded := snapshot.TrackingHealth == "degraded" ||
		snapshot.TrackingHealth == "stale" ||
		snapshot.TrackingHealth == "contract_degraded"

	if dv.ContractMode == rxBot.GenomeDeliveryModeLegacyReadonly {
		if len(dv.FormalMissing) > 0 {
			if runStatus == "failed" || serviceFailed {
				return ReliabilityDeliveryFailed, "formal_deliverables_missing"
			}
			return ReliabilityDeliveryDegraded, "formal_deliverables_missing"
		}
		if serviceFailed || runStatus == "failed" {
			return ReliabilityDeliveryFailed, "delivery_failed"
		}
		if dv.Complete || trackingDegraded {
			return ReliabilityDeliveryDegraded, "legacy_readonly_delivery"
		}
		return ReliabilityDeliveryPending, "legacy_readonly_delivery"
	}

	// Bot-side readiness without Web owner readback never maps to Ready.
	if dv.BotReady && !dv.WebOwnerReadable {
		if serviceFailed {
			return ReliabilityDeliveryFailed, "web_owner_readback_failed"
		}
		if trackingDegraded {
			return ReliabilityDeliveryDegraded, "web_owner_readback_pending"
		}
		return ReliabilityDeliveryPending, "web_owner_readback_pending"
	}

	// Missing formal deliverables can never become Ready even with late
	// supplements or a succeeded terminal status on the execution envelope.
	if len(dv.FormalMissing) > 0 {
		if runStatus == "failed" || serviceFailed {
			return ReliabilityDeliveryFailed, "formal_deliverables_missing"
		}
		return ReliabilityDeliveryDegraded, "formal_deliverables_missing"
	}

	if dv.WebOwnerReadable && dv.Complete && len(dv.FormalMissing) == 0 && !nonCompletableDeliveryAxis {
		if serviceFailed {
			return ReliabilityDeliveryFailed, "delivery_service_failed"
		}
		if trackingDegraded {
			code := warningCode
			if code == "" {
				code = "tracking_degraded"
			}
			return ReliabilityDeliveryDegraded, code
		}
		return ReliabilityDeliveryReady, ""
	}

	if serviceFailed || runStatus == "failed" {
		return ReliabilityDeliveryFailed, "delivery_failed"
	}
	if snapshot.Terminal != nil && caughtUp &&
		(snapshot.Terminal.Status == ReliabilityComputeFailed ||
			snapshot.Terminal.Status == ReliabilityComputeCancelled ||
			snapshot.Terminal.Status == ReliabilityComputeTimedOut) {
		return ReliabilityDeliveryFailed, warningCode
	}
	if trackingDegraded {
		return ReliabilityDeliveryDegraded, warningCode
	}
	return ReliabilityDeliveryPending, ""
}

func projectionSelectedToolV2(snapshot *rxBot.ExecutionProjectionV2, command *canonicalMessageExecutionCommand) string {
	if snapshot != nil {
		if snapshot.ContextStage != nil && snapshot.ContextStage.SelectedAgentID != "" {
			if tool := sanitizeLedgerToolName(snapshot.ContextStage.SelectedAgentID); tool != "" {
				return tool
			}
		}
		if snapshot.AgentSlug != "" && snapshot.AgentSlug != expertRouterAgentSlug {
			if tool := sanitizeLedgerToolName(snapshot.AgentSlug); tool != "" {
				return tool
			}
		}
	}
	if command != nil && command.RequestedTool != "" {
		return sanitizeLedgerToolName(command.RequestedTool)
	}
	return ""
}

func projectionHumanInterventionV2(snapshot *rxBot.ExecutionProjectionV2, page *rxBot.ExecutionEventPageV2, computeOutcome string) string {
	sawRequired := false
	sawResolved := false
	if snapshot != nil && snapshot.InputRequired != nil {
		sawRequired = true
	}
	if computeOutcome == ReliabilityComputeWaitingInput {
		sawRequired = true
	}
	if page != nil {
		for _, event := range page.Items {
			switch event.Type {
			case "input.required", "execution.waiting_input", "span.waiting_input":
				sawRequired = true
			case "input.resolved", "execution.resumed":
				sawResolved = true
			}
		}
	}
	if sawRequired && computeOutcome == ReliabilityComputeWaitingInput {
		return ReliabilityInterventionRequired
	}
	if sawResolved {
		return ReliabilityInterventionResolved
	}
	if sawRequired {
		if computeOutcome == ReliabilityComputeTimedOut {
			return ReliabilityInterventionTimedOut
		}
		return ReliabilityInterventionRequired
	}
	return ""
}

type ReliabilityLedgerQuery struct {
	Since    string
	Until    string
	Pipeline string
	Limit    int
}

type ReliabilityLedgerSummary struct {
	TotalInitiated  int64  `json:"total_initiated"`
	Accepted        int64  `json:"accepted"`
	EntryRejected   int64  `json:"entry_rejected"`
	UnmatchedBotRun int64  `json:"unmatched_bot_run"`
	CutoffTS        string `json:"cutoff_ts"`
}

type ReliabilityLedgerExport struct {
	Records []model.ReliabilityLedgerRecord `json:"records"`
	Summary ReliabilityLedgerSummary        `json:"summary"`
}

func parseReliabilityTimestampBound(raw string, endOfDay bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return reliabilityLedgerUTC(parsed), nil
		}
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			parsed = parsed.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		}
		return reliabilityLedgerUTC(parsed), nil
	}
	return "", ErrInvalidReliabilityLedgerFilter
}

func (ps *Service) GetReliabilityLedger(
	ctx context.Context,
	operatorName string,
	query ReliabilityLedgerQuery,
) (ReliabilityLedgerExport, error) {
	if err := authorizeExecutionOperator(ctx, operatorName); err != nil {
		return ReliabilityLedgerExport{}, err
	}
	since, err := parseReliabilityTimestampBound(query.Since, false)
	if err != nil {
		return ReliabilityLedgerExport{}, err
	}
	until, err := parseReliabilityTimestampBound(query.Until, true)
	if err != nil {
		return ReliabilityLedgerExport{}, err
	}
	if since != "" && until != "" && since > until {
		return ReliabilityLedgerExport{}, ErrInvalidReliabilityLedgerFilter
	}
	pipeline := strings.ToLower(strings.TrimSpace(query.Pipeline))
	switch pipeline {
	case "", "all":
		pipeline = "all"
	case ReliabilityPipelineV1, ReliabilityPipelineV2:
	default:
		return ReliabilityLedgerExport{}, ErrInvalidReliabilityLedgerFilter
	}
	limit := query.Limit
	if limit == 0 {
		limit = defaultReliabilityLedgerLimit
	}
	if limit < 0 {
		return ReliabilityLedgerExport{}, ErrInvalidReliabilityLedgerFilter
	}
	if limit > maxReliabilityLedgerLimit {
		limit = maxReliabilityLedgerLimit
	}

	safeCtx := safeSQLContext(ctx)
	gdb := model.DB(safeCtx).WithContext(safeCtx)
	scoped := gdb.Model(&model.ReliabilityLedgerRecord{})
	if since != "" {
		scoped = scoped.Where("cutoff_ts >= ?", since)
	}
	if until != "" {
		scoped = scoped.Where("cutoff_ts <= ?", until)
	}
	if pipeline != "all" {
		scoped = scoped.Where("pipeline = ?", pipeline)
	}

	var acceptedCount, entryRejectedCount, unmatchedCount int64
	if err := scoped.Session(&gorm.Session{}).
		Where("accepted = ? AND rejected_at_entry = ?", true, false).
		Count(&acceptedCount).Error; err != nil {
		return ReliabilityLedgerExport{}, err
	}
	if err := scoped.Session(&gorm.Session{}).
		Where("rejected_at_entry = ?", true).
		Count(&entryRejectedCount).Error; err != nil {
		return ReliabilityLedgerExport{}, err
	}
	if err := scoped.Session(&gorm.Session{}).
		Where("accepted = ? AND (bot_run_id = '' OR compute_outcome = ?)", true, ReliabilityComputeUnmatched).
		Count(&unmatchedCount).Error; err != nil {
		return ReliabilityLedgerExport{}, err
	}

	records := make([]model.ReliabilityLedgerRecord, 0)
	if err := scoped.Session(&gorm.Session{}).
		Order("cutoff_ts DESC, id DESC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return ReliabilityLedgerExport{}, err
	}

	cutoff := until
	if cutoff == "" {
		cutoff = reliabilityLedgerUTC(time.Now().UTC())
	}
	return ReliabilityLedgerExport{
		Records: records,
		Summary: ReliabilityLedgerSummary{
			TotalInitiated:  acceptedCount + entryRejectedCount,
			Accepted:        acceptedCount,
			EntryRejected:   entryRejectedCount,
			UnmatchedBotRun: unmatchedCount,
			CutoffTS:        cutoff,
		},
	}, nil
}
