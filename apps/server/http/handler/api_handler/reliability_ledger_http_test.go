package api_handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/i18n"
	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
	"phytomni-server/service/api_service"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"gorm.io/gorm"
)

func setupReliabilityLedgerHTTPDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			email TEXT,
			code TEXT,
			chat_limit INTEGER DEFAULT 0,
			delete_at DATETIME NULL
		)`,
		`CREATE TABLE tool_names (
			id INTEGER PRIMARY KEY,
			tool_name TEXT NOT NULL
		)`,
		`CREATE TABLE user_tool_names (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL,
			tool_id TEXT NOT NULL
		)`,
		`CREATE TABLE question_agent_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dialogue_id TEXT, f_id INTEGER DEFAULT 0, server_id TEXT, bot_run_id TEXT, bot_projection_json TEXT, bot_report_revision INTEGER NOT NULL DEFAULT -1,
			user_name TEXT, query TEXT, title_query TEXT, answer TEXT,
			follow_up_questions TEXT, task_id TEXT, task_log TEXT, file_name TEXT,
			upload_path TEXT, download_path TEXT, image_paths TEXT, compute_resource TEXT,
			server_file_path TEXT, tool_name TEXT, status TEXT, log_status TEXT, mode TEXT,
			reaction_type TEXT, collect_type TEXT, created_at DATETIME, updated_at DATETIME, delete_at DATETIME
		)`,
	} {
		if err := gdb.Exec(stmt).Error; err != nil {
			t.Fatalf("create table (%s): %v", stmt, err)
		}
	}
	if err := gdb.AutoMigrate(&model.ReliabilityLedgerRecord{}); err != nil {
		t.Fatalf("automigrate reliability_ledger_records: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO users (email, code, chat_limit) VALUES
		('admin@example.com', 'admin', 100),
		('super@example.com', 'super_admin', 100),
		('alice@example.com', 'user', 0),
		('bob@example.com', 'user', 10)`).Error; err != nil {
		t.Fatalf("seed users: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO tool_names (id, tool_name) VALUES (1, 'ChatAgent'), (2, 'DataAgent')`).Error; err != nil {
		t.Fatalf("seed tool_names: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO user_tool_names (code, tool_id) VALUES ('user', '1'), ('user', '2'), ('admin', '1'), ('admin', '2')`).Error; err != nil {
		t.Fatalf("seed user_tool_names: %v", err)
	}
	db.Set("phytomni-server", gdb)
	return gdb
}

type reliabilityLedgerEnvelope struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Records []model.ReliabilityLedgerRecord `json:"records"`
		Summary struct {
			TotalInitiated  int64  `json:"total_initiated"`
			Accepted        int64  `json:"accepted"`
			EntryRejected   int64  `json:"entry_rejected"`
			UnmatchedBotRun int64  `json:"unmatched_bot_run"`
			CutoffTS        string `json:"cutoff_ts"`
		} `json:"summary"`
	} `json:"data"`
}

func invokeReliabilityLedgerHandler(t *testing.T, username string, rawQuery string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	target := "/api/v1/admin/executions/reliability-ledger"
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	i18n.Localize()(c)
	if username != "" {
		c.Set("username", username)
	}
	NewHandler().ReliabilityLedger(c)
	return w
}

