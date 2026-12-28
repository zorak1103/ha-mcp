package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// mockScriptClient implements homeassistant.Client for testing.
type mockScriptClient struct {
	homeassistant.Client
	listScriptsFn               func(ctx context.Context) ([]homeassistant.Entity, error)
	getScriptFn                 func(ctx context.Context, scriptID string) (*homeassistant.Script, error)
	getScriptConfigFn           func(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error)
	createScriptFn              func(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error
	updateScriptFn              func(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error
	deleteScriptFn              func(ctx context.Context, scriptID string) error
	callServiceFn               func(ctx context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error)
	callServiceWithResponseFn   func(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error)
	getStateFn                  func(ctx context.Context, entityID string) (*homeassistant.Entity, error)
	getEntityRegistryFn         func(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error)
	removeEntityRegistryEntryFn func(ctx context.Context, entityID string) error
	getConfigFileEntryFn        func(ctx context.Context, domain, configID string) (json.RawMessage, bool, error)

	// Track IDs and configs passed to methods for verification
	lastGetScriptID    string
	lastUpdateScriptID string
	lastUpdateConfig   *homeassistant.ScriptConfig
	lastDeleteScriptID string
	lastServiceData    map[string]any

	// entityDeleted tracks whether DeleteScript was successfully called.
	// Used to make GetState return "not found" after delete (for fast waitForEntityDisappear in tests).
	entityDeleted bool

	// createdKey is the key of the last successful CreateScript; without getEntityRegistryFn the
	// registry then lists script.<createdKey>, as Home Assistant does after its own reload.
	createdKey string
}

func (m *mockScriptClient) ListScripts(ctx context.Context) ([]homeassistant.Entity, error) {
	if m.listScriptsFn != nil {
		return m.listScriptsFn(ctx)
	}
	return []homeassistant.Entity{}, nil
}

func (m *mockScriptClient) GetScript(ctx context.Context, scriptID string) (*homeassistant.Script, error) {
	m.lastGetScriptID = scriptID
	if m.getScriptFn != nil {
		return m.getScriptFn(ctx, scriptID)
	}
	// Realistic default: wsClientImpl.GetScript always populates EntityID and a non-nil
	// Config with a non-empty Sequence - a script with none of those is not a shape the
	// real client can produce. An empty &homeassistant.Script{} default previously let
	// tests silently exercise a state that cannot occur against live HA.
	return &homeassistant.Script{
		EntityID:     "script.test_script",
		FriendlyName: "Test Script",
		Config: &homeassistant.ScriptConfig{
			Alias:    "Test Script",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}, nil
}

// GetScriptConfig is the read of list, of the alias search and of the post-save poll. The empty
// default differs from any real config, so the poll sees the new config as live at once (mirrors
// UniversalMockClient); after an UpdateScript it is returned even when getScriptConfigFn is set.
func (m *mockScriptClient) GetScriptConfig(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
	if m.getScriptConfigFn != nil && m.lastUpdateConfig == nil {
		return m.getScriptConfigFn(ctx, entityID)
	}
	return &homeassistant.ScriptConfig{}, nil
}

func (m *mockScriptClient) CreateScript(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error {
	if m.createScriptFn != nil {
		if err := m.createScriptFn(ctx, scriptID, config); err != nil {
			return err
		}
	}
	m.entityDeleted = false
	m.createdKey = scriptID
	return nil
}

func (m *mockScriptClient) UpdateScript(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error {
	m.lastUpdateScriptID = scriptID
	configCopy := config
	m.lastUpdateConfig = &configCopy
	if m.updateScriptFn != nil {
		return m.updateScriptFn(ctx, scriptID, config)
	}
	return nil
}

func (m *mockScriptClient) DeleteScript(ctx context.Context, scriptID string) error {
	m.lastDeleteScriptID = scriptID
	if m.deleteScriptFn != nil {
		err := m.deleteScriptFn(ctx, scriptID)
		if err == nil {
			m.entityDeleted = true
		}
		return err
	}
	m.entityDeleted = true
	return nil
}

func (m *mockScriptClient) GetEntityRegistry(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	if m.getEntityRegistryFn != nil {
		return m.getEntityRegistryFn(ctx)
	}
	if m.createdKey != "" {
		return []homeassistant.EntityRegistryEntry{{EntityID: "script." + m.createdKey, UniqueID: m.createdKey, Platform: "script"}}, nil
	}
	return nil, nil
}

func (m *mockScriptClient) RemoveEntityRegistryEntry(ctx context.Context, entityID string) error {
	if m.removeEntityRegistryEntryFn != nil {
		err := m.removeEntityRegistryEntryFn(ctx, entityID)
		if err == nil {
			m.entityDeleted = true
		}
		return err
	}
	m.entityDeleted = true
	return nil
}

func (m *mockScriptClient) GetConfigFileEntry(ctx context.Context, domain, configID string) (json.RawMessage, bool, error) {
	if m.getConfigFileEntryFn != nil {
		return m.getConfigFileEntryFn(ctx, domain, configID)
	}
	return json.RawMessage("{}"), true, nil
}

// freeConfigFileKey is a GetConfigFileEntry mock for create tests: the key is not in the config file.
func freeConfigFileKey(context.Context, string, string) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// GetConfig is only consulted by the config-file write guard's refusal message (for the
// optional config-directory hint) - returning an error here is fine, since the guard treats
// a GetConfig failure as "omit the hint" rather than a hard failure.
func (m *mockScriptClient) GetConfig(context.Context) (*homeassistant.Config, error) {
	return nil, errors.New("not implemented in mockScriptClient")
}

func (m *mockScriptClient) CallService(ctx context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error) {
	m.lastServiceData = data
	if m.callServiceFn != nil {
		return m.callServiceFn(ctx, domain, service, data)
	}
	return nil, nil
}

func (m *mockScriptClient) CallServiceWithResponse(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error) {
	if m.callServiceWithResponseFn != nil {
		return m.callServiceWithResponseFn(ctx, domain, service, data)
	}
	return nil, nil
}

func (m *mockScriptClient) GetState(ctx context.Context, entityID string) (*homeassistant.Entity, error) {
	m.lastGetScriptID = entityID
	if m.getStateFn != nil {
		return m.getStateFn(ctx, entityID)
	}
	// Non-script entities (e.g., light.x in call_service data) are not tracked by this mock.
	// Returning not-found prevents snapshotEntities from capturing them for waitForStateChanges.
	if !strings.HasPrefix(entityID, "script.") {
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	if m.entityDeleted {
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	return &homeassistant.Entity{
		EntityID:   entityID,
		State:      "off",
		Attributes: map[string]any{"friendly_name": "Test Script"},
	}, nil
}

// baseScriptJSON is a script as Home Assistant's script/config command returns it.
const baseScriptJSON = `{"alias":"Morning Routine","mode":"single","sequence":[{"action":"light.turn_on"}]}`

// postSaveScriptClient mocks the storage script script.morning_routine. Its running config
// (GetScript and GetScriptConfig) decodes baseScriptJSON on every read until UpdateScript is
// called; when goesLive is set it then returns the written config, re-decoded as Home Assistant
// would serve it. state is the entity state GetState reports. Any service call fails the test: a
// save must not issue a reload.
func postSaveScriptClient(t *testing.T, goesLive bool, state string) *UniversalMockClient {
	t.Helper()
	return postSaveScriptClientJSON(t, baseScriptJSON, goesLive, state)
}

// postSaveScriptClientJSON is postSaveScriptClient with a caller-chosen running config.
func postSaveScriptClientJSON(t *testing.T, baseJSON string, goesLive bool, state string) *UniversalMockClient {
	t.Helper()
	var live atomic.Pointer[[]byte]
	decode := func() (*homeassistant.ScriptConfig, error) {
		raw := []byte(baseJSON)
		if p := live.Load(); p != nil {
			raw = *p
		}
		var cfg homeassistant.ScriptConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	}
	client := &UniversalMockClient{}
	client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
		cfg, err := decode()
		if err != nil {
			return nil, err
		}
		return &homeassistant.Script{EntityID: "script.morning_routine", Config: cfg}, nil
	}
	client.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) { return decode() }
	client.UpdateScriptFn = func(_ context.Context, _ string, cfg homeassistant.ScriptConfig) error {
		if goesLive {
			b, err := json.Marshal(cfg)
			if err != nil {
				t.Errorf("marshaling written config: %v", err)
			}
			live.Store(&b)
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
	client.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
	return client
}

var (
	scriptUpdateAliasArgs = map[string]any{"action": "update", "script_id": "morning_routine", "alias": "Updated"}
	scriptPatchModeArgs   = map[string]any{
		"action":    "patch",
		"script_id": "morning_routine",
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
		},
	}
)

// runScriptSave runs args against client under a short Smart Wait and fails the test on a handler
// error or error result.
func runScriptSave(t *testing.T, client homeassistant.Client, args map[string]any) string {
	t.Helper()
	result, err := NewScriptHandlers().handleManageScript(fastAutomationCtx(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result.Content[0].Text
}
