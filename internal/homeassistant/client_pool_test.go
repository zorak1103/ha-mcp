package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewClientPool(t *testing.T) {
	pool := NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	if pool == nil {
		t.Fatal("NewClientPool returned nil")
	}

	if pool.Size() != 0 {
		t.Errorf("Expected empty pool, got size %d", pool.Size())
	}
}

func TestClientPool_Size(t *testing.T) {
	pool := NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	if pool.Size() != 0 {
		t.Errorf("Expected size 0, got %d", pool.Size())
	}
}

func TestClientPool_Close(t *testing.T) {
	pool := NewClientPool("http://localhost:8123", 30*time.Minute)

	err := pool.Close()
	if err != nil {
		t.Errorf("Close returned error: %v", err)
	}

	// Pool should be empty after close
	if pool.Size() != 0 {
		t.Errorf("Expected empty pool after close, got size %d", pool.Size())
	}
}

func TestClientPool_CloseTwice(t *testing.T) {
	pool := NewClientPool("http://localhost:8123", 30*time.Minute)

	if err := pool.Close(); err != nil {
		t.Fatalf("first Close returned error: %v", err)
	}
	if err := pool.Close(); err != nil {
		t.Errorf("second Close returned error: %v", err)
	}
	if pool.Size() != 0 {
		t.Errorf("Expected empty pool after close, got size %d", pool.Size())
	}
}

func TestClientPool_GetOrCreate_InvalidToken(t *testing.T) {
	pool := NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// This should fail because we can't connect to localhost:8123
	_, err := pool.GetOrCreate(ctx, "invalid-token")
	if err == nil {
		t.Error("Expected error for invalid connection, got nil")
	}
}

// Note: TestExtractBearerToken is in server_test.go since extractBearerToken is in mcp package

// connectionChecker is a minimal type for testing IsConnected behavior.
type connectionChecker struct {
	connected bool
}

func (c *connectionChecker) IsConnected() bool {
	return c.connected
}

// noConnectionChecker is a type without IsConnected method.
type noConnectionChecker struct{}

func TestIsClientConnected_WithConnectedClient(t *testing.T) {
	// Use type assertion test - connectionChecker has IsConnected
	checker := &connectionChecker{connected: true}
	// Test the type assertion directly
	if c, ok := interface{}(checker).(interface{ IsConnected() bool }); ok {
		if !c.IsConnected() {
			t.Error("Expected connected checker to return true")
		}
	} else {
		t.Error("Expected connectionChecker to implement IsConnected interface")
	}
}

func TestIsClientConnected_WithDisconnectedClient(t *testing.T) {
	checker := &connectionChecker{connected: false}
	if c, ok := interface{}(checker).(interface{ IsConnected() bool }); ok {
		if c.IsConnected() {
			t.Error("Expected disconnected checker to return false")
		}
	} else {
		t.Error("Expected connectionChecker to implement IsConnected interface")
	}
}

func TestIsClientConnected_WithoutIsConnectedMethod(t *testing.T) {
	// noConnectionChecker doesn't have IsConnected method
	checker := &noConnectionChecker{}
	// Should not satisfy the interface
	if _, ok := interface{}(checker).(interface{ IsConnected() bool }); ok {
		t.Error("Expected noConnectionChecker to NOT implement IsConnected interface")
	}
}

// mockClient implements Client interface for testing.
// closed is atomic because the pool closes clients in background goroutines.
// A non-nil closeGate makes Close block until the gate is closed, standing in
// for a slow close handshake; closeErr is what Close returns.
type mockClientForPool struct {
	connected bool
	closed    atomic.Bool
	closeGate chan struct{}
	closeErr  error
}

func (m *mockClientForPool) IsConnected() bool {
	return m.connected
}

func (m *mockClientForPool) Close() error {
	if m.closeGate != nil {
		<-m.closeGate
	}
	m.closed.Store(true)
	return m.closeErr
}

// Client interface methods (required for interface compliance).
func (m *mockClientForPool) GetStates(_ context.Context) ([]Entity, error)         { return nil, nil }
func (m *mockClientForPool) GetState(_ context.Context, _ string) (*Entity, error) { return nil, nil }
func (m *mockClientForPool) SetState(_ context.Context, _ string, _ StateUpdate) (*Entity, error) {
	return nil, nil
}
func (m *mockClientForPool) GetHistory(_ context.Context, _ []string, _, _ time.Time, _ HistoryOptions) (map[string][]HistoryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) CallService(_ context.Context, _, _ string, _ map[string]any) ([]Entity, error) {
	return nil, nil
}
func (m *mockClientForPool) CallServiceWithResponse(context.Context, string, string, map[string]any) (map[string]any, error) {
	return nil, nil
}

func (m *mockClientForPool) ListStatisticIDs(context.Context, string) ([]StatisticMeta, error) {
	return nil, nil
}

func (m *mockClientForPool) ValidateStatistics(context.Context) (map[string][]StatisticValidationIssue, error) {
	return nil, nil
}

