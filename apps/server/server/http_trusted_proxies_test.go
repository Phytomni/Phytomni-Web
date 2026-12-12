package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// clientIPSeen builds the real engine through NewHttp and reports what
// c.ClientIP() resolves for a request from remote carrying the given
// X-Forwarded-For header. Rate limits, the registration floor and the
// operation log all key on that value.
func clientIPSeen(t *testing.T, remote, xff string) string {
	t.Helper()
	srv := NewHttp()
	var got string
	srv.gin.GET("/__client_ip", func(c *gin.Context) { got = c.ClientIP() })

	req := httptest.NewRequest(http.MethodGet, "/__client_ip", nil)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	srv.gin.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestDefaultTrustedProxiesResolveTheClientBehindLoopbackNginx(t *testing.T) {
	// nginx on the same host appends the real peer address to X-Forwarded-For.
	// Anything to its left is client-supplied and must be ignored.
	for _, remote := range []string{"127.0.0.1:40000", "[::1]:40000"} {
		if got := clientIPSeen(t, remote, "9.9.9.9, 8.8.8.8"); got != "8.8.8.8" {
			t.Errorf("remote %s: ClientIP = %q, want the address nginx appended (8.8.8.8)", remote, got)
		}
	}
}

func TestDefaultTrustedProxiesIgnoreForwardedHeadersFromOtherPeers(t *testing.T) {
	// The old default trusted 192.0.0.0/8 and 172.16.0.0/12, which let these
	// peers (a public 192.x address and a Docker bridge) choose their own IP.
	for _, remote := range []string{"192.0.2.10:40000", "172.17.0.1:40000", "10.0.0.5:40000"} {
		host, _, _ := net.SplitHostPort(remote)
		if got := clientIPSeen(t, remote, "1.2.3.4"); got != host {
			t.Errorf("remote %s: ClientIP = %q, want the peer address %q", remote, got, host)
		}
	}
}

func TestConfiguredTrustedProxiesReplaceTheDefault(t *testing.T) {
	viper.Set("app.trusted_proxies", []string{"172.17.0.1"})
	t.Cleanup(func() { viper.Set("app.trusted_proxies", nil) })

	if got := clientIPSeen(t, "172.17.0.1:40000", "8.8.8.8"); got != "8.8.8.8" {
		t.Errorf("configured proxy: ClientIP = %q, want 8.8.8.8", got)
	}
	if got := clientIPSeen(t, "127.0.0.1:40000", "8.8.8.8"); got != "127.0.0.1" {
		t.Errorf("loopback is no longer trusted once configured: ClientIP = %q, want 127.0.0.1", got)
	}
}