func TestReliabilityLedgerHandler_AuthAndFilters(t *testing.T) {
	gdb := setupReliabilityLedgerHTTPDB(t)
	now := time.Now().UTC()
	ts1 := now.Add(-20 * time.Minute).Format(time.RFC3339)
	ts2 := now.Add(-10 * time.Minute).Format(time.RFC3339)
	ts3 := now.Add(-5 * time.Minute).Format(time.RFC3339)

	seedRows := []model.ReliabilityLedgerRecord{
		{
			SubmissionID:      "sub-v1-1",
			WebRequestID:      "req-v1-1",
			BotRunID:          "bot-run-1",
			ExecutionID:       "exec-v1-1",
			Pipeline:          api_service.ReliabilityPipelineV1,
			Mode:              "instant",
			RequestedTool:     "ChatAgent",
			SelectedTool:      "ChatAgent",
			AttemptIndex:      1,
			Accepted:          true,
			RejectedAtEntry:   false,
			ComputeOutcome:    api_service.ReliabilityComputeSucceeded,
			DeliveryOutcome:   api_service.ReliabilityDeliveryReady,
			HumanIntervention: api_service.ReliabilityInterventionNone,
			CutoffTS:          ts1,
			CreatedAt:         ts1,
			UpdatedAt:         ts1,
		},
		{
			SubmissionID:      "sub-v2-1",
			WebRequestID:      "req-v2-1",
			BotRunID:          "",
			ExecutionID:       "exec-v2-1",
			Pipeline:          api_service.ReliabilityPipelineV2,
			Mode:              "expert",
			RequestedTool:     "InSilicoResearchAgent",
			AttemptIndex:      1,
			Accepted:          true,
			RejectedAtEntry:   false,
			ComputeOutcome:    api_service.ReliabilityComputeUnmatched,
			DeliveryOutcome:   api_service.ReliabilityDeliveryPending,
			HumanIntervention: api_service.ReliabilityInterventionNone,
			CutoffTS:          ts2,
			CreatedAt:         ts2,
			UpdatedAt:         ts2,
		},
		{
			SubmissionID:      "sub-entry-v2-1",
			WebRequestID:      "req-v2-reject-1",
			ExecutionID:       "exec-v2-reject-1",
			Pipeline:          api_service.ReliabilityPipelineV2,
			Mode:              "instant",
			RequestedTool:     "ChatAgent",
			AttemptIndex:      0,
			Accepted:          false,
			RejectedAtEntry:   true,
			EntryRejectReason: "rate_limited",
			ComputeOutcome:    api_service.ReliabilityComputeEntryRejected,
			DeliveryOutcome:   api_service.ReliabilityDeliveryNotApplicable,
			HumanIntervention: api_service.ReliabilityInterventionNone,
			ErrorCode:         "rate_limited",
			CutoffTS:          ts3,
			CreatedAt:         ts3,
			UpdatedAt:         ts3,
		},
	}
	for _, row := range seedRows {
		if err := gdb.Create(&row).Error; err != nil {
			t.Fatalf("seed ledger row %s: %v", row.SubmissionID, err)
		}
	}

	// Unauthenticated -> 401
	for _, uname := range []string{"", "   "} {
		w := invokeReliabilityLedgerHandler(t, uname, "")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated (%q) status = %d, want 401 (body=%s)", uname, w.Code, w.Body.String())
		}
	}

	// Non-admin -> 403
	if w := invokeReliabilityLedgerHandler(t, "alice@example.com", ""); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403 (body=%s)", w.Code, w.Body.String())
	}

	// Invalid filters -> 400
	invalidQueries := []struct {
		name  string
		query string
	}{
		{name: "invalid since", query: "since=not-a-timestamp"},
		{name: "invalid until", query: "until=2026-99-99"},
		{name: "since after until", query: "since=2026-12-10&until=2026-12-01"},
		{name: "invalid pipeline", query: "pipeline=v3"},
		{name: "zero limit", query: "limit=0"},
		{name: "negative limit", query: "limit=-2"},
		{name: "non-numeric limit", query: "limit=abc"},
	}
	for _, tc := range invalidQueries {
		t.Run("bad_filter_"+tc.name, func(t *testing.T) {
			w := invokeReliabilityLedgerHandler(t, "admin@example.com", tc.query)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("query %q status = %d, want 400 (body=%s)", tc.query, w.Code, w.Body.String())
			}
		})
	}

	// Valid admin request -> 200 + Cache-Control: no-store + summary invariant
	for _, adminUser := range []string{"admin@example.com", "super@example.com"} {
		w := invokeReliabilityLedgerHandler(t, adminUser, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200 (body=%s)", adminUser, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", got)
		}
		var env reliabilityLedgerEnvelope
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if env.Code != http.StatusOK {
			t.Fatalf("envelope code = %d, want 200", env.Code)
		}
		if env.Data.Summary.TotalInitiated != env.Data.Summary.Accepted+env.Data.Summary.EntryRejected {
			t.Fatalf("summary invariant broken: %+v", env.Data.Summary)
		}
		if env.Data.Summary.TotalInitiated != 3 || env.Data.Summary.Accepted != 2 || env.Data.Summary.EntryRejected != 1 || env.Data.Summary.UnmatchedBotRun != 1 {
			t.Fatalf("unexpected summary: %+v", env.Data.Summary)
		}
		if env.Data.Summary.CutoffTS == "" || len(env.Data.Records) != 3 {
			t.Fatalf("unexpected records/cutoff: len=%d summary=%+v", len(env.Data.Records), env.Data.Summary)
		}
		raw := w.Body.String()
		for _, forbidden := range []string{"alice@example.com", "bob@example.com", "admin@example.com", "super@example.com"} {
			if strings.Contains(raw, forbidden) {
				t.Fatalf("response leaked email %q: %s", forbidden, raw)
			}
		}
	}

	// Pipeline & limit & time window filters
	wV1 := invokeReliabilityLedgerHandler(t, "admin@example.com", "pipeline=v1")
	if wV1.Code != http.StatusOK {
		t.Fatalf("pipeline=v1 status = %d", wV1.Code)
	}
	var envV1 reliabilityLedgerEnvelope
	if err := json.Unmarshal(wV1.Body.Bytes(), &envV1); err != nil {
		t.Fatal(err)
	}
	if len(envV1.Data.Records) != 1 || envV1.Data.Records[0].Pipeline != api_service.ReliabilityPipelineV1 || envV1.Data.Summary.TotalInitiated != 1 {
		t.Fatalf("pipeline=v1 unexpected payload: %+v", envV1.Data)
	}

	wV2Limit := invokeReliabilityLedgerHandler(t, "admin@example.com", "pipeline=v2&limit=1")
	if wV2Limit.Code != http.StatusOK {
		t.Fatalf("pipeline=v2&limit=1 status = %d", wV2Limit.Code)
	}
	var envV2 reliabilityLedgerEnvelope
	if err := json.Unmarshal(wV2Limit.Body.Bytes(), &envV2); err != nil {
		t.Fatal(err)
	}
	if len(envV2.Data.Records) != 1 || envV2.Data.Summary.Accepted != 1 || envV2.Data.Summary.EntryRejected != 1 || envV2.Data.Summary.TotalInitiated != 2 {
		t.Fatalf("pipeline=v2&limit=1 unexpected payload: %+v", envV2.Data)
	}
}

