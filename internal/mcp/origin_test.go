package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/logging"
)

// serveWithOrigins sends a request through the full middleware chain of a server that allows
// the given origins. Each entry of origins becomes one Origin header; nil sends none.
func serveWithOrigins(t *testing.T, allowed []string, method, path string, origins []string) *httptest.ResponseRecorder {
	t.Helper()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))
	s.SetAllowedOrigins(allowed)

	body := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	req := httptest.NewRequestWithContext(context.Background(), method, path, body)
	for _, origin := range origins {
		req.Header.Add("Origin", origin)
	}
	w := httptest.NewRecorder()
	s.HTTPServer().Handler.ServeHTTP(w, req)
	return w
}

func TestOriginCheck(t *testing.T) {
	t.Parallel()

	allowed := []string{"https://app.example.com", " HTTPS://Other.Example.com:8443/ ", ""}
	tests := []struct {
		name    string
		origins []string
		want    int
	}{
		{name: "no origin header", origins: nil, want: http.StatusOK},
		{name: "localhost any port", origins: []string{"http://localhost:3000"}, want: http.StatusOK},
		{name: "https localhost", origins: []string{"https://localhost"}, want: http.StatusOK},
		{name: "IPv4 loopback", origins: []string{"http://127.0.0.1:8080"}, want: http.StatusOK},
		{name: "IPv6 loopback", origins: []string{"http://[::1]:8080"}, want: http.StatusOK},
		{name: "allowed origin", origins: []string{"https://app.example.com"}, want: http.StatusOK},
		{name: "allowed origin configured with spaces, case and slash", origins: []string{"https://other.example.com:8443"}, want: http.StatusOK},

		{name: "foreign origin", origins: []string{"https://evil.example"}, want: http.StatusForbidden},
		{name: "null origin", origins: []string{"null"}, want: http.StatusForbidden},
		{name: "empty origin", origins: []string{""}, want: http.StatusForbidden},
		{name: "allowed host on other scheme", origins: []string{"http://app.example.com"}, want: http.StatusForbidden},
		{name: "allowed host on other port", origins: []string{"https://app.example.com:444"}, want: http.StatusForbidden},
		{name: "allowed origin as prefix", origins: []string{"https://app.example.com.evil.example"}, want: http.StatusForbidden},
		{name: "localhost as prefix", origins: []string{"http://localhost.evil.example"}, want: http.StatusForbidden},
		{name: "localhost as user info", origins: []string{"http://localhost@evil.example"}, want: http.StatusForbidden},
		{name: "LAN address", origins: []string{"http://192.168.1.10:8080"}, want: http.StatusForbidden},
		{name: "non-http scheme on localhost", origins: []string{"app://localhost"}, want: http.StatusForbidden},
		{name: "allowed plus foreign header", origins: []string{"http://localhost", "https://evil.example"}, want: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := serveWithOrigins(t, allowed, http.MethodPost, "/", tt.origins)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body.String())
			}
		})
	}
}

func TestOriginCheck_ConfiguredEntries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		entry  string
		origin string
		want   int
	}{
		// Any website can send "Origin: null" from a sandboxed iframe.
		{name: "null is never allowed", entry: "null", origin: "null", want: http.StatusForbidden},
		{name: "bare wildcard is refused", entry: "*", origin: "*", want: http.StatusForbidden},
		{name: "wildcard host is refused", entry: "https://*.example.com", origin: "https://*.example.com", want: http.StatusForbidden},
		{name: "entry without scheme is refused", entry: "app.example.com", origin: "app.example.com", want: http.StatusForbidden},
		{name: "entry with path is refused", entry: "https://a.example.com/x", origin: "https://a.example.com/x", want: http.StatusForbidden},
		{name: "default https port is dropped", entry: "https://a.example.com:443", origin: "https://a.example.com", want: http.StatusOK},
		{name: "default http port is dropped", entry: "http://a.example.com:80", origin: "http://a.example.com", want: http.StatusOK},
		{name: "custom app scheme", entry: "app://my-client", origin: "app://my-client", want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := serveWithOrigins(t, []string{tt.entry}, http.MethodPost, "/", []string{tt.origin})
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}

func TestLoggedOrigin(t *testing.T) {
	t.Parallel()

	if got, want := loggedOrigin("x remote_addr=1.2.3.4"), `"x remote_addr=1.2.3.4"`; got != want {
		t.Errorf("loggedOrigin() = %s, want quoted %s", got, want)
	}
	if got := loggedOrigin(strings.Repeat("a", 5000)); len(got) != maxLoggedOriginLen+2 {
		t.Errorf("len(loggedOrigin(long)) = %d, want %d", len(got), maxLoggedOriginLen+2)
	}
}

func TestOriginCheck_RejectionIsJSONRPCError(t *testing.T) {
	t.Parallel()

	w := serveWithOrigins(t, nil, http.MethodPost, "/", []string{"https://evil.example"})

	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body is not JSON: %v (%s)", err, w.Body.String())
	}
	if resp.Error == nil || resp.Error.Message != "origin not allowed" {
		t.Errorf("error = %+v, want message %q", resp.Error, "origin not allowed")
	}
}

func TestOriginCheck_PreflightRejected(t *testing.T) {
	t.Parallel()

	w := serveWithOrigins(t, nil, http.MethodOptions, "/", []string{"https://evil.example"})
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", w.Code, http.StatusForbidden)
	}
}

func TestOriginCheck_HealthExempt(t *testing.T) {
	t.Parallel()

	w := serveWithOrigins(t, nil, http.MethodGet, "/health", []string{"https://evil.example"})
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}
