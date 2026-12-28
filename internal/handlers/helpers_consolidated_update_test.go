package handlers

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// =============================================================================
// manage_helper - Update Tests
// =============================================================================

func TestManageHelper_Update(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "update input_number successfully",
			args: map[string]any{
				"action":    "update",
				"entity_id": "input_number.test_number",
				"min":       float64(10),
				"max":       float64(50),
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateHelperFn = func(_ context.Context, helperID string, config homeassistant.HelperConfig) error {
					// The client must receive the FULL entity_id, not the bare object_id -
					// HybridClient.UpdateHelper matches config-entry helpers against the
					// registry's full entity_id, so a stripped id silently falls through
					// to the WS unknown_command path.
					if helperID != "input_number.test_number" {
						return fmt.Errorf("unexpected helperID: %s", helperID)
					}
					if config.Platform != "input_number" {
						return fmt.Errorf("unexpected platform: %s", config.Platform)
					}
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "input_number.test_number"},
		},
		{
			name: "update input_select options",
			args: map[string]any{
				"action":    "update",
				"entity_id": "input_select.mode",
				"options":   []any{"Mode A", "Mode B", "Mode C"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateHelperFn = func(_ context.Context, helperID string, _ homeassistant.HelperConfig) error {
					if helperID != "input_select.mode" {
						return fmt.Errorf("unexpected helperID: %s", helperID)
					}
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated"},
		},
		{
			name: "update counter with step and bounds",
			args: map[string]any{
				"action":    "update",
				"entity_id": "counter.visitors",
				"step":      float64(5),
				"minimum":   float64(0),
				"maximum":   float64(200),
			},
			wantError:    false,
			wantContains: []string{"updated"},
		},
		{
			name: "update timer duration",
			args: map[string]any{
				"action":    "update",
				"entity_id": "timer.kitchen",
				"duration":  "00:10:00",
			},
			wantError:    false,
			wantContains: []string{"updated"},
		},
		{
			name: "update schedule blocks",
			args: map[string]any{
				"action":    "update",
				"entity_id": "schedule.work_hours",
				"monday": []any{
					map[string]any{"from": "08:00:00", "to": "16:00:00"},
				},
			},
			wantError:    false,
			wantContains: []string{"updated"},
		},
		{
			name: "update without entity_id",
			args: map[string]any{
				"action": "update",
				"min":    float64(10),
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name: "update config entry helper success",
			args: map[string]any{
				"action":    "update",
				"entity_id": "binary_sensor.threshold_test",
				"upper":     float64(30),
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "binary_sensor.threshold_test", Platform: "threshold", ConfigEntryID: "config123"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "binary_sensor.threshold_test"},
		},
		{
			name: "update group helper success",
			args: map[string]any{
				"action":    "update",
				"entity_id": "group.lights",
				"entities":  []any{"light.one", "light.two"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "group.lights", ConfigEntryID: "config456"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "group.lights"},
		},
		{
			name: "update template_sensor success",
			args: map[string]any{
				"action":    "update",
				"entity_id": "sensor.my_template",
				"state":     "{{ 100 }}",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.my_template", Platform: platformTemplate, ConfigEntryID: "config789"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "sensor.my_template"},
		},
		{
			name: "update template_sensor partial (only device_class)",
			args: map[string]any{
				"action":       "update",
				"entity_id":    "sensor.my_template",
				"device_class": "temperature",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.my_template", Platform: platformTemplate, ConfigEntryID: "config789"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "sensor.my_template"},
		},
		{
			name: "update threshold helper with multiple fields",
			args: map[string]any{
				"action":     "update",
				"entity_id":  "binary_sensor.threshold_test",
				"upper":      float64(30),
				"lower":      float64(10),
				"hysteresis": float64(1.5),
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "binary_sensor.threshold_test", Platform: "threshold", ConfigEntryID: "config123"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "binary_sensor.threshold_test"},
		},
		{
			name: "update websocket helper (counter) - fallback path",
			args: map[string]any{
				"action":    "update",
				"entity_id": "counter.test",
				"step":      float64(5),
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "counter.test", ConfigEntryID: ""}, // No config entry
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "counter.test"},
		},
		{
			name: "update API error",
			args: map[string]any{
				"action":    "update",
				"entity_id": "counter.test",
				"step":      float64(10),
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateHelperFn = func(_ context.Context, _ string, _ homeassistant.HelperConfig) error {
					return fmt.Errorf("helper not found")
				}
			},
			wantError:    true,
			wantContains: []string{"error", "updating"},
		},
		{
			// Regression test: manage_helper update failed with
			// "unknown_command" for config-entry template helpers because the handler
			// passed the bare object_id ("my_template") to client.UpdateHelper, but
			// HybridClient.UpdateHelper routes config-entry helpers by matching the
			// registry's FULL entity_id ("sensor.my_template"). This mock reproduces
			// that real routing logic - it only succeeds when it receives the full id.
			name: "update template config-entry helper routes on full entity_id",
			args: map[string]any{
				"action":    "update",
				"entity_id": "sensor.my_template",
				"state":     "{{ 42 }}",
			},
			setupMock: func(m *UniversalMockClient) {
				registry := map[string]string{"sensor.my_template": "config789"} // EntityID -> ConfigEntryID
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.my_template", Platform: platformTemplate, ConfigEntryID: registry["sensor.my_template"]},
					}, nil
				}
				m.UpdateHelperFn = func(_ context.Context, id string, config homeassistant.HelperConfig) error {
					if _, ok := registry[id]; ok {
						return nil // options-flow success
					}
					// Reproduces the real WS fallback failure for a config-entry domain.
					return fmt.Errorf("update helper failed: command failed: unknown_command: %s/update", config.Platform)
				}
			},
			wantError:    false,
			wantContains: []string{"updated", "sensor.my_template"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestManageHelper_Update_SuccessMessageEchoesAppliedFields regression-tests
// updateSuccessMessage: a bare "updated successfully" gave a caller no way to
// tell a full application from a partial one (relevant here because a
// config-entry field no step's schema accepted is rejected before this
// point - see hybrid_client.go's unconsumedUserFields checks - but a
// caller had no positive confirmation of what DID apply). The message
// must name the caller-supplied fields, sorted, and exclude
// manage_helper's own dispatch/identifier args.
func TestManageHelper_Update_SuccessMessageEchoesAppliedFields(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{}
	client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
		return nil
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "update",
		"entity_id": "counter.visitors",
		"step":      float64(5),
		"minimum":   float64(0),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, `applied: "minimum", "step"`) {
		t.Errorf("success message = %q, want it to name the applied fields sorted (minimum, step)", text)
	}
	if strings.Contains(text, "entity_id") || strings.Contains(text, "action") {
		t.Errorf("success message = %q, must not echo manage_helper's own dispatch args", text)
	}
}

// TestManageHelper_Update_SuccessMessageOmitsFieldsThatNeverReachedThePayload
// regression-tests updateSuccessMessage: it originally derived its
// "applied" list from the caller's raw args, so two classes of field were
// reported as applied while nothing was ever sent for them:
//
//  1. manage_helper's own output args (format, verbose) - declared top-level
//     schema properties, so a schema-conformant caller can always pass them.
//  2. Any field the resolved helper type's config builder never reads (a
//     typo, or a field belonging to a different helper type). No arg
//     validation exists anywhere in the stack, and the flow engine's
//     unconsumedUserFields guard inspects the BUILT config, not args, so it
//     is structurally unable to catch these.
//
// The message must name only what actually reached the payload, and report
// the rest as ignored rather than applied.
func TestManageHelper_Update_SuccessMessageOmitsFieldsThatNeverReachedThePayload(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{}
	client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
		return nil
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "update",
		"entity_id": "counter.visitors",
		"format":    "json",
		"verbose":   true,
		"step":      float64(5),
		"away_temp": float64(16), // generic_thermostat's field - no counter builder reads it
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	// Exact-match the applied list: had away_temp been counted as applied,
	// the rendered list would read "away_temp, step" and this would fail.
	if !strings.Contains(text, `(applied: "step")`) {
		t.Errorf("success message = %q, want the applied list to be exactly \"step\"", text)
	}
	if strings.Contains(text, "format") || strings.Contains(text, "verbose") {
		t.Errorf("success message = %q, must not report manage_helper's own output args as helper fields", text)
	}
	if !strings.Contains(text, "away_temp") {
		t.Errorf("success message = %q, want a field no builder read to be reported as ignored", text)
	}
}

// TestManageHelper_Update_SuccessMessageHandlesAPIFieldRenames guards a
// regression where splitAppliedFields compared caller arg names directly
// against the built config's map keys, without accounting for the handful
// of fields Home Assistant's API renames (heater_entity_id -> heater,
// target_sensor_entity_id -> target_sensor, humidifier_entity_id ->
// humidifier, min_max_type -> type - see updateConfigKeyAliases). Every one
// of those fields was, despite being genuinely applied, reported as
// "ignored - not accepted by this helper type" - including
// generic_thermostat's own required heater_entity_id, the field this
// entire feature branch is about.
func TestManageHelper_Update_SuccessMessageHandlesAPIFieldRenames(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{GetEntityRegistryFn: helperRegistryFn("climate.thermo", platformGenericThermostat)}
	client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
		return nil
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":           "update",
		"entity_id":        "climate.thermo",
		"heater_entity_id": "switch.new_heater",
		"away_temp":        float64(15),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	if strings.Contains(text, "ignored") {
		t.Errorf("success message = %q, want neither renamed field reported as ignored", text)
	}
	if !strings.Contains(text, `applied: "away_temp", "heater_entity_id"`) {
		t.Errorf("success message = %q, want both fields reported as applied by their ARG names", text)
	}
}

// TestManageHelper_Update_SuccessMessageHandlesTemplateSubtypeRenames pins
// the update-path equivalent of AGENTS.md's "manage_helper update field
// docs" gotcha for the 15 new template_* subtypes (issue #206): each of
// these renames a caller-facing arg name to a different HA config key only
// for some subtypes ("set_position"->"set_cover_position" for
// template_cover, "lock_code_format"->"code_format" for template_lock,
// "options_template"->"options" for template_select, "state"->
// "value_template" for template_switch) - a static updateConfigKeyAliases
// entry can't express this since the same arg name renames differently (or
// not at all) on a different subtype's domain. Before resolveUpdateConfigKey
// existed, a successful update reported every one of these as "ignored -
// not accepted by this helper type" despite Home Assistant actually
// accepting it.
func TestManageHelper_Update_SuccessMessageHandlesTemplateSubtypeRenames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		entityID string
		args     map[string]any
		wantArg  string
	}{
		{
			name:     "template_cover set_position",
			entityID: "cover.my_cover",
			args:     map[string]any{"set_position": map[string]any{"action": "input_boolean.toggle"}},
			wantArg:  "set_position",
		},
		{
			name:     "template_lock lock_code_format",
			entityID: "lock.my_lock",
			args:     map[string]any{"lock_code_format": "{{ 'number' }}"},
			wantArg:  "lock_code_format",
		},
		{
			name:     "template_select options_template",
			entityID: "select.my_select",
			args:     map[string]any{"options_template": "{{ ['a', 'b'] }}"},
			wantArg:  "options_template",
		},
		{
			name:     "template_switch state",
			entityID: "switch.my_switch",
			args:     map[string]any{"state": "{{ 'on' }}"},
			wantArg:  "state",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{}
			client.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{
					{EntityID: tt.entityID, Platform: platformTemplate, ConfigEntryID: "config123"},
				}, nil
			}
			client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
				return nil
			}

			h := NewConsolidatedHelperHandlers()
			args := map[string]any{"action": "update", "entity_id": tt.entityID}
			for k, v := range tt.args {
				args[k] = v
			}
			result, err := h.handleManageHelper(context.Background(), client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.IsError {
				t.Fatalf("unexpected error result: %s", result.Content[0].Text)
			}

			text := result.Content[0].Text
			if strings.Contains(text, fmt.Sprintf("ignored - not accepted by this helper type: %q", tt.wantArg)) {
				t.Errorf("success message = %q, want %q reported as applied, not ignored", text, tt.wantArg)
			}
			if !strings.Contains(text, fmt.Sprintf("applied: %q", tt.wantArg)) {
				t.Errorf("success message = %q, want %q reported as applied", text, tt.wantArg)
			}
		})
	}
}

// TestManageHelper_Update_TemplateSubtypeDeviceClassNeverApplied pins the
// fix for device_class being read unconditionally into a template subtype's
// update config (both by buildConfigEntryUpdateConfig's own generic
// "Template helper fields" block and by addTemplateConfigEntryUpdateFields)
// regardless of whether that subtype's OPTIONS_FLOW schema declares it.
// perTypeUpdateExcludedFields already documents device_class as excluded on
// update for every one of the 15 new subtypes (the 4 in
// perTypeDeviceClassSupport support it on CONFIG_FLOW/create only; the
// other 11 never declare it at all) - the success message must agree with
// that document, not just the docs helper (updatableFieldNames) that reads
// it.
func TestManageHelper_Update_TemplateSubtypeDeviceClassNeverApplied(t *testing.T) {
	t.Parallel()

	for _, entityID := range []string{"cover.my_cover", "switch.my_switch"} {
		t.Run(entityID, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{}
			client.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{
					{EntityID: entityID, Platform: platformTemplate, ConfigEntryID: "config123"},
				}, nil
			}
			client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
				return nil
			}

			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(context.Background(), client, map[string]any{
				"action":       "update",
				"entity_id":    entityID,
				"device_class": "some_class",
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.IsError {
				t.Fatalf("unexpected error result: %s", result.Content[0].Text)
			}

			text := result.Content[0].Text
			if strings.Contains(text, `applied: "device_class"`) {
				t.Errorf("success message = %q, want device_class reported as ignored, not applied", text)
			}
			if !strings.Contains(text, `ignored - not accepted by this helper type: "device_class"`) {
				t.Errorf("success message = %q, want device_class reported as ignored", text)
			}
		})
	}
}

// TestManageHelper_Update_SuccessMessageHandlesMinMaxTypeAlias covers the
// second renamed field updateConfigKeyAliases handles - min_max_type
// writes config["type"], not config["min_max_type"].
func TestManageHelper_Update_SuccessMessageHandlesMinMaxTypeAlias(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.my_minmax", Platform: platformMinMax, ConfigEntryID: "config123"},
			}, nil
		},
		UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
			return nil
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":       "update",
		"entity_id":    "sensor.my_minmax",
		"min_max_type": "max",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, `applied: "min_max_type"`) {
		t.Errorf("success message = %q, want min_max_type reported as applied", text)
	}
	if strings.Contains(text, "ignored") {
		t.Errorf("success message = %q, want min_max_type not reported as ignored", text)
	}
}

