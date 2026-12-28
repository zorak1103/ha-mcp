//nolint:revive // Mock client methods intentionally ignore ctx parameters for testing.
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

// mockClient implements Client interface for testing caching behavior.
type mockClient struct {
	servicesCallCount       int
	configCallCount         int
	entityRegistryCallCount int
	deviceRegistryCallCount int
	areaRegistryCallCount   int
	labelRegistryCallCount  int
	createAreaCallCount     int
	updateAreaCallCount     int
	deleteAreaCallCount     int
	createHelperCallCount   int
	deleteHelperCallCount   int
	mu                      sync.Mutex

	getConfigFileEntryFn func(ctx context.Context, domain, configID string) (json.RawMessage, bool, error)
	createHelperEntityFn func(ctx context.Context, helper HelperConfig) (string, error)
	getStateFn           func(ctx context.Context, entityID string) (*Entity, error)
}

func (m *mockClient) GetServices(ctx context.Context) ([]Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.servicesCallCount++
	return []Service{{Domain: "light"}}, nil
}

func (m *mockClient) GetConfig(ctx context.Context) (*Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.configCallCount++
	return &Config{Version: "2024.1.0"}, nil
}

func (m *mockClient) GetEntityRegistry(ctx context.Context) ([]EntityRegistryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entityRegistryCallCount++
	return []EntityRegistryEntry{{EntityID: "light.test"}}, nil
}

func (m *mockClient) GetEntityRegistryEntry(_ context.Context, entityID string) (*EntityRegistryEntry, error) {
	return &EntityRegistryEntry{EntityID: entityID}, nil
}

func (m *mockClient) GetDeviceRegistry(ctx context.Context) ([]DeviceRegistryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deviceRegistryCallCount++
	return []DeviceRegistryEntry{{ID: "device1"}}, nil
}

func (m *mockClient) GetAreaRegistry(ctx context.Context) ([]AreaRegistryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.areaRegistryCallCount++
	return []AreaRegistryEntry{{AreaID: "area1", Name: "Living Room"}}, nil
}

func (m *mockClient) CreateArea(ctx context.Context, config AreaConfig) (*AreaRegistryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createAreaCallCount++
	return &AreaRegistryEntry{AreaID: "area_new", Name: config.Name}, nil
}

func (m *mockClient) UpdateArea(ctx context.Context, areaID string, config AreaConfig) (*AreaRegistryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updateAreaCallCount++
	return &AreaRegistryEntry{AreaID: areaID, Name: config.Name}, nil
}

func (m *mockClient) DeleteArea(ctx context.Context, areaID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteAreaCallCount++
	return nil
}

func (m *mockClient) GetLabelRegistry(ctx context.Context) ([]LabelRegistryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.labelRegistryCallCount++
	return []LabelRegistryEntry{{LabelID: "test"}}, nil
}

func (m *mockClient) CreateLabel(ctx context.Context, config LabelConfig) (*LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) UpdateLabel(ctx context.Context, labelID string, config LabelConfig) (*LabelRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) DeleteLabel(ctx context.Context, labelID string) error {
	return nil
}

func (m *mockClient) GetFloorRegistry(_ context.Context) ([]FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) CreateFloor(_ context.Context, _ FloorConfig) (*FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) UpdateFloor(_ context.Context, _ string, _ FloorConfig) (*FloorRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) DeleteFloor(_ context.Context, _ string) error {
	return nil
}

func (m *mockClient) GetZones(_ context.Context) ([]ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) CreateZone(_ context.Context, _ ZoneConfig) (*ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) UpdateZone(_ context.Context, _ string, _ ZoneConfig) (*ZoneRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) DeleteZone(_ context.Context, _ string) error {
	return nil
}

func (m *mockClient) GetPersons(_ context.Context) ([]PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) CreatePerson(_ context.Context, _ PersonConfig) (*PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) UpdatePerson(_ context.Context, _ string, _ PersonConfig) (*PersonRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) DeletePerson(_ context.Context, _ string) error {
	return nil
}

func (m *mockClient) GetTags(_ context.Context) ([]TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) CreateTag(_ context.Context, _ TagConfig) (*TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) UpdateTag(_ context.Context, _ string, _ TagConfig) (*TagRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) DeleteTag(_ context.Context, _ string) error {
	return nil
}

