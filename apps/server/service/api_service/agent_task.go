package api_service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"phytomni-server/common"
	"phytomni-server/common/citation"
	"phytomni-server/common/document_format/mdoc"
	rxBot "phytomni-server/external/bot"
	rxLog "phytomni-server/log"
	"phytomni-server/model"
)

func (ps *Service) AsyncTaskList(ctx context.Context, username string, current, size int) ([]*common.ApiAsyncTaskListResponse, int64, int, error) {

	// Normalize pagination params: the handler reads `current`/`size` query
	// params via strconv.Atoi, defaulting to 0 when absent. size=0 makes the
	// totalPages (total+size-1)/size expression integer-divide-by-zero panic
	// (gin Recovery turns it into 500). Fall back to sane defaults instead of
	// rejecting — the browser always sends current=1&size=10; this only guards
	// bare curl/monitoring probes.
	if size <= 0 {
		size = 10
	}
	if current <= 0 {
		current = 1
	}

	db := model.DB(ctx).WithContext(ctx)
	legacy := db.Model(&model.QuestionAgentLog{}).
		Where("user_name = ? AND delete_at IS NULL", username).
		Where("status IN ?", []string{"RUNNING", "SUCCEEDED", "FAILED"}).
		Where("NULLIF(TRIM(server_id), '') IS NOT NULL OR NULLIF(TRIM(task_id), '') IS NOT NULL OR NULLIF(TRIM(bot_run_id), '') IS NOT NULL").
		Session(&gorm.Session{})

	// Page the shared numeric namespace before loading any long answers or logs.
	index := legacy.Select("id, created_at")
	hasTurns := db.Migrator().HasTable(&model.ConversationTurnV2{})
	if hasTurns {
		turns := db.Model(&model.ConversationTurnV2{}).Select("id, created_at").
			Where("user_name = ? AND delete_at IS NULL", username)
		index = db.Table("(? UNION ALL ?) AS owned_tasks", index, turns)
	}
	scoped := index.Session(&gorm.Session{})
	var total int64
	if err := scoped.Select("count(*)").Scan(&total).Error; err != nil {
		return nil, 0, 0, err
	}

	totalPages := int((total + int64(size) - 1) / int64(size))
	offset := (current - 1) * size
	var ids []int64
	if err := scoped.Select("id").Order("created_at DESC, id DESC").Offset(offset).Limit(size).Scan(&ids).Error; err != nil {
		return nil, 0, 0, err
	}
	rows := make([]*common.ApiAsyncTaskListResponse, 0, len(ids))
	if len(ids) == 0 {
		return rows, total, totalPages, nil
	}
	if err := legacy.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, 0, 0, err
	}
	for _, v := range rows {
		answer, err := ps.normalizeAndRedactCitationAnswerForTool(ctx, username, v.ToolName, v.Answer)
		if err != nil {
			return nil, 0, 0, err
		}
		v.Answer = answer
		if v.FId != 0 {
			var result *model.QuestionAgentLog
			if err := model.DB(ctx).Model(&model.QuestionAgentLog{}).
				Where("id = ? and user_name = ?", v.FId, username).
				First(&result).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					// A corrupt/mismatched parent must not leak another user's
					// dialogue id or make the owner's list unusable.
					continue
				}
				return nil, 0, 0, err
			}
			v.FDialogueId = result.DialogueId
		}
	}

	if hasTurns {
		turns, err := executionTaskRows(db, username, ids)
		if err != nil {
			return nil, 0, 0, err
		}
		rows = append(rows, turns...)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].Id > rows[j].Id
		}
		return rows[i].CreatedAt.After(rows[j].CreatedAt)
	})
	return rows, total, totalPages, nil
}

