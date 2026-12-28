package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// TestManageHelper_Create_SourceDomainMismatch asserts that manage_helper
// create fails fast with an actionable message when the source entity
// referenced by a domain-restricted Config Entry helper (utility_meter,
// statistics, trend, filter, generic_thermostat, switch_as_x,
// generic_hygrostat) has the wrong domain, instead of surfacing HA's opaque
// config-entry-flow validation error. Types with no source-domain
// constraint must remain unaffected.
func TestManageHelper_Create_SourceDomainMismatch(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "utility_meter with input_number source rejected",
			args: map[string]any{
				"action": "create",
				"type":   "utility_meter",
				"id":     "test_meter",
				"name":   "Test Utility Meter",
				"source": "input_number.x",
			},
			wantError:    true,
			wantContains: []string{"requires a sensor", "template_sensor"},
		},
		{
			name: "switch_as_x with input_boolean entity_id rejected",
			args: map[string]any{
				"action":        "create",
				"type":          "switch_as_x",
				"id":            "test_switch",
				"name":          "Test Switch",
				"entity_id":     "input_boolean.x",
				"target_domain": "light",
			},
			wantError:       true,
			wantContains:    []string{"requires a switch", "Template → Switch"},
			wantNotContains: []string{`manage_helper(action="create", type="template_switch"`},
		},
		{
			name: "utility_meter with sensor source proceeds unaffected",
			args: map[string]any{
				"action": "create",
				"type":   "utility_meter",
				"id":     "test_meter",
				"name":   "Test Utility Meter",
				"source": "sensor.x",
			},
			wantError:    false,
			wantContains: []string{"created", "sensor.test_utility_meter"},
		},
		{
			name: "malformed source entity_id omits the wrapper recipe",
			args: map[string]any{
				"action": "create",
				"type":   "utility_meter",
				"id":     "test_meter",
				"name":   "Test Utility Meter",
				"source": "input_number.x') }}{{ 7*7 }}",
			},
			wantError:       true,
			wantContains:    []string{"requires a sensor"},
			wantNotContains: []string{"Wrap it first", "{{ states("},
		},
		{
			name: "unconstrained type with any entity_id domain unaffected",
			args: map[string]any{
				"action":    "create",
				"type":      "threshold",
				"id":        "temp_high",
				"name":      "Temperature High",
				"entity_id": "input_boolean.x",
				"upper":     float64(25),
			},
			wantError:    false,
			wantContains: []string{"binary_sensor.temperature_high", "created"},
		},
		{
			name: "generic_thermostat with sensor target lacking temperature device_class rejected",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_thermostat",
				"id":                      "test_thermostat",
				"name":                    "Test Thermostat",
				"heater_entity_id":        "switch.heater",
				"target_sensor_entity_id": "sensor.humidity_sensor",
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
			wantContains: []string{"requires a sensor", "device_class", "temperature", "Wrap it first"},
		},
		{
			name: "generic_thermostat with sensor target carrying temperature device_class proceeds",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_thermostat",
				"id":                      "test_thermostat",
				"name":                    "Test Thermostat",
				"heater_entity_id":        "switch.heater",
				"target_sensor_entity_id": "sensor.temp_sensor",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "temperature"},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
		{
			name: "generic_thermostat with fan heater unaffected by widened domain",
			args: map[string]any{
				"action":                  "create",
				"type":                    "generic_thermostat",
				"id":                      "test_thermostat",
				"name":                    "Test Thermostat",
				"heater_entity_id":        "fan.heater",
				"target_sensor_entity_id": "sensor.temp_sensor",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "temperature"},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestManageHelper_Update_SourceDomainMismatch verifies that update, not just
// create, rejects a source-entity domain mismatch for domain-constrained
// Config Entry helpers. On update, ParseHelperEntityID only recovers the
// entity DOMAIN (e.g. "sensor" for a statistics helper) - not the helper
// type - so the check must resolve the real integration platform via the
// entity registry's Platform field instead of a helperTypes map lookup.
//
// Only utility_meter/generic_thermostat/generic_hygrostat are exercised
// here, not statistics/trend/filter/switch_as_x: those four types constrain
// a field literally named "entity_id", which on update IS the tool's own
// "which helper are we updating" identifier (handleUpdate reads args
// ["entity_id"] for that) and is never forwarded to HA as a config value
// (see AGENTS.md's buildConfigEntryUpdateConfig gotcha) - so there is no
// caller-suppliable value to validate for those four on update.
func TestManageHelper_Update_SourceDomainMismatch(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "utility_meter update with input_number source rejected",
			args: map[string]any{
				"action":    "update",
				"entity_id": "sensor.my_meter",
				"source":    "input_number.x",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.my_meter", Platform: "utility_meter", ConfigEntryID: "config123"},
					}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"requires a sensor"},
		},
		{
			name: "generic_thermostat update with input_boolean heater_entity_id rejected",
			args: map[string]any{
				"action":           "update",
				"entity_id":        "climate.my_thermostat",
				"heater_entity_id": "input_boolean.x",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "climate.my_thermostat", Platform: "generic_thermostat", ConfigEntryID: "config123"},
					}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"requires a switch"},
		},
		{
			name: "utility_meter update with sensor source proceeds unaffected",
			args: map[string]any{
				"action":    "update",
				"entity_id": "sensor.my_meter",
				"source":    "sensor.x",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.my_meter", Platform: "utility_meter", ConfigEntryID: "config123"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated"},
		},
		{
			// checkHelperOnlyDomain (sensor is a guarded domain since issue #334)
			// runs first and hard-fails; the degrade-to-unchecked behavior of
			// checkUpdateSourceEntityDomain itself is pinned directly in
			// TestCheckUpdateSourceEntityDomain_RegistryFetchFailureDegrades.
			name: "registry lookup failure hard-fails at the helper-only guard",
			args: map[string]any{
				"action":    "update",
				"entity_id": "sensor.my_meter",
				"source":    "input_number.x",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return nil, errors.New("registry unavailable")
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return errors.New("UpdateHelper must not be called when the entity can't be verified as a helper")
				}
			},
			wantError:    true,
			wantContains: []string{"entity registry fetch failed"},
		},
		{
			name: "generic_thermostat update with wrong device_class target_sensor_entity_id rejected",
			args: map[string]any{
				"action":                  "update",
				"entity_id":               "climate.my_thermostat",
				"target_sensor_entity_id": "sensor.humidity_sensor",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "climate.my_thermostat", Platform: "generic_thermostat", ConfigEntryID: "config123"},
					}, nil
				}
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "humidity"},
					}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"requires a sensor", "device_class", "temperature"},
		},
		{
			name: "generic_thermostat update with correct device_class target_sensor_entity_id proceeds",
			args: map[string]any{
				"action":                  "update",
				"entity_id":               "climate.my_thermostat",
				"target_sensor_entity_id": "sensor.temp_sensor",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "climate.my_thermostat", Platform: "generic_thermostat", ConfigEntryID: "config123"},
					}, nil
				}
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						Attributes: map[string]any{"device_class": "temperature"},
					}, nil
				}
				m.UpdateHelperFn = func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"updated"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestCheckUpdateSourceEntityDomain_SkipsRegistryFetchWithoutConstrainedField