func (m *mockClient) RemoveEntityRegistryEntry(ctx context.Context, entityID string) error {
	return nil
}

func (m *mockClient) UpdateEntityRegistryEntry(_ context.Context, _ string, _ EntityRegistryUpdateConfig) (*EntityRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) RemoveDeviceConfigEntry(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockClient) UpdateDeviceRegistryEntry(_ context.Context, _ string, _ DeviceRegistryUpdateConfig) (*DeviceRegistryEntry, error) {
	return nil, nil
}

func (m *mockClient) CreateHelper(ctx context.Context, helper HelperConfig) error {
	_, err := m.CreateHelperEntity(ctx, helper)
	return err
}

func (m *mockClient) CreateHelperEntity(ctx context.Context, helper HelperConfig) (string, error) {
	m.mu.Lock()
	m.createHelperCallCount++
	fn := m.createHelperEntityFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, helper)
	}
	return "", nil
}

func (m *mockClient) DeleteHelper(ctx context.Context, helperID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteHelperCallCount++
	return nil
}

// Stub implementations for remaining Client interface methods
func (m *mockClient) GetStates(ctx context.Context) ([]Entity, error) { return nil, nil }
func (m *mockClient) GetState(ctx context.Context, entityID string) (*Entity, error) {
	if m.getStateFn != nil {
		return m.getStateFn(ctx, entityID)
	}
	return nil, nil
}
func (m *mockClient) SetState(ctx context.Context, entityID string, state StateUpdate) (*Entity, error) {
	return nil, nil
}
func (m *mockClient) GetHistory(ctx context.Context, entityIDs []string, start, end time.Time, opts HistoryOptions) (map[string][]HistoryEntry, error) {
	return nil, nil
}
func (m *mockClient) ListAutomations(ctx context.Context) ([]Automation, error) { return nil, nil }
func (m *mockClient) GetAutomation(ctx context.Context, automationID string) (*Automation, error) {
	return nil, nil
}
func (m *mockClient) CreateAutomation(ctx context.Context, automation AutomationConfig) error {
	return nil
}
func (m *mockClient) UpdateAutomation(ctx context.Context, automationID string, automation AutomationConfig) error {
	return nil
}
func (m *mockClient) DeleteAutomation(ctx context.Context, automationID string) error { return nil }
func (m *mockClient) ToggleAutomation(ctx context.Context, entityID string, enabled bool) error {
	return nil
}
func (m *mockClient) ListHelpers(ctx context.Context) ([]Entity, error) { return nil, nil }
func (m *mockClient) UpdateHelper(ctx context.Context, helperID string, helper HelperConfig) error {
	return nil
}
func (m *mockClient) SetHelperValue(ctx context.Context, entityID string, value any) error {
	return nil
}
func (m *mockClient) ListScripts(ctx context.Context) ([]Entity, error) { return nil, nil }
func (m *mockClient) GetScript(ctx context.Context, scriptID string) (*Script, error) {
	return nil, nil
}
func (m *mockClient) GetScriptConfig(ctx context.Context, entityID string) (*ScriptConfig, error) {
	return nil, nil
}
func (m *mockClient) CreateScript(ctx context.Context, scriptID string, script ScriptConfig) error {
	return nil
}
func (m *mockClient) UpdateScript(ctx context.Context, scriptID string, script ScriptConfig) error {
	return nil
}
func (m *mockClient) DeleteScript(ctx context.Context, scriptID string) error { return nil }
func (m *mockClient) ListScenes(ctx context.Context) ([]Entity, error)        { return nil, nil }
func (m *mockClient) GetScene(ctx context.Context, sceneID string) (*Scene, error) {
	return nil, nil
}
func (m *mockClient) CreateScene(ctx context.Context, sceneID string, scene SceneConfig) error {
	return nil
}
func (m *mockClient) UpdateScene(ctx context.Context, sceneID string, scene SceneConfig) error {
	return nil
}
func (m *mockClient) DeleteScene(ctx context.Context, sceneID string) error { return nil }

func (m *mockClient) GetConfigFileEntry(ctx context.Context, domain, configID string) (json.RawMessage, bool, error) {
	if m.getConfigFileEntryFn != nil {
		return m.getConfigFileEntryFn(ctx, domain, configID)
	}
	return json.RawMessage("{}"), true, nil
}
func (m *mockClient) CallService(ctx context.Context, domain, service string, data map[string]any) ([]Entity, error) {
	return nil, nil
}
func (m *mockClient) CallServiceWithResponse(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error) {
	return nil, nil
}