func (m *mockClientForPool) ClearStatistics(context.Context, []string) error {
	return nil
}
func (m *mockClientForPool) GetCalendars(context.Context) ([]CalendarEntry, error) { return nil, nil }
func (m *mockClientForPool) GetCalendarEvents(context.Context, string, string, string) ([]CalendarEvent, error) {
	return nil, nil
}
func (m *mockClientForPool) GetCameraSnapshot(context.Context, string) ([]byte, string, error) {
	return nil, "", nil
}
func (m *mockClientForPool) ListAutomations(_ context.Context) ([]Automation, error) { return nil, nil }
func (m *mockClientForPool) GetAutomation(_ context.Context, _ string) (*Automation, error) {
	return nil, nil
}
func (m *mockClientForPool) CreateAutomation(_ context.Context, _ AutomationConfig) error { return nil }
func (m *mockClientForPool) UpdateAutomation(_ context.Context, _ string, _ AutomationConfig) error {
	return nil
}
func (m *mockClientForPool) DeleteAutomation(_ context.Context, _ string) error { return nil }
func (m *mockClientForPool) ToggleAutomation(_ context.Context, _ string, _ bool) error {
	return nil
}
func (m *mockClientForPool) ListHelpers(_ context.Context) ([]Entity, error) { return nil, nil }
func (m *mockClientForPool) CreateHelper(_ context.Context, _ HelperConfig) error {
	return nil
}
func (m *mockClientForPool) CreateHelperEntity(context.Context, HelperConfig) (string, error) {
	return "", nil
}
func (m *mockClientForPool) UpdateHelper(_ context.Context, _ string, _ HelperConfig) error {
	return nil
}
func (m *mockClientForPool) DeleteHelper(_ context.Context, _ string) error { return nil }
func (m *mockClientForPool) SetHelperValue(_ context.Context, _ string, _ any) error {
	return nil
}
func (m *mockClientForPool) ListScripts(_ context.Context) ([]Entity, error) { return nil, nil }
func (m *mockClientForPool) GetScript(_ context.Context, _ string) (*Script, error) {
	return nil, nil
}
func (m *mockClientForPool) GetScriptConfig(_ context.Context, _ string) (*ScriptConfig, error) {
	return nil, nil
}
func (m *mockClientForPool) CreateScript(_ context.Context, _ string, _ ScriptConfig) error {
	return nil
}
func (m *mockClientForPool) UpdateScript(_ context.Context, _ string, _ ScriptConfig) error {
	return nil
}
func (m *mockClientForPool) DeleteScript(_ context.Context, _ string) error { return nil }
func (m *mockClientForPool) ListScenes(_ context.Context) ([]Entity, error) { return nil, nil }
func (m *mockClientForPool) GetScene(_ context.Context, _ string) (*Scene, error) {
	return nil, nil
}
func (m *mockClientForPool) CreateScene(_ context.Context, _ string, _ SceneConfig) error {
	return nil
}
func (m *mockClientForPool) UpdateScene(_ context.Context, _ string, _ SceneConfig) error {
	return nil
}
func (m *mockClientForPool) DeleteScene(_ context.Context, _ string) error { return nil }

func (m *mockClientForPool) GetConfigFileEntry(_ context.Context, _, _ string) (json.RawMessage, bool, error) {
	return json.RawMessage("{}"), true, nil
}
func (m *mockClientForPool) GetEntityRegistry(_ context.Context) ([]EntityRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) GetEntityRegistryEntry(_ context.Context, _ string) (*EntityRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) GetDeviceRegistry(_ context.Context) ([]DeviceRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) GetAreaRegistry(_ context.Context) ([]AreaRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) CreateArea(_ context.Context, _ AreaConfig) (*AreaRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) UpdateArea(_ context.Context, _ string, _ AreaConfig) (*AreaRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) DeleteArea(_ context.Context, _ string) error { return nil }
func (m *mockClientForPool) GetLabelRegistry(_ context.Context) ([]LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) CreateLabel(_ context.Context, _ LabelConfig) (*LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) UpdateLabel(_ context.Context, _ string, _ LabelConfig) (*LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) DeleteLabel(_ context.Context, _ string) error {
	return nil
}

func (m *mockClientForPool) GetFloorRegistry(_ context.Context) ([]FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) CreateFloor(_ context.Context, _ FloorConfig) (*FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) UpdateFloor(_ context.Context, _ string, _ FloorConfig) (*FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) DeleteFloor(_ context.Context, _ string) error {
	return nil
}

func (m *mockClientForPool) GetZones(_ context.Context) ([]ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) CreateZone(_ context.Context, _ ZoneConfig) (*ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) UpdateZone(_ context.Context, _ string, _ ZoneConfig) (*ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) DeleteZone(_ context.Context, _ string) error {
	return nil
}

func (m *mockClientForPool) GetPersons(_ context.Context) ([]PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) CreatePerson(_ context.Context, _ PersonConfig) (*PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) UpdatePerson(_ context.Context, _ string, _ PersonConfig) (*PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) DeletePerson(_ context.Context, _ string) error {
	return nil
}

func (m *mockClientForPool) GetTags(_ context.Context) ([]TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) CreateTag(_ context.Context, _ TagConfig) (*TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) UpdateTag(_ context.Context, _ string, _ TagConfig) (*TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) DeleteTag(_ context.Context, _ string) error {
	return nil
}

func (m *mockClientForPool) RemoveEntityRegistryEntry(_ context.Context, _ string) error {
	return nil
}
func (m *mockClientForPool) UpdateEntityRegistryEntry(_ context.Context, _ string, _ EntityRegistryUpdateConfig) (*EntityRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) RemoveDeviceConfigEntry(_ context.Context, _, _ string) error {
	return nil
}
func (m *mockClientForPool) UpdateDeviceRegistryEntry(_ context.Context, _ string, _ DeviceRegistryUpdateConfig) (*DeviceRegistryEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) SignPath(_ context.Context, _ string, _ int) (string, error) {
	return "", nil
}
func (m *mockClientForPool) GetCameraStream(_ context.Context, _ string) (*StreamInfo, error) {
	return nil, nil
}
func (m *mockClientForPool) BrowseMedia(_ context.Context, _ string) (*MediaBrowseResult, error) {
	return nil, nil
}
func (m *mockClientForPool) GetLovelaceConfig(_ context.Context, _ string) (map[string]any, error) {
	return nil, nil
}

func (m *mockClientForPool) SaveLovelaceConfig(_ context.Context, _ string, _ map[string]any) error {
	return nil
}

func (m *mockClientForPool) ListDashboards(_ context.Context) ([]DashboardEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) CreateDashboard(_ context.Context, _ DashboardConfig) (*DashboardEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) UpdateDashboard(_ context.Context, _ string, _ DashboardConfig) (*DashboardEntry, error) {
	return nil, nil
}

