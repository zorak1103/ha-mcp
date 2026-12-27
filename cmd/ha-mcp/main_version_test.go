package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// configOnlyClient answers GetConfig; any other call panics on the nil interface.
type configOnlyClient struct {
	homeassistant.Client
}

func (configOnlyClient) GetConfig(context.Context) (*homeassistant.Config, error) {
	return &homeassistant.Config{Version: "2026.12.3", State: "RUNNING"}, nil
}

// The build variables must reach the client over both paths: serverInfo, and
// get_system_info for clients that do not show serverInfo to the model.
func TestInitMCPServer_ReportsBuildVersion(t *testing.T) {
	origVersion, origCommit, origDate := version, commit, date
	version, commit, date = "2099.1.2", "abc1234", "2099-01-02T03:04:05Z"
	defer func() { version, commit, date = origVersion, origCommit, origDate }()

	pool := homeassistant.NewClientPool("http://localhost:8123", time.Minute)
	defer func() { _ = pool.Close() }()
	cfg := &config.Config{Server: config.ServerConfig{Port: 8080}}
	server := NewApp().initMCPServer(pool, configOnlyClient{}, cfg, logging.New(logging.LevelOff))
	handler := server.HTTPServer().Handler

	call := func(body string, result any) {
		t.Helper()
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		resp := struct {
			Result any             `json:"result"`
			Error  json.RawMessage `json:"error"`
		}{Result: result}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decoding response %q: %v", w.Body.String(), err)
		}
		if resp.Error != nil {
			t.Fatalf("unexpected error response: %s", resp.Error)
		}
	}

	var initResult mcp.InitializeResult
	call(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`, &initResult)
	if initResult.ServerInfo.Name != "ha-mcp" || initResult.ServerInfo.Version != "2099.1.2" {
		t.Errorf("serverInfo = %+v, want ha-mcp 2099.1.2", initResult.ServerInfo)
	}

	var toolResult mcp.ToolsCallResult
	call(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_system_info","arguments":{}}}`, &toolResult)
	if toolResult.IsError || len(toolResult.Content) == 0 {
		t.Fatalf("get_system_info failed: %+v", toolResult)
	}
	var info struct {
		Version   string            `json:"version"`
		MCPServer map[string]string `json:"mcp_server"`
	}
	if err := json.Unmarshal([]byte(toolResult.Content[0].Text), &info); err != nil {
		t.Fatalf("decoding get_system_info: %v", err)
	}
	if info.Version != "2026.12.3" {
		t.Errorf("version = %q, want the Home Assistant version 2026.12.3", info.Version)
	}
	want := map[string]string{
		"name": "ha-mcp", "version": "2099.1.2", "commit": "abc1234", "build_date": "2099-01-02T03:04:05Z",
	}
	for key, value := range want {
		if info.MCPServer[key] != value {
			t.Errorf("mcp_server.%s = %q, want %q", key, info.MCPServer[key], value)
		}
	}
}