// guards the W3 perf fix: checkUpdateSourceEntityDomain must not fetch the
// entity registry at all when the update args touch none of the fields any
// source constraint could apply to - checkSourceEntityDomain would return
// nil anyway in that case (every constraint `continue`s past an absent
// field), so paying for a registry fetch to reach the same nil answer is
// pure waste, doubled up with the second, uncached fetch
// HybridClient.UpdateHelper performs right after via c.ws.GetEntityRegistry.
func TestCheckUpdateSourceEntityDomain_SkipsRegistryFetchWithoutConstrainedField(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			t.Fatal("GetEntityRegistry should not be called when args has no source-constrained field")
			return nil, nil
		},
	}

	err := checkUpdateSourceEntityDomain(context.Background(), client, "input_number.x", map[string]any{
		"name": "New Name",
		"min":  0.0,
		"max":  100.0,
	})
	if err != nil {
		t.Errorf("checkUpdateSourceEntityDomain() = %v, want nil", err)
	}
}

// TestCheckUpdateSourceEntityDomain_FetchesRegistryWithConstrainedField is
// the mirror of the skip test above: a constrained field present in args
// must still trigger the registry fetch and the real validation.
func TestCheckUpdateSourceEntityDomain_FetchesRegistryWithConstrainedField(t *testing.T) {
	t.Parallel()

	fetched := false
	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			fetched = true
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.my_meter", Platform: "utility_meter", ConfigEntryID: "config123"},
			}, nil
		},
	}

	err := checkUpdateSourceEntityDomain(context.Background(), client, "sensor.my_meter", map[string]any{
		"source": "input_number.x",
	})
	if !fetched {
		t.Error("GetEntityRegistry should be called when args has a source-constrained field")
	}
	if err == nil {
		t.Error("checkUpdateSourceEntityDomain() = nil, want a domain-mismatch error")
	}
}