func executionTaskRows(db *gorm.DB, username string, ids []int64) ([]*common.ApiAsyncTaskListResponse, error) {
	// Keep the owner's turn visible even if its admission cannot be verified.
	// Only a matching admission can supply a public execution control identity.
	var turns []struct {
		common.ApiAsyncTaskListResponse
		BoundID string
	}
	err := db.Table("conversation_turns_v2 AS t").
		Select(`t.id, t.user_name, t.dialogue_id, t.query, t.tool_name, t.created_at, t.updated_at,
			a.execution_id AS bound_id, COALESCE(a.terminal_status, NULLIF(a.status, ''), t.status) AS status`).
		Joins(`LEFT JOIN question_agent_execution_admissions AS a ON
			a.user_name = t.user_name AND a.execution_id = t.execution_id
			AND a.turn_id = t.id AND a.dialogue_id = t.dialogue_id`).
		Where("t.user_name = ? AND t.delete_at IS NULL AND t.id IN ?", username, ids).
		Scan(&turns).Error
	if err != nil {
		return nil, err
	}
	rows := make([]*common.ApiAsyncTaskListResponse, 0, len(turns))
	for i := range turns {
		row := &turns[i].ApiAsyncTaskListResponse
		if ValidateClientTurnID(turns[i].BoundID) == nil {
			row.ExecutionID = turns[i].BoundID
		}
		switch strings.ToLower(row.Status) {
		case "partial", "skipped", "cancellation_requested":
			row.Status = strings.ToUpper(row.Status)
		default:
			row.Status, _ = lifecyclePhase(row.Status, "")
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (ps *Service) AsyncTaskInfo(ctx context.Context, id int, username string) (QuestionAgentLogList *model.QuestionAgentLog, err error) {

	// Scope by id AND owner: the auto-increment id is enumerable, so without the
	// user_name filter any authenticated user could read another user's task row.
	if err = model.DB(ctx).Model(&model.QuestionAgentLog{}).Debug().
		Where("id = ? and user_name = ?", id, username).First(&QuestionAgentLogList).Error; err != nil {
		return nil, errors.New("task not found")
	}
	if strings.TrimSpace(QuestionAgentLogList.TaskId) == "" &&
		strings.TrimSpace(QuestionAgentLogList.BotRunId) == "" &&
		strings.TrimSpace(QuestionAgentLogList.ServerId) == "" {
		return nil, errors.New("task not found")
	}

	copy := *QuestionAgentLogList
	copy.Answer, err = ps.normalizeAndRedactCitationAnswerForTool(ctx, username, copy.ToolName, copy.Answer)
	if err != nil {
		return nil, err
	}
	return &copy, nil
}

func (ps *Service) QueryList(ctx context.Context, username string) ([]*common.QueryListRequest, error) {
	var QuestionAgentLogList []*common.QueryListRequest
	if err := model.DB(ctx).Model(&model.QuestionAgentLog{}).Where("user_name = ? AND f_id = ? AND delete_at IS NULL", username, 0).
		Order("created_at DESC").
		Find(&QuestionAgentLogList).
		Error; err != nil {
		return nil, err
	}

	QADataList := make([]*common.QueryListRequest, 0, len(QuestionAgentLogList))
	for _, v := range QuestionAgentLogList {
		var DataList common.QueryListRequest // non-pointer: zero value is safe when GORM finds no record
		createdAt := v.CreatedAt

		// latest child record for this parent
		err := model.DB(ctx).Model(&model.QuestionAgentLog{}).Where("f_id = ? AND delete_at IS NULL", v.Id).
			Order("created_at DESC").
			Limit(1).
			First(&DataList).Error

		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("No record found for f_id=%d", v.Id)
			} else {
				return nil, err
			}
		}

		if DataList.Id != 0 {
			createdAt = DataList.CreatedAt
		}

		QAData := &common.QueryListRequest{
			Id:         v.Id,
			DialogueId: v.DialogueId,
			TitleQuery: v.TitleQuery,
			CreatedAt:  createdAt,
		}
		QADataList = append(QADataList, QAData)
	}
	if model.DB(ctx).Migrator().HasTable(&model.ConversationTurnV2{}) {
		var turns []model.ConversationTurnV2
		if err := model.DB(ctx).WithContext(ctx).
			Where("user_name = ? AND delete_at IS NULL", username).
			Order("created_at ASC").Find(&turns).Error; err != nil {
			return nil, err
		}
		byDialogue := make(map[string]*common.QueryListRequest, len(QADataList)+len(turns))
		for _, item := range QADataList {
			byDialogue[item.DialogueId] = item
		}
		for _, turn := range turns {
			item := byDialogue[turn.DialogueID]
			if item == nil || turn.ParentID == 0 {
				if item == nil || turn.ParentID == 0 && turn.ID >= item.Id {
					item = &common.QueryListRequest{
						Id: turn.ID, DialogueId: turn.DialogueID,
						TitleQuery: turn.TitleQuery, CreatedAt: turn.CreatedAt,
					}
					byDialogue[turn.DialogueID] = item
				}
			}
			if turn.UpdatedAt.After(item.CreatedAt) {
				item.CreatedAt = turn.UpdatedAt
			}
		}
		QADataList = QADataList[:0]
		for _, item := range byDialogue {
			QADataList = append(QADataList, item)
		}
	}
	sort.Slice(QADataList, func(i, j int) bool {
		return QADataList[i].CreatedAt.After(QADataList[j].CreatedAt)
	})

	return QADataList, nil
}

type ConversationHistoryRow struct {
	*model.QuestionAgentLog
	Projection      map[string]interface{}     `json:"projection,omitempty"`
	Artifacts       []ConversationArtifactLink `json:"artifacts,omitempty"`
	Attachments     []rxBot.AssetAttachmentRef `json:"attachments,omitempty"`
	ResultArchiveV1 bool                       `json:"result_archive_v1,omitempty"`
	Delivery        *AgentTaskDeliveryDTO      `json:"delivery,omitempty"`
	A2UI            *A2uiSurfaceDTO            `json:"a2ui,omitempty"`
	ContextRebuilt  bool                       `json:"context_rebuilt,omitempty"`
	ContextDegraded bool                       `json:"context_degraded,omitempty"`
	RouteReasonCode string                     `json:"route_reason_code,omitempty"`
	SchemaVersion   int                        `json:"schema_version,omitempty"`
	ExecutionID     string                     `json:"execution_id,omitempty"`
	EventCursor     int64                      `json:"event_cursor,omitempty"`
}

func (ps *Service) AnswerCheck(ctx context.Context, username string, dialogueId string) ([]*ConversationHistoryRow, error) {
	result, err := ps.AnswerCheckWithMode(ctx, username, dialogueId, HistoryReadModeFromConfig())
	if err != nil {
		return nil, err
	}
	rows := make([]*ConversationHistoryRow, 0, len(result.Rows))
	for _, row := range result.Rows {
		if row == nil {
			continue
		}
		historyRow := &ConversationHistoryRow{QuestionAgentLog: row}
		private, contextErr := LoadBotConversationContext(ctx, username, row.Id)
		if contextErr != nil {
			return nil, contextErr
		}
		historyRow.Attachments = append([]rxBot.AssetAttachmentRef(nil), private.InputAttachments...)
		historyRow.A2UI = decodeConversationActiveA2UI(private)
		projection, _, projectionErr := unmarshalPersistedProjectionWithContext(row.BotProjectionJSON)
		if projectionErr != nil {
			return nil, projectionErr
		}
		historyRow.ResultArchiveV1 = projection.ResultArchiveV1
		historyRow.Projection = publicBotProjection(projection)
		historyRow.Delivery = agentTaskDeliveryDTO(projection)
		if projection.ResultArchiveV1 || len(projection.Artifacts.Paths) > 0 {
			links, linkErr := ps.conversationArtifactLinks(ctx, username, dialogueId, row.Id)
			if linkErr != nil {
				return nil, linkErr
			}
			historyRow.Artifacts = links
		}
		if row.Status == statusSucceeded {
			if private.Stage != nil {
				historyRow.ContextRebuilt = private.Stage.ContextRebuilt
				historyRow.ContextDegraded = private.Stage.ContextDegraded
				historyRow.RouteReasonCode = private.Stage.RouteReasonCode
			}
			if private.SettlementState == conversationSettlementRebuildRequired {
				historyRow.ContextDegraded = true
			}
		}
		var admission model.QuestionAgentExecutionAdmission
		admissionErr := model.DB(ctx).Where(
			"user_name = ? AND message_id = ?", username, row.Id,
		).Take(&admission).Error
		if admissionErr == nil {
			historyRow.SchemaVersion = executionCommandSchemaVersion
			historyRow.ExecutionID = admission.ExecutionID
			historyRow.EventCursor = admission.LatestCursor
		} else if !errors.Is(admissionErr, gorm.ErrRecordNotFound) {
			return nil, admissionErr
		}
		rows = append(rows, historyRow)
	}
	return rows, nil
}

// AnswerCheckWithMode exposes the reversible history source boundary to Web
// callers that need an observation outcome. The existing AnswerCheck wrapper
// above deliberately returns only rows, preserving the public HTTP payload.
func (ps *Service) AnswerCheckWithMode(ctx context.Context, username string, dialogueId string, mode HistoryReadMode) (HistoryReadResult, error) {
	var result HistoryReadResult
	var err error
	switch mode {
	case HistoryReadModeDual:
		result, err = ps.answerCheckProjectionFirst(ctx, username, dialogueId, true)
	case HistoryReadModeProjection:
		result, err = ps.answerCheckProjectionFirst(ctx, username, dialogueId, false)
	default:
		result.Rows, err = ps.answerCheckLegacy(ctx, username, dialogueId)
		result.Source = historySourceLegacy
		if len(result.Rows) > 0 {
			result.Sources = make([]string, len(result.Rows))
			for index := range result.Sources {
				result.Sources[index] = historySourceLegacy
			}
		}
	}
	if err != nil {
		return HistoryReadResult{}, err
	}
	result.Rows = cloneHistoryRows(result.Rows)
	for _, row := range result.Rows {
		if row == nil {
			continue
		}
		row.Answer, err = ps.normalizeAndRedactCitationAnswerForTool(ctx, username, row.ToolName, row.Answer)
		if err != nil {
			return HistoryReadResult{}, err
		}
	}
	return result, nil
}

// answerCheckLegacy is the compatibility path used when the dual-read flag is
// disabled. Keep its projection and Bot overlay order unchanged so disabling
// the new mode is an immediate rollback for existing callers.
func (ps *Service) answerCheckLegacy(ctx context.Context, username string, dialogueId string) (QuestionAgentLogList []*model.QuestionAgentLog, err error) {
	QuestionAgentLogList, err = ps.loadHistoryRows(ctx, username, dialogueId)
	if err != nil {
		return nil, err
	}

	// A persisted bounded projection is the first history source during the
	// reversible cutover. It remains available even when Bot is dark or
	// temporarily unreachable; Web-owned fields stay on the row.
	if err := ps.overlayPersistedBotProjections(ctx, QuestionAgentLogList); err != nil {
		return nil, err
	}

	// Bot is the content source of truth when the gateway is active: overlay MySQL
	// transition fields with Bot content, leaving Web-only fields (id,
	// reaction_type, upload_path) intact. proxy_enabled=false or Bot unreachable
	// falls back to MySQL legacy fields (degrade, not error).
	if rxBot.BotConfig != nil && rxBot.BotConfig.ProxyEnabled {
		if err := ps.overlayBotContent(ctx, dialogueId, QuestionAgentLogList); err != nil {
			return nil, err
		}
	}
	return QuestionAgentLogList, nil
}

// loadHistoryRows reads only the authenticated owner's parent and children.
// Projection reads reuse the same owner predicate in LoadBotRunProjection.
func (ps *Service) loadHistoryRows(ctx context.Context, username string, dialogueId string) (QuestionAgentLogList []*model.QuestionAgentLog, err error) {
	var QuestionAgentLog *model.QuestionAgentLog
	// First() returns ErrRecordNotFound when there is no match but still fills the
	// struct with &{Id:0}; if that Id were used to query children, f_id=0 (the
	// parent-row sentinel) would match every root row across all dialogues.
	// Defensive guard: treat RecordNotFound as a new/empty dialogue and return nil;
	// propagate all other errors.
	if err = model.DB(ctx).Model(&model.QuestionAgentLog{}).
		Where("user_name = ? AND dialogue_id = ? AND f_id = ? AND delete_at IS NULL", username, dialogueId, 0).
		First(&QuestionAgentLog).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	// Scope children to the same owner as the parent. Defense-in-depth: child
	// rows are written under the dialogue owner, so a row with a different
	// user_name attached to an owned parent (via a write bug or DB corruption)
	// must never surface through history.
	if err = model.DB(ctx).Model(&model.QuestionAgentLog{}).
		Where("user_name = ? AND f_id = ? AND delete_at IS NULL", username, QuestionAgentLog.Id).
		Find(&QuestionAgentLogList).Error; err != nil {
		return nil, err
	}
	newList := make([]*model.QuestionAgentLog, 0, len(QuestionAgentLogList)+1)
	newList = append(newList, QuestionAgentLog)
	newList = append(newList, QuestionAgentLogList...)
	QuestionAgentLogList = newList
	return QuestionAgentLogList, nil
}

const (
	historyFallbackMissingRunID   = "blank_run_id"
	historyFallbackProjectionRead = "projection_unavailable"
	historyFallbackProjectionBad  = "projection_malformed"
	historyFallbackRunIDMismatch  = "run_id_mismatch"
	historyFallbackBotUnavailable = "bot_read_unavailable"
)

func projectionFallbackReason(row *model.QuestionAgentLog, projection BotRunProjection, err error) string {
	if row == nil || strings.TrimSpace(row.BotRunId) == "" {
		return historyFallbackMissingRunID
	}
	if err != nil {
		var decodeErr *ProjectionDecodeError
		if errors.As(err, &decodeErr) {
			return historyFallbackProjectionBad
		}
		return historyFallbackProjectionRead
	}
	if strings.TrimSpace(projection.RunID) == "" || strings.TrimSpace(projection.RunID) != strings.TrimSpace(row.BotRunId) {
		return historyFallbackRunIDMismatch
	}
	return historyFallbackProjectionRead
}

func cloneHistoryRows(rows []*model.QuestionAgentLog) []*model.QuestionAgentLog {
	cloned := make([]*model.QuestionAgentLog, len(rows))
	for index, row := range rows {
		if row == nil {
			continue
		}
		copy := *row
		cloned[index] = &copy
	}
	return cloned
}

func normalizedHistoryStatus(status string) string {
	return strings.ToUpper(strings.TrimSpace(status))
}

func aggregateHistorySource(sources []string) string {
	if len(sources) == 0 {
		return historySourceLegacy
	}
	for _, source := range sources {
		if source != historySourceProjection {
			return historySourceLegacy
		}
	}
	return historySourceProjection
}

// answerCheckProjectionFirst renders validated persisted projections before
// legacy row fields. Dual mode additionally performs a bounded Bot list read
// solely for safe count/status/revision comparison; it never exposes that
// response or lets it overwrite Web-owned history rows.
func (ps *Service) answerCheckProjectionFirst(ctx context.Context, username string, dialogueId string, dual bool) (HistoryReadResult, error) {
	rows, err := ps.loadHistoryRows(ctx, username, dialogueId)
	if err != nil {
		return HistoryReadResult{}, err
	}
	legacyRows := cloneHistoryRows(rows)
	sources := make([]string, len(rows))
	for index := range sources {
		sources[index] = historySourceLegacy
	}
	fallbackReason := ""
	hasRun := false
	projectionByRun := make(map[string]BotRunProjection)
	for index, row := range rows {
		if row == nil {
			continue
		}
		runID := strings.TrimSpace(row.BotRunId)
		if runID != "" {
			hasRun = true
		}
		projection, projectionErr := BotRunProjection{}, error(nil)
		if runID != "" && strings.TrimSpace(row.UserName) != "" {
			projection, projectionErr = LoadBotRunProjection(ctx, username, row.Id)
		} else {
			projectionErr = ErrBotProjectionNotFound
		}
		applied := false
		if projectionErr == nil && strings.TrimSpace(projection.RunID) == runID && runID != "" {
			var err error
			applied, err = applyBotProjectionToHistoryRow(row, projection)
			if err != nil {
				return HistoryReadResult{}, err
			}
		}
		if applied {
			sources[index] = historySourceProjection
			projectionByRun[runID] = projection
			if dual {
				observeHistoryRead(historyObservationProjectionHit)
				if normalizedHistoryStatus(projection.Status) != normalizedHistoryStatus(legacyRows[index].Status) && normalizedHistoryStatus(legacyRows[index].Status) != "" {
					observeHistoryRead(historyObservationStatusMismatch)
				}
			}
			continue
		}
		if dual {
			observeHistoryRead(historyObservationLegacyFallback)
		}
		if fallbackReason == "" {
			fallbackReason = projectionFallbackReason(row, projection, projectionErr)
		}
	}

	if dual && hasRun && rxBot.BotConfig != nil && rxBot.BotConfig.ProxyEnabled {
		resp, listErr := rxBot.NewClient().ListRuns(ctx, dialogueId)
		if listErr != nil {
			observeHistoryRead(historyObservationBotUnavailable)
			rows = legacyRows
			for index := range sources {
				if sources[index] == historySourceProjection {
					observeHistoryRead(historyObservationLegacyFallback)
				}
				sources[index] = historySourceLegacy
			}
			fallbackReason = historyFallbackBotUnavailable
		} else {
			expectedRuns := make(map[string]struct{})
			for _, row := range rows {
				if row != nil {
					if runID := strings.TrimSpace(row.BotRunId); runID != "" {
						expectedRuns[runID] = struct{}{}
					}
				}
			}
			if len(resp.Data) != len(expectedRuns) {
				observeHistoryRead(historyObservationCountMismatch)
			}
			for _, record := range resp.Data {
				runID := strings.TrimSpace(record.RunID)
				if runID == "" {
					continue
				}
				projection, decodeErr := DecodeRunProjection(&record)
				if decodeErr != nil {
					continue
				}
				stored, ok := projectionByRun[runID]
				if !ok {
					continue
				}
				if normalizedHistoryStatus(stored.Status) != normalizedHistoryStatus(projection.Status) {
					observeHistoryRead(historyObservationStatusMismatch)
				}
				if stored.ReportRevision >= 0 && projection.ReportRevision >= 0 && stored.ReportRevision != projection.ReportRevision {
					observeHistoryRead(historyObservationRevisionMismatch)
				}
			}
		}
	}

	return HistoryReadResult{
		Rows:           rows,
		Source:         aggregateHistorySource(sources),
		FallbackReason: fallbackReason,
		Sources:        sources,
	}, nil
}

// overlayBotContent fetches Bot runs for a dialogue in a single call and
// overrides the content columns (query/answer/tool_name/status) on rows that
// carry a bot_run_id, leaving Web-only fields (id, reaction_type, upload_path)
// intact. Bot transport failures retain the stored source; malformed reference
// projections return their generic formatting error to the authorized reader.
func (ps *Service) overlayBotContent(ctx context.Context, dialogueId string, list []*model.QuestionAgentLog) error {
	hasRun := false
	for _, r := range list {
		if r.BotRunId != "" {
			hasRun = true
			break
		}
	}
	if !hasRun {
		return nil
	}
	resp, err := rxBot.NewClient().ListRuns(ctx, dialogueId)
	if err != nil {
		rxLog.Sugar().Warnw("answer-check bot list runs failed, using legacy fields", "dialogue_id", dialogueId, "err", err)
		return nil
	}
	byRun := make(map[string]rxBot.RunRecord, len(resp.Data))
	for _, rec := range resp.Data {
		byRun[rec.RunID] = rec
	}
	for _, row := range list {
		if row.BotRunId == "" {
			continue
		}
		// A valid persisted projection has already crossed the modern boundary
		// above. Do not let a legacy flat/list response replace it with an older
		// or less complete shape during history replay. If the JSON is malformed,
		// retain the Bot response as the safe fallback.
		if projection, projectionErr := LoadBotRunProjection(ctx, row.UserName, row.Id); projectionErr == nil && projection.RunID == strings.TrimSpace(row.BotRunId) {
			continue
		}
		rec, ok := byRun[row.BotRunId]
		if !ok {
			continue
		}
		if projection, projectionErr := DecodeRunProjection(&rec); projectionErr == nil && projection.RunID == strings.TrimSpace(row.BotRunId) {
			formatted, _, _ := rxBot.ParseRunFormatted(rec.Result)
			if _, err := applyBotProjectionToHistoryRowWithFormatted(row, projection, formatted); err != nil {
				return err
			}
			continue
		}
		if rec.Query != "" {
			row.Query = rec.Query
		}
		// Reshape from the run's formatted envelope (/v1/runs keeps
		// result.formatted in default mode) so cited/data history replays carry
		// the JSON the Web app parses. deep_genome's assembled report arrives as
		// result.final_report (no formatted block); fall back to it, then to the
		// flat answer for runs with no rendered content yet (still running, or
		// analyst awaiting Bot's formatted answer).
		if f, answerText, ok := rxBot.ParseRunFormatted(rec.Result); ok {
			answer, err := rxBot.ShapeAnswer(rec.Agent, answerText, f)
			if err != nil {
				return err
			}
			row.Answer = answer
		} else if fr, ok := rxBot.ParseRunFinalReport(rec.Result); ok {
			// final_report is deep_genome-exclusive; reshape with the known slug.
			answer, err := rxBot.ShapeAnswer("deep_genome", fr, nil)
			if err != nil {
				return err
			}
			row.Answer = answer
		} else if rec.Answer != "" {
			row.Answer = rec.Answer
		}
		if rec.ToolName != "" {
			row.ToolName = rec.ToolName
		}
		if rec.Status != "" {
			// The Web app gates the download button on the exact-case "SUCCEEDED";
			// Bot returns lowercase. Normalize like the update-log write path.
			row.Status = strings.ToUpper(rec.Status)
		}
	}
	return nil
}

func (ps *Service) overlayPersistedBotProjections(ctx context.Context, list []*model.QuestionAgentLog) error {
	for _, row := range list {
		if row == nil || strings.TrimSpace(row.BotRunId) == "" || strings.TrimSpace(row.UserName) == "" {
			continue
		}
		projection, err := LoadBotRunProjection(ctx, row.UserName, row.Id)
		if err != nil || strings.TrimSpace(projection.RunID) == "" || projection.RunID != strings.TrimSpace(row.BotRunId) {
			continue
		}
		if _, err := applyBotProjectionToHistoryRow(row, projection); err != nil {
			return err
		}
	}
	return nil
}

func applyBotProjectionToHistoryRow(row *model.QuestionAgentLog, projection BotRunProjection) (bool, error) {
	return applyBotProjectionToHistoryRowWithFormatted(row, projection, nil)
}

func persistedCitedAnswerMatchesReport(answer string, report string) (bool, error) {
	var shaped struct {
		Content string          `json:"content"`
		DocList json.RawMessage `json:"doc_list"`
	}
	if err := json.Unmarshal([]byte(answer), &shaped); err != nil {
		return false, nil
	}
	rows, err := citation.DecodeRows(shaped.DocList)
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	persistedBody, _, err := mdoc.SplitOwnedReferences(shaped.Content, rows)
	if err != nil {
		return false, err
	}
	projectedBody, _, err := mdoc.SplitOwnedReferences(report, rows)
	if err != nil {
		return false, err
	}
	return persistedBody == projectedBody, nil
}

func applyBotProjectionToHistoryRowWithFormatted(row *model.QuestionAgentLog, projection BotRunProjection, formatted *rxBot.Formatted) (bool, error) {
	if row == nil || strings.TrimSpace(projection.RunID) == "" {
		return false, nil
	}
	if err := validateCitationReferencesForAgent(projection.Agent, formatted); err != nil {
		return false, err
	}
	if formatted != nil && isCitedReportAgent(projection.Agent) {
		isV2, err := rxBot.ValidateFormattedClaimEvidence(formatted)
		if err != nil {
			return false, err
		}
		if !isV2 {
			if trimmed := bytes.TrimSpace(formatted.ClaimEvidence); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				if _, err := citation.NormalizeClaimEvidenceRows(trimmed); err != nil {
					return false, err
				}
			}
		}
	}
	if projection.Agent == "data" {
		if hasFormattedTable(formatted) {
			answer, err := rxBot.ShapeAnswer(projection.Agent, "", formatted)
			if err != nil {
				return false, err
			}
			row.Answer = answer
		}
	} else if report := projection.VisibleReport(); strings.TrimSpace(report) != "" {
		citedAgent := isCitedReportAgent(projection.Agent)
		preserveDurableCited := false
		if formatted == nil && citedAgent && strings.TrimSpace(row.BotRunId) == strings.TrimSpace(projection.RunID) &&
			row.BotReportRevision == projection.ReportRevision {
			var err error
			preserveDurableCited, err = persistedCitedAnswerMatchesReport(row.Answer, report)
			if err != nil {
				return false, err
			}
		}
		if !preserveDurableCited {
			// A same-revision historical placeholder may still own the report's
			// bibliography. Recover only that binding, never a different body.
			if formatted == nil && citedAgent && row.BotRunId == projection.RunID && row.BotReportRevision == projection.ReportRevision {
				var previous struct {
					Content       *string         `json:"content"`
					DocList       json.RawMessage `json:"doc_list"`
					ClaimEvidence json.RawMessage `json:"claim_evidence"`
				}
				if json.Unmarshal([]byte(row.Answer), &previous) == nil && previous.Content != nil && !validReportText(projection.Agent, *previous.Content) {
					formatted = &rxBot.Formatted{
						References:    previous.DocList,
						ClaimEvidence: previous.ClaimEvidence,
					}
				}
			}
			answer, err := rxBot.ShapeAnswer(projection.Agent, report, formatted)
			if err != nil {
				return false, err
			}
			row.Answer = answer
		}
		if citedAgent && row.Answer != "" {
			redacted, err := redactCitedAnswerClaimEvidence(row.Answer, func(docID string) bool {
				return canViewSourceExcerptForUser(context.Background(), row.UserName, docID)
			})
			if err != nil {
				return false, err
			}
			row.Answer = redacted
		}
	} else if !validStoredReportAnswer(projection.Agent, row.Answer) {
		row.Answer = ""
	}
	if strings.TrimSpace(projection.Status) != "" {
		row.Status = projection.Status
		if projectionHasPendingRequiredDelivery(projection) && !isProjectionFailureStatus(projection.Status) {
			row.Status = businessStatusForPendingDelivery(projection.Status)
		}
	}
	if toolName := slugToToolName[projection.Agent]; toolName != "" {
		row.ToolName = toolName
	}
	return true, nil
}

