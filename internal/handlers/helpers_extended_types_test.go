// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// TestManageHelper_SchemaIncludesExtendedTypes verifies all 41 helper types are included in the schema.
func TestManageHelper_SchemaIncludesExtendedTypes(t *testing.T) {
	handlers := NewConsolidatedHelperHandlers()
	tool := handlers.manageHelperTool()

	typeEnum := tool.InputSchema.Properties["type"].Enum
	require.Len(t, typeEnum, 41, "Expected 41 helper types in schema (26 previous + 15 template subtypes, issue #206)")

	// Verify new types are present
	newTypes := []string{
		"utility_meter", "min_max", "statistics", "trend",
		"random_sensor", "random_binary_sensor", "filter", "tod",
		"generic_thermostat", "switch_as_x", "generic_hygrostat",
	}

	enumSet := make(map[string]bool)
	for _, e := range typeEnum {
		enumSet[e] = true
	}

	for _, newType := range newTypes {
		assert.True(t, enumSet[newType], "Expected type %s in schema enum", newType)
	}
}

// TestManageHelper_UtilityMeter tests utility_meter helper creation.
func TestManageHelper_UtilityMeter(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create utility_meter success",
			args: map[string]any{
				"action": "create",
				"type":   "utility_meter",
				"id":     "test_meter",
				"name":   "Test Utility Meter",
				"source": "sensor.energy_consumption",
				"cycle":  "daily",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_utility_meter"},
		},
		{
			name: "create utility_meter missing source",
			args: map[string]any{
				"action": "create",
				"type":   "utility_meter",
				"id":     "test_meter",
				"name":   "Test Utility Meter",
			},
			wantError:    true,
			wantContains: []string{"source", "required"},
		},
		{
			name: "create utility_meter with tariffs",
			args: map[string]any{
				"action":  "create",
				"type":    "utility_meter",
				"id":      "test_meter",
				"name":    "Test Utility Meter",
				"source":  "sensor.energy_consumption",
				"tariffs": []any{"peak", "offpeak"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_utility_meter"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_MinMax tests min_max helper creation.
func TestManageHelper_MinMax(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create min_max success",
			args: map[string]any{
				"action":       "create",
				"type":         "min_max",
				"id":           "test_minmax",
				"name":         "Test Min Max",
				"entity_ids":   []any{"sensor.temp1", "sensor.temp2"},
				"min_max_type": "mean",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_min_max"},
		},
		{
			name: "create min_max missing entity_ids",
			args: map[string]any{
				"action":       "create",
				"type":         "min_max",
				"id":           "test_minmax",
				"name":         "Test Min Max",
				"min_max_type": "mean",
			},
			wantError:    true,
			wantContains: []string{"entity_ids", "required"},
		},
		{
			name: "create min_max missing min_max_type",
			args: map[string]any{
				"action":     "create",
				"type":       "min_max",
				"id":         "test_minmax",
				"name":       "Test Min Max",
				"entity_ids": []any{"sensor.temp1", "sensor.temp2"},
			},
			wantError:    true,
			wantContains: []string{"min_max_type", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_MinMax_CreateMapsMinMaxTypeToConfigType is a regression
// test for a bug where handleCreate read args["type"] to select the helper
// type ("min_max"), and buildMinMaxConfig then read the same args["type"]
// key to populate the calculation-type field HA expects - so the config
// sent to Home Assistant always carried type: "min_max" instead of the
// caller's intended calculation (min/max/mean/...). The tool argument is
// now the distinct name "min_max_type", mapped to HA's "type" config key.
func TestManageHelper_MinMax_CreateMapsMinMaxTypeToConfigType(t *testing.T) {
	t.Parallel()

	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.CreateHelperFn = func(_ context.Context, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":       "create",
		"type":         "min_max",
		"id":           "test_minmax",
		"name":         "Test Min Max",
		"entity_ids":   []any{"sensor.temp1", "sensor.temp2"},
		"min_max_type": "mean",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if got := capturedConfig.Config["type"]; got != "mean" {
		t.Errorf(`capturedConfig.Config["type"] = %v, want "mean" (the helper-type selector "min_max" must not leak into the calculation-type field)`, got)
	}
}

// TestManageHelper_Statistics tests statistics helper creation.
func TestManageHelper_Statistics(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create statistics success",
			args: map[string]any{
				"action":        "create",
				"type":          "statistics",
				"id":            "test_stats",
				"name":          "Test Statistics",
				"entity_id":     "sensor.temperature",
				"sampling_size": float64(20), // Either sampling_size or max_age is required
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_statistics"},
		},
		{
			name: "create statistics missing entity_id",
			args: map[string]any{
				"action":        "create",
				"type":          "statistics",
				"id":            "test_stats",
				"name":          "Test Statistics",
				"sampling_size": float64(20),
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name: "create statistics with sampling_size",
			args: map[string]any{
				"action":        "create",
				"type":          "statistics",
				"id":            "test_stats",
				"name":          "Test Statistics",
				"entity_id":     "sensor.temperature",
				"sampling_size": float64(10),
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_statistics"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_Trend tests trend helper creation.
func TestManageHelper_Trend(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create trend success",
			args: map[string]any{
				"action":    "create",
				"type":      "trend",
				"id":        "test_trend",
				"name":      "Test Trend",
				"entity_id": "sensor.temperature",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "binary_sensor.test_trend"},
		},
		{
			name: "create trend missing entity_id",
			args: map[string]any{
				"action": "create",
				"type":   "trend",
				"id":     "test_trend",
				"name":   "Test Trend",
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_Random tests random helper creation.
func TestManageHelper_Random(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create random_sensor success",
			args: map[string]any{
				"action": "create",
				"type":   "random_sensor",
				"id":     "test_random",
				"name":   "Test Random Sensor",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_random"},
		},
		{
			name: "create random_binary_sensor success",
			args: map[string]any{
				"action": "create",
				"type":   "random_binary_sensor",
				"id":     "test_random_bin",
				"name":   "Test Random Binary",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "binary_sensor.test_random_bin"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_Filter tests filter helper creation.
func TestManageHelper_Filter(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create filter success",
			args: map[string]any{
				"action":    "create",
				"type":      "filter",
				"id":        "test_filter",
				"name":      "Test Filter",
				"entity_id": "sensor.noisy_data",
				"filter":    "outlier",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "sensor.test_filter"},
		},
		{
			name: "create filter missing entity_id",
			args: map[string]any{
				"action": "create",
				"type":   "filter",
				"id":     "test_filter",
				"name":   "Test Filter",
				"filter": "outlier",
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name: "create filter missing filter",
			args: map[string]any{
				"action":    "create",
				"type":      "filter",
				"id":        "test_filter",
				"name":      "Test Filter",
				"entity_id": "sensor.noisy_data",
			},
			wantError:    true,
			wantContains: []string{"filter", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_Tod tests tod (Time of Day) helper creation.
func TestManageHelper_Tod(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create tod success",
			args: map[string]any{
				"action":      "create",
				"type":        "tod",
				"id":          "test_tod",
				"name":        "Test Time of Day",
				"after_time":  "06:00:00",
				"before_time": "22:00:00",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantContains: []string{"created", "binary_sensor.test_time_of_day"},
		},
		{
			name: "create tod missing after_time",
			args: map[string]any{
				"action":      "create",
				"type":        "tod",
				"id":          "test_tod",
				"name":        "Test Time of Day",
				"before_time": "22:00:00",
			},
			wantError:    true,
			wantContains: []string{"after_time", "required"},
		},
		{
			name: "create tod missing before_time",
			args: map[string]any{
				"action":     "create",
				"type":       "tod",
				"id":         "test_tod",
				"name":       "Test Time of Day",
				"after_time": "06:00:00",
			},
			wantError:    true,
			wantContains: []string{"before_time", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_GenericThermostat tests generic_thermostat helper creation.
func TestManageHelper_GenericThermostat(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create generic_thermostat success",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_thermostat",
				"id":                      "test_thermo",
				"name":                    "Test Thermostat",
				"heater_entity_id":        "switch.heater",
				"target_sensor_entity_id": "sensor.room_temp",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "temperature"},
					}, nil
				}
			},
			wantContains: []string{"created", "climate.test_thermo"},
		},
		{
			name: "create generic_thermostat missing heater_entity_id",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_thermostat",
				"id":                      "test_thermo",
				"name":                    "Test Thermostat",
				"target_sensor_entity_id": "sensor.room_temp",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "temperature"},
					}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"heater_entity_id", "required"},
		},
		{
			name: "create generic_thermostat missing target_sensor_entity_id",
			args: map[string]any{
				"action":           "create",
				"type":             "generic_thermostat",
				"id":               "test_thermo",
				"name":             "Test Thermostat",
				"heater_entity_id": "switch.heater",
			},
			wantError:    true,
			wantContains: []string{"target_sensor_entity_id", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_SwitchAsX tests switch_as_x helper creation.
func TestManageHelper_SwitchAsX(t *testing.T) {
	tests := []handlerTestCase{
		{
			// switch_as_x's entity_id cannot be predicted from name (#224),
			// so with no CreateHelperEntityFn override (default resolved id
			// ""), the create still succeeds but reports an unresolved
			// warning instead of a name-based guess like "light.test_switch".
			// See TestManageHelper_SwitchAsX_UsesRegistryResolvedEntityID
			// for the registry-resolved-id success path.
			name: "create switch_as_x as light",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch as Light",
				"entity_id":     "switch.outlet",
				"target_domain": "light",
			},
			wantContains:    []string{"created", "WARNING", "entity_id could not be confirmed"},
			wantNotContains: []string{"light.test_switch"},
		},
		{
			name: "create switch_as_x missing entity_id",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch",
				"target_domain": "light",
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name: "create switch_as_x missing target_domain",
			args: map[string]any{
				"action":    "create",
				"type":      "switch_as_x",
				"id":        "test_switch",
				"name":      "Test Switch",
				"entity_id": "switch.outlet",
			},
			wantError:    true,
			wantContains: []string{"target_domain", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_SwitchAsX_UsesRegistryResolvedEntityID is the handler-level
// regression test for #224: switch_as_x's real entity_id is derived by HA
// from the source switch, not from the tool's "name" argument, so the
// name-based prediction the handler falls back to is frequently wrong. When
// the client can resolve the real id via the entity registry, the handler
// must report that id instead of its own guess.
func TestManageHelper_SwitchAsX_UsesRegistryResolvedEntityID(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create switch_as_x reports the registry-resolved id, not the name-based guess",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch as Light",
				"entity_id":     "switch.outlet",
				"target_domain": "light",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperEntityFn = func(context.Context, homeassistant.HelperConfig) (string, error) {
					return "light.actual_wrapped_outlet", nil
				}
			},
			wantContains:    []string{"created", "light.actual_wrapped_outlet"},
			wantNotContains: []string{"light.test_switch"},
		},
		{
			// switch_as_x's entity_id cannot be predicted from name (#224) -
			// unlike every other Config Entry helper, an unresolved id must
			// never fall back to a caller-controlled guess like
			// "light.test_switch", since that guess could name an
			// unrelated, pre-existing entity. The create still succeeds
			// (the helper exists on HA's side) but is reported with a
			// warning and no entity_id, rather than a fabricated one.
			name: "create switch_as_x reports an unresolved warning instead of a name-based guess when resolution can't confirm an id",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch as Light",
				"entity_id":     "switch.outlet",
				"target_domain": "light",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperEntityFn = func(context.Context, homeassistant.HelperConfig) (string, error) {
					return "", nil
				}
			},
			wantContains:    []string{"created", "WARNING", "entity_id could not be confirmed"},
			wantNotContains: []string{"light.test_switch"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_SwitchAsX_IconUsesResolvedEntity kills mutation
// survivors on createConfigEntryHelper's icon guard (`hasIcon && icon !=
// ""`): a non-empty icon must trigger the entity-registry update using the
// already-resolved id, and an explicitly empty icon must skip it entirely.
func TestManageHelper_SwitchAsX_IconUsesResolvedEntity(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create switch_as_x with a non-empty icon sets it on the resolved entity",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch as Light",
				"entity_id":     "switch.outlet",
				"target_domain": "light",
				"icon":          "mdi:lightbulb",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperEntityFn = func(context.Context, homeassistant.HelperConfig) (string, error) {
					return "light.actual_wrapped_outlet", nil
				}
				m.UpdateEntityRegistryEntryFn = func(_ context.Context, entityID string, cfg homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
					if entityID != "light.actual_wrapped_outlet" || cfg.Icon == nil || *cfg.Icon != "mdi:lightbulb" {
						return nil, errors.New("unexpected icon update call")
					}
					return nil, errors.New("icon-update-called")
				}
			},
			wantError:    true,
			wantContains: []string{"icon-update-called"},
		},
		{
			name: "create switch_as_x with an explicitly empty icon never touches the entity registry",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch as Light",
				"entity_id":     "switch.outlet",
				"target_domain": "light",
				"icon":          "",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperEntityFn = func(context.Context, homeassistant.HelperConfig) (string, error) {
					return "light.actual_wrapped_outlet", nil
				}
				m.UpdateEntityRegistryEntryFn = func(context.Context, string, homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
					return nil, errors.New("icon update should not have been called for an empty icon")
				}
			},
			wantContains: []string{"created", "light.actual_wrapped_outlet"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_SwitchAsX_UnresolvedIconNeverWritesToGuessedID pins C2:
// when resolution can't confirm switch_as_x's real entity_id, a requested
// icon must never be written to the name-based guess - that guess
// (<target_domain>.<slugified name>) is caller-controlled and may name an
// unrelated, pre-existing entity. The create still succeeds with a warning;
// UpdateEntityRegistryEntry must never be called.
func TestManageHelper_SwitchAsX_UnresolvedIconNeverWritesToGuessedID(t *testing.T) {
	updateCalled := false

	tests := []handlerTestCase{
		{
			name: "create switch_as_x with icon and unresolved id skips the registry write entirely",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch as Light",
				"entity_id":     "switch.outlet",
				"target_domain": "light",
				"icon":          "mdi:skull",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperEntityFn = func(context.Context, homeassistant.HelperConfig) (string, error) {
					return "", nil
				}
				m.UpdateEntityRegistryEntryFn = func(context.Context, string, homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
					updateCalled = true
					return nil, nil
				}
			},
			wantContains:    []string{"created", "WARNING", "entity_id could not be confirmed", "icon not applied"},
			wantNotContains: []string{"light.test_switch"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)

	if updateCalled {
		t.Error("must never write an icon to a guessed switch_as_x entity_id")
	}
}

// TestManageHelper_Threshold_IconStillUsesPredictionWhenUnresolved is a
// regression guard: platforms other than switch_as_x (entityIDPredictable
// == true) must keep falling back to the name-based prediction when
// registry resolution can't confirm an id - only switch_as_x is unsafe to
// predict (#224).
func TestManageHelper_Threshold_IconStillUsesPredictionWhenUnresolved(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create threshold with icon and unresolved id falls back to the name-based prediction",
			args: map[string]any{
				"action":    "create",
				"type":      "threshold",
				"id":        "test_threshold",
				"name":      "My Threshold",
				"entity_id": "sensor.x",
				"upper":     "10",
				"icon":      "mdi:test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperEntityFn = func(context.Context, homeassistant.HelperConfig) (string, error) {
					return "", nil
				}
				m.UpdateEntityRegistryEntryFn = func(_ context.Context, entityID string, cfg homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
					if entityID != "binary_sensor.my_threshold" {
						t.Errorf("expected the icon update on the predicted id, got %q", entityID)
					}
					if cfg.Icon == nil || *cfg.Icon != "mdi:test" {
						t.Errorf("expected icon mdi:test, got %v", cfg.Icon)
					}
					return nil, nil
				}
			},
			wantContains:    []string{"created", "binary_sensor.my_threshold"},
			wantNotContains: []string{"WARNING"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestEntityIDPredictable pins the C2 deny-list: switch_as_x is the only
// helper platform whose entity_id cannot be derived from name.
func TestEntityIDPredictable(t *testing.T) {
	if entityIDPredictable(platformSwitchAsX) {
		t.Error("switch_as_x must be reported as unpredictable (#224)")
	}
	if !entityIDPredictable("threshold") {
		t.Error("threshold must be reported as predictable")
	}
}

// TestBuildGenericHygrostatConfig_DeviceClass pins that create forwards the
// caller's device_class and falls back to "humidifier", which HA requires.
func TestBuildGenericHygrostatConfig_DeviceClass(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    map[string]any
		want    string
		wantErr bool
	}{
		{name: "defaults to humidifier", args: map[string]any{}, want: "humidifier"},
		{name: "null defaults to humidifier", args: map[string]any{"device_class": nil}, want: "humidifier"},
		{name: "dehumidifier is kept", args: map[string]any{"device_class": "dehumidifier"}, want: "dehumidifier"},
		{name: "wrong type is an error", args: map[string]any{"device_class": true}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := map[string]any{}
			err := buildGenericHygrostatConfig(config, tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got := config["device_class"]; got != tt.want {
				t.Errorf("device_class = %v, want %q", got, tt.want)
			}
		})
	}
}

// TestGenericHygrostat_DeviceClassIsDocumented pins that the metadata behind
// the per-type field docs and the argument description both name device_class
// for generic_hygrostat.
func TestGenericHygrostat_DeviceClassIsDocumented(t *testing.T) {
	t.Parallel()

	if !slices.Contains(helperTypes[platformGenericHygrostat].optionalFields, "device_class") {
		t.Error("generic_hygrostat optionalFields must list device_class")
	}
	if !slices.Contains(updatableFieldNames(platformGenericHygrostat), "device_class") {
		t.Error("generic_hygrostat updatable fields must list device_class")
	}

	desc := NewConsolidatedHelperHandlers().manageHelperTool().InputSchema.Properties["device_class"].Description
	for _, want := range []string{"generic_hygrostat", "dehumidifier"} {
		if !strings.Contains(desc, want) {
			t.Errorf("device_class description must mention %q, got %q", want, desc)
		}
	}
}

// TestManageHelper_GenericHygrostat tests generic_hygrostat helper creation.
func TestManageHelper_GenericHygrostat(t *testing.T) {
	tests := []handlerTestCase{
		{
			name: "create generic_hygrostat success",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_hygrostat",
				"id":                      "test_hygro",
				"name":                    "Test Hygrostat",
				"humidifier_entity_id":    "switch.humidifier",
				"target_sensor_entity_id": "sensor.room_humidity",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
					return nil
				}
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "humidity"},
					}, nil
				}
			},
			wantContains: []string{"created", "humidifier.test_hygro"},
		},
		{
			name: "create generic_hygrostat missing humidifier_entity_id",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_hygrostat",
				"id":                      "test_hygro",
				"name":                    "Test Hygrostat",
				"target_sensor_entity_id": "sensor.room_humidity",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "humidity"},
					}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"humidifier_entity_id", "required"},
		},
		{
			name: "create generic_hygrostat missing target_sensor_entity_id",
			args: map[string]any{
				"action":               "create",
				"type":                 "generic_hygrostat",
				"id":                   "test_hygro",
				"name":                 "Test Hygrostat",
				"humidifier_entity_id": "switch.humidifier",
			},
			wantError:    true,
			wantContains: []string{"target_sensor_entity_id", "required"},
		},
	}

	handler := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, handler.handleManageHelper)
}

// TestManageHelper_ExtendedTypesMetadata verifies all extended types are registered in helperTypes.
func TestManageHelper_ExtendedTypesMetadata(t *testing.T) {
	extendedTypes := []string{
		"utility_meter", "min_max", "statistics", "trend",
		"random_sensor", "random_binary_sensor", "filter", "tod",
		"generic_thermostat", "switch_as_x", "generic_hygrostat",
	}

	for _, helperType := range extendedTypes {
		t.Run(helperType, func(t *testing.T) {
			meta, ok := helperTypes[helperType]
			require.True(t, ok, "Helper type %s not found in helperTypes map", helperType)
			assert.NotEmpty(t, meta.platform, "Platform should not be empty")
			assert.NotEmpty(t, meta.entityPrefix, "Entity prefix should not be empty")
			assert.NotEmpty(t, meta.validEntityDomains, "Valid entity domains should not be empty")
		})
	}
}

// TestManageHelper_ExtendedTypesConfigBuilders verifies all extended types have config builders.
func TestManageHelper_ExtendedTypesConfigBuilders(t *testing.T) {
	// Test that all extended types have registered config builders
	extendedTypes := []string{
		platformUtilityMeter, platformMinMax, platformStatistics, platformTrend,
		helperTypeRandomSensor, helperTypeRandomBinarySensor, platformFilter,
		platformTod, platformGenericThermostat, platformSwitchAsX, platformGenericHygrostat,
	}

	for _, helperType := range extendedTypes {
		t.Run(helperType, func(t *testing.T) {
			builder, ok := helperConfigBuilders[helperType]
			require.True(t, ok, "Config builder not found for %s", helperType)
			assert.NotNil(t, builder, "Config builder should not be nil")

			// Test that builder can be called without panic
			config := make(map[string]any)
			args := make(map[string]any)
			err := builder(config, args)
			assert.NoError(t, err, "Builder should not error on empty args")
		})
	}
}

// TestManageHelper_ExtendedSchemaProperties verifies extended schema properties are present.
func TestManageHelper_ExtendedSchemaProperties(t *testing.T) {
	handlers := NewConsolidatedHelperHandlers()
	tool := handlers.manageHelperTool()

	// Check for some key extended properties
	extendedProps := []string{
		"source", "cycle", "entity_ids", "state_characteristic",
		"after_time", "before_time", "heater_entity_id", "target_sensor_entity_id",
		"target_domain", "humidifier_entity_id",
	}

	for _, prop := range extendedProps {
		t.Run(prop, func(t *testing.T) {
			schema, ok := tool.InputSchema.Properties[prop]
			assert.True(t, ok, "Property %s should be in schema", prop)
			assert.NotEmpty(t, schema.Type, "Property %s should have a type", prop)
		})
	}
}
