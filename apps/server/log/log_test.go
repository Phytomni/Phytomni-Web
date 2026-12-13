package log

import (
	"context"
	"path/filepath"
	"testing"

	"phytomni-server/utils"

	"github.com/spf13/viper"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestSugarContextAttachesTypedRequestID(t *testing.T) {
	core, observed := observer.New(zap.InfoLevel)
	t.Cleanup(ReplaceLoggerForTest(zap.New(core)))

	SugarContext(utils.WithRequestID(context.Background(), "web-request-42")).Info("request correlation")
	entries := observed.All()
	if len(entries) != 1 {
		t.Fatalf("observed entries = %d, want one", len(entries))
	}
	if got := entries[0].ContextMap()["request_id"]; got != "web-request-42" {
		t.Fatalf("request_id field = %#v, want web-request-42", got)
	}
}

func configureLog(t *testing.T, outputs ...string) {
	t.Helper()
	previous := viper.Get("log")
	t.Cleanup(func() {
		viper.Set("log", previous)
		if err := InitFromViper(); err != nil {
			t.Errorf("restore log config: %v", err)
		}
	})
	viper.Set("log", Config{Level: "info", Outputs: outputs})
	if err := InitFromViper(); err != nil {
		t.Fatal(err)
	}
}

func TestReinitConcurrentAccess(t *testing.T) {
	configureLog(t, filepath.Join(t.TempDir(), "active.log"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 32; i++ {
			if err := InitFromViper(); err != nil {
				t.Error(err)
				return
			}
		}
	}()

	for i := 0; i < 32; i++ {
		Logger().Debug("plain")
		Sugar().Debug("sugared")
		SugarContext(context.Background()).Debug("context")
		Flush()
		restore := ReplaceLoggerForTest(zap.NewNop())
		restore()
	}
	<-done
}