// canViewSourceExcerptForUser enforces fail-closed source excerpt redaction.
// Phytomni-Web owns no corpus-document ACL table, so unless explicit verified
// authorization exists for docID for an authenticated user, excerpt viewing
// is denied (returning false so citation.RedactClaimEvidence blanks
// evidence_excerpt and sets excerpt_redacted=true).
func canViewSourceExcerptForUser(ctx context.Context, username, docID string) bool {
	_ = ctx
	if strings.TrimSpace(username) == "" || strings.TrimSpace(docID) == "" {
		return false
	}
	return false
}

func (ps *Service) sourceExcerptPolicy(ctx context.Context, username string) func(docID string) bool {
	return func(docID string) bool {
		return canViewSourceExcerptForUser(ctx, username, docID)
	}
}

func redactCitedAnswerClaimEvidence(answer string, canViewSourceExcerpt func(docID string) bool) (string, error) {
	if isV2, err := citation.ValidateC3V2EnvelopeObject([]byte(answer)); err != nil {
		return "", err
	} else if isV2 {
		return answer, nil
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(answer), &envelope) != nil || envelope == nil {
		return answer, nil
	}
	claimsRaw, hasClaims := envelope["claim_evidence"]
	if !hasClaims {
		return answer, nil
	}
	items, err := citation.NormalizeClaimEvidenceRows(claimsRaw)
	if err != nil {
		return "", err
	}
	redacted := citation.RedactClaimEvidence(items, canViewSourceExcerpt)
	encodedClaims, err := json.Marshal(redacted)
	if err != nil {
		return "", citation.ErrInvalidClaimEvidence
	}
	envelope["claim_evidence"] = encodedClaims
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return "", citation.ErrInvalidClaimEvidence
	}
	return string(encoded), nil
}

