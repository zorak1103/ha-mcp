package homeassistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestHybridClient_DeleteAutomation verifies that DeleteAutomation
// uses the REST client instead of WebSocket.
func TestHybridClient_DeleteAutomation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		automationID   string
		serverResponse func(w http.ResponseWriter, r *http.Request)
		wantErr        bool
	}{
		{
			name:         "successful deletion via REST",
			automationID: "test_automation",
			serverResponse: func(w http.ResponseWriter, r *http.Request) {
				// Verify this is a REST DELETE request
				if r.Method != http.MethodDelete {
					t.Errorf("expected DELETE method, got %s", r.Method)
				}
				expectedPath := "/api/config/automation/config/test_automation"
				if r.URL.Path != expectedPath {
					t.Errorf("path = %q, want %q", r.URL.Path, expectedPath)
				}
				w.WriteHeader(http.StatusOK)
			},
			wantErr: false,
		},
		{
			name:         "REST error propagates",
			automationID: "nonexistent",
			serverResponse: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Arrange - Create mock REST server
			server := httptest.NewServer(http.HandlerFunc(tt.serverResponse))
			defer server.Close()

			restClient := NewRESTClient(server.URL, "test-token")

			// Create HybridClient with nil WebSocket (we're only testing REST)
			// Note: In real usage, wsClientImpl would be initialized
			hybridClient := &HybridClient{
				ws:   nil, // Not used for DeleteAutomation
				rest: restClient,
			}

			// Act
			err := hybridClient.DeleteAutomation(context.Background(), tt.automationID)

			// Assert
			if (err != nil) != tt.wantErr {
				t.Errorf("DeleteAutomation() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestHybridClient_DeleteScript verifies that DeleteScript
// uses the REST client instead of WebSocket.
func TestHybridClient_DeleteScript(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE method, got %s", r.Method)
		}
		expectedPath := "/api/config/script/config/test_script"
		if r.URL.Path != expectedPath {
			t.Errorf("path = %q, want %q", r.URL.Path, expectedPath)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	err := hybridClient.DeleteScript(context.Background(), "test_script")

	if err != nil {
		t.Errorf("DeleteScript() error = %v, want nil", err)
	}
}

// TestHybridClient_DeleteScene verifies that DeleteScene
// uses the REST client instead of WebSocket.
func TestHybridClient_DeleteScene(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE method, got %s", r.Method)
		}
		expectedPath := "/api/config/scene/config/test_scene"
		if r.URL.Path != expectedPath {
			t.Errorf("path = %q, want %q", r.URL.Path, expectedPath)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	err := hybridClient.DeleteScene(context.Background(), "test_scene")

	if err != nil {
		t.Errorf("DeleteScene() error = %v, want nil", err)
	}
}

// TestNewHybridClient verifies the constructor creates a properly initialized client.
func TestNewHybridClient(t *testing.T) {
	t.Parallel()

	// Create mock REST server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")

	// Create a minimal WSClient for testing (won't connect)
	wsClient := NewWSClient("ws://localhost:8123", "test-token")

	hybridClient := NewHybridClient(wsClient, restClient)

	// Verify the client was created
	if hybridClient == nil {
		t.Fatal("NewHybridClient returned nil")
	}
	if hybridClient.ws == nil {
		t.Error("ws client is nil")
	}
	if hybridClient.rest == nil {
		t.Error("rest client is nil")
	}
}

// TestNewHybridClientCloser verifies the closer variant works correctly.
func TestNewHybridClientCloser(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	wsClient := NewWSClient("ws://localhost:8123", "test-token")

	hybridCloser := NewHybridClientCloser(wsClient, restClient)

	// Verify it implements both interfaces
	var _ Client = hybridCloser
	var _ ClientCloser = hybridCloser

	if hybridCloser == nil {
		t.Fatal("NewHybridClientCloser returned nil")
	}

	// Test Close method (should not panic even without connection)
	// Note: This may error because there's no actual connection,
	// but it should not panic
	_ = hybridCloser.Close()
}

// TestHybridClient_InterfaceCompliance verifies that HybridClient
// implements the Client interface at compile time.
func TestHybridClient_InterfaceCompliance(t *testing.T) {
	t.Parallel()

	// This test is primarily for compile-time verification
	// The var _ declarations in hybrid_client.go also verify this
	var _ Client = (*HybridClient)(nil)
	var _ Client = (*HybridClientCloser)(nil)
	var _ ClientCloser = (*HybridClientCloser)(nil)
}

// TestHybridClient_GetServices verifies that GetServices uses REST client.
func TestHybridClient_GetServices(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET method, got %s", r.Method)
		}
		if r.URL.Path != "/api/services" {
			t.Errorf("path = %q, want /api/services", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[{"domain": "light", "services": {"turn_on": {}}}]`))
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	services, err := hybridClient.GetServices(context.Background())
	if err != nil {
		t.Fatalf("GetServices() error = %v, want nil", err)
	}

	if len(services) != 1 {
		t.Errorf("got %d services, want 1", len(services))
	}

	if services[0].Domain != "light" {
		t.Errorf("domain = %q, want light", services[0].Domain)
	}
}

// TestHybridClient_GetConfig verifies that GetConfig uses REST client.
func TestHybridClient_GetConfig(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET method, got %s", r.Method)
		}
		if r.URL.Path != "/api/config" {
			t.Errorf("path = %q, want /api/config", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"version": "2024.1.0", "location_name": "Home"}`))
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	config, err := hybridClient.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("GetConfig() error = %v, want nil", err)
	}

	if config.Version != "2024.1.0" {
		t.Errorf("version = %q, want 2024.1.0", config.Version)
	}
}

// TestHybridClient_RenderTemplate verifies that RenderTemplate uses REST client.
func TestHybridClient_RenderTemplate(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST method, got %s", r.Method)
		}
		if r.URL.Path != "/api/template" {
			t.Errorf("path = %q, want /api/template", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("22.5"))
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	result, err := hybridClient.RenderTemplate(context.Background(), "{{ states('sensor.temperature') }}")
	if err != nil {
		t.Fatalf("RenderTemplate() error = %v, want nil", err)
	}

	if result != "22.5" {
		t.Errorf("result = %q, want 22.5", result)
	}
}

// TestHybridClient_GetLogbook verifies that GetLogbook uses REST client.
func TestHybridClient_GetLogbook(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET method, got %s", r.Method)
		}
		expectedPath := "/api/logbook/2024-01-01T00:00:00Z"
		if r.URL.Path != expectedPath {
			t.Errorf("path = %q, want %q", r.URL.Path, expectedPath)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[{"name": "Test", "message": "turned on", "entity_id": "light.test"}]`))
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	entries, err := hybridClient.GetLogbook(context.Background(), "2024-01-01T00:00:00Z", "", nil)
	if err != nil {
		t.Fatalf("GetLogbook() error = %v, want nil", err)
	}

	if len(entries) != 1 {
		t.Errorf("got %d entries, want 1", len(entries))
	}
}

// TestHybridClient_CheckConfig verifies that CheckConfig uses REST client.
func TestHybridClient_CheckConfig(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST method, got %s", r.Method)
		}
		if r.URL.Path != "/api/config/core/check_config" {
			t.Errorf("path = %q, want /api/config/core/check_config", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result": "valid", "errors": null}`))
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	hybridClient := &HybridClient{
		ws:   nil,
		rest: restClient,
	}

	result, err := hybridClient.CheckConfig(context.Background())
	if err != nil {
		t.Fatalf("CheckConfig() error = %v, want nil", err)
	}

	if result.Result != "valid" {
		t.Errorf("result = %q, want valid", result.Result)
	}
}

