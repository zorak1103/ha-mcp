// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Test constants to avoid goconst warnings
const (
	testSchemaTypeObject     = "object"
	testRequiredAutomationID = "automation_id"
)

// mockAutomationClient is a thin wrapper for backward compatibility.
type mockAutomationClient struct {
	homeassistant.Client

	automations    []homeassistant.Automation
	automationsErr error

	automation    *homeassistant.Automation
	automationMap map[string]*homeassistant.Automation
	automationErr error

	createErr error
	updateErr error
	deleteErr error
	toggleErr error

	// Capture IDs and configs passed to methods. firstGetID is the ID of the first GetAutomation
	// call: the handler's own lookup, before any post-save poll of automation/config.
	firstGetID        string
	lastUpdateID      string
	lastDeleteID      string
	lastToggleID      string
	lastCreatedConfig *homeassistant.AutomationConfig
	lastUpdatedConfig *homeassistant.AutomationConfig

	// entityExists tracks whether the mock entity is currently "visible".
	// Set to true after successful CreateAutomation, false after successful DeleteAutomation.
	entityExists bool

	// created holds the automations a successful CreateAutomation added; ListAutomations lists
	// them after automations, like Home Assistant after its post-save reload (entity_id from the
	// alias, ConfigID the written id), so create's wait for the entity resolves at once.
	created []homeassistant.Automation

	// updateCalled tracks whether UpdateAutomation was invoked (used by dry-run tests).
	updateCalled bool

	// getEntityRegistryFn backs GetEntityRegistry. It is no longer consulted by the write guard
	// (which now reads the stored entry via GetConfigFileEntry, see GetConfigFileEntry below) - kept only for
	// any test that still wants to control entity-registry responses directly.
	getEntityRegistryFn func(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error)
}

func (m *mockAutomationClient) GetEntityRegistry(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	if m.getEntityRegistryFn != nil {
		return m.getEntityRegistryFn(ctx)
	}
	return nil, nil
}

// GetConfigFileEntry defaults to "present" so existing tests that never set up the
// config-file write guard continue to exercise the write path unchanged; tests that need to
// exercise the guard itself use UniversalMockClient (see TestManageAutomation_YAMLDefinedGuard).
func (m *mockAutomationClient) GetConfigFileEntry(context.Context, string, string) (json.RawMessage, bool, error) {
	return json.RawMessage("{}"), true, nil
}

func (m *mockAutomationClient) ListAutomations(_ context.Context) ([]homeassistant.Automation, error) {
	if m.automationsErr != nil {
		return nil, m.automationsErr
	}
	if len(m.created) == 0 {
		return m.automations, nil
	}
	return append(slices.Clone(m.automations), m.created...), nil
}

func (m *mockAutomationClient) GetAutomation(_ context.Context, automationID string) (*homeassistant.Automation, error) {
	if m.firstGetID == "" {
		m.firstGetID = automationID
	}
	if m.automationErr != nil {
		return nil, m.automationErr
	}
	if m.automationMap != nil {
		if auto, ok := m.automationMap[automationID]; ok {
			return auto, nil
		}
		// Like the real client, accept the entity ID the post-save poll passes.
		if auto, ok := m.automationMap[strings.TrimPrefix(automationID, "automation.")]; ok {
			return auto, nil
		}
		// If map exists but key not found, return not found error
		return nil, errors.New("automation not found")
	}
	return m.automation, nil
}

func (m *mockAutomationClient) CreateAutomation(_ context.Context, config homeassistant.AutomationConfig) error {
	if m.createErr == nil {
		configCopy := config
		m.lastCreatedConfig = &configCopy
		m.entityExists = true
		m.created = append(m.created, homeassistant.Automation{
			EntityID: "automation." + generateAutomationID(config.Alias),
			ConfigID: config.ID,
		})
	}
	return m.createErr
}

func (m *mockAutomationClient) UpdateAutomation(_ context.Context, automationID string, config homeassistant.AutomationConfig) error {
	m.lastUpdateID = automationID
	m.updateCalled = true
	configCopy := config
	m.lastUpdatedConfig = &configCopy
	return m.updateErr
}

func (m *mockAutomationClient) DeleteAutomation(_ context.Context, automationID string) error {
	m.lastDeleteID = automationID
	if m.deleteErr == nil {
		m.entityExists = false
	}
	return m.deleteErr
}

func (m *mockAutomationClient) ToggleAutomation(_ context.Context, automationID string, _ bool) error {
	m.lastToggleID = automationID
	return m.toggleErr
}

// GetState returns the entity if entityExists is true, otherwise returns not-found error.
// This allows waitForEntityAppear (after create) and waitForEntityDisappear (after delete)
// to resolve immediately without real timeouts.
func (m *mockAutomationClient) GetState(_ context.Context, entityID string) (*homeassistant.Entity, error) {
	if !m.entityExists {
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
}

// CallService satisfies the Client interface; automation handlers issue no service calls (no reload after create/update/patch/delete).
func (m *mockAutomationClient) CallService(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
	return nil, nil
}

func TestNewAutomationHandlers(t *testing.T) {
	t.Parallel()

	h := NewAutomationHandlers()
	if h == nil {
		t.Fatal("NewAutomationHandlers() returned nil")
	}
}

func TestAutomationHandlersRegisterTools(t *testing.T) {
	t.Parallel()

	h := NewAutomationHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	tools := registry.ListTools()
	const expectedToolCount = 1 // manage_automation only
	if len(tools) != expectedToolCount {
		t.Errorf("RegisterTools() registered %d tools, want %d", len(tools), expectedToolCount)
	}

	if tools[0].Name != "manage_automation" {
		t.Errorf("Expected tool name 'manage_automation', got %q", tools[0].Name)
	}
}

func TestManageAutomationTool_Schema(t *testing.T) {
	t.Parallel()

	h := &AutomationHandlers{}
	tool := h.manageAutomationTool()

	if tool.Name != "manage_automation" {
		t.Errorf("Expected tool name 'manage_automation', got %q", tool.Name)
	}
	if tool.Description == "" {
		t.Error("Expected non-empty description")
	}
	if tool.InputSchema.Type != testSchemaTypeObject {
		t.Errorf("Expected input schema type %q, got %q", testSchemaTypeObject, tool.InputSchema.Type)
	}

	// Check expected properties exist
	expectedProps := []string{"action", "automation_id", "alias", "trigger", "condition", "automation_action", "mode", "max", "variables", "enabled", "state", "verbose", "limit", "cursor", "format"}
	for _, prop := range expectedProps {
		if _, ok := tool.InputSchema.Properties[prop]; !ok {
			t.Errorf("Expected property %q in input schema", prop)
		}
	}

	// action is required
	if len(tool.InputSchema.Required) != 1 || tool.InputSchema.Required[0] != "action" {
		t.Error("Expected 'action' to be the only required field")
	}
}

func TestParseVariablesArg(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        map[string]any
		wantVars    map[string]any
		wantPresent bool
		wantErr     bool
	}{
		{name: "absent", args: map[string]any{}},
		{name: "nil removes", args: map[string]any{"variables": nil}, wantPresent: true},
		{name: "empty object removes", args: map[string]any{"variables": map[string]any{}}, wantPresent: true},
		{
			name:        "non-empty object",
			args:        map[string]any{"variables": map[string]any{"a": "1"}},
			wantVars:    map[string]any{"a": "1"},
			wantPresent: true,
		},
		{name: "string is an error", args: map[string]any{"variables": "x"}, wantErr: true},
		{name: "array is an error", args: map[string]any{"variables": []any{}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars, present, err := parseVariablesArg(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseVariablesArg() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				if err.Error() != "variables must be an object (use {} or null to remove the block)" {
					t.Errorf("unexpected error text %q", err.Error())
				}
				return
			}
			if present != tt.wantPresent {
				t.Errorf("present = %v, want %v", present, tt.wantPresent)
			}
			if diff := cmp.Diff(tt.wantVars, vars); diff != "" {
				t.Errorf("vars mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestManageAutomation_List(t *testing.T) {
	t.Parallel()

	testAutomations := []homeassistant.Automation{
		{EntityID: "automation.turn_on_lights", State: "on", FriendlyName: "Turn On Lights", LastTriggered: "2024-01-15T10:30:00Z"},
		{EntityID: "automation.turn_off_lights", State: "off", FriendlyName: "Turn Off Lights", LastTriggered: "2024-01-14T22:00:00Z"},
		{EntityID: "automation.morning_routine", State: "on", FriendlyName: "Morning Routine", LastTriggered: "2024-01-15T07:00:00Z"},
	}

	tests := []struct {
		name            string
		args            map[string]any
		client          *mockAutomationClient
		wantError       bool
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:         "success - no filters (json)",
			args:         map[string]any{"action": "list", "format": "json"},
			client:       &mockAutomationClient{automations: testAutomations},
			wantContains: []string{"automation.turn_on_lights"},
		},
		{
			name:         "success - no filters (natural)",
			args:         map[string]any{"action": "list"},
			client:       &mockAutomationClient{automations: testAutomations},
			wantContains: []string{"3 automations", "enabled", "disabled"},
		},
		{
			name:            "success - filter by state (json)",
			args:            map[string]any{"action": "list", "state": "on", "format": "json"},
			client:          &mockAutomationClient{automations: testAutomations},
			wantContains:    []string{"automation.turn_on_lights", "automation.morning_routine"},
			wantNotContains: []string{"automation.turn_off_lights"},
		},
		{
			name:            "success - filter by alias (json)",
			args:            map[string]any{"action": "list", "alias": "lights", "format": "json"},
			client:          &mockAutomationClient{automations: testAutomations},
			wantContains:    []string{"automation.turn_on_lights", "automation.turn_off_lights"},
			wantNotContains: []string{"automation.morning_routine"},
		},
		{
			name:         "error - client error",
			args:         map[string]any{"action": "list"},
			client:       &mockAutomationClient{automationsErr: errors.New("connection refused")},
			wantError:    true,
			wantContains: []string{"Error listing automations"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
			for _, notWant := range tt.wantNotContains {
				if strings.Contains(content, notWant) {
					t.Errorf("Expected content NOT to contain %q", notWant)
				}
			}
		})
	}
}

func TestManageAutomation_Get(t *testing.T) {
	t.Parallel()

	testAutomation := &homeassistant.Automation{
		EntityID:     "automation.test_automation",
		State:        "on",
		FriendlyName: "Test Automation",
		Config:       &homeassistant.AutomationConfig{ID: "test_automation", Alias: "Test Automation"},
	}

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAutomationClient
		wantError    bool
		wantContains []string
	}{
		{
			name:         "success (json)",
			args:         map[string]any{"action": "get", "automation_id": "test_automation", "format": "json"},
			client:       &mockAutomationClient{automation: testAutomation},
			wantContains: []string{"automation.test_automation", "Test Automation"},
		},
		{
			name:         "success (natural)",
			args:         map[string]any{"action": "get", "automation_id": "test_automation"},
			client:       &mockAutomationClient{automation: testAutomation},
			wantContains: []string{"Test Automation", "enabled"},
		},
		{
			name:         "success - entity_id alias",
			args:         map[string]any{"action": "get", "entity_id": "automation.test_automation"},
			client:       &mockAutomationClient{automation: testAutomation},
			wantContains: []string{"Test Automation", "enabled"},
		},
		{
			name:         "error - entity_id is not an automation",
			args:         map[string]any{"action": "get", "entity_id": "light.kitchen"},
			client:       &mockAutomationClient{automation: testAutomation},
			wantError:    true,
			wantContains: []string{"is not an automation", "light.kitchen"},
		},
		{
			name: "success - alias containing a dot is not treated as an entity ID",
			args: map[string]any{"action": "get", "automation_id": "Test v2.0"},
			client: &mockAutomationClient{
				automations: []homeassistant.Automation{{EntityID: "automation.test_automation"}},
				automationMap: map[string]*homeassistant.Automation{
					"test_automation": {
						EntityID:     "automation.test_automation",
						FriendlyName: "Test v2.0",
						Config:       &homeassistant.AutomationConfig{ID: "test_automation", Alias: "Test v2.0"},
					},
				},
			},
			wantContains: []string{"Test v2.0"},
		},
		{
			name:         "error - missing automation_id",
			args:         map[string]any{"action": "get"},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"automation_id is required"},
		},
		{
			name:         "error - client error",
			args:         map[string]any{"action": "get", "automation_id": "nonexistent"},
			client:       &mockAutomationClient{automationErr: errors.New("not found")},
			wantError:    true,
			wantContains: []string{"Error getting automation"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
		})
	}
}

// kitchenNightAutomation is what GetAutomation returns for #423's fixture: EntityID and
// Config only, no runtime state (automation/config carries none).
func kitchenNightAutomation() *homeassistant.Automation {
	return &homeassistant.Automation{
		EntityID: "automation.kitchen_night",
		Config:   &homeassistant.AutomationConfig{ID: "kitchen_night", Alias: "Kitchen Night"},
	}
}

// kitchenNightState returns a GetStateFn answering with state and attrs.
func kitchenNightState(state string, attrs map[string]any) func(context.Context, string) (*homeassistant.Entity, error) {
	return func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{EntityID: entityID, State: state, Attributes: attrs}, nil
	}
}

// TestManageAutomation_Get_RuntimeStateFromGetState pins #423: get reads state,
// friendly_name and last_triggered from GetState instead of reporting a config-only
// automation as enabled under its slug. All subtests share one *Automation; the handler
// formats a copy, so the shared fixture stays untouched (checked under -race).
func TestManageAutomation_Get_RuntimeStateFromGetState(t *testing.T) {
	t.Parallel()

	shared := kitchenNightAutomation()
	attrs := map[string]any{
		"friendly_name":  "Kitchen Night FN",
		"last_triggered": "2026-11-01T06:30:00+00:00",
	}

	tests := []struct {
		name      string
		args      map[string]any
		state     string
		wantFirst string
		wantJSON  bool
	}{
		{
			name:      "natural by automation_id",
			args:      map[string]any{"action": "get", "automation_id": "kitchen_night"},
			state:     "off",
			wantFirst: "Automation: Kitchen Night FN (disabled)",
		},
		{
			name:      "natural by entity_id",
			args:      map[string]any{"action": "get", "entity_id": "automation.kitchen_night"},
			state:     "off",
			wantFirst: "Automation: Kitchen Night FN (disabled)",
		},
		{
			name:     "json",
			args:     map[string]any{"action": "get", "automation_id": "kitchen_night", "format": "json"},
			state:    "off",
			wantJSON: true,
		},
		{
			name:      "natural unavailable",
			args:      map[string]any{"action": "get", "automation_id": "kitchen_night"},
			state:     "unavailable",
			wantFirst: "Automation: Kitchen Night FN (unavailable)",
		},
	}

	t.Run("group", func(t *testing.T) {
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				client := &UniversalMockClient{
					GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
						return shared, nil
					},
					GetStateFn: kitchenNightState(tt.state, attrs),
				}
				result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client, tt.args)
				if err != nil {
					t.Fatalf("handleManageAutomation() error = %v", err)
				}
				text := resultText(t, result)
				if result.IsError {
					t.Fatalf("unexpected error result: %s", text)
				}

				if !tt.wantJSON {
					if line := firstLine(text); line != tt.wantFirst {
						t.Errorf("first line = %q, want %q", line, tt.wantFirst)
					}
					return
				}

				var got map[string]any
				if err := json.Unmarshal([]byte(text), &got); err != nil {
					t.Fatalf("output is not JSON: %v\n%s", err, text)
				}
				want := map[string]any{
					"state":          "off",
					"friendly_name":  "Kitchen Night FN",
					"last_triggered": "2026-11-01T06:30:00+00:00",
				}
				for key, wantVal := range want {
					if got[key] != wantVal {
						t.Errorf("%s = %v, want %v", key, got[key], wantVal)
					}
				}
			})
		}
	})

	if shared.State != "" || shared.FriendlyName != "" || shared.LastTriggered != "" {
		t.Errorf("shared fixture mutated: State=%q FriendlyName=%q LastTriggered=%q",
			shared.State, shared.FriendlyName, shared.LastTriggered)
	}
}

// TestManageAutomation_Get_StateReads pins the cost of #423's fix: one GetState per get,
// on the direct path without listing, and on the findAutomationByID fallback in addition
// to that lookup's one ListAutomations (C4).
func TestManageAutomation_Get_StateReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		automationID string
		wantLists    int
	}{
		{name: "direct", automationID: "kitchen_night", wantLists: 0},
		{name: "fallback by alias", automationID: "Kitchen Night", wantLists: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var (
				mu        sync.Mutex
				stateIDs  []string
				listCalls int
			)
			client := &UniversalMockClient{
				GetAutomationFn: func(_ context.Context, automationID string) (*homeassistant.Automation, error) {
					if automationID != "kitchen_night" {
						return nil, errors.New("automation not found")
					}
					return kitchenNightAutomation(), nil
				},
				ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
					mu.Lock()
					defer mu.Unlock()
					listCalls++
					return []homeassistant.Automation{{EntityID: "automation.kitchen_night"}}, nil
				},
				GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					mu.Lock()
					defer mu.Unlock()
					stateIDs = append(stateIDs, entityID)
					return &homeassistant.Entity{EntityID: entityID, State: "off"}, nil
				},
			}

			args := map[string]any{"action": "get", "automation_id": tt.automationID}
			result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client, args)
			if err != nil {
				t.Fatalf("handleManageAutomation() error = %v", err)
			}
			text := resultText(t, result)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}

			mu.Lock()
			defer mu.Unlock()
			if len(stateIDs) != 1 || stateIDs[0] != "automation.kitchen_night" {
				t.Errorf("GetState calls = %v, want exactly [automation.kitchen_night]", stateIDs)
			}
			if listCalls != tt.wantLists {
				t.Errorf("ListAutomations calls = %d, want %d", listCalls, tt.wantLists)
			}
			if !strings.Contains(firstLine(text), "(disabled)") {
				t.Errorf("first line = %q, want it to contain %q", firstLine(text), "(disabled)")
			}
		})
	}
}