// TestCheckUpdateSourceEntityDomain_RegistryFetchFailureDegrades pins
// checkUpdateSourceEntityDomain's own convention (a registry lookup failure
// skips the validation instead of blocking the edit), independent of
// checkHelperOnlyDomain's stricter hard-fail that runs before it in
// handleUpdate.
func TestCheckUpdateSourceEntityDomain_RegistryFetchFailureDegrades(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, errors.New("registry unavailable")
		},
	}

	err := checkUpdateSourceEntityDomain(context.Background(), client, "sensor.my_meter", map[string]any{
		"source": "input_number.x",
	})
	if err != nil {
		t.Errorf("checkUpdateSourceEntityDomain() = %v, want nil (degrades to unchecked)", err)
	}
}

// TestBuildConfigEntryUpdateConfig_MinMaxTypeGatedByPlatform is the
// regression test for W1: addExtendedConfigEntryFields must not forward
// min_max_type into config["type"] unless the caller has been verified to
// target an actual min_max helper. It's a one-size-fits-all builder shared
// by every config-entry platform (template, threshold, sensor-domain group,
// statistics, ...), so an unconditional write here would let min_max_type
// leak into e.g. a sensor group's update and silently change its
// aggregation type - HA's group CONF_TYPE enum is a superset of min_max's,
// so the write would validate and succeed with no error anywhere.
func TestBuildConfigEntryUpdateConfig_MinMaxTypeGatedByPlatform(t *testing.T) {
	t.Parallel()

	args := map[string]any{"min_max_type": "max"}

	notMinMax, err := buildConfigEntryUpdateConfig(configEntryUpdateContext{entityDomain: "sensor", minMaxPlatform: "group"}, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, present := notMinMax["type"]; present {
		t.Errorf(`buildConfigEntryUpdateConfig("sensor", "group", ...) wrote config["type"] = %v, want absent - min_max_type must not leak into a non-min_max platform's update`, notMinMax["type"])
	}

	isMinMax, err := buildConfigEntryUpdateConfig(configEntryUpdateContext{entityDomain: "sensor", minMaxPlatform: platformMinMax}, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := isMinMax["type"]; got != "max" {
		t.Errorf(`buildConfigEntryUpdateConfig("sensor", %q, ...) config["type"] = %v, want "max"`, platformMinMax, got)
	}
}

// TestManageHelper_Update_MinMaxTypeRejectedForNonMinMaxHelper covers the
// handler-level half of W1: min_max_type on an update targeting a
// non-min_max config-entry helper (here, a sensor-domain group) must be
// rejected with an actionable error, not silently applied.
func TestManageHelper_Update_MinMaxTypeRejectedForNonMinMaxHelper(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.my_group", Platform: "group", ConfigEntryID: "config123"},
			}, nil
		},
		UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
			t.Fatal("UpdateHelper should not be called when min_max_type targets a non-min_max helper")
			return nil
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":       "update",
		"entity_id":    "sensor.my_group",
		"min_max_type": "max",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected an error result for min_max_type on a non-min_max helper")
	}
	if msg := result.Content[0].Text; !strings.Contains(msg, "min_max_type") || !strings.Contains(msg, "group") {
		t.Errorf("error message = %q, want it to name both min_max_type and the actual helper type (group)", msg)
	}
}

// TestManageHelper_Update_MinMaxTypeHardFailsOnRegistryFetchError guards
// against the degraded-skip convention used elsewhere (e.g.
// checkUpdateSourceEntityDomain): unlike a validation, silently dropping
// min_max_type on a registry fetch failure would report the update as
// successful while discarding the field the caller asked to change.
func TestManageHelper_Update_MinMaxTypeHardFailsOnRegistryFetchError(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, fmt.Errorf("registry unavailable")
		},
		UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
			t.Fatal("UpdateHelper should not be called when the registry fetch needed to verify min_max_type fails")
			return nil
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":       "update",
		"entity_id":    "sensor.my_min_max",
		"min_max_type": "max",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected an error result when the registry fetch fails")
	}
}

