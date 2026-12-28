package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// mockAnalysisClient implements homeassistant.Client for analysis tests.
type mockAnalysisClient struct {
	homeassistant.Client
	GetStateFn               func(ctx context.Context, entityID string) (*homeassistant.Entity, error)
	ListAutomationsFn        func(ctx context.Context) ([]homeassistant.Automation, error)
	GetAutomationFn          func(ctx context.Context, automationID string) (*homeassistant.Automation, error)
	ListScriptsFn            func(ctx context.Context) ([]homeassistant.Entity, error)
	GetScriptFn              func(ctx context.Context, scriptID string) (*homeassistant.Script, error)
	GetScriptConfigFn        func(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error)
	ListScenesFn             func(ctx context.Context) ([]homeassistant.Entity, error)
	GetStatesFn              func(ctx context.Context) ([]homeassistant.Entity, error)
	GetEntityRegistryFn      func(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error)
	GetEntityRegistryEntryFn func(ctx context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error)
	GetDeviceRegistryFn      func(ctx context.Context) ([]homeassistant.DeviceRegistryEntry, error)
	GetAreaRegistryFn        func(ctx context.Context) ([]homeassistant.AreaRegistryEntry, error)
	GetHistoryFn             func(ctx context.Context, entityIDs []string, start, end time.Time, opts homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error)
	ListDashboardsFn         func(ctx context.Context) ([]homeassistant.DashboardEntry, error)
	GetLovelaceConfigFn      func(ctx context.Context, urlPath string) (map[string]any, error)
	GetConfigEntryOptionsFn  func(ctx context.Context, entryID string) (map[string]any, error)
}

func (m *mockAnalysisClient) GetState(ctx context.Context, entityID string) (*homeassistant.Entity, error) {
	if m.GetStateFn != nil {
		return m.GetStateFn(ctx, entityID)
	}
	return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
}

func (m *mockAnalysisClient) ListAutomations(ctx context.Context) ([]homeassistant.Automation, error) {
	if m.ListAutomationsFn != nil {
		return m.ListAutomationsFn(ctx)
	}
	return []homeassistant.Automation{}, nil
}

func (m *mockAnalysisClient) GetAutomation(ctx context.Context, automationID string) (*homeassistant.Automation, error) {
	if m.GetAutomationFn != nil {
		return m.GetAutomationFn(ctx, automationID)
	}
	return nil, errors.New("not found")
}

func (m *mockAnalysisClient) ListScripts(ctx context.Context) ([]homeassistant.Entity, error) {
	if m.ListScriptsFn != nil {
		return m.ListScriptsFn(ctx)
	}
	return []homeassistant.Entity{}, nil
}

func (m *mockAnalysisClient) GetScript(ctx context.Context, scriptID string) (*homeassistant.Script, error) {
	if m.GetScriptFn != nil {
		return m.GetScriptFn(ctx, scriptID)
	}
	return nil, errors.New("not found")
}

func (m *mockAnalysisClient) GetScriptConfig(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
	if m.GetScriptConfigFn != nil {
		return m.GetScriptConfigFn(ctx, entityID)
	}
	return nil, errors.New("not found")
}

func (m *mockAnalysisClient) ListScenes(ctx context.Context) ([]homeassistant.Entity, error) {
	if m.ListScenesFn != nil {
		return m.ListScenesFn(ctx)
	}
	return []homeassistant.Entity{}, nil
}

func (m *mockAnalysisClient) GetStates(ctx context.Context) ([]homeassistant.Entity, error) {
	if m.GetStatesFn != nil {
		return m.GetStatesFn(ctx)
	}
	return []homeassistant.Entity{}, nil
}

func (m *mockAnalysisClient) GetEntityRegistry(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	if m.GetEntityRegistryFn != nil {
		return m.GetEntityRegistryFn(ctx)
	}
	return []homeassistant.EntityRegistryEntry{}, nil
}

// GetEntityRegistryEntry defaults to what HA returns for an unregistered id: a
// rejected command (the embedded Client is nil, so the method is required).
func (m *mockAnalysisClient) GetEntityRegistryEntry(ctx context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
	if m.GetEntityRegistryEntryFn != nil {
		return m.GetEntityRegistryEntryFn(ctx, entityID)
	}
	return nil, fmt.Errorf("%w: not_found - Entity not found", homeassistant.ErrCommandRejected)
}

func (m *mockAnalysisClient) GetDeviceRegistry(ctx context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
	if m.GetDeviceRegistryFn != nil {
		return m.GetDeviceRegistryFn(ctx)
	}
	return []homeassistant.DeviceRegistryEntry{}, nil
}

func (m *mockAnalysisClient) GetAreaRegistry(ctx context.Context) ([]homeassistant.AreaRegistryEntry, error) {
	if m.GetAreaRegistryFn != nil {
		return m.GetAreaRegistryFn(ctx)
	}
	return []homeassistant.AreaRegistryEntry{}, nil
}

func (m *mockAnalysisClient) GetHistory(ctx context.Context, entityIDs []string, start, end time.Time, opts homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
	if m.GetHistoryFn != nil {
		return m.GetHistoryFn(ctx, entityIDs, start, end, opts)
	}
	return map[string][]homeassistant.HistoryEntry{}, nil
}

func (m *mockAnalysisClient) ListDashboards(ctx context.Context) ([]homeassistant.DashboardEntry, error) {
	if m.ListDashboardsFn != nil {
		return m.ListDashboardsFn(ctx)
	}
	return []homeassistant.DashboardEntry{}, nil
}

func (m *mockAnalysisClient) GetLovelaceConfig(ctx context.Context, urlPath string) (map[string]any, error) {
	if m.GetLovelaceConfigFn != nil {
		return m.GetLovelaceConfigFn(ctx, urlPath)
	}
	return map[string]any{}, nil
}

func (m *mockAnalysisClient) GetConfigEntryOptions(ctx context.Context, entryID string) (map[string]any, error) {
	if m.GetConfigEntryOptionsFn != nil {
		return m.GetConfigEntryOptionsFn(ctx, entryID)
	}
	return map[string]any{}, nil
}

func TestNewAnalysisHandlers(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	if h == nil {
		t.Error("NewAnalysisHandlers() returned nil, want non-nil")
	}
}

func TestAnalysisHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	tools := registry.ListTools()
	if len(tools) != 2 {
		t.Errorf("RegisterTools() registered %d tools, want 2", len(tools))
	}

	expectedTools := map[string]bool{
		"analyze_entity":          false,
		"get_entity_dependencies": false,
	}

	for _, tool := range tools {
		if _, ok := expectedTools[tool.Name]; ok {
			expectedTools[tool.Name] = true
		}
	}

	for name, found := range expectedTools {
		if !found {
			t.Errorf("Tool %q not registered", name)
		}
	}
}

func TestAnalysisHandlers_analyzeEntityTool(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	tool := h.analyzeEntityTool()

	tests := []struct {
		name      string
		checkFunc func(t *testing.T, tool mcp.Tool)
	}{
		{
			name: "has correct name",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Name != "analyze_entity" {
					t.Errorf("tool.Name = %q, want %q", tool.Name, "analyze_entity")
				}
			},
		},
		{
			name: "has description",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Description == "" {
					t.Error("tool.Description is empty, want non-empty")
				}
			},
		},
		{
			name: "has object schema type",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.InputSchema.Type != testSchemaTypeObject {
					t.Errorf("tool.InputSchema.Type = %q, want %q", tool.InputSchema.Type, testSchemaTypeObject)
				}
			},
		},
		{
			name: "requires entity_id",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				found := false
				for _, req := range tool.InputSchema.Required {
					if req == "entity_id" {
						found = true
						break
					}
				}
				if !found {
					t.Error("entity_id not in required fields")
				}
			},
		},
		{
			name: "has include_history property",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if _, ok := tool.InputSchema.Properties["include_history"]; !ok {
					t.Error("include_history property missing")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.checkFunc(t, tool)
		})
	}
}

func TestAnalysisHandlers_getEntityDependenciesTool(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	tool := h.getEntityDependenciesTool()

	tests := []struct {
		name      string
		checkFunc func(t *testing.T, tool mcp.Tool)
	}{
		{
			name: "has correct name",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Name != "get_entity_dependencies" {
					t.Errorf("tool.Name = %q, want %q", tool.Name, "get_entity_dependencies")
				}
			},
		},
		{
			name: "has description",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Description == "" {
					t.Error("tool.Description is empty, want non-empty")
				}
			},
		},
		{
			name: "requires entity_id",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				found := false
				for _, req := range tool.InputSchema.Required {
					if req == "entity_id" {
						found = true
						break
					}
				}
				if !found {
					t.Error("entity_id not in required fields")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.checkFunc(t, tool)
		})
	}
}

func TestAnalysisHandlers_handleAnalyzeEntity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAnalysisClient
		wantContains string
		wantError    bool
	}{
		{
			name: "success json format",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
			},
			wantContains: "light.living_room",
			wantError:    false,
		},
		{
			name: "success with history json format",
			args: map[string]any{
				"entity_id":       "light.living_room",
				"include_history": true,
				"format":          "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
				GetHistoryFn: func(_ context.Context, _ []string, _, _ time.Time, _ homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
					return map[string][]homeassistant.HistoryEntry{
						"light.living_room": {
							{State: "on", LastChanged: 1704067200},
							{State: "off", LastChanged: 1704063600},
						},
					}, nil
				},
			},
			wantContains: "history",
			wantError:    false,
		},
		{
			name: "success natural format default",
			args: map[string]any{
				"entity_id": "light.living_room",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
			},
			wantContains: "light.living_room",
			wantError:    false,
		},
		{
			name: "success natural format explicit",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
			},
			wantContains: "Living Room Light",
			wantError:    false,
		},
		{
			name: "success natural with references",
			args: map[string]any{
				"entity_id": "light.kitchen",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.kitchen",
						State:      "off",
						Attributes: map[string]any{"friendly_name": "Kitchen Light"},
					}, nil
				},
				ListAutomationsFn: func(_ context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{
						{
							EntityID:     "automation.kitchen_motion",
							FriendlyName: "Kitchen Motion",
							State:        "on",
						},
					}, nil
				},
				GetAutomationFn: func(_ context.Context, automationID string) (*homeassistant.Automation, error) {
					if automationID == "kitchen_motion" {
						return &homeassistant.Automation{
							EntityID:     "automation.kitchen_motion",
							FriendlyName: "Kitchen Motion",
							State:        "on",
							Config: &homeassistant.AutomationConfig{
								Triggers: []any{
									map[string]any{"entity_id": "light.kitchen"},
								},
							},
						}, nil
					}
					return nil, errors.New("not found")
				},
				ListScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
				ListScenesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
				GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
			},
			wantContains: "References",
			wantError:    false,
		},
		{
			name:         "missing entity_id",
			args:         map[string]any{"format": "json"},
			client:       &mockAnalysisClient{},
			wantContains: "entity_id is required",
			wantError:    true,
		},
		{
			name: "empty entity_id",
			args: map[string]any{
				"entity_id": "",
				"format":    "json",
			},
			client:       &mockAnalysisClient{},
			wantContains: "entity_id is required",
			wantError:    true,
		},
		{
			name: "client error",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return nil, errors.New("entity not found")
				},
			},
			wantContains: "error getting entity state",
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewAnalysisHandlers()
			result, err := h.handleAnalyzeEntity(context.Background(), tt.client, tt.args)

			if err != nil {
				t.Errorf("handleAnalyzeEntity() returned error: %v", err)
				return
			}

			if result == nil {
				t.Fatal("handleAnalyzeEntity() returned nil result")
			}

			if result.IsError != tt.wantError {
				t.Errorf("handleAnalyzeEntity() IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Fatal("handleAnalyzeEntity() returned empty content")
			}

			text := result.Content[0].Text
			if !strings.Contains(text, tt.wantContains) {
				t.Errorf("handleAnalyzeEntity() result = %q, want to contain %q", text, tt.wantContains)
			}
		})
	}
}

// stateNotFound is a GetStateFn that reports the entity the way
// WSClientImpl.GetState does when no state object exists.
func stateNotFound(_ context.Context, entityID string) (*homeassistant.Entity, error) {
	return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
}

// registryEntryOK is a GetEntityRegistryEntryFn that returns a copy of entry.
func registryEntryOK(entry homeassistant.EntityRegistryEntry) func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
	return func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
		e := entry
		return &e, nil
	}
}

// registryEntryConnectionLost is a GetEntityRegistryEntryFn that fails the way a
// broken connection does (not a rejection by HA).
func registryEntryConnectionLost(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
	return nil, errors.New("connection lost")
}

// registryListOf is a GetEntityRegistryFn that returns entries.
func registryListOf(entries ...homeassistant.EntityRegistryEntry) func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	return func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return entries, nil
	}
}

// analyzeEntityCall runs handleAnalyzeEntity in the given format and returns the
// result, failing the test on a Go error or an empty result.
func analyzeEntityCall(t *testing.T, client homeassistant.Client, entityID, format string) *mcp.ToolsCallResult {
	t.Helper()
	result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), client, map[string]any{attrEntityID: entityID, "format": format})
	if err != nil {
		t.Fatalf("handleAnalyzeEntity(%s) error = %v", entityID, err)
	}
	if result == nil || len(result.Content) == 0 {
		t.Fatalf("handleAnalyzeEntity(%s) returned no content", entityID)
	}
	return result
}

