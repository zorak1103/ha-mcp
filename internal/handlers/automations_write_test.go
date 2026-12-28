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
		// Mirrors the mismatchTests scenario in TestAutomationHandlers_IDNormalization: a UI-created automation whose stored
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