func (m *mockClient) ListStatisticIDs(ctx context.Context, statisticType string) ([]StatisticMeta, error) {
	return nil, nil
}

func (m *mockClient) ValidateStatistics(ctx context.Context) (map[string][]StatisticValidationIssue, error) {
	return nil, nil
}

func (m *mockClient) ClearStatistics(ctx context.Context, statisticIDs []string) error {
	return nil
}
func (m *mockClient) GetCalendars(ctx context.Context) ([]CalendarEntry, error) {
	return nil, nil
}
func (m *mockClient) GetCalendarEvents(ctx context.Context, entityID, start, end string) ([]CalendarEvent, error) {
	return nil, nil
}
func (m *mockClient) GetCameraSnapshot(ctx context.Context, entityID string) ([]byte, string, error) {
	return nil, "", nil
}
func (m *mockClient) SignPath(ctx context.Context, path string, expires int) (string, error) {
	return "", nil
}
func (m *mockClient) GetCameraStream(ctx context.Context, entityID string) (*StreamInfo, error) {
	return nil, nil
}
func (m *mockClient) BrowseMedia(ctx context.Context, mediaContentID string) (*MediaBrowseResult, error) {
	return nil, nil
}
func (m *mockClient) GetLovelaceConfig(ctx context.Context, urlPath string) (map[string]any, error) {
	return nil, nil
}

func (m *mockClient) SaveLovelaceConfig(ctx context.Context, urlPath string, config map[string]any) error {
	return nil
}

func (m *mockClient) ListDashboards(ctx context.Context) ([]DashboardEntry, error) {
	return nil, nil
}

func (m *mockClient) CreateDashboard(ctx context.Context, config DashboardConfig) (*DashboardEntry, error) {
	return nil, nil
}

func (m *mockClient) UpdateDashboard(ctx context.Context, dashboardID string, config DashboardConfig) (*DashboardEntry, error) {
	return nil, nil
}

func (m *mockClient) DeleteDashboard(ctx context.Context, dashboardID string) error {
	return nil
}
func (m *mockClient) GetStatistics(ctx context.Context, statIDs []string, period string, start, end time.Time) ([]StatisticsResult, error) {
	return nil, nil
}
func (m *mockClient) GetTriggersForTarget(ctx context.Context, target Target, expandGroup *bool) ([]string, error) {
	return nil, nil
}
func (m *mockClient) GetConditionsForTarget(ctx context.Context, target Target, expandGroup *bool) ([]string, error) {
	return nil, nil
}
func (m *mockClient) GetServicesForTarget(ctx context.Context, target Target, expandGroup *bool) ([]string, error) {
	return nil, nil
}
func (m *mockClient) ExtractFromTarget(ctx context.Context, target Target, expandGroup *bool) (*ExtractFromTargetResult, error) {
	return nil, nil
}
func (m *mockClient) GetHelperConfig(ctx context.Context, platform, entityID string) (map[string]any, error) {
	return nil, nil
}
func (m *mockClient) RenderTemplate(ctx context.Context, template string) (string, error) {
	return "", nil
}
func (m *mockClient) GetLogbook(ctx context.Context, startTime, endTime string, entityIDs []string) ([]LogbookEntry, error) {
	return nil, nil
}
func (m *mockClient) GetSystemLog(context.Context) ([]SystemLogEntry, error)  { return nil, nil }
func (m *mockClient) ClearSystemLog(context.Context) error                    { return nil }
func (m *mockClient) ListRepairIssues(context.Context) ([]RepairIssue, error) { return nil, nil }
func (m *mockClient) GetTranslations(context.Context, string, string, []string) (map[string]string, error) {
	return nil, nil
}
func (m *mockClient) CheckConfig(ctx context.Context) (*ConfigCheckResult, error) { return nil, nil }
func (m *mockClient) GetConfigEntries(ctx context.Context, domain string) ([]ConfigEntryFull, error) {
	return nil, nil
}
func (m *mockClient) GetConfigEntry(ctx context.Context, entryID string) (*ConfigEntryFull, error) {
	return nil, nil
}

func (m *mockClient) GetConfigEntryOptions(context.Context, string) (map[string]any, error) {
	return map[string]any{}, nil
}