// firstLine returns text up to its first newline.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// TestHandleAnalyzeEntity_DisabledEntityFallsBackToRegistry pins #401: a disabled
// entity has no state object, but analyze_entity still analyzes it from its
// registry entry and runs every reference scan.
func TestHandleAnalyzeEntity_DisabledEntityFallsBackToRegistry(t *testing.T) {
	t.Parallel()

	const entityID = "binary_sensor.phone_android_auto"
	dashboardConfig := map[string]any{
		"views": []any{
			map[string]any{"cards": []any{map[string]any{"type": "entity", "entity": entityID}}},
		},
	}
	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{}, nil
		},
		GetEntityRegistryEntryFn: registryEntryOK(homeassistant.EntityRegistryEntry{
			EntityID: entityID, Platform: "mobile_app", DeviceID: "dev1", DisabledBy: "integration",
		}),
		GetDeviceRegistryFn: func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
			return []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Pixel", AreaID: "living_room"}}, nil
		},
		GetAreaRegistryFn: func(context.Context) ([]homeassistant.AreaRegistryEntry, error) {
			return []homeassistant.AreaRegistryEntry{{AreaID: "living_room", Name: "Living Room"}}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.phone_aa", FriendlyName: "Phone AA"}}, nil
		},
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation.phone_aa",
				Config: &homeassistant.AutomationConfig{
					Triggers: []any{map[string]any{"trigger": "state", "entity_id": entityID}},
				},
			}, nil
		},
		GetLovelaceConfigFn: func(_ context.Context, urlPath string) (map[string]any, error) {
			if urlPath == "" {
				return dashboardConfig, nil
			}
			return map[string]any{}, nil
		},
	}

	result := analyzeEntityCall(t, client, entityID, formatJSON)
	if result.IsError {
		t.Fatalf("json: IsError = true, want false: %s", result.Content[0].Text)
	}
	raw := result.Content[0].Text
	if !strings.Contains(raw, `"state":""`) {
		t.Errorf("json: want %s in output, got:\n%s", `"state":""`, raw)
	}
	var analysis EntityAnalysis
	if err := json.Unmarshal([]byte(raw), &analysis); err != nil {
		t.Fatalf("decoding analysis JSON: %v\n%s", err, raw)
	}
	if analysis.NoState != "disabled by integration" {
		t.Errorf("NoState = %q, want %q", analysis.NoState, "disabled by integration")
	}
	if analysis.LastChanged != "" {
		t.Errorf("LastChanged = %q, want empty", analysis.LastChanged)
	}
	reg := analysis.Registry
	if reg == nil {
		t.Fatal("Registry = nil, want the registry entry")
	}
	if reg.DisabledBy != "integration" || reg.Platform != "mobile_app" || reg.DeviceName != "Pixel" || reg.AreaID != "living_room" {
		t.Errorf("Registry = %+v, want DisabledBy integration, Platform mobile_app, DeviceName Pixel, AreaID living_room", reg)
	}
	if analysis.References == nil {
		t.Fatal("References = nil")
	}
	if got := analysis.References.TotalReferences; got != 2 {
		t.Errorf("TotalReferences = %d, want 2 (automation trigger + dashboard card)", got)
	}
	for _, source := range []string{"automations", "scripts", "scenes", "dashboards", "helper_templates", "areas", "groups"} {
		if !slices.Contains(analysis.References.ScannedSources, source) {
			t.Errorf("ScannedSources = %v, want it to contain %q", analysis.References.ScannedSources, source)
		}
	}
	if len(analysis.References.FailedSources) != 0 {
		t.Errorf("FailedSources = %v, want empty", analysis.References.FailedSources)
	}

	natural := analyzeEntityCall(t, client, entityID, "natural")
	if natural.IsError {
		t.Fatalf("natural: IsError = true, want false: %s", natural.Content[0].Text)
	}
	text := natural.Content[0].Text
	if got, want := firstLine(text), "Pixel ("+entityID+") has no state (disabled by integration)"; got != want {
		t.Errorf("natural first line = %q, want %q", got, want)
	}
	if !slices.Contains(strings.Split(text, "\n"), "Domain: binary_sensor") {
		t.Errorf("natural: want a line %q, got:\n%s", "Domain: binary_sensor", text)
	}
	for _, want := range []string{"- Disabled by: integration", "References (2 total)"} {
		if !strings.Contains(text, want) {
			t.Errorf("natural: want %q, got:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Last changed") {
		t.Errorf("natural: want no \"Last changed\" for an entity without state, got:\n%s", text)
	}
}

// TestHandleAnalyzeEntity_NoStateUsesFreshRegistryEntry pins that the stateless
// fallback reads a fresh registry entry (the snapshot list can be stale or
// missing), falls back to the snapshot only on a transport failure, treats a
// rejected fresh lookup as "not registered", and never writes into the slice
// GetEntityRegistry handed out (CachedClient shares it).
func TestHandleAnalyzeEntity_NoStateUsesFreshRegistryEntry(t *testing.T) {
	t.Parallel()

	const entityID = "light.ceiling"
	fresh := homeassistant.EntityRegistryEntry{EntityID: entityID, Platform: "hue", AreaID: "kitchen", DisabledBy: "user"}
	newClient := func(
		list func(context.Context) ([]homeassistant.EntityRegistryEntry, error),
		entry func(context.Context, string) (*homeassistant.EntityRegistryEntry, error),
	) *mockAnalysisClient {
		return &mockAnalysisClient{
			GetStateFn: stateNotFound,
			GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
			GetEntityRegistryFn:      list,
			GetEntityRegistryEntryFn: entry,
			ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
				return []homeassistant.Automation{{EntityID: "automation.kitchen_lights"}}, nil
			},
			GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
				return &homeassistant.Automation{
					EntityID: "automation.kitchen_lights",
					Config:   &homeassistant.AutomationConfig{Actions: areaAction("kitchen")},
				}, nil
			},
		}
	}

	tests := []struct {
		name    string
		setup   func() (client *mockAnalysisClient, check func(t *testing.T))
		wantErr string
	}{
		{
			name: "a: stale list entry is replaced in a copy",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				stale := make([]homeassistant.EntityRegistryEntry, 1, 4)
				stale[0] = homeassistant.EntityRegistryEntry{EntityID: entityID, DisabledBy: ""}
				var entryCalls atomic.Int32
				client := newClient(
					func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return stale, nil },
					func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
						entryCalls.Add(1)
						e := fresh
						return &e, nil
					},
				)
				return client, func(t *testing.T) {
					t.Helper()
					if got := entryCalls.Load(); got != 1 {
						t.Errorf("GetEntityRegistryEntry calls = %d, want 1", got)
					}
					if len(stale) != 1 || stale[0].DisabledBy != "" {
						t.Errorf("shared registry slice changed: len %d, stale[0] = %+v", len(stale), stale[0])
					}
					if spare := stale[:cap(stale)][1]; !reflect.DeepEqual(spare, homeassistant.EntityRegistryEntry{}) {
						t.Errorf("spare capacity of the shared registry slice written: %+v", spare)
					}
				}
			},
		},
		{
			name: "a2: list without the entity is extended in a copy",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				other := homeassistant.EntityRegistryEntry{EntityID: "light.other", Platform: "hue"}
				shared := make([]homeassistant.EntityRegistryEntry, 1, 4)
				shared[0] = other
				client := newClient(
					func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return shared, nil },
					registryEntryOK(fresh),
				)
				return client, func(t *testing.T) {
					t.Helper()
					if len(shared) != 1 || !reflect.DeepEqual(shared[0], other) {
						t.Errorf("shared registry slice changed: len %d, shared[0] = %+v", len(shared), shared[0])
					}
					if spare := shared[:cap(shared)][1]; !reflect.DeepEqual(spare, homeassistant.EntityRegistryEntry{}) {
						t.Errorf("fresh entry appended into the shared slice's spare capacity: %+v", spare)
					}
				}
			},
		},
		{
			name: "b: registry list errors",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				client := newClient(
					func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return nil, errors.New("registry list failed")
					},
					registryEntryOK(fresh),
				)
				return client, func(*testing.T) {}
			},
		},
		{
			name: "c: fresh lookup fails, snapshot entry is used",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				client := newClient(
					registryListOf(homeassistant.EntityRegistryEntry{EntityID: entityID, DisabledBy: "user", AreaID: "kitchen"}),
					registryEntryConnectionLost,
				)
				return client, func(*testing.T) {}
			},
		},
		{
			name: "d: fresh lookup rejected, snapshot entry ignored",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				return newClient(registryListOf(fresh), nil), func(*testing.T) {}
			},
			wantErr: "error getting entity state: entity not found: " + entityID + unreferencedSuffix,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, check := tt.setup()
			if tt.wantErr != "" {
				result := analyzeEntityCall(t, client, entityID, formatJSON)
				if !result.IsError {
					t.Fatalf("IsError = false, want true: %s", result.Content[0].Text)
				}
				if got := result.Content[0].Text; got != tt.wantErr {
					t.Errorf("text = %q, want %q", got, tt.wantErr)
				}
				check(t)
				return
			}

			analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
			if analysis.NoState != "disabled by user" {
				t.Errorf("NoState = %q, want %q", analysis.NoState, "disabled by user")
			}
			if got := len(analysis.References.AreaReferences); got != 1 {
				t.Errorf("area references = %d (%+v), want 1", got, analysis.References.AreaReferences)
			}
			check(t)
		})
	}
}

// TestHandleAnalyzeEntity_ConcurrentSharedRegistry runs two stateless analyses
// over one shared registry slice with spare capacity: each must see its own
// fresh entry, and neither may write into the shared backing array (-race).
func TestHandleAnalyzeEntity_ConcurrentSharedRegistry(t *testing.T) {
	t.Parallel()

	shared := make([]homeassistant.EntityRegistryEntry, 1, 4)
	shared[0] = homeassistant.EntityRegistryEntry{EntityID: "sensor.other", Platform: "demo"}
	fresh := map[string]homeassistant.EntityRegistryEntry{
		"sensor.a": {EntityID: "sensor.a", Platform: "demo", DisabledBy: "user"},
		"sensor.b": {EntityID: "sensor.b", Platform: "demo", DisabledBy: "integration"},
	}
	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return shared, nil
		},
		GetEntityRegistryEntryFn: func(_ context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
			e, ok := fresh[entityID]
			if !ok {
				return nil, fmt.Errorf("%w: not_found - Entity not found", homeassistant.ErrCommandRejected)
			}
			return &e, nil
		},
	}

	h := NewAnalysisHandlers()
	ids := []string{"sensor.a", "sensor.b"}
	got := make([]EntityAnalysis, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			got[i], errs[i] = analyzeEntityJSONResult(context.Background(), h, client, id)
		})
	}
	wg.Wait()

	want := map[string]string{"sensor.a": "disabled by user", "sensor.b": "disabled by integration"}
	for i, id := range ids {
		if errs[i] != nil {
			t.Errorf("%s: %v", id, errs[i])
			continue
		}
		if got[i].NoState != want[id] {
			t.Errorf("%s: NoState = %q, want %q", id, got[i].NoState, want[id])
		}
		if got[i].Registry == nil || got[i].Registry.DisabledBy != fresh[id].DisabledBy {
			t.Errorf("%s: Registry = %+v, want DisabledBy %q", id, got[i].Registry, fresh[id].DisabledBy)
		}
	}
	if len(shared) != 1 || shared[0].EntityID != "sensor.other" {
		t.Errorf("shared registry slice changed: %+v", shared)
	}
	if spare := shared[:cap(shared)][1]; !reflect.DeepEqual(spare, homeassistant.EntityRegistryEntry{}) {
		t.Errorf("spare capacity of the shared registry slice written: %+v", spare)
	}
}

// TestHandleAnalyzeEntity_RegisteredNotDisabled covers an enabled registry entry
// without a state: it is named by its registry name and no_state says the
// integration does not provide it.
func TestHandleAnalyzeEntity_RegisteredNotDisabled(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.orphan"
	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetEntityRegistryEntryFn: registryEntryOK(homeassistant.EntityRegistryEntry{
			EntityID: entityID, Platform: "template", Name: "Orphan",
		}),
	}

	analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
	if analysis.NoState != "not currently provided by its integration" {
		t.Errorf("NoState = %q, want %q", analysis.NoState, "not currently provided by its integration")
	}
	if analysis.FriendlyName != "Orphan" {
		t.Errorf("FriendlyName = %q, want %q", analysis.FriendlyName, "Orphan")
	}

	natural := analyzeEntityCall(t, client, entityID, "natural")
	if natural.IsError {
		t.Fatalf("natural: IsError = true, want false: %s", natural.Content[0].Text)
	}
	want := "Orphan (sensor.orphan) has no state (not currently provided by its integration)"
	if got := firstLine(natural.Content[0].Text); got != want {
		t.Errorf("natural first line = %q, want %q", got, want)
	}
}

// unreferencedSuffix follows the not-found text when a complete scan found no
// reference to an id that has neither a state nor a registry entry.
const unreferencedSuffix = "\nNo references found either (scanned: automations, scripts, scenes, dashboards, helper_templates, areas, groups)." +
	"\nCheck the entity ID for a typo."

// TestHandleAnalyzeEntity_NotInStatesNorRegistryStaysNotFound is the C2 control:
// an id that has no state, is not registered and is referenced nowhere is a
// not-found error that names the scanned sources, the same in both formats.
func TestHandleAnalyzeEntity_NotInStatesNorRegistryStaysNotFound(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn:          stateNotFound,
		GetEntityRegistryFn: registryListOf(),
	}

	for _, format := range []string{formatJSON, "natural"} {
		result := analyzeEntityCall(t, client, "sensor.ghost", format)
		if !result.IsError {
			t.Fatalf("%s: IsError = false, want true: %s", format, result.Content[0].Text)
		}
		if got, want := result.Content[0].Text, "error getting entity state: entity not found: sensor.ghost"+unreferencedSuffix; got != want {
			t.Errorf("%s: text = %q, want %q", format, got, want)
		}
	}
}

// deletedEntityClient returns a client on which entityID has neither a state nor
// a registry entry, but an automation, a template helper and a group still name it.
func deletedEntityClient(entityID string) *mockAnalysisClient {
	return &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{
				EntityID: "group.leftover", State: "unknown",
				Attributes: map[string]any{"entity_id": []any{entityID}},
			}}, nil
		},
		GetEntityRegistryFn: registryListOf(homeassistant.EntityRegistryEntry{
			EntityID: "sensor.leftover_helper", Platform: "template", ConfigEntryID: "entry1",
		}),
		GetConfigEntryOptionsFn: func(context.Context, string) (map[string]any, error) {
			return map[string]any{"state": "{{ states('" + entityID + "') }}"}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.leftover", FriendlyName: "Leftover", State: "on"}}, nil
		},
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation.leftover",
				Config: &homeassistant.AutomationConfig{
					Triggers: []any{map[string]any{"trigger": "state", "entity_id": entityID}},
				},
			}, nil
		},
	}
}

// TestHandleAnalyzeEntity_DeletedEntityReportsLeftoverReferences pins that an id
// without a state and without a registry entry is still scanned, and that the
// report says its references are leftovers.
func TestHandleAnalyzeEntity_DeletedEntityReportsLeftoverReferences(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.gone"
	lookups := map[string]func(context.Context, string) (*homeassistant.EntityRegistryEntry, error){
		"lookup rejected":    nil, // the mock's default
		"lookup empty entry": registryEntryOK(homeassistant.EntityRegistryEntry{}),
	}
	for name, lookup := range lookups {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client := deletedEntityClient(entityID)
			client.GetEntityRegistryEntryFn = lookup

			analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
			if want := "not in the entity registry"; analysis.NoState != want {
				t.Errorf("NoState = %q, want %q", analysis.NoState, want)
			}
			if analysis.Registry != nil {
				t.Errorf("Registry = %+v, want none", analysis.Registry)
			}
			refs := analysis.References
			if refs.TotalReferences != 3 || len(refs.Automations) != 1 || len(refs.HelperTemplates) != 1 || !slices.Equal(refs.Groups, []string{"group.leftover"}) {
				t.Errorf("References = %+v, want one automation, one helper template and group.leftover", refs)
			}
			const hint = "The entity was probably deleted or renamed; the references listed are leftovers."
			if !strings.Contains(analysis.Summary, hint) {
				t.Errorf("Summary = %q, want it to contain %q", analysis.Summary, hint)
			}

			natural := analyzeEntityCall(t, client, entityID, "natural")
			text := natural.Content[0].Text
			if natural.IsError {
				t.Fatalf("natural: IsError = true, want false: %s", text)
			}
			if got, want := firstLine(text), "sensor.gone has no state (not in the entity registry)"; got != want {
				t.Errorf("natural first line = %q, want %q", got, want)
			}
			for _, want := range []string{hint, "References (3 total)", "Leftover", "sensor.leftover_helper", "group.leftover"} {
				if !strings.Contains(text, want) {
					t.Errorf("natural: want %q, got:\n%s", want, text)
				}
			}
		})
	}
}

// TestHandleAnalyzeEntity_DeletedEntityIgnoresStaleRegistryEntry pins that the
// stale list entry of an unregistered entity gives neither a registry block, a
// name nor area references, and that the shared list is not written to.
func TestHandleAnalyzeEntity_DeletedEntityIgnoresStaleRegistryEntry(t *testing.T) {
	t.Parallel()

	const entityID = "light.gone"
	shared := []homeassistant.EntityRegistryEntry{
		{EntityID: entityID, Platform: "hue", Name: "Old name", AreaID: "kitchen"},
		{EntityID: "light.other", Platform: "hue"},
	}
	before := slices.Clone(shared)
	configs := map[string]*homeassistant.AutomationConfig{
		"area":   {Actions: areaAction("kitchen")},
		"direct": {Actions: entityAction(entityID)},
	}
	client := &mockAnalysisClient{
		GetStateFn:          stateNotFound,
		GetEntityRegistryFn: registryListOf(shared...),
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.area"}, {EntityID: "automation.direct"}}, nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			id = strings.TrimPrefix(id, "automation.")
			return &homeassistant.Automation{EntityID: "automation." + id, Config: configs[id]}, nil
		},
	}

	analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
	if analysis.Registry != nil || analysis.FriendlyName != "" {
		t.Errorf("Registry = %+v, FriendlyName = %q, want none from the stale entry", analysis.Registry, analysis.FriendlyName)
	}
	refs := analysis.References
	if len(refs.AreaReferences) != 0 {
		t.Errorf("AreaReferences = %+v, want none", refs.AreaReferences)
	}
	if len(refs.Automations) != 1 || refs.Automations[0].EntityID != "automation.direct" {
		t.Errorf("Automations = %+v, want only automation.direct", refs.Automations)
	}
	if !reflect.DeepEqual(shared, before) {
		t.Errorf("shared registry slice changed: %+v, want %+v", shared, before)
	}
}

// TestHandleAnalyzeEntity_UnreferencedWithFailedSource pins that an incomplete
// scan never reads as "nothing references the entity".
func TestHandleAnalyzeEntity_UnreferencedWithFailedSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		client *mockAnalysisClient
		failed ScanOutcome
	}{
		{
			name: "scenes",
			client: &mockAnalysisClient{ListScenesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("scenes unavailable")
			}},
			failed: ScanOutcome{Source: "scenes", Err: errors.New("scenes unavailable")},
		},
		{
			name: "groups, read from the state list",
			client: &mockAnalysisClient{GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("states unavailable")
			}},
			failed: ScanOutcome{Source: "groups", Err: errors.New("states unavailable")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.client.GetStateFn = stateNotFound
			for _, format := range []string{formatJSON, "natural"} {
				result := analyzeEntityCall(t, tt.client, "sensor.ghost", format)
				text := result.Content[0].Text
				if !result.IsError {
					t.Fatalf("%s: IsError = false, want true: %s", format, text)
				}
				if want := "error getting entity state: entity not found: sensor.ghost"; firstLine(text) != want {
					t.Errorf("%s: first line = %q, want %q", format, firstLine(text), want)
				}
				if want := formatScanFailureWarning([]ScanOutcome{tt.failed}); !strings.Contains(text, want) {
					t.Errorf("%s: want %q, got:\n%s", format, want, text)
				}
				if strings.Contains(text, "No references found either") {
					t.Errorf("%s: an incomplete scan must not claim there are no references, got:\n%s", format, text)
				}
			}
		})
	}
}

