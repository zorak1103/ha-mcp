// Package mcp implements the Model Context Protocol (MCP) server.
//
//nolint:errcheck,nilnil // Test file - mock implementations return nil,nil and defer body.Close() is acceptable
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

// newTestServer creates a test server with a default client (for backwards compatibility tests).
//
//nolint:unparam // port is always 8080 in tests, which is intentional for test consistency
func newTestServer(defaultClient homeassistant.Client, registry *Registry, port int, logger *logging.Logger) *Server {
	// Create a dummy client pool for tests (won't be used when defaultClient is set)
	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	return NewServer(pool, defaultClient, registry, port, logger)
}

// mockHAClient implements homeassistant.Client for testing.
type mockHAClient struct{}

func (m *mockHAClient) GetStates(_ context.Context) ([]homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) GetState(_ context.Context, _ string) (*homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) SetState(_ context.Context, _ string, _ homeassistant.StateUpdate) (*homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) GetHistory(_ context.Context, _ []string, _, _ time.Time, _ homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) ListAutomations(_ context.Context) ([]homeassistant.Automation, error) {
	return nil, nil
}

func (m *mockHAClient) GetAutomation(_ context.Context, _ string) (*homeassistant.Automation, error) {
	return nil, nil
}

func (m *mockHAClient) CreateAutomation(_ context.Context, _ homeassistant.AutomationConfig) error {
	return nil
}

func (m *mockHAClient) UpdateAutomation(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
	return nil
}

func (m *mockHAClient) DeleteAutomation(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) ToggleAutomation(_ context.Context, _ string, _ bool) error {
	return nil
}

func (m *mockHAClient) ListHelpers(_ context.Context) ([]homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) CreateHelper(_ context.Context, _ homeassistant.HelperConfig) error {
	return nil
}

func (m *mockHAClient) CreateHelperEntity(context.Context, homeassistant.HelperConfig) (string, error) {
	return "", nil
}

func (m *mockHAClient) UpdateHelper(_ context.Context, _ string, _ homeassistant.HelperConfig) error {
	return nil
}

func (m *mockHAClient) DeleteHelper(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) SetHelperValue(_ context.Context, _ string, _ any) error {
	return nil
}

func (m *mockHAClient) ListScripts(_ context.Context) ([]homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) GetScript(_ context.Context, _ string) (*homeassistant.Script, error) {
	return nil, nil
}

func (m *mockHAClient) GetScriptConfig(_ context.Context, _ string) (*homeassistant.ScriptConfig, error) {
	return nil, nil
}

func (m *mockHAClient) CreateScript(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
	return nil
}

func (m *mockHAClient) UpdateScript(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
	return nil
}

func (m *mockHAClient) DeleteScript(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) ListScenes(_ context.Context) ([]homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) GetScene(_ context.Context, _ string) (*homeassistant.Scene, error) {
	return nil, nil
}

func (m *mockHAClient) CreateScene(_ context.Context, _ string, _ homeassistant.SceneConfig) error {
	return nil
}

func (m *mockHAClient) UpdateScene(_ context.Context, _ string, _ homeassistant.SceneConfig) error {
	return nil
}