// TestUpdatableSourceEntities_ExcludesEntityIDField guards the collision
// checkUpdateSourceEntityDomain must avoid: a sourceEntityConstraint whose
// field is "entity_id" is, on update, the tool's own "which helper is being
// updated" identifier (handleUpdate reads args["entity_id"] for that) - not
// a caller-suppliable source value - so it must never be validated against
// on the update path. Exercised directly (rather than through the handler)
// to isolate updatableSourceEntities' own filtering from the rest of
// handleUpdate's pipeline (checkHelperOnlyDomain, meta lookup, ...) that a
// full handler-level test would also have to set up. switch_as_x's real
// target domains (cover/fan/light/lock/siren/valve) ARE in HelperPlatforms
// as of issue #206 (added there for the 15 template_* subtypes, which
// share several of the same domains), so a handler-level test reaching
// this case via ParseHelperEntityID is possible today - see
// TestManageHelper_Update_RejectsNonHelperEntityInWidenedDomain and its
// siblings for that path.
func TestUpdatableSourceEntities_ExcludesEntityIDField(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		constraint []sourceEntityConstraint
		wantEmpty  bool
	}{
		{
			name:       "entity_id-only constraint (switch_as_x, statistics, trend, filter) filtered to empty",
			constraint: helperTypes["switch_as_x"].sourceEntities,
			wantEmpty:  true,
		},
		{
			name:       "source field (utility_meter) survives unfiltered",
			constraint: helperTypes["utility_meter"].sourceEntities,
			wantEmpty:  false,
		},
		{
			name:       "mixed constraints (generic_thermostat) keep the non-entity_id field only",
			constraint: helperTypes["generic_thermostat"].sourceEntities,
			wantEmpty:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := updatableSourceEntities(tt.constraint)
			if tt.wantEmpty && len(got) != 0 {
				t.Errorf("updatableSourceEntities(%+v) = %+v, want empty", tt.constraint, got)
			}
			if !tt.wantEmpty && len(got) == 0 {
				t.Errorf("updatableSourceEntities(%+v) = empty, want at least one constraint", tt.constraint)
			}
			for _, c := range got {
				if c.field == attrEntityID {
					t.Errorf("updatableSourceEntities leaked an %q-field constraint: %+v", attrEntityID, c)
				}
			}
		})
	}
}

// TestManageHelper_Update_RejectsNonHelperEntityInWidenedDomain is the
// regression test for the finding this fixes: HelperPlatforms gained 16
// entity domains for issue #206's 15 template_* subtypes and switch_as_x's
// siren/valve targets (helper_common.go), but ParseHelperEntityID matches
// on domain alone - it can't distinguish a template helper's
// "light.my_template" from a real integration's "light.hue_office". Before
// checkHelperOnlyDomain, handleUpdate had no other gate: it would call
// client.UpdateHelper on the real entity, and HybridClient.UpdateHelper
// routes ANY entity with a non-empty config_entry_id (which every real
// integration entity has) to an Options Flow submission against that
// entity's own config entry - silently editing/reloading a real
// integration instead of a helper.
func TestManageHelper_Update_RejectsNonHelperEntityInWidenedDomain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		entityID string
		platform string
	}{
		{name: "real Hue light", entityID: "light.hue_office", platform: "hue"},
		{name: "real Zigbee switch", entityID: "switch.zigbee_plug", platform: "mqtt"},
		{name: "real Z-Wave cover", entityID: "cover.garage_door", platform: "zwave_js"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{
				GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: tt.entityID, Platform: tt.platform, ConfigEntryID: "real_config_entry"},
					}, nil
				},
				UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
					t.Fatal("UpdateHelper should not be called for an entity that isn't a helper")
					return nil
				},
			}

			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(context.Background(), client, map[string]any{
				"action":    "update",
				"entity_id": tt.entityID,
				"name":      "renamed",
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !result.IsError {
				t.Fatalf("expected update on %s (platform %q) to be rejected", tt.entityID, tt.platform)
			}
			text := result.Content[0].Text
			if !strings.Contains(text, tt.platform) {
				t.Errorf("error message = %q, want it to name the owning platform %q", text, tt.platform)
			}
		})
	}
}