// TestHandleAnalyzeEntity_UnreferencedWithHistoryIsReported pins that recorded
// history proves the entity existed, so it is reported without any reference;
// include_history without history stays the not-found error.
func TestHandleAnalyzeEntity_UnreferencedWithHistoryIsReported(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.gone"
	withHistory := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetHistoryFn: func(context.Context, []string, time.Time, time.Time, homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
			return map[string][]homeassistant.HistoryEntry{entityID: {{State: "21", LastChanged: 1700000000}}}, nil
		},
	}
	for _, format := range []string{formatJSON, "natural"} {
		args := map[string]any{attrEntityID: entityID, "format": format, "include_history": true}

		result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), withHistory, args)
		if err != nil {
			t.Fatalf("%s: error = %v", format, err)
		}
		text := result.Content[0].Text
		if result.IsError {
			t.Fatalf("%s: IsError = true, want false: %s", format, text)
		}
		for _, want := range []string{"not in the entity registry", "The entity was probably deleted or renamed.", "No references found"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: want %q, got:\n%s", format, want, text)
			}
		}
		if strings.Contains(text, "leftovers") {
			t.Errorf("%s: no references are listed, so none can be leftovers, got:\n%s", format, text)
		}

		empty, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), &mockAnalysisClient{GetStateFn: stateNotFound}, args)
		if err != nil {
			t.Fatalf("%s: empty history: error = %v", format, err)
		}
		if !empty.IsError {
			t.Errorf("%s: empty history: IsError = false, want true: %s", format, empty.Content[0].Text)
		}
	}
}

// TestHandleAnalyzeEntity_LongerIDsAreNoReference pins that dashboards and
// helper templates are matched by whole entity IDs: an ID that is only the start
// of a referenced one is a typo, not a deleted entity.
func TestHandleAnalyzeEntity_LongerIDsAreNoReference(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetEntityRegistryFn: registryListOf(homeassistant.EntityRegistryEntry{
			EntityID: "sensor.helper", Platform: "template", ConfigEntryID: "entry1",
		}),
		GetConfigEntryOptionsFn: func(context.Context, string) (map[string]any, error) {
			return map[string]any{"state": "{{ states('sensor.temperature') }}"}, nil
		},
		GetLovelaceConfigFn: func(context.Context, string) (map[string]any, error) {
			return map[string]any{"views": []any{
				map[string]any{"cards": []any{map[string]any{"type": "entity", "entity": "sensor.temperature"}}},
			}}, nil
		},
	}

	for _, format := range []string{formatJSON, "natural"} {
		result := analyzeEntityCall(t, client, "sensor.temp", format)
		if !result.IsError {
			t.Fatalf("%s: IsError = false, want true: %s", format, result.Content[0].Text)
		}
		if got, want := result.Content[0].Text, "error getting entity state: entity not found: sensor.temp"+unreferencedSuffix; got != want {
			t.Errorf("%s: text = %q, want %q", format, got, want)
		}
	}

	// Control: the referenced ID itself is found in both sources.
	refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "sensor.temperature").References
	if len(refs.Dashboards) != 1 || len(refs.HelperTemplates) != 1 {
		t.Errorf("References = %+v, want one dashboard and one helper template", refs)
	}
}

// oneAutomation returns a client without the analyzed entity's state or registry
// entry whose only automation has config.
func oneAutomation(config *homeassistant.AutomationConfig) *mockAnalysisClient {
	return &mockAnalysisClient{
		GetStateFn: stateNotFound,
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.a"}}, nil
		},
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{EntityID: "automation.a", Config: config}, nil
		},
	}
}

// oneScript is oneAutomation for a script with sequence.
func oneScript(sequence []any) *mockAnalysisClient {
	return &mockAnalysisClient{
		GetStateFn: stateNotFound,
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.s"}}, nil
		},
		GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
			return &homeassistant.ScriptConfig{Sequence: sequence}, nil
		},
	}
}

// TestHandleAnalyzeEntity_ConfigScansMatchWholeIDsInText pins that the automation
// and script scans find an ID inside templates and comma-separated lists, that a
// longer ID is no reference, and that usage, paths and excerpts agree.
func TestHandleAnalyzeEntity_ConfigScansMatchWholeIDsInText(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.temp"
	notify := func(message string) []any {
		return []any{map[string]any{"action": "notify.notify", "data": map[string]any{"message": message}}}
	}
	templateTrigger := func(template string) []any {
		return []any{map[string]any{"trigger": "template", "value_template": template}}
	}
	tests := []struct {
		name        string
		client      *mockAnalysisClient
		wantUsedIn  []string // automations only
		wantPath    string   // "" = not referenced
		wantExcerpt string
	}{
		{
			name:        "automation value_template",
			client:      oneAutomation(&homeassistant.AutomationConfig{Triggers: templateTrigger("{{ states('sensor.temp') | float > 5 }}")}),
			wantUsedIn:  []string{"trigger"},
			wantPath:    "/triggers/0/value_template",
			wantExcerpt: "template sensor.temp",
		},
		{
			name: "template of a trigger on another entity",
			client: oneAutomation(&homeassistant.AutomationConfig{Triggers: []any{map[string]any{
				"trigger": "numeric_state", "entity_id": "sensor.other", "above": 5, "value_template": "{{ states.sensor.temp.state }}",
			}}}),
			wantUsedIn:  []string{"trigger"},
			wantPath:    "/triggers/0/value_template",
			wantExcerpt: "numeric_state sensor.other (referencing sensor.temp) above 5",
		},
		{
			name: "template of a condition on a list of other entities",
			client: oneAutomation(&homeassistant.AutomationConfig{Conditions: []any{map[string]any{
				"condition": "numeric_state", "entity_id": []any{"sensor.b", "sensor.c"}, "below": 5, "value_template": "{{ states.sensor.temp.state }}",
			}}}),
			wantUsedIn:  []string{"condition"},
			wantPath:    "/conditions/0/value_template",
			wantExcerpt: "numeric_state other entities (referencing sensor.temp) below 5",
		},
		{
			name: "comma-separated entity_id",
			client: oneAutomation(&homeassistant.AutomationConfig{Actions: []any{map[string]any{
				"action": "homeassistant.update_entity", "target": map[string]any{"entity_id": "sensor.a, sensor.temp"},
			}}}),
			wantUsedIn:  []string{"action"},
			wantPath:    "/actions/0/target/entity_id",
			wantExcerpt: "service homeassistant.update_entity",
		},
		{
			name:        "script action data",
			client:      oneScript(notify("{{ states('sensor.temp') }}")),
			wantPath:    "/sequence/0/data/message",
			wantExcerpt: "service notify.notify",
		},
		{
			name: "longer IDs in an automation",
			client: oneAutomation(&homeassistant.AutomationConfig{
				Triggers: templateTrigger("{{ states('sensor.temperature') }}"),
				Actions:  entityAction("sensor.temp_2, binary_sensor.temp"),
			}),
		},
		{
			name:   "longer IDs in a script",
			client: oneScript(notify("{{ states('sensor.temperature') }}")),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), tt.client,
				map[string]any{attrEntityID: entityID, "format": formatJSON, "verbose": true})
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			text := result.Content[0].Text
			if tt.wantPath == "" {
				if want := "error getting entity state: entity not found: sensor.temp" + unreferencedSuffix; !result.IsError || text != want {
					t.Errorf("IsError = %v, text = %q, want the error %q", result.IsError, text, want)
				}
				return
			}
			if result.IsError {
				t.Fatalf("IsError = true, want false: %s", text)
			}
			var analysis EntityAnalysis
			if err := json.Unmarshal([]byte(text), &analysis); err != nil {
				t.Fatalf("decoding analysis JSON: %v", err)
			}
			var paths []ReferencePath
			var excerpts []UsageExcerpt
			for _, ref := range analysis.References.Automations {
				paths, excerpts = append(paths, ref.Paths...), append(excerpts, ref.Excerpts...)
				if !slices.Equal(ref.UsedIn, tt.wantUsedIn) {
					t.Errorf("UsedIn = %v, want %v", ref.UsedIn, tt.wantUsedIn)
				}
			}
			for _, ref := range analysis.References.Scripts {
				paths, excerpts = append(paths, ref.Paths...), append(excerpts, ref.Excerpts...)
			}
			if analysis.References.TotalReferences != 1 || len(paths) != 1 || paths[0].Path != tt.wantPath {
				t.Errorf("total = %d, paths = %+v, want one reference at %s", analysis.References.TotalReferences, paths, tt.wantPath)
			}
			if len(excerpts) != 1 || excerpts[0].Summary != tt.wantExcerpt {
				t.Errorf("excerpts = %+v, want one %q", excerpts, tt.wantExcerpt)
			}
		})
	}
}

// TestHandleAnalyzeEntity_UnreadableConfigFailsSource pins that a config that
// could not be read makes its source a failed one, for every entity, while the
// references of the readable configs are kept.
func TestHandleAnalyzeEntity_UnreadableConfigFailsSource(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.gone"
	boom := errors.New("boom")
	tests := []struct {
		source  string
		wantErr string
		client  func(readable string) *mockAnalysisClient // the readable config names this ID
		count   func(refs *EntityReferences) int
	}{
		{
			source:  "automations",
			wantErr: "could not read config for 1 automation(s) (first: automation.broken: boom)",
			client: func(readable string) *mockAnalysisClient {
				return &mockAnalysisClient{
					ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
						return []homeassistant.Automation{{EntityID: "automation.broken"}, {EntityID: "automation.ok"}}, nil
					},
					GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
						if strings.HasSuffix(id, "broken") {
							return nil, boom
						}
						return &homeassistant.Automation{Config: &homeassistant.AutomationConfig{Actions: entityAction(readable)}}, nil
					},
				}
			},
			count: func(refs *EntityReferences) int { return len(refs.Automations) },
		},
		{
			source:  "scripts",
			wantErr: "could not read config for 1 script(s) (first: script.broken: boom)",
			client: func(readable string) *mockAnalysisClient {
				return &mockAnalysisClient{
					ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
						return []homeassistant.Entity{{EntityID: "script.broken"}, {EntityID: "script.ok"}}, nil
					},
					GetScriptConfigFn: func(_ context.Context, id string) (*homeassistant.ScriptConfig, error) {
						if id == "script.broken" {
							return nil, boom
						}
						return &homeassistant.ScriptConfig{Sequence: entityAction(readable)}, nil
					},
				}
			},
			count: func(refs *EntityReferences) int { return len(refs.Scripts) },
		},
		{
			source:  "dashboards",
			wantErr: "could not read config for 1 dashboard(s) (first: broken: boom)",
			client: func(readable string) *mockAnalysisClient {
				return &mockAnalysisClient{
					ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
						return []homeassistant.DashboardEntry{{URLPath: "broken"}}, nil
					},
					GetLovelaceConfigFn: func(_ context.Context, urlPath string) (map[string]any, error) {
						if urlPath == "broken" {
							return nil, boom
						}
						return map[string]any{"views": []any{map[string]any{"cards": []any{map[string]any{"entity": readable}}}}}, nil
					},
				}
			},
			count: func(refs *EntityReferences) int { return len(refs.Dashboards) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			t.Parallel()

			unreferenced := tt.client("sensor.other")
			unreferenced.GetStateFn = stateNotFound
			result := analyzeEntityCall(t, unreferenced, entityID, formatJSON)
			text := result.Content[0].Text
			if !result.IsError || strings.Contains(text, "No references found either") {
				t.Errorf("IsError = %v, want an error without a no-references claim, got:\n%s", result.IsError, text)
			}
			if want := tt.source + " (" + tt.wantErr + ")"; !strings.Contains(text, want) {
				t.Errorf("want %q, got:\n%s", want, text)
			}

			// An existing entity: GetState answers with the mock's default state.
			refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), tt.client(entityID), entityID).References
			if got := tt.count(refs); got != 1 {
				t.Errorf("references = %+v, want the one of the readable config", refs)
			}
			if !slices.Equal(refs.FailedSources, []string{tt.source}) || slices.Contains(refs.ScannedSources, tt.source) {
				t.Errorf("failed = %v, scanned = %v, want only %s failed", refs.FailedSources, refs.ScannedSources, tt.source)
			}
		})
	}
}

// decodedConfig decodes raw the way the client does, so keys the config struct
// does not model are kept.
func decodedConfig[T any](t *testing.T, raw string) *T {
	t.Helper()
	var cfg T
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding config: %v", err)
	}
	return &cfg
}

