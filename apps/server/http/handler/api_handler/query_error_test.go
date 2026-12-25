package api_handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"phytomni-server/common/citation"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/service/api_service"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"gorm.io/gorm"
)

func TestCitationProjectionQueryHandlerAdmitsBeforeBotProjection(t *testing.T) {
	gdb := setupRemoteProductHandlerDB(t)
	if err := gdb.Exec("INSERT INTO users (email, code) VALUES ('alice', 'admin')").Error; err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"run-citation","run_id":"run-citation","object":"agent.run","agent":"knowledge","status":"succeeded","result":{"formatted":{"answer":"body","references":{"bad":"private-source"}}}}`))
	}))
	t.Cleanup(server.Close)
	old := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{BaseURL: server.URL, ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = old })
	quota := viper.Get("chatlimit.enforce")
	viper.Set("chatlimit.enforce", false)
	t.Cleanup(func() { viper.Set("chatlimit.enforce", quota) })
	ctx, recorder := newChatQueryHandlerRequest(t, map[string]string{"query": "q", "mode": "expert", "tool": "KnowledgeAgent"})
	ctx.Set("username", "alice")
	NewHandler().Query(ctx)
	if recorder.Code != http.StatusAccepted || strings.Contains(recorder.Body.String(), "private-source") {
		t.Fatalf("HTTP %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data api_service.QueryData `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode admission response: %v", err)
	}
	if response.Data.Status != "ADMITTED" || response.Data.ExecutionID == "" {
		t.Fatalf("admission response=%+v, want durable admitted execution", response.Data)
	}
	var count int64
	if err := gdb.Table("question_agent_logs").Where("status = ?", "SUCCEEDED").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("corrupt successful answer saved")
	}
}