func (ps *Service) normalizeAndRedactCitationAnswerForTool(ctx context.Context, username, toolName, answer string) (string, error) {
	isV2, err := citation.ValidateC3V2EnvelopeObject([]byte(answer))
	if err != nil {
		return "", err
	}
	if isV2 {
		var envelope map[string]json.RawMessage
		if json.Unmarshal([]byte(answer), &envelope) != nil || envelope == nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		detached := make(map[string]json.RawMessage)
		for _, key := range citation.C3V2EnvelopeKeys {
			if raw, exists := envelope[key]; exists {
				detached[key] = raw
				delete(envelope, key)
			}
		}
		withoutC3, err := citation.MarshalObjectWithRawFields(envelope)
		if err != nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		normalized, err := normalizeCitationAnswerForTool(toolName, string(withoutC3))
		if err != nil {
			return "", err
		}
		var out map[string]json.RawMessage
		if json.Unmarshal([]byte(normalized), &out) != nil || out == nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		for key, raw := range detached {
			out[key] = raw
		}
		encoded, err := citation.MarshalObjectWithRawFields(out)
		if err != nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		return string(encoded), nil
	}
	normalized, err := normalizeCitationAnswerForTool(toolName, answer)
	if err != nil {
		return "", err
	}
	return redactCitedAnswerClaimEvidence(normalized, ps.sourceExcerptPolicy(ctx, username))
}