func (m *mockClientForPool) DeleteDashboard(_ context.Context, _ string) error {
	return nil
}
func (m *mockClientForPool) GetStatistics(_ context.Context, _ []string, _ string, _, _ time.Time) ([]StatisticsResult, error) {
	return nil, nil
}
func (m *mockClientForPool) GetTriggersForTarget(_ context.Context, _ Target, _ *bool) ([]string, error) {
	return nil, nil
}
func (m *mockClientForPool) GetConditionsForTarget(_ context.Context, _ Target, _ *bool) ([]string, error) {
	return nil, nil
}
func (m *mockClientForPool) GetServicesForTarget(_ context.Context, _ Target, _ *bool) ([]string, error) {
	return nil, nil
}
func (m *mockClientForPool) ExtractFromTarget(_ context.Context, _ Target, _ *bool) (*ExtractFromTargetResult, error) {
	return nil, nil
}
func (m *mockClientForPool) GetHelperConfig(_ context.Context, _, _ string) (map[string]any, error) {
	return nil, nil
}
func (m *mockClientForPool) GetServices(_ context.Context) ([]Service, error) { return nil, nil }
func (m *mockClientForPool) GetConfig(_ context.Context) (*Config, error)     { return nil, nil }
func (m *mockClientForPool) RenderTemplate(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (m *mockClientForPool) GetLogbook(_ context.Context, _, _ string, _ []string) ([]LogbookEntry, error) {
	return nil, nil
}
func (m *mockClientForPool) GetSystemLog(context.Context) ([]SystemLogEntry, error)  { return nil, nil }
func (m *mockClientForPool) ClearSystemLog(context.Context) error                    { return nil }
func (m *mockClientForPool) ListRepairIssues(context.Context) ([]RepairIssue, error) { return nil, nil }
func (m *mockClientForPool) GetTranslations(context.Context, string, string, []string) (map[string]string, error) {
	return nil, nil
}
func (m *mockClientForPool) CheckConfig(_ context.Context) (*ConfigCheckResult, error) {
	return nil, nil
}
func (m *mockClientForPool) GetConfigEntries(_ context.Context, _ string) ([]ConfigEntryFull, error) {
	return nil, nil
}
func (m *mockClientForPool) GetConfigEntry(_ context.Context, _ string) (*ConfigEntryFull, error) {
	return nil, nil
}

func (m *mockClientForPool) GetConfigEntryOptions(context.Context, string) (map[string]any, error) {
	return map[string]any{}, nil
}

func (m *mockClientForPool) DeleteConfigEntry(_ context.Context, _ string) (bool, error) {
	return false, nil
}

func (m *mockClientForPool) SendHACSCommand(_ context.Context, _ string, _ map[string]any) (any, error) {
	return nil, nil
}

// Ensure mockClientForPool implements Client and ClientCloser.
var (
	_ Client       = (*mockClientForPool)(nil)
	_ ClientCloser = (*mockClientForPool)(nil)
)

func TestIsClientConnected_Function(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		client    Client
		wantValue bool
	}{
		{
			name:      "connected client",
			client:    &mockClientForPool{connected: true},
			wantValue: true,
		},
		{
			name:      "disconnected client",
			client:    &mockClientForPool{connected: false},
			wantValue: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := isClientConnected(tt.client)
			if result != tt.wantValue {
				t.Errorf("isClientConnected() = %v, want %v", result, tt.wantValue)
			}
		})
	}
}

func TestClientPool_CleanupIdleClients(t *testing.T) {
	t.Parallel()

	// Create pool with very short idle timeout
	pool := NewClientPool("http://localhost:8123", 50*time.Millisecond)
	defer pool.Close()

	// Manually add mock clients to the pool
	pool.mu.Lock()
	pool.clients["token1"] = &pooledClient{
		client:   &mockClientForPool{connected: true},
		lastUsed: time.Now().Add(-100 * time.Millisecond), // Already idle
	}
	pool.clients["token2"] = &pooledClient{
		client:   &mockClientForPool{connected: true},
		lastUsed: time.Now(), // Recently used
	}
	pool.mu.Unlock()

	// Verify initial state
	if pool.Size() != 2 {
		t.Fatalf("Expected 2 clients, got %d", pool.Size())
	}

	// Manually trigger cleanup
	pool.cleanupIdleClients()

	// Only token2 should remain (token1 was idle)
	if pool.Size() != 1 {
		t.Errorf("Expected 1 client after cleanup, got %d", pool.Size())
	}

	pool.mu.RLock()
	_, token1Exists := pool.clients["token1"]
	_, token2Exists := pool.clients["token2"]
	pool.mu.RUnlock()

	if token1Exists {
		t.Error("token1 should have been cleaned up")
	}
	if !token2Exists {
		t.Error("token2 should still exist")
	}
}

func TestClientPool_CleanupLoop_Stops(t *testing.T) {
	t.Parallel()

	// Create pool with short idle timeout for faster test
	pool := NewClientPool("http://localhost:8123", 100*time.Millisecond)

	// Close the pool and verify cleanup loop stops
	err := pool.Close()
	if err != nil {
		t.Errorf("Close returned error: %v", err)
	}

	// Closing again should be safe (channel already closed)
	// This tests that the cleanup loop has stopped
	// The wg.Wait() in Close() ensures the goroutine has finished
}

func TestClientPool_Close_ClosesAllClients(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", 30*time.Minute)

	// Manually add mock clients
	mockClient1 := &mockClientForPool{connected: true}
	mockClient2 := &mockClientForPool{connected: true}

	pool.mu.Lock()
	pool.clients["token1"] = &pooledClient{
		client:   mockClient1,
		lastUsed: time.Now(),
	}
	pool.clients["token2"] = &pooledClient{
		client:   mockClient2,
		lastUsed: time.Now(),
	}
	pool.mu.Unlock()

	if pool.Size() != 2 {
		t.Fatalf("Expected 2 clients, got %d", pool.Size())
	}

	err := pool.Close()
	if err != nil {
		t.Errorf("Close returned error: %v", err)
	}

	// Pool should be empty
	if pool.Size() != 0 {
		t.Errorf("Expected 0 clients after close, got %d", pool.Size())
	}

	// Both clients should have been closed
	if !mockClient1.closed.Load() {
		t.Error("mockClient1 was not closed")
	}
	if !mockClient2.closed.Load() {
		t.Error("mockClient2 was not closed")
	}
}