// TestManageHelper_Update_SuccessMessageReportsNullAndEmptyAsSkipped guards
// the third splitAppliedFields bucket: argReader.isSkippable treats an
// explicit JSON null and an empty string as "no value supplied" and never
// writes either into the built config - such a field is neither genuinely
// applied (nothing was sent) nor "not accepted by this helper type" (the
// field IS a real, accepted counter field); it must get its own wording.
func TestManageHelper_Update_SuccessMessageReportsNullAndEmptyAsSkipped(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{}
	client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
		return nil
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "update",
		"entity_id": "counter.visitors",
		"step":      float64(5),
		"icon":      "",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "no value supplied") || !strings.Contains(text, "icon") {
		t.Errorf("success message = %q, want icon reported as skipped (no value supplied)", text)
	}
	if strings.Contains(text, "not accepted by this helper type") {
		t.Errorf("success message = %q, icon must not be reported as unaccepted - it IS a valid field", text)
	}
}

// TestManageHelper_Update_PartialApplyRendersSuccessWithWarning is the
// update-side mirror of TestManageHelper_Create_PartialApplyRendersSuccessWithWarning:
// a *homeassistant.PartialApplyError from UpdateHelper means every field
// every options flow step DID accept (heater_entity_id here) has already
// been committed. The result must be a success naming heater_entity_id as
// applied, with away_temp moved OUT of "applied" and into a WARNING -
// away_temp reached the locally-built config payload (so
// splitAppliedFields alone would call it applied) but was rejected by
// every step of the real options flow.
func TestManageHelper_Update_PartialApplyRendersSuccessWithWarning(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{GetEntityRegistryFn: helperRegistryFn("climate.thermo", platformGenericThermostat)}
	client.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
		return &homeassistant.PartialApplyError{
			Op:     homeassistant.PartialApplyUpdate,
			Fields: []string{"away_temp"},
		}
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":           "update",
		"entity_id":        "climate.thermo",
		"heater_entity_id": "switch.new_heater",
		"away_temp":        float64(16),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected a success result carrying a warning, got an error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "updated successfully") {
		t.Errorf("success message = %q, want it to still say the helper was updated", text)
	}
	if !strings.Contains(text, `applied: "heater_entity_id"`) {
		t.Errorf("success message = %q, want heater_entity_id reported as applied", text)
	}
	if strings.Contains(text, `applied: "away_temp"`) || strings.Contains(text, `"away_temp", "heater_entity_id"`) {
		t.Errorf("success message = %q, away_temp must NOT be reported as applied - HA rejected it", text)
	}
	if !strings.Contains(text, "WARNING") || !strings.Contains(text, "away_temp") {
		t.Errorf("success message = %q, want a WARNING naming away_temp", text)
	}
}