// TestManageAutomation_Get_StateUnknownWhenGetStateFails pins that a failed GetState never
// fails get: natural output says "state unknown" under the config alias, JSON keeps
// "state": "" and omits the runtime attributes. A state without friendly_name and with a
// null last_triggered also falls back to the alias and shows no "Last triggered" (#423).
func TestManageAutomation_Get_StateUnknownWhenGetStateFails(t *testing.T) {
	t.Parallel()

	failingState := func(context.Context, string) (*homeassistant.Entity, error) {
		return nil, errors.New("websocket closed")
	}
	newClient := func(getState func(context.Context, string) (*homeassistant.Entity, error)) *UniversalMockClient {
		return &UniversalMockClient{
			GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
				return kitchenNightAutomation(), nil
			},
			GetStateFn: getState,
		}
	}
	run := func(t *testing.T, client *UniversalMockClient, args map[string]any) string {
		t.Helper()
		result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client, args)
		if err != nil {
			t.Fatalf("handleManageAutomation() error = %v", err)
		}
		text := resultText(t, result)
		if result.IsError {
			t.Fatalf("IsError = true, want false: %s", text)
		}
		return text
	}

	t.Run("natural", func(t *testing.T) {
		t.Parallel()

		text := run(t, newClient(failingState), map[string]any{"action": "get", "automation_id": "kitchen_night"})
		if line, want := firstLine(text), "Automation: Kitchen Night (state unknown)"; line != want {
			t.Errorf("first line = %q, want %q", line, want)
		}
	})

	t.Run("json", func(t *testing.T) {
		t.Parallel()

		text := run(t, newClient(failingState),
			map[string]any{"action": "get", "automation_id": "kitchen_night", "format": "json"})
		if !strings.Contains(text, `"state":""`) {
			t.Errorf("JSON missing %q:\n%s", `"state":""`, text)
		}
		for _, key := range []string{`"friendly_name"`, `"last_triggered"`} {
			if strings.Contains(text, key) {
				t.Errorf("JSON must not contain %s:\n%s", key, text)
			}
		}
		var got struct {
			Config struct {
				Alias string `json:"alias"`
			} `json:"config"`
		}
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("output is not JSON: %v\n%s", err, text)
		}
		if got.Config.Alias != "Kitchen Night" {
			t.Errorf("config.alias = %q, want %q", got.Config.Alias, "Kitchen Night")
		}
	})

	t.Run("state without friendly_name and null last_triggered", func(t *testing.T) {
		t.Parallel()

		client := newClient(kitchenNightState("on", map[string]any{"last_triggered": nil}))
		text := run(t, client, map[string]any{"action": "get", "automation_id": "kitchen_night"})
		if line, want := firstLine(text), "Automation: Kitchen Night (enabled)"; line != want {
			t.Errorf("first line = %q, want %q", line, want)
		}
		if strings.Contains(text, "Last triggered") {
			t.Errorf("output must not show %q:\n%s", "Last triggered", text)
		}
	})
}

// TestManageAutomation_Get_FailedBlueprint pins D2 end to end (#404): an automation whose
// blueprint Home Assistant could not expand comes back from automation/config with only
// use_blueprint; get shows the runtime state, the blueprint path and the not-expanded
// message instead of "Triggers: None".
func TestManageAutomation_Get_FailedBlueprint(t *testing.T) {
	t.Parallel()

	const (
		raw            = `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall","light_target":{"entity_id":["light.a","light.b"]},"no_motion_wait":120,"cond":"{{ a < b }}"}}}`
		notExpandedMsg = "Triggers, conditions and actions: defined by the blueprint, not expanded by Home Assistant (blueprint missing or inputs invalid)"
	)
	client := &UniversalMockClient{
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			var cfg homeassistant.AutomationConfig
			if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
				return nil, err
			}
			return &homeassistant.Automation{EntityID: "automation.motion_light", Config: &cfg}, nil
		},
		GetStateFn: kitchenNightState("unavailable", nil),
	}

	result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client,
		map[string]any{"action": "get", "automation_id": "bp1"})
	if err != nil {
		t.Fatalf("handleManageAutomation() error = %v", err)
	}
	text := resultText(t, result)
	if result.IsError {
		t.Fatalf("unexpected error result: %s", text)
	}

	if line, want := firstLine(text), "Automation: Motion light (unavailable)"; line != want {
		t.Errorf("first line = %q, want %q", line, want)
	}
	bpAt := strings.Index(text, "Blueprint: homeassistant/motion_light.yaml\n")
	if bpAt < 0 {
		t.Fatalf("output missing the Blueprint line\n%s", text)
	}
	if msgAt := strings.Index(text, notExpandedMsg); msgAt < bpAt {
		t.Errorf("output missing %q after the Blueprint line\n%s", notExpandedMsg, text)
	}
	if strings.Contains(text, "Triggers: None") {
		t.Errorf("output must not contain %q\n%s", "Triggers: None", text)
	}
}

func TestManageAutomation_Create(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAutomationClient
		wantError    bool
		wantContains []string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":            "create",
				"alias":             "Turn On Living Room Lights",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantContains: []string{"created successfully", "turn_on_living_room_lights"},
		},
		{
			name: "error - missing alias",
			args: map[string]any{
				"action":            "create",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"alias is required"},
		},
		{
			name: "error - missing trigger",
			args: map[string]any{
				"action":            "create",
				"alias":             "Test",
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"trigger is required"},
		},
		{
			name: "error - missing automation_action",
			args: map[string]any{
				"action":  "create",
				"alias":   "Test",
				"trigger": []any{map[string]any{"platform": "state"}},
			},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"automation_action is required"},
		},
		{
			name: "error - client error",
			args: map[string]any{
				"action":            "create",
				"alias":             "Test",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{createErr: errors.New("failed")},
			wantError:    true,
			wantContains: []string{"Error creating automation"},
		},
		{
			name: "success - empty trigger array creates manual-only automation",
			args: map[string]any{
				"action":            "create",
				"alias":             "Manual Only Test",
				"trigger":           []any{},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantContains: []string{"created successfully", "manual-only", "placeholder trigger inserted"},
		},
		{
			name: "error - empty automation_action array",
			args: map[string]any{
				"action":            "create",
				"alias":             "Test",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{},
			},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"at least one action"},
		},
		{
			name: "create with explicit automation_id",
			args: map[string]any{
				"action":            "create",
				"alias":             "Wärme Büro",
				"automation_id":     "warme_buro",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantContains: []string{"created successfully", "entity_id: automation.warme_buro", "config_id: warme_buro"},
		},
		{
			name: "create with prefixed automation_id strips prefix",
			args: map[string]any{
				"action":            "create",
				"alias":             "My Automation",
				"automation_id":     "automation.my_id",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantContains: []string{"created successfully", "entity_id: automation.my_automation", "config_id: my_id"},
		},
		{
			name: "error - invalid automation_id with spaces",
			args: map[string]any{
				"action":            "create",
				"alias":             "My Automation",
				"automation_id":     "Mein Ding",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"automation_id must contain only"},
		},
		{
			name: "create without automation_id falls back to alias",
			args: map[string]any{
				"action":            "create",
				"alias":             "Turn Off All Lights",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "light.turn_off"}},
			},
			client:       &mockAutomationClient{},
			wantContains: []string{"created successfully", "entity_id: automation.turn_off_all_lights", "config_id: turn_off_all_lights"},
		},
		{
			name: "create with mismatched automation_id and alias shows both ids",
			args: map[string]any{
				"action":            "create",
				"alias":             "Spülmaschine bei Solarüberschuss einschalten",
				"automation_id":     "dishwasher_solar_surplus",
				"trigger":           []any{map[string]any{"platform": "state"}},
				"automation_action": []any{map[string]any{"service": "switch.turn_on"}},
			},
			client:       &mockAutomationClient{},
			wantContains: []string{"entity_id: automation.spulmaschine_bei_solaruberschuss_einschalten", "config_id: dishwasher_solar_surplus"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
		})
	}
}

func TestManageAutomation_Create_PlaceholderTriggerVerification(t *testing.T) {
	t.Parallel()

	client := &mockAutomationClient{}
	h := &AutomationHandlers{}

	args := map[string]any{
		"action":            "create",
		"alias":             "Manual Only Test",
		"trigger":           []any{},
		"automation_action": []any{map[string]any{"service": "light.turn_on"}},
	}

	result, err := h.handleManageAutomation(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleManageAutomation() unexpected error = %v", err)
	}

	if result.IsError {
		t.Errorf("Expected success, got error: %s", result.Content[0].Text)
	}

	// Verify placeholder trigger was inserted
	if client.lastCreatedConfig == nil {
		t.Fatal("Expected config to be captured")
	}

	if len(client.lastCreatedConfig.Triggers) != 1 {
		t.Errorf("Expected 1 trigger, got %d", len(client.lastCreatedConfig.Triggers))
	}

	// Verify it's the placeholder trigger
	trigger, ok := client.lastCreatedConfig.Triggers[0].(map[string]any)
	if !ok {
		t.Fatal("Expected trigger to be map[string]any")
	}

	if trigger["event_type"] != "ha_mcp_manual_only_placeholder" {
		t.Errorf("Expected placeholder trigger, got %v", trigger)
	}
}

func TestResolveAutomationTriggers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		args           map[string]any
		wantTriggers   []any
		wantAutoFilled bool
	}{
		{
			name:           "missing trigger key",
			args:           map[string]any{},
			wantTriggers:   nil,
			wantAutoFilled: false,
		},
		{
			name:           "empty trigger array",
			args:           map[string]any{"trigger": []any{}},
			wantTriggers:   manualOnlyTrigger,
			wantAutoFilled: true,
		},
		{
			name: "non-empty trigger array",
			args: map[string]any{
				"trigger": []any{map[string]any{"platform": "state"}},
			},
			wantTriggers:   []any{map[string]any{"platform": "state"}},
			wantAutoFilled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			triggers, autoFilled := resolveAutomationTriggers(tt.args)

			if autoFilled != tt.wantAutoFilled {
				t.Errorf("autoFilled = %v, want %v", autoFilled, tt.wantAutoFilled)
			}

			if tt.wantTriggers == nil {
				if triggers != nil {
					t.Errorf("Expected nil triggers, got %v", triggers)
				}
			} else {
				if len(triggers) != len(tt.wantTriggers) {
					t.Errorf("len(triggers) = %d, want %d", len(triggers), len(tt.wantTriggers))
				}
			}
		})
	}
}

func TestManageAutomation_Update(t *testing.T) {
	t.Parallel()

	// Helper to create a fresh automation for each test to avoid data races
	newExistingAutomation := func() *homeassistant.Automation {
		return &homeassistant.Automation{
			EntityID: "automation.test_automation",
			State:    "on",
			Config:   &homeassistant.AutomationConfig{ID: "test_automation", Alias: "Test Automation"},
		}
	}

	tests := []struct {
		name         string
		args         map[string]any
		setupClient  func() *mockAutomationClient
		wantError    bool
		wantContains []string
	}{
		{
			name: "success",
			args: map[string]any{"action": "update", "automation_id": "test_automation", "alias": "Updated"},
			setupClient: func() *mockAutomationClient {
				return &mockAutomationClient{
					automations:         []homeassistant.Automation{{EntityID: "automation.test_automation", ConfigID: "test_automation"}},
					automation:          newExistingAutomation(),
					getEntityRegistryFn: storageManagedRegistry("automation.test_automation"),
				}
			},
			wantContains: []string{"updated successfully"},
		},
		{
			name: "success - entity_id alias",
			args: map[string]any{"action": "update", "entity_id": "automation.test_automation", "alias": "Updated"},
			setupClient: func() *mockAutomationClient {
				return &mockAutomationClient{
					automations:         []homeassistant.Automation{{EntityID: "automation.test_automation", ConfigID: "test_automation"}},
					automation:          newExistingAutomation(),
					getEntityRegistryFn: storageManagedRegistry("automation.test_automation"),
				}
			},
			wantContains: []string{"updated successfully"},
		},
		{
			name:         "error - missing automation_id",
			args:         map[string]any{"action": "update"},
			setupClient:  func() *mockAutomationClient { return &mockAutomationClient{} },
			wantError:    true,
			wantContains: []string{"automation_id is required"},
		},
		{
			name:         "error - automation not found",
			args:         map[string]any{"action": "update", "automation_id": "nonexistent"},
			setupClient:  func() *mockAutomationClient { return &mockAutomationClient{automationErr: errors.New("not found")} },
			wantError:    true,
			wantContains: []string{"Error getting current automation"},
		},
		{
			name: "error - update fails",
			args: map[string]any{"action": "update", "automation_id": "test_automation", "alias": "New"},
			setupClient: func() *mockAutomationClient {
				return &mockAutomationClient{
					automations:         []homeassistant.Automation{{EntityID: "automation.test_automation", ConfigID: "test_automation"}},
					automation:          newExistingAutomation(),
					updateErr:           errors.New("failed"),
					getEntityRegistryFn: storageManagedRegistry("automation.test_automation"),
				}
			},
			wantError:    true,
			wantContains: []string{"Error updating automation"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.setupClient(), tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
		})
	}
}

func TestManageAutomation_Delete_SendsNoReload(t *testing.T) {
	t.Parallel()

	var calls []string
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}, nil
	}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		return &homeassistant.Automation{
			EntityID: "automation.test",
			Config:   &homeassistant.AutomationConfig{ID: "test", Alias: "Test"},
		}, nil
	}
	client.DeleteAutomationFn = func(context.Context, string) error { return nil }
	client.GetStateFn = func(context.Context, string) (*homeassistant.Entity, error) {
		return nil, homeassistant.ErrEntityNotFound
	}
	client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
		calls = append(calls, domain+"."+service)
		return nil, nil
	}

	h := &AutomationHandlers{}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := h.handleManageAutomation(ctx, client, map[string]any{"action": "delete", "automation_id": "test"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if len(calls) != 0 {
		t.Errorf("delete must not call any service (no full automation.reload), got %v", calls)
	}
}

func TestManageAutomation_Delete_WaitsOnResolvedEntityID(t *testing.T) {
	t.Parallel()

	var stateIDs []string
	client := &UniversalMockClient{}
	client.GetAutomationFn = func(_ context.Context, id string) (*homeassistant.Automation, error) {
		if id == "kitchen_lights_v2" {
			return &homeassistant.Automation{
				EntityID:     "automation.kitchen_lights_v2",
				FriendlyName: "Kitchen Lights",
				Config:       &homeassistant.AutomationConfig{ID: "1700000000001", Alias: "Kitchen Lights"},
			}, nil
		}
		return nil, errors.New("automation not found")
	}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.kitchen_lights_v2", FriendlyName: "Kitchen Lights"}}, nil
	}
	client.DeleteAutomationFn = func(context.Context, string) error { return nil }
	client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		stateIDs = append(stateIDs, entityID)
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}

	h := &AutomationHandlers{}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := h.handleManageAutomation(ctx, client, map[string]any{"action": "delete", "automation_id": "Kitchen Lights"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if len(stateIDs) == 0 {
		t.Fatal("expected GetState to be polled for the deleted entity")
	}
	for _, id := range stateIDs {
		if id != "automation.kitchen_lights_v2" {
			t.Errorf("GetState called with %q, want only automation.kitchen_lights_v2", id)
		}
	}
}

func TestManageAutomation_Delete_StillVisible_Warns(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}, nil
	}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		return &homeassistant.Automation{
			EntityID: "automation.test",
			Config:   &homeassistant.AutomationConfig{ID: "test", Alias: "Test"},
		}, nil
	}
	client.DeleteAutomationFn = func(context.Context, string) error { return nil }
	client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
	}

	h := &AutomationHandlers{}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := h.handleManageAutomation(ctx, client, map[string]any{"action": "delete", "automation_id": "test"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if text := result.Content[0].Text; !strings.Contains(text, automationDeleteVisibleWarning) {
		t.Errorf("expected still-visible warning %q, got: %s", automationDeleteVisibleWarning, text)
	}
}

func TestManageAutomation_Delete(t *testing.T) {
	t.Parallel()

	// Default test automation
	defaultAutomation := &homeassistant.Automation{
		EntityID:     "automation.test",
		State:        "on",
		FriendlyName: "Test Automation",
		Config: &homeassistant.AutomationConfig{
			ID:    "test",
			Alias: "Test Automation",
		},
	}

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAutomationClient
		wantError    bool
		wantContains []string
	}{
		{
			name:         "success",
			args:         map[string]any{"action": "delete", "automation_id": "test_automation"},
			client:       &mockAutomationClient{automations: []homeassistant.Automation{{EntityID: "automation.test_automation", ConfigID: "test_automation"}}, automation: defaultAutomation},
			wantContains: []string{"deleted successfully"},
		},
		{
			name:         "success - entity_id alias",
			args:         map[string]any{"action": "delete", "entity_id": "automation.test_automation"},
			client:       &mockAutomationClient{automations: []homeassistant.Automation{{EntityID: "automation.test_automation", ConfigID: "test_automation"}}, automation: defaultAutomation},
			wantContains: []string{"deleted successfully"},
		},
		{
			name:         "error - missing automation_id",
			args:         map[string]any{"action": "delete"},
			client:       &mockAutomationClient{automation: defaultAutomation},
			wantError:    true,
			wantContains: []string{"automation_id is required"},
		},
		{
			name:         "error - client error",
			args:         map[string]any{"action": "delete", "automation_id": "test"},
			client:       &mockAutomationClient{automations: []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}, automation: defaultAutomation, deleteErr: errors.New("failed")},
			wantError:    true,
			wantContains: []string{"Error deleting automation"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
		})
	}
}

