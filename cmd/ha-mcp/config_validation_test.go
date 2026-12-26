package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const startupWarning = "the server will not start with this configuration"

// configWarnings runs `ha-mcp config` and returns what it prints to stderr.
func configWarnings(t *testing.T, app *App) string {
	t.Helper()
	var errOut bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&errOut)
	if err := app.runConfig(cmd, nil); err != nil {
		t.Fatalf("runConfig() error = %v", err)
	}
	return errOut.String()
}

// Every configuration startup refuses must also be reported by `ha-mcp config`, for the same reason.
func TestInvalidConfig_StartupAndConfigCommandAgree(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		port int
		want string
	}{
		{
			name: "unknown blacklist entry",
			env:  map[string]string{"HA_MCP_TOOL_FILTER_BLACKLIST": "no_such_tool"},
			want: "no_such_tool",
		},
		{
			name: "unknown whitelist entry",
			env:  map[string]string{"HA_MCP_TOOL_FILTER_WHITELIST": "no_such_tool"},
			want: "no_such_tool",
		},
		{
			name: "invalid port from environment",
			env:  map[string]string{"HA_MCP_PORT": "0"},
			want: "server.port must be between 1 and 65535",
		},
		{
			name: "invalid port from flag",
			port: 70000,
			want: "server.port must be between 1 and 65535",
		},
		{
			// The filter error proves the port flag took effect: the port is checked first.
			name: "valid port flag overrides invalid environment",
			env:  map[string]string{"HA_MCP_PORT": "0", "HA_MCP_TOOL_FILTER_BLACKLIST": "no_such_tool"},
			port: 8097,
			want: "no_such_tool",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHAEnv(t)
			isolateHome(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			app := &App{port: tt.port}

			// First, so that a missing check cannot start a real server below.
			warnings := configWarnings(t, app)
			if !strings.Contains(warnings, startupWarning) || !strings.Contains(warnings, tt.want) {
				t.Fatalf("config warning should contain %q and %q, got: %q", startupWarning, tt.want, warnings)
			}
			if strings.Contains(warnings, "run 'ha-mcp config'") {
				t.Errorf("config warning should not refer to the command that prints it, got: %q", warnings)
			}

			err := app.run(&cobra.Command{}, nil)
			if err == nil {
				t.Fatal("run() error = nil, want startup to be refused")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("run() error = %q, want it to contain %q", err, tt.want)
			}
			if !strings.Contains(err.Error(), "run 'ha-mcp config'") {
				t.Errorf("run() error should point to 'ha-mcp config', got: %q", err)
			}
		})
	}
}

func TestRunConfig_NoWarningForValidConfig(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		port int
	}{
		{name: "defaults"},
		{name: "category filter entry", env: map[string]string{"HA_MCP_TOOL_FILTER_BLACKLIST": "*:write"}},
		{name: "known tool", env: map[string]string{"HA_MCP_TOOL_FILTER_WHITELIST": "get_state"}},
		{name: "port flag overrides invalid environment", env: map[string]string{"HA_MCP_PORT": "0"}, port: 8097},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHAEnv(t)
			isolateHome(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			if warnings := configWarnings(t, &App{port: tt.port}); warnings != "" {
				t.Errorf("unexpected warning: %q", warnings)
			}
		})
	}
}