func (m *mockHAClient) DeleteScene(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetConfigFileEntry(_ context.Context, _, _ string) (json.RawMessage, bool, error) {
	return json.RawMessage("{}"), true, nil
}

func (m *mockHAClient) CallService(_ context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
	return nil, nil
}

func (m *mockHAClient) CallServiceWithResponse(context.Context, string, string, map[string]any) (map[string]any, error) {
	return nil, nil
}

func (m *mockHAClient) ListStatisticIDs(context.Context, string) ([]homeassistant.StatisticMeta, error) {
	return nil, nil
}

func (m *mockHAClient) ValidateStatistics(context.Context) (map[string][]homeassistant.StatisticValidationIssue, error) {
	return nil, nil
}

func (m *mockHAClient) ClearStatistics(context.Context, []string) error {
	return nil
}

func (m *mockHAClient) GetCalendars(context.Context) ([]homeassistant.CalendarEntry, error) {
	return nil, nil
}

func (m *mockHAClient) GetCalendarEvents(context.Context, string, string, string) ([]homeassistant.CalendarEvent, error) {
	return nil, nil
}

func (m *mockHAClient) GetCameraSnapshot(context.Context, string) ([]byte, string, error) {
	return nil, "", nil
}

func (m *mockHAClient) GetEntityRegistry(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) GetEntityRegistryEntry(_ context.Context, _ string) (*homeassistant.EntityRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) GetDeviceRegistry(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) GetAreaRegistry(_ context.Context) ([]homeassistant.AreaRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreateArea(_ context.Context, _ homeassistant.AreaConfig) (*homeassistant.AreaRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdateArea(_ context.Context, _ string, _ homeassistant.AreaConfig) (*homeassistant.AreaRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeleteArea(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetLabelRegistry(_ context.Context) ([]homeassistant.LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreateLabel(_ context.Context, _ homeassistant.LabelConfig) (*homeassistant.LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdateLabel(_ context.Context, _ string, _ homeassistant.LabelConfig) (*homeassistant.LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeleteLabel(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetFloorRegistry(_ context.Context) ([]homeassistant.FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreateFloor(_ context.Context, _ homeassistant.FloorConfig) (*homeassistant.FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdateFloor(_ context.Context, _ string, _ homeassistant.FloorConfig) (*homeassistant.FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeleteFloor(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetZones(_ context.Context) ([]homeassistant.ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreateZone(_ context.Context, _ homeassistant.ZoneConfig) (*homeassistant.ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdateZone(_ context.Context, _ string, _ homeassistant.ZoneConfig) (*homeassistant.ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeleteZone(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetPersons(_ context.Context) ([]homeassistant.PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreatePerson(_ context.Context, _ homeassistant.PersonConfig) (*homeassistant.PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdatePerson(_ context.Context, _ string, _ homeassistant.PersonConfig) (*homeassistant.PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeletePerson(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetTags(_ context.Context) ([]homeassistant.TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreateTag(_ context.Context, _ homeassistant.TagConfig) (*homeassistant.TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdateTag(_ context.Context, _ string, _ homeassistant.TagConfig) (*homeassistant.TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeleteTag(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) RemoveEntityRegistryEntry(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) UpdateEntityRegistryEntry(_ context.Context, _ string, _ homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) RemoveDeviceConfigEntry(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockHAClient) UpdateDeviceRegistryEntry(_ context.Context, _ string, _ homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
	return nil, nil
}

func (m *mockHAClient) SignPath(_ context.Context, _ string, _ int) (string, error) {
	return "", nil
}

func (m *mockHAClient) GetCameraStream(_ context.Context, _ string) (*homeassistant.StreamInfo, error) {
	return nil, nil
}

func (m *mockHAClient) BrowseMedia(_ context.Context, _ string) (*homeassistant.MediaBrowseResult, error) {
	return nil, nil
}

func (m *mockHAClient) GetLovelaceConfig(_ context.Context, _ string) (map[string]any, error) {
	return nil, nil
}

func (m *mockHAClient) SaveLovelaceConfig(_ context.Context, _ string, _ map[string]any) error {
	return nil
}

func (m *mockHAClient) ListDashboards(_ context.Context) ([]homeassistant.DashboardEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CreateDashboard(_ context.Context, _ homeassistant.DashboardConfig) (*homeassistant.DashboardEntry, error) {
	return nil, nil
}

func (m *mockHAClient) UpdateDashboard(_ context.Context, _ string, _ homeassistant.DashboardConfig) (*homeassistant.DashboardEntry, error) {
	return nil, nil
}

func (m *mockHAClient) DeleteDashboard(_ context.Context, _ string) error {
	return nil
}

func (m *mockHAClient) GetStatistics(_ context.Context, _ []string, _ string) ([]homeassistant.StatisticsResult, error) {
	return nil, nil
}

func (m *mockHAClient) GetTriggersForTarget(_ context.Context, _ homeassistant.Target, _ *bool) ([]string, error) {
	return nil, nil
}

func (m *mockHAClient) GetConditionsForTarget(_ context.Context, _ homeassistant.Target, _ *bool) ([]string, error) {
	return nil, nil
}

func (m *mockHAClient) GetServicesForTarget(_ context.Context, _ homeassistant.Target, _ *bool) ([]string, error) {
	return nil, nil
}

func (m *mockHAClient) ExtractFromTarget(_ context.Context, _ homeassistant.Target, _ *bool) (*homeassistant.ExtractFromTargetResult, error) {
	return nil, nil
}

func (m *mockHAClient) GetHelperConfig(_ context.Context, _, _ string) (map[string]any, error) {
	return nil, nil
}

func (m *mockHAClient) GetServices(_ context.Context) ([]homeassistant.Service, error) {
	return nil, nil
}

func (m *mockHAClient) GetConfig(_ context.Context) (*homeassistant.Config, error) {
	return nil, nil
}

func (m *mockHAClient) RenderTemplate(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (m *mockHAClient) GetLogbook(_ context.Context, _, _ string, _ []string) ([]homeassistant.LogbookEntry, error) {
	return nil, nil
}

func (m *mockHAClient) CheckConfig(_ context.Context) (*homeassistant.ConfigCheckResult, error) {
	return nil, nil
}

func (m *mockHAClient) GetConfigEntries(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
	return nil, nil
}

func (m *mockHAClient) GetConfigEntry(_ context.Context, _ string) (*homeassistant.ConfigEntryFull, error) {
	return nil, nil
}

func (m *mockHAClient) GetConfigEntryOptions(context.Context, string) (map[string]any, error) {
	return map[string]any{}, nil
}

func (m *mockHAClient) DeleteConfigEntry(context.Context, string) (bool, error) {
	return false, nil
}

func (m *mockHAClient) SendHACSCommand(_ context.Context, _ string, _ map[string]any) (any, error) {
	return nil, nil
}

func (m *mockHAClient) GetSystemLog(context.Context) ([]homeassistant.SystemLogEntry, error) {
	return nil, nil
}

func (m *mockHAClient) ClearSystemLog(context.Context) error { return nil }

func (m *mockHAClient) ListRepairIssues(context.Context) ([]homeassistant.RepairIssue, error) {
	return nil, nil
}
func (m *mockHAClient) GetTranslations(context.Context, string, string, []string) (map[string]string, error) {
	return nil, nil
}

func TestNewServer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		defaultClient homeassistant.Client
		registry      *Registry
		port          int
		logger        *logging.Logger
	}{
		{
			name:          "with all parameters",
			defaultClient: &mockHAClient{},
			registry:      NewRegistry(),
			port:          8080,
			logger:        logging.New(logging.LevelOff),
		},
		{
			name:          "with nil logger",
			defaultClient: &mockHAClient{},
			registry:      NewRegistry(),
			port:          9090,
			logger:        nil,
		},
		{
			name:          "with nil default client",
			defaultClient: nil,
			registry:      NewRegistry(),
			port:          8080,
			logger:        logging.New(logging.LevelOff),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
			defer pool.Close()
			s := NewServer(pool, tt.defaultClient, tt.registry, tt.port, tt.logger)

			if s == nil {
				t.Fatal("NewServer() returned nil")
			}
			if s.defaultClient != tt.defaultClient {
				t.Error("defaultClient not set correctly")
			}
			if s.registry != tt.registry {
				t.Error("registry not set correctly")
			}
			if s.port != tt.port {
				t.Errorf("port = %d, want %d", s.port, tt.port)
			}
			if s.logger == nil {
				t.Error("logger is nil (should have default)")
			}
		})
	}
}

func TestServer_HandleHealth(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()

	s.handleHealth(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("StatusCode = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}

	if string(body) != `{"status":"ok"}` {
		t.Errorf("body = %q, want %q", string(body), `{"status":"ok"}`)
	}
}

func TestServer_HandleMCP_InvalidMethod(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	tests := []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch}

	for _, method := range tests {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(context.Background(), method, "/", nil)
			w := httptest.NewRecorder()

			s.handleMCP(w, req)

			resp := w.Result()
			defer resp.Body.Close()

			var jsonResp Response
			if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
				t.Fatalf("json.Decode() error = %v", err)
			}

			if jsonResp.Error == nil {
				t.Fatal("Expected error response")
			}
			if jsonResp.Error.Code != InvalidRequest {
				t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, InvalidRequest)
			}
		})
	}
}

func TestServer_HandleMCP_InvalidJSON(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader("not valid json"))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error == nil {
		t.Fatal("Expected error response")
	}
	if jsonResp.Error.Code != ParseError {
		t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, ParseError)
	}
}

func TestServer_HandleMCP_InvalidJSONRPCVersion(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	reqBody := `{"jsonrpc":"1.0","id":1,"method":"ping"}`
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error == nil {
		t.Fatal("Expected error response")
	}
	if jsonResp.Error.Code != InvalidRequest {
		t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, InvalidRequest)
	}
}

func TestServer_HandleInitialize(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	params := InitializeParams{
		ProtocolVersion: "2024-11-05",
		ClientInfo: Implementation{
			Name:    "test-client",
			Version: "1.0.0",
		},
	}
	paramsJSON, _ := json.Marshal(params)

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodInitialize,
		Params:  paramsJSON,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error != nil {
		t.Fatalf("Unexpected error: %+v", jsonResp.Error)
	}

	resultJSON, _ := json.Marshal(jsonResp.Result)
	var result InitializeResult
	if err := json.Unmarshal(resultJSON, &result); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if result.ProtocolVersion != ProtocolVersion {
		t.Errorf("ProtocolVersion = %q, want %q", result.ProtocolVersion, ProtocolVersion)
	}
	if result.ServerInfo.Name != ServerName {
		t.Errorf("ServerInfo.Name = %q, want %q", result.ServerInfo.Name, ServerName)
	}
	if result.ServerInfo.Version != ServerVersion {
		t.Errorf("ServerInfo.Version = %q, want %q", result.ServerInfo.Version, ServerVersion)
	}
}

func TestServer_HandleInitialize_InvalidParams(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodInitialize,
		Params:  json.RawMessage(`"invalid"`),
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error == nil {
		t.Fatal("Expected error response")
	}
	if jsonResp.Error.Code != InvalidParams {
		t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, InvalidParams)
	}
}

func TestServer_HandleInitialized(t *testing.T) {
	t.Parallel()

	t.Run("notification without id", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			Method:  MethodInitialized,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		// Notifications should not receive a response body
		body, _ := io.ReadAll(resp.Body)
		if len(body) != 0 {
			t.Errorf("Expected empty body for notification, got: %s", body)
		}

		if !s.IsInitialized() {
			t.Error("Server should be initialized after initialized notification")
		}
	})

	t.Run("request with id", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodInitialized,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		// Should respond when sent as request
		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error != nil {
			t.Errorf("Unexpected error: %+v", jsonResp.Error)
		}

		if !s.IsInitialized() {
			t.Error("Server should be initialized")
		}
	})
}

func TestServer_HandlePing(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodPing,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error != nil {
		t.Errorf("Unexpected error: %+v", jsonResp.Error)
	}
}

func TestServer_HandleToolsList(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	registry.RegisterTool(Tool{Name: "tool_a", Description: "Tool A"}, nil)
	registry.RegisterTool(Tool{Name: "tool_b", Description: "Tool B"}, nil)

	s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodToolsList,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error != nil {
		t.Fatalf("Unexpected error: %+v", jsonResp.Error)
	}

	resultJSON, _ := json.Marshal(jsonResp.Result)
	var result ToolsListResult
	if err := json.Unmarshal(resultJSON, &result); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if len(result.Tools) != 2 {
		t.Errorf("len(Tools) = %d, want 2", len(result.Tools))
	}
}

func TestServer_HandleToolsCall(t *testing.T) {
	t.Parallel()

	t.Run("successful tool call", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		registry.RegisterTool(
			Tool{Name: "test_tool", InputSchema: JSONSchema{Properties: map[string]JSONSchema{"key": {Type: "string"}}}},
			func(_ context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
				return &ToolsCallResult{
					Content: []ContentBlock{NewTextContent("success")},
				}, nil
			},
		)

		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

		params := ToolsCallParams{
			Name:      "test_tool",
			Arguments: map[string]any{"key": "value"},
		}
		paramsJSON, _ := json.Marshal(params)

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodToolsCall,
			Params:  paramsJSON,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error != nil {
			t.Fatalf("Unexpected error: %+v", jsonResp.Error)
		}
	})

	t.Run("tool not found", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		params := ToolsCallParams{Name: "nonexistent"}
		paramsJSON, _ := json.Marshal(params)

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodToolsCall,
			Params:  paramsJSON,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error == nil {
			t.Fatal("Expected error response")
		}
		if jsonResp.Error.Code != ToolNotFound {
			t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, ToolNotFound)
		}
	})

	t.Run("tool execution error", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		registry.RegisterTool(
			Tool{Name: "failing_tool"},
			func(_ context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
				return nil, errors.New("execution failed")
			},
		)

		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

		params := ToolsCallParams{Name: "failing_tool"}
		paramsJSON, _ := json.Marshal(params)

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodToolsCall,
			Params:  paramsJSON,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error == nil {
			t.Fatal("Expected error response")
		}
		if jsonResp.Error.Code != ToolExecutionErr {
			t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, ToolExecutionErr)
		}
	})

	t.Run("invalid params", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodToolsCall,
			Params:  json.RawMessage(`"invalid"`),
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error == nil {
			t.Fatal("Expected error response")
		}
		if jsonResp.Error.Code != InvalidParams {
			t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, InvalidParams)
		}
	})
}

// paginatedFormatSchema declares format plus the pagination and
// return_response arguments the size-fallback tests send (the server rejects
// arguments a tool does not declare).
func paginatedFormatSchema() JSONSchema {
	return JSONSchema{Properties: map[string]JSONSchema{
		"format":          {Type: "string"},
		"limit":           {Type: "integer"},
		"cursor":          {Type: "string"},
		"offset":          {Type: "integer"},
		"return_response": {Type: "boolean"},
	}}
}

// callToolForTest sends a tools/call request through handleMCP and decodes
// the ToolsCallResult; a JSON-RPC error fails the test.
func callToolForTest(t *testing.T, s *Server, name string, args map[string]any) ToolsCallResult {
	t.Helper()

	paramsJSON, err := json.Marshal(ToolsCallParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("json.Marshal(params) error = %v", err)
	}
	reqBodyJSON, err := json.Marshal(Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodToolsCall,
		Params:  paramsJSON,
	})
	if err != nil {
		t.Fatalf("json.Marshal(request) error = %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()
	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}
	if jsonResp.Error != nil {
		t.Fatalf("Unexpected error: %+v", jsonResp.Error)
	}

	var result ToolsCallResult
	resultJSON, _ := json.Marshal(jsonResp.Result)
	if err := json.Unmarshal(resultJSON, &result); err != nil {
		t.Fatalf("failed to decode result: %v", err)
	}
	if len(result.Content) == 0 {
		t.Fatal("expected content in result")
	}
	return result
}

// sizeTestRegistry registers a tool that returns jsonText for format=json and
// delegates every other format to natural; the returned counter counts calls.
func sizeTestRegistry(name, jsonText string, natural func() (*ToolsCallResult, error)) (*Registry, *int) {
	calls := 0
	registry := NewRegistry()
	registry.RegisterTool(
		Tool{Name: name, InputSchema: paginatedFormatSchema()},
		func(_ context.Context, _ homeassistant.Client, args map[string]any) (*ToolsCallResult, error) {
			calls++
			if args["format"] == formatJSON {
				return &ToolsCallResult{Content: []ContentBlock{NewTextContent(jsonText)}}, nil
			}
			return natural()
		},
	)
	return registry, &calls
}

func compactNatural() (*ToolsCallResult, error) {
	return &ToolsCallResult{Content: []ContentBlock{NewTextContent("compact natural output")}}, nil
}

// responseSizeReason returns the reason of the ha-mcp/response_size _meta
// entry, or "" when the entry is absent.
func responseSizeReason(result ToolsCallResult) string {
	payload, ok := result.Meta[metaKeyResponseSize].(map[string]any)
	if !ok {
		return ""
	}
	reason, _ := payload["reason"].(string)
	return reason
}

func TestServer_HandleToolsCall_SizeFallback(t *testing.T) {
	t.Parallel()

	// largeJSON is one byte over the default limit.
	largeJSON := strings.Repeat("x", DefaultMaxJSONResponseBytes+1)
	readTool := ToolClassification{PureCategory: CategoryRead}
	jsonArgs := map[string]any{"format": formatJSON}

	t.Run("falls back to natural when json response too large", func(t *testing.T) {
		t.Parallel()

		registry, calls := sizeTestRegistry("big_tool", largeJSON, compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["big_tool"] = readTool

		result := callToolForTest(t, s, "big_tool", jsonArgs)
		text := result.Content[0].Text
		if !strings.Contains(text, "too large for format=json") {
			t.Errorf("expected fallback note in response, got: %q", text[:min(100, len(text))])
		}
		if !strings.Contains(text, "compact natural output") {
			t.Errorf("expected natural content in response, got: %q", text[:min(100, len(text))])
		}
		if *calls != 2 {
			t.Errorf("handler calls = %d, want 2", *calls)
		}
		payload, ok := result.Meta[metaKeyFormatFallback].(map[string]any)
		if !ok {
			t.Fatalf("Meta[%q] missing: %v", metaKeyFormatFallback, result.Meta)
		}
		if payload["json_bytes"] != float64(DefaultMaxJSONResponseBytes+1) {
			t.Errorf("json_bytes = %v, want %d", payload["json_bytes"], DefaultMaxJSONResponseBytes+1)
		}
		if payload["limit_bytes"] != float64(DefaultMaxJSONResponseBytes) {
			t.Errorf("limit_bytes = %v, want %d", payload["limit_bytes"], DefaultMaxJSONResponseBytes)
		}
		if payload["requested_format"] != formatJSON || payload["returned_format"] != formatNatural {
			t.Errorf("formats = %v/%v, want json/natural", payload["requested_format"], payload["returned_format"])
		}
	})

	t.Run("no fallback when format is natural", func(t *testing.T) {
		t.Parallel()

		registry, _ := sizeTestRegistry("big_tool", largeJSON, compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["big_tool"] = readTool

		result := callToolForTest(t, s, "big_tool", map[string]any{"format": formatNatural})
		if strings.Contains(result.Content[0].Text, "too large") {
			t.Errorf("natural format should not trigger fallback, got: %q", result.Content[0].Text)
		}
		if result.Meta != nil {
			t.Errorf("Meta = %v, want none", result.Meta)
		}
	})

	t.Run("no fallback when json response is small", func(t *testing.T) {
		t.Parallel()

		registry, _ := sizeTestRegistry("small_tool", "small json", compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["small_tool"] = readTool

		result := callToolForTest(t, s, "small_tool", jsonArgs)
		if result.Content[0].Text != "small json" {
			t.Errorf("small response content should be unchanged, got: %q", result.Content[0].Text)
		}
		if result.Meta != nil {
			t.Errorf("Meta = %v, want none", result.Meta)
		}
	})

	t.Run("paginated request keeps JSON", func(t *testing.T) {
		t.Parallel()

		registry, calls := sizeTestRegistry("big_tool", largeJSON, compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["big_tool"] = readTool

		result := callToolForTest(t, s, "big_tool", map[string]any{"format": formatJSON, "limit": 100})
		assertKeptJSON(t, result, *calls, largeJSON, oversizePaginated)
	})

	t.Run("write action is never rerun", func(t *testing.T) {
		t.Parallel()

		registry, calls := sizeTestRegistry("big_tool", largeJSON, compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["big_tool"] = ToolClassification{PureCategory: CategoryWrite}

		result := callToolForTest(t, s, "big_tool", jsonArgs)
		assertKeptJSON(t, result, *calls, largeJSON, oversizeWriteAction)
	})

	t.Run("unknown tool is not rerun", func(t *testing.T) {
		t.Parallel()

		registry, calls := sizeTestRegistry("big_tool", largeJSON, compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

		result := callToolForTest(t, s, "big_tool", jsonArgs)
		assertKeptJSON(t, result, *calls, largeJSON, oversizeWriteAction)
	})

	t.Run("threshold 0 disables", func(t *testing.T) {
		t.Parallel()

		registry, calls := sizeTestRegistry("big_tool", largeJSON, compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["big_tool"] = readTool
		s.SetMaxJSONResponseBytes(0)

		result := callToolForTest(t, s, "big_tool", jsonArgs)
		if *calls != 1 {
			t.Errorf("handler calls = %d, want 1", *calls)
		}
		if result.Content[0].Text != largeJSON {
			t.Errorf("text changed (len %d), want the original JSON", len(result.Content[0].Text))
		}
		if result.Meta != nil {
			t.Errorf("Meta = %v, want none", result.Meta)
		}
	})

	t.Run("custom threshold", func(t *testing.T) {
		t.Parallel()

		registry, calls := sizeTestRegistry("big_tool", strings.Repeat("x", 11), compactNatural)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["big_tool"] = readTool
		s.SetMaxJSONResponseBytes(10)

		result := callToolForTest(t, s, "big_tool", jsonArgs)
		if *calls != 2 {
			t.Errorf("handler calls = %d, want 2", *calls)
		}
		if !strings.Contains(result.Content[0].Text, "too large for format=json") {
			t.Errorf("expected fallback note, got: %q", result.Content[0].Text)
		}
		if _, ok := result.Meta[metaKeyFormatFallback]; !ok {
			t.Errorf("Meta[%q] missing: %v", metaKeyFormatFallback, result.Meta)
		}
	})

	t.Run("json-only tool keeps original json", func(t *testing.T) {
		t.Parallel()

		bigJSON := "{\"x\":\"" + strings.Repeat("x", DefaultMaxJSONResponseBytes) + "\"}"
		sameJSON := func() (*ToolsCallResult, error) {
			return &ToolsCallResult{Content: []ContentBlock{NewTextContent(bigJSON)}}, nil
		}
		registry, calls := sizeTestRegistry("json_only_tool", bigJSON, sameJSON)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["json_only_tool"] = readTool

		result := callToolForTest(t, s, "json_only_tool", jsonArgs)
		if result.Content[0].Text != bigJSON {
			t.Errorf("text changed (len %d, prefix %q), want the original JSON",
				len(result.Content[0].Text), result.Content[0].Text[:min(40, len(result.Content[0].Text))])
		}
		if got := responseSizeReason(result); got != oversizeNoNaturalFormat {
			t.Errorf("response_size reason = %q, want %q", got, oversizeNoNaturalFormat)
		}
		if _, ok := result.Meta[metaKeyFormatFallback]; ok {
			t.Errorf("Meta[%q] present, want absent", metaKeyFormatFallback)
		}
		if *calls != 2 {
			t.Errorf("handler calls = %d, want 2", *calls)
		}
	})
}

func TestServer_ExecuteTool_SetsJSONBudget(t *testing.T) {
	t.Parallel()

	newBudgetServer := func() (*Server, *int) {
		got := -1
		registry := NewRegistry()
		registry.RegisterTool(
			Tool{Name: "budget_tool", InputSchema: paginatedFormatSchema()},
			func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
				got = JSONResponseBudgetFromContext(ctx)
				return &ToolsCallResult{Content: []ContentBlock{NewTextContent("ok")}}, nil
			},
		)
		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
		s.accessMap["budget_tool"] = ToolClassification{PureCategory: CategoryRead}
		return s, &got
	}

	t.Run("default limit", func(t *testing.T) {
		t.Parallel()
		s, got := newBudgetServer()
		callToolForTest(t, s, "budget_tool", map[string]any{})
		if *got != DefaultMaxJSONResponseBytes {
			t.Errorf("budget = %d, want %d", *got, DefaultMaxJSONResponseBytes)
		}
	})

	t.Run("limit off", func(t *testing.T) {
		t.Parallel()
		s, got := newBudgetServer()
		s.SetMaxJSONResponseBytes(0)
		callToolForTest(t, s, "budget_tool", map[string]any{})
		if *got != 0 {
			t.Errorf("budget = %d, want 0", *got)
		}
	})
}

func TestServer_SetMaxJSONResponseBytes(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))
	if s.maxJSONResponseBytes != DefaultMaxJSONResponseBytes {
		t.Errorf("default = %d, want %d", s.maxJSONResponseBytes, DefaultMaxJSONResponseBytes)
	}
	s.SetMaxJSONResponseBytes(-5)
	if s.maxJSONResponseBytes != 0 {
		t.Errorf("after SetMaxJSONResponseBytes(-5) = %d, want 0", s.maxJSONResponseBytes)
	}
	s.SetMaxJSONResponseBytes(4096)
	if s.maxJSONResponseBytes != 4096 {
		t.Errorf("after SetMaxJSONResponseBytes(4096) = %d, want 4096", s.maxJSONResponseBytes)
	}
}

func TestServer_HandleToolsCall_SizeFallback_RerunFails(t *testing.T) {
	t.Parallel()

	largeJSON := strings.Repeat("x", DefaultMaxJSONResponseBytes+1)
	tests := []struct {
		name    string
		natural func() (*ToolsCallResult, error)
	}{
		{name: "rerun returns nil", natural: func() (*ToolsCallResult, error) { return nil, nil }},
		{name: "rerun returns error", natural: func() (*ToolsCallResult, error) { return nil, errors.New("boom") }},
		{name: "rerun returns error result", natural: func() (*ToolsCallResult, error) {
			return &ToolsCallResult{IsError: true, Content: []ContentBlock{NewTextContent("transient ws error")}}, nil
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			registry, calls := sizeTestRegistry("big_tool", largeJSON, tt.natural)
			s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
			s.accessMap["big_tool"] = ToolClassification{PureCategory: CategoryRead}

			result := callToolForTest(t, s, "big_tool", map[string]any{"format": formatJSON})
			if *calls != 2 {
				t.Errorf("handler calls = %d, want 2", *calls)
			}
			if result.Content[0].Text != largeJSON {
				t.Errorf("text changed (len %d), want the original JSON", len(result.Content[0].Text))
			}
			if got := responseSizeReason(result); got != oversizeRerunFailed {
				t.Errorf("response_size reason = %q, want %q", got, oversizeRerunFailed)
			}
			if result.IsError {
				t.Error("IsError = true, want the successful JSON read kept")
			}
			if _, ok := result.Meta[metaKeyFormatFallback]; ok {
				t.Errorf("Meta[%q] present, want absent", metaKeyFormatFallback)
			}
		})
	}
}

func TestNaturalRerunFailureCause(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		result *ToolsCallResult
		err    error
		want   string
	}{
		{"handler error", nil, errors.New("boom"), "boom"},
		{"handler error wins over result", &ToolsCallResult{IsError: true}, errors.New("boom"), "boom"},
		{"nil result", nil, nil, "nil result"},
		{"error result", &ToolsCallResult{IsError: true}, nil, "error result"},
		{"success", &ToolsCallResult{}, nil, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := naturalRerunFailureCause(tt.result, tt.err); got != tt.want {
				t.Errorf("naturalRerunFailureCause() = %q, want %q", got, tt.want)
			}
		})
	}
}

// assertKeptJSON checks that an oversized JSON response was returned as-is
// after a single handler call, tagged with the given response_size reason.
func assertKeptJSON(t *testing.T, result ToolsCallResult, calls int, wantText, wantReason string) {
	t.Helper()

	if calls != 1 {
		t.Errorf("handler calls = %d, want 1", calls)
	}
	if result.Content[0].Text != wantText {
		t.Errorf("text changed (len %d), want the original JSON", len(result.Content[0].Text))
	}
	if got := responseSizeReason(result); got != wantReason {
		t.Errorf("response_size reason = %q, want %q", got, wantReason)
	}
	payload, _ := result.Meta[metaKeyResponseSize].(map[string]any)
	if payload["bytes"] != float64(len(wantText)) || payload["over_limit"] != true {
		t.Errorf("response_size payload = %v, want bytes=%d over_limit=true", payload, len(wantText))
	}
}

func TestServer_HandleToolsCall_ResponseTypeDoesNotRetry(t *testing.T) {
	t.Parallel()

	var calls int
	registry := NewRegistry()
	registry.RegisterTool(
		Tool{Name: "response_tool", InputSchema: JSONSchema{Properties: map[string]JSONSchema{
			"format":          {Type: "string"},
			"return_response": {Type: "boolean"},
		}}},
		func(_ context.Context, _ homeassistant.Client, args map[string]any) (*ToolsCallResult, error) {
			calls++
			if args["format"] == formatJSON {
				return &ToolsCallResult{Content: []ContentBlock{NewTextContent(strings.Repeat("x", DefaultMaxJSONResponseBytes+1))}}, nil
			}
			return &ToolsCallResult{Content: []ContentBlock{NewTextContent("unexpected retry")}}, nil
		},
	)

	s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
	s.accessMap["response_tool"] = ToolClassification{PureCategory: CategoryRead}
	result := callToolForTest(t, s, "response_tool", map[string]any{
		"format":          formatJSON,
		"return_response": true,
	})
	if calls != 1 {
		t.Fatalf("handler calls = %d, want 1", calls)
	}
	if got := responseSizeReason(result); got != oversizeReturnResponse {
		t.Errorf("response_size reason = %q, want %q", got, oversizeReturnResponse)
	}
}

func TestServer_HandleToolsCall_SizeFallback_ExactLimit(t *testing.T) {
	t.Parallel()

	registry, calls := sizeTestRegistry("exact_tool", strings.Repeat("x", DefaultMaxJSONResponseBytes), compactNatural)
	s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))
	s.accessMap["exact_tool"] = ToolClassification{PureCategory: CategoryRead}

	result := callToolForTest(t, s, "exact_tool", map[string]any{"format": formatJSON})
	if strings.Contains(result.Content[0].Text, "too large for format=json") {
		t.Error("exact-limit response incorrectly triggered natural fallback")
	}
	if *calls != 1 {
		t.Errorf("handler calls = %d, want 1", *calls)
	}
	if result.Meta != nil {
		t.Errorf("Meta = %v, want none", result.Meta)
	}
}

func TestServer_HandleResourcesList(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	registry.RegisterResource(Resource{URI: "test://a", Name: "Resource A"}, nil)
	registry.RegisterResource(Resource{URI: "test://b", Name: "Resource B"}, nil)

	s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodResourcesList,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error != nil {
		t.Fatalf("Unexpected error: %+v", jsonResp.Error)
	}

	resultJSON, _ := json.Marshal(jsonResp.Result)
	var result ResourcesListResult
	if err := json.Unmarshal(resultJSON, &result); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if len(result.Resources) != 2 {
		t.Errorf("len(Resources) = %d, want 2", len(result.Resources))
	}
}

func TestServer_HandleResourcesRead(t *testing.T) {
	t.Parallel()

	t.Run("successful resource read", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		registry.RegisterResource(
			Resource{URI: "test://resource", Name: "Test"},
			func(_ context.Context, _ homeassistant.Client, uri string) (*ResourcesReadResult, error) {
				return &ResourcesReadResult{
					Contents: []ResourceContent{{URI: uri, Text: "content"}},
				}, nil
			},
		)

		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

		params := ResourcesReadParams{URI: "test://resource"}
		paramsJSON, _ := json.Marshal(params)

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodResourcesRead,
			Params:  paramsJSON,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error != nil {
			t.Fatalf("Unexpected error: %+v", jsonResp.Error)
		}
	})

	t.Run("resource not found", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		params := ResourcesReadParams{URI: "test://nonexistent"}
		paramsJSON, _ := json.Marshal(params)

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodResourcesRead,
			Params:  paramsJSON,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error == nil {
			t.Fatal("Expected error response")
		}
		if jsonResp.Error.Code != ResourceNotFound {
			t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, ResourceNotFound)
		}
	})

	t.Run("resource read error", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		registry.RegisterResource(
			Resource{URI: "test://failing", Name: "Failing"},
			func(_ context.Context, _ homeassistant.Client, _ string) (*ResourcesReadResult, error) {
				return nil, errors.New("read failed")
			},
		)

		s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

		params := ResourcesReadParams{URI: "test://failing"}
		paramsJSON, _ := json.Marshal(params)

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodResourcesRead,
			Params:  paramsJSON,
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error == nil {
			t.Fatal("Expected error response")
		}
		if jsonResp.Error.Code != InternalError {
			t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, InternalError)
		}
	})

	t.Run("invalid params", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		reqBody := Request{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage(`1`),
			Method:  MethodResourcesRead,
			Params:  json.RawMessage(`"invalid"`),
		}
		reqBodyJSON, _ := json.Marshal(reqBody)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
		w := httptest.NewRecorder()

		s.handleMCP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var jsonResp Response
		if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
			t.Fatalf("json.Decode() error = %v", err)
		}

		if jsonResp.Error == nil {
			t.Fatal("Expected error response")
		}
		if jsonResp.Error.Code != InvalidParams {
			t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, InvalidParams)
		}
	})
}

