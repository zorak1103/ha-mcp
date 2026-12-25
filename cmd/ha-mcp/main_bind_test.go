package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"

	"github.com/zorak1103/ha-mcp/configs"
	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

func TestInitMCPServer_AppliesBindSettings(t *testing.T) {
	pool := homeassistant.NewClientPool("http://localhost:8123", time.Minute)
	defer func() { _ = pool.Close() }()
	cfg := &config.Config{Server: config.ServerConfig{
		Host: "127.0.0.1", Port: 8080, AllowedOrigins: []string{"https://app.example.com"},
	}}

	server, err := NewApp().initMCPServer(pool, nil, cfg, logging.New(logging.LevelOff))
	if err != nil {
		t.Fatalf("initMCPServer() error = %v", err)
	}
	httpServer := server.HTTPServer()
	if httpServer.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q, want 127.0.0.1:8080", httpServer.Addr)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status for configured origin = %d, want 200", w.Code)
	}
}

func TestSetupLogger_WarnsWhenDefaultTokenExposed(t *testing.T) {
	const token = "secret-token-12345"
	tests := []struct {
		name      string
		host      string
		authToken string
		wantWarn  bool
		wantAuth  string
	}{
		{name: "all interfaces", host: "", wantWarn: true, wantAuth: "Endpoint authentication enabled=false"},
		{name: "loopback", host: "localhost", wantWarn: false, wantAuth: "Endpoint authentication enabled=false"},
		{name: "all interfaces with endpoint auth", host: "", authToken: testAuthToken, wantWarn: false, wantAuth: "Endpoint authentication enabled=true"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logFile, err := os.Create(filepath.Join(t.TempDir(), "log"))
			if err != nil {
				t.Fatalf("creating log file: %v", err)
			}
			defer func() { _ = logFile.Close() }()
			origOut, origLogger := os.Stdout, slog.Default()
			os.Stdout = logFile
			defer func() {
				os.Stdout = origOut
				slog.SetDefault(origLogger)
			}()

			cfg := &config.Config{
				HomeAssistant: config.HomeAssistantConfig{Token: token},
				Server:        config.ServerConfig{Host: tt.host, Port: 8080, AuthToken: tt.authToken},
				Logging:       config.LoggingConfig{Level: "info"},
			}
			NewApp().setupLogger(cfg)

			out, err := os.ReadFile(logFile.Name())
			if err != nil {
				t.Fatalf("reading log: %v", err)
			}
			if !strings.Contains(string(out), "Starting ha-mcp server") {
				t.Fatalf("log output was not captured: %q", out)
			}
			if got := strings.Contains(string(out), "a default token is configured"); got != tt.wantWarn {
				t.Errorf("warning logged = %v, want %v\n%s", got, tt.wantWarn, out)
			}
			if !strings.Contains(string(out), tt.wantAuth) {
				t.Errorf("log should contain %q, got:\n%s", tt.wantAuth, out)
			}
			if strings.Contains(string(out), token) || strings.Contains(string(out), testAuthToken) {
				t.Error("log output contains a token")
			}
		})
	}
}

func TestHostFlagOverridesConfig(t *testing.T) {
	app := NewApp()
	if err := app.rootCmd.ParseFlags([]string{"--host", "127.0.0.1"}); err != nil {
		t.Fatalf("ParseFlags() error = %v", err)
	}

	cfg := &config.Config{Server: config.ServerConfig{Host: "0.0.0.0"}}
	app.applyFlagOverrides(cfg)
	if cfg.Server.Host != "127.0.0.1" {
		t.Errorf("Host = %q, want flag value 127.0.0.1", cfg.Server.Host)
	}
}

func TestHostFlagUnsetKeepsConfig(t *testing.T) {
	cfg := &config.Config{Server: config.ServerConfig{Host: "localhost"}}
	NewApp().applyFlagOverrides(cfg)
	if cfg.Server.Host != "localhost" {
		t.Errorf("Host = %q, want configured value localhost", cfg.Server.Host)
	}
}

func TestRunConfig_ShowsHost(t *testing.T) {
	tests := []struct {
		name string
		host string
		want string
	}{
		{name: "configured", host: "localhost", want: "Host:       localhost"},
		{name: "unset", host: "", want: "Host:       (all interfaces)"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHAEnv(t)
			var buf bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&buf)

			app := &App{host: tt.host}
			if err := app.runConfig(cmd, nil); err != nil {
				t.Fatalf("runConfig() error = %v", err)
			}
			if !strings.Contains(buf.String(), tt.want) {
				t.Errorf("output should contain %q, got: %s", tt.want, buf.String())
			}
		})
	}
}

// The files `ha-mcp init` writes must both bind loopback: .env overrides config.yaml, and
// config.yaml is only read with --config.
func TestInitTemplatesBindLoopback(t *testing.T) {
	isolateHAEnv(t)

	env, err := godotenv.UnmarshalBytes(configs.EnvExample)
	if err != nil {
		t.Fatalf("parsing .env template: %v", err)
	}
	if got := env["HA_MCP_HOST"]; got != "localhost" {
		t.Errorf(".env template HA_MCP_HOST = %q, want localhost", got)
	}

	if err := os.WriteFile("config.yaml", configs.ConfigYAML, 0o600); err != nil {
		t.Fatalf("writing config.yaml: %v", err)
	}
	cfg, err := config.Load("config.yaml")
	if err != nil {
		t.Fatalf("loading config.yaml template: %v", err)
	}
	if cfg.Server.Host != "localhost" {
		t.Errorf("config.yaml template host = %q, want localhost", cfg.Server.Host)
	}
}