// TestHybridClientCloser_IsConnected verifies IsConnected delegates to WSClient.
func TestHybridClientCloser_IsConnected(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	wsClient := NewWSClient("ws://localhost:8123", "test-token")

	hybridCloser := NewHybridClientCloser(wsClient, restClient)

	// Without actual connection, IsConnected should return false
	if hybridCloser.IsConnected() {
		t.Error("IsConnected() = true, want false (no connection)")
	}
}

// TestHybridClientCloser_IsUsable verifies IsUsable delegates to WSClient:
// usable while connected or reconnecting, not otherwise.
func TestHybridClientCloser_IsUsable(t *testing.T) {
	t.Parallel()

	restClient := NewRESTClient("http://example.com", "test-token")
	wsClient := NewWSClient("http://example.com", "token")
	hybridCloser := NewHybridClientCloser(wsClient, restClient)

	if hybridCloser.IsUsable() {
		t.Error("IsUsable() = true, want false (neither connected nor reconnecting)")
	}

	wsClient.connected.Store(true)
	if !hybridCloser.IsUsable() {
		t.Error("IsUsable() = false, want true (connected)")
	}

	wsClient.connected.Store(false)
	wsClient.reconnecting.Store(true)
	if !hybridCloser.IsUsable() {
		t.Error("IsUsable() = false, want true (reconnecting)")
	}
}

// TestHybridClientCloser_WaitForConnection verifies WaitForConnection delegates to WSClient.
func TestHybridClientCloser_WaitForConnection(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	restClient := NewRESTClient(server.URL, "test-token")
	wsClient := NewWSClient("ws://localhost:8123", "test-token")

	hybridCloser := NewHybridClientCloser(wsClient, restClient)

	// Create a context that will timeout quickly
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	// Should timeout/error since there's no real connection
	err := hybridCloser.WaitForConnection(ctx)
	if err == nil {
		t.Error("WaitForConnection() = nil, want error (context deadline)")
	}
}

func TestNewHybridClientWithInterfaces(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)

	if client == nil {
		t.Fatal("NewHybridClientWithInterfaces returned nil")
	}
	if client.ws != mockWS {
		t.Error("ws client mismatch")
	}
	if client.rest != mockREST {
		t.Error("rest client mismatch")
	}
}

func TestHybridClient_DeleteConfigEntry(t *testing.T) {
	t.Parallel()

	var gotEntryID string
	rest := &mockRESTOperations{
		deleteConfigEntryFunc: func(_ context.Context, entryID string) (bool, error) {
			gotEntryID = entryID
			return true, nil
		},
	}
	ws := &mockWSOperations{}
	client := NewHybridClientWithInterfaces(ws, rest)

	requireRestart, err := client.DeleteConfigEntry(context.Background(), "abc123")
	if err != nil {
		t.Fatalf("DeleteConfigEntry failed: %v", err)
	}
	if gotEntryID != "abc123" {
		t.Errorf("expected entry_id 'abc123' forwarded to REST client, got %q", gotEntryID)
	}
	if !requireRestart {
		t.Error("expected requireRestart to be forwarded from REST client, got false")
	}
}