// TestUpdateSuccessMessage_BoundsTheEchoedFieldList guards the fact that
// field names echoed back into LLM-facing text come straight from
// caller-supplied JSON keys, whose length and content nothing in the stack
// bounds (internal/mcp rejects names absent from the tool schema via
// mcp.UnknownArguments, but does not check types, enums or required). An
// over-long name is truncated and an over-long list is capped.
func TestUpdateSuccessMessage_BoundsTheEchoedFieldList(t *testing.T) {
	t.Parallel()

	longName := strings.Repeat("x", 500)
	applied := []string{longName}
	for i := range 40 {
		applied = append(applied, fmt.Sprintf("field%02d", i))
	}

	msg := updateSuccessMessage("counter.visitors", applied, nil, nil)

	if strings.Contains(msg, longName) {
		t.Errorf("message echoes a 500-char field name verbatim: %q", msg)
	}
	if len(msg) > 1000 {
		t.Errorf("message length = %d, want it bounded well below the 41 supplied names", len(msg))
	}
	if !strings.Contains(msg, "more") {
		t.Errorf("message = %q, want a truncation marker naming how many were omitted", msg)
	}
}

// TestUpdateSuccessMessage_IgnoredOnlyStillShowsIgnoredClause guards the
// early bare-message guard: `len(applied) == 0 && len(ignored) == 0 &&
// len(skipped) == 0` must require ALL three empty, not just applied. With
// only ignored non-empty, the message must still carry the ignored clause
// rather than short-circuiting to the bare "updated successfully".
func TestUpdateSuccessMessage_IgnoredOnlyStillShowsIgnoredClause(t *testing.T) {
	t.Parallel()

	msg := updateSuccessMessage("counter.visitors", nil, []string{"away_temp"}, nil)

	if !strings.Contains(msg, "ignored - not accepted by this helper type") {
		t.Errorf("message = %q, want the ignored clause present even though applied/skipped are empty", msg)
	}
	if !strings.Contains(msg, "away_temp") {
		t.Errorf("message = %q, want it to name away_temp", msg)
	}
}