func (m *mockClient) DeleteConfigEntry(ctx context.Context, entryID string) (bool, error) {
	return false, nil
}

func (m *mockClient) SendHACSCommand(ctx context.Context, command string, data map[string]any) (any, error) {
	return nil, nil
}

// usableInnerClient exposes IsUsable (and IsConnected, to prove IsUsable wins).
type usableInnerClient struct {
	*mockClient
	usable bool
}

func (c *usableInnerClient) IsUsable() bool    { return c.usable }
func (c *usableInnerClient) IsConnected() bool { return !c.usable }

// connectedOnlyInnerClient exposes only IsConnected.
type connectedOnlyInnerClient struct {
	*mockClient
	connected bool
}

func (c *connectedOnlyInnerClient) IsConnected() bool { return c.connected }

func TestCachedClient_IsUsable_Delegates(t *testing.T) {
	t.Parallel()

	cfg := config.CacheConfig{Enabled: true}
	logger := logging.New(logging.LevelError)

	tests := []struct {
		name  string
		inner Client
		want  bool
	}{
		{"inner IsUsable true", &usableInnerClient{mockClient: &mockClient{}, usable: true}, true},
		{"inner IsUsable false", &usableInnerClient{mockClient: &mockClient{}, usable: false}, false},
		{"inner IsConnected only, true", &connectedOnlyInnerClient{mockClient: &mockClient{}, connected: true}, true},
		{"inner IsConnected only, false", &connectedOnlyInnerClient{mockClient: &mockClient{}, connected: false}, false},
		{"inner has neither", &mockClient{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cached, ok := NewCachedClient(tt.inner, cfg, logger).(*CachedClient)
			if !ok {
				t.Fatal("NewCachedClient did not return *CachedClient")
			}
			if got := cached.IsUsable(); got != tt.want {
				t.Errorf("IsUsable() = %v, want %v", got, tt.want)
			}
		})
	}
}

// waiterInnerClient exposes WaitForConnection and records the call.
type waiterInnerClient struct {
	*mockClient
	err    error
	calls  int
	gotCtx context.Context
}

func (c *waiterInnerClient) WaitForConnection(ctx context.Context) error {
	c.calls++
	c.gotCtx = ctx
	return c.err
}

type waitCtxKey struct{}

func TestCachedClient_WaitForConnection_DelegatesToInner(t *testing.T) {
	t.Parallel()

	cfg := config.CacheConfig{Enabled: true}
	logger := logging.New(logging.LevelError)
	wantErr := errors.New("reconnect timed out")

	inner := &waiterInnerClient{mockClient: &mockClient{}, err: wantErr}
	cached, ok := NewCachedClient(inner, cfg, logger).(*CachedClient)
	if !ok {
		t.Fatal("NewCachedClient did not return *CachedClient")
	}

	ctx := context.WithValue(context.Background(), waitCtxKey{}, "marker")
	if err := cached.WaitForConnection(ctx); !errors.Is(err, wantErr) {
		t.Errorf("WaitForConnection() = %v, want %v", err, wantErr)
	}
	if inner.calls != 1 {
		t.Errorf("inner WaitForConnection calls = %d, want 1", inner.calls)
	}
	if inner.gotCtx == nil || inner.gotCtx.Value(waitCtxKey{}) != "marker" {
		t.Error("inner WaitForConnection did not receive the caller's context")
	}

	inner.err = nil
	if err := cached.WaitForConnection(ctx); err != nil {
		t.Errorf("WaitForConnection() with nil inner error = %v, want nil", err)
	}
}

func TestCachedClient_GetState_PreservesErrEntityNotFound(t *testing.T) {
	t.Parallel()

	cfg := config.CacheConfig{Enabled: true}
	logger := logging.New(logging.LevelError)
	inner := &mockClient{getStateFn: func(_ context.Context, entityID string) (*Entity, error) {
		return nil, fmt.Errorf("%w: %s", ErrEntityNotFound, entityID)
	}}

	cached, ok := NewCachedClient(inner, cfg, logger).(*CachedClient)
	if !ok {
		t.Fatal("NewCachedClient did not return *CachedClient")
	}
	_, err := cached.GetState(context.Background(), "light.gone")
	if !errors.Is(err, ErrEntityNotFound) {
		t.Errorf("GetState() error = %v, want errors.Is ErrEntityNotFound", err)
	}
}