func TestClientPool_GetOrCreate_ReuseExistingClient(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	// Manually add a mock client
	mockClient := &mockClientForPool{connected: true}
	pool.mu.Lock()
	pool.clients["existing-token"] = &pooledClient{
		client:   mockClient,
		lastUsed: time.Now().Add(-5 * time.Minute), // Used 5 minutes ago
	}
	pool.mu.Unlock()

	ctx := context.Background()
	client, err := pool.GetOrCreate(ctx, "existing-token")

	if err != nil {
		t.Fatalf("GetOrCreate returned error: %v", err)
	}

	// Should return the existing client
	if client != mockClient {
		t.Error("Expected existing client to be returned")
	}

	// lastUsed should be updated
	pool.mu.RLock()
	pc := pool.clients["existing-token"]
	pool.mu.RUnlock()

	if time.Since(pc.lastUsed) > time.Second {
		t.Error("lastUsed was not updated")
	}
}

func TestClientPool_GetOrCreate_RemovesDisconnectedClient(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", 30*time.Minute)
	defer pool.Close()

	// Add a disconnected client
	disconnectedClient := &mockClientForPool{connected: false}
	pool.mu.Lock()
	pool.clients["test-token"] = &pooledClient{
		client:   disconnectedClient,
		lastUsed: time.Now(),
	}
	pool.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	// This should detect the disconnected client and try to create a new one
	// (which will fail due to invalid URL, but the disconnected client should be removed)
	_, _ = pool.GetOrCreate(ctx, "test-token")

	// The disconnected client should have been closed (in the background)
	pool.pending.Wait()
	if !disconnectedClient.closed.Load() {
		t.Error("Disconnected client should have been closed")
	}
}

// usabilityClientForPool is a pool mock that is not connected but reports
// whether it is still usable (e.g. mid-reconnect), like WSClient.IsUsable.
type usabilityClientForPool struct {
	mockClientForPool
	usable bool
}

func (m *usabilityClientForPool) IsUsable() bool { return m.usable }

func TestClientPool_DoesNotEvictReconnectingClient(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://127.0.0.1:1", time.Minute)
	defer pool.Close()

	// Not connected, but usable: the client is reconnecting.
	reconnecting := &usabilityClientForPool{mockClientForPool: mockClientForPool{connected: false}, usable: true}
	pool.mu.Lock()
	pool.clients["reconnecting-token"] = &pooledClient{client: reconnecting, lastUsed: time.Now()}
	pool.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	got, err := pool.GetOrCreate(ctx, "reconnecting-token")
	if err != nil {
		t.Fatalf("GetOrCreate returned error: %v", err)
	}
	if got != Client(reconnecting) {
		t.Error("GetOrCreate did not return the pooled reconnecting client")
	}
	if reconnecting.closed.Load() {
		t.Error("reconnecting client was closed, want it left alone")
	}
}

func TestClientPool_EvictsUnusableClient(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://127.0.0.1:1", time.Minute)
	defer pool.Close()

	unusable := &usabilityClientForPool{mockClientForPool: mockClientForPool{connected: false}, usable: false}
	pool.mu.Lock()
	pool.clients["unusable-token"] = &pooledClient{client: unusable, lastUsed: time.Now()}
	pool.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// The replacement dial to 127.0.0.1:1 fails, so an error is expected.
	if _, err := pool.GetOrCreate(ctx, "unusable-token"); err == nil {
		t.Fatal("GetOrCreate returned nil error, want dial failure")
	}
	pool.pending.Wait()
	if !unusable.closed.Load() {
		t.Error("unusable client was not closed")
	}
}

// TestClientPool_ClientOutlivesCreatingContext pins at pool level that a
// pooled client's lifetime is independent of the context that created it.
func TestClientPool_ClientOutlivesCreatingContext(t *testing.T) {
	t.Parallel()

	fake := newFakeHA(t)
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()

	ctx, cancel := context.WithCancel(context.Background())
	c1, err := pool.GetOrCreate(ctx, "token-outlives-ctx")
	if err != nil {
		cancel()
		t.Fatalf("first GetOrCreate failed: %v", err)
	}
	cancel()
	time.Sleep(50 * time.Millisecond)

	c2, err := pool.GetOrCreate(context.Background(), "token-outlives-ctx")
	if err != nil {
		t.Fatalf("second GetOrCreate failed: %v", err)
	}
	if c1 != c2 {
		t.Error("second GetOrCreate returned a different client, want the pooled one")
	}
	checker, ok := c2.(interface{ IsConnected() bool })
	if !ok {
		t.Fatal("pooled client does not implement IsConnected")
	}
	if !checker.IsConnected() {
		t.Error("pooled client is not connected after the creating context was canceled")
	}
	if got := fake.conns.Load(); got != 1 {
		t.Errorf("fake HA saw %d connections, want 1", got)
	}
}

// TestClientPool_RebuildsClientAfterAuthFailure pins that a pooled client
// whose reconnect is rejected with auth_invalid becomes unusable, so the next
// GetOrCreate for the same token closes it and builds a new, working client.
func TestClientPool_RebuildsClientAfterAuthFailure(t *testing.T) {
	t.Parallel()

	// Auth attempt 1 = first client, 2 = its reconnect (rejected), 3 = rebuild.
	fake := newFakeHA(t, withAuthInvalidOnAttempt(2))
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()

	const token = "token-auth-rebuild"
	c1, err := pool.GetOrCreate(context.Background(), token)
	if err != nil {
		t.Fatalf("first GetOrCreate failed: %v", err)
	}
	old, ok := c1.(*HybridClientCloser)
	if !ok {
		t.Fatalf("pooled client is %T, want *HybridClientCloser", c1)
	}

	fake.dropAll()

	// The pool's default reconnect backoff starts at 1s.
	if !waitFor(5*time.Second, func() bool { return fake.authAttempts.Load() >= 2 && !old.wsClient.IsUsable() }) {
		t.Fatalf("old client still usable after auth_invalid (authAttempts=%d)", fake.authAttempts.Load())
	}

	c2, err := pool.GetOrCreate(context.Background(), token)
	if err != nil {
		t.Fatalf("GetOrCreate after auth failure = %v, want a rebuilt client", err)
	}
	if c2 == c1 {
		t.Fatal("GetOrCreate returned the unusable client, want a new one")
	}
	if old.wsClient.lifeCtx.Err() == nil {
		t.Error("old client was not closed by the pool")
	}
	rebuilt, ok := c2.(*HybridClientCloser)
	if !ok {
		t.Fatalf("rebuilt client is %T, want *HybridClientCloser", c2)
	}
	if _, err := rebuilt.wsClient.SendCommand(context.Background(), "test/echo", nil); err != nil {
		t.Errorf("command on rebuilt client = %v, want success", err)
	}
	if got := fake.authAttempts.Load(); got != 3 {
		t.Errorf("authAttempts = %d, want 3", got)
	}
	if got := fake.conns.Load(); got != 2 {
		t.Errorf("fake.conns (authenticated) = %d, want 2", got)
	}
}

