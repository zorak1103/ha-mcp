package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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

// singleWrite asserts exactly one config write happened and returns it.
func singleWrite(t *testing.T, writes []string) string {
	t.Helper()
	if len(writes) != 1 {
		t.Fatalf("expected exactly one config write, got %d: %v", len(writes), writes)
	}
	return writes[0]
}