func TestCachedClient_WaitForConnection_InnerWithoutMethod(t *testing.T) {
	t.Parallel()

	cfg := config.CacheConfig{Enabled: true}
	logger := logging.New(logging.LevelError)

	cached, ok := NewCachedClient(&mockClient{}, cfg, logger).(*CachedClient)
	if !ok {
		t.Fatal("NewCachedClient did not return *CachedClient")
	}
	if err := cached.WaitForConnection(context.Background()); err != nil {
		t.Errorf("WaitForConnection() = %v, want nil", err)
	}
}

func TestCachedClient_CacheHit(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError) // Suppress logs during test
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// First call should hit the API
	_, err := client.GetServices(ctx)
	if err != nil {
		t.Fatalf("GetServices failed: %v", err)
	}
	if mock.servicesCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.servicesCallCount)
	}

	// Second call should use cache
	_, err = client.GetServices(ctx)
	if err != nil {
		t.Fatalf("GetServices failed: %v", err)
	}
	if mock.servicesCallCount != 1 {
		t.Errorf("Expected 1 API call (cached), got %d", mock.servicesCallCount)
	}
}

func TestCachedClient_CacheExpired(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  0, // Will use default but we'll manually expire
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	rawClient := NewCachedClient(mock, cfg, logger)
	client := rawClient.(*CachedClient)

	ctx := context.Background()

	// First call
	_, err := client.GetServices(ctx)
	if err != nil {
		t.Fatalf("GetServices failed: %v", err)
	}
	if mock.servicesCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.servicesCallCount)
	}

	// Manually expire the cache
	client.mu.Lock()
	client.servicesCache.expiresAt = time.Now().Add(-1 * time.Second)
	client.mu.Unlock()

	// Call should hit API again
	_, err = client.GetServices(ctx)
	if err != nil {
		t.Fatalf("GetServices failed: %v", err)
	}
	if mock.servicesCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache expired), got %d", mock.servicesCallCount)
	}
}

func TestCachedClient_GetEntityRegistryEntry_PassesThroughUncached(t *testing.T) {
	t.Parallel()

	mock := &mockClient{}
	cfg := config.CacheConfig{Enabled: true, EntityRegTTLMin: 10}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()
	entry, err := client.GetEntityRegistryEntry(ctx, "automation.morning_routine")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entry == nil || entry.EntityID != "automation.morning_routine" {
		t.Errorf("got %+v, want EntityID = automation.morning_routine", entry)
	}
}

// TestCachedClient_RemoveDeviceConfigEntryInvalidatesEntityRegistry pins that a
// device delete clears the entity registry cache: manage_device delete re-reads
// the entity registry to report entities HA left behind.
func TestCachedClient_RemoveDeviceConfigEntryInvalidatesEntityRegistry(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{Enabled: true, EntityRegTTLMin: 10, DeviceRegTTLMin: 10}
	client := NewCachedClient(mock, cfg, logging.New(logging.LevelError))
	ctx := context.Background()

	if _, err := client.GetEntityRegistry(ctx); err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if err := client.RemoveDeviceConfigEntry(ctx, "dev1", "entry1"); err != nil {
		t.Fatalf("RemoveDeviceConfigEntry failed: %v", err)
	}
	if _, err := client.GetEntityRegistry(ctx); err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("expected the entity registry to be re-read after a device delete, got %d API calls", mock.entityRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterCreateHelper(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate entity registry cache
	_, err := client.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.entityRegistryCallCount)
	}

	// Create a helper - should invalidate cache
	err = client.CreateHelper(ctx, HelperConfig{Platform: "input_boolean", ID: "test"})
	if err != nil {
		t.Fatalf("CreateHelper failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.entityRegistryCallCount)
	}
}

// TestCachedClient_InvalidationOnNonNilNonPartialErrorWithResolvedID guards
// CreateHelperEntity's unconditional invalidation: a resolved entity id
// alongside a plain (non-partial) error must still bust the cache, since
// CachedClient wraps whatever Client it's given, not only HybridClient.
func TestCachedClient_InvalidationOnNonNilNonPartialErrorWithResolvedID(t *testing.T) {
	mock := &mockClient{
		createHelperEntityFn: func(context.Context, HelperConfig) (string, error) {
			return "sensor.created_anyway", errors.New("some unrelated non-fatal error")
		},
	}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	if _, err := client.GetEntityRegistry(ctx); err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.entityRegistryCallCount)
	}

	entityID, err := client.CreateHelperEntity(ctx, HelperConfig{Platform: "threshold", ID: "test"})
	if entityID != "sensor.created_anyway" {
		t.Errorf("expected entityID to pass through, got %q", entityID)
	}
	if err == nil {
		t.Fatal("expected the underlying error to pass through")
	}

	if _, err := client.GetEntityRegistry(ctx); err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("expected cache invalidation because entityID != \"\", got %d API calls", mock.entityRegistryCallCount)
	}
}