func newMultipartQueryContext(
	t *testing.T,
	method string,
	target string,
	fields map[string]string,
	headers map[string]string,
	params gin.Params,
) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write multipart field %s: %v", k, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, &body)
	c.Request.Header.Set("Content-Type", mw.FormDataContentType())
	for k, v := range headers {
		c.Request.Header.Set(k, v)
	}
	c.Params = params
	i18n.Localize()(c)
	return c, w
}

func TestQueryHandler_PreServiceEntryRejectionsPersistLedgerRows(t *testing.T) {
	gdb := setupReliabilityLedgerHTTPDB(t)
	prevBotConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{
		ProxyEnabled:  true,
		MaxQueryChars: 32,
	}
	t.Cleanup(func() { rxBot.BotConfig = prevBotConfig })

	prevEnforce := viper.GetBool("chatlimit.enforce")
	t.Cleanup(func() { viper.Set("chatlimit.enforce", prevEnforce) })

	tests := []struct {
		name           string
		enforceQuota   bool
		username       string
		agentProduct   string
		fields         map[string]string
		headers        map[string]string
		wantStatus     int
		wantReason     string
		wantWebReqID   string
		wantPipeline   string
		sentinelPrompt string
	}{
		{
			name:           "CheckChatAllowed quota_exhausted",
			enforceQuota:   true,
			username:       "alice@example.com",
			fields:         map[string]string{"query": "SENTINEL_QUOTA_PROMPT_111"},
			headers:        map[string]string{"X-Request-Id": "req-handler-quota-1", "X-Phyto-Client-Turn-Id": "turn-quota-1"},
			wantStatus:     http.StatusForbidden,
			wantReason:     "quota_exhausted",
			wantWebReqID:   "req-handler-quota-1",
			wantPipeline:   api_service.ReliabilityPipelineV2,
			sentinelPrompt: "SENTINEL_QUOTA_PROMPT_111",
		},
		{
			name:         "ValidateCurrentQuery empty query",
			enforceQuota: false,
			username:     "bob@example.com",
			fields:       map[string]string{"query": "   "},
			headers:      map[string]string{"X-Request-Id": "req-handler-empty-2"},
			wantStatus:   http.StatusBadRequest,
			wantReason:   "invalid_input",
			wantWebReqID: "req-handler-empty-2",
			wantPipeline: api_service.ReliabilityPipelineV1,
		},
		{
			name:           "ValidateCurrentQuery oversized query",
			enforceQuota:   false,
			username:       "bob@example.com",
			fields:         map[string]string{"query": "SENTINEL_OVERSIZED_" + strings.Repeat("Z", 30)},
			headers:        map[string]string{"X-Request-Id": "req-handler-oversized-3"},
			wantStatus:     http.StatusRequestEntityTooLarge,
			wantReason:     "body_too_large",
			wantWebReqID:   "req-handler-oversized-3",
			wantPipeline:   api_service.ReliabilityPipelineV1,
			sentinelPrompt: "SENTINEL_OVERSIZED_",
		},
		{
			name:           "invalid attachments JSON",
			enforceQuota:   false,
			username:       "bob@example.com",
			fields:         map[string]string{"query": "SENTINEL_BAD_ATTACH_444", "attachments": "{bad-json"},
			headers:        map[string]string{"X-Request-Id": "req-handler-attach-4"},
			wantStatus:     http.StatusBadRequest,
			wantReason:     "invalid_attachments",
			wantWebReqID:   "req-handler-attach-4",
			wantPipeline:   api_service.ReliabilityPipelineV1,
			sentinelPrompt: "SENTINEL_BAD_ATTACH_444",
		},
		{
			name:           "forbidden attachment field obs_path",
			enforceQuota:   false,
			username:       "bob@example.com",
			fields:         map[string]string{"query": "SENTINEL_FORBIDDEN_OBS_555", "obs_path": "obs://bucket/secret.fa"},
			headers:        map[string]string{"X-Request-Id": "req-handler-obs-5"},
			wantStatus:     http.StatusBadRequest,
			wantReason:     "invalid_attachments",
			wantWebReqID:   "req-handler-obs-5",
			wantPipeline:   api_service.ReliabilityPipelineV1,
			sentinelPrompt: "SENTINEL_FORBIDDEN_OBS_555",
		},
		{
			name:           "invalid client turn id header",
			enforceQuota:   false,
			username:       "bob@example.com",
			fields:         map[string]string{"query": "SENTINEL_BAD_TURN_666"},
			headers:        map[string]string{"X-Request-Id": "req-handler-turn-6", "X-Phyto-Client-Turn-Id": "invalid turn id"},
			wantStatus:     http.StatusBadRequest,
			wantReason:     "invalid_client_turn_id",
			wantWebReqID:   "req-handler-turn-6",
			wantPipeline:   api_service.ReliabilityPipelineV1,
			sentinelPrompt: "SENTINEL_BAD_TURN_666",
		},
		{
			name:           "invalid chat routing",
			enforceQuota:   false,
			username:       "bob@example.com",
			fields:         map[string]string{"query": "SENTINEL_BAD_ROUTE_777", "mode": "expert", "tool": "NonExistentAgent"},
			headers:        map[string]string{"X-Request-Id": "req-handler-route-7"},
			wantStatus:     http.StatusBadRequest,
			wantReason:     "invalid_routing",
			wantWebReqID:   "req-handler-route-7",
			wantPipeline:   api_service.ReliabilityPipelineV1,
			sentinelPrompt: "SENTINEL_BAD_ROUTE_777",
		},
		{
			name:           "unknown agent product",
			enforceQuota:   false,
			username:       "bob@example.com",
			agentProduct:   "UnknownProductAgent",
			fields:         map[string]string{"query": "SENTINEL_BAD_PRODUCT_888"},
			headers:        map[string]string{"X-Request-Id": "req-handler-prod-8"},
			wantStatus:     http.StatusBadRequest,
			wantReason:     "unknown_agent_product",
			wantWebReqID:   "req-handler-prod-8",
			wantPipeline:   api_service.ReliabilityPipelineV1,
			sentinelPrompt: "SENTINEL_BAD_PRODUCT_888",
		},
	}

	var sentinels []string
	for _, tc := range tests {
		if tc.sentinelPrompt != "" {
			sentinels = append(sentinels, tc.sentinelPrompt)
		}
		t.Run(tc.name, func(t *testing.T) {
			viper.Set("chatlimit.enforce", tc.enforceQuota)

			var beforeCount int64
			if err := gdb.Model(&model.ReliabilityLedgerRecord{}).Count(&beforeCount).Error; err != nil {
				t.Fatal(err)
			}

			var c *gin.Context
			var w *httptest.ResponseRecorder
			if tc.agentProduct != "" {
				c, w = newMultipartQueryContext(
					t,
					http.MethodPost,
					"/api/v1/agent-products/"+tc.agentProduct+"/runs",
					tc.fields,
					tc.headers,
					gin.Params{{Key: "tool", Value: tc.agentProduct}},
				)
			} else {
				c, w = newMultipartQueryContext(
					t,
					http.MethodPost,
					"/api/v1/conversations/0/messages",
					tc.fields,
					tc.headers,
					gin.Params{{Key: "id", Value: "0"}},
				)
			}
			c.Set("username", tc.username)

			ph := NewHandler()
			if tc.agentProduct != "" {
				ph.AgentProductRun(c)
			} else {
				ph.Query(c)
			}

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", w.Code, tc.wantStatus, w.Body.String())
			}

			var afterCount int64
			if err := gdb.Model(&model.ReliabilityLedgerRecord{}).Count(&afterCount).Error; err != nil {
				t.Fatal(err)
			}
			if afterCount != beforeCount+1 {
				t.Fatalf("ledger row count = %d, want %d", afterCount, beforeCount+1)
			}

			var rec model.ReliabilityLedgerRecord
			if err := gdb.Order("id DESC").Take(&rec).Error; err != nil {
				t.Fatalf("load persisted ledger row: %v", err)
			}
			if rec.Accepted || !rec.RejectedAtEntry {
				t.Fatalf("expected accepted=false, rejected_at_entry=true; got %+v", rec)
			}
			if rec.EntryRejectReason != tc.wantReason || rec.ErrorCode != tc.wantReason {
				t.Fatalf("reason/error_code = (%q, %q), want %q", rec.EntryRejectReason, rec.ErrorCode, tc.wantReason)
			}
			if rec.WebRequestID != tc.wantWebReqID {
				t.Fatalf("web_request_id = %q, want %q", rec.WebRequestID, tc.wantWebReqID)
			}
			if rec.Pipeline != tc.wantPipeline {
				t.Fatalf("pipeline = %q, want %q", rec.Pipeline, tc.wantPipeline)
			}
			if rec.ComputeOutcome != api_service.ReliabilityComputeEntryRejected ||
				rec.DeliveryOutcome != api_service.ReliabilityDeliveryNotApplicable ||
				rec.HumanIntervention != api_service.ReliabilityInterventionNone {
				t.Fatalf("unexpected outcomes: %+v", rec)
			}
			rowJSON, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			if tc.sentinelPrompt != "" && strings.Contains(string(rowJSON), tc.sentinelPrompt) {
				t.Fatalf("ledger row leaked raw query sentinel %q: %s", tc.sentinelPrompt, string(rowJSON))
			}
			if strings.Contains(string(rowJSON), tc.username) {
				t.Fatalf("ledger row leaked username %q: %s", tc.username, string(rowJSON))
			}
		})
	}

	// Verify admin HTTP endpoint surfaces all entry rejections with summary invariant and zero raw query text.
	w := invokeReliabilityLedgerHandler(t, "admin@example.com", "")
	if w.Code != http.StatusOK {
		t.Fatalf("ReliabilityLedger status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var env reliabilityLedgerEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if env.Data.Summary.TotalInitiated != env.Data.Summary.Accepted+env.Data.Summary.EntryRejected {
		t.Fatalf("summary invariant failed: %+v", env.Data.Summary)
	}
	if env.Data.Summary.EntryRejected != int64(len(tests)) || env.Data.Summary.Accepted != 0 {
		t.Fatalf("summary = %+v, want entry_rejected=%d accepted=0", env.Data.Summary, len(tests))
	}
	rawExport := w.Body.String()
	for _, s := range sentinels {
		if strings.Contains(rawExport, s) {
			t.Fatalf("HTTP export leaked raw prompt %q: %s", s, rawExport)
		}
	}
	for _, email := range []string{"alice@example.com", "bob@example.com", "admin@example.com"} {
		if strings.Contains(rawExport, email) {
			t.Fatalf("HTTP export leaked user email %q: %s", email, rawExport)
		}
	}
}