// TestUpdateSuccessMessage_SkippedOnlyStillShowsSkippedClause is the
// skipped-side mirror of the ignored-only test above: with only skipped
// non-empty, the bare-message guard must not short-circuit past the
// skipped clause either.
func TestUpdateSuccessMessage_SkippedOnlyStillShowsSkippedClause(t *testing.T) {
	t.Parallel()

	msg := updateSuccessMessage("counter.visitors", nil, nil, []string{"icon"})

	if !strings.Contains(msg, "no value supplied") {
		t.Errorf("message = %q, want the skipped clause present even though applied/ignored are empty", msg)
	}
	if !strings.Contains(msg, "icon") {
		t.Errorf("message = %q, want it to name icon", msg)
	}
}

// TestRenderPartialApplyWarning_UpdateNamesOptionsFlow is the update-side
// mirror: PartialApplyUpdate must produce the "options flow" wording,
// never the create-side "config flow" wording (Platform is the entity
// DOMAIN on update, not the real integration platform - naming it would
// be misleading, see PartialApplyOp's doc comment).
func TestRenderPartialApplyWarning_UpdateNamesOptionsFlow(t *testing.T) {
	t.Parallel()

	partial := &homeassistant.PartialApplyError{
		Op:     homeassistant.PartialApplyUpdate,
		Fields: []string{"away_temp"},
	}
	msg := renderPartialApplyWarning(partial)

	if !strings.Contains(msg, "options flow") {
		t.Errorf("renderPartialApplyWarning(update) = %q, want it to name the options flow", msg)
	}
	if strings.Contains(msg, "config flow") {
		t.Errorf("renderPartialApplyWarning(update) = %q, must not use the create-side wording", msg)
	}
}