func TestClientPool_CleanupIdleClients_AllIdle(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", 10*time.Millisecond)
	defer pool.Close()

	// Add all idle clients
	pool.mu.Lock()
	pool.clients["token1"] = &pooledClient{
		client:   &mockClientForPool{connected: true},
		lastUsed: time.Now().Add(-100 * time.Millisecond),
	}
	pool.clients["token2"] = &pooledClient{
		client:   &mockClientForPool{connected: true},
		lastUsed: time.Now().Add(-100 * time.Millisecond),
	}
	pool.mu.Unlock()

	pool.cleanupIdleClients()

	if pool.Size() != 0 {
		t.Errorf("Expected 0 clients after cleanup, got %d", pool.Size())
	}
}

func TestClientPool_CleanupIdleClients_NoneIdle(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", 1*time.Hour)
	defer pool.Close()

	// Add recently used clients
	pool.mu.Lock()
	pool.clients["token1"] = &pooledClient{
		client:   &mockClientForPool{connected: true},
		lastUsed: time.Now(),
	}
	pool.clients["token2"] = &pooledClient{
		client:   &mockClientForPool{connected: true},
		lastUsed: time.Now(),
	}
	pool.mu.Unlock()

	pool.cleanupIdleClients()

	if pool.Size() != 2 {
		t.Errorf("Expected 2 clients after cleanup (none idle), got %d", pool.Size())
	}
}

func TestClientPool_EvictLRU_WhenFull(t *testing.T) {
	t.Parallel()

	pool := NewClientPoolWithFullConfig("http://localhost:8123", 30*time.Minute, 2, nil, nil, nil)
	defer pool.Close()

	oldest := &mockClientForPool{connected: true}
	newer := &mockClientForPool{connected: true}

	// Seed the pool at capacity: oldest was used first (earlier timestamp)
	pool.mu.Lock()
	pool.clients["token-oldest"] = &pooledClient{
		client:   oldest,
		lastUsed: time.Now().Add(-10 * time.Minute),
	}
	pool.clients["token-newer"] = &pooledClient{
		client:   newer,
		lastUsed: time.Now().Add(-1 * time.Minute),
	}
	pool.mu.Unlock()

	if pool.Size() != 2 {
		t.Fatalf("expected pool size 2 before eviction, got %d", pool.Size())
	}

	// Trigger eviction directly (called under write lock — acquire it here to match production path)
	pool.mu.Lock()
	victim, _ := pool.evictLRU()
	pool.mu.Unlock()

	// Pool should now have 1 entry; the oldest is returned, not closed (the
	// caller closes it outside the lock)
	if pool.Size() != 1 {
		t.Errorf("expected pool size 1 after eviction, got %d", pool.Size())
	}
	if victim != Client(oldest) {
		t.Errorf("evictLRU() returned %v, want the oldest client", victim)
	}
	if oldest.closed.Load() {
		t.Error("evictLRU closed the victim, want it left to the caller")
	}
	pool.mu.RLock()
	_, oldestStillPresent := pool.clients["token-oldest"]
	_, newerStillPresent := pool.clients["token-newer"]
	pool.mu.RUnlock()

	if oldestStillPresent {
		t.Error("token-oldest should have been evicted")
	}
	if !newerStillPresent {
		t.Error("token-newer should still be in the pool")
	}
}

func TestClientPool_MaxSize_EnforcedOnInsert(t *testing.T) {
	t.Parallel()

	pool := NewClientPoolWithFullConfig("http://localhost:8123", 30*time.Minute, 2, nil, nil, nil)
	defer pool.Close()

	c1 := &mockClientForPool{connected: true}
	c2 := &mockClientForPool{connected: true}
	c3 := &mockClientForPool{connected: true}

	pool.mu.Lock()
	pool.clients["t1"] = &pooledClient{client: c1, lastUsed: time.Now().Add(-5 * time.Minute)}
	pool.clients["t2"] = &pooledClient{client: c2, lastUsed: time.Now().Add(-1 * time.Minute)}
	pool.mu.Unlock()

	// Insert c3: pool is at maxSize=2, so eviction must happen before insert
	var victim Client
	pool.mu.Lock()
	if pool.maxSize > 0 && len(pool.clients) >= pool.maxSize {
		victim, _ = pool.evictLRU()
	}
	pool.clients["t3"] = &pooledClient{client: c3, lastUsed: time.Now()}
	pool.mu.Unlock()

	if pool.Size() != 2 {
		t.Errorf("expected pool size 2 after capped insert, got %d", pool.Size())
	}
	if victim != Client(c1) {
		t.Errorf("evicted %v, want c1 (oldest/LRU)", victim)
	}
	pool.mu.RLock()
	_, t3present := pool.clients["t3"]
	pool.mu.RUnlock()
	if !t3present {
		t.Error("expected t3 to be present after insert")
	}
}

