package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestHybridClient_UpdateHelper_ConfigEntryRouting(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		entityID      string
		config        HelperConfig
		registryEntry []EntityRegistryEntry
		expectWS      bool
		expectREST    bool
	}{
		{
			name:     "config entry helper routes to options flow",
			entityID: "sensor.my_template",
			config:   HelperConfig{Platform: "template", Config: map[string]any{"state": "{{ 42 }}"}},
			registryEntry: []EntityRegistryEntry{
				{EntityID: "sensor.my_template", ConfigEntryID: "config123"},
			},
			expectWS:   false,
			expectREST: true,
		},
		{
			name:     "websocket helper uses websocket path",
			entityID: "counter.test",
			config:   HelperConfig{Platform: "counter", Config: map[string]any{"step": 1}},
			registryEntry: []EntityRegistryEntry{
				{EntityID: "counter.test", ConfigEntryID: ""},
			},
			expectWS:   true,
			expectREST: false,
		},
		{
			name:          "registry lookup failure falls back to websocket",
			entityID:      "input_boolean.test",
			config:        HelperConfig{Platform: "input_boolean", Config: map[string]any{}},
			registryEntry: nil, // Will cause GetEntityRegistry to fail
			expectWS:      true,
			expectREST:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wsCalled := false
			restCalled := false

			mockWS := &mockWSOperations{
				getEntityRegistryFunc: func(context.Context) ([]EntityRegistryEntry, error) {
					if tt.registryEntry == nil {
						return nil, fmt.Errorf("registry error")
					}
					return tt.registryEntry, nil
				},
				updateHelperFunc: func(context.Context, string, HelperConfig) error {
					wsCalled = true
					return nil
				},
				getConfigEntryFunc: func(context.Context, string) (*ConfigEntryFull, error) {
					return &ConfigEntryFull{EntryID: "config123", Domain: "template"}, nil
				},
			}

			mockREST := &mockRESTOperations{
				initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
					restCalled = true
					return &OptionsFlowResult{
						FlowID: "flow123",
						Type:   flowTypeForm,
						DataSchema: []OptionsFlowField{
							{Name: "state", Description: map[string]any{"suggested_value": "{{ old }}"}},
						},
					}, nil
				},
				submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
					return &OptionsFlowResult{Type: "create_entry"}, nil
				},
			}

			client := NewHybridClientWithInterfaces(mockWS, mockREST)
			err := client.UpdateHelper(context.Background(), tt.entityID, tt.config)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.expectWS && !wsCalled {
				t.Error("expected WebSocket UpdateHelper to be called, but it wasn't")
			}
			if !tt.expectWS && wsCalled {
				t.Error("WebSocket UpdateHelper was called unexpectedly")
			}
			if tt.expectREST && !restCalled {
				t.Error("expected REST Options Flow to be called, but it wasn't")
			}
			if !tt.expectREST && restCalled {
				t.Error("REST Options Flow was called unexpectedly")
			}
		})
	}
}

