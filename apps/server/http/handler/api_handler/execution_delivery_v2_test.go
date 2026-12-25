package api_handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/i18n"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func TestQueryHandler_DeliveryControlsValidationAndGovernanceErrors(t *testing.T) {
	cases := []struct {
		name           string
		rawControls    string
		wantStatus     int
		wantErrorCode  string
		forbidSubstr   string
		expectAdmitted bool
	}{
		{
			name:           "valid recompute + reference_ids + confirmation_id admitted",
			rawControls:    `{"recompute":true,"reference_ids":["file-1"],"confirmation_id":"conf-1"}`,
			wantStatus:     http.StatusAccepted,
			expectAdmitted: true,
		},
		{
			name:          "stop_pending_late_delivery rejected on admission with 422 unsupported_delivery_control",
			rawControls:   `{"stop_pending_late_delivery":true}`,
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "unsupported_delivery_control",
		},
		{
			name:          "forbidden private key rejected with 422 forbidden_private_field without leakage",
			rawControls:   `{"owner_secret":"top-secret-val","recompute":true}`,
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "forbidden_private_field",
			forbidSubstr:  "owner_secret",
		},
		{
			name:          "unknown field rejected with 422 without non-allowlisted error_code",
			rawControls:   `{"unknown_flag":true}`,
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gdb := setupRemoteProductHandlerDB(t)
			if err := gdb.Exec("INSERT INTO users (email, code) VALUES ('alice', 'admin')").Error; err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			}))
			t.Cleanup(srv.Close)

			oldCfg := rxBot.BotConfig
			rxBot.BotConfig = &rxBot.Config{BaseURL: srv.URL, ProxyEnabled: true, TimeoutSeconds: 5}
			rxBot.SetConversationContextV1Advertised(false)
			t.Cleanup(func() {
				rxBot.BotConfig = oldCfg
				rxBot.SetConversationContextV1Advertised(false)
			})
			oldQuota := viper.Get("chatlimit.enforce")
			viper.Set("chatlimit.enforce", false)
			t.Cleanup(func() { viper.Set("chatlimit.enforce", oldQuota) })

			ctx, recorder := newChatQueryHandlerRequest(t, map[string]string{
				"query":             "Analyze dataset",
				"mode":              "instant",
				"delivery_controls": tc.rawControls,
			})
			ctx.Set("username", "alice")
			NewHandler().Query(ctx)

			if recorder.Code != tc.wantStatus {
				t.Fatalf("status=%d, want %d; body=%s", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
			if tc.expectAdmitted {
				var outbox model.QuestionAgentExecutionOutbox
				if err := gdb.Take(&outbox).Error; err != nil {
					t.Fatalf("expected admitted outbox row: %v", err)
				}
				if !strings.Contains(outbox.CommandJSON, `"delivery_controls"`) || !strings.Contains(outbox.CommandJSON, `"confirmation_id":"conf-1"`) {
					t.Fatalf("outbox command missing persisted delivery_controls: %s", outbox.CommandJSON)
				}
				return
			}
			if recorder.Header().Get("X-Phyto-Dispatch-State") != "not-started" {
				t.Fatalf("missing X-Phyto-Dispatch-State=not-started header")
			}
			var raw map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if raw["pre_dispatch"] != true {
				t.Fatalf("pre_dispatch=%#v, want true", raw["pre_dispatch"])
			}
			gotCode, hasCode := raw["error_code"]
			if tc.wantErrorCode == "" {
				if hasCode {
					t.Fatalf("unexpected error_code=%#v", gotCode)
				}
			} else if !hasCode || gotCode != tc.wantErrorCode {
				t.Fatalf("error_code=(%v,%#v), want (true,%q)", hasCode, gotCode, tc.wantErrorCode)
			}
			if tc.forbidSubstr != "" && strings.Contains(recorder.Body.String(), tc.forbidSubstr) {
				t.Fatalf("body leaked %q: %s", tc.forbidSubstr, recorder.Body.String())
			}
		})
	}
}