// TestHandleAnalyzeEntity_ConfigSectionsOutsideTheSteps pins that automations and
// scripts are also searched in their variables, fields and blueprint inputs, but
// not in their own alias and description.
func TestHandleAnalyzeEntity_ConfigSectionsOutsideTheSteps(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.temp"
	automation := func(raw string) *mockAnalysisClient {
		return oneAutomation(decodedConfig[homeassistant.AutomationConfig](t, raw))
	}
	script := func(raw string) *mockAnalysisClient {
		client := oneScript(nil)
		cfg := decodedConfig[homeassistant.ScriptConfig](t, raw)
		client.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) { return cfg, nil }
		return client
	}
	refAt := func(section string) []UsageExcerpt {
		return []UsageExcerpt{{Section: section, Summary: "references sensor.temp"}}
	}
	tests := []struct {
		name         string
		client       *mockAnalysisClient
		wantUsedIn   string   // joined with ", "; "" = not referenced
		wantPaths    []string // all matches, in order
		wantExcerpts []UsageExcerpt
	}{
		{
			name:         "automation variables",
			client:       automation(`{"variables":{"temp":"{{ states('sensor.temp') }}"}}`),
			wantUsedIn:   "variables",
			wantPaths:    []string{"/variables/temp"},
			wantExcerpts: refAt("variables"),
		},
		{
			name:         "automation trigger_variables",
			client:       automation(`{"trigger_variables":{"id":"sensor.temp"}}`),
			wantUsedIn:   "trigger_variables",
			wantPaths:    []string{"/trigger_variables/id"},
			wantExcerpts: refAt("trigger_variables"),
		},
		{
			name:         "automation blueprint input",
			client:       automation(`{"use_blueprint":{"path":"a/b.yaml","input":{"motion_entity":"sensor.temp","targets":["light.a","sensor.temp"]}}}`),
			wantUsedIn:   "blueprint_input",
			wantPaths:    []string{"/use_blueprint/input/motion_entity", "/use_blueprint/input/targets/1"},
			wantExcerpts: refAt("blueprint_input"),
		},
		{
			name:       "automation trigger and variables",
			client:     automation(`{"triggers":[{"trigger":"state","entity_id":"sensor.temp"}],"variables":{"t":"sensor.temp"}}`),
			wantUsedIn: "trigger, variables",
			wantPaths:  []string{"/triggers/0/entity_id", "/variables/t"},
			wantExcerpts: []UsageExcerpt{
				{Section: "trigger", Summary: "state sensor.temp"},
				{Section: "variables", Summary: "references sensor.temp"},
			},
		},
		{
			name:         "script variables",
			client:       script(`{"sequence":[],"variables":{"temp":"sensor.temp"}}`),
			wantUsedIn:   "variables",
			wantPaths:    []string{"/variables/temp"},
			wantExcerpts: refAt("variables"),
		},
		{
			name:         "script fields",
			client:       script(`{"sequence":[],"fields":{"source":{"default":"sensor.temp"}}}`),
			wantUsedIn:   "fields",
			wantPaths:    []string{"/fields/source/default"},
			wantExcerpts: refAt("fields"),
		},
		{
			name:         "script blueprint input",
			client:       script(`{"use_blueprint":{"path":"a/b.yaml","input":{"source":"sensor.temp"}}}`),
			wantUsedIn:   "blueprint_input",
			wantPaths:    []string{"/use_blueprint/input/source"},
			wantExcerpts: refAt("blueprint_input"),
		},
		{
			name:       "entity ID as a map key",
			client:     script(`{"sequence":[{"action":"scene.apply","data":{"entities":{"sensor.temp":"on"}}}]}`),
			wantUsedIn: "action",
			wantPaths:  []string{"/sequence/0/data/entities/sensor.temp"},
			wantExcerpts: []UsageExcerpt{
				{Section: "action", Summary: "service scene.apply"},
			},
		},
		{
			name:       "script variables and fields",
			client:     script(`{"sequence":[],"variables":{"t":"sensor.temp"},"fields":{"s":{"default":"sensor.temp"}}}`),
			wantUsedIn: "variables, fields",
			wantPaths:  []string{"/variables/t", "/fields/s/default"},
			wantExcerpts: []UsageExcerpt{
				{Section: "variables", Summary: "references sensor.temp"},
				{Section: "fields", Summary: "references sensor.temp"},
			},
		},
		{
			name:       "script sequence and variables stay action",
			client:     script(`{"sequence":[{"action":"light.turn_on","target":{"entity_id":"sensor.temp"}}],"variables":{"t":"sensor.temp"}}`),
			wantUsedIn: "action",
			wantPaths:  []string{"/sequence/0/target/entity_id", "/variables/t"},
			wantExcerpts: []UsageExcerpt{
				{Section: "action", Summary: "service light.turn_on"},
				{Section: "variables", Summary: "references sensor.temp"},
			},
		},
		{
			name: "automation longer IDs, alias and description",
			client: automation(`{"alias":"sensor.temp","description":"uses sensor.temp","variables":{"a":"sensor.temperature"},` +
				`"trigger_variables":{"a":"sensor.temp_2"},"use_blueprint":{"path":"sensor.temp","input":{"a":"binary_sensor.temp"}}}`),
		},
		{
			name: "script longer IDs, alias and description",
			client: script(`{"alias":"sensor.temp","description":"uses sensor.temp","sequence":[],"variables":{"a":"sensor.temperature"},` +
				`"fields":{"a":{"default":"sensor.temp_2"}},"use_blueprint":{"path":"sensor.temp","input":{"a":"binary_sensor.temp"}}}`),
		},
		{
			name:   "malformed blueprint reference",
			client: automation(`{"use_blueprint":"sensor.temp"}`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			args := map[string]any{attrEntityID: entityID, "format": formatJSON, "verbose": true}
			result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), tt.client, args)
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			text := result.Content[0].Text
			if tt.wantUsedIn == "" {
				if want := "error getting entity state: entity not found: sensor.temp" + unreferencedSuffix; !result.IsError || text != want {
					t.Errorf("IsError = %v, text = %q, want the error %q", result.IsError, text, want)
				}
				return
			}
			if result.IsError {
				t.Fatalf("IsError = true, want false: %s", text)
			}
			var analysis EntityAnalysis
			if err := json.Unmarshal([]byte(text), &analysis); err != nil {
				t.Fatalf("decoding analysis JSON: %v", err)
			}
			var usedIn string
			var paths []string
			var refPaths []ReferencePath
			var excerpts []UsageExcerpt
			for _, ref := range analysis.References.Automations {
				usedIn, refPaths, excerpts = strings.Join(ref.UsedIn, ", "), ref.Paths, ref.Excerpts
			}
			for _, ref := range analysis.References.Scripts {
				usedIn, refPaths, excerpts = ref.UsedIn, ref.Paths, ref.Excerpts
			}
			for _, p := range refPaths {
				paths = append(paths, p.Path)
			}
			if usedIn != tt.wantUsedIn {
				t.Errorf("used_in = %q, want %q", usedIn, tt.wantUsedIn)
			}
			if !slices.Equal(paths, tt.wantPaths) {
				t.Errorf("paths = %v, want %v", paths, tt.wantPaths)
			}
			if !slices.Equal(excerpts, tt.wantExcerpts) {
				t.Errorf("excerpts = %+v, want %+v", excerpts, tt.wantExcerpts)
			}

			natural := analyzeEntityCall(t, tt.client, entityID, "natural").Content[0].Text
			for _, want := range append([]string{strings.ReplaceAll(tt.wantUsedIn, "trigger, variables", "trigger+variables")}, tt.wantPaths...) {
				if !strings.Contains(natural, want) {
					t.Errorf("natural: want %q, got:\n%s", want, natural)
				}
			}
		})
	}
}

// TestHandleAnalyzeEntity_DashboardWithoutStoredConfigIsScanned pins that only
// HA's config_not_found (nothing is stored, e.g. the auto-generated default
// dashboard) counts as a scanned dashboard; any other rejection fails the source.
func TestHandleAnalyzeEntity_DashboardWithoutStoredConfigIsScanned(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want []string // failed sources
	}{
		{"no stored config", &homeassistant.CommandRejectedError{Code: "config_not_found", Message: "No config found."}, nil},
		{"other code", &homeassistant.CommandRejectedError{Code: "error", Message: "config_not_found"}, []string{"dashboards"}},
		{"same text without the code", errors.New("command failed: config_not_found - no config found"), []string{"dashboards"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockAnalysisClient{GetLovelaceConfigFn: func(context.Context, string) (map[string]any, error) {
				return nil, fmt.Errorf("get lovelace config failed: %w", tt.err)
			}}
			refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "light.kitchen").References
			if !slices.Equal(refs.FailedSources, tt.want) {
				t.Errorf("FailedSources = %v, want %v", refs.FailedSources, tt.want)
			}
			if got := slices.Contains(refs.ScannedSources, "dashboards"); got != (tt.want == nil) {
				t.Errorf("ScannedSources = %v, contains dashboards = %v", refs.ScannedSources, got)
			}
		})
	}
}

// TestHandleAnalyzeEntity_FailedStateListFailsGroups pins that an existing
// entity's groups, read from the state list, are not reported as scanned when
// that list could not be fetched.
func TestHandleAnalyzeEntity_FailedStateListFailsGroups(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{ // GetState answers with the mock's default state
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return nil, errors.New("states unavailable")
		},
	}

	refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "light.kitchen").References
	if slices.Contains(refs.ScannedSources, "groups") {
		t.Errorf("ScannedSources = %v, want no groups", refs.ScannedSources)
	}
	if !slices.Equal(refs.FailedSources, []string{"groups"}) {
		t.Errorf("FailedSources = %v, want [groups]", refs.FailedSources)
	}

	text := analyzeEntityCall(t, client, "light.kitchen", "natural").Content[0].Text
	want := formatScanFailureWarning([]ScanOutcome{{Source: "groups", Err: errors.New("states unavailable")}})
	if !strings.Contains(text, want) {
		t.Errorf("natural: want %q, got:\n%s", want, text)
	}
}

// TestHandleAnalyzeEntity_TransportFailureDoesNotScan pins that only a confirmed
// "no state and not registered" is scanned; an unanswered lookup is an error.
func TestHandleAnalyzeEntity_TransportFailureDoesNotScan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state func(context.Context, string) (*homeassistant.Entity, error)
	}{
		{"state lookup fails", func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, errors.New("connection lost")
		}},
		{"registry lookup fails", stateNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var scans atomic.Int32
			client := &mockAnalysisClient{
				GetStateFn:               tt.state,
				GetEntityRegistryEntryFn: registryEntryConnectionLost,
				ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
					scans.Add(1)
					return nil, nil
				},
			}
			result := analyzeEntityCall(t, client, "sensor.ghost", formatJSON)
			if !result.IsError || !strings.Contains(result.Content[0].Text, "connection lost") {
				t.Errorf("IsError = %v, text = %q, want an error naming the lost connection", result.IsError, result.Content[0].Text)
			}
			if got := scans.Load(); got != 0 {
				t.Errorf("automation scans = %d, want 0", got)
			}
		})
	}
}

// TestHandleAnalyzeEntity_RegistryTransportErrorIsNamed pins that a failed fresh
// registry lookup is named, so a transport failure never reads as "does not exist".
func TestHandleAnalyzeEntity_RegistryTransportErrorIsNamed(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn:               stateNotFound,
		GetEntityRegistryFn:      registryListOf(),
		GetEntityRegistryEntryFn: registryEntryConnectionLost,
	}

	result := analyzeEntityCall(t, client, "sensor.ghost", formatJSON)
	if !result.IsError {
		t.Fatalf("IsError = false, want true: %s", result.Content[0].Text)
	}
	text := result.Content[0].Text
	if !strings.HasPrefix(text, "error getting entity state: entity not found: sensor.ghost") {
		t.Errorf("text = %q, want it to start with the not-found text", text)
	}
	if !strings.Contains(text, "registry lookup failed: connection lost") {
		t.Errorf("text = %q, want it to contain %q", text, "registry lookup failed: connection lost")
	}
}

// TestAnalysisHandlers_FormatAnalysisNatural_NoState pins the natural header and
// summary of an entity analyzed from its registry entry.
func TestAnalysisHandlers_FormatAnalysisNatural_NoState(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	analysis := &EntityAnalysis{
		EntityID:     "binary_sensor.x",
		FriendlyName: "Phone AA",
		Domain:       "binary_sensor",
		NoState:      "disabled by user",
		Registry:     &RegistryInfo{DisabledBy: "user", HiddenBy: "integration", Labels: []string{"l1"}},
		References:   &EntityReferences{},
	}

	text := h.formatAnalysisNatural(analysis, false)
	first := firstLine(text)
	if want := "Phone AA (binary_sensor.x) has no state (disabled by user)"; first != want {
		t.Errorf("first line = %q, want %q", first, want)
	}
	if strings.Contains(first, " is ") {
		t.Errorf("first line = %q, want no \" is \" on it", first)
	}
	for _, want := range []string{"- Hidden by: integration", "- Labels: l1"} {
		if !strings.Contains(text, want) {
			t.Errorf("formatAnalysisNatural() missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Last changed") {
		t.Errorf("formatAnalysisNatural() want no \"Last changed\", got:\n%s", text)
	}

	summary := h.generateEntitySummary(analysis)
	if want := "'Phone AA' (binary_sensor) has no state (disabled by user)."; !strings.Contains(summary, want) {
		t.Errorf("generateEntitySummary() = %q, want it to contain %q", summary, want)
	}
}

// TestHandleAnalyzeEntity_StateTransportErrorDoesNotFallBack guards that only the
// ErrEntityNotFound sentinel opens the registry fallback.
func TestHandleAnalyzeEntity_StateTransportErrorDoesNotFallBack(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, errors.New("connection lost")
		},
		GetEntityRegistryEntryFn: func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
			t.Errorf("GetEntityRegistryEntry must not be called after a non-sentinel GetState error")
			return nil, errors.New("unexpected GetEntityRegistryEntry")
		},
	}

	result := analyzeEntityCall(t, client, "sensor.x", formatJSON)
	if !result.IsError {
		t.Fatalf("IsError = false, want true: %s", result.Content[0].Text)
	}
	if got, want := result.Content[0].Text, "error getting entity state: connection lost"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// TestHandleAnalyzeEntity_WithStateHasNoNoStateKey guards that an entity with a
// state keeps today's JSON shape (no "no_state" key).
func TestHandleAnalyzeEntity_WithStateHasNoNoStateKey(t *testing.T) {
	t.Parallel()

	result := analyzeEntityCall(t, &mockAnalysisClient{}, "light.kitchen", formatJSON)
	if result.IsError {
		t.Fatalf("IsError = true, want false: %s", result.Content[0].Text)
	}
	if raw := result.Content[0].Text; strings.Contains(raw, `"no_state"`) {
		t.Errorf("json output contains \"no_state\" for an entity with a state:\n%s", raw)
	}
}

func TestAnalysisHandlers_handleGetEntityDependencies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAnalysisClient
		wantContains string
		wantError    bool
	}{
		{
			name: "success automation json format",
			args: map[string]any{
				"entity_id": "automation.test_automation",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{
						EntityID:     "automation.test_automation",
						FriendlyName: "Test Automation",
						Config: &homeassistant.AutomationConfig{
							Triggers: []any{
								map[string]any{"platform": "state", "entity_id": "light.living_room"},
							},
							Actions: []any{
								map[string]any{"service": "light.turn_on"},
							},
						},
					}, nil
				},
			},
			wantContains: "automation.test_automation",
			wantError:    false,
		},
		{
			name: "success script json format",
			args: map[string]any{
				"entity_id": "script.test_script",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: "script.test_script",
						State:    "off",
						Attributes: map[string]any{
							"friendly_name": "Test Script",
						},
					}, nil
				},
				GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
					return &homeassistant.ScriptConfig{
						Sequence: []any{map[string]any{"service": "light.turn_off"}},
					}, nil
				},
			},
			wantContains: "light.turn_off",
			wantError:    false,
		},
		{
			name: "success automation natural format default",
			args: map[string]any{
				"entity_id": "automation.kitchen_lights",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{
						EntityID:     "automation.kitchen_lights",
						FriendlyName: "Kitchen Lights",
						Config: &homeassistant.AutomationConfig{
							Triggers: []any{
								map[string]any{"platform": "state", "entity_id": "binary_sensor.motion_kitchen"},
							},
							Conditions: []any{
								map[string]any{"condition": "state", "entity_id": "input_boolean.guest_mode"},
							},
							Actions: []any{
								map[string]any{"service": "light.turn_on", "target": map[string]any{"entity_id": "light.kitchen"}},
							},
						},
					}, nil
				},
			},
			wantContains: "Dependencies",
			wantError:    false,
		},
		{
			name: "success automation natural format explicit",
			args: map[string]any{
				"entity_id": "automation.kitchen_lights",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{
						EntityID:     "automation.kitchen_lights",
						FriendlyName: "Kitchen Lights",
						Config: &homeassistant.AutomationConfig{
							Triggers: []any{
								map[string]any{"platform": "state", "entity_id": "binary_sensor.motion_kitchen"},
							},
						},
					}, nil
				},
			},
			wantContains: "automation",
			wantError:    false,
		},
		{
			name:         "missing entity_id",
			args:         map[string]any{"format": "json"},
			client:       &mockAnalysisClient{},
			wantContains: "entity_id is required",
			wantError:    true,
		},
		{
			name: "invalid entity_id",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client:       &mockAnalysisClient{},
			wantContains: "must be an automation or script",
			wantError:    true,
		},
		{
			name: "automation not found",
			args: map[string]any{
				"entity_id": "automation.nonexistent",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return nil, errors.New("not found")
				},
			},
			wantContains: "Error getting dependencies",
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewAnalysisHandlers()
			result, err := h.handleGetEntityDependencies(context.Background(), tt.client, tt.args)

			if err != nil {
				t.Errorf("handleGetEntityDependencies() returned error: %v", err)
				return
			}

			if result == nil {
				t.Fatal("handleGetEntityDependencies() returned nil result")
			}

			if result.IsError != tt.wantError {
				t.Errorf("handleGetEntityDependencies() IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Fatal("handleGetEntityDependencies() returned empty content")
			}

			text := result.Content[0].Text
			if !strings.Contains(text, tt.wantContains) {
				t.Errorf("handleGetEntityDependencies() result = %q, want to contain %q", text, tt.wantContains)
			}
		})
	}
}

func TestRegisterAnalysisTools(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	RegisterAnalysisTools(registry, NewConfigLoader())

	tools := registry.ListTools()
	if len(tools) != 2 {
		t.Errorf("RegisterAnalysisTools() registered %d tools, want 2", len(tools))
	}
}