// TestManageHelper_Update_NameField verifies that the name passed to update is
// forwarded to the API correctly, including unicode characters (umlauts etc.).
func TestManageHelper_Update_NameField(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        map[string]any
		wantHasName bool
		wantName    string
	}{
		{
			name: "update with ASCII name",
			args: map[string]any{
				"action":    "update",
				"entity_id": "input_number.test_number",
				"name":      "New Name",
				"min":       float64(0),
				"max":       float64(100),
			},
			wantHasName: true,
			wantName:    "New Name",
		},
		{
			name: "update with unicode name (umlauts)",
			args: map[string]any{
				"action":    "update",
				"entity_id": "input_number.test_number",
				"name":      "Wärme Büro",
				"min":       float64(0),
				"max":       float64(100),
			},
			wantHasName: true,
			wantName:    "Wärme Büro",
		},
		{
			name: "update without name omits name key",
			args: map[string]any{
				"action":    "update",
				"entity_id": "input_number.test_number",
				"min":       float64(0),
				"max":       float64(100),
			},
			wantHasName: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var capturedConfig homeassistant.HelperConfig
			client := &UniversalMockClient{}
			client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
				capturedConfig = cfg
				return nil
			}

			ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
				Timeout:      50 * time.Millisecond,
				PollInterval: 5 * time.Millisecond,
			})

			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(ctx, client, tt.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.IsError {
				t.Fatalf("unexpected error result: %s", result.Content[0].Text)
			}

			if tt.wantHasName {
				gotName, ok := capturedConfig.Config["name"].(string)
				if !ok {
					t.Errorf("Config[\"name\"] missing or wrong type; got: %v", capturedConfig.Config["name"])
				} else if gotName != tt.wantName {
					t.Errorf("Config[\"name\"] = %q, want %q", gotName, tt.wantName)
				}
			} else {
				if _, hasName := capturedConfig.Config["name"]; hasName {
					t.Errorf("Config[\"name\"] present but should be absent; got: %v", capturedConfig.Config["name"])
				}
			}
		})
	}
}