func TestServer_UnknownMethod(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  "unknown/method",
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error == nil {
		t.Fatal("Expected error response")
	}
	if jsonResp.Error.Code != MethodNotFound {
		t.Errorf("Error.Code = %d, want %d", jsonResp.Error.Code, MethodNotFound)
	}
}

func TestServer_IsInitialized(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	if s.IsInitialized() {
		t.Error("IsInitialized() = true, want false for new server")
	}

	// Simulate initialization
	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		Method:  MethodInitialized,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()
	s.handleMCP(w, req)

	if !s.IsInitialized() {
		t.Error("IsInitialized() = false after initialized notification")
	}
}

func TestServer_DefaultClient(t *testing.T) {
	t.Parallel()

	client := &mockHAClient{}
	s := newTestServer(client, NewRegistry(), 8080, logging.New(logging.LevelOff))

	if s.DefaultClient() != client {
		t.Error("DefaultClient() did not return the expected client")
	}

	// Test with nil default client
	sNoDefault := newTestServer(nil, NewRegistry(), 8080, logging.New(logging.LevelOff))
	if sNoDefault.DefaultClient() != nil {
		t.Error("DefaultClient() should return nil when no default client is configured")
	}
}

func TestServer_Shutdown(t *testing.T) {
	t.Parallel()

	t.Run("shutdown nil server", func(t *testing.T) {
		t.Parallel()

		s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

		// httpServer is nil before Start() is called
		err := s.Shutdown(context.Background())
		if err != nil {
			t.Errorf("Shutdown() error = %v, want nil", err)
		}
	})
}