func TestAnalysisHandlers_matchAreaIDField(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		field  any
		areaID string
		want   bool
	}{
		{
			name:   "nil field returns false",
			field:  nil,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "matching string field",
			field:  "living_room",
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "non-matching string field",
			field:  "bedroom",
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "matching in slice field",
			field:  []any{"bedroom", "living_room", "kitchen"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "not matching in slice field",
			field:  []any{"bedroom", "kitchen"},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "empty slice field",
			field:  []any{},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "slice with non-string elements",
			field:  []any{123, true, nil},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "unsupported type returns false",
			field:  123,
			areaID: "living_room",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.matchAreaIDField(tt.field, tt.areaID)
			if got != tt.want {
				t.Errorf("matchAreaIDField() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_searchAreaInMap(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		m      map[string]any
		areaID string
		want   bool
	}{
		{
			name:   "direct area_id string match",
			m:      map[string]any{"area_id": "living_room"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "direct area_id slice match",
			m:      map[string]any{"area_id": []any{"bedroom", "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "target.area_id string match",
			m:      map[string]any{"target": map[string]any{"area_id": "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "target.area_id slice match",
			m:      map[string]any{"target": map[string]any{"area_id": []any{"living_room"}}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "nested match in subvalue",
			m:      map[string]any{"data": map[string]any{"area_id": "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "deeply nested match",
			m:      map[string]any{"outer": map[string]any{"inner": map[string]any{"area_id": "living_room"}}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "no match",
			m:      map[string]any{"area_id": "bedroom", "target": map[string]any{"area_id": "kitchen"}},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "empty map",
			m:      map[string]any{},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "target is not a map",
			m:      map[string]any{"target": "not_a_map"},
			areaID: "living_room",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.searchAreaInMap(tt.m, tt.areaID)
			if got != tt.want {
				t.Errorf("searchAreaInMap() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_searchAreaInValue(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		val    any
		areaID string
		want   bool
	}{
		{
			name:   "nil value returns false",
			val:    nil,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "matching string",
			val:    "living_room",
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "non-matching string",
			val:    "bedroom",
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "slice with match",
			val:    []any{"bedroom", "living_room"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "slice without match",
			val:    []any{"bedroom", "kitchen"},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "map with area_id match",
			val:    map[string]any{"area_id": "living_room"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "unsupported type returns false",
			val:    123,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "bool type returns false",
			val:    true,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "float type returns false",
			val:    3.14,
			areaID: "living_room",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.searchAreaInValue(tt.val, tt.areaID)
			if got != tt.want {
				t.Errorf("searchAreaInValue() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_shouldRecurseIntoKey(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name string
		key  string
		want bool
	}{
		{name: "data key should recurse", key: "data", want: true},
		{name: "choose key should recurse", key: "choose", want: true},
		{name: "sequence key should recurse", key: "sequence", want: true},
		{name: "conditions key should recurse", key: "conditions", want: true},
		{name: "then key should recurse", key: "then", want: true},
		{name: "else key should recurse", key: "else", want: true},
		{name: "default key should recurse", key: "default", want: true},
		{name: "entity_id key should not recurse", key: "entity_id", want: false},
		{name: "service key should not recurse", key: "service", want: false},
		{name: "random key should not recurse", key: "random_key", want: false},
		{name: "empty key should not recurse", key: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.shouldRecurseIntoKey(tt.key)
			if got != tt.want {
				t.Errorf("shouldRecurseIntoKey(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_extractDependenciesRecursive(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name       string
		val        any
		wantCount  int
		wantEntity string
	}{
		{
			name:      "nil value returns empty",
			val:       nil,
			wantCount: 0,
		},
		{
			name:       "map with entity_id",
			val:        map[string]any{"entity_id": "light.living_room", "platform": "state"},
			wantCount:  1,
			wantEntity: "light.living_room",
		},
		{
			name: "map with target.entity_id",
			val: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": "light.bedroom"},
			},
			wantCount:  1,
			wantEntity: "light.bedroom",
		},
		{
			name: "slice with multiple entities",
			val: []any{
				map[string]any{"entity_id": "light.living_room"},
				map[string]any{"entity_id": "light.bedroom"},
			},
			wantCount: 2,
		},
		{
			name: "nested structure with choose",
			val: map[string]any{
				"choose": []any{
					map[string]any{
						"conditions": []any{
							map[string]any{"entity_id": "sensor.motion"},
						},
						"sequence": []any{
							map[string]any{"entity_id": "light.hallway"},
						},
					},
				},
			},
			wantCount: 2,
		},
		{
			name: "entity_id as slice",
			val: map[string]any{
				"entity_id": []any{"light.one", "light.two"},
			},
			wantCount:  2,
			wantEntity: "light.two",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]DependencyEntry)
			h.extractDependenciesRecursive(tt.val, seen)

			if len(seen) != tt.wantCount {
				t.Errorf("extractDependenciesRecursive() found %d entities, want %d", len(seen), tt.wantCount)
			}

			if tt.wantEntity != "" {
				if _, exists := seen[tt.wantEntity]; !exists {
					t.Errorf("extractDependenciesRecursive() did not find expected entity %q", tt.wantEntity)
				}
			}
		})
	}
}

func TestAnalysisHandlers_extractDirectEntityDependency(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name            string
		m               map[string]any
		preSeen         map[string]DependencyEntry
		wantCount       int
		wantEntity      string
		wantType        string
		wantEntities    []string
		wantDescription string
	}{
		{
			name:      "empty map",
			m:         map[string]any{},
			wantCount: 0,
		},
		{
			name:       "map with entity_id and platform",
			m:          map[string]any{"entity_id": "sensor.temp", "platform": "state"},
			wantCount:  1,
			wantEntity: "sensor.temp",
			wantType:   "state",
		},
		{
			name:       "map with entity_id and service",
			m:          map[string]any{"entity_id": "light.test", "service": "light.turn_on"},
			wantCount:  1,
			wantEntity: "light.test",
			wantType:   "service_call",
		},
		{
			name:       "duplicate entity not added",
			m:          map[string]any{"entity_id": "light.existing"},
			preSeen:    map[string]DependencyEntry{"light.existing": {EntityID: "light.existing", Type: "original"}},
			wantCount:  1,
			wantEntity: "light.existing",
		},
		{
			name: "list entity_id adds every entity",
			m: map[string]any{
				"platform":  "state",
				"entity_id": []any{"binary_sensor.a", "binary_sensor.b"},
				"to":        "on",
			},
			wantCount:       2,
			wantEntities:    []string{"binary_sensor.a", "binary_sensor.b"},
			wantType:        "state",
			wantDescription: "State changes to 'on'",
		},
		{
			name:         "list entity_id skips non-string and empty items",
			m:            map[string]any{"entity_id": []any{"light.a", 42, ""}},
			wantCount:    1,
			wantEntities: []string{"light.a"},
		},
		{
			name:      "empty list entity_id",
			m:         map[string]any{"entity_id": []any{}},
			wantCount: 0,
		},
		{
			name:         "list entity_id keeps earlier entry and adds the rest",
			m:            map[string]any{"entity_id": []any{"light.existing", "light.new"}},
			preSeen:      map[string]DependencyEntry{"light.existing": {EntityID: "light.existing", Type: "original"}},
			wantCount:    2,
			wantEntities: []string{"light.existing", "light.new"},
		},
		{
			name:         "comma-separated entity_id string adds every entity",
			m:            map[string]any{"entity_id": "light.a, light.b"},
			wantCount:    2,
			wantEntities: []string{"light.a", "light.b"},
		},
		{
			name:         "lenient: comma inside a list item is split too (HA rejects this config)",
			m:            map[string]any{"entity_id": []any{"light.a, light.b", "light.c"}},
			wantCount:    3,
			wantEntities: []string{"light.a", "light.b", "light.c"},
		},
		{
			name:         "trailing comma drops the empty part",
			m:            map[string]any{"entity_id": "light.a,"},
			wantCount:    1,
			wantEntities: []string{"light.a"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]DependencyEntry)
			maps.Copy(seen, tt.preSeen)

			h.extractDirectEntityDependency(tt.m, seen)

			if len(seen) != tt.wantCount {
				t.Errorf("extractDirectEntityDependency() found %d entities, want %d", len(seen), tt.wantCount)
			}

			for id, pre := range tt.preSeen {
				if seen[id] != pre {
					t.Errorf("extractDirectEntityDependency() overwrote %q: got %+v, want %+v", id, seen[id], pre)
				}
			}

			if tt.wantEntity != "" && tt.wantType != "" {
				if entry, exists := seen[tt.wantEntity]; exists && entry.Type != tt.wantType {
					t.Errorf("extractDirectEntityDependency() type = %q, want %q", entry.Type, tt.wantType)
				}
			}

			for _, id := range tt.wantEntities {
				entry, exists := seen[id]
				if !exists {
					t.Errorf("extractDirectEntityDependency() did not find expected entity %q", id)
					continue
				}
				if _, pre := tt.preSeen[id]; pre {
					continue
				}
				if entry.Type != tt.wantType {
					t.Errorf("extractDirectEntityDependency() %q type = %q, want %q", id, entry.Type, tt.wantType)
				}
				if tt.wantDescription != "" && entry.Description != tt.wantDescription {
					t.Errorf("extractDirectEntityDependency() %q description = %q, want %q", id, entry.Description, tt.wantDescription)
				}
			}
		})
	}
}

func TestAnalysisHandlers_extractTargetEntityDependency(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name         string
		m            map[string]any
		wantCount    int
		wantEntity   string
		wantEntities []string
	}{
		{
			name:      "no target field",
			m:         map[string]any{"entity_id": "light.test"},
			wantCount: 0,
		},
		{
			name:      "target is not a map",
			m:         map[string]any{"target": "not_a_map"},
			wantCount: 0,
		},
		{
			name: "target with entity_id",
			m: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": "light.target"},
			},
			wantCount:  1,
			wantEntity: "light.target",
		},
		{
			name: "target without entity_id",
			m: map[string]any{
				"target": map[string]any{"area_id": "living_room"},
			},
			wantCount: 0,
		},
		{
			name: "target with list entity_id adds every entity",
			m: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": []any{"light.a", "light.b"}},
			},
			wantCount:    2,
			wantEntities: []string{"light.a", "light.b"},
		},
		{
			name: "target with comma-separated entity_id adds every entity",
			m: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": "light.a,light.b"},
			},
			wantCount:    2,
			wantEntities: []string{"light.a", "light.b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]DependencyEntry)
			h.extractTargetEntityDependency(tt.m, seen)

			if len(seen) != tt.wantCount {
				t.Errorf("extractTargetEntityDependency() found %d entities, want %d", len(seen), tt.wantCount)
			}

			if tt.wantEntity != "" {
				if entry, exists := seen[tt.wantEntity]; !exists {
					t.Errorf("extractTargetEntityDependency() did not find expected entity %q", tt.wantEntity)
				} else if entry.Type != "target" {
					t.Errorf("extractTargetEntityDependency() type = %q, want 'target'", entry.Type)
				}
			}

			for _, id := range tt.wantEntities {
				entry, exists := seen[id]
				if !exists {
					t.Errorf("extractTargetEntityDependency() did not find expected entity %q", id)
					continue
				}
				if entry.Type != "target" || entry.Description != "Action target" {
					t.Errorf("extractTargetEntityDependency() %q = %+v, want type 'target', description 'Action target'", id, entry)
				}
			}
		})
	}
}

func TestAnalysisHandlers_dependenciesToSortedSlice(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name string
		seen map[string]DependencyEntry
		want []string
	}{
		{
			name: "empty map",
			seen: map[string]DependencyEntry{},
			want: []string{},
		},
		{
			name: "single entry",
			seen: map[string]DependencyEntry{
				"light.test": {EntityID: "light.test"},
			},
			want: []string{"light.test"},
		},
		{
			name: "multiple entries sorted",
			seen: map[string]DependencyEntry{
				"sensor.z": {EntityID: "sensor.z"},
				"light.a":  {EntityID: "light.a"},
				"switch.m": {EntityID: "switch.m"},
			},
			want: []string{"light.a", "sensor.z", "switch.m"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := h.dependenciesToSortedSlice(tt.seen)

			if len(result) != len(tt.want) {
				t.Errorf("dependenciesToSortedSlice() returned %d entries, want %d", len(result), len(tt.want))
				return
			}

			for i, expected := range tt.want {
				if result[i].EntityID != expected {
					t.Errorf("dependenciesToSortedSlice()[%d] = %q, want %q", i, result[i].EntityID, expected)
				}
			}
		})
	}
}

func TestAnalysisHandlers_searchAreaInSlice(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		items  []any
		areaID string
		want   bool
	}{
		{
			name:   "empty slice",
			items:  []any{},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "direct string match in slice",
			items:  []any{"bedroom", "living_room", "kitchen"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "map with area_id in slice",
			items:  []any{map[string]any{"area_id": "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "nested slice with match",
			items:  []any{[]any{"living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "no match in slice",
			items:  []any{"bedroom", map[string]any{"area_id": "kitchen"}},
			areaID: "living_room",
			want:   false,
		},
		{
			name: "complex Home Assistant action structure",
			items: []any{
				map[string]any{
					"service": "light.turn_on",
					"target": map[string]any{
						"area_id": "living_room",
					},
				},
			},
			areaID: "living_room",
			want:   true,
		},
		{
			name: "multiple areas in target",
			items: []any{
				map[string]any{
					"service": "light.turn_off",
					"target": map[string]any{
						"area_id": []any{"bedroom", "living_room"},
					},
				},
			},
			areaID: "living_room",
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.searchAreaInSlice(tt.items, tt.areaID)
			if got != tt.want {
				t.Errorf("searchAreaInSlice() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisSnapshot_FindEntityRegistryEntry(t *testing.T) {
	t.Parallel()

	snapshot := &AnalysisSnapshot{
		EntityRegistry: []homeassistant.EntityRegistryEntry{
			{EntityID: "light.living_room", Platform: "hue"},
			{EntityID: "sensor.temp", Platform: "mqtt"},
		},
	}

	tests := []struct {
		name     string
		entityID string
		wantNil  bool
		wantPlat string
	}{
		{
			name:     "found entity",
			entityID: "light.living_room",
			wantNil:  false,
			wantPlat: "hue",
		},
		{
			name:     "found second entity",
			entityID: "sensor.temp",
			wantNil:  false,
			wantPlat: "mqtt",
		},
		{
			name:     "not found returns nil",
			entityID: "switch.nonexistent",
			wantNil:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := snapshot.FindEntityRegistryEntry(tt.entityID)
			if tt.wantNil {
				if result != nil {
					t.Errorf("FindEntityRegistryEntry() = %v, want nil", result)
				}
				return
			}
			if result == nil {
				t.Fatal("FindEntityRegistryEntry() returned nil, want non-nil")
			}
			if result.Platform != tt.wantPlat {
				t.Errorf("FindEntityRegistryEntry().Platform = %q, want %q", result.Platform, tt.wantPlat)
			}
		})
	}
}

func TestAnalysisSnapshot_FindAreaByID(t *testing.T) {
	t.Parallel()

	snapshot := &AnalysisSnapshot{
		AreaRegistry: []homeassistant.AreaRegistryEntry{
			{AreaID: "living_room", Name: "Living Room"},
			{AreaID: "bedroom", Name: "Bedroom"},
		},
	}

	tests := []struct {
		name     string
		areaID   string
		wantNil  bool
		wantName string
	}{
		{
			name:     "found area",
			areaID:   "living_room",
			wantNil:  false,
			wantName: "Living Room",
		},
		{
			name:     "found second area",
			areaID:   "bedroom",
			wantNil:  false,
			wantName: "Bedroom",
		},
		{
			name:    "not found returns nil",
			areaID:  "nonexistent",
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := snapshot.FindAreaByID(tt.areaID)
			if tt.wantNil {
				if result != nil {
					t.Errorf("FindAreaByID() = %v, want nil", result)
				}
				return
			}
			if result == nil {
				t.Fatal("FindAreaByID() returned nil, want non-nil")
			}
			if result.Name != tt.wantName {
				t.Errorf("FindAreaByID().Name = %q, want %q", result.Name, tt.wantName)
			}
		})
	}
}

func TestAnalysisHandlers_extractRegistryInfo(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name     string
		snapshot *AnalysisSnapshot
		entityID string
		wantNil  bool
		check    func(t *testing.T, reg *RegistryInfo)
	}{
		{
			name: "entity not in registry returns nil",
			snapshot: &AnalysisSnapshot{
				EntityRegistry: []homeassistant.EntityRegistryEntry{},
			},
			entityID: "light.unknown",
			wantNil:  true,
		},
		{
			name: "entity with full device and area",
			snapshot: &AnalysisSnapshot{
				EntityRegistry: []homeassistant.EntityRegistryEntry{
					{
						EntityID: "light.bulb",
						Platform: "hue",
						DeviceID: "device_abc",
						AreaID:   "living_room",
					},
				},
				DeviceRegistry: []homeassistant.DeviceRegistryEntry{
					{
						ID:           "device_abc",
						Name:         "Hue Bulb",
						Manufacturer: "Signify",
						Model:        "LCA001",
					},
				},
				AreaRegistry: []homeassistant.AreaRegistryEntry{
					{AreaID: "living_room", Name: "Living Room"},
				},
			},
			entityID: "light.bulb",
			wantNil:  false,
			check: func(t *testing.T, reg *RegistryInfo) {
				t.Helper()
				if reg.Platform != "hue" {
					t.Errorf("Platform = %q, want %q", reg.Platform, "hue")
				}
				if reg.AreaID != "living_room" {
					t.Errorf("AreaID = %q, want %q", reg.AreaID, "living_room")
				}
				if reg.AreaName != "Living Room" {
					t.Errorf("AreaName = %q, want %q", reg.AreaName, "Living Room")
				}
				if reg.DeviceID != "device_abc" {
					t.Errorf("DeviceID = %q, want %q", reg.DeviceID, "device_abc")
				}
				if reg.DeviceName != "Hue Bulb" {
					t.Errorf("DeviceName = %q, want %q", reg.DeviceName, "Hue Bulb")
				}
				if reg.Manufacturer != "Signify" {
					t.Errorf("Manufacturer = %q, want %q", reg.Manufacturer, "Signify")
				}
				if reg.Model != "LCA001" {
					t.Errorf("Model = %q, want %q", reg.Model, "LCA001")
				}
			},
		},
		{
			name: "device area fallback when entity has no direct area",
			snapshot: &AnalysisSnapshot{
				EntityRegistry: []homeassistant.EntityRegistryEntry{
					{EntityID: "light.bulb", Platform: "hue", DeviceID: "device_abc"},
				},
				DeviceRegistry: []homeassistant.DeviceRegistryEntry{
					{ID: "device_abc", Name: "Hue Bulb", AreaID: "bedroom"},
				},
				AreaRegistry: []homeassistant.AreaRegistryEntry{
					{AreaID: "bedroom", Name: "Bedroom"},
				},
			},
			entityID: "light.bulb",
			wantNil:  false,
			check: func(t *testing.T, reg *RegistryInfo) {
				t.Helper()
				if reg.AreaID != "bedroom" {
					t.Errorf("AreaID = %q, want %q (device fallback)", reg.AreaID, "bedroom")
				}
				if reg.AreaName != "Bedroom" {
					t.Errorf("AreaName = %q, want %q", reg.AreaName, "Bedroom")
				}
			},
		},
		{
			name: "device NameByUser takes precedence over Name",
			snapshot: &AnalysisSnapshot{
				EntityRegistry: []homeassistant.EntityRegistryEntry{
					{EntityID: "light.x", Platform: "hue", DeviceID: "dev1"},
				},
				DeviceRegistry: []homeassistant.DeviceRegistryEntry{
					{ID: "dev1", Name: "Original Name", NameByUser: "Custom Name"},
				},
			},
			entityID: "light.x",
			wantNil:  false,
			check: func(t *testing.T, reg *RegistryInfo) {
				t.Helper()
				if reg.DeviceName != "Custom Name" {
					t.Errorf("DeviceName = %q, want %q", reg.DeviceName, "Custom Name")
				}
			},
		},
		{
			name: "labels and aliases populated",
			snapshot: &AnalysisSnapshot{
				EntityRegistry: []homeassistant.EntityRegistryEntry{
					{
						EntityID:   "light.tagged",
						Platform:   "hue",
						Labels:     []string{"indoor", "smart"},
						Aliases:    []string{"living room light"},
						DisabledBy: "user",
						HiddenBy:   "integration",
					},
				},
			},
			entityID: "light.tagged",
			wantNil:  false,
			check: func(t *testing.T, reg *RegistryInfo) {
				t.Helper()
				if len(reg.Labels) != 2 || reg.Labels[0] != "indoor" {
					t.Errorf("Labels = %v, want [indoor, smart]", reg.Labels)
				}
				if len(reg.Aliases) != 1 || reg.Aliases[0] != "living room light" {
					t.Errorf("Aliases = %v, want [living room light]", reg.Aliases)
				}
				if reg.DisabledBy != "user" {
					t.Errorf("DisabledBy = %q, want %q", reg.DisabledBy, "user")
				}
				if reg.HiddenBy != "integration" {
					t.Errorf("HiddenBy = %q, want %q", reg.HiddenBy, "integration")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg := h.extractRegistryInfo(tt.snapshot, tt.entityID)
			if tt.wantNil {
				if reg != nil {
					t.Errorf("extractRegistryInfo() = %v, want nil", reg)
				}
				return
			}
			if reg == nil {
				t.Fatal("extractRegistryInfo() returned nil, want non-nil")
			}
			if tt.check != nil {
				tt.check(t, reg)
			}
		})
	}
}

func TestAnalysisHandlers_formatRegistry(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name            string
		reg             *RegistryInfo
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "full details",
			reg: &RegistryInfo{
				Platform:     "hue",
				AreaID:       "living_room",
				AreaName:     "Living Room",
				DeviceName:   "Hue Bulb",
				Manufacturer: "Signify",
				Model:        "LCA001",
				Labels:       []string{"indoor"},
				Aliases:      []string{"hall light"},
			},
			wantContains: []string{
				"Registry:",
				"Platform: hue",
				"Area: Living Room (living_room)",
				"Device: Hue Bulb [Signify LCA001]",
				"Labels: indoor",
				"Aliases: hall light",
			},
		},
		{
			name: "area id only when name missing",
			reg: &RegistryInfo{
				AreaID: "office",
			},
			wantContains:    []string{"Area: office"},
			wantNotContains: []string{"("},
		},
		{
			name: "disabled and hidden",
			reg: &RegistryInfo{
				Platform:   "mqtt",
				DisabledBy: "user",
				HiddenBy:   "integration",
			},
			wantContains: []string{
				"Platform: mqtt",
				"Disabled by: user",
				"Hidden by: integration",
			},
		},
		{
			name: "device with no name shows manufacturer model",
			reg: &RegistryInfo{
				Manufacturer: "Sonoff",
				Model:        "ZBMINI",
			},
			wantContains: []string{"Device: Sonoff ZBMINI"},
		},
		{
			name:            "empty registry no device line",
			reg:             &RegistryInfo{Platform: "hue"},
			wantContains:    []string{"Platform: hue"},
			wantNotContains: []string{"Device:", "Area:", "Labels:", "Aliases:"},
		},
		{
			name: "device line carries the device id",
			reg: &RegistryInfo{
				DeviceID:     "dev1",
				DeviceName:   "Hue Bulb",
				Manufacturer: "Signify",
				Model:        "LCA001",
			},
			wantContains: []string{"- Device: Hue Bulb [Signify LCA001] (dev1)"},
		},
		{
			name:         "device id alone",
			reg:          &RegistryInfo{DeviceID: "dev9"},
			wantContains: []string{"- Device: dev9"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parts := h.formatRegistry([]string{}, tt.reg)
			output := strings.Join(parts, "\n")

			for _, want := range tt.wantContains {
				if !strings.Contains(output, want) {
					t.Errorf("formatRegistry() output missing %q, got:\n%s", want, output)
				}
			}
			for _, notWant := range tt.wantNotContains {
				if strings.Contains(output, notWant) {
					t.Errorf("formatRegistry() output should not contain %q, got:\n%s", notWant, output)
				}
			}
		})
	}
}

func TestAnalysisHandlers_handleAnalyzeEntity_withRegistry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAnalysisClient
		wantContains []string
	}{
		{
			name: "natural format includes registry section",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
				GetEntityRegistryFn: func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID: "light.living_room",
							Platform: "hue",
							DeviceID: "dev1",
							AreaID:   "living_room",
						},
					}, nil
				},
				GetDeviceRegistryFn: func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "dev1", Name: "Hue Bulb", Manufacturer: "Signify", Model: "LCA001"},
					}, nil
				},
				GetAreaRegistryFn: func(_ context.Context) ([]homeassistant.AreaRegistryEntry, error) {
					return []homeassistant.AreaRegistryEntry{
						{AreaID: "living_room", Name: "Living Room"},
					}, nil
				},
			},
			wantContains: []string{"Platform:", "Area:", "Device:"},
		},
		{
			name: "json format includes registry field",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{},
					}, nil
				},
				GetEntityRegistryFn: func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "light.living_room", Platform: "hue"},
					}, nil
				},
			},
			wantContains: []string{`"registry"`, `"platform"`},
		},
		{
			name: "no registry entry results in no registry section",
			args: map[string]any{
				"entity_id": "light.virtual",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.virtual",
						State:      "on",
						Attributes: map[string]any{},
					}, nil
				},
			},
			wantContains: []string{"light.virtual"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewAnalysisHandlers()
			result, err := h.handleAnalyzeEntity(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleAnalyzeEntity() returned error: %v", err)
			}
			if result == nil || len(result.Content) == 0 {
				t.Fatal("handleAnalyzeEntity() returned nil/empty result")
			}

			text := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(text, want) {
					t.Errorf("output missing %q, got:\n%s", want, text)
				}
			}
		})
	}
}

