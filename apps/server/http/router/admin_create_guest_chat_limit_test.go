package router

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"phytomni-server/middleware"
	"phytomni-server/model"
)

// postAdminCreate sends POST /api/v1/users as an administrator with the given
// extra form fields and returns the response.
func postAdminCreate(t *testing.T, fields url.Values) *httptest.ResponseRecorder {
	t.Helper()
	engine, gdb := buildUserProvisioningApiEnv(t)
	if err := gdb.Exec("INSERT INTO users (id, email, code, first_login_status) VALUES (1, 'admin@example.test', 'admin', '1')").Error; err != nil {
		t.Fatal(err)
	}
	viper.Set("guest_default_chat_limit", 5)
	t.Cleanup(func() { viper.Set("guest_default_chat_limit", nil) })

	token, err := middleware.GenerateToken("admin@example.test")
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{
		"email":    {"created@example.test"},
		"password": {"StrongPass1!"},
	}
	for key, values := range fields {
		form[key] = values
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(form.Encode()))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func createdUser(t *testing.T) (model.User, bool) {
	t.Helper()
	var user model.User
	err := model.Default().Where("email = ?", "created@example.test").First(&user).Error
	return user, err == nil
}

func TestAdminCreateGuestStoresTheSubmittedChatLimit(t *testing.T) {
	for _, tc := range []struct {
		name      string
		chatLimit string
		want      int
	}{
		{name: "zero keeps the guest inactive", chatLimit: "0", want: 0},
		{name: "positive value is stored as given", chatLimit: "7", want: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := postAdminCreate(t, url.Values{"code": {"guest"}, "chat_limit": {tc.chatLimit}})
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body=%s)", response.Code, response.Body.String())
			}
			user, ok := createdUser(t)
			if !ok {
				t.Fatal("guest was not created")
			}
			if user.ChatLimit != tc.want {
				t.Fatalf("chat_limit = %d, want %d", user.ChatLimit, tc.want)
			}
		})
	}
}

func TestAdminCreateGuestWithoutChatLimitUsesTheConfiguredDefault(t *testing.T) {
	response := postAdminCreate(t, url.Values{"code": {"guest"}})
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", response.Code, response.Body.String())
	}
	user, ok := createdUser(t)
	if !ok {
		t.Fatal("guest was not created")
	}
	if user.ChatLimit != 5 {
		t.Fatalf("chat_limit = %d, want guest_default_chat_limit 5", user.ChatLimit)
	}
}

func TestAdminCreateGuestRejectsAnInvalidChatLimit(t *testing.T) {
	for _, value := range []string{"-1", "abc", "1.5"} {
		t.Run(value, func(t *testing.T) {
			response := postAdminCreate(t, url.Values{"code": {"guest"}, "chat_limit": {value}})
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body=%s)", response.Code, response.Body.String())
			}
			if _, ok := createdUser(t); ok {
				t.Fatal("guest was created despite an invalid chat_limit")
			}
		})
	}
}

func TestAdminCreateNonGuestIgnoresChatLimit(t *testing.T) {
	// Matches the edit path: chat_limit is only written for guests.
	response := postAdminCreate(t, url.Values{"code": {"user"}, "chat_limit": {"9"}})
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", response.Code, response.Body.String())
	}
	user, ok := createdUser(t)
	if !ok {
		t.Fatal("user was not created")
	}
	if user.ChatLimit != 0 {
		t.Fatalf("chat_limit = %d, want 0 for a non-guest", user.ChatLimit)
	}
}