func TestManageAutomation_Toggle(t *testing.T) {
	t.Parallel()

	known := func() []homeassistant.Automation {
		return []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}
	}

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAutomationClient
		wantError    bool
		wantContains []string
		wantToggleID string // "" = ToggleAutomation must not be called
	}{
		{
			name:         "success - enable",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": true},
			client:       &mockAutomationClient{automations: known()},
			wantContains: []string{"enabled successfully"},
			wantToggleID: "automation.test",
		},
		{
			name:         "success - enable via entity_id alias",
			args:         map[string]any{"action": "toggle", "entity_id": "automation.test", "enabled": true},
			client:       &mockAutomationClient{automations: known()},
			wantContains: []string{"enabled successfully"},
			wantToggleID: "automation.test",
		},
		{
			name:         "success - disable",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": false},
			client:       &mockAutomationClient{automations: known()},
			wantContains: []string{"disabled successfully"},
			wantToggleID: "automation.test",
		},
		{
			name: "success - config id with differing slug",
			args: map[string]any{"action": "toggle", "automation_id": "x_wake_0630", "enabled": false},
			client: &mockAutomationClient{automations: []homeassistant.Automation{
				{EntityID: "automation.x_wake_06_30", ConfigID: "x_wake_0630"},
			}},
			wantContains: []string{"automation.x_wake_06_30", "disabled successfully"},
			wantToggleID: "automation.x_wake_06_30",
		},
		{
			name:         "error - unknown automation",
			args:         map[string]any{"action": "toggle", "automation_id": "nope", "enabled": true},
			client:       &mockAutomationClient{automations: known()},
			wantError:    true,
			wantContains: []string{"automation not found"},
		},
		{
			name: "error - alias only gives hint",
			args: map[string]any{"action": "toggle", "automation_id": "X wake 06:30", "enabled": true},
			client: &mockAutomationClient{automations: []homeassistant.Automation{
				{EntityID: "automation.x_wake_06_30", FriendlyName: "X wake 06:30"},
			}},
			wantError:    true,
			wantContains: []string{"did you mean automation.x_wake_06_30"},
		},
		{
			name:         "error - list failure",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": true},
			client:       &mockAutomationClient{automationsErr: errors.New("ws down")},
			wantError:    true,
			wantContains: []string{"ws down"},
		},
		{
			name:         "error - missing automation_id",
			args:         map[string]any{"action": "toggle", "enabled": true},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"automation_id is required"},
		},
		{
			// Argument errors come before any Home Assistant call: the failing list proves none is made.
			name:         "error - missing enabled",
			args:         map[string]any{"action": "toggle", "automation_id": "test"},
			client:       &mockAutomationClient{automationsErr: errors.New("list must not be called")},
			wantError:    true,
			wantContains: []string{"enabled is required"},
		},
		{
			name:         "error - client error",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": true},
			client:       &mockAutomationClient{automations: known(), toggleErr: errors.New("failed")},
			wantError:    true,
			wantContains: []string{"Error toggling automation"},
			wantToggleID: "automation.test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q, got %q", want, content)
				}
			}
			if tt.client.lastToggleID != tt.wantToggleID {
				t.Errorf("ToggleAutomation called with %q, want %q", tt.client.lastToggleID, tt.wantToggleID)
			}
		})
	}
}

func TestManageAutomation_InvalidAction(t *testing.T) {
	t.Parallel()

	h := &AutomationHandlers{}
	client := &mockAutomationClient{}

	// Test missing action
	result, err := h.handleManageAutomation(context.Background(), client, map[string]any{})
	if err != nil {
		t.Fatalf("handleManageAutomation() returned error: %v", err)
	}
	if !result.IsError {
		t.Error("Expected error for missing action")
	}
	if !strings.Contains(result.Content[0].Text, "action is required") {
		t.Errorf("Expected 'action is required' error, got: %s", result.Content[0].Text)
	}

	// Test invalid action
	result, err = h.handleManageAutomation(context.Background(), client, map[string]any{"action": "invalid"})
	if err != nil {
		t.Fatalf("handleManageAutomation() returned error: %v", err)
	}
	if !result.IsError {
		t.Error("Expected error for invalid action")
	}
	if !strings.Contains(result.Content[0].Text, "invalid action") {
		t.Errorf("Expected 'invalid action' error, got: %s", result.Content[0].Text)
	}
}

func TestManageAutomation_Patch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:       "morning_routine",
		Alias:    "Morning Routine",
		Mode:     "single",
		Triggers: []any{map[string]any{"trigger": "time", "at": "07:00"}},
		Actions:  []any{map[string]any{"action": "light.turn_on"}},
	}

	h := &AutomationHandlers{}

	tests := []handlerTestCase{
		{
			name: "patch - missing automation_id",
			args: map[string]any{
				"action":     "patch",
				"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
			},
			wantError:    true,
			wantContains: []string{"automation_id is required for patch action", "Use 'list' action"},
		},
		{
			name: "patch - success via entity_id alias",
			args: map[string]any{
				"action":    "patch",
				"entity_id": "automation.morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantContains: []string{"patched successfully"},
		},
		{
			name: "patch - missing operations",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
			},
			wantError:    true,
			wantContains: []string{"operations is required"},
		},
		{
			name: "patch - empty operations",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations":    []any{},
			},
			wantError:    true,
			wantContains: []string{"must contain at least one"},
		},
		{
			name: "patch - success replace mode",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "1 operations"},
		},
		{
			name: "patch - success add action",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "add", "path": "/actions/-", "value": map[string]any{"action": "light.turn_off"}},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "patch - invalid op returns error",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "invalid_op", "path": "/mode"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"invalid operation"},
		},
		{
			name: "patch - bad path returns error",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/nonexistent_field/0", "value": "x"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"error applying patch"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageAutomation)
}

func TestManageAutomation_SemanticPatch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:    "morning_routine",
		Alias: "Morning Routine",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": "binary_sensor.door", "to": "on"},
			map[string]any{"platform": "time", "at": "07:00"},
		},
		Conditions: []any{
			map[string]any{"condition": "state", "entity_id": "input_boolean.vacation", "state": "off"},
		},
		Actions: []any{
			map[string]any{"action": "light.turn_on"},
		},
	}

	h := &AutomationHandlers{}

	tests := []handlerTestCase{
		{
			name: "semantic patch - add for to trigger by entity_id",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "add",
						"match":   map[string]any{"entity_id": "binary_sensor.door"},
						"section": "triggers",
						"field":   "for",
						"value":   "00:05:00",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "semantic patch - replace condition state",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "replace",
						"match":   map[string]any{"entity_id": "input_boolean.vacation"},
						"section": "conditions",
						"field":   "state",
						"value":   "on",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "semantic patch - no match returns error",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "add",
						"match":   map[string]any{"entity_id": "binary_sensor.nonexistent"},
						"section": "triggers",
						"field":   "for",
						"value":   "00:05:00",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"error applying patch", "no elements"},
		},
		{
			name: "semantic patch - move op rejected",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "move",
						"match":   map[string]any{"entity_id": "binary_sensor.door"},
						"section": "triggers",
						"field":   "for",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"move/copy"},
		},
		{
			name: "semantic patch - missing section rejected",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":    "replace",
						"match": map[string]any{"entity_id": "binary_sensor.door"},
						"field": "for",
						"value": "x",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"'section' is required"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageAutomation)
}

// Test helper functions

func TestGetString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, key, expected string
		args                map[string]any
	}{
		{"existing string key", "key", "value", map[string]any{"key": "value"}},
		{"non-existing key", "key", "", map[string]any{"other": "value"}},
		{"non-string value", "key", "", map[string]any{"key": 123}},
		{"nil map", "key", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := getString(tt.args, tt.key); got != tt.expected {
				t.Errorf("getString() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestGetSlice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		args      map[string]any
		key       string
		expectNil bool
		expectLen int
	}{
		{"existing slice", map[string]any{"key": []any{"a", "b"}}, "key", false, 2},
		{"non-existing key", map[string]any{"other": []any{"a"}}, "key", true, 0},
		{"non-slice value", map[string]any{"key": "string"}, "key", true, 0},
		{"nil map", nil, "key", true, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := getSlice(tt.args, tt.key)
			if tt.expectNil && result != nil {
				t.Errorf("getSlice() = %v, want nil", result)
			}
			if !tt.expectNil && (result == nil || len(result) != tt.expectLen) {
				t.Errorf("getSlice() len = %d, want %d", len(result), tt.expectLen)
			}
		})
	}
}

func TestParseAutomationFilters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		args     map[string]any
		expected automationFilters
	}{
		{"empty args", map[string]any{}, automationFilters{}},
		{"all filters", map[string]any{"state": "on", "alias": "test", "entity_id": "light.test"}, automationFilters{state: "on", alias: "test", entityID: "light.test"}},
		{"partial filters", map[string]any{"state": "off"}, automationFilters{state: "off"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseAutomationFilters(tt.args)
			if err != nil {
				t.Fatalf("parseAutomationFilters() error = %v", err)
			}
			if got != tt.expected {
				t.Errorf("parseAutomationFilters() = %+v, want %+v", got, tt.expected)
			}
		})
	}
}