// TestQueryErrorStatus pins the /query error contract: a disabled gateway is a
// 503, an unknown tool is a 400, a client-correctable Bot 4xx surfaces its
// message as a 400, Bot gateway failures retain a safe upstream status, and
// Web-internal/auth-misconfiguration errors stay opaque 500s.
func TestQueryErrorStatus(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "invalid references -> opaque 502",
			err:        fmt.Errorf("projection: %w", citation.ErrInvalidReferences),
			wantStatus: http.StatusBadGateway,
			wantMsg:    "upstream service failed",
		},
		{
			name:       "disabled gateway -> 503",
			err:        api_service.ErrGatewayDisabled,
			wantStatus: http.StatusServiceUnavailable,
			wantMsg:    "service temporarily unavailable",
		},
		{
			name:       "conversation ledger ownership miss -> uniform 404",
			err:        fmt.Errorf("resolve conversation: %w", api_service.ErrConversationLedgerNotFound),
			wantStatus: http.StatusNotFound,
			wantMsg:    "conversation not found",
		},
		{
			name:       "raw owner lookup miss -> uniform 404",
			err:        fmt.Errorf("resolve parent: %w", gorm.ErrRecordNotFound),
			wantStatus: http.StatusNotFound,
			wantMsg:    "conversation not found",
		},
		{
			name:       "unknown tool (wrapped) -> 400",
			err:        fmt.Errorf("%w %q", api_service.ErrUnknownTool, "BogusAgent"),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "unknown tool type",
		},
		{
			name:       "invalid chat routing -> 400",
			err:        api_service.ErrInvalidChatRouting,
			wantStatus: http.StatusBadRequest,
			wantMsg:    "invalid chat routing",
		},
		{
			name:       "agent tool forbidden -> 404",
			err:        api_service.ErrAgentToolForbidden,
			wantStatus: http.StatusNotFound,
			wantMsg:    "agent tool not found",
		},
		{
			name:       "no executable agent tools -> 404",
			err:        api_service.ErrNoExecutableAgentTools,
			wantStatus: http.StatusNotFound,
			wantMsg:    "no executable agent tools",
		},
		{
			name:       "granted agent tools unavailable -> 503",
			err:        api_service.ErrAgentToolsUnavailable,
			wantStatus: http.StatusServiceUnavailable,
			wantMsg:    "agent tools temporarily unavailable",
		},
		{
			name:       "expert route contract -> 502",
			err:        fmt.Errorf("expert route: %w", api_service.ErrExpertRouteContract),
			wantStatus: http.StatusBadGateway,
			wantMsg:    "upstream routing contract failed",
		},
		{
			name:       "surfaceable bot 4xx -> 400 with bot message",
			err:        &rxBot.APIError{Status: 400, Message: "cannot parse gene"},
			wantStatus: http.StatusBadRequest,
			wantMsg:    "cannot parse gene",
		},
		{
			name:       "bot 406 unsupported_delivery_contract -> preserved 406",
			err:        &rxBot.APIError{Status: http.StatusNotAcceptable, Code: "unsupported_delivery_contract", Message: "Unsupported delivery contract version."},
			wantStatus: http.StatusNotAcceptable,
			wantMsg:    "Unsupported delivery contract version.",
		},
		{
			name:       "bot 406 with unsafe detail -> sanitized 406 fallback",
			err:        &rxBot.APIError{Status: http.StatusNotAcceptable, Code: "unsupported_delivery_contract", Message: "failed at /private/staging_path/file"},
			wantStatus: http.StatusNotAcceptable,
			wantMsg:    "unsupported delivery contract",
		},
		{
			name:       "bot 406 with stack trace -> sanitized 406 fallback",
			err:        &rxBot.APIError{Status: http.StatusNotAcceptable, Code: "unsupported_delivery_contract", Message: "Traceback (most recent call last): internal failure"},
			wantStatus: http.StatusNotAcceptable,
			wantMsg:    "unsupported delivery contract",
		},
		{
			name:       "bot 422 delivery_control_conflict -> preserved 422",
			err:        &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "delivery_control_conflict", Message: "Conflicting delivery control for recompute."},
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "Conflicting delivery control for recompute.",
		},
		{
			name:       "bot 422 delivery_control_clarification_required -> preserved 422",
			err:        &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "delivery_control_clarification_required", Message: "Delivery control reference requires clarification."},
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "Delivery control reference requires clarification.",
		},
		{
			name:       "bot 422 unsupported_delivery_control -> preserved 422",
			err:        &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "unsupported_delivery_control", Message: "Delivery control recompute is not supported on this submission path."},
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "Delivery control recompute is not supported on this submission path.",
		},
		{
			name:       "bot 422 forbidden_private_field -> preserved 422 with redacted message",
			err:        &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "forbidden_private_field", Message: "forbidden_private_field at owner_secret"},
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "invalid delivery controls",
		},
		{
			name:       "auth misconfig 401 is NOT surfaced -> 500",
			err:        &rxBot.APIError{Status: 401, Message: "unauthorized"},
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "request failed",
		},
		{
			name:       "bot 500 -> opaque 502",
			err:        &rxBot.APIError{Status: 500, Message: "database detail"},
			wantStatus: http.StatusBadGateway,
			wantMsg:    "upstream service failed",
		},
		{
			name:       "bot 502 -> opaque 502",
			err:        &rxBot.APIError{Status: 502, Message: "upstream down"},
			wantStatus: http.StatusBadGateway,
			wantMsg:    "upstream service failed",
		},
		{
			name:       "bot 503 -> opaque 502",
			err:        &rxBot.APIError{Status: 503, Message: "provider unavailable"},
			wantStatus: http.StatusBadGateway,
			wantMsg:    "upstream service failed",
		},
		{
			name:       "bot 504 -> safe 504",
			err:        fmt.Errorf("route: %w", &rxBot.APIError{Status: 504, Message: "provider detail"}),
			wantStatus: http.StatusGatewayTimeout,
			wantMsg:    "request timed out, please narrow your query or try again later",
		},
		{
			name:       "ambiguous client turn remains pending -> 409",
			err:        fmt.Errorf("retry: %w", api_service.ErrClientTurnSubmissionPending),
			wantStatus: http.StatusConflict,
			wantMsg:    "client turn submission is pending",
		},
		{
			name:       "plain error -> opaque 500",
			err:        errors.New("context deadline exceeded"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "request failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStatus, gotMsg := queryErrorStatus(tc.err)
			if gotStatus != tc.wantStatus {
				t.Errorf("status = %d, want %d", gotStatus, tc.wantStatus)
			}
			if gotMsg != tc.wantMsg {
				t.Errorf("msg = %q, want %q", gotMsg, tc.wantMsg)
			}
		})
	}
}