// TestClientPool_SlowDialDoesNotBlockOtherTokens pins that a slow dial for one
// token does not hold the pool lock: another token connects meanwhile.
func TestClientPool_SlowDialDoesNotBlockOtherTokens(t *testing.T) {
	t.Parallel()

	const slowToken, fastToken = "token-slow-dial", "token-fast-dial"
	fake := newFakeHA(t, withAuthDelay(slowToken, time.Second))
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()

	slowErr := make(chan error, 1)
	go func() {
		_, err := pool.GetOrCreate(context.Background(), slowToken)
		slowErr <- err
	}()
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	if _, err := pool.GetOrCreate(context.Background(), fastToken); err != nil {
		t.Fatalf("GetOrCreate(fast) error = %v", err)
	}
	if elapsed := time.Since(start); elapsed >= 300*time.Millisecond {
		t.Errorf("GetOrCreate(fast) took %v behind a slow dial, want < 300ms", elapsed)
	}
	if err := <-slowErr; err != nil {
		t.Errorf("GetOrCreate(slow) error = %v", err)
	}
}

// TestClientPool_WaiterHonorsOwnDeadline pins that a caller waiting on another
// caller's dial for the same token gives up at its own deadline.
func TestClientPool_WaiterHonorsOwnDeadline(t *testing.T) {
	t.Parallel()

	const token = "token-waiter-deadline"
	fake := newFakeHA(t, withAuthDelay(token, time.Second))
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()

	firstErr := make(chan error, 1)
	go func() {
		_, err := pool.GetOrCreate(context.Background(), token)
		firstErr <- err
	}()
	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := pool.GetOrCreate(ctx, token)
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiter error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed >= 300*time.Millisecond {
		t.Errorf("waiter returned after %v, want < 300ms", elapsed)
	}
	if err := <-firstErr; err != nil {
		t.Errorf("first caller error = %v, want success", err)
	}
}

// TestClientPool_ConcurrentSameTokenDialsOnce pins that concurrent callers for
// one token share a single dial and get the same client.
func TestClientPool_ConcurrentSameTokenDialsOnce(t *testing.T) {
	t.Parallel()

	const token = "token-dial-once"
	fake := newFakeHA(t, withAuthDelay(token, 100*time.Millisecond))
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()

	const callers = 10
	clients := make([]Client, callers)
	errs := make([]error, callers)
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startGate
			clients[i], errs[i] = pool.GetOrCreate(context.Background(), token)
		}()
	}
	close(startGate)
	wg.Wait()

	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d error = %v", i, errs[i])
		}
		if clients[i] != clients[0] {
			t.Errorf("caller %d got a different client than caller 0", i)
		}
	}
	if got := fake.authAttempts.Load(); got != 1 {
		t.Errorf("auth handshakes = %d, want 1", got)
	}
}

// TestClientPool_CancelledFirstCallerStillPools pins that a dial whose first
// caller gave up still completes and is pooled for the next caller.
func TestClientPool_CancelledFirstCallerStillPools(t *testing.T) {
	t.Parallel()

	const token = "token-canceled-first"
	fake := newFakeHA(t, withAuthDelay(token, 300*time.Millisecond))
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()

	ctx, cancel := context.WithCancel(context.Background())
	stop := time.AfterFunc(50*time.Millisecond, cancel)
	defer stop.Stop()
	if _, err := pool.GetOrCreate(ctx, token); !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller error = %v, want context.Canceled", err)
	}

	time.Sleep(500 * time.Millisecond)
	if got := pool.Size(); got != 1 {
		t.Fatalf("pool size after the abandoned dial = %d, want 1", got)
	}
	if _, err := pool.GetOrCreate(context.Background(), token); err != nil {
		t.Fatalf("next GetOrCreate error = %v", err)
	}
	if got := fake.authAttempts.Load(); got != 1 {
		t.Errorf("auth handshakes = %d, want 1 (the pooled client reused)", got)
	}
}