func (ps *Service) QueryListDelete(ctx context.Context, name string, id int) (int, error) {
	if model.DB(ctx).Migrator().HasTable(&model.ConversationTurnV2{}) {
		var dialogueID string
		now := time.Now().UTC()
		err := model.DB(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var root model.ConversationTurnV2
			lookup := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("user_name = ? AND id = ? AND parent_id = 0 AND delete_at IS NULL", name, id).
				Take(&root)
			if errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
				return gorm.ErrRecordNotFound
			}
			if lookup.Error != nil {
				return lookup.Error
			}
			dialogueID = root.DialogueID
			if err := tx.Model(&model.ConversationTurnV2{}).
				Where("user_name = ? AND dialogue_id = ? AND delete_at IS NULL", name, dialogueID).
				Updates(map[string]any{"delete_at": now, "updated_at": now}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.ConversationMessageV2{}).
				Where("user_name = ? AND dialogue_id = ? AND delete_at IS NULL", name, dialogueID).
				Updates(map[string]any{"delete_at": now, "updated_at": now}).Error; err != nil {
				return err
			}
			var executionIDs []string
			if tx.Migrator().HasTable(&model.QuestionAgentExecutionAdmission{}) {
				if err := tx.Model(&model.QuestionAgentExecutionAdmission{}).
					Where("user_name = ? AND dialogue_id = ?", name, dialogueID).
					Pluck("execution_id", &executionIDs).Error; err != nil {
					return err
				}
			}
			if len(executionIDs) > 0 {
				for _, value := range []any{
					&model.QuestionAgentExecutionOutbox{}, &model.QuestionAgentExecutionEventV2{},
				} {
					if tx.Migrator().HasTable(value) {
						if err := tx.Where("user_name = ? AND execution_id IN ?", name, executionIDs).Delete(value).Error; err != nil {
							return err
						}
					}
				}
			}
			if tx.Migrator().HasTable(&model.QuestionAgentExecutionAdmission{}) {
				if err := tx.Where("user_name = ? AND dialogue_id = ?", name, dialogueID).
					Delete(&model.QuestionAgentExecutionAdmission{}).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			if rxBot.BotConfig != nil && rxBot.BotConfig.ProxyEnabled {
				_, _ = rxBot.NewClient().TombstoneConversationContext(
					context.WithoutCancel(ctx),
					rxBot.ContextTombstoneRequest{SchemaVersion: 1, ConversationKey: dialogueID},
				)
			}
			return id, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, errors.New("failed to delete conversation")
		}
	}
	var root model.QuestionAgentLog
	needsTombstone := false
	err := model.DB(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_name = ? AND id = ? AND f_id = ?", name, id, 0).
			First(&root).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrConversationDeleteNotFound
		}
		if err != nil {
			return err
		}
		if root.DeleteAt != nil && root.LogStatus == conversationDeleteAcked {
			return nil
		}
		if root.DeleteAt != nil && root.LogStatus == conversationDeletePending {
			needsTombstone = true
			return nil
		}

		now := time.Now()
		updates := map[string]any{"log_status": conversationDeletePending}
		if root.DeleteAt == nil {
			updates["delete_at"] = now
		}
		result := tx.Model(&model.QuestionAgentLog{}).
			Where("user_name = ? AND id = ? AND f_id = ?", name, id, 0).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrConversationDeleteNotFound
		}
		// Execution admissions are only an owner/correlation cache. Remove them
		// with the owning conversation so an old execution UUID cannot continue
		// resolving after the visible history has been deleted. The table is an
		// operator-controlled additive migration, so legacy deployments without
		// it retain their existing delete behavior.
		if tx.Migrator().HasTable(&executionAdmission{}) {
			if err := tx.Where(
				"user_name = ? AND dialogue_id = ?", name, root.DialogueId,
			).Delete(&executionAdmission{}).Error; err != nil {
				return err
			}
		}
		needsTombstone = true
		return nil
	})
	if errors.Is(err, ErrConversationDeleteNotFound) {
		return 0, ErrConversationDeleteNotFound
	}
	if err != nil {
		return 0, errors.New("failed to delete conversation")
	}
	if !needsTombstone {
		return id, nil
	}
	if err := ps.tombstoneDeletedConversation(context.WithoutCancel(ctx), root); err != nil {
		rxLog.SugarContext(ctx).Warnw(
			"conversation context tombstone deferred",
			"conversation_row_id", id,
			"reason", "bot_tombstone_failed",
		)
	}
	return id, nil
}