func TestAnalysisHandlers_formatHistory(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name            string
		history         []HistoryEntry
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "shows up to 10 most recent entries",
			history: []HistoryEntry{
				{State: "state_1", LastChanged: "2024-01-01T00:00:00Z"},
				{State: "state_2", LastChanged: "2024-01-01T01:00:00Z"},
				{State: "state_3", LastChanged: "2024-01-01T02:00:00Z"},
				{State: "state_4", LastChanged: "2024-01-01T03:00:00Z"},
				{State: "state_5", LastChanged: "2024-01-01T04:00:00Z"},
				{State: "state_6", LastChanged: "2024-01-01T05:00:00Z"},
				{State: "state_7", LastChanged: "2024-01-01T06:00:00Z"},
				{State: "state_8", LastChanged: "2024-01-01T07:00:00Z"},
				{State: "state_9", LastChanged: "2024-01-01T08:00:00Z"},
				{State: "state_10", LastChanged: "2024-01-01T09:00:00Z"},
				{State: "state_11", LastChanged: "2024-01-01T10:00:00Z"},
				{State: "state_12", LastChanged: "2024-01-01T11:00:00Z"},
			},
			// Should show newest 10 (state_3 through state_12)
			wantContains:    []string{"state_12", "state_11", "state_10", "state_9", "state_8", "state_7", "state_6", "state_5", "state_4", "state_3", "Showing 10 of 12"},
			wantNotContains: []string{"- State: state_1 at", "- State: state_2 at"},
		},
		{
			name: "shows all when less than 10",
			history: []HistoryEntry{
				{State: "state_1", LastChanged: "2024-01-01T00:00:00Z"},
				{State: "state_2", LastChanged: "2024-01-01T01:00:00Z"},
				{State: "state_3", LastChanged: "2024-01-01T02:00:00Z"},
			},
			wantContains:    []string{"state_1", "state_2", "state_3", "3 state changes"},
			wantNotContains: []string{"Showing"},
		},
		{
			name:            "empty history",
			history:         []HistoryEntry{},
			wantContains:    []string{"0 state changes"},
			wantNotContains: []string{"Showing"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parts := h.formatHistory([]string{}, tt.history)
			output := strings.Join(parts, "\n")

			for _, want := range tt.wantContains {
				if !strings.Contains(output, want) {
					t.Errorf("Expected output to contain %q, got: %s", want, output)
				}
			}

			for _, notWant := range tt.wantNotContains {
				if strings.Contains(output, notWant) {
					t.Errorf("Expected output NOT to contain %q, got: %s", notWant, output)
				}
			}
		})
	}
}

// TestAnalysisHandlers_ScriptSceneGroupReferences tests that handleAnalyzeEntity
// correctly populates script, scene, and group references in the analysis.
func TestAnalysisHandlers_ScriptSceneGroupReferences(t *testing.T) {
	t.Parallel()

	entityID := "light.kitchen"

	t.Run("script references entity in sequence", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{
					{EntityID: "script.kitchen_scene", Attributes: map[string]any{"friendly_name": "Kitchen Scene"}},
				}, nil
			},
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
				return &homeassistant.ScriptConfig{
					Sequence: []any{
						map[string]any{"entity_id": entityID, "action": "light.turn_on"},
					},
				}, nil
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %v", result.Content)
		}
		// The analysis should find the script reference - its config is read via
		// GetScriptConfig (real Home Assistant does not expose "sequence" as a
		// state attribute, so ListScripts' Attributes cannot be used here), the
		// friendly name comes from the listed script's state attributes.
		content := result.Content[0].Text
		if !strings.Contains(content, "Kitchen Scene") {
			t.Errorf("expected script reference to be found, got: %s", content[:min(500, len(content))])
		}
	})

	t.Run("scene references entity", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScenesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{
					{
						EntityID: "scene.kitchen_bright",
						Attributes: map[string]any{
							"friendly_name": "Kitchen Bright",
							"entity_id":     []any{entityID, "light.other"},
						},
					},
				}, nil
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %v", result.Content)
		}
	})

	t.Run("group entity contains target", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{
					{
						EntityID: "group.kitchen_lights",
						Attributes: map[string]any{
							"friendly_name": "Kitchen Lights",
							"entity_id":     []any{entityID, "light.counter"},
						},
					},
				}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %v", result.Content)
		}
		content := result.Content[0].Text
		// With a group reference, the output should mention groups
		if !strings.Contains(content, "group") && !strings.Contains(content, "Groups") {
			t.Logf("analysis result (group may be shown differently): %s", content[:min(400, len(content))])
		}
	})

	t.Run("scripts error does not fail analysis", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("scripts unavailable")
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		// Should succeed even if scripts listing failed
		if result.IsError {
			t.Fatalf("should not fail when scripts are unavailable: %v", result.Content)
		}
	})

	t.Run("scenes error does not fail analysis", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScenesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("scenes unavailable")
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("should not fail when scenes are unavailable: %v", result.Content)
		}
	})
}

// TestAnalysisHandlers_FormatReferences tests formatReferences with scripts, scenes, and groups.
func TestAnalysisHandlers_FormatReferences(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	refs := &EntityReferences{
		Automations: []AutomationReference{
			{EntityID: "automation.lights", Alias: "Turn on Lights", State: "on", UsedIn: []string{"trigger"}},
		},
		Scripts: []ScriptReference{
			{EntityID: "script.morning", FriendlyName: "Morning Script", UsedIn: "action"},
		},
		Scenes: []SceneReference{
			{EntityID: "scene.bright", FriendlyName: "Bright Scene"},
		},
		Groups:          []string{"group.lights", "group.all"},
		AreaReferences:  []AreaReference{{EntityID: "automation.lights", AreaID: "living_room"}},
		TotalReferences: 5,
	}

	var parts []string
	parts = h.formatReferences(parts, refs, false)

	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "References") {
		t.Errorf("formatReferences should contain 'References', got: %s", result)
	}
	if !strings.Contains(result, "Turn on Lights") {
		t.Errorf("formatReferences should contain automation alias, got: %s", result)
	}
	if !strings.Contains(result, "Morning Script") {
		t.Errorf("formatReferences should contain script name, got: %s", result)
	}
	if !strings.Contains(result, "scene.bright") {
		t.Errorf("formatReferences should contain scene, got: %s", result)
	}
	if !strings.Contains(result, "group.lights") {
		t.Errorf("formatReferences should contain group, got: %s", result)
	}
	if !strings.Contains(result, "Area references") {
		t.Errorf("formatReferences should contain area references, got: %s", result)
	}
}

// TestAnalysisHandlers_FormatReferences_EmptyAlias tests formatReferences when alias is empty
// (falls back to EntityID).
func TestAnalysisHandlers_FormatReferences_EmptyAlias(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	refs := &EntityReferences{
		Automations: []AutomationReference{
			{EntityID: "automation.unknown", Alias: "", State: "on", UsedIn: []string{"action"}},
		},
		Scripts: []ScriptReference{
			{EntityID: "script.noname", FriendlyName: "", UsedIn: "trigger"},
		},
		TotalReferences: 2,
	}

	var parts []string
	parts = h.formatReferences(parts, refs, false)
	result := strings.Join(parts, "\n")

	// Should fall back to entity_id when alias/friendly_name is empty
	if !strings.Contains(result, "automation.unknown") {
		t.Errorf("formatReferences should contain entity_id as fallback, got: %s", result)
	}
	if !strings.Contains(result, "script.noname") {
		t.Errorf("formatReferences should contain script entity_id as fallback, got: %s", result)
	}
}

func TestAnalysisHandlers_collectEntityExcerpts(t *testing.T) {
	t.Parallel()

	entityID := "binary_sensor.door"
	config := &homeassistant.AutomationConfig{
		Triggers: []any{
			map[string]any{
				"platform":  "state",
				"entity_id": entityID,
				"to":        "on",
				"id":        "door_open",
			},
		},
		Conditions: []any{
			map[string]any{
				"condition": "state",
				"entity_id": entityID,
				"state":     "off",
			},
		},
		Actions: []any{
			map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"entity_id": "light.hall"},
			},
			// Entity in choose branch
			map[string]any{
				"choose": []any{
					map[string]any{
						"conditions": []any{
							map[string]any{"condition": "state", "entity_id": entityID, "state": "on"},
						},
					},
				},
			},
		},
	}

	excerpts := collectEntityExcerpts(config, entityID)

	// Expect: 1 trigger + 1 condition + 1 choose action (direct action doesn't reference entity)
	if len(excerpts) != 3 {
		t.Errorf("expected 3 excerpts, got %d: %+v", len(excerpts), excerpts)
	}

	// Check sections
	sections := make(map[string]int)
	for _, ex := range excerpts {
		sections[ex.Section]++
	}
	if sections["trigger"] != 1 {
		t.Errorf("expected 1 trigger excerpt, got %d", sections["trigger"])
	}
	if sections["condition"] != 1 {
		t.Errorf("expected 1 condition excerpt, got %d", sections["condition"])
	}
	if sections["action"] != 1 {
		t.Errorf("expected 1 action excerpt, got %d", sections["action"])
	}

	// Check trigger summary contains key info
	triggerExcerpt := excerpts[0]
	if !strings.Contains(triggerExcerpt.Summary, "on") {
		t.Errorf("trigger excerpt should contain 'on', got: %q", triggerExcerpt.Summary)
	}
	if !strings.Contains(triggerExcerpt.Summary, "door_open") {
		t.Errorf("trigger excerpt should contain id 'door_open', got: %q", triggerExcerpt.Summary)
	}
}