// TestManageHelper_Update_AllowsHelperEntityInWidenedDomain is the
// positive-path complement of the rejection test above: a genuine
// template_* subtype or switch_as_x helper entity in one of the newly
// widened domains must still update successfully.
func TestManageHelper_Update_AllowsHelperEntityInWidenedDomain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		entityID string
		platform string
	}{
		{name: "template_light helper", entityID: "light.my_template", platform: platformTemplate},
		{name: "switch_as_x helper", entityID: "cover.my_switch_as_x", platform: platformSwitchAsX},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{
				GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: tt.entityID, Platform: tt.platform, ConfigEntryID: "helper_config_entry"},
					}, nil
				},
				UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
					return nil
				},
			}

			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(context.Background(), client, map[string]any{
				"action":    "update",
				"entity_id": tt.entityID,
				"icon":      "mdi:test",
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.IsError {
				t.Fatalf("expected update on genuine helper %s (platform %q) to succeed, got: %s", tt.entityID, tt.platform, result.Content[0].Text)
			}
		})
	}
}

// TestManageHelper_Update_WidenedDomainHardFailsOnRegistryFetchError pins
// checkHelperOnlyDomain's hard-fail convention (unlike
// checkUpdateSourceEntityDomain's degrade-to-unchecked): degrading here
// would silently readmit the exact gap this check closes.
func TestManageHelper_Update_WidenedDomainHardFailsOnRegistryFetchError(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, fmt.Errorf("registry unavailable")
		},
		UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
			t.Fatal("UpdateHelper should not be called when the registry fetch needed to verify the entity is a helper fails")
			return nil
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "update",
		"entity_id": "light.my_template",
		"name":      "renamed",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected an error result when the registry fetch fails")
	}
}

// TestManageHelper_Update_WidenedDomainHardFailsWhenEntityNotInRegistry
// covers the other checkHelperOnlyDomain failure path: a well-formed
// entity_id in a widened domain that the registry simply doesn't know
// about must not be treated as "not a helper, so skip the check" - that
// would be indistinguishable from a caller successfully bypassing it.
func TestManageHelper_Update_WidenedDomainHardFailsWhenEntityNotInRegistry(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{}, nil
		},
		UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
			t.Fatal("UpdateHelper should not be called for an entity absent from the registry")
			return nil
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "update",
		"entity_id": "light.mystery",
		"name":      "renamed",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected an error result when the entity isn't found in the registry")
	}
}

// TestManageHelper_Delete_RejectsNonHelperEntityInWidenedDomain is
// handleDelete's mirror of TestManageHelper_Update_RejectsNonHelperEntityInWidenedDomain
// (W4 of the issue #206 review): handleDelete had no checkHelperOnlyDomain
// call at all, so DeleteHelper - which routes any entity carrying a
// config_entry_id to DeleteConfigEntry - would delete a real integration's
// whole config entry (not just the one entity) for a same-domain, non-helper
// target like light.hue_office.
func TestManageHelper_Delete_RejectsNonHelperEntityInWidenedDomain(t *testing.T) {
	t.Parallel()

	entityID := "light.hue_office"
	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: entityID, Platform: "hue", ConfigEntryID: "real_config_entry"},
			}, nil
		},
		DeleteHelperFn: func(context.Context, string) error {
			t.Fatal("DeleteHelper should not be called for an entity that isn't a helper")
			return nil
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "delete",
		"entity_id": entityID,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatalf("expected delete on %s (platform \"hue\") to be rejected", entityID)
	}
	if !strings.Contains(result.Content[0].Text, "hue") {
		t.Errorf("error message = %q, want it to name the owning platform %q", result.Content[0].Text, "hue")
	}
}

// TestManageHelper_Delete_AllowsHelperEntityInWidenedDomain is the
// positive-path complement: a genuine template_* subtype helper entity in
// a newly widened domain must still delete successfully.
func TestManageHelper_Delete_AllowsHelperEntityInWidenedDomain(t *testing.T) {
	t.Parallel()

	entityID := "light.my_template"
	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: entityID, Platform: platformTemplate, ConfigEntryID: "helper_config_entry"},
			}, nil
		},
		DeleteHelperFn: func(context.Context, string) error {
			return nil
		},
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, homeassistant.ErrEntityNotFound
		},
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":    "delete",
		"entity_id": entityID,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected delete on genuine helper %s to succeed, got: %s", entityID, result.Content[0].Text)
	}
}

// helperRegistryFn returns a GetEntityRegistryFn serving a single config-entry
// backed entity of the given platform, enough to satisfy checkHelperOnlyDomain
// in tests that exercise update/delete on a guarded-domain helper entity.
func helperRegistryFn(entityID, platform string) func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	return func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{
			{EntityID: entityID, Platform: platform, ConfigEntryID: "helper_config_entry"},
		}, nil
	}
}

