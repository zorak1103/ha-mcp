package handlers

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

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