func TestMatchesStateFilter(t *testing.T) {
	t.Parallel()

	auto := homeassistant.Automation{State: "on"}
	tests := []struct {
		name        string
		stateFilter string
		want        bool
	}{
		{"empty filter", "", true},
		{"matching state", "on", true},
		{"non-matching state", "off", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := matchesStateFilter(auto, tt.stateFilter); got != tt.want {
				t.Errorf("matchesStateFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesAliasFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, friendlyName, aliasFilter string
		want                            bool
	}{
		{"empty filter", "Test", "", true},
		{"exact match", "Test", "Test", true},
		{"partial match", "Turn On Lights", "on", true},
		{"case insensitive", "Turn On Lights", "LIGHTS", true},
		{"no match", "Turn On Lights", "switch", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			auto := homeassistant.Automation{FriendlyName: tt.friendlyName}
			if got := matchesAliasFilter(auto, tt.aliasFilter); got != tt.want {
				t.Errorf("matchesAliasFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesEntityIDFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		config         *homeassistant.AutomationConfig
		entityIDFilter string
		want           bool
	}{
		{"empty filter", nil, "", true},
		{"nil config with filter", nil, "light.test", false},
		{"entity in triggers", &homeassistant.AutomationConfig{Triggers: []any{map[string]any{"entity_id": "light.test"}}}, "light.test", true},
		{"entity in actions", &homeassistant.AutomationConfig{Actions: []any{map[string]any{"entity_id": "switch.test"}}}, "switch.test", true},
		{"entity not found", &homeassistant.AutomationConfig{Triggers: []any{map[string]any{"entity_id": "light.bedroom"}}}, "sensor.temp", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := matchesEntityIDFilter(tt.config, tt.entityIDFilter); got != tt.want {
				t.Errorf("matchesEntityIDFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAutomationFilters_NeedsConfigForFiltering(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		filters automationFilters
		want    bool
	}{
		{"no entity_id", automationFilters{state: "on"}, false},
		{"with entity_id", automationFilters{entityID: "light.test"}, true},
		{"empty filters", automationFilters{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.filters.needsConfigForFiltering(); got != tt.want {
				t.Errorf("needsConfigForFiltering() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildCompactAutomationOutput(t *testing.T) {
	t.Parallel()

	automations := []homeassistant.Automation{
		{EntityID: "automation.test1", State: "on", FriendlyName: "Test 1"},
		{EntityID: "automation.test2", State: "off", FriendlyName: "Test 2"},
	}

	output, err := buildCompactAutomationOutput(automations)
	if err != nil {
		t.Fatalf("buildCompactAutomationOutput() error = %v", err)
	}

	result := string(output)
	for _, expected := range []string{"automation.test1", "on", "Test 1", "automation.test2", "off"} {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected output to contain %q", expected)
		}
	}
}

func TestBuildCompactAutomationOutput_Empty(t *testing.T) {
	t.Parallel()

	output, err := buildCompactAutomationOutput([]homeassistant.Automation{})
	if err != nil {
		t.Fatalf("buildCompactAutomationOutput() error = %v", err)
	}
	if string(output) != "[]" {
		t.Errorf("Expected empty array '[]', got: %s", output)
	}
}

func TestGenerateAutomationID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, alias, expected string
	}{
		{"simple lowercase", "test", "test"},
		{"uppercase to lowercase", "TEST", "test"},
		{"spaces to underscores", "Turn On Lights", "turn_on_lights"},
		{"hyphens to underscores", "turn-on-lights", "turn_on_lights"},
		{"numbers preserved", "Test 123", "test_123"},
		{"special characters removed", "Test! @Auto# $%", "test_auto"},
		{"multiple spaces collapsed", "test   spaces", "test_spaces"},
		{"empty string", "", ""},
		{"only special characters", "!@#$%", ""},
		{"german umlauts transliterated", "Wärme Büro", "warme_buro"},
		{"issue 58 alias", "Spülmaschine bei Solarüberschuss einschalten", "spulmaschine_bei_solaruberschuss_einschalten"},
		{"accented latin", "Café résumé", "cafe_resume"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := generateAutomationID(tt.alias); got != tt.expected {
				t.Errorf("generateAutomationID(%q) = %q, want %q", tt.alias, got, tt.expected)
			}
		})
	}
}

func TestCompactAutomationEntryJSON(t *testing.T) {
	t.Parallel()

	entry := compactAutomationEntry{
		EntityID:      "automation.test",
		State:         "on",
		Alias:         "Test Automation",
		LastTriggered: "2024-01-15T10:30:00Z",
	}

	output, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	result := string(output)
	for _, expected := range []string{"automation.test", "on", "Test Automation"} {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected output to contain %q", expected)
		}
	}
}

func TestFindAutomationByAlias(t *testing.T) {
	t.Parallel()

	automationWithAlias := &homeassistant.Automation{
		EntityID:     "automation.morning_lights",
		State:        "on",
		FriendlyName: "Morning Lights Routine",
		Config: &homeassistant.AutomationConfig{
			ID:    "morning_lights",
			Alias: "Morning Lights Routine",
		},
	}

	tests := []struct {
		name          string
		searchID      string
		automations   []homeassistant.Automation
		automationMap map[string]*homeassistant.Automation
		wantFound     bool
		wantEntityID  string
	}{
		{
			name:     "find by alias - exact match",
			searchID: "Morning Lights Routine",
			automations: []homeassistant.Automation{
				{EntityID: "automation.morning_lights", State: "on", FriendlyName: "Morning Lights Routine"},
			},
			automationMap: map[string]*homeassistant.Automation{
				"morning_lights": automationWithAlias,
			},
			wantFound:    true,
			wantEntityID: "automation.morning_lights",
		},
		{
			name:     "find by alias - partial match",
			searchID: "morning lights",
			automations: []homeassistant.Automation{
				{EntityID: "automation.morning_lights", State: "on", FriendlyName: "Morning Lights Routine"},
			},
			automationMap: map[string]*homeassistant.Automation{
				"morning_lights": automationWithAlias,
			},
			wantFound:    true,
			wantEntityID: "automation.morning_lights",
		},
		{
			name:     "find by alias - case insensitive",
			searchID: "MORNING LIGHTS",
			automations: []homeassistant.Automation{
				{EntityID: "automation.morning_lights", State: "on", FriendlyName: "Morning Lights Routine"},
			},
			automationMap: map[string]*homeassistant.Automation{
				"morning_lights": automationWithAlias,
			},
			wantFound:    true,
			wantEntityID: "automation.morning_lights",
		},
		{
			name:     "find by friendly_name - partial match",
			searchID: "Routine",
			automations: []homeassistant.Automation{
				{EntityID: "automation.morning_lights", State: "on", FriendlyName: "Morning Lights Routine"},
			},
			automationMap: map[string]*homeassistant.Automation{
				"morning_lights": automationWithAlias,
			},
			wantFound:    true,
			wantEntityID: "automation.morning_lights",
		},
		{
			name:     "not found - no matching alias or friendly_name",
			searchID: "nonexistent",
			automations: []homeassistant.Automation{
				{EntityID: "automation.morning_lights", State: "on", FriendlyName: "Morning Lights Routine"},
			},
			automationMap: map[string]*homeassistant.Automation{
				"morning_lights": automationWithAlias,
			},
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockAutomationClient{
				automations:   tt.automations,
				automationMap: tt.automationMap,
			}

			h := &AutomationHandlers{}
			result, err := h.findAutomationByID(context.Background(), client, tt.searchID)

			if tt.wantFound {
				if err != nil {
					t.Errorf("findAutomationByID() unexpected error = %v", err)
					return
				}
				if result == nil {
					t.Error("findAutomationByID() returned nil, want automation")
					return
				}
				if result.EntityID != tt.wantEntityID {
					t.Errorf("findAutomationByID() EntityID = %q, want %q", result.EntityID, tt.wantEntityID)
				}
			} else {
				if err == nil {
					t.Error("findAutomationByID() expected error, got nil")
				}
			}
		})
	}
}

func TestManageAutomation_GetByFriendlyName(t *testing.T) {
	t.Parallel()

	testAutomation := &homeassistant.Automation{
		EntityID:     "automation.test_automation",
		State:        "on",
		FriendlyName: "Test Morning Routine",
		Config: &homeassistant.AutomationConfig{
			ID:    "test_automation",
			Alias: "Test Morning Routine",
		},
	}

	tests := []struct {
		name         string
		args         map[string]any
		setupClient  func() *mockAutomationClient
		wantError    bool
		wantContains []string
	}{
		{
			name: "get by alias - partial match",
			args: map[string]any{"action": "get", "automation_id": "morning routine"},
			setupClient: func() *mockAutomationClient {
				// Don't set automationErr - use automationMap only to return proper results for valid IDs
				return &mockAutomationClient{
					automations: []homeassistant.Automation{
						{EntityID: "automation.test_automation", State: "on", FriendlyName: "Test Morning Routine"},
					},
					automationMap: map[string]*homeassistant.Automation{
						"test_automation": testAutomation,
					},
				}
			},
			wantContains: []string{"Test Morning Routine"},
		},
		{
			name: "get by friendly_name - case insensitive",
			args: map[string]any{"action": "get", "automation_id": "TEST MORNING"},
			setupClient: func() *mockAutomationClient {
				// Don't set automationErr - use automationMap only
				return &mockAutomationClient{
					automations: []homeassistant.Automation{
						{EntityID: "automation.test_automation", State: "on", FriendlyName: "Test Morning Routine"},
					},
					automationMap: map[string]*homeassistant.Automation{
						"test_automation": testAutomation,
					},
				}
			},
			wantContains: []string{"Test Morning Routine"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.setupClient(), tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
		})
	}
}

func TestNormalizeAutomationID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		input        string
		wantEntityID string
		wantConfigID string
	}{
		{
			name:         "with automation prefix",
			input:        "automation.test_auto",
			wantEntityID: "automation.test_auto",
			wantConfigID: "test_auto",
		},
		{
			name:         "without prefix",
			input:        "test_auto",
			wantEntityID: "automation.test_auto",
			wantConfigID: "test_auto",
		},
		{
			name:         "with prefix - complex ID",
			input:        "automation.my_morning_routine",
			wantEntityID: "automation.my_morning_routine",
			wantConfigID: "my_morning_routine",
		},
		{
			name:         "without prefix - complex ID",
			input:        "my_morning_routine",
			wantEntityID: "automation.my_morning_routine",
			wantConfigID: "my_morning_routine",
		},
		{
			name:         "empty string",
			input:        "",
			wantEntityID: "automation.",
			wantConfigID: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotEntityID, gotConfigID := normalizeAutomationID(tt.input)
			if gotEntityID != tt.wantEntityID {
				t.Errorf("normalizeAutomationID(%q) entityID = %q, want %q", tt.input, gotEntityID, tt.wantEntityID)
			}
			if gotConfigID != tt.wantConfigID {
				t.Errorf("normalizeAutomationID(%q) configID = %q, want %q", tt.input, gotConfigID, tt.wantConfigID)
			}
		})
	}
}

func TestAutomationHandlers_IDNormalization(t *testing.T) {
	t.Parallel()

	// Factory function to create fresh automation instances per subtest
	newTestAutomation := func() *homeassistant.Automation {
		config := &homeassistant.AutomationConfig{
			ID:    "test_auto",
			Alias: "Test Automation",
		}
		return &homeassistant.Automation{
			EntityID:     "automation.test_auto",
			State:        "on",
			FriendlyName: "Test Automation",
			Config:       config,
		}
	}

	tests := []struct {
		name           string
		action         string
		inputID        string
		wantGetID      string
		wantUpdateID   string
		wantDeleteID   string
		wantToggleID   string
		additionalArgs map[string]any
	}{
		{
			name:      "get - with prefix",
			action:    "get",
			inputID:   "automation.test_auto",
			wantGetID: "test_auto",
		},
		{
			name:      "get - without prefix",
			action:    "get",
			inputID:   "test_auto",
			wantGetID: "test_auto",
		},
		{
			name:         "update - with prefix",
			action:       "update",
			inputID:      "automation.test_auto",
			wantGetID:    "test_auto",
			wantUpdateID: "test_auto",
			additionalArgs: map[string]any{
				"alias": "Updated Name",
			},
		},
		{
			name:         "update - without prefix",
			action:       "update",
			inputID:      "test_auto",
			wantGetID:    "test_auto",
			wantUpdateID: "test_auto",
			additionalArgs: map[string]any{
				"alias": "Updated Name",
			},
		},
		{
			name:         "delete - with prefix",
			action:       "delete",
			inputID:      "automation.test_auto",
			wantDeleteID: "test_auto",
		},
		{
			name:         "delete - without prefix",
			action:       "delete",
			inputID:      "test_auto",
			wantDeleteID: "test_auto",
		},
		{
			name:         "toggle - with prefix",
			action:       "toggle",
			inputID:      "automation.test_auto",
			wantToggleID: "automation.test_auto",
			additionalArgs: map[string]any{
				"enabled": true,
			},
		},
		{
			name:         "toggle - without prefix",
			action:       "toggle",
			inputID:      "test_auto",
			wantToggleID: "automation.test_auto",
			additionalArgs: map[string]any{
				"enabled": false,
			},
		},
	}

	// Run tests with matching IDs (current behavior)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Create fresh automation instance for this subtest
			testAutomation := newTestAutomation()
			client := &mockAutomationClient{
				automation: testAutomation,
				automationMap: map[string]*homeassistant.Automation{
					"test_auto": testAutomation,
				},
				// Vestigial: GetEntityRegistry is no longer consulted by the write guard (which now
				// reads GetConfigFileEntry, defaulting to "present" when unset).
				getEntityRegistryFn: storageManagedRegistry("automation.test_auto"),
			}
			if tt.action != "get" {
				// toggle, update and delete resolve the input against the automation list before acting.
				client.automations = []homeassistant.Automation{{EntityID: "automation.test_auto", ConfigID: "test_auto"}}
			}

			h := &AutomationHandlers{}
			args := map[string]any{
				"action":        tt.action,
				"automation_id": tt.inputID,
			}
			for k, v := range tt.additionalArgs {
				args[k] = v
			}

			_, err := h.handleManageAutomation(context.Background(), client, args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			// Verify the correct ID format was passed to client methods
			if tt.wantGetID != "" && client.firstGetID != tt.wantGetID {
				t.Errorf("GetAutomation called with ID %q, want %q", client.firstGetID, tt.wantGetID)
			}
			if tt.wantUpdateID != "" && client.lastUpdateID != tt.wantUpdateID {
				t.Errorf("UpdateAutomation called with ID %q, want %q", client.lastUpdateID, tt.wantUpdateID)
			}
			if tt.wantDeleteID != "" && client.lastDeleteID != tt.wantDeleteID {
				t.Errorf("DeleteAutomation called with ID %q, want %q", client.lastDeleteID, tt.wantDeleteID)
			}
			if tt.wantToggleID != "" && client.lastToggleID != tt.wantToggleID {
				t.Errorf("ToggleAutomation called with ID %q, want %q", client.lastToggleID, tt.wantToggleID)
			}
		})
	}

	// NEW: Test cases with mismatched config IDs (UI-created automations)
	// These expose the bug where Config.ID differs from entity_id suffix
	mismatchTests := []struct {
		name           string
		action         string
		inputID        string
		entityID       string
		configID       string
		wantGetID      string
		wantUpdateID   string
		wantDeleteID   string
		additionalArgs map[string]any
	}{
		{
			name:         "update - UI automation with numeric config ID",
			action:       "update",
			inputID:      "automation.office_light_motion",
			entityID:     "automation.office_light_motion",
			configID:     "1702630691980",
			wantGetID:    "office_light_motion",
			wantUpdateID: "1702630691980", // Should use Config.ID, not entity suffix
			additionalArgs: map[string]any{
				"alias": "Updated Office Light",
			},
		},
		{
			name:         "update - UI automation without prefix in input",
			action:       "update",
			inputID:      "office_light_motion",
			entityID:     "automation.office_light_motion",
			configID:     "1702630691980",
			wantGetID:    "office_light_motion",
			wantUpdateID: "1702630691980",
			additionalArgs: map[string]any{
				"alias": "Updated Office Light",
			},
		},
		{
			name:         "delete - UI automation with numeric config ID",
			action:       "delete",
			inputID:      "automation.office_light_motion",
			entityID:     "automation.office_light_motion",
			configID:     "1702630691980",
			wantGetID:    "office_light_motion",
			wantDeleteID: "1702630691980", // Should use Config.ID
		},
		{
			name:         "delete - UI automation without prefix",
			action:       "delete",
			inputID:      "office_light_motion",
			entityID:     "automation.office_light_motion",
			configID:     "1702630691980",
			wantGetID:    "office_light_motion",
			wantDeleteID: "1702630691980",
		},
		{
			name:         "update - direct config ID input",
			action:       "update",
			inputID:      "1702630691980",
			entityID:     "automation.office_light_motion",
			configID:     "1702630691980",
			wantGetID:    "office_light_motion",
			wantUpdateID: "1702630691980",
			additionalArgs: map[string]any{
				"alias": "Updated via Config ID",
			},
		},
		{
			name:         "update - YAML automation with matching IDs",
			action:       "update",
			inputID:      "automation.test_auto",
			entityID:     "automation.test_auto",
			configID:     "test_auto",
			wantGetID:    "test_auto",
			wantUpdateID: "test_auto", // Config.ID matches entity suffix
			additionalArgs: map[string]any{
				"alias": "Updated YAML Auto",
			},
		},
	}

	for _, tt := range mismatchTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Create automation with mismatched config ID
			config := &homeassistant.AutomationConfig{
				ID:    tt.configID,
				Alias: "Test Automation",
			}
			testAutomation := &homeassistant.Automation{
				EntityID:     tt.entityID,
				State:        "on",
				FriendlyName: "Test Automation",
				Config:       config,
			}

			// Set up mock to return automation for various ID lookups
			automationMap := map[string]*homeassistant.Automation{
				strings.TrimPrefix(tt.entityID, "automation."): testAutomation,
				tt.configID: testAutomation,
			}

			client := &mockAutomationClient{
				automations:   []homeassistant.Automation{{EntityID: tt.entityID, ConfigID: tt.configID}},
				automation:    testAutomation,
				automationMap: automationMap,
				// Vestigial: GetEntityRegistry is no longer consulted by the write guard (which now
				// reads GetConfigFileEntry, defaulting to "present" when unset).
				getEntityRegistryFn: storageManagedRegistry(tt.entityID),
			}

			h := &AutomationHandlers{}
			args := map[string]any{
				"action":        tt.action,
				"automation_id": tt.inputID,
			}
			for k, v := range tt.additionalArgs {
				args[k] = v
			}

			_, err := h.handleManageAutomation(context.Background(), client, args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			// Verify the correct config ID was used for REST operations
			if tt.wantGetID != "" && client.firstGetID != tt.wantGetID {
				t.Errorf("GetAutomation called with ID %q, want %q", client.firstGetID, tt.wantGetID)
			}
			if tt.wantUpdateID != "" && client.lastUpdateID != tt.wantUpdateID {
				t.Errorf("UpdateAutomation called with ID %q, want %q", client.lastUpdateID, tt.wantUpdateID)
			}
			if tt.wantDeleteID != "" && client.lastDeleteID != tt.wantDeleteID {
				t.Errorf("DeleteAutomation called with ID %q, want %q", client.lastDeleteID, tt.wantDeleteID)
			}
		})
	}
}

// TestSafeDeref tests the safeDeref helper function.
func TestSafeDeref(t *testing.T) {
	t.Parallel()

	t.Run("nil pointer returns empty string", func(t *testing.T) {
		t.Parallel()
		if got := safeDeref(nil); got != "" {
			t.Errorf("safeDeref(nil) = %q, want %q", got, "")
		}
	})

	t.Run("non-nil pointer returns value", func(t *testing.T) {
		t.Parallel()
		s := "hello"
		if got := safeDeref(&s); got != "hello" {
			t.Errorf("safeDeref(&s) = %q, want %q", got, "hello")
		}
	})
}

// TestFormatNaturalPaginationNote tests the formatNaturalPaginationNote helper.
func TestFormatNaturalPaginationNote(t *testing.T) {
	t.Parallel()

	cursor := "abc123"
	paginated := PaginatedResponse[homeassistant.Automation]{
		Items: make([]homeassistant.Automation, 2),
		Pagination: PaginationMetadata{
			Total:      10,
			NextCursor: &cursor,
		},
	}

	note := formatNaturalPaginationNote(paginated)
	if !strings.Contains(note, "2") {
		t.Errorf("note should contain item count, got %q", note)
	}
	if !strings.Contains(note, "10") {
		t.Errorf("note should contain total count, got %q", note)
	}
	if !strings.Contains(note, "abc123") {
		t.Errorf("note should contain cursor, got %q", note)
	}
}

// TestBuildPaginatedAutomationResponse tests buildPaginatedAutomationResponse.
func TestBuildPaginatedAutomationResponse(t *testing.T) {
	t.Parallel()

	t.Run("no pagination limit returns raw items", func(t *testing.T) {
		t.Parallel()
		items := json.RawMessage(`[{"id":"1"}]`)
		result := buildPaginatedAutomationResponse(PaginatedResponse[homeassistant.Automation]{
			Pagination: PaginationMetadata{Limit: 0},
		}, items)
		if string(result) != `[{"id":"1"}]` {
			t.Errorf("result = %s, want raw items", result)
		}
	})

	t.Run("with pagination wraps items", func(t *testing.T) {
		t.Parallel()
		items := json.RawMessage(`[{"id":"1"}]`)
		result := buildPaginatedAutomationResponse(PaginatedResponse[homeassistant.Automation]{
			Pagination: PaginationMetadata{Limit: 10, Total: 1},
		}, items)
		resultStr := string(result)
		if !strings.Contains(resultStr, "pagination") {
			t.Errorf("result should contain pagination, got %s", resultStr)
		}
	})
}

// TestApplyAutomationConfigUpdates_EmptyTrigger tests applyAutomationConfigUpdates with empty trigger array.
func TestApplyAutomationConfigUpdates_EmptyTrigger(t *testing.T) {
	t.Parallel()

	config := &homeassistant.AutomationConfig{
		Alias:    "Test",
		Triggers: []any{map[string]any{"trigger": "state", "entity_id": "light.test"}},
	}

	// Empty trigger array should use manual-only placeholder
	applyAutomationConfigUpdates(config, map[string]any{
		"trigger": []any{},
	})

	if len(config.Triggers) != 1 {
		t.Errorf("config.Triggers len = %d, want 1 (manual-only placeholder)", len(config.Triggers))
	}

	// Non-empty trigger replaces existing
	applyAutomationConfigUpdates(config, map[string]any{
		"trigger": []any{map[string]any{"trigger": "time", "at": "07:00"}},
	})
	if len(config.Triggers) != 1 {
		t.Errorf("config.Triggers len = %d, want 1", len(config.Triggers))
	}

	// Mode update
	applyAutomationConfigUpdates(config, map[string]any{
		"mode": "queued",
	})
	if config.Mode != "queued" {
		t.Errorf("config.Mode = %q, want 'queued'", config.Mode)
	}

	// Description update
	applyAutomationConfigUpdates(config, map[string]any{
		"description": "My automation",
	})
	if config.Description != "My automation" {
		t.Errorf("config.Description = %q, want 'My automation'", config.Description)
	}
}

// TestSearchInConfigSliceValue tests the searchInConfigSliceValue helper.
func TestSearchInConfigSliceValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		items    []any
		entityID string
		want     bool
	}{
		{
			name:     "empty slice returns false",
			items:    []any{},
			entityID: "light.test",
			want:     false,
		},
		{
			name:     "string match returns true",
			items:    []any{"light.test", "sensor.temp"},
			entityID: "light.test",
			want:     true,
		},
		{
			name:     "no match returns false",
			items:    []any{"sensor.temp", "switch.fan"},
			entityID: "light.test",
			want:     false,
		},
		{
			name: "nested map match",
			items: []any{
				map[string]any{"entity_id": "light.test"},
			},
			entityID: "light.test",
			want:     true,
		},
		{
			name: "nested slice match",
			items: []any{
				[]any{"light.test", "sensor.other"},
			},
			entityID: "light.test",
			want:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := searchInConfigSliceValue(tt.items, tt.entityID)
			if got != tt.want {
				t.Errorf("searchInConfigSliceValue() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestSearchInConfigMapEntry tests searchInConfigMapEntry with target key.
func TestSearchInConfigMapEntry(t *testing.T) {
	t.Parallel()

	t.Run("target key with entity_id", func(t *testing.T) {
		t.Parallel()
		// "target" key should search for entity_id inside the target map
		val := map[string]any{
			"entity_id": "light.test",
		}
		got := searchInConfigMapEntry("target", val, "light.test")
		if !got {
			t.Error("searchInConfigMapEntry(target) should return true for matching entity_id")
		}
	})

	t.Run("target key no match", func(t *testing.T) {
		t.Parallel()
		val := map[string]any{
			"entity_id": "light.other",
		}
		got := searchInConfigMapEntry("target", val, "light.test")
		if got {
			t.Error("searchInConfigMapEntry(target) should return false for non-matching entity_id")
		}
	})

	t.Run("other key recurses into value", func(t *testing.T) {
		t.Parallel()
		got := searchInConfigMapEntry("entity_id", "light.test", "light.test")
		if !got {
			t.Error("searchInConfigMapEntry(entity_id) should return true for matching value")
		}
	})
}

// TestManageAutomation_List_WithPagination covers formatJSONPaginatedAutomations and formatNaturalPaginationNote.
func TestManageAutomation_List_WithPagination(t *testing.T) {
	t.Parallel()

	testAutomations := []homeassistant.Automation{
		{EntityID: "automation.first", State: "on", FriendlyName: "First"},
		{EntityID: "automation.second", State: "on", FriendlyName: "Second"},
		{EntityID: "automation.third", State: "on", FriendlyName: "Third"},
	}

	t.Run("json format with limit", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{automations: testAutomations}
		h := &AutomationHandlers{}
		result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
			"action": "list",
			"format": "json",
			"limit":  float64(2),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %v", result.Content)
		}
		content := result.Content[0].Text
		// Should be wrapped in pagination response
		if !strings.Contains(content, "pagination") {
			t.Errorf("paginated JSON should contain 'pagination', got: %s", content[:min(200, len(content))])
		}
	})

	t.Run("natural format with limit shows pagination note", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{automations: testAutomations}
		h := &AutomationHandlers{}
		result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
			"action": "list",
			"format": "natural",
			"limit":  float64(1),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %v", result.Content)
		}
		content := result.Content[0].Text
		// HasMore=true, should include pagination note
		if !strings.Contains(content, "Showing") {
			t.Errorf("paginated natural should contain 'Showing', got: %s", content[:min(300, len(content))])
		}
	})

	t.Run("json format verbose with limit", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{
			automations: testAutomations,
			automationMap: map[string]*homeassistant.Automation{
				"first": {
					EntityID: "automation.first",
					State:    "on",
					Config:   &homeassistant.AutomationConfig{Alias: "First", ID: "uuid-first"},
				},
			},
		}
		h := &AutomationHandlers{}
		result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
			"action":  "list",
			"format":  "json",
			"limit":   float64(1),
			"verbose": true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %v", result.Content)
		}
		content := result.Content[0].Text
		if !strings.Contains(content, "pagination") {
			t.Errorf("verbose paginated JSON should contain 'pagination', got: %s", content[:min(300, len(content))])
		}
	})
}