// sharedHelperDomainCases pairs each of the five entity domains that helpers
// share with real integrations (issue #334) with a representative real
// integration platform that must be rejected and one genuine helper platform
// that must still be accepted.
var sharedHelperDomainCases = []struct {
	domain         string
	realEntityID   string
	realPlatform   string
	helperEntityID string
	helperPlatform string
}{
	{"sensor", "sensor.hue_temperature", "hue", "sensor.my_template", platformTemplate},
	{"binary_sensor", "binary_sensor.hue_motion", "hue", "binary_sensor.my_threshold", "threshold"},
	{"climate", "climate.living_room_hvac", "daikin", "climate.my_thermostat", platformGenericThermostat},
	{"humidifier", "humidifier.bedroom", "tuya", "humidifier.my_hygrostat", platformGenericHygrostat},
	{"select", "select.zigbee_mode", "mqtt", "select.my_template_select", platformTemplate},
}

// TestManageHelper_UpdateDelete_RejectsNonHelperEntityInSharedDomain is the
// regression test for issue #334: sensor/binary_sensor/climate/humidifier/
// select were left out of checkHelperOnlyDomain, so DeleteHelper deleted the
// real integration's whole config entry and UpdateHelper submitted an Options
// Flow against it. Neither write may be issued for a non-helper platform.
func TestManageHelper_UpdateDelete_RejectsNonHelperEntityInSharedDomain(t *testing.T) {
	t.Parallel()

	for _, tt := range sharedHelperDomainCases {
		for _, action := range []string{"update", "delete"} {
			t.Run(tt.domain+"/"+action, func(t *testing.T) {
				t.Parallel()

				client := &UniversalMockClient{
					GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return []homeassistant.EntityRegistryEntry{
							{EntityID: tt.realEntityID, Platform: tt.realPlatform, ConfigEntryID: "real_config_entry"},
						}, nil
					},
					UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
						t.Fatal("UpdateHelper must not be called for an entity that isn't a helper")
						return nil
					},
					DeleteHelperFn: func(context.Context, string) error {
						t.Fatal("DeleteHelper must not be called for an entity that isn't a helper")
						return nil
					},
				}

				result, err := NewConsolidatedHelperHandlers().handleManageHelper(context.Background(), client, map[string]any{
					"action":    action,
					"entity_id": tt.realEntityID,
					"name":      "renamed",
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !result.IsError {
					t.Fatalf("expected %s on %s (platform %q) to be rejected", action, tt.realEntityID, tt.realPlatform)
				}
				if !strings.Contains(result.Content[0].Text, tt.realPlatform) {
					t.Errorf("error message = %q, want it to name the owning platform %q", result.Content[0].Text, tt.realPlatform)
				}
			})
		}
	}
}

// TestManageHelper_UpdateDelete_AllowsHelperEntityInSharedDomain is the
// positive-path complement: genuine helpers in the five shared domains still
// update and delete.
func TestManageHelper_UpdateDelete_AllowsHelperEntityInSharedDomain(t *testing.T) {
	t.Parallel()

	for _, tt := range sharedHelperDomainCases {
		for _, action := range []string{"update", "delete"} {
			t.Run(tt.domain+"/"+action, func(t *testing.T) {
				t.Parallel()

				var written bool
				client := &UniversalMockClient{
					GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return []homeassistant.EntityRegistryEntry{
							{EntityID: tt.helperEntityID, Platform: tt.helperPlatform, ConfigEntryID: "helper_config_entry"},
						}, nil
					},
					UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
						written = true
						return nil
					},
					DeleteHelperFn: func(context.Context, string) error {
						written = true
						return nil
					},
					GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
						return nil, homeassistant.ErrEntityNotFound
					},
				}

				result, err := NewConsolidatedHelperHandlers().handleManageHelper(context.Background(), client, map[string]any{
					"action":    action,
					"entity_id": tt.helperEntityID,
					"icon":      "mdi:test",
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if result.IsError {
					t.Fatalf("expected %s on genuine helper %s (platform %q) to succeed, got: %s",
						action, tt.helperEntityID, tt.helperPlatform, result.Content[0].Text)
				}
				if !written {
					t.Errorf("expected %s to reach the client write call", action)
				}
			})
		}
	}
}