func TestSummarizeConfigNode(t *testing.T) {
	t.Parallel()

	entityID := "sensor.temp"

	tests := []struct {
		name    string
		section string
		node    map[string]any
		want    string
	}{
		{
			name:    "state trigger with to",
			section: "trigger",
			node:    map[string]any{"platform": "state", "entity_id": entityID, "to": "on"},
			want:    "on",
		},
		{
			name:    "state trigger with from and to",
			section: "trigger",
			node:    map[string]any{"platform": "state", "entity_id": entityID, "from": "off", "to": "on"},
			want:    "from",
		},
		{
			name:    "numeric_state trigger",
			section: "trigger",
			node:    map[string]any{"platform": "numeric_state", "entity_id": entityID, "above": float64(20)},
			want:    "above",
		},
		{
			name:    "state condition",
			section: "condition",
			node:    map[string]any{"condition": "state", "entity_id": entityID, "state": "off"},
			want:    "\"off\"",
		},
		{
			name:    "service action (new style)",
			section: "action",
			node:    map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": entityID}},
			want:    "light.turn_on",
		},
		{
			name:    "service action (legacy style)",
			section: "action",
			node:    map[string]any{"service": "light.turn_off"},
			want:    "light.turn_off",
		},
		{
			name:    "choose action",
			section: "action",
			node:    map[string]any{"choose": []any{}},
			want:    "choose",
		},
		{
			name:    "if/then action",
			section: "action",
			node:    map[string]any{"if": []any{}, "then": []any{}},
			want:    "if/then",
		},
		{
			name:    "unknown trigger platform",
			section: "trigger",
			node:    map[string]any{"platform": "event", "event_type": "custom"},
			want:    "event",
		},
		{
			name:    "trigger without platform",
			section: "trigger",
			node:    map[string]any{"entity_id": entityID},
			want:    entityID,
		},
		{
			name:    "fallback action",
			section: "action",
			node:    map[string]any{"delay": "00:01:00"},
			want:    entityID,
		},
		{
			name:    "numeric_state condition with above",
			section: "condition",
			node:    map[string]any{"condition": "numeric_state", "entity_id": entityID, "above": float64(20)},
			want:    "above",
		},
		{
			name:    "numeric_state condition with below",
			section: "condition",
			node:    map[string]any{"condition": "numeric_state", "entity_id": entityID, "below": float64(10)},
			want:    "below",
		},
		{
			name:    "unknown condition type",
			section: "condition",
			node:    map[string]any{"condition": "template", "value_template": "{{ true }}"},
			want:    "template",
		},
		{
			name:    "condition no type",
			section: "condition",
			node:    map[string]any{"entity_id": entityID},
			want:    entityID,
		},
		{
			name:    "unknown section fallback",
			section: "variables",
			node:    map[string]any{"entity_id": entityID},
			want:    entityID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := summarizeConfigNode(tt.section, tt.node, entityID)
			if !strings.Contains(got, tt.want) {
				t.Errorf("summarizeConfigNode(%q) = %q, want to contain %q", tt.section, got, tt.want)
			}
		})
	}
}

func TestCollectSequenceExcerpts(t *testing.T) {
	t.Parallel()

	entityID := "light.kitchen"
	sequence := []any{
		// This action references the entity
		map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": entityID}},
		// This action does NOT reference the entity
		map[string]any{"delay": "00:00:05"},
		// Choose block containing the entity
		map[string]any{
			"choose": []any{
				map[string]any{
					"conditions": []any{
						map[string]any{"condition": "state", "entity_id": entityID, "state": "on"},
					},
					"sequence": []any{
						map[string]any{"action": "notify.mobile", "data": map[string]any{"message": "kitchen on"}},
					},
				},
			},
		},
	}

	excerpts := collectSequenceExcerpts(sequence, entityID)

	if len(excerpts) != 2 {
		t.Errorf("expected 2 excerpts (service + choose), got %d: %+v", len(excerpts), excerpts)
	}
	for _, ex := range excerpts {
		if ex.Section != "action" {
			t.Errorf("all sequence excerpts should have section 'action', got %q", ex.Section)
		}
	}
	if !strings.Contains(excerpts[0].Summary, "light.turn_on") {
		t.Errorf("first excerpt should contain service name, got: %q", excerpts[0].Summary)
	}
	if !strings.Contains(excerpts[1].Summary, "choose") {
		t.Errorf("second excerpt should mention choose, got: %q", excerpts[1].Summary)
	}
}

func TestAnalysisHandlers_verbose_mode(t *testing.T) {
	t.Parallel()

	entityID := "binary_sensor.motion"
	autoEntityID := "automation.turn_on_lights"
	autoConfig := &homeassistant.AutomationConfig{
		Triggers: []any{
			map[string]any{
				"platform":  "state",
				"entity_id": entityID,
				"to":        "on",
			},
		},
	}

	h := NewAnalysisHandlers()

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{
				EntityID:   id,
				State:      "off",
				Attributes: map[string]any{},
			}, nil
		},
		ListAutomationsFn: func(_ context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: autoEntityID, FriendlyName: "Turn On Lights"}}, nil
		},
		GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: autoEntityID,
				Config:   autoConfig,
			}, nil
		},
	}

	// Test verbose=true — should include excerpt
	args := map[string]any{"entity_id": entityID, "format": "natural", "verbose": true}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	text := result.Content[0].Text
	if !strings.Contains(text, "trigger:") {
		t.Errorf("verbose=true should include trigger excerpt, got:\n%s", text)
	}
	if !strings.Contains(text, "on") {
		t.Errorf("verbose=true should include 'on' in trigger excerpt, got:\n%s", text)
	}

	// Test verbose=false (default) — should NOT include full excerpt lines.
	// Paths are always shown (e.g. "trigger: state" appears as path context), but
	// full excerpt summaries like 'state binary_sensor.motion → "on"' are verbose-only.
	args2 := map[string]any{"entity_id": entityID, "format": "natural"}
	result2, err := h.handleAnalyzeEntity(context.Background(), client, args2)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	text2 := result2.Content[0].Text
	// The verbose excerpt contains the exact state value in quotes (e.g. → "on").
	// Path context only shows the trigger type ("trigger: state"), not state values.
	if strings.Contains(text2, `→ "on"`) {
		t.Errorf("verbose=false should not include full trigger excerpt with state value, got:\n%s", text2)
	}
}

// --- Reference path formatting tests ---

// TestFormatScriptRefs_ShowsPaths verifies that formatScriptRefs includes RFC 6901
// path lines when the ScriptReference has Paths populated.
func TestFormatScriptRefs_ShowsPaths(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	scripts := []ScriptReference{
		{
			EntityID:     "script.morning",
			FriendlyName: "Morning Script",
			UsedIn:       "action",
			Paths: []ReferencePath{
				{Path: "/sequence/0/target/entity_id", Context: "action: automation.turn_off"},
				{Path: "/sequence/3/target/entity_id", Context: "action: automation.turn_on"},
			},
		},
	}

	var parts []string
	parts = h.formatScriptRefs(parts, scripts, false)
	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "Morning Script") {
		t.Errorf("should contain script name, got:\n%s", result)
	}
	if !strings.Contains(result, "/sequence/0/target/entity_id") {
		t.Errorf("should contain first path, got:\n%s", result)
	}
	if !strings.Contains(result, "/sequence/3/target/entity_id") {
		t.Errorf("should contain second path, got:\n%s", result)
	}
	if !strings.Contains(result, "action: automation.turn_off") {
		t.Errorf("should contain context label, got:\n%s", result)
	}
}

// TestFormatScriptRefs_NoPaths verifies that formatScriptRefs still works
// cleanly when no Paths are populated (e.g. for scripts with no found references).
func TestFormatScriptRefs_NoPaths(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	scripts := []ScriptReference{
		{
			EntityID:     "script.morning",
			FriendlyName: "Morning Script",
			UsedIn:       "action",
		},
	}

	var parts []string
	parts = h.formatScriptRefs(parts, scripts, false)
	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "Morning Script") {
		t.Errorf("should contain script name, got:\n%s", result)
	}
	// No path lines should appear.
	if strings.Contains(result, "/sequence") {
		t.Errorf("should not contain path segments when Paths is empty, got:\n%s", result)
	}
}

// TestFormatAutomationRefs_ShowsPaths verifies that formatAutomationRefs includes
// RFC 6901 path lines when the AutomationReference has Paths populated.
func TestFormatAutomationRefs_ShowsPaths(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	autos := []AutomationReference{
		{
			EntityID: "automation.lights",
			Alias:    "Turn on Lights",
			State:    "on",
			UsedIn:   []string{"trigger"},
			Paths: []ReferencePath{
				{Path: "/triggers/0/entity_id", Context: "trigger: state"},
			},
		},
	}

	var parts []string
	parts = h.formatAutomationRefs(parts, autos, false)
	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "Turn on Lights") {
		t.Errorf("should contain automation alias, got:\n%s", result)
	}
	if !strings.Contains(result, "/triggers/0/entity_id") {
		t.Errorf("should contain path, got:\n%s", result)
	}
	if !strings.Contains(result, "trigger: state") {
		t.Errorf("should contain context, got:\n%s", result)
	}
}

// TestHandleAnalyzeEntity_ScriptPathsInOutput is an integration-level unit test
// that verifies the full handleAnalyzeEntity call populates and formats Paths.
func TestHandleAnalyzeEntity_ScriptPathsInOutput(t *testing.T) {
	t.Parallel()

	const entityID = "automation.example"

	// Build a script whose sequence contains the target entity_id.
	sequence := []any{
		map[string]any{
			"action": "automation.turn_off",
			"target": map[string]any{"entity_id": entityID},
		},
	}

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, eid string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: eid, State: "on"}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{
				{EntityID: "script.example_script", State: "off", Attributes: map[string]any{"friendly_name": "Example Script"}},
			}, nil
		},
		GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
			return &homeassistant.ScriptConfig{Sequence: sequence}, nil
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleAnalyzeEntity() returned error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "/sequence/0/target/entity_id") {
		t.Errorf("output should contain path to entity reference, got:\n%s", text)
	}
	if !strings.Contains(text, "action: automation.turn_off") {
		t.Errorf("output should contain action context, got:\n%s", text)
	}
}

// TestHandleAnalyzeEntity_FindsDashboardOnlyReference is a regression test:
// analyze_entity used to report "No references found" for an entity
// referenced only in a dashboard card/chip, since dashboards weren't scanned.
func TestHandleAnalyzeEntity_FindsDashboardOnlyReference(t *testing.T) {
	t.Parallel()

	const entityID = "device_tracker.example_phone"

	dashboardConfig := map[string]any{
		"views": []any{
			map[string]any{
				"cards": []any{
					map[string]any{"type": "entity", "entity": entityID},
				},
			},
		},
	}

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, eid string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: eid, State: "home"}, nil
		},
		ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
			return []homeassistant.DashboardEntry{{URLPath: "lovelace"}}, nil
		},
		GetLovelaceConfigFn: func(context.Context, string) (map[string]any, error) {
			return dashboardConfig, nil
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleAnalyzeEntity() returned error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if strings.Contains(text, "No references found") {
		t.Errorf("expected the dashboard reference to be found, got:\n%s", text)
	}
	if !strings.Contains(text, "dashboard(s)") {
		t.Errorf("output should mention dashboard references, got:\n%s", text)
	}
}

// TestHandleAnalyzeEntity_FindsHelperTemplateOnlyReference is a regression test:
// analyze_entity used to miss entities referenced only inside a
// template-helper's Jinja state/availability template.
func TestHandleAnalyzeEntity_FindsHelperTemplateOnlyReference(t *testing.T) {
	t.Parallel()

	const entityID = "device_tracker.example_phone"

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, eid string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: eid, State: "home"}, nil
		},
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.occupancy_count", Platform: "template", ConfigEntryID: "entry1"},
			}, nil
		},
		GetConfigEntryOptionsFn: func(_ context.Context, entryID string) (map[string]any, error) {
			if entryID != "entry1" {
				t.Fatalf("unexpected entry id %q", entryID)
			}
			return map[string]any{
				"state": "{{ is_state('" + entityID + "', 'home') }}",
			}, nil
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleAnalyzeEntity() returned error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if strings.Contains(text, "No references found") {
		t.Errorf("expected the helper-template reference to be found, got:\n%s", text)
	}
	if !strings.Contains(text, "sensor.occupancy_count") {
		t.Errorf("output should mention the referencing helper, got:\n%s", text)
	}
}

// TestFindHelperTemplateReferences_PartialFailureKeepsHits verifies that a helper
// whose options cannot be read does not discard the references found in the
// helpers that could be read: the error is returned alongside the partial refs.
func TestFindHelperTemplateReferences_PartialFailureKeepsHits(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.ok", Platform: "template", ConfigEntryID: "ce-ok"},
				{EntityID: "sensor.bad", Platform: "template", ConfigEntryID: "ce-bad"},
			}, nil
		},
		GetConfigEntryOptionsFn: func(_ context.Context, entryID string) (map[string]any, error) {
			if entryID == "ce-bad" {
				return nil, errors.New("flow aborted")
			}
			return map[string]any{"state": "{{ states('sensor.src') }}"}, nil
		},
	}

	refs := &EntityReferences{}
	err := NewAnalysisHandlers().findHelperTemplateReferences(context.Background(), client, "sensor.src", refs)
	if err == nil {
		t.Fatal("expected an error for the unreadable helper, got nil")
	}
	if len(refs.HelperTemplates) != 1 || refs.HelperTemplates[0].EntityID != "sensor.ok" {
		t.Errorf("HelperTemplates = %+v, want the sensor.ok reference kept", refs.HelperTemplates)
	}
}

// TestHandleAnalyzeEntity_NoReferencesListsScannedSources verifies that when no
// references exist, the output states which sources were scanned so the
// "no references" result can be trusted.
func TestHandleAnalyzeEntity_NoReferencesListsScannedSources(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": "light.unused", "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}

	text := result.Content[0].Text
	for _, source := range []string{"automations", "scripts", "scenes", "dashboards", "helper_templates"} {
		if !strings.Contains(text, source) {
			t.Errorf("expected scanned_sources to mention %q, got:\n%s", source, text)
		}
	}
}

// TestHandleAnalyzeEntity_FailedSourceReportedInFailedSourcesAndWarning is a
// regression test for the adversarial-review finding that ScannedSources was
// a hardcoded literal, not a measurement: if a source's fetch fails, it must
// land in FailedSources and the natural-language output must warn about it -
// even on the "no references found" path, which is the exact scenario a
// silent failure would otherwise misrepresent as a confirmed negative.
func TestHandleAnalyzeEntity_FailedSourceReportedInFailedSourcesAndWarning(t *testing.T) {
	t.Parallel()

	entityID := "light.test_entity"
	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "on"}, nil
		},
		ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
			return nil, errors.New("connection failed")
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "could not be scanned: dashboards (connection failed)") {
		t.Errorf("expected a failed-source warning naming dashboards with error reason, got:\n%s", text)
	}

	jsonArgs := map[string]any{"entity_id": entityID, "format": "json"}
	jsonResult, err := h.handleAnalyzeEntity(context.Background(), client, jsonArgs)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	var analysis EntityAnalysis
	if unmarshalErr := json.Unmarshal([]byte(jsonResult.Content[0].Text), &analysis); unmarshalErr != nil {
		t.Fatalf("failed to unmarshal JSON result: %v", unmarshalErr)
	}
	if !reflect.DeepEqual(analysis.References.FailedSources, []string{"dashboards"}) {
		t.Errorf("FailedSources = %v, want [dashboards]", analysis.References.FailedSources)
	}
	for _, s := range analysis.References.ScannedSources {
		if s == "dashboards" {
			t.Errorf("ScannedSources should not include the failed source, got %v", analysis.References.ScannedSources)
		}
	}
}