func TestWriteQueryError_DeliveryGovernanceErrorCode(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name          string
		err           error
		wantStatus    int
		wantMsg       string
		wantErrorCode string
	}{
		{
			name:          "406 unsupported_delivery_contract passes through canonical code",
			err:           &rxBot.APIError{Status: http.StatusNotAcceptable, Code: " UNSUPPORTED_DELIVERY_CONTRACT ", Message: "Unsupported delivery contract version."},
			wantStatus:    http.StatusNotAcceptable,
			wantMsg:       "Unsupported delivery contract version.",
			wantErrorCode: "unsupported_delivery_contract",
		},
		{
			name:          "422 delivery_control_conflict passes through",
			err:           &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "delivery_control_conflict", Message: "Conflicting delivery control."},
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "Conflicting delivery control.",
			wantErrorCode: "delivery_control_conflict",
		},
		{
			name:          "422 delivery_control_clarification_required passes through",
			err:           &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "delivery_control_clarification_required", Message: "Clarification required."},
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "Clarification required.",
			wantErrorCode: "delivery_control_clarification_required",
		},
		{
			name:          "422 unsupported_delivery_control passes through with sanitized fallback on stack trace",
			err:           &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "unsupported_delivery_control", Message: "goroutine 1 [running]: panic: leaked"},
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "unsupported delivery control",
			wantErrorCode: "unsupported_delivery_control",
		},
		{
			name:          "422 forbidden_private_field passes through code while redacting message",
			err:           fmt.Errorf("wrapped: %w", &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "forbidden_private_field", Message: "owner_secret=topsecret"}),
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "invalid delivery controls",
			wantErrorCode: "forbidden_private_field",
		},
		{
			name:          "422 non-allowlisted bot code omits error_code",
			err:           &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "research_dataset_not_found", Message: "Dataset not found."},
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "Dataset not found.",
			wantErrorCode: "",
		},
		{
			name:          "422 invalid_delivery_controls is not in public allowlist and omits error_code",
			err:           &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_delivery_controls", Message: "Invalid controls."},
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "Invalid controls.",
			wantErrorCode: "",
		},
		{
			name:          "406 mismatched governance code omits error_code",
			err:           &rxBot.APIError{Status: http.StatusNotAcceptable, Code: "delivery_control_conflict", Message: "Unsupported contract."},
			wantStatus:    http.StatusNotAcceptable,
			wantMsg:       "Unsupported contract.",
			wantErrorCode: "",
		},
		{
			name:          "422 mismatched contract code omits error_code",
			err:           &rxBot.APIError{Status: http.StatusUnprocessableEntity, Code: "unsupported_delivery_contract", Message: "Unprocessable."},
			wantStatus:    http.StatusUnprocessableEntity,
			wantMsg:       "Unprocessable.",
			wantErrorCode: "",
		},
		{
			name:          "400 bot error never emits governance error_code",
			err:           &rxBot.APIError{Status: http.StatusBadRequest, Code: "forbidden_private_field", Message: "Bad input."},
			wantStatus:    http.StatusBadRequest,
			wantMsg:       "Bad input.",
			wantErrorCode: "",
		},
		{
			name:          "500 bot error maps to opaque 502 and omits error_code",
			err:           &rxBot.APIError{Status: http.StatusInternalServerError, Code: "unsupported_delivery_contract", Message: "db stack"},
			wantStatus:    http.StatusBadGateway,
			wantMsg:       "upstream service failed",
			wantErrorCode: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Set("x-request-id", "web-gov-req-1")

			status, msg := queryErrorStatus(tc.err)
			writeQueryError(c, status, msg, queryGovernanceErrorCode(status, tc.err))

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			var raw map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
				t.Fatalf("decode body %s: %v", w.Body.String(), err)
			}
			if gotMsg, _ := raw["message"].(string); gotMsg != tc.wantMsg {
				t.Errorf("message = %q, want %q", gotMsg, tc.wantMsg)
			}
			if gotReqID, _ := raw["request_id"].(string); gotReqID != "web-gov-req-1" {
				t.Errorf("request_id = %q, want web-gov-req-1", gotReqID)
			}
			gotCode, hasCode := raw["error_code"]
			if tc.wantErrorCode == "" {
				if hasCode {
					t.Errorf("unexpected error_code = %#v, want omitted", gotCode)
				}
			} else {
				if !hasCode || gotCode != tc.wantErrorCode {
					t.Errorf("error_code = (%v, %#v), want (true, %q)", hasCode, gotCode, tc.wantErrorCode)
				}
			}
			if tc.wantStatus >= 400 && tc.wantStatus < 500 {
				if w.Header().Get("X-Phyto-Dispatch-State") != "not-started" {
					t.Errorf("X-Phyto-Dispatch-State = %q, want not-started", w.Header().Get("X-Phyto-Dispatch-State"))
				}
				if w.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("Cache-Control = %q, want no-store", w.Header().Get("Cache-Control"))
				}
				if raw["pre_dispatch"] != true {
					t.Errorf("pre_dispatch = %#v, want true", raw["pre_dispatch"])
				}
			}
			if strings.Contains(w.Body.String(), "owner_secret") || strings.Contains(w.Body.String(), "topsecret") || strings.Contains(w.Body.String(), "goroutine") {
				t.Errorf("response body leaked sensitive/internal detail: %s", w.Body.String())
			}
		})
	}

	t.Run("direct writeQueryError rejects non-allowlisted error_code", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		writeQueryError(c, http.StatusUnprocessableEntity, "request cannot be processed", "internal_secret_code")
		var raw map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if _, exists := raw["error_code"]; exists {
			t.Fatalf("non-allowlisted error_code leaked into JSON: %s", w.Body.String())
		}
	})
}

