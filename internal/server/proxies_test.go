package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pierow2k/faadb/internal/server"
)

func TestTrustedProxies(t *testing.T) {
	t.Parallel()

	const proxyPeer = "192.0.2.1:1234"

	tests := []struct {
		name   string
		option string
		peer   string
		want   string
	}{
		{"disabled", " none ", proxyPeer, "192.0.2.1"},
		{"blank", "", proxyPeer, "192.0.2.1"},
		{"trusted CIDR", " 192.0.2.0/24, 2001:db8::1 ", proxyPeer, "203.0.113.3"},
		{"trusted IP", " 192.0.2.0/24, 2001:db8::1 ", "[2001:db8::1]:1234", "203.0.113.3"},
		{"untrusted peer", "192.0.2.0/24", "198.51.100.2:1234", "198.51.100.2"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			engine := gin.New()
			if err := server.SetTrustedProxies(engine, test.option); err != nil {
				t.Fatal(err)
			}

			engine.GET("/", func(ctx *gin.Context) { ctx.String(http.StatusOK, ctx.ClientIP()) })

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			req.RemoteAddr = test.peer
			req.Header.Set("X-Forwarded-For", "203.0.113.3")

			response := httptest.NewRecorder()
			engine.ServeHTTP(response, req)

			if got := response.Body.String(); got != test.want {
				t.Errorf("client IP = %q, want %q", got, test.want)
			}
		})
	}
}

func TestInvalidTrustedProxies(t *testing.T) {
	t.Parallel()

	tests := []struct{ option, message string }{
		{"*", "list the proxy IP addresses or CIDRs"},
		{"192.0.2.1, *", "list the proxy IP addresses or CIDRs"},
		{"proxy.example", "proxy.example"},
		{"192.0.2.0/33", "192.0.2.0/33"},
		{"192.0.2.1,", "IP address"},
	}
	for _, test := range tests {
		t.Run(test.option, func(t *testing.T) {
			t.Parallel()

			err := server.SetTrustedProxies(gin.New(), test.option)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Errorf("configuration error = %v, want %q", err, test.message)
			}
		})
	}
}
