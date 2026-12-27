package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

func TestBuildInfoFromContext(t *testing.T) {
	t.Parallel()

	if got := BuildInfoFromContext(context.Background()); got != DefaultBuildInfo() {
		t.Errorf("without build info = %+v, want the default %+v", got, DefaultBuildInfo())
	}

	want := BuildInfo{Version: "2099.1.2", Commit: "abc1234", Date: "2099-01-02"}
	if got := BuildInfoFromContext(WithBuildInfo(context.Background(), want)); got != want {
		t.Errorf("BuildInfoFromContext() = %+v, want %+v", got, want)
	}
}

// SetBuildInfo must reach both the initialize response and the tool handlers.
func TestServer_SetBuildInfo(t *testing.T) {
	t.Parallel()

	var handlerInfo BuildInfo
	registry := NewRegistry()
	registry.RegisterTool(
		Tool{Name: "probe", InputSchema: JSONSchema{Type: "object"}},
		func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
			handlerInfo = BuildInfoFromContext(ctx)
			return &ToolsCallResult{}, nil
		},
	)
	s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
	want := BuildInfo{Version: "2099.1.2", Commit: "abc1234", Date: "2099-01-02"}
	s.SetBuildInfo(want)

	post := func(body string) []byte {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.handleMCP(w, req)
		return w.Body.Bytes()
	}

	var resp struct {
		Result InitializeResult `json:"result"`
	}
	if err := json.Unmarshal(post(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`), &resp); err != nil {
		t.Fatalf("decoding initialize response: %v", err)
	}
	if resp.Result.ServerInfo.Version != want.Version {
		t.Errorf("serverInfo.version = %q, want %q", resp.Result.ServerInfo.Version, want.Version)
	}

	post(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe","arguments":{}}}`)
	if handlerInfo != want {
		t.Errorf("build info in handler context = %+v, want %+v", handlerInfo, want)
	}
}
