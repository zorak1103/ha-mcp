package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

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