// TestCachedClient_InvalidationOnPlainErrorWithEmptyEntityID pins W3: a
// plain (non-partial) error with an unresolved ("") entity id must still
// invalidate the registry caches. This is the gap the previous three-way OR
// (err == nil || entityID != "" || errors.As(err, &PartialApplyError))
// missed - a helper create that reaches HA (config entry created) but whose
// entity_id resolution times out AND whose prediction fallback also fails
// returns exactly this shape, and the helper still exists on HA's side.
func TestCachedClient_InvalidationOnPlainErrorWithEmptyEntityID(t *testing.T) {
	mock := &mockClient{
		createHelperEntityFn: func(context.Context, HelperConfig) (string, error) {
			return "", errors.New("helper created but its entity_id could not be resolved in time")
		},
	}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	if _, err := client.GetEntityRegistry(ctx); err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.entityRegistryCallCount)
	}

	entityID, err := client.CreateHelperEntity(ctx, HelperConfig{Platform: "switch_as_x", ID: "test"})
	if entityID != "" {
		t.Errorf("expected entityID to pass through empty, got %q", entityID)
	}
	if err == nil {
		t.Fatal("expected the underlying error to pass through")
	}

	if _, err := client.GetEntityRegistry(ctx); err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("expected cache invalidation even with entityID == \"\" and a plain error, got %d API calls", mock.entityRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterDeleteHelper(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate device registry cache
	_, err := client.GetDeviceRegistry(ctx)
	if err != nil {
		t.Fatalf("GetDeviceRegistry failed: %v", err)
	}
	if mock.deviceRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.deviceRegistryCallCount)
	}

	// Delete a helper - should invalidate cache
	err = client.DeleteHelper(ctx, "input_boolean.test")
	if err != nil {
		t.Fatalf("DeleteHelper failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetDeviceRegistry(ctx)
	if err != nil {
		t.Fatalf("GetDeviceRegistry failed: %v", err)
	}
	if mock.deviceRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.deviceRegistryCallCount)
	}
}

func TestCachedClient_ThreadSafety(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Run concurrent requests
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = client.GetServices(ctx)
			_, _ = client.GetConfig(ctx)
			_, _ = client.GetEntityRegistry(ctx)
			_, _ = client.GetDeviceRegistry(ctx)
			_, _ = client.GetAreaRegistry(ctx)
		}()
	}
	wg.Wait()

	// Each cache should have been populated exactly once initially
	// (with possible additional calls due to race conditions, but it should be minimal)
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.servicesCallCount > 5 { // Allow some slack for race conditions
		t.Errorf("Too many services API calls: %d (expected ~1-5)", mock.servicesCallCount)
	}
	if mock.configCallCount > 5 {
		t.Errorf("Too many config API calls: %d (expected ~1-5)", mock.configCallCount)
	}
}

func TestCachedClient_DisabledBypassesCache(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled: false, // Cache disabled
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	// When cache is disabled, NewCachedClient should return the underlying client
	if _, ok := client.(*CachedClient); ok {
		t.Error("Expected underlying client when cache disabled, got CachedClient")
	}
}

