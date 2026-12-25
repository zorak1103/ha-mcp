package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

const testAuthToken = "endpoint-token-0123456789"

func TestInitMCPServer_AppliesAuthToken(t *testing.T) {
	pool := homeassistant.NewClientPool("http://localhost:8123", time.Minute)
	defer func() { _ = pool.Close() }()
	cfg := &config.Config{Server: config.ServerConfig{Port: 8080, AuthToken: testAuthToken}}

	server, err := NewApp().initMCPServer(pool, nil, cfg, logging.New(logging.LevelOff))
	if err != nil {
		t.Fatalf("initMCPServer() error = %v", err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	w := httptest.NewRecorder()
	server.HTTPServer().Handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status without token = %d, want 401", w.Code)
	}
}

// `ha-mcp config` is how users verify their setup, so it must not look fine when the server
// would refuse to start.
func TestRunConfig_WarnsAboutInvalidConfig(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		wantWarn bool
	}{
		{name: "token too short", token: "short", wantWarn: true},
		{name: "valid token", token: testAuthToken, wantWarn: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHAEnv(t)
			isolateHome(t)
			t.Setenv("HA_MCP_AUTH_TOKEN", tt.token)
			var out, errOut bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			if err := (&App{}).runConfig(cmd, nil); err != nil {
				t.Fatalf("runConfig() error = %v", err)
			}
			if got := strings.Contains(errOut.String(), "server.auth_token"); got != tt.wantWarn {
				t.Errorf("warning shown = %v, want %v: %q", got, tt.wantWarn, errOut.String())
			}
		})
	}
}

func TestRunConfig_ShowsAuthTokenState(t *testing.T) {
	tests := []struct {
		name  string
		token string
		want  string
	}{
		{name: "set", token: testAuthToken, want: "Auth Token: ****"},
		{name: "unset", token: "", want: "Auth Token: (not set)"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHAEnv(t)
			t.Setenv("HA_MCP_AUTH_TOKEN", tt.token)
			var out bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			if err := (&App{}).runConfig(cmd, nil); err != nil {
				t.Fatalf("runConfig() error = %v", err)
			}
			if !strings.Contains(out.String(), tt.want) {
				t.Errorf("output should contain %q, got: %s", tt.want, out.String())
			}
			if strings.Contains(out.String(), testAuthToken[:4]) {
				t.Errorf("output leaks part of the token: %s", out.String())
			}
		})
	}
}