// TestClientPool_CloseDuringConnect_CancelsDelayedDial pins that Close cuts a
// dial still waiting on a delayed auth reply (no client is pooled, none is left
// open), and that the pool refuses new clients after Close.
func TestClientPool_CloseDuringConnect_CancelsDelayedDial(t *testing.T) {
	t.Parallel()

	const token = "token-close-during-connect"
	fake := newFakeHA(t, withAuthDelay(token, 300*time.Millisecond))
	pool := NewClientPool(fake.URL, time.Minute)

	dialErr := make(chan error, 1)
	go func() {
		_, err := pool.GetOrCreate(context.Background(), token)
		dialErr <- err
	}()
	time.Sleep(50 * time.Millisecond)

	if err := pool.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
	select {
	case err := <-dialErr:
		if !errors.Is(err, errPoolClosed) {
			t.Errorf("in-flight GetOrCreate error = %v, want errPoolClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight GetOrCreate did not return")
	}

	if got := pool.Size(); got != 0 {
		t.Errorf("pool size after Close = %d, want 0", got)
	}
	if got := fake.authAttempts.Load(); got != 1 {
		t.Errorf("auth handshakes = %d, want 1 (the delayed dial reached auth before Close cut it)", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for fake.activeConns() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := fake.activeConns(); got != 0 {
		t.Errorf("server still sees %d open connection(s), want the canceled dial's connection closed", got)
	}

	if _, err := pool.GetOrCreate(context.Background(), "token-after-close"); !errors.Is(err, errPoolClosed) {
		t.Errorf("GetOrCreate after Close error = %v, want errPoolClosed", err)
	}
}

// TestClientPool_ConnectReplacesExistingEntry pins how connect treats an
// entry another dial inserted for the same token while this dial ran: an
// unusable entry is closed and replaced without evicting an unrelated client
// from a full pool, and a usable entry wins over the new client, which is
// closed.
func TestClientPool_ConnectReplacesExistingEntry(t *testing.T) {
	t.Parallel()

	t.Run("unusable entry closed and replaced", func(t *testing.T) {
		t.Parallel()

		const token = "token-connect-unusable"
		fake := newFakeHA(t)
		pool := NewClientPoolWithFullConfig(fake.URL, time.Minute, 2, nil, nil, nil)
		defer pool.Close()

		other := &mockClientForPool{connected: true}
		stale := &usabilityClientForPool{mockClientForPool: mockClientForPool{connected: false}, usable: false}
		pool.mu.Lock()
		// other is the LRU entry, so a wrong eviction would pick it.
		pool.clients["token-connect-other"] = &pooledClient{client: other, lastUsed: time.Now().Add(-10 * time.Minute)}
		pool.clients[token] = &pooledClient{client: stale, lastUsed: time.Now()}
		pool.mu.Unlock()

		got, err := pool.connect(context.Background(), token)
		if err != nil {
			t.Fatalf("connect() error = %v", err)
		}
		if got == Client(stale) {
			t.Fatal("connect() returned the unusable entry, want the new client")
		}
		pool.pending.Wait()
		if !stale.closed.Load() {
			t.Error("unusable entry was not closed")
		}
		if other.closed.Load() {
			t.Error("unrelated client was evicted, want it left alone")
		}
		pool.mu.RLock()
		pc, tokenPresent := pool.clients[token]
		_, otherPresent := pool.clients["token-connect-other"]
		size := len(pool.clients)
		pool.mu.RUnlock()
		if !tokenPresent || pc.client != got {
			t.Error("new client is not pooled under its token")
		}
		if !otherPresent {
			t.Error("unrelated client is no longer pooled")
		}
		if size != 2 {
			t.Errorf("pool size = %d, want 2", size)
		}
	})

	t.Run("usable entry kept and new client closed", func(t *testing.T) {
		t.Parallel()

		const token = "token-connect-usable"
		fake := newFakeHA(t)
		pool := NewClientPool(fake.URL, time.Minute)
		defer pool.Close()

		existing := &mockClientForPool{connected: true}
		pool.mu.Lock()
		pool.clients[token] = &pooledClient{client: existing, lastUsed: time.Now().Add(-time.Minute)}
		pool.mu.Unlock()

		got, err := pool.connect(context.Background(), token)
		if err != nil {
			t.Fatalf("connect() error = %v", err)
		}
		if got != Client(existing) {
			t.Error("connect() did not return the existing usable client")
		}
		if existing.closed.Load() {
			t.Error("existing usable client was closed")
		}
		if got := pool.Size(); got != 1 {
			t.Errorf("pool size = %d, want 1", got)
		}
		if got := fake.authAttempts.Load(); got != 1 {
			t.Errorf("auth handshakes = %d, want 1 (the new client dialed)", got)
		}
		deadline := time.Now().Add(2 * time.Second)
		for fake.activeConns() > 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := fake.activeConns(); got != 0 {
			t.Errorf("server still sees %d open connection(s), want the new client closed", got)
		}
	})
}

// gatedPoolMock returns a mock whose Close blocks until release is called,
// standing in for a slow close handshake, and registers release at test
// cleanup. Callers that defer pool.Close() must also defer release after it
// (defers run before t.Cleanup), or Close waits on the gate forever.
func gatedPoolMock(t *testing.T, connected bool) (*mockClientForPool, func()) {
	t.Helper()
	m := &mockClientForPool{connected: connected, closeGate: make(chan struct{})}
	var once sync.Once
	release := func() { once.Do(func() { close(m.closeGate) }) }
	t.Cleanup(release)
	return m, release
}

// TestClientPool_EvictionDoesNotWaitForCloseHandshake pins that evicting the
// LRU client to make room does not hold the pool lock for its close: the new
// client is returned at once, and other tokens are served while the evicted
// client is still closing.
func TestClientPool_EvictionDoesNotWaitForCloseHandshake(t *testing.T) {
	t.Parallel()

	fake := newFakeHA(t)
	pool := NewClientPoolWithFullConfig(fake.URL, time.Minute, 2, nil, nil, nil)
	defer pool.Close()
	old, release := gatedPoolMock(t, true)
	defer release()
	hot := &mockClientForPool{connected: true}

	pool.mu.Lock()
	pool.clients["token-evict-old"] = &pooledClient{client: old, lastUsed: time.Now().Add(-10 * time.Minute)}
	pool.clients["token-evict-hot"] = &pooledClient{client: hot, lastUsed: time.Now()}
	pool.mu.Unlock()

	newDone := make(chan error, 1)
	go func() {
		_, err := pool.GetOrCreate(context.Background(), "token-evict-new")
		newDone <- err
	}()
	select {
	case err := <-newDone:
		if err != nil {
			t.Fatalf("GetOrCreate(new) error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("GetOrCreate(new) did not return within 1s while the evicted client was closing")
	}

	hotDone := make(chan Client, 1)
	go func() {
		c, _ := pool.GetOrCreate(context.Background(), "token-evict-hot")
		hotDone <- c
	}()
	select {
	case got := <-hotDone:
		if got != Client(hot) {
			t.Error("GetOrCreate(hot) did not return the pooled hot client")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("GetOrCreate(hot) blocked behind the evicted client's close")
	}
	release()
	pool.pending.Wait()
	if !old.closed.Load() {
		t.Error("evicted client was not closed")
	}
}

// TestClientPool_UnusableEntryClosedInBackground pins that a lookup that finds
// an unusable entry does not wait for its close before dialing a new client.
func TestClientPool_UnusableEntryClosedInBackground(t *testing.T) {
	t.Parallel()

	const token = "token-unusable-background"
	fake := newFakeHA(t)
	pool := NewClientPool(fake.URL, time.Minute)
	defer pool.Close()
	stale, release := gatedPoolMock(t, false)
	defer release()

	pool.mu.Lock()
	pool.clients[token] = &pooledClient{client: stale, lastUsed: time.Now()}
	pool.mu.Unlock()

	type result struct {
		client Client
		err    error
	}
	done := make(chan result, 1)
	go func() {
		c, err := pool.GetOrCreate(context.Background(), token)
		done <- result{c, err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("GetOrCreate error = %v", got.err)
		}
		if got.client == nil || got.client == Client(stale) {
			t.Errorf("GetOrCreate returned %v, want a fresh client", got.client)
		}
	case <-time.After(time.Second):
		t.Fatal("GetOrCreate did not return within 1s while the unusable entry was closing")
	}

	release()
	pool.pending.Wait()
	if !stale.closed.Load() {
		t.Error("unusable entry was not closed")
	}
}

// TestClientPool_IdleCleanupDoesNotHoldLock pins that idle cleanup unlinks the
// idle clients without waiting for their close handshakes.
func TestClientPool_IdleCleanupDoesNotHoldLock(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", time.Hour)
	defer pool.Close()
	idle, release := gatedPoolMock(t, true)
	defer release()

	pool.mu.Lock()
	pool.clients["token-idle-gated"] = &pooledClient{client: idle, lastUsed: time.Now().Add(-2 * time.Hour)}
	pool.mu.Unlock()

	done := make(chan struct{})
	go func() {
		pool.cleanupIdleClients()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("cleanupIdleClients blocked on the idle client's close")
	}
	if got := pool.Size(); got != 0 {
		t.Errorf("pool size after cleanup = %d, want 0", got)
	}

	release()
	pool.pending.Wait()
	if !idle.closed.Load() {
		t.Error("idle client was not closed")
	}
}

// TestClientPool_CloseWaitsForBackgroundCloses pins that Close returns only
// after every background close has finished, and that a background close
// error is logged, not returned by Close.
func TestClientPool_CloseWaitsForBackgroundCloses(t *testing.T) {
	t.Parallel()

	pool := NewClientPool("http://localhost:8123", time.Hour)
	idle, release := gatedPoolMock(t, true)
	idle.closeErr = errors.New("close handshake failed")

	pool.mu.Lock()
	pool.clients["token-close-waits"] = &pooledClient{client: idle, lastUsed: time.Now().Add(-2 * time.Hour)}
	pool.mu.Unlock()

	cleanupDone := make(chan struct{})
	go func() {
		pool.cleanupIdleClients()
		close(cleanupDone)
	}()
	select {
	case <-cleanupDone:
	case <-time.After(time.Second):
		release()
		t.Fatal("cleanupIdleClients blocked on the idle client's close")
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- pool.Close() }()
	select {
	case err := <-closeDone:
		t.Fatalf("Close() returned (err = %v) while a background close was still running", err)
	case <-time.After(100 * time.Millisecond):
	}

	release()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Errorf("Close() error = %v, want nil (background close errors are only logged)", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close() did not return within 1s after the background close finished")
	}
	if !idle.closed.Load() {
		t.Error("idle client was not closed")
	}
}

// TestClientPool_CloseCancelsInFlightDial pins that Close cuts a dial still in
// its auth handshake instead of leaving it to poolConnectBound: Close returns
// promptly, the waiter gets errPoolClosed (not context.Canceled), and the
// dial's socket is closed.
func TestClientPool_CloseCancelsInFlightDial(t *testing.T) {
	t.Parallel()

	const token = "token-close-cancels-dial"
	fake := newFakeHA(t, withAuthHang(token))
	pool := NewClientPool(fake.URL, time.Minute)

	dialErr := make(chan error, 1)
	go func() {
		_, err := pool.GetOrCreate(context.Background(), token)
		dialErr <- err
	}()
	if !waitFor(2*time.Second, func() bool { return fake.authAttempts.Load() == 1 }) {
		t.Fatalf("dial did not reach the auth handshake (authAttempts=%d)", fake.authAttempts.Load())
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- pool.Close() }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Errorf("Close() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close() did not return within 2s while a dial hung in its auth handshake")
	}
	select {
	case err := <-dialErr:
		if !errors.Is(err, errPoolClosed) {
			t.Errorf("in-flight GetOrCreate error = %v, want errPoolClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight GetOrCreate did not return within 2s of Close")
	}
	if !waitFor(time.Second, func() bool { return fake.activeConns() == 0 }) {
		t.Errorf("server still sees %d open connection(s), want the canceled dial's socket closed", fake.activeConns())
	}
}

// TestClientPool_CloseJoinsErrors pins that Close reports the close error of
// every client it took from the pool, not only the last one.
func TestClientPool_CloseJoinsErrors(t *testing.T) {
	t.Parallel()

	errA := errors.New("close a failed")
	errB := errors.New("close b failed")
	pool := NewClientPool("http://localhost:8123", time.Hour)
	pool.mu.Lock()
	pool.clients["token-join-a"] = &pooledClient{client: &mockClientForPool{connected: true, closeErr: errA}, lastUsed: time.Now()}
	pool.clients["token-join-b"] = &pooledClient{client: &mockClientForPool{connected: true, closeErr: errB}, lastUsed: time.Now()}
	pool.mu.Unlock()

	err := pool.Close()
	if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Errorf("Close() error = %v, want both %v and %v", err, errA, errB)
	}
}

// TestClientPool_ConcurrentGetOrCreateAndClose runs GetOrCreate on several
// tokens while Close runs (meant for -race): every caller ends with
// errPoolClosed, nothing stays pooled, and no socket outlives Close.
func TestClientPool_ConcurrentGetOrCreateAndClose(t *testing.T) {
	t.Parallel()

	fake := newFakeHA(t)
	pool := NewClientPool(fake.URL, time.Minute)
	tokens := []string{"token-race-1", "token-race-2", "token-race-3", "token-race-4", "token-race-5"}

	var wg sync.WaitGroup
	for i := range 20 {
		token := tokens[i%len(tokens)]
		wg.Go(func() {
			for {
				_, err := pool.GetOrCreate(context.Background(), token)
				if errors.Is(err, errPoolClosed) {
					return
				}
				if err != nil {
					t.Errorf("GetOrCreate(%s) error = %v, want nil or errPoolClosed", token, err)
					return
				}
			}
		})
	}

	time.Sleep(50 * time.Millisecond)
	if err := pool.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("GetOrCreate callers did not all end within 2s of Close")
	}
	if got := pool.Size(); got != 0 {
		t.Errorf("pool size after Close = %d, want 0", got)
	}
	if !waitFor(2*time.Second, func() bool { return fake.activeConns() == 0 }) {
		t.Errorf("server still sees %d open connection(s) after Close", fake.activeConns())
	}
}