// TestManageHelper_Update_ConfigEntryDoesNotLeakEntityID is a regression test for
// a bug where buildConfigEntryUpdateConfig forwarded the tool's top-level
// entity_id (identifying which helper to update) into the update config
// payload sent to Home Assistant, corrupting/rejecting the request. See the
// entity_id leak fix in buildConfigEntryUpdateConfig.
func TestManageHelper_Update_ConfigEntryDoesNotLeakEntityID(t *testing.T) {
	t.Parallel()

	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{GetEntityRegistryFn: helperRegistryFn("sensor.my_template", platformTemplate)}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": "sensor.my_template",
		"state":     "{{ 42 }}",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if _, leaked := capturedConfig.Config["entity_id"]; leaked {
		t.Errorf("config-entry update config must not contain \"entity_id\" (the tool's top-level target identifier leaked into the HA payload); got: %v", capturedConfig.Config)
	}
}

// TestManageHelper_Update_ConfigEntryDoesNotDefaultDeviceClassForNonHygrostat is a
// regression test for a bug where addExtendedConfigEntryFields unconditionally
// defaulted device_class to "humidifier" for every config-entry helper's update,
// not just generic_hygrostat, corrupting/rejecting updates for every other type
// (template, threshold, group, ...).
func TestManageHelper_Update_ConfigEntryDoesNotDefaultDeviceClassForNonHygrostat(t *testing.T) {
	t.Parallel()

	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{GetEntityRegistryFn: helperRegistryFn("sensor.my_template", platformTemplate)}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": "sensor.my_template",
		"state":     "{{ 42 }}",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if dc, leaked := capturedConfig.Config["device_class"]; leaked {
		t.Errorf("config-entry update for a non-hygrostat helper must not default device_class (got %q); it's only valid for generic_hygrostat, got config: %v", dc, capturedConfig.Config)
	}
}