func TestCachedClient_AllCachedMethods(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Test all cached methods
	tests := []struct {
		name     string
		call     func() error
		getCount func() int
	}{
		{
			name: "GetServices",
			call: func() error {
				_, err := client.GetServices(ctx)
				return err
			},
			getCount: func() int { return mock.servicesCallCount },
		},
		{
			name: "GetConfig",
			call: func() error {
				_, err := client.GetConfig(ctx)
				return err
			},
			getCount: func() int { return mock.configCallCount },
		},
		{
			name: "GetEntityRegistry",
			call: func() error {
				_, err := client.GetEntityRegistry(ctx)
				return err
			},
			getCount: func() int { return mock.entityRegistryCallCount },
		},
		{
			name: "GetDeviceRegistry",
			call: func() error {
				_, err := client.GetDeviceRegistry(ctx)
				return err
			},
			getCount: func() int { return mock.deviceRegistryCallCount },
		},
		{
			name: "GetAreaRegistry",
			call: func() error {
				_, err := client.GetAreaRegistry(ctx)
				return err
			},
			getCount: func() int { return mock.areaRegistryCallCount },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// First call
			if err := tt.call(); err != nil {
				t.Fatalf("%s failed: %v", tt.name, err)
			}
			initialCount := tt.getCount()
			if initialCount != 1 {
				t.Errorf("%s: expected 1 call initially, got %d", tt.name, initialCount)
			}

			// Second call (should be cached)
			if err := tt.call(); err != nil {
				t.Fatalf("%s failed: %v", tt.name, err)
			}
			cachedCount := tt.getCount()
			if cachedCount != 1 {
				t.Errorf("%s: expected 1 call (cached), got %d", tt.name, cachedCount)
			}
		})
	}
}

func TestCachedClient_InvalidationAfterCreateArea(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate area registry cache
	_, err := client.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("GetAreaRegistry failed: %v", err)
	}
	if mock.areaRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.areaRegistryCallCount)
	}

	// Create an area - should invalidate cache
	_, err = client.CreateArea(ctx, AreaConfig{Name: "New Room"})
	if err != nil {
		t.Fatalf("CreateArea failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("GetAreaRegistry failed: %v", err)
	}
	if mock.areaRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.areaRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterUpdateArea(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate area registry cache
	_, err := client.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("GetAreaRegistry failed: %v", err)
	}
	if mock.areaRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.areaRegistryCallCount)
	}

	// Update an area - should invalidate cache
	_, err = client.UpdateArea(ctx, "living_room", AreaConfig{Name: "Living Room Updated"})
	if err != nil {
		t.Fatalf("UpdateArea failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("GetAreaRegistry failed: %v", err)
	}
	if mock.areaRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.areaRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterDeleteArea(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate area registry cache
	_, err := client.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("GetAreaRegistry failed: %v", err)
	}
	if mock.areaRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.areaRegistryCallCount)
	}

	// Delete an area - should invalidate cache
	err = client.DeleteArea(ctx, "old_room")
	if err != nil {
		t.Fatalf("DeleteArea failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("GetAreaRegistry failed: %v", err)
	}
	if mock.areaRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.areaRegistryCallCount)
	}
}

// TestCachedClient_InvalidateLabelRegistryCache exercises the exported
// InvalidateLabelRegistryCache wrapper - added so labelWriteGuardError
// (internal/handlers/labels_validation.go) can force a fresh read via an optional-capability
// type assertion instead of widening the Client interface for every implementation.
func TestCachedClient_InvalidateLabelRegistryCache(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	cachedClient, ok := client.(*CachedClient)
	if !ok {
		t.Fatalf("expected *CachedClient, got %T", client)
	}

	ctx := context.Background()

	if _, err := client.GetLabelRegistry(ctx); err != nil {
		t.Fatalf("GetLabelRegistry failed: %v", err)
	}
	if mock.labelRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.labelRegistryCallCount)
	}

	// Cached: a second call must not hit the API again.
	if _, err := client.GetLabelRegistry(ctx); err != nil {
		t.Fatalf("GetLabelRegistry failed: %v", err)
	}
	if mock.labelRegistryCallCount != 1 {
		t.Errorf("Expected cache hit (still 1 API call), got %d", mock.labelRegistryCallCount)
	}

	cachedClient.InvalidateLabelRegistryCache()

	if _, err := client.GetLabelRegistry(ctx); err != nil {
		t.Fatalf("GetLabelRegistry failed: %v", err)
	}
	if mock.labelRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls after explicit invalidation, got %d", mock.labelRegistryCallCount)
	}
}