// configEntryGroupHelperCases pairs each entity domain the config-entry "group"
// helper can create entities in (entityDomainToGroupType in
// internal/homeassistant/hybrid_client.go; the issue #345 domains light, cover,
// fan and lock and the issue #350 domain switch on top of
// sensor/binary_sensor) with a real integration's entity
// in that domain that must still be rejected.
var configEntryGroupHelperCases = []struct {
	groupEntityID string
	realEntityID  string
	realPlatform  string
}{
	{"sensor.my_group", "sensor.hue_temperature", "hue"},
	{"binary_sensor.my_group", "binary_sensor.hue_motion", "hue"},
	{"light.my_group", "light.hue_office", "hue"},
	{"cover.my_group", "cover.garage_door", "somfy"},
	{"fan.my_group", "fan.bedroom_fan", "tuya"},
	{"lock.my_group", "lock.front_door", "nuki"},
	{"switch.my_group", "switch.zigbee_plug", "zha"},
}

// TestManageHelper_UpdateDelete_RejectsNonHelperEntityInConfigEntryGroupDomain
// is the negative complement: allowing the config-entry group platform in
// light/cover/fan/lock/switch must not let a real integration's entity in the same
// domain through, and no write call may be issued for it.
func TestManageHelper_UpdateDelete_RejectsNonHelperEntityInConfigEntryGroupDomain(t *testing.T) {
	t.Parallel()

	for _, tc := range configEntryGroupHelperCases {
		for _, action := range []string{"update", "delete"} {
			t.Run(tc.realEntityID+"/"+action, func(t *testing.T) {
				t.Parallel()

				client := &UniversalMockClient{
					GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return []homeassistant.EntityRegistryEntry{
							{EntityID: tc.realEntityID, Platform: tc.realPlatform, ConfigEntryID: "real_config_entry"},
						}, nil
					},
					UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
						t.Fatal("UpdateHelper must not be called for an entity that isn't a helper")
						return nil
					},
					DeleteHelperFn: func(context.Context, string) error {
						t.Fatal("DeleteHelper must not be called for an entity that isn't a helper")
						return nil
					},
				}

				result, err := NewConsolidatedHelperHandlers().handleManageHelper(context.Background(), client, map[string]any{
					"action":    action,
					"entity_id": tc.realEntityID,
					"name":      "renamed",
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !result.IsError {
					t.Fatalf("expected %s on %s (platform %q) to be rejected", action, tc.realEntityID, tc.realPlatform)
				}
				if !strings.Contains(result.Content[0].Text, tc.realPlatform) {
					t.Errorf("error message = %q, want it to name the owning platform %q", result.Content[0].Text, tc.realPlatform)
				}
			})
		}
	}
}

// TestManageHelper_UpdateDelete_AllowsConfigEntryGroupHelper pins that the
// config-entry "group" helper (sensor, binary_sensor, light, cover, fan, lock
// and switch groups) stays manageable: helperTypes["group"] only declares the "group"
// entity domain, so the platform has to be allowed for these domains
// explicitly (issue #345 for light/cover/fan/lock, issue #350 for switch).
func TestManageHelper_UpdateDelete_AllowsConfigEntryGroupHelper(t *testing.T) {
	t.Parallel()

	for _, tc := range configEntryGroupHelperCases {
		entityID := tc.groupEntityID
		for _, action := range []string{"update", "delete"} {
			t.Run(entityID+"/"+action, func(t *testing.T) {
				t.Parallel()

				client := &UniversalMockClient{
					GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return []homeassistant.EntityRegistryEntry{
							{EntityID: entityID, Platform: platformGroup, ConfigEntryID: "group_config_entry"},
						}, nil
					},
					UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error { return nil },
					DeleteHelperFn: func(context.Context, string) error { return nil },
					GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
						return nil, homeassistant.ErrEntityNotFound
					},
				}

				result, err := NewConsolidatedHelperHandlers().handleManageHelper(context.Background(), client, map[string]any{
					"action":    action,
					"entity_id": entityID,
					"icon":      "mdi:test",
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if result.IsError {
					t.Fatalf("expected %s on config-entry group %s to succeed, got: %s", action, entityID, result.Content[0].Text)
				}
			})
		}
	}
}