func (ps *Service) QueryListRename(ctx context.Context, name string, id int, rename string) (string, error) {
	if model.DB(ctx).Migrator().HasTable(&model.ConversationTurnV2{}) {
		result := model.DB(ctx).WithContext(ctx).Model(&model.ConversationTurnV2{}).
			Where("user_name = ? AND id = ? AND parent_id = 0 AND delete_at IS NULL", name, id).
			Updates(map[string]any{"title_query": rename, "updated_at": time.Now().UTC()})
		if result.Error != nil {
			return "", errors.New("failed to update title query list")
		}
		if result.RowsAffected > 0 {
			return rename, nil
		}
	}
	db := model.DB(ctx).Model(&model.QuestionAgentLog{}).Debug()

	result := db.Where("user_name = ? and id = ? and f_id = 0 and delete_at IS NULL", name, id).Update("title_query", rename)
	if result.Error != nil {
		return "", errors.New("failed to update title query list")
	}
	if result.RowsAffected == 0 {
		return "", errors.New("no matching title query record found")
	}

	return rename, nil
}

func (ps *Service) QueryReactionType(ctx context.Context, id int, reactionType, name string) (int, error) {
	if model.DB(ctx).Migrator().HasTable(&model.ConversationTurnV2{}) {
		result := model.DB(ctx).WithContext(ctx).Model(&model.ConversationTurnV2{}).
			Where("user_name = ? AND id = ? AND delete_at IS NULL", name, id).
			Updates(map[string]any{"reaction_type": reactionType, "updated_at": time.Now().UTC()})
		if result.Error != nil {
			return 0, errors.New("failed to update reaction record")
		}
		if result.RowsAffected > 0 {
			return id, nil
		}
	}
	db := model.DB(ctx).Model(&model.QuestionAgentLog{}).Debug()

	result := db.Where("user_name = ? and id = ? and delete_at IS NULL", name, id).Update("reaction_type", reactionType)
	if result.Error != nil {
		return 0, errors.New("failed to update reaction record")
	}
	if result.RowsAffected == 0 {
		return 0, errors.New("no matching like/dislike record found")
	}

	return id, nil
}

