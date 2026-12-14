package model

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"phytomni-server/utils"
)

func TestDetachContextKeepsTheAuditActorAfterGinReusesTheContext(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		c, engine := gin.CreateTestContext(httptest.NewRecorder())
		engine.ContextWithFallback = fallback
		c.Request = httptest.NewRequest("GET", "/first", nil)
		c.Set("username", "first@example.test")
		c.Set("user_id", int64(17))
		c.Set("token", "synthetic-token")
		// Handlers may wrap the gin context before handing it to a service.
		detached := DetachContext(utils.WithRequestID(c, "request-one"))

		c.Keys = nil
		c.Set("username", "next@example.test")
		c.Set("user_id", int64(99))

		for key, want := range map[string]interface{}{
			"username": "first@example.test", "user_id": int64(17), "token": nil,
		} {
			if got := detached.Value(key); got != want {
				t.Errorf("fallback=%v: %s = %v, want %v", fallback, key, got, want)
			}
		}
		if id, ok := utils.RequestID(detached); !ok || id != "request-one" {
			t.Errorf("fallback=%v: request id = %q/%v", fallback, id, ok)
		}
		if detached.Done() != nil || detached.Err() != nil {
			t.Errorf("fallback=%v: detached context must never be canceled", fallback)
		}
	}
}

func TestDetachContextWithoutAnActorStaysEmpty(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	detached := DetachContext(c)
	c.Set("username", "next@example.test")
	c.Set("user_id", int64(99))
	for _, key := range []string{"username", "user_id"} {
		if got := detached.Value(key); got != nil {
			t.Errorf("%s = %v, want no actor", key, got)
		}
	}
}