// TestConfigEntryGroupDomains_CoverEveryGuardedGroupType pins that every entity
// domain the config-entry group helper can create (homeassistant.GroupEntityDomains,
// derived from entityDomainToGroupType) that checkHelperOnlyDomain guards is
// allowed for the group platform, so a new group type cannot be rejected as
// "not a helper entity" again (issues #345, #350).
func TestConfigEntryGroupDomains_CoverEveryGuardedGroupType(t *testing.T) {
	t.Parallel()

	for _, domain := range homeassistant.GroupEntityDomains() {
		if !guardedHelperDomains[domain] {
			continue
		}
		if !helperPlatformsByDomain[domain][platformGroup] {
			t.Errorf("group type %q is guarded by checkHelperOnlyDomain but missing from configEntryGroupDomains", domain)
		}
	}
}

// TestManageHelper_UpdateDelete_SharedDomainHardFailsWithoutRegistryEntry
// extends checkHelperOnlyDomain's hard-fail convention to the shared domains:
// a registry fetch error or an unknown entity must not degrade to an
// unchecked write.
func TestManageHelper_UpdateDelete_SharedDomainHardFailsWithoutRegistryEntry(t *testing.T) {
	t.Parallel()

	registries := map[string]func(context.Context) ([]homeassistant.EntityRegistryEntry, error){
		"fetch error": func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, fmt.Errorf("registry unavailable")
		},
		"entity not in registry": func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{}, nil
		},
	}

	for regName, registryFn := range registries {
		for _, action := range []string{"update", "delete"} {
			t.Run(regName+"/"+action, func(t *testing.T) {
				t.Parallel()

				client := &UniversalMockClient{
					GetEntityRegistryFn: registryFn,
					UpdateHelperFn: func(context.Context, string, homeassistant.HelperConfig) error {
						t.Fatal("UpdateHelper must not be called when the entity can't be verified as a helper")
						return nil
					},
					DeleteHelperFn: func(context.Context, string) error {
						t.Fatal("DeleteHelper must not be called when the entity can't be verified as a helper")
						return nil
					},
				}

				result, err := NewConsolidatedHelperHandlers().handleManageHelper(context.Background(), client, map[string]any{
					"action":    action,
					"entity_id": "sensor.mystery",
					"name":      "renamed",
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !result.IsError {
					t.Fatalf("expected %s to hard-fail when the entity can't be verified", action)
				}
			})
		}
	}
}

// TestGuardedHelperDomains_PartitionsHelperEntityDomains pins the split
// between domains checkHelperOnlyDomain gates and the WS-managed domains it
// leaves alone: every helperTypes entity domain is exactly one of the two, and
// the five shared domains of issue #334 are on the guarded side.
func TestGuardedHelperDomains_PartitionsHelperEntityDomains(t *testing.T) {
	t.Parallel()

	for domain := range helperEntityDomains {
		if guardedHelperDomains[domain] == unguardedHelperDomains[domain] {
			t.Errorf("domain %q: guarded=%v unguarded=%v, want exactly one", domain,
				guardedHelperDomains[domain], unguardedHelperDomains[domain])
		}
	}
	for _, domain := range []string{"sensor", "binary_sensor", "climate", "humidifier", "select"} {
		if !guardedHelperDomains[domain] {
			t.Errorf("shared domain %q must be guarded", domain)
		}
	}
}

// TestWrapperRecipeFor_RejectsInjectionPayloads pins the security guard on
// wrapperRecipeFor: it interpolates a caller-supplied entity_id unescaped
// into a Jinja template string inside a ready-to-run, copy-pasteable
// manage_helper(...) call. That's currently safe only because
// ValidateEntityID's entityIDPattern (validation.go) admits no quotes or
// braces - a control that lives in a different file, serves many unrelated
// callers, and has no test tying it to this specific sink. If that pattern
// is ever loosened for some unrelated caller, this test is what catches
// wrapperRecipeFor turning into a live template-injection vector.
func TestWrapperRecipeFor_RejectsInjectionPayloads(t *testing.T) {
	t.Parallel()

	payloads := []string{
		`sensor.x') }}{{ states('secret`,
		`sensor.x'); import os; #`,
		`sensor.x"`,
		"Sensor.X",
		"no_dot",
		"",
		"sensor.",
		".x",
	}

	sensorConstraint := sourceEntityConstraint{field: attrEntityID, domains: []string{"sensor"}}

	for _, payload := range payloads {
		t.Run(payload, func(t *testing.T) {
			t.Parallel()
			if got := wrapperRecipeFor(sensorConstraint, payload); got != "" {
				t.Errorf("wrapperRecipeFor(%+v, %q) = %q, want empty string for a malformed/injection-shaped entity_id", sensorConstraint, payload, got)
			}
		})
	}
}
