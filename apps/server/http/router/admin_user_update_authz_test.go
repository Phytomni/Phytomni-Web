package router

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"phytomni-server/middleware"
	"phytomni-server/model"
	"phytomni-server/utils"
)

const updatedPassword = "Changed12!"

var updateTargets = map[string]string{
	"super_admin": "1", "super_admin_2": "2", "admin": "3", "admin_2": "4",
	"vip_user": "5", "user": "6", "guest": "7", "unknown": "8",
}

func buildUserUpdateEnv(t *testing.T) *gin.Engine {
	t.Helper()
	engine, gdb := buildUserProvisioningApiEnv(t)
	hash, err := utils.HashPassword("Original12!")
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range updateTargets {
		code := strings.TrimSuffix(name, "_2")
		if err := gdb.Exec("INSERT INTO users (id, email, password, code, first_login_status, chat_limit) VALUES (?, ?, ?, ?, '1', 5)",
			id, name+"@example.test", hash, code).Error; err != nil {
			t.Fatal(err)
		}
	}
	return engine
}

func sendUserUpdate(t *testing.T, engine *gin.Engine, operator, targetID string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	token, err := middleware.GenerateToken(operator + "@example.test")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPut, "/api/v1/users/"+targetID+"/permissions", strings.NewReader(form.Encode()))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	// A missing operator is rejected by the first-login gate before audit logging.
	if operator != "missing" {
		waitForOperationLogCount(t, model.Default(), request.URL.Path, 1)
	}
	return response
}

func putUserUpdate(t *testing.T, engine *gin.Engine, operator, targetID string, form url.Values, want int) {
	t.Helper()
	var before []model.User
	if want != http.StatusOK {
		if err := model.Default().Order("id").Find(&before).Error; err != nil {
			t.Fatal(err)
		}
	}
	response := sendUserUpdate(t, engine, operator, targetID, form)
	if response.Code != want {
		t.Errorf("status = %d, want %d", response.Code, want)
	}
	if want == http.StatusOK {
		return
	}
	var after []model.User
	if err := model.Default().Order("id").Find(&after).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Error("rejected update changed account data")
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	message, _ := body["message"].(string)
	if len(body) != 2 || body["code"] != float64(want) || message == "" {
		t.Errorf("expected only top-level code %d and a non-empty message", want)
	}
	if strings.Contains(message, "injected database failure") {
		t.Error("database details exposed to client")
	}
}

func loadUser(t *testing.T, id string) model.User {
	t.Helper()
	var user model.User
	if err := model.Default().Where("id = ?", id).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	return user
}

func TestUserUpdateAuthorization(t *testing.T) {
	for _, tc := range []struct {
		operator, target string
		allowed          bool
	}{
		{"guest", "super_admin", false},
		{"guest", "user", false},
		{"guest", "guest", false},
		{"user", "guest", false},
		{"vip_user", "user", false},
		{"missing", "guest", false},
		{"unknown", "user", false},
		{"admin", "super_admin", false},
		{"admin", "admin_2", false},
		{"admin", "admin", false},
		{"admin", "unknown", false},
		{"admin", "vip_user", true},
		{"admin", "user", true},
		{"admin", "guest", true},
		{"super_admin", "super_admin_2", false},
		{"super_admin", "super_admin", false},
		{"super_admin", "unknown", false},
		{"super_admin", "admin", true},
		{"super_admin", "vip_user", true},
		{"super_admin", "user", true},
		{"super_admin", "guest", true},
	} {
		for kind, form := range map[string]url.Values{
			"password": {"password": {updatedPassword}},
			"role":     {"code": {"user"}, "phone": {"123"}},
		} {
			t.Run(tc.operator+" updates "+tc.target+" "+kind, func(t *testing.T) {
				engine := buildUserUpdateEnv(t)
				id := updateTargets[tc.target]
				if !tc.allowed {
					putUserUpdate(t, engine, tc.operator, id, form, http.StatusForbidden)
					return
				}
				putUserUpdate(t, engine, tc.operator, id, form, http.StatusOK)
				after := loadUser(t, id)
				if kind == "password" {
					if ok, _, err := utils.VerifyPassword(after.Password, updatedPassword); err != nil || !ok {
						t.Errorf("new password was not stored (ok=%v err=%v)", ok, err)
					}
				} else if after.Code != "user" || after.Phone != "123" {
					t.Errorf("role update not stored: code=%s phone=%s", after.Code, after.Phone)
				}
			})
		}
	}
}

func TestUserUpdateRejections(t *testing.T) {
	for _, tc := range []struct {
		name, operator, id string
		form               url.Values
		want               int
	}{
		{"invalid id", "admin", "abc", url.Values{"password": {updatedPassword}}, http.StatusBadRequest},
		{"missing target", "admin", "999", url.Values{"password": {updatedPassword}}, http.StatusNotFound},
		{"missing target hidden", "guest", "999", url.Values{"code": {"user"}}, http.StatusForbidden},
		{"check before form validation", "guest", "6", url.Values{"code": {"guest"}, "chat_limit": {""}, "password": {"short"}}, http.StatusForbidden},
		{"operator from token", "guest", "6", url.Values{"username": {"admin@example.test"}, "user_id": {"3"}, "code": {"guest"}}, http.StatusForbidden},
		{"protected target", "admin", "1", url.Values{"code": {"guest"}}, http.StatusForbidden},
		{"restricted grant", "admin", "7", url.Values{"code": {"admin"}}, http.StatusForbidden},
		{"protected grant", "super_admin", "7", url.Values{"code": {"super_admin"}}, http.StatusForbidden},
		{"invalid limit with password", "admin", "7", url.Values{"code": {"guest"}, "chat_limit": {""}, "password": {updatedPassword}}, http.StatusBadRequest},
		{"invalid password length", "admin", "7", url.Values{"password": {"short"}}, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			putUserUpdate(t, buildUserUpdateEnv(t), tc.operator, tc.id, tc.form, tc.want)
		})
	}
}