func TestQueryHandler_Bot406And422GovernanceErrors(t *testing.T) {
	cases := []struct {
		name          string
		botStatus     int
		botCode       string
		botMessage    string
		wantStatus    int
		wantErrorCode string
		wantMsg       string
		forbidSubstr  string
	}{
		{
			name:          "406 unsupported_delivery_contract",
			botStatus:     http.StatusNotAcceptable,
			botCode:       "unsupported_delivery_contract",
			botMessage:    "Unsupported delivery contract version.",
			wantStatus:    http.StatusNotAcceptable,
			wantErrorCode: "unsupported_delivery_contract",
			wantMsg:       "Unsupported delivery contract version.",
		},
		{
			name:          "422 delivery_control_conflict",
			botStatus:     http.StatusUnprocessableEntity,
			botCode:       "delivery_control_conflict",
			botMessage:    "Conflicting delivery control for recompute.",
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "delivery_control_conflict",
			wantMsg:       "Conflicting delivery control for recompute.",
		},
		{
			name:          "422 delivery_control_clarification_required",
			botStatus:     http.StatusUnprocessableEntity,
			botCode:       "delivery_control_clarification_required",
			botMessage:    "Delivery control reference requires clarification.",
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "delivery_control_clarification_required",
			wantMsg:       "Delivery control reference requires clarification.",
		},
		{
			name:          "422 unsupported_delivery_control",
			botStatus:     http.StatusUnprocessableEntity,
			botCode:       "unsupported_delivery_control",
			botMessage:    "Delivery control is not supported on this path.",
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "unsupported_delivery_control",
			wantMsg:       "Delivery control is not supported on this path.",
		},
		{
			name:          "422 forbidden_private_field redacts private detail",
			botStatus:     http.StatusUnprocessableEntity,
			botCode:       "forbidden_private_field",
			botMessage:    "forbidden field owner_secret value=super-secret-token",
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "forbidden_private_field",
			wantMsg:       "invalid delivery controls",
			forbidSubstr:  "owner_secret",
		},
		{
			name:          "422 non-allowlisted code is omitted",
			botStatus:     http.StatusUnprocessableEntity,
			botCode:       "internal_planner_bug",
			botMessage:    "Traceback (most recent call last): /srv/bot/internal.py",
			wantStatus:    http.StatusUnprocessableEntity,
			wantErrorCode: "",
			wantMsg:       "request cannot be processed",
			forbidSubstr:  "Traceback",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gdb := setupRemoteProductHandlerDB(t)
			if err := gdb.Exec("INSERT INTO users (email, code) VALUES ('alice', 'admin')").Error; err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.botStatus)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{
						"code":    tc.botCode,
						"message": tc.botMessage,
					},
				})
			}))
			t.Cleanup(server.Close)

			oldCfg := rxBot.BotConfig
			rxBot.BotConfig = &rxBot.Config{BaseURL: server.URL, ProxyEnabled: true, TimeoutSeconds: 5}
			rxBot.SetConversationContextV1Advertised(false)
			t.Cleanup(func() {
				rxBot.BotConfig = oldCfg
				rxBot.SetConversationContextV1Advertised(false)
			})
			oldQuota := viper.Get("chatlimit.enforce")
			viper.Set("chatlimit.enforce", false)
			t.Cleanup(func() { viper.Set("chatlimit.enforce", oldQuota) })

			ctx, recorder := newChatQueryHandlerRequest(t, map[string]string{
				"query": "hello",
				"mode":  "instant",
			})
			ctx.Request.Header.Set("Accept", "text/event-stream")
			ctx.Set("username", "alice")
			ctx.Set("x-request-id", "web-e2e-gov-1")

			NewHandler().Query(ctx)

			if recorder.Code != tc.wantStatus {
				t.Fatalf("HTTP %d, want %d; body=%s", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
			if recorder.Header().Get("X-Phyto-Dispatch-State") != "not-started" {
				t.Fatalf("X-Phyto-Dispatch-State = %q, want not-started", recorder.Header().Get("X-Phyto-Dispatch-State"))
			}
			var raw map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
				t.Fatalf("decode body %s: %v", recorder.Body.String(), err)
			}
			if raw["pre_dispatch"] != true {
				t.Errorf("pre_dispatch = %#v, want true", raw["pre_dispatch"])
			}
			if raw["message"] != tc.wantMsg {
				t.Errorf("message = %#v, want %q", raw["message"], tc.wantMsg)
			}
			gotCode, hasCode := raw["error_code"]
			if tc.wantErrorCode == "" {
				if hasCode {
					t.Errorf("error_code = %#v, want omitted", gotCode)
				}
			} else if !hasCode || gotCode != tc.wantErrorCode {
				t.Errorf("error_code = (%v, %#v), want (true, %q)", hasCode, gotCode, tc.wantErrorCode)
			}
			if tc.forbidSubstr != "" && strings.Contains(recorder.Body.String(), tc.forbidSubstr) {
				t.Errorf("body leaked %q: %s", tc.forbidSubstr, recorder.Body.String())
			}
		})
	}
}
