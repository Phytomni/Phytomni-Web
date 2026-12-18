package router

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	rxCache "phytomni-server/cache"
	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/middleware"
	"phytomni-server/model"
	"phytomni-server/service/api_service"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"gorm.io/gorm"
)

func buildReliabilityLedgerRouterEnv(t *testing.T, rlEnabled bool, rlLimit int64) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)

	prevSecret := viper.GetString("jwt.secret_key")
	viper.Set("jwt.secret_key", "reliability-ledger-router-secret")
	t.Cleanup(func() { viper.Set("jwt.secret_key", prevSecret) })

	viper.Set("redis.default", "web")
	viper.Set("redis.clients", map[string]interface{}{
		"web": map[string]interface{}{
			"type":  "single-node",
			"addrs": []string{mr.Addr()},
			"db":    0,
		},
	})
	t.Cleanup(func() {
		viper.Set("redis.clients", nil)
		viper.Set("redis.default", "")
	})
	if err := rxCache.InitFromViper(); err != nil {
		t.Fatalf("cache init: %v", err)
	}

	viper.Set("ratelimit.enabled", rlEnabled)
	viper.Set("ratelimit.query.limit", rlLimit)
	viper.Set("ratelimit.query.window", time.Minute)
	t.Cleanup(func() {
		viper.Set("ratelimit.enabled", false)
		viper.Set("ratelimit.query.limit", 0)
		viper.Set("ratelimit.query.window", 0)
	})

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
			code TEXT DEFAULT 'user',
			chat_limit INTEGER DEFAULT 0,
			first_login_status TEXT DEFAULT '1',
			password_change_at DATETIME,
			delete_at DATETIME NULL
		)`,
		`CREATE TABLE user_operation_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER,
			user_email TEXT,
			method TEXT,
			path TEXT,
			query_params TEXT,
			body_params TEXT,
			client_ip TEXT,
			user_agent TEXT,
			status_code INTEGER,
			latency INTEGER,
			error_message TEXT,
			created_at DATETIME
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
	if err := gdb.Exec(`INSERT INTO users (id, email, code, chat_limit, first_login_status) VALUES
		(1, 'admin@example.com', 'admin', 100, '1'),
		(2, 'alice@example.com', 'user', 100, '1'),
		(3, 'quota@example.com', 'user', 0, '1')`).Error; err != nil {
		t.Fatalf("seed users: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO tool_names (id, tool_name) VALUES (1, 'ChatAgent'), (2, 'DigitalDesignAgent')`).Error; err != nil {
		t.Fatalf("seed tool_names: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO user_tool_names (code, tool_id) VALUES ('user', '1'), ('user', '2'), ('admin', '1'), ('admin', '2')`).Error; err != nil {
		t.Fatalf("seed user_tool_names: %v", err)
	}

	db.Set("phytomni-server", gdb)

	engine := gin.New()
	Api(engine.Group("/"))
	return engine, gdb
}

func routerMultipartQuery(
	t *testing.T,
	engine *gin.Engine,
	path string,
	token string,
	fields map[string]string,
	headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

type routerLedgerEnvelope struct {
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

func TestReliabilityLedgerRouter_AdminEndpointAuthFiltersAndNoRawPrompt(t *testing.T) {
	engine, gdb := buildReliabilityLedgerRouterEnv(t, false, 0)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := gdb.Create(&model.ReliabilityLedgerRecord{
		SubmissionID:      "sub-router-1",
		WebRequestID:      "req-router-1",
		BotRunID:          "run-router-1",
		ExecutionID:       "exec-router-1",
		Pipeline:          api_service.ReliabilityPipelineV2,
		Mode:              "instant",
		RequestedTool:     "ChatAgent",
		SelectedTool:      "ChatAgent",
		AttemptIndex:      1,
		Accepted:          true,
		RejectedAtEntry:   false,
		ComputeOutcome:    api_service.ReliabilityComputeSucceeded,
		DeliveryOutcome:   api_service.ReliabilityDeliveryReady,
		HumanIntervention: api_service.ReliabilityInterventionNone,
		CutoffTS:          now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}).Error; err != nil {
		t.Fatalf("seed ledger record: %v", err)
	}

	const ledgerPath = "/api/v1/admin/executions/reliability-ledger"

	// 1. Unauthenticated -> 401
	unauthReq := httptest.NewRequest(http.MethodGet, ledgerPath, nil)
	unauthRes := httptest.NewRecorder()
	engine.ServeHTTP(unauthRes, unauthReq)
	if unauthRes.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401 (body=%s)", unauthRes.Code, unauthRes.Body.String())
	}

	aliceTok, err := middleware.GenerateToken("alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := middleware.GenerateToken("admin@example.com")
	if err != nil {
		t.Fatal(err)
	}

	// 2. Non-admin -> 403
	nonAdminReq := httptest.NewRequest(http.MethodGet, ledgerPath, nil)
	nonAdminReq.Header.Set("Authorization", "Bearer "+aliceTok)
	nonAdminRes := httptest.NewRecorder()
	engine.ServeHTTP(nonAdminRes, nonAdminReq)
	if nonAdminRes.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403 (body=%s)", nonAdminRes.Code, nonAdminRes.Body.String())
	}
	waitForOperationLogCount(t, gdb, ledgerPath, 1)

	// 3. Invalid filter parameters -> 400
	expectedLogCount := int64(1)
	for _, rawQuery := range []string{
		"since=invalid-date",
		"until=invalid-date",
		"since=2026-12-10&until=2026-12-01",
		"pipeline=v9",
		"limit=0",
		"limit=notanint",
	} {
		req := httptest.NewRequest(http.MethodGet, ledgerPath+"?"+rawQuery, nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		expectedLogCount++
		if res.Code != http.StatusBadRequest {
			t.Fatalf("query %q status = %d, want 400 (body=%s)", rawQuery, res.Code, res.Body.String())
		}
	}
	waitForOperationLogCount(t, gdb, ledgerPath, expectedLogCount)

	// 4. Valid admin -> 200 + Cache-Control: no-store + summary invariant
	okReq := httptest.NewRequest(http.MethodGet, ledgerPath, nil)
	okReq.Header.Set("Authorization", "Bearer "+adminTok)
	okRes := httptest.NewRecorder()
	engine.ServeHTTP(okRes, okReq)
	expectedLogCount++
	waitForOperationLogCount(t, gdb, ledgerPath, expectedLogCount)

	if okRes.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200 (body=%s)", okRes.Code, okRes.Body.String())
	}
	if got := okRes.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var env routerLedgerEnvelope
	if err := json.Unmarshal(okRes.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if env.Code != http.StatusOK || env.Data.Summary.TotalInitiated != env.Data.Summary.Accepted+env.Data.Summary.EntryRejected {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	if env.Data.Summary.TotalInitiated != 1 || env.Data.Summary.Accepted != 1 || len(env.Data.Records) != 1 {
		t.Fatalf("unexpected counts/records: %+v", env.Data)
	}
	if strings.Contains(okRes.Body.String(), "alice@example.com") || strings.Contains(okRes.Body.String(), "admin@example.com") {
		t.Fatalf("admin response leaked email: %s", okRes.Body.String())
	}
}

func TestReliabilityLedgerRouter_RateLimit429PersistsLedgerRows(t *testing.T) {
	prevBot := rxBot.BotConfig
	rxBot.BotConfig = nil
	t.Cleanup(func() { rxBot.BotConfig = prevBot })

	engine, gdb := buildReliabilityLedgerRouterEnv(t, true, 1)

	aliceTok, err := middleware.GenerateToken("alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	quotaTok, err := middleware.GenerateToken("quota@example.com")
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := middleware.GenerateToken("admin@example.com")
	if err != nil {
		t.Fatal(err)
	}

	const chatPath = "/api/v1/conversations/0/messages"
	const productPath = "/api/v1/agent-products/DigitalDesignAgent/runs"
	const chatPrompt = "SECRET_RATE_LIMIT_CHAT_PROMPT_9001"
	const productPrompt = "SECRET_RATE_LIMIT_PRODUCT_PROMPT_9002"

	// Chat route: 1st request allowed by limiter; 2nd request 429'd by middleware.
	w1 := routerMultipartQuery(t, engine, chatPath, aliceTok,
		map[string]string{"query": "warmup query"},
		map[string]string{"X-Request-Id": "req-rl-warmup-1"},
	)
	if w1.Code == http.StatusTooManyRequests {
		t.Fatalf("1st chat request must not be rate limited")
	}
	w2 := routerMultipartQuery(t, engine, chatPath, aliceTok,
		map[string]string{"query": chatPrompt},
		map[string]string{
			"X-Request-Id":           "req-rl-chat-429",
			"X-Phyto-Client-Turn-Id": "turn-rl-chat-v2",
		},
	)
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("2nd chat request status = %d, want 429 (body=%s)", w2.Code, w2.Body.String())
	}
	if w2.Header().Get("Retry-After") == "" {
		t.Fatal("429 response missing Retry-After header")
	}
	waitForOperationLogCount(t, gdb, chatPath, 2)

	var chatRLRow model.ReliabilityLedgerRecord
	if err := gdb.Where("web_request_id = ?", "req-rl-chat-429").Take(&chatRLRow).Error; err != nil {
		t.Fatalf("query chat 429 ledger row: %v", err)
	}
	if chatRLRow.Accepted || !chatRLRow.RejectedAtEntry {
		t.Fatalf("chat 429 row expected accepted=false, rejected_at_entry=true; got %+v", chatRLRow)
	}
	if chatRLRow.EntryRejectReason != "rate_limited" || chatRLRow.ErrorCode != "rate_limited" {
		t.Fatalf("chat 429 row reason/error_code = (%q, %q), want rate_limited", chatRLRow.EntryRejectReason, chatRLRow.ErrorCode)
	}
	if chatRLRow.Pipeline != api_service.ReliabilityPipelineV2 || chatRLRow.ExecutionID != "turn-rl-chat-v2" {
		t.Fatalf("chat 429 row pipeline/exec = (%q, %q), want (v2, turn-rl-chat-v2)", chatRLRow.Pipeline, chatRLRow.ExecutionID)
	}

	// Dedicated agent-product route (separate user bucket, no X-Request-Id so EnsureWebRequestID generates one).
	p1 := routerMultipartQuery(t, engine, productPath, quotaTok,
		map[string]string{"query": "warmup product"},
		nil,
	)
	if p1.Code == http.StatusTooManyRequests {
		t.Fatalf("1st product request must not be rate limited")
	}
	p2 := routerMultipartQuery(t, engine, productPath, quotaTok,
		map[string]string{"query": productPrompt},
		map[string]string{"X-Phyto-Client-Turn-Id": "turn-rl-prod-v2"},
	)
	if p2.Code != http.StatusTooManyRequests {
		t.Fatalf("2nd product request status = %d, want 429 (body=%s)", p2.Code, p2.Body.String())
	}
	waitForOperationLogCount(t, gdb, productPath, 2)

	var prodRLRow model.ReliabilityLedgerRecord
	if err := gdb.Where("execution_id = ? AND entry_reject_reason = ?", "turn-rl-prod-v2", "rate_limited").Take(&prodRLRow).Error; err != nil {
		t.Fatalf("query product 429 ledger row: %v", err)
	}
	if prodRLRow.Accepted || !prodRLRow.RejectedAtEntry {
		t.Fatalf("product 429 row expected accepted=false, rejected_at_entry=true; got %+v", prodRLRow)
	}
	if prodRLRow.WebRequestID == "" {
		t.Fatal("product 429 row must populate web_request_id")
	}
	if prodRLRow.RequestedTool != "DigitalDesignAgent" || prodRLRow.Mode != "instant" {
		t.Fatalf("product 429 row tool/mode = (%q, %q), want (DigitalDesignAgent, instant)", prodRLRow.RequestedTool, prodRLRow.Mode)
	}

	// Verify admin ledger export surfaces the 429 rejections without raw prompt text.
	const ledgerPath = "/api/v1/admin/executions/reliability-ledger"
	adminReq := httptest.NewRequest(http.MethodGet, ledgerPath, nil)
	adminReq.Header.Set("Authorization", "Bearer "+adminTok)
	adminRes := httptest.NewRecorder()
	engine.ServeHTTP(adminRes, adminReq)
	waitForOperationLogCount(t, gdb, ledgerPath, 1)

	if adminRes.Code != http.StatusOK {
		t.Fatalf("admin export status = %d, want 200", adminRes.Code)
	}
	if got := adminRes.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var env routerLedgerEnvelope
	if err := json.Unmarshal(adminRes.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Summary.TotalInitiated != env.Data.Summary.Accepted+env.Data.Summary.EntryRejected {
		t.Fatalf("summary invariant failed: %+v", env.Data.Summary)
	}
	if env.Data.Summary.EntryRejected < 2 {
		t.Fatalf("expected at least 2 entry_rejected rows, got %+v", env.Data.Summary)
	}
	rawBody := adminRes.Body.String()
	for _, leak := range []string{chatPrompt, productPrompt, "alice@example.com", "quota@example.com", "admin@example.com"} {
		if strings.Contains(rawBody, leak) {
			t.Fatalf("admin export leaked %q: %s", leak, rawBody)
		}
	}
}

func TestReliabilityLedgerRouter_PreServiceEntryRejectionsEndToEnd(t *testing.T) {
	prevBot := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true, MaxQueryChars: 64}
	t.Cleanup(func() { rxBot.BotConfig = prevBot })

	prevEnforce := viper.GetBool("chatlimit.enforce")
	viper.Set("chatlimit.enforce", true)
	t.Cleanup(func() { viper.Set("chatlimit.enforce", prevEnforce) })

	engine, gdb := buildReliabilityLedgerRouterEnv(t, false, 0)

	aliceTok, err := middleware.GenerateToken("alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	quotaTok, err := middleware.GenerateToken("quota@example.com")
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := middleware.GenerateToken("admin@example.com")
	if err != nil {
		t.Fatal(err)
	}

	const chatPath = "/api/v1/conversations/0/messages"
	const quotaSecret = "SECRET_ROUTER_QUOTA_PROMPT"
	const attachSecret = "SECRET_ROUTER_ATTACH_PROMPT"

	// 1. CheckChatAllowed rejection -> 403
	rQuota := routerMultipartQuery(t, engine, chatPath, quotaTok,
		map[string]string{"query": quotaSecret},
		map[string]string{"X-Request-Id": "req-e2e-quota"},
	)
	if rQuota.Code != http.StatusForbidden {
		t.Fatalf("quota status = %d, want 403 (body=%s)", rQuota.Code, rQuota.Body.String())
	}

	// 2. ValidateCurrentQuery empty query -> 400
	rEmpty := routerMultipartQuery(t, engine, chatPath, aliceTok,
		map[string]string{"query": "   "},
		map[string]string{"X-Request-Id": "req-e2e-empty"},
	)
	if rEmpty.Code != http.StatusBadRequest {
		t.Fatalf("empty query status = %d, want 400 (body=%s)", rEmpty.Code, rEmpty.Body.String())
	}

	// 3. Invalid attachments payload -> 400
	rAttach := routerMultipartQuery(t, engine, chatPath, aliceTok,
		map[string]string{"query": attachSecret, "attachments": "not-json"},
		map[string]string{"X-Request-Id": "req-e2e-attach"},
	)
	if rAttach.Code != http.StatusBadRequest {
		t.Fatalf("invalid attachments status = %d, want 400 (body=%s)", rAttach.Code, rAttach.Body.String())
	}
	waitForOperationLogCount(t, gdb, chatPath, 3)

	expectedByReqID := map[string]string{
		"req-e2e-quota":  "quota_exhausted",
		"req-e2e-empty":  "invalid_input",
		"req-e2e-attach": "invalid_attachments",
	}
	for reqID, wantReason := range expectedByReqID {
		var row model.ReliabilityLedgerRecord
		if err := gdb.Where("web_request_id = ?", reqID).Take(&row).Error; err != nil {
			t.Fatalf("load row for %s: %v", reqID, err)
		}
		if row.Accepted || !row.RejectedAtEntry || row.EntryRejectReason != wantReason {
			t.Fatalf("row for %s = %+v, want accepted=false rejected_at_entry=true reason=%q", reqID, row, wantReason)
		}
	}

	const ledgerPath = "/api/v1/admin/executions/reliability-ledger"
	adminReq := httptest.NewRequest(http.MethodGet, ledgerPath, nil)
	adminReq.Header.Set("Authorization", "Bearer "+adminTok)
	adminRes := httptest.NewRecorder()
	engine.ServeHTTP(adminRes, adminReq)
	waitForOperationLogCount(t, gdb, ledgerPath, 1)

	if adminRes.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200 (body=%s)", adminRes.Code, adminRes.Body.String())
	}
	if got := adminRes.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var env routerLedgerEnvelope
	if err := json.Unmarshal(adminRes.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Summary.TotalInitiated != 3 || env.Data.Summary.Accepted != 0 || env.Data.Summary.EntryRejected != 3 {
		t.Fatalf("summary = %+v, want total=3 accepted=0 entry_rejected=3", env.Data.Summary)
	}
	raw := adminRes.Body.String()
	for _, leak := range []string{quotaSecret, attachSecret, "alice@example.com", "quota@example.com", "admin@example.com"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("ledger export leaked %q: %s", leak, raw)
		}
	}
}