func (ps *Service) QueryCollect(ctx context.Context, id int, collectType, name string) (int, error) {
	if model.DB(ctx).Migrator().HasTable(&model.ConversationTurnV2{}) {
		result := model.DB(ctx).WithContext(ctx).Model(&model.ConversationTurnV2{}).
			Where("user_name = ? AND id = ? AND delete_at IS NULL", name, id).
			Updates(map[string]any{"collect_type": collectType, "updated_at": time.Now().UTC()})
		if result.Error != nil {
			return 0, errors.New("failed to update favorite record")
		}
		if result.RowsAffected > 0 {
			return id, nil
		}
	}
	db := model.DB(ctx).Model(&model.QuestionAgentLog{}).Debug()

	result := db.Where("user_name = ? and id = ? and delete_at IS NULL", name, id).Update("collect_type", collectType)
	if result.Error != nil {
		return 0, errors.New("failed to update favorite record")
	}
	if result.RowsAffected == 0 {
		return 0, errors.New("no matching favorite record found")
	}

	return id, nil
}

func (ps *Service) QueryCollectList(ctx context.Context, name string) ([]*common.ApiQueryCollectListResponse, error) {

	CollectList := make([]*common.ApiQueryCollectListResponse, 0)
	err := model.DB(ctx).Model(&model.QuestionAgentLog{}).Debug().
		Where("user_name = ? and collect_type =? and delete_at IS NULL", name, "1").
		Order("created_at DESC").
		Find(&CollectList).Error
	if err != nil {
		return nil, errors.New("collect_list query failed")
	}
	if model.DB(ctx).Migrator().HasTable(&model.ConversationTurnV2{}) {
		var turns []model.ConversationTurnV2
		if err := model.DB(ctx).WithContext(ctx).
			Where("user_name = ? AND collect_type = ? AND delete_at IS NULL", name, "1").
			Order("created_at DESC").Find(&turns).Error; err != nil {
			return nil, errors.New("collect_list query failed")
		}
		seen := make(map[int64]struct{}, len(CollectList)+len(turns))
		for _, item := range CollectList {
			seen[item.Id] = struct{}{}
		}
		for _, turn := range turns {
			if _, exists := seen[turn.ID]; exists {
				continue
			}
			CollectList = append(CollectList, &common.ApiQueryCollectListResponse{
				Id: turn.ID, DialogueId: turn.DialogueID, Query: turn.Query, CreatedAt: turn.CreatedAt,
			})
		}
		sort.Slice(CollectList, func(i, j int) bool { return CollectList[i].CreatedAt.After(CollectList[j].CreatedAt) })
	}

	return CollectList, nil
}