// TestUpdateHelperViaOptionsFlow_NameAppliedViaRegistry is a regression test
// for a bug where "name" was forwarded into the Options Flow submission like
// any other config field. Most config-entry helper types (min_max, filter,
// ...) declare no "name" field in their Options Flow schema at all, so the
// display name must be applied via the Entity Registry - the same place
// "icon" is already applied - not submitted as part of the flow.
func TestUpdateHelperViaOptionsFlow_NameAppliedViaRegistry(t *testing.T) {
	t.Parallel()

	var registryUpdateConfig EntityRegistryUpdateConfig
	registryUpdateCalled := false

	mockWS := &mockWSOperations{
		getStateFunc: func(context.Context, string) (*Entity, error) {
			return &Entity{EntityID: "sensor.my_min_max"}, nil
		},
		updateEntityRegistryEntryFunc: func(_ context.Context, entityID string, config EntityRegistryUpdateConfig) (*EntityRegistryEntry, error) {
			registryUpdateCalled = true
			registryUpdateConfig = config
			if entityID != "sensor.my_min_max" {
				t.Errorf("got entityID %q, want sensor.my_min_max", entityID)
			}
			return nil, nil
		},
	}

	var submittedData map[string]any
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow123",
				Type:   "form",
				DataSchema: []OptionsFlowField{
					{Name: "round_digits", Description: map[string]any{"suggested_value": 2.0}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			submittedData = data
			return &OptionsFlowResult{Type: "create_entry"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "sensor.my_min_max", "config123", HelperConfig{
		Config: map[string]any{"name": "New Name", "round_digits": 3.0},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !registryUpdateCalled {
		t.Fatal("UpdateEntityRegistryEntry was not called for the name change")
	}
	if registryUpdateConfig.Name == nil || *registryUpdateConfig.Name != "New Name" {
		t.Errorf("registry update Name = %v, want \"New Name\"", registryUpdateConfig.Name)
	}
	if _, present := submittedData["name"]; present {
		t.Errorf("submitted options flow data should not include \"name\", got: %v", submittedData)
	}
}

// TestUpdateHelperViaOptionsFlow_UnsupportedFieldFailsLoudly is a regression
// test for a bug where a field this helper's Options Flow schema doesn't
// declare was silently dropped and the update still reported success -
// discarding a change the caller explicitly asked for without any
// indication in the response. The unconsumed-field check now runs after
// every step has had a chance to claim the field (so a later step's field
// isn't mistaken for unsupported - see the sibling test below), which means
// a single-step flow's one submission does go out to HA before the error is
// returned; the check still fails loudly rather than reporting success.
func TestUpdateHelperViaOptionsFlow_UnsupportedFieldFailsLoudly(t *testing.T) {
	t.Parallel()

	submitCount := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow123",
				Type:   flowTypeForm,
				DataSchema: []OptionsFlowField{
					{Name: "round_digits", Description: map[string]any{"suggested_value": 2.0}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			submitCount++
			return &OptionsFlowResult{Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "sensor.my_min_max", "config123", HelperConfig{
		Config: map[string]any{"min_max_type": "max"},
	})

	if err == nil {
		t.Fatal("expected an error for an unsupported field, got nil")
	}
	if !strings.Contains(err.Error(), "min_max_type") {
		t.Errorf("error should name the unsupported field, got: %v", err)
	}
	if submitCount > 1 {
		t.Errorf("submit called %d times, want at most 1 (the flow's only step)", submitCount)
	}
}

// TestUpdateHelperViaOptionsFlow_UnsupportedFieldFailsAfterAllStepsTried
// proves the other side of the same fix (issue #202's underlying cause): a
// field that belongs to the flow's SECOND step must not be reported as
// unsupported just because the FIRST step's schema doesn't declare it.
func TestUpdateHelperViaOptionsFlow_UnsupportedFieldFailsAfterAllStepsTried(t *testing.T) {
	t.Parallel()

	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID:     "flow200",
				Type:       flowTypeForm,
				StepID:     "init",
				DataSchema: []OptionsFlowField{{Name: "entity_id"}},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			step++
			if step == 1 {
				return &OptionsFlowResult{
					FlowID:     "flow200",
					Type:       flowTypeForm,
					StepID:     "second",
					DataSchema: []OptionsFlowField{{Name: "second_field"}},
				}, nil
			}
			if _, present := data["second_field"]; !present {
				t.Errorf("second step payload = %#v, want second_field routed there", data)
			}
			return &OptionsFlowResult{Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "sensor.my_helper", "config200", HelperConfig{
		Config: map[string]any{"second_field": "value"},
	})

	if err != nil {
		t.Fatalf("second_field belongs to the flow's second step and must not be reported unsupported: %v", err)
	}
	if step != 2 {
		t.Fatalf("got %d submissions, want 2", step)
	}
}

// TestUpdateHelperViaOptionsFlow_GenericThermostatPresetsStepSubmitsEmptyConfig
// guards issue #194's "related, unverified risk": generic_thermostat's
// OPTIONS_FLOW has the same "init" -> "presets" shape as its CONFIG_FLOW.
// Before this fix, updateHelperViaOptionsFlow submitted once and hard-failed
// on any non-create_entry result ("unexpected options flow result type:
// form") - every generic_thermostat update hit this, since the flow always
// advances to "presets" after "init".
// TestUpdateHelperViaOptionsFlow_GenericThermostatPresetsStepPreservesExistingValues
// guards issue #194's related critical bug found in adversarial review:
// generic_thermostat's OPTIONS_FLOW has the same "init" -> "presets" shape as
// its CONFIG_FLOW, and HA's SchemaCommonFlowHandler deletes any vol.Optional
// key of a step's schema that is absent from that step's submission
// (_update_and_remove_omitted_optional_keys). Submitting an empty map to the
// presets step - safe on create, where there is nothing to delete - would
// silently erase every stored preset temperature (away/eco/home/...) on
// every single update. This asserts the presets step is resubmitted with its
// own current suggested_value fields instead of an empty map, and that a
// genuinely-unset preset (nil suggested_value) is correctly omitted rather
// than fabricated.
func TestUpdateHelperViaOptionsFlow_GenericThermostatPresetsStepPreservesExistingValues(t *testing.T) {
	t.Parallel()

	var submittedPayloads []map[string]any
	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow194",
				Type:   flowTypeForm,
				StepID: "init",
				DataSchema: []OptionsFlowField{
					{Name: "heater", Description: map[string]any{"suggested_value": "switch.heater"}},
					{Name: "target_sensor", Description: map[string]any{"suggested_value": "sensor.temp"}},
					{Name: "ac_mode", Description: map[string]any{"suggested_value": false}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			submittedPayloads = append(submittedPayloads, data)
			step++
			if step == 1 {
				return &OptionsFlowResult{
					FlowID: "flow194",
					Type:   flowTypeForm,
					StepID: "presets",
					DataSchema: []OptionsFlowField{
						{Name: "away_temp", Description: map[string]any{"suggested_value": 16.0}},
						{Name: "comfort_temp", Description: map[string]any{"suggested_value": nil}},
					},
				}, nil
			}
			return &OptionsFlowResult{FlowID: "flow194", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "config194", HelperConfig{
		Platform: "climate", // update path's Platform is the entity domain, not the helper type
		Config: map[string]any{
			"ac_mode": true,
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(submittedPayloads) != 2 {
		t.Fatalf("got %d submissions, want 2", len(submittedPayloads))
	}
	presetsPayload := submittedPayloads[1]
	if presetsPayload["away_temp"] != 16.0 {
		t.Errorf("presets step payload = %#v, want away_temp preserved as 16.0", presetsPayload)
	}
	if _, present := presetsPayload["comfort_temp"]; present {
		t.Errorf("presets step payload = %#v, want unset comfort_temp omitted, not fabricated", presetsPayload)
	}
	if len(presetsPayload) != 1 {
		t.Errorf("presets step payload = %#v, want exactly 1 field (away_temp)", presetsPayload)
	}
}

// TestUpdateHelperViaOptionsFlow_PresetFieldReachesPresetsStep is issue
// #202's core regression test: away_temp belongs to the "presets" step,
// not "init", and must be routed there instead of being rejected against
// "init"'s schema (which doesn't declare it) - the bug the deferred
// unconsumed-field check in PR2's flow engine exists to fix.
func TestUpdateHelperViaOptionsFlow_PresetFieldReachesPresetsStep(t *testing.T) {
	t.Parallel()

	var submittedPayloads []map[string]any
	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow202",
				Type:   flowTypeForm,
				StepID: "init",
				DataSchema: []OptionsFlowField{
					{Name: "heater", Description: map[string]any{"suggested_value": "switch.heater"}},
					{Name: "target_sensor", Description: map[string]any{"suggested_value": "sensor.temp"}},
					{Name: "ac_mode", Description: map[string]any{"suggested_value": false}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			submittedPayloads = append(submittedPayloads, data)
			step++
			if step == 1 {
				return &OptionsFlowResult{
					FlowID: "flow202",
					Type:   flowTypeForm,
					StepID: "presets",
					DataSchema: []OptionsFlowField{
						{Name: "away_temp", Description: map[string]any{"suggested_value": 16.0}},
						{Name: "eco_temp", Description: map[string]any{"suggested_value": nil}},
					},
				}, nil
			}
			return &OptionsFlowResult{FlowID: "flow202", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "config202", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{"away_temp": 15.0},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(submittedPayloads) != 2 {
		t.Fatalf("got %d submissions, want 2", len(submittedPayloads))
	}
	if _, present := submittedPayloads[0]["away_temp"]; present {
		t.Errorf("init step payload = %#v, want away_temp NOT present - init's schema doesn't declare it", submittedPayloads[0])
	}
	initPayload := submittedPayloads[0]
	if initPayload["heater"] != "switch.heater" || initPayload["target_sensor"] != "sensor.temp" || initPayload["ac_mode"] != false {
		t.Errorf("init step payload = %#v, want heater/target_sensor/ac_mode round-tripped from their suggested_value", initPayload)
	}
	presetsPayload := submittedPayloads[1]
	if presetsPayload["away_temp"] != 15.0 {
		t.Errorf("presets step payload = %#v, want away_temp overridden to 15.0", presetsPayload)
	}
	if _, present := presetsPayload["eco_temp"]; present {
		t.Errorf("presets step payload = %#v, want eco_temp NOT present - its suggested_value is nil (never set), must not be fabricated", presetsPayload)
	}
}

// TestUpdateHelperViaOptionsFlow_UnknownFieldStillFailsAfterPresetsStep
// guards the other side: a field no step's schema declares (not even the
// presets step) must still be rejected, proving the deferred check doesn't
// degrade into accepting anything.
func TestUpdateHelperViaOptionsFlow_UnknownFieldStillFailsAfterPresetsStep(t *testing.T) {
	t.Parallel()

	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID:     "flow202b",
				Type:       flowTypeForm,
				StepID:     "init",
				DataSchema: []OptionsFlowField{{Name: "heater"}},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			step++
			if step == 1 {
				return &OptionsFlowResult{
					FlowID:     "flow202b",
					Type:       flowTypeForm,
					StepID:     "presets",
					DataSchema: []OptionsFlowField{{Name: "away_temp"}},
				}, nil
			}
			return &OptionsFlowResult{FlowID: "flow202b", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "config202b", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{"nonsense_temp": 1.0},
	})

	if err == nil || !strings.Contains(err.Error(), "nonsense_temp") {
		t.Fatalf("got error %v, want it to name the unrecognized field nonsense_temp", err)
	}
}

// TestUpdateHelperViaOptionsFlow_UnconsumedFieldErrorSaysUpdateWasApplied
// guards the remediated wording: by the time the unconsumed-field check
// runs, HA has already committed the fields every step DID claim (e.g.
// heater below) - the error must say the update was applied and only the
// named field(s) were not, not read like nothing happened at all (a
// caller retrying the whole update on a "does not support updating"-style
// message could plausibly resubmit already-applied fields unnecessarily,
// or worse, treat the helper as unchanged).
func TestUpdateHelperViaOptionsFlow_UnconsumedFieldErrorSaysUpdateWasApplied(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID:     "flowW1",
				Type:       flowTypeForm,
				StepID:     "init",
				DataSchema: []OptionsFlowField{{Name: "heater"}},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{FlowID: "flowW1", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "configW1", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{"heater": "switch.heater", "nonsense_temp": 1.0},
	})

	if err == nil {
		t.Fatal("expected an error for an unsupported field, got nil")
	}
	// This must be a *PartialApplyError, not a plain error - it signals
	// to internal/handlers that the fields every step DID claim (heater)
	// have already been committed, so the caller must render a success
	// result carrying a warning, not report the whole update as failed.
	var partial *PartialApplyError
	if !errors.As(err, &partial) {
		t.Fatalf("error = %v (%T), want a *PartialApplyError", err, err)
	}
	if partial.Op != PartialApplyUpdate {
		t.Errorf("partial.Op = %q, want %q", partial.Op, PartialApplyUpdate)
	}
	if !slices.Contains(partial.Fields, "nonsense_temp") {
		t.Errorf("partial.Fields = %v, want it to contain \"nonsense_temp\"", partial.Fields)
	}
	if !strings.Contains(err.Error(), "NOT been applied") {
		t.Errorf("error should clarify the unaccepted field specifically was NOT applied, got: %v", err)
	}
}

// TestUpdateHelperViaOptionsFlow_AppliesNameIconEvenWithUnconsumedField
// guards that icon/name are extracted from config.Config and applied via
// the Entity Registry, entirely independent of the options flow schema -
// the unconsumed-field check below it must not skip that registry write
// just because it also has something to report.
func TestUpdateHelperViaOptionsFlow_AppliesNameIconEvenWithUnconsumedField(t *testing.T) {
	t.Parallel()

	var registryUpdateCalled bool
	var gotIcon *string
	mockWS := &mockWSOperations{
		getStateFunc: func(context.Context, string) (*Entity, error) {
			return &Entity{EntityID: "climate.my_thermostat"}, nil
		},
		updateEntityRegistryEntryFunc: func(_ context.Context, entityID string, cfg EntityRegistryUpdateConfig) (*EntityRegistryEntry, error) {
			registryUpdateCalled = true
			gotIcon = cfg.Icon
			return &EntityRegistryEntry{EntityID: entityID}, nil
		},
	}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID:     "flowW2",
				Type:       flowTypeForm,
				StepID:     "init",
				DataSchema: []OptionsFlowField{{Name: "heater"}},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{FlowID: "flowW2", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "configW2", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{"heater": "switch.heater", "icon": "mdi:new-icon", "nonsense_temp": 1.0},
	})

	var partial *PartialApplyError
	if !errors.As(err, &partial) {
		t.Fatalf("error = %v (%T), want a *PartialApplyError", err, err)
	}
	if !registryUpdateCalled {
		t.Error("UpdateEntityRegistryEntry was not called - icon must be applied even when an unrelated field is rejected")
	}
	if gotIcon == nil || *gotIcon != "mdi:new-icon" {
		t.Errorf("icon sent to registry = %v, want \"mdi:new-icon\"", gotIcon)
	}
}

// TestUpdateHelperViaOptionsFlow_GenericThermostatPresetsStepSubmitErrorAborts
// guards runOptionsFlowSteps' abort path when a presets-step submission
// itself fails: the flow must be aborted with the flow id rather than
// leaked.
func TestUpdateHelperViaOptionsFlow_GenericThermostatPresetsStepSubmitErrorAborts(t *testing.T) {
	t.Parallel()

	step := 0
	var abortedFlowID string
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{FlowID: "flow194", Type: flowTypeForm, StepID: "init"}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			step++
			if step == 1 {
				return &OptionsFlowResult{FlowID: "flow194", Type: flowTypeForm, StepID: "presets"}, nil
			}
			return nil, fmt.Errorf("simulated HA error")
		},
		abortConfigEntryOptionsFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "config194", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{},
	})

	if err == nil {
		t.Fatal("expected an error when the presets step submission fails")
	}
	if abortedFlowID != "flow194" {
		t.Errorf("aborted flow id = %q, want \"flow194\"", abortedFlowID)
	}
}

// TestUpdateHelperViaOptionsFlow_UnexpectedResultTypeAbortsInitFlowID is a
// regression test for an adversarial-review finding: the abort call on an
// unexpected terminal result type used submitResult.FlowID (whatever HA's
// last response happened to contain) instead of the flow id captured at
// init/menu-navigation time, which is guaranteed non-empty and stable across
// every step of the flow.
func TestUpdateHelperViaOptionsFlow_UnexpectedResultTypeAbortsInitFlowID(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{FlowID: "flow-init", Type: flowTypeForm, StepID: "init"}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			// A second, unrelated form step (not "presets") - the result
			// type stays "form", so the caller's create_entry check must
			// fail, and the abort must use the stable init flow id, not
			// this response's own (possibly empty) flow id.
			return &OptionsFlowResult{FlowID: "", Type: flowTypeForm, StepID: "unexpected_step"}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "config194", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{},
	})

	if err == nil || !strings.Contains(err.Error(), "unexpected options flow result type") {
		t.Fatalf("got error %v, want \"unexpected options flow result type\"", err)
	}
	if abortedFlowID != "flow-init" {
		t.Errorf("aborted flow id = %q, want \"flow-init\" (the stable init flow id, not the last response's)", abortedFlowID)
	}
}

// TestUpdateHelperViaOptionsFlow_ValidationErrorsSurfaceHAReason is a
// regression test for an adversarial-review finding: unlike
// createHelperViaConfigFlow (which surfaces HA's validation errors
// verbatim), updateHelperViaOptionsFlow discarded submitResult.Errors on a
// validation failure, reporting only the opaque "unexpected options flow
// result type: form" instead of HA's actual reason (e.g.
// generic_thermostat's "min_max_runtime" check).
func TestUpdateHelperViaOptionsFlow_ValidationErrorsSurfaceHAReason(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{FlowID: "flow-init", Type: flowTypeForm, StepID: "init"}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow-init",
				Type:   flowTypeForm,
				StepID: "init",
				Errors: map[string]string{"base": "min_max_runtime"},
			}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "climate.my_thermostat", "config194", HelperConfig{
		Platform: "climate",
		Config:   map[string]any{},
	})

	if err == nil || !strings.Contains(err.Error(), "min_max_runtime") {
		t.Fatalf("got error %v, want it to name HA's validation reason (min_max_runtime)", err)
	}
	if abortedFlowID != "flow-init" {
		t.Errorf("aborted flow id = %q, want \"flow-init\"", abortedFlowID)
	}
}

// TestUpdateHelperViaOptionsFlow_ConvertsUnsetDurationFieldOnFirstSet is a
// regression test: a duration field with no current value (e.g.
// template_binary_sensor's delay_on/delay_off, unset by default) never
// appears in currentValues, since extractOptionsFromSchema omits fields
// whose suggested_value is nil. The dict-shape heuristic alone can't detect
// such a field is duration-shaped, so setting it for the first time via
// update must still convert it via isDurationField's name list.
func TestUpdateHelperViaOptionsFlow_ConvertsUnsetDurationFieldOnFirstSet(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	var submittedData map[string]any
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow123",
				Type:   "form",
				DataSchema: []OptionsFlowField{
					{Name: "state", Description: map[string]any{"suggested_value": "{{ true }}"}},
					{Name: "delay_on", Description: map[string]any{"suggested_value": nil}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			submittedData = data
			return &OptionsFlowResult{Type: "create_entry"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "binary_sensor.my_template", "config123", HelperConfig{
		Config: map[string]any{"delay_on": "00:00:05"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := map[string]int{"hours": 0, "minutes": 0, "seconds": 5}
	got, ok := submittedData["delay_on"].(map[string]int)
	if !ok {
		t.Fatalf("submitted delay_on = %#v (%T), want a duration dict", submittedData["delay_on"], submittedData["delay_on"])
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("submitted delay_on = %v, want %v", got, want)
	}
}

// TestUpdateHelperViaOptionsFlow_ConvertsWindowSizeOnFirstSetForDurationFilterType
// is a regression test: window_size is deliberately excluded from
// isDurationField (it's a duration only for two of filter's seven
// subtypes, and isDurationField is keyed on field name alone - see its doc
// comment). That's correct for the dict-shape heuristic, but it also
// disabled the "no current value yet" fallback specifically for
// window_size: a time_simple_moving_average/time_throttle filter whose
// window_size was never previously set would have a first-time update's
// raw value forwarded unconverted. The filter's step_id - the actual
// filter subtype, immutable after creation - is what should decide this,
// not the field-name list.
func TestUpdateHelperViaOptionsFlow_ConvertsWindowSizeOnFirstSetForDurationFilterType(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	var submittedData map[string]any
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow999",
				Type:   "form",
				StepID: "time_simple_moving_average",
				DataSchema: []OptionsFlowField{
					{Name: "entity_id", Description: map[string]any{"suggested_value": "sensor.x"}},
					{Name: "window_size", Description: map[string]any{"suggested_value": nil}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			submittedData = data
			return &OptionsFlowResult{Type: "create_entry"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "sensor.my_filter", "config999", HelperConfig{
		Config: map[string]any{"window_size": "00:00:30"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := map[string]int{"hours": 0, "minutes": 0, "seconds": 30}
	got, ok := submittedData["window_size"].(map[string]int)
	if !ok {
		t.Fatalf("submitted window_size = %#v (%T), want a duration dict", submittedData["window_size"], submittedData["window_size"])
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("submitted window_size = %v, want %v", got, want)
	}
}

// TestUpdateHelperViaOptionsFlow_LeavesWindowSizeAloneForNonDurationFilterType
// guards the other side of the same fix: a filter subtype whose window_size
// is a plain sample-count number (e.g. outlier) must NOT be run through
// duration conversion just because the field name matches.
func TestUpdateHelperViaOptionsFlow_LeavesWindowSizeAloneForNonDurationFilterType(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	var submittedData map[string]any
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow998",
				Type:   "form",
				StepID: "outlier",
				DataSchema: []OptionsFlowField{
					{Name: "entity_id", Description: map[string]any{"suggested_value": "sensor.x"}},
					{Name: "window_size", Description: map[string]any{"suggested_value": nil}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			submittedData = data
			return &OptionsFlowResult{Type: "create_entry"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	err := client.updateHelperViaOptionsFlow(context.Background(), "sensor.my_filter", "config998", HelperConfig{
		Config: map[string]any{"window_size": 4.0},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := submittedData["window_size"]; got != 4.0 {
		t.Errorf("submitted window_size = %v (%T), want 4.0 untouched", got, got)
	}
}