func TestUserUpdateMissingOperatorHandlingIsRouteSpecific(t *testing.T) {
	engine := buildUserUpdateEnv(t)
	token, err := middleware.GenerateToken("missing@example.test")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Errorf("unrelated endpoint status = %d, want 500", response.Code)
	}
}

func TestUserUpdateLookupFailure(t *testing.T) {
	for name, failAt := range map[string]int{"operator": 1, "target": 2} {
		t.Run(name, func(t *testing.T) {
			engine := buildUserUpdateEnv(t)
			lookups := 0
			err := model.Default().Callback().Query().Before("gorm:query").Register("test:role_lookup", func(tx *gorm.DB) {
				if len(tx.Statement.Selects) > 0 && tx.Statement.Selects[0] == "code" {
					lookups++
					if lookups == failAt {
						tx.AddError(errors.New("injected database failure"))
					}
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			putUserUpdate(t, engine, "admin", updateTargets["guest"], url.Values{"password": {updatedPassword}}, http.StatusInternalServerError)
		})
	}
}

func TestUserUpdateRechecksRolesAtWrite(t *testing.T) {
	for _, tc := range []struct {
		name, account, newRole string
	}{
		{"operator changed", "admin", "user"},
		{"target changed", "guest", "admin"},
	} {
		for kind, form := range map[string]url.Values{
			"password": {"password": {updatedPassword}},
			"profile":  {"code": {"user"}, "phone": {"123"}},
		} {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				engine := buildUserUpdateEnv(t)
				id := updateTargets["guest"]
				want := loadUser(t, id)
				if tc.account == "guest" {
					want.Code = tc.newRole
				}

				// Commit the competing change immediately after the preflight target read.
				changed := false
				err := model.Default().Callback().Query().After("gorm:query").Register("test:change_role", func(tx *gorm.DB) {
					target, ok := tx.Statement.Dest.(*model.User)
					if changed || !ok || target.Code != "guest" {
						return
					}
					changed = true
					if err := tx.Session(&gorm.Session{NewDB: true}).Exec("UPDATE users SET code = ? WHERE id = ?", tc.newRole, updateTargets[tc.account]).Error; err != nil {
						t.Fatal(err)
					}
				})
				if err != nil {
					t.Fatal(err)
				}
				response := sendUserUpdate(t, engine, "admin", id, form)
				if !changed || response.Code != http.StatusForbidden {
					t.Errorf("role change applied = %v, status = %d, want 403", changed, response.Code)
				}
				if !reflect.DeepEqual(want, loadUser(t, id)) {
					t.Error("account changed beyond the competing role update")
				}
			})
		}
	}
}

func TestUserUpdatePasswordWriteFailure(t *testing.T) {
	engine := buildUserUpdateEnv(t)
	if err := model.Default().Exec(`CREATE TRIGGER reject_reset BEFORE UPDATE OF password ON users
		BEGIN SELECT RAISE(ABORT, 'injected database failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	putUserUpdate(t, engine, "admin", updateTargets["guest"], url.Values{"password": {updatedPassword}}, http.StatusInternalServerError)
}

func TestUserUpdateChatLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		form       url.Values
		wantStatus int
		wantLimit  int
	}{
		{"absent keeps the stored value", url.Values{"code": {"guest"}}, http.StatusOK, 5},
		{"zero is stored", url.Values{"code": {"guest"}, "chat_limit": {"0"}}, http.StatusOK, 0},
		{"positive is stored", url.Values{"code": {"guest"}, "chat_limit": {"9"}}, http.StatusOK, 9},
		{"negative is rejected", url.Values{"code": {"guest"}, "chat_limit": {"-1"}}, http.StatusBadRequest, 5},
		{"text is rejected", url.Values{"code": {"guest"}, "chat_limit": {"abc"}}, http.StatusBadRequest, 5},
		{"empty is rejected", url.Values{"code": {"guest"}, "chat_limit": {""}}, http.StatusBadRequest, 5},
		{"overflow is rejected", url.Values{"code": {"guest"}, "chat_limit": {"2147483648"}}, http.StatusBadRequest, 5},
		{"ignored for other roles", url.Values{"code": {"user"}, "chat_limit": {"9"}}, http.StatusOK, 5},
		{"invalid ignored for other roles", url.Values{"code": {"user"}, "chat_limit": {"abc"}}, http.StatusOK, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := buildUserUpdateEnv(t)
			putUserUpdate(t, engine, "admin", updateTargets["guest"], tc.form, tc.wantStatus)
			if got := loadUser(t, updateTargets["guest"]).ChatLimit; got != tc.wantLimit {
				t.Fatalf("chat_limit = %d, want %d", got, tc.wantLimit)
			}
		})
	}
}