// TestFindAutomationByID_Alias tests findAutomationByID by alias/friendly_name.
func TestFindAutomationByID_Alias(t *testing.T) {
	t.Parallel()

	testAutomations := []homeassistant.Automation{
		{EntityID: "automation.morning", State: "on", FriendlyName: "Morning Routine"},
	}

	// newClient returns a fresh mock per subtest — prevents concurrent writes
	// to firstGetID when parallel subtests share a single *mockAutomationClient.
	newClient := func() *mockAutomationClient {
		return &mockAutomationClient{
			automations: testAutomations,
			automationMap: map[string]*homeassistant.Automation{
				"morning": {
					EntityID:     "automation.morning",
					State:        "on",
					FriendlyName: "Morning Routine",
					Config:       &homeassistant.AutomationConfig{Alias: "Morning Routine", ID: "uuid-abc"},
				},
			},
		}
	}

	h := &AutomationHandlers{}

	t.Run("find by alias", func(t *testing.T) {
		t.Parallel()
		auto, err := h.findAutomationByID(context.Background(), newClient(), "morning routine")
		if err != nil {
			t.Fatalf("findAutomationByID() error = %v", err)
		}
		if auto == nil {
			t.Fatal("expected automation, got nil")
		}
	})

	t.Run("find by entity_id prefix", func(t *testing.T) {
		t.Parallel()
		c := &mockAutomationClient{
			automations: testAutomations,
			automationMap: map[string]*homeassistant.Automation{
				"morning": {EntityID: "automation.morning", State: "on"},
			},
		}
		auto, err := h.findAutomationByID(context.Background(), c, "automation.morning")
		if err != nil {
			t.Fatalf("findAutomationByID() error = %v", err)
		}
		if auto == nil {
			t.Fatal("expected automation, got nil")
		}
	})

	t.Run("not found returns error", func(t *testing.T) {
		t.Parallel()
		_, err := h.findAutomationByID(context.Background(), newClient(), "nonexistent")
		if err == nil {
			t.Fatal("expected error for not found")
		}
	})
}

// TestApplyAutomationConfigUpdates_AutomationAction tests the automation_action field.
func TestApplyAutomationConfigUpdates_AutomationAction(t *testing.T) {
	t.Parallel()

	config := &homeassistant.AutomationConfig{Alias: "Test"}

	// automation_action takes priority over action
	newAction := []any{map[string]any{"action": "light.turn_on"}}
	applyAutomationConfigUpdates(config, map[string]any{
		"automation_action": newAction,
	})

	if len(config.Actions) != 1 {
		t.Errorf("config.Actions len = %d, want 1", len(config.Actions))
	}

	// legacy "action" field also works
	legacyAction := []any{map[string]any{"action": "switch.turn_off"}}
	applyAutomationConfigUpdates(config, map[string]any{
		"action": legacyAction,
	})
	if len(config.Actions) != 1 {
		t.Errorf("config.Actions via action key len = %d, want 1", len(config.Actions))
	}
}

// TestBuildVerboseAutomationOutput tests buildVerboseAutomationOutput.
func TestBuildVerboseAutomationOutput(t *testing.T) {
	t.Parallel()

	automations := []homeassistant.Automation{
		{EntityID: "automation.test", State: "on", FriendlyName: "Test"},
	}

	// With pre-fetched configs
	configs := map[string]*homeassistant.AutomationConfig{
		"test": {Alias: "Test", ID: "uuid-test"},
	}

	result, err := buildVerboseAutomationOutput(context.Background(), &mockAutomationClient{}, automations, configs)
	if err != nil {
		t.Fatalf("buildVerboseAutomationOutput() error = %v", err)
	}
	if len(result) == 0 {
		t.Error("expected non-empty result")
	}
	if !strings.Contains(string(result), "automation.test") {
		t.Errorf("result should contain entity_id, got: %s", result)
	}
}

// TestFetchAutomationConfigs tests fetchAutomationConfigs.
func TestFetchAutomationConfigs(t *testing.T) {
	t.Parallel()

	t.Run("fetches configs for valid automations", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{
			automationMap: map[string]*homeassistant.Automation{
				"morning": {
					EntityID: "automation.morning",
					Config:   &homeassistant.AutomationConfig{Alias: "Morning Routine"},
				},
			},
		}

		automations := []homeassistant.Automation{
			{EntityID: "automation.morning", State: "on"},
		}

		configs := fetchAutomationConfigs(context.Background(), client, automations)
		if _, ok := configs["morning"]; !ok {
			t.Error("expected config for 'morning'")
		}
	})

	t.Run("skips automations without automation. prefix", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{}
		// entity without automation. prefix
		automations := []homeassistant.Automation{
			{EntityID: "scene.morning", State: "on"},
		}

		configs := fetchAutomationConfigs(context.Background(), client, automations)
		if len(configs) != 0 {
			t.Errorf("expected empty configs for non-automation entity, got %d", len(configs))
		}
	})
}

