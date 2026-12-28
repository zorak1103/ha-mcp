package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

// unreferencedSuffix follows the not-found text when a complete scan found no
// reference to an id that has neither a state nor a registry entry.
const unreferencedSuffix = "\nNo references found either (scanned: automations, scripts, scenes, dashboards, helper_templates, areas, groups)." +
	"\nCheck the entity ID for a typo."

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