func TestExecutionStopLateDeliveryAndFourSurfaceOwnerIsolation(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "handler-test-token")
	gdb := setupRemoteProductHandlerDB(t)
	now := time.Now().UTC()
	runID := "run-4surf-1"
	dlgID := "dlg-4surf-1"
	terminal := "succeeded"
	projectionJSON := `{"schema_version":2,"execution_id":"exec-4surf-1","run_id":"run-4surf-1","status":"succeeded","latest_seq":1,"output_revision":1,"output_offset":4,"operation_revision":1,"tracking_health":"healthy","active_span_ids":[],"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[]}`
	if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
		UserName: "alice", ExecutionID: "exec-4surf-1",
		RequestFingerprint: "fp-4surf", FingerprintVersion: 2,
		DialogueID: &dlgID, BotRunID: &runID, Status: "succeeded",
		TerminalStatus: &terminal, ProjectionJSON: projectionJSON,
		TrackingHealth: "healthy", CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO question_agent_logs
		(id, dialogue_id, f_id, user_name, status, bot_projection_json, bot_report_revision)
		VALUES (777, 'dlg-4surf-1', 0, 'alice', 'SUCCEEDED', '{"artifacts":{"directories":["obs://bucket/alice/run-4surf-1"],"paths":["obs://bucket/alice/run-4surf-1/report.pdf"]},"report_revision":1}', 1)`).Error; err != nil {
		t.Fatal(err)
	}

	var observedStopOwner string
	botServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/executions/exec-4surf-1/delivery/stop-late-delivery":
			observedStopOwner = r.Header.Get("X-Phyto-Owner")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-4surf-1","run_id":"run-4surf-1","pending_late_delivery_stopped":true,"stop_pending_late_delivery_at":"2026-12-25T12:15:00Z","idempotent_replay":false}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/executions/exec-4surf-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(projectionJSON))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v2/executions/exec-4surf-1/events"):
			if strings.HasSuffix(r.URL.Path, "/stream") {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(": heartbeat\n\n"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-4surf-1","items":[],"next_after_seq":1,"has_more":false,"gaps":[]}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/targets/artifact/art-1/content"):
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("owner-file-bytes"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(botServer.Close)
	oldCfg := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{BaseURL: botServer.URL, ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = oldCfg })

	// 1. Stop-late-delivery: owner succeeds; owner header derived from JWT, not body.
	gin.SetMode(gin.TestMode)
	ownerW := httptest.NewRecorder()
	ownerCtx, _ := gin.CreateTestContext(ownerW)
	ownerCtx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/executions/exec-4surf-1/delivery/stop-late-delivery", bytes.NewBufferString(`{"stop_pending_late_delivery":true,"reason":"owner stop"}`))
	ownerCtx.Params = gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}}
	ownerCtx.Set("username", "alice")
	i18n.Localize()(ownerCtx)
	NewHandler().ExecutionStopLateDelivery(ownerCtx)
	if ownerW.Code != http.StatusOK || observedStopOwner != "alice" {
		t.Fatalf("owner stop status=%d owner=%q body=%s", ownerW.Code, observedStopOwner, ownerW.Body.String())
	}

	// 2. Stop-late-delivery: outsider receives 404; forbidden private field receives 422 forbidden_private_field.
	outsiderW := httptest.NewRecorder()
	outsiderCtx, _ := gin.CreateTestContext(outsiderW)
	outsiderCtx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/executions/exec-4surf-1/delivery/stop-late-delivery", bytes.NewBufferString(`{"stop_pending_late_delivery":true}`))
	outsiderCtx.Params = gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}}
	outsiderCtx.Set("username", "mallory")
	i18n.Localize()(outsiderCtx)
	NewHandler().ExecutionStopLateDelivery(outsiderCtx)
	if outsiderW.Code != http.StatusNotFound {
		t.Fatalf("outsider stop status=%d, want 404; body=%s", outsiderW.Code, outsiderW.Body.String())
	}

	spoofW := httptest.NewRecorder()
	spoofCtx, _ := gin.CreateTestContext(spoofW)
	spoofCtx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/executions/exec-4surf-1/delivery/stop-late-delivery", bytes.NewBufferString(`{"x_phyto_owner":"alice"}`))
	spoofCtx.Params = gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}}
	spoofCtx.Set("username", "mallory")
	i18n.Localize()(spoofCtx)
	NewHandler().ExecutionStopLateDelivery(spoofCtx)
	if spoofW.Code != http.StatusUnprocessableEntity || !strings.Contains(spoofW.Body.String(), `"forbidden_private_field"`) {
		t.Fatalf("spoofed forbidden field status=%d body=%s", spoofW.Code, spoofW.Body.String())
	}

	// 3. Four-surface outsider isolation: polling, stream, reconnect, download -> all 404 for outsider.
	surfaceCalls := []struct {
		name    string
		path    string
		params  gin.Params
		handler func(*Handler, *gin.Context)
	}{
		{
			name:    "polling snapshot",
			path:    "/api/v1/executions/exec-4surf-1",
			params:  gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}},
			handler: (*Handler).ExecutionSnapshot,
		},
		{
			name:    "stream events",
			path:    "/api/v1/executions/exec-4surf-1/events/stream",
			params:  gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}},
			handler: (*Handler).ExecutionEventStream,
		},
		{
			name:    "reconnect event projection",
			path:    "/api/v1/executions/exec-4surf-1/event-projection",
			params:  gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}},
			handler: (*Handler).ExecutionEventProjection,
		},
		{
			name:    "download target content",
			path:    "/api/v1/executions/exec-4surf-1/targets/artifact/art-1/content",
			params:  gin.Params{{Key: "execution_id", Value: "exec-4surf-1"}, {Key: "kind", Value: "artifact"}, {Key: "target_id", Value: "art-1"}},
			handler: (*Handler).ExecutionTargetContent,
		},
		{
			name:    "download conversation artifact",
			path:    "/api/v1/conversations/dlg-4surf-1/messages/777/artifacts/art-1/download-url",
			params:  gin.Params{{Key: "id", Value: "dlg-4surf-1"}, {Key: "message_id", Value: "777"}, {Key: "artifact_id", Value: "art-1"}},
			handler: (*Handler).ConversationArtifactDownloadURL,
		},
	}
	for _, sc := range surfaceCalls {
		t.Run("outsider_"+sc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, sc.path, nil)
			c.Params = sc.params
			c.Set("username", "mallory")
			i18n.Localize()(c)
			sc.handler(NewHandler(), c)
			if w.Code != http.StatusNotFound {
				t.Fatalf("outsider %s status=%d, want 404; body=%s", sc.name, w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "owner-file-bytes") || strings.Contains(w.Body.String(), "candidates") {
				t.Fatalf("outsider %s leaked payload: %s", sc.name, w.Body.String())
			}
		})
	}
}