func TestEnrichAutomationError(t *testing.T) {
	tests := []struct {
		name           string
		msg            string
		err            error
		wantContain    string
		wantNotContain string
		wantExact      string
	}{
		{
			name:      "non-API error unchanged",
			msg:       "Error creating automation: connection refused",
			err:       errors.New("connection refused"),
			wantExact: "Error creating automation: connection refused",
		},
		{
			name:      "API error with non-400 status unchanged",
			msg:       "Error creating automation: server error",
			err:       &homeassistant.APIError{StatusCode: 500, Message: "internal server error"},
			wantExact: "Error creating automation: server error",
		},
		{
			// data['which'] now matches the specific rule (before the generic "extra keys" rule).
			name: "extra keys not allowed triggers hint",
			msg:  "error saving patched automation: Home Assistant API error (status 400): invalid automation config: {\"message\":\"Message malformed: extra keys not allowed @ data['which']\"}",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: extra keys not allowed @ data['which']\"}",
			},
			wantContain: "'which' is not a valid key for the sun condition",
		},
		{
			name: "required key not provided triggers hint",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"required key not provided @ data['trigger']\"}",
			},
			wantContain: "required field is missing",
		},
		{
			name: "expected a list triggers hint",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"expected a list for trigger\"}",
			},
			wantContain: "must be an array",
		},
		{
			name: "unable to find action triggers hint",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Unable to find action light.trun_on\"}",
			},
			wantContain: "domain.service",
		},
		{
			// Real-world HA error message: TemplateSyntaxError must match the specific
			// rule (before the generic "invalid template" rule), even though the body contains
			// both substrings.
			name: "template syntax error triggers specific split-expression hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: invalid template (TemplateSyntaxError: unexpected '}') for dictionary value @ data['conditions'][1]['value_template']\"}",
			},
			wantContain: "{% set %}",
		},
		{
			name: "invalid template triggers generic hint",
			msg:  "Error updating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"invalid template\"}",
			},
			wantContain:    "Jinja2",
			wantNotContain: "{% set %}",
		},
		{
			// Must win over the generic "extra keys not allowed" hint even if a message carries both.
			name: "not a valid option at options triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: not a valid option at 'options'\"}",
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "not a valid option at target triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: not a valid option at 'target'\"}",
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "options hint wins when the body also says extra keys not allowed",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: extra keys not allowed @ data['triggers'][0]; not a valid option at 'options'\"}",
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 options path triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'triggers[1].options'","errors":[{"message":"not a valid option","path":["triggers",1,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 target path wins over the secondary required key error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'triggers[1].target'","errors":[{"message":"not a valid option","path":["triggers",1,"target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}},{"message":"required key not provided","path":["triggers",1,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "required field is missing",
		},
		{
			name: "HA 2026.12 singular trigger key triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'trigger[0].options'","errors":[{"message":"not a valid option","path":["trigger",0,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 did-you-mean suffix keeps trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option, did you mean 'option'? at 'triggers[0].options'"}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 invalid target in an action gets the generic hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].target'","errors":[{"message":"not a valid option","path":["actions",0,"target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name: "HA 2026.12 options nested deeper in a trigger gets the generic hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'triggers[0].for.options'","errors":[{"message":"not a valid option","path":["triggers",0,"for","options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name: "HA 2026.12 which key triggers sun condition hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'conditions[0].which'","errors":[{"message":"not a valid option","path":["conditions",0,"which"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "'which' is not a valid key for the sun condition",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 secondary unknown key does not override the primary error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: required key not provided at 'triggers[0].entity_id'","errors":[{"message":"required key not provided","path":["triggers",0,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}},{"message":"not a valid option","path":["triggers",0,"foo"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "required field is missing",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 template primary error wins over a secondary required key error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: invalid template (TemplateSyntaxError: unexpected '}') at 'conditions[0].value_template'","errors":[{"message":"invalid template (TemplateSyntaxError: unexpected '}')","path":["conditions",0,"value_template"],"code":null},{"message":"required key not provided","path":["triggers",0,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "{% set %}",
			wantNotContain: "required field is missing",
		},
		{
			name: "HA 2026.12 expected a list primary error wins over a secondary required key error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: expected a list at 'actions'","errors":[{"message":"expected a list","path":["actions"],"code":null},{"message":"required key not provided","path":["triggers",0,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "must be an array",
			wantNotContain: "required field is missing",
		},
		{
			name: "truncated JSON body falls back to the whole text",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: required key not provided at 'triggers[0].entity_id'","errors":[{"mess`,
			},
			wantContain:    "required field is missing",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 options in wait_for_trigger triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].wait_for_trigger[0].options'","errors":[{"message":"not a valid option","path":["actions",0,"wait_for_trigger",0,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 target in a nested wait_for_trigger without index triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].then[1].wait_for_trigger.target'","errors":[{"message":"not a valid option","path":["actions",0,"then",1,"wait_for_trigger","target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 options nested deeper in wait_for_trigger gets the generic hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].wait_for_trigger[0].for.options'","errors":[{"message":"not a valid option","path":["actions",0,"wait_for_trigger",0,"for","options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name: "non-400 with the same text unchanged",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 500,
				Message:    "invalid automation config: {\"message\":\"Message malformed: not a valid option at 'options'\"}",
			},
			wantExact: "error saving patched automation: HA error",
		},
		{
			name: "unrecognized 400 error unchanged",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"some unknown error\"}",
			},
			wantExact: "Error creating automation: HA error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := enrichAutomationError(tt.msg, tt.err)

			if tt.wantExact != "" {
				if result != tt.wantExact {
					t.Errorf("expected exact %q, got %q", tt.wantExact, result)
				}
			}
			if tt.wantContain != "" {
				if !strings.Contains(result, tt.wantContain) {
					t.Errorf("expected result to contain %q, got %q", tt.wantContain, result)
				}
			}
			if tt.wantNotContain != "" {
				if strings.Contains(result, tt.wantNotContain) {
					t.Errorf("expected result to NOT contain %q, got %q", tt.wantNotContain, result)
				}
			}
		})
	}
}

func TestManageAutomation_Schema(t *testing.T) {
	h := &AutomationHandlers{}
	result, err := h.handleManageAutomation(context.Background(), nil, map[string]any{"action": "schema"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	text := result.Content[0].Text
	for _, want := range []string{"triggers", "conditions", "actions", "notes", "state", "numeric_state", "time", "sun", "template"} {
		if !strings.Contains(text, want) {
			t.Errorf("schema missing expected field/type %q", want)
		}
	}
	for _, want := range []string{"Legacy trigger types", "Purpose-specific triggers", "power.crossed_threshold", "NOT accept target or options"} {
		if !strings.Contains(text, want) {
			t.Errorf("schema missing trigger-shape guidance %q", want)
		}
	}
}

func TestManageAutomationTool_DescriptionDocumentsTriggerShapes(t *testing.T) {
	t.Parallel()

	h := &AutomationHandlers{}
	tool := h.manageAutomationTool()

	for _, want := range []string{"Trigger shape:", "power.crossed_threshold", "target/options"} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("tool description missing %q", want)
		}
	}
}

func TestManageAutomation_PatchDryRun(t *testing.T) {
	h := &AutomationHandlers{}

	automation := &homeassistant.Automation{
		EntityID: "automation.test",
		State:    "on",
		Config: &homeassistant.AutomationConfig{
			ID:    "test",
			Alias: "Test Automation",
			Mode:  "single",
			Triggers: []any{
				map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion"},
			},
			Actions: []any{
				map[string]any{"action": "light.turn_on"},
			},
		},
	}

	client := &mockAutomationClient{
		automations: []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}},
		automationMap: map[string]*homeassistant.Automation{
			"test": automation,
		},
	}

	result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
		"action":        "patch",
		"automation_id": "test",
		"dry_run":       true,
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	text := result.Content[0].Text
	if !strings.Contains(text, "NOT saved") {
		t.Errorf("dry-run result should indicate NOT saved, got: %s", text)
	}
	if !strings.Contains(text, "queued") {
		t.Errorf("dry-run result should show patched value 'queued', got: %s", text)
	}
	// Must NOT have called UpdateAutomation
	if client.updateCalled {
		t.Error("UpdateAutomation should NOT be called during dry-run")
	}
}

func TestManageAutomation_Create_MaxField(t *testing.T) {
	t.Parallel()

	client := &mockAutomationClient{}
	h := &AutomationHandlers{}
	args := map[string]any{
		"action":            "create",
		"alias":             "Parallel Test",
		"mode":              "parallel",
		"max":               float64(5),
		"trigger":           []any{map[string]any{"platform": "state"}},
		"automation_action": []any{map[string]any{"service": "light.turn_on"}},
	}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	result, err := h.handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if client.lastCreatedConfig == nil {
		t.Fatal("expected CreateAutomation to be called")
	}
	if client.lastCreatedConfig.Max != 5 {
		t.Errorf("Max = %d, want 5", client.lastCreatedConfig.Max)
	}
}

func TestManageAutomation_Update_MaxPreservation(t *testing.T) {
	t.Parallel()

	// Existing automation has Max:10; update changes only the alias.
	// The updated config sent to HA must still have Max:10.
	existing := &homeassistant.Automation{
		EntityID: "automation.test",
		State:    "on",
		Config: &homeassistant.AutomationConfig{
			ID:    "test",
			Alias: "Old Alias",
			Mode:  "parallel",
			Max:   10,
		},
	}
	client := &mockAutomationClient{automations: []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}, automation: existing, getEntityRegistryFn: storageManagedRegistry("automation.test")}
	h := &AutomationHandlers{}
	args := map[string]any{
		"action":        "update",
		"automation_id": "test",
		"alias":         "New Alias",
		// deliberately no "max" arg — regression test for silent data loss
	}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	result, err := h.handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if client.lastUpdatedConfig == nil {
		t.Fatal("expected UpdateAutomation to be called")
	}
	if client.lastUpdatedConfig.Max != 10 {
		t.Errorf("Max = %d, want 10 (field must be preserved when not in args)", client.lastUpdatedConfig.Max)
	}
}

func TestManageAutomation_Update_MaxSet(t *testing.T) {
	t.Parallel()

	existing := &homeassistant.Automation{
		EntityID: "automation.test",
		State:    "on",
		Config:   &homeassistant.AutomationConfig{ID: "test", Alias: "Test", Mode: "parallel", Max: 10},
	}
	client := &mockAutomationClient{automations: []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}, automation: existing, getEntityRegistryFn: storageManagedRegistry("automation.test")}
	h := &AutomationHandlers{}
	args := map[string]any{
		"action":        "update",
		"automation_id": "test",
		"max":           float64(3),
	}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	result, err := h.handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if client.lastUpdatedConfig == nil {
		t.Fatal("expected UpdateAutomation to be called")
	}
	if client.lastUpdatedConfig.Max != 3 {
		t.Errorf("Max = %d, want 3", client.lastUpdatedConfig.Max)
	}
}

// TestTriggersHaveForTimer verifies the helper that detects "for:" duration fields in triggers.
func TestTriggersHaveForTimer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		triggers []any
		want     bool
	}{
		{"empty slice", []any{}, false},
		{"nil slice", nil, false},
		{"no for field", []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.x"}}, false},
		{"string for non-empty", []any{map[string]any{"trigger": "state", "for": "00:15:00"}}, true},
		{"map for with minutes", []any{map[string]any{"trigger": "state", "for": map[string]any{"minutes": float64(15)}}}, true},
		{"empty-string for is ignored", []any{map[string]any{"trigger": "state", "for": ""}}, false},
		{"empty-map for is ignored", []any{map[string]any{"trigger": "state", "for": map[string]any{}}}, false},
		{"non-map trigger element is skipped", []any{"not a map"}, false},
		{"second trigger has for", []any{
			map[string]any{"trigger": "time", "at": "07:00"},
			map[string]any{"trigger": "state", "for": "00:05:00"},
		}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := triggersHaveForTimer(tt.triggers); got != tt.want {
				t.Errorf("triggersHaveForTimer() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestManageAutomation_PatchForTimerWarning verifies the for: reload warning is included
// when a patch is applied to an automation that uses for: trigger timers.
func TestManageAutomation_PatchForTimerWarning(t *testing.T) {
	t.Parallel()

	withForTrigger := &homeassistant.AutomationConfig{
		ID:    "motion_lights",
		Alias: "Motion Lights",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion", "to": "off", "for": "00:15:00"},
		},
		Actions: []any{map[string]any{"action": "light.turn_off"}},
	}

	withoutForTrigger := &homeassistant.AutomationConfig{
		ID:    "simple",
		Alias: "Simple",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"trigger": "state", "entity_id": "input_boolean.flag", "to": "on"},
		},
		Actions: []any{map[string]any{"action": "light.turn_on"}},
	}

	h := &AutomationHandlers{}

	tests := []handlerTestCase{
		{
			name: "patch with for: trigger includes reload warning",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "automation.motion_lights",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "restart"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *withForTrigger
					return &homeassistant.Automation{EntityID: "automation.motion_lights", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error { return nil }
				m.GetEntityRegistryFn = storageManagedRegistry("automation.motion_lights")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "timer"},
		},
		{
			name: "patch without for: trigger omits timer warning",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "automation.simple",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "restart"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.simple", ConfigID: "simple"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *withoutForTrigger
					return &homeassistant.Automation{EntityID: "automation.simple", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error { return nil }
				m.GetEntityRegistryFn = storageManagedRegistry("automation.simple")
			},
			wantError:       false,
			wantContains:    []string{"patched successfully"},
			wantNotContains: []string{"timer"},
		},
		{
			name: "patch removing the only for: trigger still warns (timer may have been active at save time)",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "automation.motion_lights",
				"operations": []any{
					map[string]any{"op": "remove", "path": "/triggers/0"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *withForTrigger
					return &homeassistant.Automation{EntityID: "automation.motion_lights", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error { return nil }
				m.GetEntityRegistryFn = storageManagedRegistry("automation.motion_lights")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "timer"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageAutomation)
}

// TestManageAutomation_PatchNoOp verifies that a patch producing no config change
// does not call UpdateAutomation, preventing a needless reload and for: timer reset.
func TestManageAutomation_PatchNoOp(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:    "motion_lights",
		Alias: "Motion Lights",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion", "to": "off", "for": "00:15:00"},
		},
		Actions: []any{map[string]any{"action": "light.turn_off"}},
	}

	updateCalled := false
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, nil
	}
	client.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
		cfg := *baseConfig
		return &homeassistant.Automation{EntityID: "automation.motion_lights", Config: &cfg}, nil
	}
	client.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
		updateCalled = true
		return nil
	}

	h := &AutomationHandlers{}
	args := map[string]any{
		"action":        "patch",
		"automation_id": "automation.motion_lights",
		// replace mode with the same value it already has — net-zero change
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "single"},
		},
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := h.handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if updateCalled {
		t.Error("UpdateAutomation must NOT be called for a no-op patch (would cause a needless reload and for: timer reset)")
	}
	if !strings.Contains(result.Content[0].Text, "no changes") {
		t.Errorf("expected 'no changes' in response, got: %s", result.Content[0].Text)
	}
}

// TestManageAutomation_UpdateForTimerWarning verifies that update warns about for: timer
// resets and skips writing when the resulting config is unchanged.
func TestManageAutomation_UpdateForTimerWarning(t *testing.T) {
	t.Parallel()

	makeAuto := func() *homeassistant.Automation {
		return &homeassistant.Automation{
			EntityID: "automation.motion_lights",
			State:    "on",
			Config: &homeassistant.AutomationConfig{
				ID:    "motion_lights",
				Alias: "Motion Lights",
				Mode:  "single",
				Triggers: []any{
					map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion", "to": "off", "for": "00:15:00"},
				},
				Actions: []any{map[string]any{"action": "light.turn_off"}},
			},
		}
	}

	t.Run("update with for: trigger warns about timer reset", func(t *testing.T) {
		t.Parallel()
		h := &AutomationHandlers{}
		client := &mockAutomationClient{
			automations:         []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}},
			automation:          makeAuto(),
			getEntityRegistryFn: storageManagedRegistry("automation.motion_lights"),
		}
		args := map[string]any{
			"action":        "update",
			"automation_id": "motion_lights",
			"alias":         "Motion Lights (updated)",
		}
		ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
		result, err := h.handleManageAutomation(ctx, client, args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "timer") {
			t.Errorf("expected for: timer warning in response, got: %s", result.Content[0].Text)
		}
	})

	t.Run("update no-op skips UpdateAutomation", func(t *testing.T) {
		t.Parallel()
		h := &AutomationHandlers{}
		// resubmit the exact same alias — no net change to the config
		client := &mockAutomationClient{automations: []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, automation: makeAuto()}
		args := map[string]any{
			"action":        "update",
			"automation_id": "motion_lights",
			"alias":         "Motion Lights", // same as existing
		}
		ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
		result, err := h.handleManageAutomation(ctx, client, args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
		if client.updateCalled {
			t.Error("UpdateAutomation must NOT be called for a no-op update (would cause a needless reload and for: timer reset)")
		}
		if !strings.Contains(result.Content[0].Text, "no changes") {
			t.Errorf("expected 'no changes' in response, got: %s", result.Content[0].Text)
		}
	})
}

// TestManageAutomation_YAMLDefinedGuard verifies that update/patch refuse to write an automation
// whose id is not present in automations.yaml instead of silently creating a duplicate orphan
// entity, and that a failed stored-entry read refuses the write (fail closed: the read decides
// whether the entry uses a blueprint).
func TestManageAutomation_YAMLDefinedGuard(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:       "morning_routine",
		Alias:    "Morning Routine",
		Mode:     "single",
		Triggers: []any{map[string]any{"trigger": "time", "at": "07:00"}},
		Actions:  []any{map[string]any{"action": "light.turn_on"}},
	}
	updateArgs := map[string]any{
		"action":        "update",
		"automation_id": "morning_routine",
		"alias":         "Updated Morning Routine",
	}
	patchArgs := map[string]any{
		"action":        "patch",
		"automation_id": "morning_routine",
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
		},
	}

	// fastAutomationCtx: the mocks keep serving the old config, so the post-save poll runs to its
	// bound; a short Smart Wait keeps that bound short.
	h := &AutomationHandlers{}

	t.Run("update refuses when the id is absent from automations.yaml", func(t *testing.T) {
		t.Parallel()
		updateCalled := false
		client := &UniversalMockClient{}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
		}
		client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
			cfg := *baseConfig
			return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
		}
		client.UpdateAutomationFn = func(context.Context, string, homeassistant.AutomationConfig) error {
			updateCalled = true
			return nil
		}
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		}

		result, err := h.handleManageAutomation(fastAutomationCtx(), client, updateArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError {
			t.Fatalf("expected refusal, got success: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "automations.yaml") {
			t.Errorf("expected refusal to name automations.yaml, got: %s", result.Content[0].Text)
		}
		if updateCalled {
			t.Error("UpdateAutomation must NOT be called when the id is confirmed absent from the file")
		}
	})

	t.Run("patch refuses when the id is absent from automations.yaml", func(t *testing.T) {
		t.Parallel()
		updateCalled := false
		client := &UniversalMockClient{}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
		}
		client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
			cfg := *baseConfig
			return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
		}
		client.UpdateAutomationFn = func(context.Context, string, homeassistant.AutomationConfig) error {
			updateCalled = true
			return nil
		}
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		}

		result, err := h.handleManageAutomation(fastAutomationCtx(), client, patchArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError {
			t.Fatalf("expected refusal, got success: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "automations.yaml") {
			t.Errorf("expected refusal to name automations.yaml, got: %s", result.Content[0].Text)
		}
		if updateCalled {
			t.Error("UpdateAutomation must NOT be called when the id is confirmed absent from the file")
		}
	})

	t.Run("update refuses when the stored-entry read fails (fail closed)", func(t *testing.T) {
		t.Parallel()
		updateCalled := false
		client := &UniversalMockClient{}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
		}
		client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
			cfg := *baseConfig
			return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
		}
		client.UpdateAutomationFn = func(context.Context, string, homeassistant.AutomationConfig) error {
			updateCalled = true
			return nil
		}
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, errors.New("probe unavailable")
		}

		result, err := h.handleManageAutomation(fastAutomationCtx(), client, updateArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError {
			t.Fatalf("expected a refusal (a failed stored-entry read must block the write), got: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "probe unavailable") {
			t.Errorf("expected the refusal to name the read error, got: %s", result.Content[0].Text)
		}
		if updateCalled {
			t.Error("UpdateAutomation must NOT be called when the stored-entry read fails")
		}
	})

	t.Run("update proceeds when the id is present in automations.yaml", func(t *testing.T) {
		t.Parallel()
		var probedConfigID string
		client := &UniversalMockClient{}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
		}
		client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
			cfg := *baseConfig
			return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
		}
		client.UpdateAutomationFn = func(context.Context, string, homeassistant.AutomationConfig) error { return nil }
		client.GetConfigFileEntryFn = func(_ context.Context, _, configID string) (json.RawMessage, bool, error) {
			probedConfigID = configID
			return json.RawMessage("{}"), true, nil
		}

		result, err := h.handleManageAutomation(fastAutomationCtx(), client, updateArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
		if probedConfigID != "morning_routine" {
			t.Errorf("expected the probe to receive the same config id UpdateAutomation is called with, got %q", probedConfigID)
		}
	})

	t.Run("update probes the resolved Config.ID, not the input-derived config id, when they differ (UI-created automation)", func(t *testing.T) {
		t.Parallel()
		// Mirrors the mismatchTests scenario above: a UI-created automation whose stored
		// Config.ID (a numeric HA-generated id) differs from the slug derived from the
		// caller's input. If the guard-ordering fix (resolve actualConfigID before calling
		// configWriteGuardError) were reverted, the probe would instead receive the
		// input-derived "office_light_motion" here - this test only passes when it doesn't.
		const inputDerivedConfigID = "office_light_motion"
		const resolvedConfigID = "1702630691980"

		var probedConfigID string
		var updateCalledWith string
		client := &UniversalMockClient{}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.office_light_motion", ConfigID: resolvedConfigID}}, nil
		}
		client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
			cfg := *baseConfig
			cfg.ID = resolvedConfigID
			return &homeassistant.Automation{EntityID: "automation.office_light_motion", Config: &cfg}, nil
		}
		client.UpdateAutomationFn = func(_ context.Context, configID string, _ homeassistant.AutomationConfig) error {
			updateCalledWith = configID
			return nil
		}
		client.GetConfigFileEntryFn = func(_ context.Context, _, configID string) (json.RawMessage, bool, error) {
			probedConfigID = configID
			return json.RawMessage("{}"), true, nil
		}

		mismatchArgs := map[string]any{
			"action":        "update",
			"automation_id": inputDerivedConfigID,
			"alias":         "Updated Office Light",
		}
		result, err := h.handleManageAutomation(fastAutomationCtx(), client, mismatchArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
		if probedConfigID != resolvedConfigID {
			t.Errorf("expected the probe to receive the resolved Config.ID %q, got %q", resolvedConfigID, probedConfigID)
		}
		if updateCalledWith != resolvedConfigID {
			t.Errorf("expected UpdateAutomation to be called with the resolved Config.ID %q, got %q", resolvedConfigID, updateCalledWith)
		}
	})
}

// plainAutomationJSON and forAutomationJSON are automations as Home Assistant's
// automation/config command returns them (singular list keys, HA's key order);
// forAutomationJSON has a state trigger with a for: duration.
const (
	plainAutomationJSON = `{"id":"test_automation","alias":"Test Automation","mode":"single","trigger":[{"platform":"time","at":"07:00"}],"action":[{"service":"light.turn_on"}]}`
	forAutomationJSON   = `{"id":"test_automation","alias":"Test Automation","mode":"single","trigger":[{"platform":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],"action":[{"service":"light.turn_on"}]}`
)

// postSaveAutomationClient mocks the storage automation automation.test_automation. Its running
// config (GetAutomation) decodes baseJSON on every read until UpdateAutomation is called; when
// goesLive is set it then returns the written config, re-decoded as Home Assistant would serve it.
// state is the entity state GetState reports. Any service call fails the test: a save must not
// issue a reload.
func postSaveAutomationClient(t *testing.T, baseJSON string, goesLive bool, state string) *UniversalMockClient {
	t.Helper()
	var live []byte
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.test_automation", ConfigID: "test_automation"}}, nil
	}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		raw := []byte(baseJSON)
		if live != nil {
			raw = live
		}
		var cfg homeassistant.AutomationConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, err
		}
		return &homeassistant.Automation{EntityID: "automation.test_automation", Config: &cfg}, nil
	}
	client.UpdateAutomationFn = func(_ context.Context, _ string, cfg homeassistant.AutomationConfig) error {
		if goesLive {
			b, err := json.Marshal(cfg)
			if err != nil {
				t.Errorf("marshaling written config: %v", err)
			}
			live = b
		}
		return nil
	}
	client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
		t.Errorf("a save must not call any service, got %s.%s", domain, service)
		return nil, nil
	}
	client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{EntityID: entityID, State: state}, nil
	}
	client.GetEntityRegistryFn = storageManagedRegistry("automation.test_automation")
	return client
}

// fastAutomationCtx is a context with a short Smart Wait and no deadline.
func fastAutomationCtx() context.Context {
	return mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
}

var (
	updateAliasArgs = map[string]any{"action": "update", "automation_id": "test_automation", "alias": "Updated"}
	patchModeArgs   = map[string]any{
		"action":        "patch",
		"automation_id": "test_automation",
		"operations":    []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
	}
)

// runAutomationSave runs args against client and fails the test on a handler error or error result.
func runAutomationSave(t *testing.T, client homeassistant.Client, args map[string]any) string {
	t.Helper()
	h := &AutomationHandlers{}
	result, err := h.handleManageAutomation(fastAutomationCtx(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result.Content[0].Text
}

// assertSaveNote checks the warnings a successful save appended to text.
func assertSaveNote(t *testing.T, text string, wantFor, wantPending bool) {
	t.Helper()
	if got := strings.Contains(text, automationForTimerReloadWarning); got != wantFor {
		t.Errorf("for: timer warning present = %v, want %v: %s", got, wantFor, text)
	}
	if got := strings.Contains(text, automationReloadPendingWarning); got != wantPending {
		t.Errorf("pending warning present = %v, want %v: %s", got, wantPending, text)
	}
	if strings.Contains(text, automationLoadFailedWarning) {
		t.Errorf("unexpected load-failed warning: %s", text)
	}
	if !wantFor && !wantPending && strings.Contains(text, "warning") {
		t.Errorf("expected no warning, got: %s", text)
	}
}

// TestManageAutomation_Update_SendsNoReload verifies that update issues no reload: Home Assistant
// reloads the automation after the write on its own, and the handler only polls automation/config.
func TestManageAutomation_Update_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), updateAliasArgs)
		assertSaveNote(t, text, false, false)
	})

	t.Run("for: triggers keep only the for: warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, true, "on"), updateAliasArgs)
		assertSaveNote(t, text, true, false)
	})

	t.Run("no-op update calls no service", func(t *testing.T) {
		t.Parallel()
		noOp := map[string]any{"action": "update", "automation_id": "test_automation", "alias": "Test Automation"}
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageAutomation_Patch_SendsNoReload is the patch counterpart of
// TestManageAutomation_Update_SendsNoReload.
func TestManageAutomation_Patch_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), patchModeArgs)
		assertSaveNote(t, text, false, false)
	})

	t.Run("for: triggers keep only the for: warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, true, "on"), patchModeArgs)
		assertSaveNote(t, text, true, false)
	})

	t.Run("no-op patch calls no service", func(t *testing.T) {
		t.Parallel()
		noOp := map[string]any{
			"action":        "patch",
			"automation_id": "test_automation",
			"operations":    []any{map[string]any{"op": "replace", "path": "/mode", "value": "single"}},
		}
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageAutomation_Update_ConfigNotLive_PendingWarning verifies the pending warning when the
// running config still is the old one at the end of the poll. The mock decodes the same Home
// Assistant JSON on every read, so this also pins that an unchanged config never reads as live.
func TestManageAutomation_Update_ConfigNotLive_PendingWarning(t *testing.T) {
	t.Parallel()

	t.Run("without for: triggers", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, false, "on"), updateAliasArgs)
		assertSaveNote(t, text, false, true)
	})

	t.Run("with for: triggers", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, false, "on"), updateAliasArgs)
		assertSaveNote(t, text, true, true)
	})
}

// TestManageAutomation_Patch_ConfigNotLive_PendingWarning is the patch counterpart of
// TestManageAutomation_Update_ConfigNotLive_PendingWarning.
func TestManageAutomation_Patch_ConfigNotLive_PendingWarning(t *testing.T) {
	t.Parallel()

	text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, false, "on"), patchModeArgs)
	assertSaveNote(t, text, true, true)
}

// TestManageAutomation_Update_UnavailableAfterSave_Warns verifies that a saved config Home
// Assistant could not load (entity unavailable) is a success with the load-failed warning.
func TestManageAutomation_Update_UnavailableAfterSave_Warns(t *testing.T) {
	t.Parallel()

	for name, args := range map[string]map[string]any{"update": updateAliasArgs, "patch": patchModeArgs} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, true, "unavailable"), args)
			if !strings.Contains(text, automationLoadFailedWarning) {
				t.Errorf("expected load-failed warning, got: %s", text)
			}
			if strings.Contains(text, automationReloadPendingWarning) {
				t.Errorf("a config that went live is not pending: %s", text)
			}
		})
	}
}

// TestManageAutomation_Create_SendsNoReload verifies that create issues no reload and only waits
// for the entity Home Assistant creates on its own after the write (listed with the written id).
func TestManageAutomation_Create_SendsNoReload(t *testing.T) {
	t.Parallel()

	createArgs := map[string]any{
		"action":            "create",
		"alias":             "Morning Routine",
		"trigger":           []any{map[string]any{"trigger": "time", "at": "07:00"}},
		"automation_action": []any{map[string]any{"action": "light.turn_on"}},
	}
	newClient := func(t *testing.T, appears bool) *UniversalMockClient {
		t.Helper()
		client := &UniversalMockClient{}
		client.CreateAutomationFn = func(context.Context, homeassistant.AutomationConfig) error { return nil }
		client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
			t.Errorf("create must not call any service, got %s.%s", domain, service)
			return nil, nil
		}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			if !appears {
				return []homeassistant.Automation{}, nil
			}
			return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
		}
		return client
	}

	t.Run("entity appears without a warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, newClient(t, true), createArgs)
		if strings.Contains(text, "warning") {
			t.Errorf("expected no warning, got: %s", text)
		}
	})

	t.Run("entity not yet visible warns that Home Assistant has not loaded it", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, newClient(t, false), createArgs)
		if !strings.Contains(text, "Home Assistant has not loaded it yet") {
			t.Errorf("expected not-loaded warning, got: %s", text)
		}
		if strings.Contains(text, "reload") {
			t.Errorf("the warning must not mention a reload ha-mcp no longer issues: %s", text)
		}
	})
}

// =============================================================================
// Issue #311: patch preserves key order
// =============================================================================

// issue311AutomationJSON is an automation as HA returns it. Both variables
// blocks are deliberately NOT in alphabetical order: "desired" references
// "heizzeit", and the action-level "alpha" references "zeta". HA renders
// variables sequentially, so sorting them breaks the automation at runtime.
const issue311AutomationJSON = `{
	"id": "heating",
	"alias": "Heating",
	"description": "old",
	"mode": "single",
	"variables": {"heizzeit": "{{ 5 }}", "desired": "{{ heizzeit * 2 }}"},
	"triggers": [
		{"trigger": "state", "entity_id": "sensor.a", "for": {"seconds": 1}},
		{"trigger": "state", "entity_id": "sensor.b", "for": {"seconds": 1}}
	],
	"actions": [
		{"variables": {"zeta": "1", "alpha": "{{ zeta }}"}},
		{"action": "light.turn_on"}
	]
}`

// orderedAutomationPatch runs a manage_automation patch against a mock whose
// GetAutomation decodes cfgJSON (so the config carries a real KeyOrder) and
// returns the result plus every config written, as json.Marshal(cfg) text.
// rawArgs are the tool-call arguments; withOrder controls whether their key
// order reaches the handler (as the MCP server provides it) or not (an
// internal caller passing a Go map).
func orderedAutomationPatch(t *testing.T, cfgJSON, rawArgs string, withOrder bool) (*mcp.ToolsCallResult, []string) {
	t.Helper()
	var writes []string
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.heating", ConfigID: "heating", FriendlyName: "Heating"}}, nil
	}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		var cfg homeassistant.AutomationConfig
		if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
			return nil, err
		}
		return &homeassistant.Automation{EntityID: "automation.heating", Config: &cfg}, nil
	}
	client.UpdateAutomationFn = func(_ context.Context, _ string, cfg homeassistant.AutomationConfig) error {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Errorf("marshaling written config: %v", err)
		}
		writes = append(writes, string(b))
		return nil
	}
	client.GetEntityRegistryFn = storageManagedRegistry("automation.heating")

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	orderedCtx, args := ctxWithRawArgs(t, ctx, rawArgs)
	if withOrder {
		ctx = orderedCtx
	}
	result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result, writes
}

// singleWrite asserts exactly one config write happened and returns it.
func singleWrite(t *testing.T, writes []string) string {
	t.Helper()
	if len(writes) != 1 {
		t.Fatalf("expected exactly one config write, got %d: %v", len(writes), writes)
	}
	return writes[0]
}

// TestAutomationPatch_Issue311_KeepsVariablesOrder pins Review Focus trap 1:
// patching an unrelated field must write the whole config in HA's order. The
// struct round-trip in mapToStruct captures a sorted order, so the handler
// must reassign KeyOrder afterwards.
func TestAutomationPatch_Issue311_KeepsVariablesOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","operations":[{"op":"replace","path":"/description","value":"new"}]}`
	for _, withOrder := range []bool{true, false} {
		_, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, withOrder)
		got := singleWrite(t, writes)
		want := compactJSON(t, strings.Replace(issue311AutomationJSON, `"old"`, `"new"`, 1))
		if got != want {
			t.Errorf("withOrder=%v: written config lost HA's key order\n got: %s\nwant: %s", withOrder, got, want)
		}
	}
}

// TestAutomationPatch_CallerOrderOnAddVariables: a value supplied by the caller
// is written in the order the caller sent it.
func TestAutomationPatch_CallerOrderOnAddVariables(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","operations":[` +
		`{"op":"add","path":"/variables","value":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}}]}`
	_, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, true)
	got := singleWrite(t, writes)
	if want := `"variables":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}`; !strings.Contains(got, want) {
		t.Errorf("caller order of added variables lost\n got: %s\nwant substring: %s", got, want)
	}
	// The rest of the document keeps HA's order.
	if want := `{"variables":{"zeta":"1","alpha":"{{ zeta }}"}}`; !strings.Contains(got, want) {
		t.Errorf("action-level variables reordered\n got: %s\nwant substring: %s", got, want)
	}
}

// TestAutomationPatch_SemanticReplaceSharesCallerOrder: one semantic op that
// matches two triggers writes the caller's value order into both.
func TestAutomationPatch_SemanticReplaceSharesCallerOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","operations":[` +
		`{"op":"replace","match":{"trigger":"state"},"section":"triggers","field":"for","value":{"minutes":5,"hours":1}}]}`
	_, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, true)
	got := singleWrite(t, writes)
	if n := strings.Count(got, `"for":{"minutes":5,"hours":1}`); n != 2 {
		t.Errorf("expected both matched triggers in caller order, found %d\n got: %s", n, got)
	}
}

// TestAutomationPatch_ReorderOnlyReplaceWrites pins Review Focus trap 2: a
// replace that changes only key order (the repair for a config already broken
// by #311) must reach HA, so the no-op check compares ordered bytes.
func TestAutomationPatch_ReorderOnlyReplaceWrites(t *testing.T) {
	t.Parallel()

	broken := strings.Replace(issue311AutomationJSON,
		`{"heizzeit": "{{ 5 }}", "desired": "{{ heizzeit * 2 }}"}`,
		`{"desired": "{{ heizzeit * 2 }}", "heizzeit": "{{ 5 }}"}`, 1)
	raw := `{"action":"patch","automation_id":"heating","operations":[` +
		`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`
	result, writes := orderedAutomationPatch(t, broken, raw, true)
	got := singleWrite(t, writes)
	if want := `"variables":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}`; !strings.Contains(got, want) {
		t.Errorf("reorder-only replace did not write the caller's order\n got: %s\nwant substring: %s", got, want)
	}
	if !strings.Contains(result.Content[0].Text, "patched successfully") {
		t.Errorf("expected success message, got: %s", result.Content[0].Text)
	}
}

// TestAutomationPatch_IdenticalPatchSkipsWrite: content and order unchanged ->
// still no write (no reload, no for: timer reset).
func TestAutomationPatch_IdenticalPatchSkipsWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		withOrder bool
	}{
		{
			name: "replace variables with same content and same caller order",
			raw: `{"action":"patch","automation_id":"heating","operations":[` +
				`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`,
			withOrder: true,
		},
		{
			name:      "replace scalar with same value, no argument order",
			raw:       `{"action":"patch","automation_id":"heating","operations":[{"op":"replace","path":"/description","value":"old"}]}`,
			withOrder: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, writes := orderedAutomationPatch(t, issue311AutomationJSON, tt.raw, tt.withOrder)
			if len(writes) != 0 {
				t.Errorf("identical patch must not write, got %d writes: %v", len(writes), writes)
			}
			if !strings.Contains(result.Content[0].Text, "no changes") {
				t.Errorf("expected 'no changes', got: %s", result.Content[0].Text)
			}
		})
	}
}

// TestAutomationPatch_DryRunOutputUnchangedByOrder: dry-run renders the same
// compact diff with or without argument order, and never writes.
func TestAutomationPatch_DryRunOutputUnchangedByOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","dry_run":true,"operations":[` +
		`{"op":"replace","path":"/variables","value":{"zz":"1","aa":"2"}}]}`
	want := "Dry-run result for automation 'heating' (1 operations, NOT saved):\n" +
		"1. replace /variables\n" +
		"   before: {\"desired\":\"{{ heizzeit * 2 }}\",\"heizzeit\":\"{{ 5 }}\"}\n" +
		"   after:  {\"aa\":\"2\",\"zz\":\"1\"}\n"
	for _, withOrder := range []bool{true, false} {
		result, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, withOrder)
		if len(writes) != 0 {
			t.Errorf("withOrder=%v: dry-run must not write, got %v", withOrder, writes)
		}
		if got := result.Content[0].Text; got != want {
			t.Errorf("withOrder=%v: dry-run output changed\n got: %q\nwant: %q", withOrder, got, want)
		}
	}
}

func TestAutomationList_RejectsNonStringFilters(t *testing.T) {
	t.Parallel()

	mustNotList := func(t *testing.T, c *UniversalMockClient) {
		t.Helper()
		c.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			t.Errorf("HA must not be called for an invalid filter")
			return nil, nil
		}
	}

	runFilterTypeCases(t, NewAutomationHandlers().handleManageAutomation, []filterTypeCase{
		{
			name:      "numeric entity_id",
			args:      map[string]any{"action": "list", "entity_id": float64(1700000000001)},
			want:      "entity_id must be a string, got float64",
			setupMock: mustNotList,
		},
		{
			name:      "numeric alias",
			args:      map[string]any{"action": "list", "alias": float64(2024)},
			want:      "alias must be a string, got float64",
			setupMock: mustNotList,
		},
		{
			name:      "bool state",
			args:      map[string]any{"action": "list", "state": true},
			want:      "state must be a string, got bool",
			setupMock: mustNotList,
		},
		{
			name: "first wrong filter in read order wins",
			args: map[string]any{"action": "list", "alias": float64(1), "entity_id": float64(2)},
			want: "alias must be a string",
		},
		{
			name: "empty array entity_id means no filter",
			args: map[string]any{"action": "list", "entity_id": []any{}},
		},
		{
			name: "empty alias means no filter",
			args: map[string]any{"action": "list", "alias": ""},
		},
		{
			// alias is also the create payload's name; only the list path changes.
			name: "numeric alias on create keeps its required error",
			args: map[string]any{"action": "create", "alias": float64(2024)},
			want: "alias is required for create action",
		},
	})
}

// losslessOrderAutomationJSON is an automation as Home Assistant's automation/config returns it,
// with a for: trigger and its variables in an order that breaks rendering ("desired" before the
// "heizzeit" it references). It uses only keys ha-mcp's encoding writes back unchanged (plural
// list keys, no empty values), so a reorder-only save posts a body equal to it as a dict.
const losslessOrderAutomationJSON = `{"id":"test_automation","alias":"Test Automation","mode":"single",` +
	`"variables":{"desired":"{{ heizzeit * 2 }}","heizzeit":"{{ 5 }}"},` +
	`"triggers":[{"trigger":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],` +
	`"actions":[{"action":"light.turn_on"}]}`

// brokenOrderAutomationJSON is losslessOrderAutomationJSON as an automation stored before the
// plural list keys: ha-mcp's encoding renames "trigger"/"action" to "triggers"/"actions", so any
// save of it differs from the running raw config as a dict and Home Assistant reloads it.
const brokenOrderAutomationJSON = `{"id":"test_automation","alias":"Test Automation","mode":"single",` +
	`"variables":{"desired":"{{ heizzeit * 2 }}","heizzeit":"{{ 5 }}"},` +
	`"trigger":[{"platform":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],` +
	`"action":[{"service":"light.turn_on"}]}`

// TestManageAutomation_OrderOnlySave_NeedsRestart verifies that a write whose body equals the
// running raw config as a dict skips the post-save poll and says a restart is needed: Home
// Assistant compares the saved config with the running one as dicts (key order ignored), so
// neither its post-save reload nor automation.reload replaces the running automation. Without the
// skip the poll would wait for the whole call budget and then report a reload that never comes.
// No reload happens, so there is no for: timer warning.
func TestManageAutomation_OrderOnlySave_NeedsRestart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "patch reorders variables",
			raw: `{"action":"patch","automation_id":"test_automation","operations":[` +
				`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`,
		},
		{
			name: "patch moves a top-level key",
			raw: `{"action":"patch","automation_id":"test_automation","operations":[` +
				`{"op":"remove","path":"/mode"},{"op":"add","path":"/mode","value":"single"}]}`,
		},
		{
			name: "update reorders variables",
			raw: `{"action":"update","automation_id":"test_automation",` +
				`"variables":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveAutomationClient(t, losslessOrderAutomationJSON, false, "on")
			written, readsAfterWrite := false, 0
			getAutomation, updateAutomation := client.GetAutomationFn, client.UpdateAutomationFn
			client.GetAutomationFn = func(ctx context.Context, id string) (*homeassistant.Automation, error) {
				if written {
					readsAfterWrite++
				}
				return getAutomation(ctx, id)
			}
			client.UpdateAutomationFn = func(ctx context.Context, id string, cfg homeassistant.AutomationConfig) error {
				written = true
				return updateAutomation(ctx, id, cfg)
			}

			// A deadline makes the post-save poll use the call budget (here 8 s), as in production.
			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			start := time.Now()
			result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written {
				t.Fatalf("a reorder-only change must still be written: %s", text)
			}
			if !strings.Contains(text, automationOrderOnlyWarning) {
				t.Errorf("expected the order-only warning, got: %s", text)
			}
			for _, unwanted := range []string{automationReloadPendingWarning, automationForTimerReloadWarning, automationLoadFailedWarning} {
				if strings.Contains(text, unwanted) {
					t.Errorf("unexpected warning %q in: %s", unwanted, text)
				}
			}
			if readsAfterWrite != 0 {
				t.Errorf("post-save poll ran (%d automation/config reads after the write), want none", readsAfterWrite)
			}
			if elapsed > 2*time.Second {
				t.Errorf("call took %v; a reorder-only save must not wait for a reload that never comes", elapsed)
			}
		})
	}
}

// lossyOrderAutomationJSON is a UI-created automation as automation/config returns it, with keys
// ha-mcp's encoding drops (description "", conditions []): a reorder-only save posts a body that
// differs from it as a dict, so Home Assistant reloads the automation.
const lossyOrderAutomationJSON = `{"id":"test_automation","alias":"Test Automation","description":"",` +
	`"triggers":[{"trigger":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],` +
	`"conditions":[],"actions":[{"action":"light.turn_on"}],"mode":"single",` +
	`"variables":{"desired":"{{ heizzeit * 2 }}","heizzeit":"{{ 5 }}"}}`

// TestManageAutomation_LossyReorderSave_PollsReload verifies that a reorder-only change is not
// reported as order-only when the posted body differs from the running raw config as a dict
// (singular list keys renamed, empty description/conditions dropped): Home Assistant reloads the
// automation then, so the handler must poll and keep the for: timer warning. The same holds when
// the raw config is unknown (a config built in code).
func TestManageAutomation_LossyReorderSave_PollsReload(t *testing.T) {
	t.Parallel()

	const (
		updateRaw = `{"action":"update","automation_id":"test_automation",` +
			`"variables":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}`
		patchRaw = `{"action":"patch","automation_id":"test_automation","operations":[` +
			`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`
	)
	builtInCode := &homeassistant.AutomationConfig{
		ID:        "test_automation",
		Alias:     "Test Automation",
		Mode:      "single",
		Triggers:  []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.door", "to": "on", "for": "00:05:00"}},
		Actions:   []any{map[string]any{"action": "light.turn_on"}},
		Variables: map[string]any{"desired": "{{ heizzeit * 2 }}", "heizzeit": "{{ 5 }}"},
	}
	tests := []struct {
		name    string
		fixture string
		code    *homeassistant.AutomationConfig // running config built in code (no raw JSON) when set
		raw     string
	}{
		{"update, singular list keys", brokenOrderAutomationJSON, nil, updateRaw},
		{"patch, singular list keys", brokenOrderAutomationJSON, nil, patchRaw},
		{"update, empty description and conditions", lossyOrderAutomationJSON, nil, updateRaw},
		{"patch, empty description and conditions", lossyOrderAutomationJSON, nil, patchRaw},
		{"update, raw config unknown", losslessOrderAutomationJSON, builtInCode, updateRaw},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveAutomationClient(t, tt.fixture, true, "on")
			written, readsAfterWrite := false, 0
			getAutomation, updateAutomation := client.GetAutomationFn, client.UpdateAutomationFn
			client.GetAutomationFn = func(ctx context.Context, id string) (*homeassistant.Automation, error) {
				if written {
					readsAfterWrite++
				} else if tt.code != nil {
					cfg := *tt.code
					return &homeassistant.Automation{EntityID: "automation.test_automation", Config: &cfg}, nil
				}
				return getAutomation(ctx, id)
			}
			client.UpdateAutomationFn = func(ctx context.Context, id string, cfg homeassistant.AutomationConfig) error {
				written = true
				return updateAutomation(ctx, id, cfg)
			}

			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written {
				t.Fatalf("the change must be written: %s", text)
			}
			if strings.Contains(text, automationOrderOnlyWarning) {
				t.Errorf("Home Assistant reloads this save; it must not be reported as order-only: %s", text)
			}
			if !strings.Contains(text, automationForTimerReloadWarning) {
				t.Errorf("expected the for: timer warning (the reload resets the timer), got: %s", text)
			}
			if strings.Contains(text, automationReloadPendingWarning) {
				t.Errorf("the new config went live; it is not pending: %s", text)
			}
			if readsAfterWrite == 0 {
				t.Errorf("post-save poll did not run")
			}
		})
	}
}

// TestManageAutomation_Create_FindsEntityByConfigID verifies that create finds the new entity by
// the config id it wrote, not by the alias-derived guess: Home Assistant's slugify turns ':' into
// '_' (automation.wake_up_06_30) while generateAutomationID drops it (wake_up_0630), so a wait on
// the guess runs until the call budget and reports a wrong entity_id.
func TestManageAutomation_Create_FindsEntityByConfigID(t *testing.T) {
	t.Parallel()

	var writtenID string
	lists := 0
	client := &UniversalMockClient{}
	client.CreateAutomationFn = func(_ context.Context, cfg homeassistant.AutomationConfig) error {
		writtenID = cfg.ID
		return nil
	}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		lists++
		other := homeassistant.Automation{EntityID: "automation.other", ConfigID: "other"}
		if lists == 1 {
			return []homeassistant.Automation{other}, nil
		}
		return []homeassistant.Automation{other, {EntityID: "automation.wake_up_06_30", ConfigID: writtenID}}, nil
	}
	client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		if entityID == "automation.wake_up_06_30" {
			return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
		}
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
		t.Errorf("create must not call any service, got %s.%s", domain, service)
		return nil, nil
	}

	// A deadline makes the post-write wait use the call budget (here 8 s), as in production.
	ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
	defer cancel()
	args := map[string]any{
		"action":            "create",
		"alias":             "Wake up 06:30",
		"trigger":           []any{map[string]any{"trigger": "time", "at": "06:30"}},
		"automation_action": []any{map[string]any{"action": "light.turn_on"}},
	}
	start := time.Now()
	result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := result.Content[0].Text
	if result.IsError {
		t.Fatalf("expected success, got error: %s", text)
	}
	if want := "entity_id: automation.wake_up_06_30, config_id: " + writtenID; !strings.Contains(text, want) {
		t.Errorf("expected %q in: %s", want, text)
	}
	if strings.Contains(text, "warning") {
		t.Errorf("expected no warning, got: %s", text)
	}
	if lists < 2 {
		t.Errorf("ListAutomations called %d times, want the poll to retry until the entry appears", lists)
	}
	if elapsed > 2*time.Second {
		t.Errorf("create took %v; it must return once the entity is listed, not wait for the budget", elapsed)
	}
}

// TestManageAutomation_WriteTargetsExactly pins issue #438: update, patch and delete act only on
// an automation named exactly (entity_id, config id or a unique exact friendly name); a partial or
// ambiguous name, or a failed listing, is refused before anything is written.
func TestManageAutomation_WriteTargetsExactly(t *testing.T) {
	t.Parallel()

	actions := []struct {
		action string
		extra  map[string]any
	}{
		{action: "update", extra: map[string]any{"description": "x"}},
		{action: "patch", extra: map[string]any{"operations": []any{
			map[string]any{"op": "replace", "path": "/description", "value": "x"},
		}}},
		{action: "delete"},
	}
	refusals := []struct {
		name    string
		input   string
		listErr error
		want    []string
	}{
		{name: "partial name", input: "wake", want: []string{"did you mean automation.wake_up"}},
		{name: "ambiguous exact name", input: "Night", want: []string{"automation.dup_a", "automation.dup_b"}},
		{name: "list error", input: "automation.wake_up", listErr: errors.New("boom"), want: []string{"boom"}},
	}

	for _, a := range actions {
		for _, rc := range refusals {
			t.Run(a.action+"/"+rc.name, func(t *testing.T) {
				t.Parallel()
				client, writes := exactWriteClient(rc.listErr)
				result := runExactWrite(t, client, a.action, rc.input, a.extra)
				if !result.IsError {
					t.Fatalf("expected refusal, got success: %s", result.Content[0].Text)
				}
				for _, want := range rc.want {
					if !strings.Contains(result.Content[0].Text, want) {
						t.Errorf("error %q does not contain %q", result.Content[0].Text, want)
					}
				}
				if got := writes(); len(got) != 0 {
					t.Errorf("writes = %v, want none", got)
				}
			})
		}
	}

	t.Run("delete by exact friendly name", func(t *testing.T) {
		t.Parallel()
		client, writes := exactWriteClient(nil)
		result := runExactWrite(t, client, "delete", "Wake Up Weekend", nil)
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
		if got := writes(); !slices.Equal(got, []string{"delete 1002"}) {
			t.Errorf("writes = %v, want [delete 1002]", got)
		}
	})

	t.Run("update by entity_id", func(t *testing.T) {
		t.Parallel()
		client, writes := exactWriteClient(nil)
		result := runExactWrite(t, client, "update", "automation.wake_up", map[string]any{"description": "x"})
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
		if got := writes(); !slices.Equal(got, []string{"update 1001"}) {
			t.Errorf("writes = %v, want [update 1001]", got)
		}
	})
}

// exactWriteClient serves writeResolverFixture (listErr, when set, fails the listing) and records
// every UpdateAutomation/DeleteAutomation call as "<verb> <config id>".
func exactWriteClient(listErr error) (*UniversalMockClient, func() []string) {
	return exactWriteClientFor(writeResolverFixture(), listErr, false)
}

// exactWriteClientFor is exactWriteClient over listing; blankConfigID makes GetAutomation return a
// config without an id, as Home Assistant does for a YAML automation without one.
func exactWriteClientFor(listing []homeassistant.Automation, listErr error, blankConfigID bool) (*UniversalMockClient, func() []string) {
	var mu sync.Mutex
	var writes []string
	record := func(entry string) {
		mu.Lock()
		defer mu.Unlock()
		writes = append(writes, entry)
	}
	client := &UniversalMockClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			if listErr != nil {
				return nil, listErr
			}
			return slices.Clone(listing), nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			for _, a := range listing {
				if a.EntityID == automationEntityPrefix+id {
					cfgID := a.ConfigID
					if blankConfigID {
						cfgID = ""
					}
					return &homeassistant.Automation{
						EntityID:     a.EntityID,
						FriendlyName: a.FriendlyName,
						Config:       &homeassistant.AutomationConfig{ID: cfgID, Alias: a.FriendlyName, Description: "old"},
					}, nil
				}
			}
			return nil, errors.New("automation not found")
		},
		UpdateAutomationFn: func(_ context.Context, id string, _ homeassistant.AutomationConfig) error {
			record("update " + id)
			return nil
		},
		DeleteAutomationFn: func(_ context.Context, id string) error {
			record("delete " + id)
			return nil
		},
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, homeassistant.ErrEntityNotFound
		},
	}
	return client, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(writes)
	}
}

func runExactWrite(t *testing.T, client *UniversalMockClient, action, automationID string, extra map[string]any) *mcp.ToolsCallResult {
	t.Helper()
	args := map[string]any{"action": action, "automation_id": automationID}
	maps.Copy(args, extra)
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return result
}

// TestManageAutomation_WriteRESTIDFromResolvedAutomation pins that update, patch and delete take the
// REST config id only from the resolved automation (its config, else its listed config id), never
// from the typed input: a YAML automation without an id is refused, because the input's slug can be
// another automation's config id.
func TestManageAutomation_WriteRESTIDFromResolvedAutomation(t *testing.T) {
	t.Parallel()

	patchOps := map[string]any{"operations": []any{
		map[string]any{"op": "replace", "path": "/description", "value": "x"},
	}}

	t.Run("listed config id when the fetched config has none", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			action string
			input  string
			extra  map[string]any
			want   string
		}{
			{action: "update", input: "Wake Up", extra: map[string]any{"description": "x"}, want: "update 1001"},
			{action: "patch", input: "Wake Up", extra: patchOps, want: "update 1001"},
			{action: "delete", input: "Wake Up Weekend", want: "delete 1002"},
		}
		for _, c := range cases {
			client, writes := exactWriteClientFor(writeResolverFixture(), nil, true)
			result := runExactWrite(t, client, c.action, c.input, c.extra)
			if result.IsError {
				t.Errorf("%s: expected success, got error: %s", c.action, result.Content[0].Text)
				continue
			}
			if got := writes(); !slices.Equal(got, []string{c.want}) {
				t.Errorf("%s: writes = %v, want [%s]", c.action, got, c.want)
			}
		}
	})

	t.Run("yaml automation without id is refused", func(t *testing.T) {
		t.Parallel()
		// automation.wake_up has no config id; another automation's config id is "wake_up", so
		// falling back to the typed slug would write or delete that other automation.
		listing := []homeassistant.Automation{
			{EntityID: "automation.wake_up", FriendlyName: "Wake up"},
			{EntityID: "automation.morning", FriendlyName: "Morning", ConfigID: "wake_up"},
		}
		for _, action := range []string{"update", "patch", "delete"} {
			extra := map[string]any{"description": "x"}
			switch action {
			case "patch":
				extra = patchOps
			case "delete":
				extra = nil
			}
			client, writes := exactWriteClientFor(listing, nil, true)
			result := runExactWrite(t, client, action, "automation.wake_up", extra)
			if !result.IsError {
				t.Errorf("%s: expected refusal, got success: %s", action, result.Content[0].Text)
			} else if !strings.Contains(result.Content[0].Text, "no config id") {
				t.Errorf("%s: error %q should say the automation has no config id", action, result.Content[0].Text)
			}
			if got := writes(); len(got) != 0 {
				t.Errorf("%s: writes = %v, want none", action, got)
			}
		}
	})
}

// pairClient lists resolverFixture and records every GetAutomation, DeleteAutomation and
// ToggleAutomation argument. GetAutomation answers for any listed slug with that automation's
// stored config id; GetState reports every entity gone, so a delete's wait resolves at once.
type pairCalls struct {
	mu      sync.Mutex
	gets    []string
	deletes []string
	toggles []string
}

func pairClient(calls *pairCalls) *UniversalMockClient {
	return &UniversalMockClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) { return resolverFixture(), nil },
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			calls.mu.Lock()
			calls.gets = append(calls.gets, id)
			calls.mu.Unlock()
			for _, a := range resolverFixture() {
				if a.EntityID == automationEntityPrefix+id {
					return &homeassistant.Automation{
						EntityID: a.EntityID,
						Config:   &homeassistant.AutomationConfig{ID: a.ConfigID, Alias: a.EntityID},
					}, nil
				}
			}
			return nil, errors.New("automation not found")
		},
		DeleteAutomationFn: func(_ context.Context, id string) error {
			calls.mu.Lock()
			calls.deletes = append(calls.deletes, id)
			calls.mu.Unlock()
			return nil
		},
		ToggleAutomationFn: func(_ context.Context, entityID string, _ bool) error {
			calls.mu.Lock()
			calls.toggles = append(calls.toggles, entityID)
			calls.mu.Unlock()
			return nil
		},
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, homeassistant.ErrEntityNotFound
		},
	}
}

func pairCtx() context.Context {
	return mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
}

func TestAutomationPairAccepted_Get(t *testing.T) {
	t.Parallel()

	var calls pairCalls
	h := &AutomationHandlers{}
	result, err := h.handleManageAutomation(pairCtx(), pairClient(&calls), map[string]any{
		"action": "get", "automation_id": "x_wake_0630", "entity_id": "automation.x_wake_06_30",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if len(calls.gets) == 0 || calls.gets[0] != "x_wake_06_30" {
		t.Errorf("GetAutomation calls = %v, want first x_wake_06_30", calls.gets)
	}
}

func TestAutomationPairAccepted_Delete(t *testing.T) {
	t.Parallel()

	var calls pairCalls
	h := &AutomationHandlers{}
	result, err := h.handleManageAutomation(pairCtx(), pairClient(&calls), map[string]any{
		"action": "delete", "automation_id": "x_wake_0630", "entity_id": "automation.x_wake_06_30",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if !slices.Equal(calls.deletes, []string{"x_wake_0630"}) {
		t.Errorf("DeleteAutomation calls = %v, want [x_wake_0630]", calls.deletes)
	}
}

func TestAutomationPairConflict_Toggle(t *testing.T) {
	t.Parallel()

	var calls pairCalls
	h := &AutomationHandlers{}
	result, err := h.handleManageAutomation(pairCtx(), pairClient(&calls), map[string]any{
		"action": "toggle", "automation_id": "x_wake_0630", "entity_id": "automation.other", "enabled": true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatalf("expected an error, got: %s", result.Content[0].Text)
	}
	if text := result.Content[0].Text; !strings.Contains(text, `conflicts with entity_id "automation.other"`) {
		t.Errorf("error %q must name the conflicting entity_id", text)
	}
	if len(calls.toggles) != 0 {
		t.Errorf("ToggleAutomation must not be called, got %v", calls.toggles)
	}
}

func TestAutomationList_JSONIsPure(t *testing.T) {
	t.Parallel()

	three := []homeassistant.Automation{
		testAutomation("a", "on", "A"), testAutomation("b", "off", "B"), testAutomation("c", "on", "C"),
	}
	run := func(t *testing.T, automations []homeassistant.Automation, args map[string]any) string {
		t.Helper()
		full := map[string]any{"action": "list", "format": "json"}
		maps.Copy(full, args)
		result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), &mockAutomationClient{automations: automations}, full)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return pureJSONText(t, result)
	}

	t.Run("paginated", func(t *testing.T) {
		t.Parallel()

		fields := jsonObjectFields(t, run(t, three, map[string]any{"limit": float64(2)}))
		var items []map[string]any
		if err := json.Unmarshal([]byte(fields["items"]), &items); err != nil || len(items) != 2 {
			t.Errorf("items = %s, want 2 entries", fields["items"])
		}
		var page PaginationMetadata
		if err := json.Unmarshal([]byte(fields["pagination"]), &page); err != nil || page.Total != 3 || !page.HasMore {
			t.Errorf("pagination = %s, want total 3 and has_more", fields["pagination"])
		}
	})

	t.Run("paginated without automations", func(t *testing.T) {
		t.Parallel()

		fields := jsonObjectFields(t, run(t, []homeassistant.Automation{}, map[string]any{"limit": float64(2)}))
		if fields["items"] != "[]" {
			t.Errorf("items = %s, want []", fields["items"])
		}
	})

	t.Run("unpaginated without automations", func(t *testing.T) {
		t.Parallel()

		if got := compactJSON(t, run(t, []homeassistant.Automation{}, nil)); got != "[]" {
			t.Errorf("got %s, want []", got)
		}
	})
}

// storedBlueprintEntry is the stored automations.yaml entry of a blueprint automation.
const storedBlueprintEntry = `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall"}}}`

// expandedMotionAutomation is a blueprint automation as Home Assistant returns it when the
// blueprint expanded: triggers and actions, no use_blueprint.
func expandedMotionAutomation() (*homeassistant.Automation, error) {
	var cfg homeassistant.AutomationConfig
	raw := `{"id":"bp1","alias":"Motion light","triggers":[{"trigger":"state","entity_id":"binary_sensor.hall","to":"on"}],"actions":[{"action":"light.turn_on","target":{"entity_id":"light.a"}}]}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	return &homeassistant.Automation{EntityID: "automation.motion_light", Config: &cfg}, nil
}

// TestManageAutomation_Get_StoredBlueprint pins #427 end to end: get reads the stored entry
// (domain automation, the config's id) and shows its blueprint reference above the expanded
// sections; JSON carries it as use_blueprint.
func TestManageAutomation_Get_StoredBlueprint(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"natural", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()

			var gotDomain, gotID string
			client := &UniversalMockClient{
				GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
					return expandedMotionAutomation()
				},
				GetStateFn: kitchenNightState("on", nil),
				GetConfigFileEntryFn: func(_ context.Context, domain, configID string) (json.RawMessage, bool, error) {
					gotDomain, gotID = domain, configID
					return json.RawMessage(storedBlueprintEntry), true, nil
				},
			}
			result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client,
				map[string]any{"action": "get", "automation_id": "bp1", "format": format})
			if err != nil {
				t.Fatalf("handleManageAutomation() error = %v", err)
			}
			text := resultText(t, result)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}
			if gotDomain != "automation" || gotID != "bp1" {
				t.Errorf("GetConfigFileEntry called with (%q, %q), want (automation, bp1)", gotDomain, gotID)
			}
			if format == "json" {
				var decoded map[string]json.RawMessage
				if err := json.Unmarshal([]byte(text), &decoded); err != nil {
					t.Fatalf("output is not JSON: %v\n%s", err, text)
				}
				if got := string(decoded["use_blueprint"]); !strings.Contains(got, "homeassistant/motion_light.yaml") {
					t.Errorf("use_blueprint = %s", got)
				}
				return
			}
			if !strings.Contains(text, "Blueprint: homeassistant/motion_light.yaml\n") || !strings.Contains(text, "Triggers (") {
				t.Errorf("output lacks the stored blueprint or the expanded sections\n%s", text)
			}
		})
	}
}

// TestManageAutomation_Get_StoredReadErrorIgnored pins that a failing stored-entry read
// never fails get: the output equals the output without the read.
func TestManageAutomation_Get_StoredReadErrorIgnored(t *testing.T) {
	t.Parallel()

	get := func(entryFn func(context.Context, string, string) (json.RawMessage, bool, error)) string {
		client := &UniversalMockClient{
			GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
				return expandedMotionAutomation()
			},
			GetStateFn:           kitchenNightState("on", nil),
			GetConfigFileEntryFn: entryFn,
		}
		result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client,
			map[string]any{"action": "get", "automation_id": "bp1"})
		if err != nil {
			t.Fatalf("handleManageAutomation() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", resultText(t, result))
		}
		return resultText(t, result)
	}

	want := get(func(context.Context, string, string) (json.RawMessage, bool, error) { return nil, false, nil })
	for name, fn := range map[string]func(context.Context, string, string) (json.RawMessage, bool, error){
		"error": func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, errors.New("boom")
		},
		"not found": func(context.Context, string, string) (json.RawMessage, bool, error) { return nil, false, nil },
		"plain": func(context.Context, string, string) (json.RawMessage, bool, error) {
			return json.RawMessage(`{"id":"bp1"}`), true, nil
		},
	} {
		if got := get(fn); got != want {
			t.Errorf("%s: output differs from the no-read output\n got: %s\nwant: %s", name, got, want)
		}
	}
	if strings.Contains(want, "Blueprint") {
		t.Errorf("baseline output must not mention a blueprint\n%s", want)
	}
}