// GetEntityRegistryUncached reaches Home Assistant although the cache is filled.
func TestCachedClient_GetEntityRegistryUncached(t *testing.T) {
	mock := &mockClient{}
	client := NewCachedClient(mock, config.CacheConfig{Enabled: true, EntityRegTTLMin: 10}, logging.New(logging.LevelError))
	cachedClient, ok := client.(*CachedClient)
	if !ok {
		t.Fatalf("expected *CachedClient, got %T", client)
	}
	ctx := context.Background()
	for range 2 {
		if _, err := client.GetEntityRegistry(ctx); err != nil {
			t.Fatalf("GetEntityRegistry failed: %v", err)
		}
	}
	if _, err := cachedClient.GetEntityRegistryUncached(ctx); err != nil {
		t.Fatalf("GetEntityRegistryUncached failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (one cached read, one uncached), got %d", mock.entityRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterUpdateEntityRegistry(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate entity registry cache
	_, err := client.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.entityRegistryCallCount)
	}

	// Update an entity - should invalidate cache
	name := "New Name"
	_, err = client.UpdateEntityRegistryEntry(ctx, "light.living_room", EntityRegistryUpdateConfig{
		Name: &name,
	})
	if err != nil {
		t.Fatalf("UpdateEntityRegistryEntry failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.entityRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterUpdateDeviceRegistry(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate device registry cache
	_, err := client.GetDeviceRegistry(ctx)
	if err != nil {
		t.Fatalf("GetDeviceRegistry failed: %v", err)
	}
	if mock.deviceRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.deviceRegistryCallCount)
	}

	// Update a device - should invalidate cache
	name := "New Device Name"
	_, err = client.UpdateDeviceRegistryEntry(ctx, "abc123", DeviceRegistryUpdateConfig{
		NameByUser: &name,
	})
	if err != nil {
		t.Fatalf("UpdateDeviceRegistryEntry failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetDeviceRegistry(ctx)
	if err != nil {
		t.Fatalf("GetDeviceRegistry failed: %v", err)
	}
	if mock.deviceRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.deviceRegistryCallCount)
	}
}

func TestCachedClient_InvalidationAfterDeleteConfigEntry(t *testing.T) {
	mock := &mockClient{}
	cfg := config.CacheConfig{
		Enabled:         true,
		ServicesTTLMin:  60,
		ConfigTTLMin:    30,
		EntityRegTTLMin: 10,
		DeviceRegTTLMin: 10,
		AreaRegTTLMin:   30,
	}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()

	// Populate entity registry cache
	_, err := client.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 1 {
		t.Errorf("Expected 1 API call, got %d", mock.entityRegistryCallCount)
	}

	// Delete a config entry - should invalidate registry caches
	_, err = client.DeleteConfigEntry(ctx, "abc123")
	if err != nil {
		t.Fatalf("DeleteConfigEntry failed: %v", err)
	}

	// Next call should hit API again (cache invalidated)
	_, err = client.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("GetEntityRegistry failed: %v", err)
	}
	if mock.entityRegistryCallCount != 2 {
		t.Errorf("Expected 2 API calls (cache invalidated), got %d", mock.entityRegistryCallCount)
	}
}

func TestCachedClient_GetConfigFileEntry_NotCached(t *testing.T) {
	t.Parallel()
	const wantEntry = `{"id":"morning_routine","use_blueprint":{"path":"a/b.yaml"}}`
	callCount := 0
	mock := &mockClient{
		getConfigFileEntryFn: func(context.Context, string, string) (json.RawMessage, bool, error) {
			callCount++
			return json.RawMessage(wantEntry), true, nil
		},
	}
	cfg := config.CacheConfig{Enabled: true, ServicesTTLMin: 60, ConfigTTLMin: 30, EntityRegTTLMin: 10, DeviceRegTTLMin: 10, AreaRegTTLMin: 30}
	logger := logging.New(logging.LevelError)
	client := NewCachedClient(mock, cfg, logger)

	ctx := context.Background()
	for i := range 2 {
		entry, found, err := client.GetConfigFileEntry(ctx, "automation", "morning_routine")
		if err != nil {
			t.Fatalf("GetConfigFileEntry failed: %v", err)
		}
		// The wrapper must pass the stored entry and the found flag through unchanged: a
		// found=true with a nil body would send blueprint entries down the plain write path.
		if !found {
			t.Errorf("call %d: found = false, want true", i)
		}
		if string(entry) != wantEntry {
			t.Errorf("call %d: entry = %s, want %s", i, entry, wantEntry)
		}
	}
	if callCount != 2 {
		t.Errorf("expected every call to hit the underlying client (no caching), got %d calls for 2 requests", callCount)
	}
}
