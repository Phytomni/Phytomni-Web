package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"phytomni-server/utils"

	"github.com/spf13/viper"
)

func TestAuthCapabilities_IsPublicAndReflectsFlag(t *testing.T) {
	for _, tc := range []struct {
		name    string
		set     bool
		enabled bool
	}{
		{name: "registration not configured"},
		{name: "registration enabled", set: true, enabled: true},
		{name: "registration disabled", set: true, enabled: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := *viper.GetViper()
			viper.Reset()
			t.Cleanup(func() { *viper.GetViper() = previous })
			if tc.set {
				viper.Set(utils.RegistrationEnabledKey, tc.enabled)
			}

			engine, db := buildFloorApiEnv(t)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/capabilities", nil)
			res := httptest.NewRecorder()
			engine.ServeHTTP(res, req)

			if res.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d (body=%s)", res.Code, http.StatusOK, res.Body.String())
			}

			var envelope struct {
				Code int `json:"code"`
				Data struct {
					RegistrationEnabled bool `json:"registration_enabled"`
				} `json:"data"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode envelope: %v", err)
			}
			if envelope.Code != http.StatusOK {
				t.Fatalf("envelope code = %d, want %d", envelope.Code, http.StatusOK)
			}
			if envelope.Data.RegistrationEnabled != tc.enabled {
				t.Fatalf("registration_enabled = %v, want %v", envelope.Data.RegistrationEnabled, tc.enabled)
			}

			var raw struct {
				Data map[string]json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &raw); err != nil {
				t.Fatalf("decode payload keys: %v", err)
			}
			if len(raw.Data) != 1 || raw.Data["registration_enabled"] == nil {
				t.Fatalf("capability payload = %s, want only registration_enabled", res.Body.String())
			}
			if !tc.enabled {
				if got := registerPost(engine, "192.0.2.1:1234").Code; got != http.StatusForbidden {
					t.Fatalf("public registration status = %d, want 403", got)
				}
				var count int64
				if err := db.Table("users").Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("closed registration: users = %d, err = %v", count, err)
				}
			}
		})
	}
}