// TestHandleAnalyzeEntity_NoReferencesListsScannedSources_AllSourcesFailIndependently
// verifies FailedSources accumulates every failing source, not just the first.
func TestHandleAnalyzeEntity_MultipleFailedSourcesAllReported(t *testing.T) {
	t.Parallel()

	entityID := "light.test_entity"
	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "on"}, nil
		},
		ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
			return nil, errors.New("connection failed")
		},
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, errors.New("registry unavailable")
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "json"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}

	var analysis EntityAnalysis
	if unmarshalErr := json.Unmarshal([]byte(result.Content[0].Text), &analysis); unmarshalErr != nil {
		t.Fatalf("failed to unmarshal JSON result: %v", unmarshalErr)
	}
	got := append([]string{}, analysis.References.FailedSources...)
	sort.Strings(got)
	want := []string{"dashboards", "helper_templates"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FailedSources = %v, want %v", got, want)
	}
}

// TestHandleAnalyzeEntity_AreaScanFailureIsReported verifies that area-reference API failures
// are not presented as a complete scan with missing references.
func TestHandleAnalyzeEntity_AreaScanFailureIsReported(t *testing.T) {
	t.Parallel()

	entityID := "light.area_entity"
	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "on"}, nil
		},
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{{EntityID: entityID, AreaID: "living_room"}}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, errors.New("automation list unavailable")
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return nil, nil
		},
	}

	result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), client, map[string]any{
		"entity_id": entityID,
		"format":    "natural",
	})
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "areas (listing automations: automation list unavailable)") {
		t.Fatalf("expected area scan failure warning, got:\n%s", text)
	}
	if strings.Contains(text, "scanned: scripts, scenes, dashboards, helper_templates, groups, areas") {
		t.Fatalf("failed area scan was reported as scanned, got:\n%s", text)
	}
}

func TestFindAreaAutomationReferences_ReportsFetchFailureAndSkipsNilConfig(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{
				{EntityID: "automation.failed", FriendlyName: "Failed"},
				{EntityID: "automation.empty", FriendlyName: "Empty"},
			}, nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			if id == "failed" {
				return nil, errors.New("automation unavailable")
			}
			return &homeassistant.Automation{EntityID: "automation.empty"}, nil
		},
	}

	refs := &EntityReferences{}
	err := NewAnalysisHandlers().findAreaAutomationReferences(context.Background(), client, "living_room", refs)
	if err == nil || !strings.Contains(err.Error(), "getting automation automation.failed: automation unavailable") {
		t.Fatalf("expected fetch failure, got %v", err)
	}
	if len(refs.AreaReferences) != 0 {
		t.Fatalf("nil-config automation should not create references: %+v", refs.AreaReferences)
	}
}

func TestFindAreaScriptReferences_SkipsScriptsWithoutAreaMatch(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{
				{EntityID: "script.other"},
				{EntityID: "script.no_sequence"},
			}, nil
		},
		GetScriptConfigFn: func(_ context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
			if entityID == "script.other" {
				return &homeassistant.ScriptConfig{Sequence: []any{
					map[string]any{"action": "light.turn_off", "target": map[string]any{"area_id": "kitchen"}},
				}}, nil
			}
			return &homeassistant.ScriptConfig{}, nil
		},
	}

	refs := &EntityReferences{}
	err := NewAnalysisHandlers().findAreaScriptReferences(context.Background(), client, "living_room", refs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(refs.AreaReferences) != 0 {
		t.Fatalf("scripts without an area match should be skipped: %+v", refs.AreaReferences)
	}
}

func TestFindAreaReferencesWithSnapshot_UnassignedEntitySkipsScans(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			t.Fatal("unassigned entities must not scan automations")
			return nil, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			t.Fatal("unassigned entities must not scan scripts")
			return nil, nil
		},
	}

	err := NewAnalysisHandlers().findAreaReferencesWithSnapshot(
		context.Background(), client, &AnalysisSnapshot{}, "light.unassigned", &EntityReferences{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFindAreaReferencesWithSnapshot_ReportsScriptScanFailure(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return nil, errors.New("script list unavailable")
		},
	}
	snapshot := &AnalysisSnapshot{
		EntityRegistry: []homeassistant.EntityRegistryEntry{{EntityID: "light.assigned", AreaID: "living_room"}},
	}

	err := NewAnalysisHandlers().findAreaReferencesWithSnapshot(
		context.Background(), client, snapshot, "light.assigned", &EntityReferences{},
	)
	if err == nil || !strings.Contains(err.Error(), "listing scripts: script list unavailable") {
		t.Fatalf("expected script scan failure, got %v", err)
	}
}

// TestAnalysisHandlers_FormatAnalysisNatural_NameOrder pins the "Name (entity_id) is
// state" line shape to match query_entities' natural formatter (internal/handlers/
// formatter/natural.go), so an LLM reading both tools' output can rely on the same
// positional rule to recover the addressable id. Before this fix, analyze_entity
// rendered the inverse "entity_id (Name) is state" order.
func TestAnalysisHandlers_FormatAnalysisNatural_NameOrder(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	withName := &EntityAnalysis{
		EntityID:     "light.living_room",
		FriendlyName: "Living Room Light",
		State:        "on",
		References:   &EntityReferences{},
	}
	result := h.formatAnalysisNatural(withName, false)
	if !strings.Contains(result, "Living Room Light (light.living_room) is on") {
		t.Errorf("formatAnalysisNatural() = %q, want it to contain %q", result, "Living Room Light (light.living_room) is on")
	}

	noName := &EntityAnalysis{
		EntityID:   "light.kitchen",
		State:      "on",
		References: &EntityReferences{},
	}
	result = h.formatAnalysisNatural(noName, false)
	if strings.Contains(result, "(light.kitchen)") {
		t.Errorf("formatAnalysisNatural() = %q, expected no parenthesized duplication when there is no friendly name", result)
	}
	if count := strings.Count(result, "light.kitchen"); count != 1 {
		t.Errorf("formatAnalysisNatural() = %q, expected entity_id to appear exactly once, got %d", result, count)
	}
}

// TestAnalysisHandlers_generateTriggerDescription_State pins get_entity_dependencies'
// state trigger description: HA accepts to/from as a string or a list, a list renders
// as quoted alternatives joined by " or ", and a list without string items reads as
// "field absent" (issue #385). A from/to key present with a null value and no from/to
// value means HA ignores attribute-only changes (issue #388). A from-only trigger with a
// value stays "State trigger".
func TestAnalysisHandlers_generateTriggerDescription_State(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name string
		m    map[string]any
		want string
	}{
		{"to string", map[string]any{"to": "on"}, "State changes to 'on'"},
		{"from and to strings", map[string]any{"from": "off", "to": "on"}, "State change from 'off' to 'on'"},
		{"to list", map[string]any{"to": []any{"on", "unavailable"}}, "State changes to 'on' or 'unavailable'"},
		{"from string to list", map[string]any{"from": "off", "to": []any{"on", "unavailable"}}, "State change from 'off' to 'on' or 'unavailable'"},
		{"from list to string", map[string]any{"from": []any{"off", "unknown"}, "to": "on"}, "State change from 'off' or 'unknown' to 'on'"},
		{"single-item list", map[string]any{"to": []any{"on"}}, "State changes to 'on'"},
		{"non-string item skipped", map[string]any{"to": []any{"on", 5}}, "State changes to 'on'"},
		{"all non-string items", map[string]any{"to": []any{1, 2}}, "State trigger"},
		{"empty list", map[string]any{"to": []any{}}, "State trigger"},
		{"to null", map[string]any{"to": nil}, "State trigger (state changes only)"},
		{"from null", map[string]any{"from": nil}, "State trigger (state changes only)"},
		{"from string to null", map[string]any{"from": "off", "to": nil}, "State trigger"},
		{"from-only list", map[string]any{"from": []any{"off", "unknown"}}, "State trigger"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := h.generateTriggerDescription(tt.m, "state"); got != tt.want {
				t.Errorf("generateTriggerDescription(%v, \"state\") = %q, want %q", tt.m, got, tt.want)
			}
		})
	}
}

// TestGetEntityDependencies_Script verifies that a script's dependencies come from its
// stored config: Home Assistant does not expose "sequence" as a state attribute.
func TestGetEntityDependencies_Script(t *testing.T) {
	t.Parallel()

	const scriptEntityID = "script.evening"
	state := func(_ context.Context, id string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{
			EntityID:   id,
			State:      "off",
			Attributes: map[string]any{"friendly_name": "Evening", "mode": "single", "current": 0},
		}, nil
	}
	call := func(t *testing.T, client homeassistant.Client) (text string, isError bool) {
		t.Helper()
		result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
			"entity_id": scriptEntityID,
			"format":    "json",
		})
		if err != nil {
			t.Fatalf("handleGetEntityDependencies() returned error: %v", err)
		}
		if result == nil || len(result.Content) == 0 {
			t.Fatal("handleGetEntityDependencies() returned no content")
		}
		return result.Content[0].Text, result.IsError
	}
	parse := func(t *testing.T, text string) EntityDependencies {
		t.Helper()
		var deps EntityDependencies
		if err := json.Unmarshal([]byte(text), &deps); err != nil {
			t.Fatalf("json.Unmarshal: %v\n%s", err, text)
		}
		if deps.Dependencies == nil {
			t.Fatalf("dependencies missing: %s", text)
		}
		return deps
	}

	t.Run("reads the sequence from the config", func(t *testing.T) {
		t.Parallel()
		text, isError := call(t, &mockAnalysisClient{
			GetStateFn: state,
			GetScriptConfigFn: func(_ context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if id != scriptEntityID {
					return nil, fmt.Errorf("wrong entity ID: %s", id)
				}
				return &homeassistant.ScriptConfig{Sequence: []any{
					map[string]any{"action": "light.turn_on", "target": map[string]any{
						"entity_id": []any{"light.hall", "light.porch"},
						"area_id":   "kitchen",
						"device_id": "device1",
					}},
				}}, nil
			},
		})
		if isError {
			t.Fatalf("IsError = true: %s", text)
		}
		deps := parse(t, text)
		if deps.FriendlyName != "Evening" {
			t.Errorf("friendly_name = %q, want %q", deps.FriendlyName, "Evening")
		}
		var actions []string
		for _, a := range deps.Dependencies.Actions {
			actions = append(actions, a.EntityID)
		}
		for _, c := range []struct {
			name      string
			got, want []string
		}{
			{"actions", actions, []string{"light.hall", "light.porch"}},
			{"services", deps.Dependencies.Services, []string{"light.turn_on"}},
			{"areas", deps.Dependencies.Areas, []string{"kitchen"}},
			{"devices", deps.Dependencies.Devices, []string{"device1"}},
		} {
			if !slices.Equal(c.got, c.want) {
				t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
			}
		}
	})

	t.Run("reports a failed config read", func(t *testing.T) {
		t.Parallel()
		text, isError := call(t, &mockAnalysisClient{
			GetStateFn: state,
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
				return nil, errors.New("boom")
			},
		})
		if !isError || !strings.Contains(text, "boom") {
			t.Errorf("got IsError = %v, text %q; want an error containing \"boom\"", isError, text)
		}
	})

	t.Run("says when there is no config", func(t *testing.T) {
		t.Parallel()
		text, isError := call(t, &mockAnalysisClient{
			GetStateFn: state,
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
				return nil, nil
			},
		})
		if isError {
			t.Fatalf("IsError = true: %s", text)
		}
		if want := "Script configuration not available"; parse(t, text).Summary != want {
			t.Errorf("output = %s, want summary %q", text, want)
		}
	})
}

// TestGetEntityDependencies_AutomationNameFromAlias verifies that get_entity_dependencies
// names an automation by its config alias when GetAutomation (automation/config) leaves
// FriendlyName empty, as the real HA config endpoint does (#423). The guard row pins that a
// nil Config still neither panics nor fails.
func TestGetEntityDependencies_AutomationNameFromAlias(t *testing.T) {
	t.Parallel()

	aliasClient := &mockAnalysisClient{
		GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation.kitchen_lights",
				Config: &homeassistant.AutomationConfig{
					Alias: "Kitchen Lights",
					Triggers: []any{
						map[string]any{"platform": "state", "entity_id": "binary_sensor.motion_kitchen", "to": "on"},
					},
				},
			}, nil
		},
	}

	call := func(t *testing.T, client homeassistant.Client, format string) string {
		t.Helper()
		result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
			"entity_id": "automation.kitchen_lights",
			"format":    format,
		})
		if err != nil {
			t.Fatalf("handleGetEntityDependencies() returned error: %v", err)
		}
		if result == nil || len(result.Content) == 0 {
			t.Fatal("handleGetEntityDependencies() returned no content")
		}
		if result.IsError {
			t.Fatalf("handleGetEntityDependencies() IsError = true: %s", result.Content[0].Text)
		}
		return result.Content[0].Text
	}

	t.Run("natural", func(t *testing.T) {
		t.Parallel()
		text := call(t, aliasClient, "natural")
		want := "automation.kitchen_lights (Kitchen Lights) - automation"
		if !strings.Contains(text, want) {
			t.Errorf("natural output = %q, want to contain %q", text, want)
		}
	})

	t.Run("json", func(t *testing.T) {
		t.Parallel()
		text := call(t, aliasClient, "json")
		var deps EntityDependencies
		if err := json.Unmarshal([]byte(text), &deps); err != nil {
			t.Fatalf("json.Unmarshal: %v\n%s", err, text)
		}
		if deps.FriendlyName != "Kitchen Lights" {
			t.Errorf("friendly_name = %q, want %q", deps.FriendlyName, "Kitchen Lights")
		}
		if want := "'Kitchen Lights' (automation)"; !strings.Contains(deps.Summary, want) {
			t.Errorf("summary = %q, want to contain %q", deps.Summary, want)
		}
	})

	// Guard: passes today and must keep passing.
	t.Run("nil config", func(t *testing.T) {
		t.Parallel()
		nilConfigClient := &mockAnalysisClient{
			GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
				return &homeassistant.Automation{EntityID: "automation.kitchen_lights"}, nil
			},
		}
		text := call(t, nilConfigClient, "json")
		if want := "Automation configuration not available"; !strings.Contains(text, want) {
			t.Errorf("json output = %q, want to contain %q", text, want)
		}
	})
}

// TestHandleAnalyzeEntity_NoStateDisplayName pins #434: a stateless entity is
// named the way HA names it (device name + entity name), not by its bare id.
func TestHandleAnalyzeEntity_NoStateDisplayName(t *testing.T) {
	t.Parallel()

	hen := func(b bool) *bool { return &b }
	kitchen := []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Kitchen Sensor"}}
	tests := []struct {
		name    string
		entry   homeassistant.EntityRegistryEntry
		devices []homeassistant.DeviceRegistryEntry
		want    string // JSON friendly_name; "" = no friendly_name key
	}{
		{
			name:    "device + original name",
			entry:   homeassistant.EntityRegistryEntry{EntityID: "sensor.fridge_temp", DeviceID: "dev1", OriginalName: "Temperature", DisabledBy: "integration"},
			devices: kitchen,
			want:    "Kitchen Sensor Temperature",
		},
		{
			name:    "legacy user name is the full name",
			entry:   homeassistant.EntityRegistryEntry{EntityID: "sensor.fridge_temp", DeviceID: "dev1", OriginalName: "Temperature", DisabledBy: "integration", HasEntityName: hen(true), Name: "Fridge"},
			devices: kitchen,
			want:    "Fridge",
		},
		{
			name:  "no names, no device",
			entry: homeassistant.EntityRegistryEntry{EntityID: "sensor.x", DisabledBy: "user"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &mockAnalysisClient{
				GetStateFn: stateNotFound,
				GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
				GetEntityRegistryEntryFn: registryEntryOK(tt.entry),
				GetDeviceRegistryFn: func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return tt.devices, nil
				},
			}
			entityID := tt.entry.EntityID

			result := analyzeEntityCall(t, client, entityID, formatJSON)
			if result.IsError {
				t.Fatalf("json: IsError = true: %s", result.Content[0].Text)
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(result.Content[0].Text), &raw); err != nil {
				t.Fatalf("decoding analysis JSON: %v", err)
			}
			got, present := raw["friendly_name"]
			if tt.want == "" {
				if present {
					t.Errorf("friendly_name = %v, want no friendly_name key", got)
				}
			} else if got != tt.want {
				t.Errorf("friendly_name = %v, want %q", got, tt.want)
			}

			natural := analyzeEntityCall(t, client, entityID, "natural")
			if natural.IsError {
				t.Fatalf("natural: IsError = true: %s", natural.Content[0].Text)
			}
			text := natural.Content[0].Text
			if tt.want == "" {
				if line := firstLine(text); !strings.HasPrefix(line, entityID+" ") {
					t.Errorf("natural first line = %q, want it to start with %q", line, entityID)
				}
			} else if !strings.Contains(text, tt.want) {
				t.Errorf("natural: want %q, got:\n%s", tt.want, text)
			}
		})
	}
}