// TestManageHelper_Update_GenericHygrostatDeviceClass pins that an update sends
// device_class only when the caller passed it: the options flow keeps the
// stored value of an omitted field, so a default here would turn a stored
// dehumidifier into a humidifier.
func TestManageHelper_Update_GenericHygrostatDeviceClass(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args map[string]any
		want any // nil = device_class must not be sent
	}{
		{name: "omitted is not sent", args: map[string]any{"dry_tolerance": float64(2)}},
		{name: "null is not sent", args: map[string]any{"dry_tolerance": float64(2), "device_class": nil}},
		{name: "dehumidifier is sent", args: map[string]any{"device_class": "dehumidifier"}, want: "dehumidifier"},
		{name: "humidifier is sent", args: map[string]any{"device_class": "humidifier"}, want: "humidifier"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var capturedConfig homeassistant.HelperConfig
			client := &UniversalMockClient{GetEntityRegistryFn: helperRegistryFn("humidifier.my_hygrostat", platformGenericHygrostat)}
			client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
				capturedConfig = cfg
				return nil
			}

			ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
				Timeout:      50 * time.Millisecond,
				PollInterval: 5 * time.Millisecond,
			})

			args := map[string]any{"action": "update", "entity_id": "humidifier.my_hygrostat"}
			maps.Copy(args, tt.args)

			result, err := NewConsolidatedHelperHandlers().handleManageHelper(ctx, client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.IsError {
				t.Fatalf("unexpected error result: %s", result.Content[0].Text)
			}
			if capturedConfig.Config == nil {
				t.Fatal("UpdateHelper was not called with a config")
			}

			if got := capturedConfig.Config["device_class"]; got != tt.want {
				t.Errorf("device_class = %v, want %v; config: %v", got, tt.want, capturedConfig.Config)
			}
		})
	}
}