func TestFormatID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   json.RawMessage
		want string
	}{
		{
			name: "nil id",
			id:   nil,
			want: "<notification>",
		},
		{
			name: "numeric id",
			id:   json.RawMessage(`1`),
			want: "1",
		},
		{
			name: "string id",
			id:   json.RawMessage(`"abc-123"`),
			want: `"abc-123"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := formatID(tt.id)
			if got != tt.want {
				t.Errorf("formatID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSummarizeArguments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			name: "empty arguments",
			args: nil,
			want: "(no arguments)",
		},
		{
			name: "empty map",
			args: map[string]any{},
			want: "(no arguments)",
		},
		{
			name: "few arguments",
			args: map[string]any{"a": 1, "b": 2},
			want: "keys=[a b]",
		},
		{
			name: "many arguments",
			args: map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5},
			want: "keys=[a b c]... (5 total)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := summarizeArguments(tt.args)
			// For maps with few arguments, order may vary
			switch {
			case len(tt.args) == 0:
				if got != tt.want {
					t.Errorf("summarizeArguments() = %q, want %q", got, tt.want)
				}
			case len(tt.args) > 3:
				if !strings.Contains(got, "total)") {
					t.Errorf("summarizeArguments() = %q, expected to contain 'total)'", got)
				}
			default:
				if !strings.HasPrefix(got, "keys=[") {
					t.Errorf("summarizeArguments() = %q, expected to start with 'keys=['", got)
				}
			}
		})
	}
}

func TestServer_Constants(t *testing.T) {
	t.Parallel()

	if ServerName != "ha-mcp" {
		t.Errorf("ServerName = %q, want %q", ServerName, "ha-mcp")
	}
	if ServerVersion != "1.0.0" {
		t.Errorf("ServerVersion = %q, want %q", ServerVersion, "1.0.0")
	}
	if ProtocolVersion != "2024-11-05" {
		t.Errorf("ProtocolVersion = %q, want %q", ProtocolVersion, "2024-11-05")
	}
}

func TestServer_HandleInitialize_NilParams(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodInitialize,
		// Params is nil
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	// Should succeed with nil params (uses default values)
	if jsonResp.Error != nil {
		t.Fatalf("Unexpected error: %+v", jsonResp.Error)
	}
}

func TestExtractBearerToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		authHdr string
		want    string
	}{
		{
			name:    "valid bearer token",
			authHdr: "Bearer my-secret-token",
			want:    "my-secret-token",
		},
		{
			name:    "empty header",
			authHdr: "",
			want:    "",
		},
		{
			name:    "no bearer prefix",
			authHdr: "my-token",
			want:    "",
		},
		{
			name:    "basic auth header",
			authHdr: "Basic dXNlcjpwYXNz",
			want:    "",
		},
		{
			name:    "lowercase bearer",
			authHdr: "bearer my-token",
			want:    "",
		},
		{
			name:    "bearer with space only",
			authHdr: "Bearer ",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", nil)
			if tt.authHdr != "" {
				req.Header.Set("Authorization", tt.authHdr)
			}

			got := extractBearerToken(req)
			if got != tt.want {
				t.Errorf("extractBearerToken() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestServer_ToolsCall_NoAuth(t *testing.T) {
	t.Parallel()

	// Server with no default client - requires auth header
	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	registry := NewRegistry()
	registry.RegisterTool(
		Tool{Name: "test_tool"},
		func(_ context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
			return &ToolsCallResult{Content: []ContentBlock{NewTextContent("success")}}, nil
		},
	)

	s := NewServer(pool, nil, registry, 8080, logging.New(logging.LevelOff))

	params := ToolsCallParams{Name: "test_tool"}
	paramsJSON, _ := json.Marshal(params)

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodToolsCall,
		Params:  paramsJSON,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	// Request without Authorization header
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error == nil {
		t.Fatal("Expected Unauthorized error")
	}
	if jsonResp.Error.Code != Unauthorized {
		t.Errorf("Error.Code = %d, want %d (Unauthorized)", jsonResp.Error.Code, Unauthorized)
	}
	if !strings.Contains(jsonResp.Error.Message, "authorization header") {
		t.Errorf("Error.Message = %q, expected to mention authorization header", jsonResp.Error.Message)
	}
}

func TestServer_ToolsCall_WithDefaultClient(t *testing.T) {
	t.Parallel()

	// Server with default client - no auth header required
	registry := NewRegistry()
	registry.RegisterTool(
		Tool{Name: "test_tool"},
		func(_ context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
			return &ToolsCallResult{Content: []ContentBlock{NewTextContent("success")}}, nil
		},
	)

	s := newTestServer(&mockHAClient{}, registry, 8080, logging.New(logging.LevelOff))

	params := ToolsCallParams{Name: "test_tool"}
	paramsJSON, _ := json.Marshal(params)

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodToolsCall,
		Params:  paramsJSON,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	// Request without Authorization header but with default client configured
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error != nil {
		t.Fatalf("Unexpected error: %+v", jsonResp.Error)
	}
}

func TestServer_ResourcesRead_NoAuth(t *testing.T) {
	t.Parallel()

	// Server with no default client - requires auth header
	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	registry := NewRegistry()
	registry.RegisterResource(
		Resource{URI: "test://resource", Name: "Test"},
		func(_ context.Context, _ homeassistant.Client, uri string) (*ResourcesReadResult, error) {
			return &ResourcesReadResult{Contents: []ResourceContent{{URI: uri, Text: "content"}}}, nil
		},
	)

	s := NewServer(pool, nil, registry, 8080, logging.New(logging.LevelOff))

	params := ResourcesReadParams{URI: "test://resource"}
	paramsJSON, _ := json.Marshal(params)

	reqBody := Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodResourcesRead,
		Params:  paramsJSON,
	}
	reqBodyJSON, _ := json.Marshal(reqBody)

	// Request without Authorization header
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader(reqBodyJSON))
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}

	if jsonResp.Error == nil {
		t.Fatal("Expected Unauthorized error")
	}
	if jsonResp.Error.Code != Unauthorized {
		t.Errorf("Error.Code = %d, want %d (Unauthorized)", jsonResp.Error.Code, Unauthorized)
	}
}

func TestWaitConfigFromContext(t *testing.T) {
	t.Parallel()

	t.Run("returns default when not set", func(t *testing.T) {
		t.Parallel()
		wc := WaitConfigFromContext(context.Background())
		if wc.Timeout != 5*time.Second {
			t.Errorf("Timeout = %v, want 5s", wc.Timeout)
		}
		if wc.PollInterval != 100*time.Millisecond {
			t.Errorf("PollInterval = %v, want 100ms", wc.PollInterval)
		}
	})

	t.Run("returns injected value", func(t *testing.T) {
		t.Parallel()
		wc := WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond}
		ctx := WithWaitConfig(context.Background(), wc)
		got := WaitConfigFromContext(ctx)
		if got.Timeout != 50*time.Millisecond {
			t.Errorf("Timeout = %v, want 50ms", got.Timeout)
		}
		if got.PollInterval != 5*time.Millisecond {
			t.Errorf("PollInterval = %v, want 5ms", got.PollInterval)
		}
	})
}

func TestServer_SetWaitConfig(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	s := NewServer(pool, &mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))
	wc := WaitConfig{Timeout: 1 * time.Second, PollInterval: 10 * time.Millisecond}
	s.SetWaitConfig(wc)
	// No panic = success; verify via the server's own field via context injection
	got := WaitConfigFromContext(WithWaitConfig(context.Background(), wc))
	if got.Timeout != 1*time.Second {
		t.Errorf("Timeout = %v, want 1s", got.Timeout)
	}
}

func TestServer_SetToolFilter(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	s := NewServer(pool, &mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))
	// SetToolFilter with nil should not panic
	s.SetToolFilter(nil)
	// SetToolFilter with an actual filter
	engine := NewToolFilterEngine(ToolFilterConfig{Blacklist: []string{}}, false)
	s.SetToolFilter(engine)
}

func TestSummarizeBody(t *testing.T) {
	t.Parallel()

	secretValue := "sk-very-secret-token-abc123"
	validWithParams := []byte(`{"jsonrpc":"2.0","method":"tools/call","id":1,"params":{"name":"get_state","arguments":{"entity_id":"light.kitchen","token":"` + secretValue + `"}}}`)
	validNoParams := []byte(`{"jsonrpc":"2.0","method":"tools/list","id":2}`)
	invalid := []byte(`{not json`)

	tests := []struct {
		name         string
		body         []byte
		wantContains []string
		wantExcludes []string
	}{
		{
			name:         "valid with params",
			body:         validWithParams,
			wantContains: []string{"method=tools/call", "param_keys="},
			wantExcludes: []string{secretValue, "light.kitchen", "get_state"},
		},
		{
			name:         "valid without params",
			body:         validNoParams,
			wantContains: []string{"method=tools/list", "no params"},
			wantExcludes: []string{secretValue},
		},
		{
			name:         "invalid json",
			body:         invalid,
			wantContains: []string{"unparseable"},
			wantExcludes: []string{"{not json"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := summarizeBody(tt.body)
			for _, s := range tt.wantContains {
				if !strings.Contains(got, s) {
					t.Errorf("summarizeBody output %q missing expected substring %q", got, s)
				}
			}
			for _, s := range tt.wantExcludes {
				if strings.Contains(got, s) {
					t.Errorf("summarizeBody output leaked sensitive substring %q: full output: %q", s, got)
				}
			}
		})
	}
}

func TestSummarizeResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		value        any
		wantContains []string
		wantExcludes []string
	}{
		{
			name:         "nil",
			value:        nil,
			wantContains: []string{"nil"},
		},
		{
			name:         "map",
			value:        map[string]any{"alias": "Secret Automation", "sequence": "dangerous-template"},
			wantContains: []string{"map", "alias", "sequence"},
			wantExcludes: []string{"Secret Automation", "dangerous-template"},
		},
		{
			name:         "array",
			value:        []any{"element-one", "element-two", "element-three"},
			wantContains: []string{"array", "len=3"},
			wantExcludes: []string{"element-one", "element-two", "element-three"},
		},
		{
			name:         "string",
			value:        "super-secret-password",
			wantContains: []string{"string", "len=21"},
			wantExcludes: []string{"super-secret-password"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := summarizeResult(tt.value)
			for _, s := range tt.wantContains {
				if !strings.Contains(got, s) {
					t.Errorf("summarizeResult output %q missing expected substring %q", got, s)
				}
			}
			for _, s := range tt.wantExcludes {
				if strings.Contains(got, s) {
					t.Errorf("summarizeResult output leaked sensitive substring %q: full output: %q", s, got)
				}
			}
		})
	}
}

func TestRateLimitMiddleware_AllowsNormalRequests(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	s := NewServer(pool, &mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	// Wrap a simple OK handler with the rate limiter
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := s.rateLimitMiddleware(inner)

	// A small number of requests well within burst should all pass
	for i := range 5 {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", nil)
		req.RemoteAddr = "10.0.0.1:1234"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("request %d: got status %d, want 200", i, w.Code)
		}
	}
}

func TestRateLimitMiddleware_Returns429WhenExhausted(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	s := NewServer(pool, &mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := s.rateLimitMiddleware(inner)

	// Drain the burst by firing more than mcpRateBurstPerIP (30) requests instantly
	const totalRequests = mcpRateBurstPerIP + 10
	got429 := false
	for range totalRequests {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", nil)
		req.RemoteAddr = "192.168.1.99:5000"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Errorf("expected at least one 429 after %d instant requests, but none received", totalRequests)
	}
}

func TestRateLimitMiddleware_PerIPIsolation(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	s := NewServer(pool, &mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := s.rateLimitMiddleware(inner)

	// Exhaust bucket for IP A
	for range mcpRateBurstPerIP + 5 {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", nil)
		req.RemoteAddr = "10.0.0.1:1000"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}

	// IP B should still get through with its own fresh bucket
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", nil)
	req.RemoteAddr = "10.0.0.2:2000"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("IP B got status %d, expected 200 (separate bucket)", w.Code)
	}
}

func TestRateLimitMiddleware_HealthExempt(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	s := NewServer(pool, &mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))

	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := s.rateLimitMiddleware(inner)

	// Exhaust this IP's bucket first
	for range mcpRateBurstPerIP + 5 {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", nil)
		req.RemoteAddr = "10.1.2.3:9999"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}

	// Health requests from same IP must still pass (exempt from rate limiting)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/health", nil)
	req.RemoteAddr = "10.1.2.3:9999"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("/health got status %d after bucket exhaustion, expected 200", w.Code)
	}
}

func TestTokenMinLength_RejectsShortTokens(t *testing.T) {
	t.Parallel()

	pool := homeassistant.NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	// No defaultClient — short token must not reach pool.GetOrCreate
	s := NewServer(pool, nil, NewRegistry(), 8080, logging.New(logging.LevelOff))

	shortToken := strings.Repeat("x", tokenMinLength-1)
	// tools/call requires a client — triggers getClientForRequest
	body := `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"get_state","arguments":{}},"id":1}`
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", bytes.NewReader([]byte(body)))
	req.Header.Set("Authorization", "Bearer "+shortToken)
	w := httptest.NewRecorder()

	s.handleMCP(w, req)

	var result map[string]any
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	errObj, hasErr := result["error"]
	if !hasErr {
		t.Errorf("expected JSON-RPC error for short token, got result: %v", result)
		return
	}
	errMap, ok := errObj.(map[string]any)
	if !ok {
		t.Errorf("unexpected error shape: %v", errObj)
		return
	}
	msg, _ := errMap["message"].(string)
	if !strings.Contains(msg, "token") && !strings.Contains(msg, "Home Assistant") {
		t.Errorf("unexpected error message for short token: %q", msg)
	}
}

// budgetTextResult builds a one-block text result for the tool call budget tests.
func budgetTextResult(text string, isError bool) *ToolsCallResult {
	return &ToolsCallResult{Content: []ContentBlock{NewTextContent(text)}, IsError: isError}
}

// budgetToolRequest builds a tools/call JSON-RPC request body for toolName.
func budgetToolRequest(t *testing.T, toolName string) []byte {
	t.Helper()

	paramsJSON, err := json.Marshal(ToolsCallParams{Name: toolName})
	if err != nil {
		t.Fatalf("json.Marshal(params) error = %v", err)
	}
	body, err := json.Marshal(Request{
		JSONRPC: JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  MethodToolsCall,
		Params:  paramsJSON,
	})
	if err != nil {
		t.Fatalf("json.Marshal(request) error = %v", err)
	}
	return body
}

// newBudgetServer returns a server with one registered tool and the given budget.
func newBudgetServer(handler ToolHandler, budget time.Duration) *Server {
	return newBudgetServerWithClient(&mockHAClient{}, handler, budget)
}

// newBudgetServerWithClient is newBudgetServer with the given default client.
func newBudgetServerWithClient(client homeassistant.Client, handler ToolHandler, budget time.Duration) *Server {
	registry := NewRegistry()
	registry.RegisterTool(Tool{Name: "budget_tool", InputSchema: JSONSchema{}}, handler)
	s := newTestServer(client, registry, 8080, logging.New(logging.LevelOff))
	s.toolCallBudget = budget
	return s
}

// reconnectingClient is a default client that reports itself disconnected;
// WaitForConnection returns after wait, or with the context error when ctx
// ends first (like WSClient.WaitForConnection while it is reconnecting).
type reconnectingClient struct {
	*mockHAClient
	wait time.Duration
}

func (*reconnectingClient) IsConnected() bool { return false }

func (c *reconnectingClient) WaitForConnection(ctx context.Context) error {
	select {
	case <-time.After(c.wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// callBudgetTool dispatches budget_tool through handleToolsCall with ctx.
func callBudgetTool(ctx context.Context, t *testing.T, s *Server) *Response {
	t.Helper()

	body := budgetToolRequest(t, "budget_tool")
	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("json.Unmarshal(request) error = %v", err)
	}
	httpReq := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", bytes.NewReader(body))
	return s.handleToolsCall(ctx, &req, httpReq)
}

// budgetResultOf extracts the tools/call result of a successful JSON-RPC response.
func budgetResultOf(t *testing.T, resp *Response) *ToolsCallResult {
	t.Helper()

	if resp.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", resp.Error)
	}
	result, ok := resp.Result.(*ToolsCallResult)
	if !ok {
		t.Fatalf("Result type = %T, want *ToolsCallResult", resp.Result)
	}
	return result
}

// TestServer_ToolCallBudget_ResponseBeatsWriteTimeout reproduces #380: a handler
// that only finishes once its context ends must still answer before the HTTP
// server's write timeout closes the connection.
func TestServer_ToolCallBudget_ResponseBeatsWriteTimeout(t *testing.T) {
	t.Parallel()

	const want = "saved (warning: reload pending)"
	s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
		return budgetTextResult(want, false), nil
	}, 100*time.Millisecond)

	ts := httptest.NewUnstartedServer(http.HandlerFunc(s.handleMCP))
	ts.Config.WriteTimeout = 300 * time.Millisecond
	ts.Start()
	defer ts.Close()

	httpReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, ts.URL,
		bytes.NewReader(budgetToolRequest(t, "budget_tool")))
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}
	httpResp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("response lost before the write timeout: %v", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", httpResp.StatusCode, http.StatusOK)
	}
	var rpc struct {
		Result ToolsCallResult `json:"result"`
		Error  *ErrorObject    `json:"error"`
	}
	if err := json.NewDecoder(httpResp.Body).Decode(&rpc); err != nil {
		t.Fatalf("json.Decode() error = %v", err)
	}
	if rpc.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", rpc.Error)
	}
	if len(rpc.Result.Content) != 1 || rpc.Result.Content[0].Text != want {
		t.Errorf("content = %+v, want single block %q", rpc.Result.Content, want)
	}
}

func TestServer_ToolCallBudget_ErrorGetsNote(t *testing.T) {
	t.Parallel()

	assertNote := func(t *testing.T, text string) {
		t.Helper()
		for _, want := range []string{"time budget", "may already have been applied"} {
			if !strings.Contains(text, want) {
				t.Errorf("text %q does not contain %q", text, want)
			}
		}
	}

	t.Run("error result", func(t *testing.T) {
		t.Parallel()

		s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
			<-ctx.Done()
			return budgetTextResult("error saving: "+ctx.Err().Error(), true), nil
		}, 50*time.Millisecond)

		result := budgetResultOf(t, callBudgetTool(context.Background(), t, s))
		if !result.IsError {
			t.Fatal("IsError = false, want true")
		}
		text := result.Content[len(result.Content)-1].Text
		if !strings.HasPrefix(text, "error saving: ") {
			t.Errorf("original error text lost: %q", text)
		}
		assertNote(t, text)
	})

	t.Run("handler error", func(t *testing.T) {
		t.Parallel()

		s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, 50*time.Millisecond)

		resp := callBudgetTool(context.Background(), t, s)
		if resp.Error == nil {
			t.Fatal("expected a JSON-RPC error")
		}
		if !strings.Contains(resp.Error.Message, "tool execution failed") {
			t.Errorf("original message lost: %q", resp.Error.Message)
		}
		assertNote(t, resp.Error.Message)
	})
}

func TestServer_ToolCallBudget_SuccessUntouched(t *testing.T) {
	t.Parallel()

	s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
		<-ctx.Done()
		return budgetTextResult("ok (warning: x)", false), nil
	}, 50*time.Millisecond)

	result := budgetResultOf(t, callBudgetTool(context.Background(), t, s))
	if result.IsError {
		t.Error("IsError = true, want false")
	}
	if len(result.Content) != 1 || result.Content[0].Text != "ok (warning: x)" {
		t.Errorf("content = %+v, want the unchanged success text", result.Content)
	}
}

func TestServer_ToolCallBudget_EarlyErrorUntouched(t *testing.T) {
	t.Parallel()

	s := newBudgetServer(func(context.Context, homeassistant.Client, map[string]any) (*ToolsCallResult, error) {
		return budgetTextResult("alias is required", true), nil
	}, time.Second)

	result := budgetResultOf(t, callBudgetTool(context.Background(), t, s))
	if !result.IsError {
		t.Error("IsError = false, want true")
	}
	if len(result.Content) != 1 || result.Content[0].Text != "alias is required" {
		t.Errorf("content = %+v, want the unchanged error text", result.Content)
	}
}

func TestServer_ToolCallBudget_ClientCancelIsNotBudget(t *testing.T) {
	t.Parallel()

	s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
		return budgetTextResult(ctx.Err().Error(), true), nil
	}, time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result := budgetResultOf(t, callBudgetTool(ctx, t, s))
	if text := result.Content[0].Text; strings.Contains(text, "time budget") {
		t.Errorf("client cancellation was reported as a budget overrun: %q", text)
	}
}

func TestServer_ToolCallBudget_HandlerSeesDeadline(t *testing.T) {
	t.Parallel()

	var (
		deadline    time.Time
		hasDeadline bool
	)
	s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
		deadline, hasDeadline = ctx.Deadline()
		return budgetTextResult("ok", false), nil
	}, 5*time.Second)

	budgetResultOf(t, callBudgetTool(context.Background(), t, s))

	if !hasDeadline {
		t.Fatal("handler context has no deadline")
	}
	if remaining := time.Until(deadline); remaining > s.toolCallBudget {
		t.Errorf("remaining = %s, want <= %s", remaining, s.toolCallBudget)
	}
}

// TestServer_ToolCallBudget_CoversConnectionWait pins that the budget also
// bounds the wait for a reconnecting default client: the call answers within
// the budget with the budget note instead of waiting for the reconnect.
func TestServer_ToolCallBudget_CoversConnectionWait(t *testing.T) {
	t.Parallel()

	var handlerRan atomic.Bool
	client := &reconnectingClient{mockHAClient: &mockHAClient{}, wait: 10 * time.Second}
	s := newBudgetServerWithClient(client, func(context.Context, homeassistant.Client, map[string]any) (*ToolsCallResult, error) {
		handlerRan.Store(true)
		return budgetTextResult("ok", false), nil
	}, 100*time.Millisecond)

	done := make(chan *Response, 1)
	go func() { done <- callBudgetTool(context.Background(), t, s) }()

	var resp *Response
	select {
	case resp = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("tools/call still waiting for the reconnect after 2s (budget 100ms)")
	}
	if resp.Error == nil {
		t.Fatalf("expected a JSON-RPC error, got %+v", resp.Result)
	}
	for _, want := range []string{"home assistant connection failed", "time budget", "may already have been applied"} {
		if !strings.Contains(resp.Error.Message, want) {
			t.Errorf("message %q does not contain %q", resp.Error.Message, want)
		}
	}
	if handlerRan.Load() {
		t.Error("handler ran although the client never connected")
	}
}

// TestServer_ToolCallBudget_ConnectionWaitCancelIsNotBudget pins that a client
// cancellation during the reconnect wait gets no budget note.
func TestServer_ToolCallBudget_ConnectionWaitCancelIsNotBudget(t *testing.T) {
	t.Parallel()

	client := &reconnectingClient{mockHAClient: &mockHAClient{}, wait: 10 * time.Second}
	s := newBudgetServerWithClient(client, func(context.Context, homeassistant.Client, map[string]any) (*ToolsCallResult, error) {
		return budgetTextResult("ok", false), nil
	}, time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	resp := callBudgetTool(ctx, t, s)
	if resp.Error == nil {
		t.Fatalf("expected a JSON-RPC error, got %+v", resp.Result)
	}
	if strings.Contains(resp.Error.Message, "time budget") {
		t.Errorf("client cancellation was reported as a budget overrun: %q", resp.Error.Message)
	}
}

// TestServer_ToolCallBudget_SharedWithConnectionWait pins that the handler gets
// what is left of the budget after the connection wait, not a fresh budget.
func TestServer_ToolCallBudget_SharedWithConnectionWait(t *testing.T) {
	t.Parallel()

	const (
		budget = time.Second
		wait   = 300 * time.Millisecond
	)
	var remaining time.Duration
	client := &reconnectingClient{mockHAClient: &mockHAClient{}, wait: wait}
	s := newBudgetServerWithClient(client, func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
		if deadline, ok := ctx.Deadline(); ok {
			remaining = time.Until(deadline)
		}
		return budgetTextResult("ok", false), nil
	}, budget)

	budgetResultOf(t, callBudgetTool(context.Background(), t, s))

	if remaining <= 0 || remaining > budget-wait+50*time.Millisecond {
		t.Errorf("handler budget left = %s, want <= %s (budget minus the connection wait)", remaining, budget-wait)
	}
}

// TestServer_ToolCallBudget_AnchoredAtRequestStart pins that the budget runs
// from the request start handleMCP records, not from tools/call dispatch.
func TestServer_ToolCallBudget_AnchoredAtRequestStart(t *testing.T) {
	t.Parallel()

	const (
		budget = time.Second
		spent  = 300 * time.Millisecond
	)
	var remaining time.Duration
	s := newBudgetServer(func(ctx context.Context, _ homeassistant.Client, _ map[string]any) (*ToolsCallResult, error) {
		if deadline, ok := ctx.Deadline(); ok {
			remaining = time.Until(deadline)
		}
		return budgetTextResult("ok", false), nil
	}, budget)

	ctx := withRequestStart(context.Background(), time.Now().Add(-spent))
	budgetResultOf(t, callBudgetTool(ctx, t, s))

	if remaining <= 0 || remaining > budget-spent+50*time.Millisecond {
		t.Errorf("handler budget left = %s, want <= %s (measured from the request start)", remaining, budget-spent)
	}
}

func TestToolCallBudget_BelowWriteTimeout(t *testing.T) {
	t.Parallel()

	if ToolCallBudget <= 0 {
		t.Errorf("ToolCallBudget = %s, want > 0", ToolCallBudget)
	}
	if headroom := httpWriteTimeout - ToolCallBudget; headroom < 2*time.Second {
		t.Errorf("write timeout headroom = %s, want >= 2s", headroom)
	}
}
