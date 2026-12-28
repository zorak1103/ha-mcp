package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// =============================================================================
// Group helper type detection tests
// =============================================================================

func TestDetermineGroupSubtype(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		config   HelperConfig
		expected string
	}{
		// Test with []string entity types
		{
			name: "light entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"light.one", "light.two"}},
			},
			expected: domainLight,
		},
		{
			name: "sensor entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"sensor.temp", "sensor.humidity"}},
			},
			expected: domainSensor,
		},
		{
			name: "binary_sensor entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"binary_sensor.door", "binary_sensor.window"}},
			},
			expected: domainBinarySensor,
		},
		{
			name: "switch entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"switch.plug1"}},
			},
			expected: domainSwitch,
		},
		{
			name: "cover entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"cover.blind"}},
			},
			expected: domainCover,
		},
		{
			name: "fan entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"fan.bedroom"}},
			},
			expected: domainFan,
		},
		{
			name: "lock entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"lock.front_door"}},
			},
			expected: domainLock,
		},
		{
			name: "input_number entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"input_number.value"}},
			},
			expected: domainSensor,
		},
		{
			name: "number entities as []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"number.value"}},
			},
			expected: domainSensor,
		},
		// Test with []any entity types (from JSON unmarshaling)
		{
			name: "light entities as []any",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []any{"light.one", "light.two"}},
			},
			expected: domainLight,
		},
		{
			name: "sensor entities as []any",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []any{"sensor.temp"}},
			},
			expected: domainSensor,
		},
		{
			name: "binary_sensor entities as []any",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []any{"binary_sensor.motion"}},
			},
			expected: domainBinarySensor,
		},
		{
			name: "cover entities as []any",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []any{"cover.garage"}},
			},
			expected: domainCover,
		},
		// Edge cases
		{
			name: "empty entities",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{}},
			},
			expected: domainSensor,
		},
		{
			name: "nil entities",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{},
			},
			expected: domainSensor,
		},
		{
			name: "unknown domain",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"unknown.entity"}},
			},
			expected: domainSensor,
		},
		{
			name: "invalid entity format",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"no_dot_here"}},
			},
			expected: domainSensor,
		},
	}

	client := &HybridClient{}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := client.determineGroupSubtype(tt.config)
			if result != tt.expected {
				t.Errorf("determineGroupSubtype() = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestAddSensorGroupDefaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		config        HelperConfig
		result        map[string]any
		wantTypeAdded bool
		wantTypeValue string
	}{
		// Sensor groups should get default type
		{
			name: "sensor group without type - []string",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"sensor.temp"}},
			},
			result:        map[string]any{},
			wantTypeAdded: true,
			wantTypeValue: "sum",
		},
		{
			name: "sensor group without type - []any",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []any{"sensor.temp"}},
			},
			result:        map[string]any{},
			wantTypeAdded: true,
			wantTypeValue: "sum",
		},
		{
			name: "input_number group without type",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"input_number.val"}},
			},
			result:        map[string]any{},
			wantTypeAdded: true,
			wantTypeValue: "sum",
		},
		{
			name: "number group without type",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"number.val"}},
			},
			result:        map[string]any{},
			wantTypeAdded: true,
			wantTypeValue: "sum",
		},
		// Sensor group with existing type should not be overridden
		{
			name: "sensor group with existing type",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"sensor.temp"}},
			},
			result:        map[string]any{"type": "mean"},
			wantTypeAdded: false,
			wantTypeValue: "mean",
		},
		// Non-sensor groups should NOT get type added
		{
			name: "light group",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"light.one"}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
		{
			name: "light group - []any",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []any{"light.one"}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
		{
			name: "binary_sensor group",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"binary_sensor.door"}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
		{
			name: "switch group",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"switch.plug"}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
		{
			name: "cover group",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{"cover.blind"}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
		// Non-group platform should be ignored
		{
			name: "non-group platform",
			config: HelperConfig{
				Platform: "threshold",
				Config:   map[string]any{"entities": []string{"sensor.temp"}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
		// Empty entities
		{
			name: "empty entities",
			config: HelperConfig{
				Platform: "group",
				Config:   map[string]any{"entities": []string{}},
			},
			result:        map[string]any{},
			wantTypeAdded: false,
		},
	}

	client := &HybridClient{}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Make a copy of result to avoid test interference
			resultCopy := make(map[string]any)
			for k, v := range tt.result {
				resultCopy[k] = v
			}

			client.addSensorGroupDefaults(tt.config, resultCopy)

			typeVal, hasType := resultCopy["type"]
			if tt.wantTypeAdded {
				if !hasType {
					t.Errorf("expected type to be added, but it wasn't")
				} else if typeVal != tt.wantTypeValue {
					t.Errorf("type = %q, want %q", typeVal, tt.wantTypeValue)
				}
			} else {
				if hasType && tt.result["type"] == nil {
					t.Errorf("type was added when it shouldn't have been: %v", typeVal)
				}
				// If tt.result had a type originally, verify it wasn't changed
				if originalType, hadOriginal := tt.result["type"]; hadOriginal {
					if typeVal != originalType {
						t.Errorf("type was changed from %v to %v", originalType, typeVal)
					}
				}
			}
		})
	}
}

// TestCreateHelperViaConfigFlow_StepSubmitErrorAbortsFlow is a regression
// test for the asymmetry an adversarial review found between this function
// and updateHelperViaOptionsFlow: every error return inside the multi-step
// loop used to return immediately without aborting the flow, leaving an
// orphaned flow object in Home Assistant until its own timeout reaped it.
func TestCreateHelperViaConfigFlow_StepSubmitErrorAbortsFlow(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flow123", Type: flowTypeForm, StepID: "user"}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return nil, fmt.Errorf("boom")
		},
		abortConfigEntryFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "threshold",
		Config:   map[string]any{"entity_id": "sensor.x", "lower": 5.0},
	})

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if abortedFlowID != "flow123" {
		t.Errorf("abortedFlowID = %q, want %q - the flow must be aborted, not leaked", abortedFlowID, "flow123")
	}
}

// TestCreateHelperViaConfigFlow_ValidationErrorsAbortsFlow guards the same
// leak for the validation-errors exit path.
func TestCreateHelperViaConfigFlow_ValidationErrorsAbortsFlow(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flow456", Type: flowTypeForm, StepID: "user"}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flow456", Type: flowTypeForm, StepID: "user",
				Errors: map[string]string{"lower": "invalid"},
			}, nil
		},
		abortConfigEntryFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "threshold",
		Config:   map[string]any{"entity_id": "sensor.x", "lower": 5.0},
	})

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if abortedFlowID != "flow456" {
		t.Errorf("abortedFlowID = %q, want %q - the flow must be aborted, not leaked", abortedFlowID, "flow456")
	}
}

// TestCreateHelperViaConfigFlow_MaxStepsExceededAbortsFlow guards the same
// leak for the max-steps-exceeded exit path.
func TestCreateHelperViaConfigFlow_MaxStepsExceededAbortsFlow(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flow789", Type: flowTypeForm, StepID: "user"}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			// Never advances past "form", forcing the maxSteps safety limit.
			return &ConfigEntryFlowResult{FlowID: "flow789", Type: flowTypeForm, StepID: "user"}, nil
		},
		abortConfigEntryFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "threshold",
		Config:   map[string]any{"entity_id": "sensor.x", "lower": 5.0},
	})

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if abortedFlowID != "flow789" {
		t.Errorf("abortedFlowID = %q, want %q - the flow must be aborted, not leaked", abortedFlowID, "flow789")
	}
}

// TestCreateStepSubmission_PresetsStepIsEmptyWhenNoPresetFieldsSupplied
// guards issue #194: generic_thermostat's config flow has a trailing
// "presets" step whose PRESETS_SCHEMA is PREVENT_EXTRA and declares none of
// the core fields (name/heater/target_sensor/ac_mode/...) - resubmitting the
// full config there fails with "extra keys not allowed". An empty
// submission is the only valid payload for that step.
func TestCreateStepSubmission_PresetsStepIsEmptyWhenNoPresetFieldsSupplied(t *testing.T) {
	t.Parallel()

	userConfig := map[string]any{
		"name":          "my_thermostat",
		"heater":        "switch.heater",
		"target_sensor": "sensor.temp",
		"ac_mode":       false,
	}
	consumed := map[string]bool{}

	// Simulates HA's real "user" step schema for generic_thermostat.
	userStepSchema := indexStepSchema([]OptionsFlowField{
		{Name: "name"}, {Name: "heater"}, {Name: "target_sensor"}, {Name: "ac_mode"},
	})
	userStep := buildStepSubmission(flowModeCreate, userStepSchema, userConfig, consumed, "user")
	if userStep["heater"] != "switch.heater" {
		t.Errorf("user step config = %#v, want full config with heater field", userStep)
	}

	// Simulates HA's real "presets" step schema (PRESETS_SCHEMA): none of
	// its fields were supplied, and every field the user did supply was
	// already consumed by the "user" step above.
	presetsStepSchema := indexStepSchema([]OptionsFlowField{
		{Name: "away_temp"}, {Name: "eco_temp"}, {Name: "home_temp"},
		{Name: "comfort_temp"}, {Name: "sleep_temp"}, {Name: "activity_temp"},
	})
	presetsStep := buildStepSubmission(flowModeCreate, presetsStepSchema, userConfig, consumed, "presets")
	if len(presetsStep) != 0 {
		t.Errorf("presets step config = %#v, want empty map", presetsStep)
	}
}

// TestCreateHelperViaConfigFlow_GenericThermostatPresetsStepSubmitsEmptyConfig
// simulates HA's real two-step generic_thermostat CONFIG_FLOW ("user" then
// "presets") and asserts the second submission's payload is empty rather
// than the full config.
// TestCreateHelperViaConfigFlow_StatisticsDefaultsStateCharacteristicToMean
// is a regression test: HA's statistics "state_characteristic" step is
// vol.Required with no HA-side default, but callers of the HybridClient API
// directly (bypassing manage_helper's handler-level default in
// buildStatisticsConfig - integration tests call client.CreateHelper()
// directly, and any external caller of the Client interface can too) have
// always been able to omit it. The default used to live in the deleted
// buildConfigForFlowStep's statistics branch; it must still apply at this
// layer, not only in the handler.
// TestCreateHelperViaConfigFlow_UnclaimedNameIsNotReportedAsUnsupported is a
// regression test: buildHelperConfig unconditionally injects "name" into
// every config-entry helper's config map, but not every platform's flow
// schema wants it (switch_as_x has none - it derives the wrapped entity's
// name from the source entity, not a submitted field). An unclaimed "name"
// must not be reported as an unsupported field the caller explicitly
// requested - unlike a genuinely-unrecognized field, which still must be.
func TestCreateHelperViaConfigFlow_UnclaimedNameIsNotReportedAsUnsupported(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowsax", Type: flowTypeForm, StepID: "user",
				// HA's real switch_as_x "user" step schema has no "name" field.
				DataSchema: []OptionsFlowField{{Name: "entity_id"}, {Name: "target_domain"}},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flowsax", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: platformSwitchAsX,
		Config:   map[string]any{"name": "my_switch_as_x", "entity_id": "switch.x", "target_domain": "light"},
	})

	if err != nil {
		t.Errorf("unclaimed \"name\" should not fail the create: %v", err)
	}
}

// TestCreateHelperViaConfigFlow_ReturnsEntryID is a regression test for #224:
// the create_entry response's entry_id must be surfaced so callers can
// resolve the real entity_id via the entity registry, instead of relying on
// a name-based prediction that switch_as_x cannot satisfy (its flow has no
// "name" field at all).
func TestCreateHelperViaConfigFlow_ReturnsEntryID(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowentry", Type: flowTypeForm, StepID: "user",
				DataSchema: []OptionsFlowField{{Name: "entity_id"}, {Name: "target_domain"}},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowentry", Type: flowTypeCreateEntry,
				Result: &ConfigEntry{EntryID: "entry_abc123", Domain: platformSwitchAsX},
			}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	entryID, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: platformSwitchAsX,
		Config:   map[string]any{"name": "my_switch_as_x", "entity_id": "switch.x", "target_domain": "light"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entryID != "entry_abc123" {
		t.Errorf("expected entry id entry_abc123, got %q", entryID)
	}
}

// TestCreateHelperViaConfigFlow_ReturnsEntryIDAlongsidePartialApplyError
// guards the case that matters most for #224: the config entry already
// exists by the time an unclaimed-field PartialApplyError is returned, so
// the entry_id must still be surfaced even though err != nil - otherwise a
// caller that only checks err on failure loses the one identifier that lets
// it resolve the entity the flow actually created.
func TestCreateHelperViaConfigFlow_ReturnsEntryIDAlongsidePartialApplyError(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowpartial", Type: flowTypeForm, StepID: "user",
				DataSchema: []OptionsFlowField{{Name: "name"}, {Name: "entity_id"}},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowpartial", Type: flowTypeCreateEntry,
				Result: &ConfigEntry{EntryID: "entry_partial", Domain: "threshold"},
			}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	entryID, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "threshold",
		Config:   map[string]any{"name": "n", "entity_id": "sensor.x", "unrecognized_field": "x"},
	})

	var partialErr *PartialApplyError
	if !errors.As(err, &partialErr) {
		t.Fatalf("expected *PartialApplyError, got %v", err)
	}
	if entryID != "entry_partial" {
		t.Errorf("expected entry id entry_partial to be returned alongside the PartialApplyError, got %q", entryID)
	}
}

// TestCreateHelperViaConfigFlow_UnrecognizedFieldStillFailsAfterCreation
// guards the other side: a genuinely-unrecognized field (not "name") that
// no step claims must still be reported, even though the entry was already
// created by the time the check runs.
func TestCreateHelperViaConfigFlow_UnrecognizedFieldStillFailsAfterCreation(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowunrec", Type: flowTypeForm, StepID: "user",
				DataSchema: []OptionsFlowField{{Name: "name"}, {Name: "entity_id"}},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flowunrec", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "threshold",
		Config:   map[string]any{"name": "my_helper", "entity_id": "sensor.x", "bogus_field": "x"},
	})

	if err == nil || !strings.Contains(err.Error(), "bogus_field") {
		t.Errorf("got error %v, want it to name the unrecognized field bogus_field", err)
	}
}

// TestCreateHelperViaConfigFlow_SensorGroupDefaultsTypeToSum is a regression
// test: addSensorGroupDefaults (group's sensor-domain aggregation default)
// used to be invoked by the deleted transformConfigForFlow on every create.
// Its own unit test (TestAddSensorGroupDefaults below) kept it referenced
// even after that call site was removed, so `go vet`/the unused linter
// never caught that production code stopped calling it at all.
func TestCreateHelperViaConfigFlow_SensorGroupDefaultsTypeToSum(t *testing.T) {
	t.Parallel()

	var submittedData map[string]any
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowgroup", Type: flowTypeForm, StepID: "sensor",
				DataSchema: []OptionsFlowField{{Name: "name"}, {Name: "entities"}, {Name: "type"}},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*ConfigEntryFlowResult, error) {
			submittedData = data
			return &ConfigEntryFlowResult{FlowID: "flowgroup", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "group",
		Config:   map[string]any{"name": "my_group", "entities": []string{"sensor.temp"}},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if submittedData["type"] != "sum" {
		t.Errorf("submitted type = %v, want \"sum\" default for a sensor-domain group", submittedData["type"])
	}
}

func TestCreateHelperViaConfigFlow_StatisticsDefaultsStateCharacteristicToMean(t *testing.T) {
	t.Parallel()

	var submittedPayloads []map[string]any
	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flowstats", Type: flowTypeForm, StepID: "user",
				DataSchema: []OptionsFlowField{{Name: "name"}, {Name: "entity_id"}},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*ConfigEntryFlowResult, error) {
			submittedPayloads = append(submittedPayloads, data)
			step++
			if step == 1 {
				return &ConfigEntryFlowResult{
					FlowID: "flowstats", Type: flowTypeForm, StepID: "state_characteristic",
					DataSchema: []OptionsFlowField{{Name: "state_characteristic"}},
				}, nil
			}
			return &ConfigEntryFlowResult{FlowID: "flowstats", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: platformStatistics,
		Config:   map[string]any{"name": "my_stats", "entity_id": "sensor.x"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(submittedPayloads) != 2 {
		t.Fatalf("got %d submissions, want 2", len(submittedPayloads))
	}
	if submittedPayloads[1]["state_characteristic"] != "mean" {
		t.Errorf("state_characteristic step payload = %#v, want state_characteristic=mean when omitted", submittedPayloads[1])
	}
}

func TestCreateHelperViaConfigFlow_GenericThermostatPresetsStepSubmitsEmptyConfig(t *testing.T) {
	t.Parallel()

	var submittedPayloads []map[string]any
	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flow194", Type: flowTypeForm, StepID: "user"}, nil
		},
		submitConfigEntryFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*ConfigEntryFlowResult, error) {
			submittedPayloads = append(submittedPayloads, data)
			step++
			if step == 1 {
				return &ConfigEntryFlowResult{FlowID: "flow194", Type: flowTypeForm, StepID: "presets"}, nil
			}
			return &ConfigEntryFlowResult{FlowID: "flow194", Type: "create_entry"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "generic_thermostat",
		Config: map[string]any{
			"name":          "my_thermostat",
			"heater":        "switch.heater",
			"target_sensor": "sensor.temp",
			"ac_mode":       false,
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(submittedPayloads) != 2 {
		t.Fatalf("got %d submissions, want 2", len(submittedPayloads))
	}
	if len(submittedPayloads[1]) != 0 {
		t.Errorf("presets step payload = %#v, want empty map", submittedPayloads[1])
	}
}

// TestCreateHelperViaConfigFlow_PresetFieldReachesPresetsStep is issue
// #202's create-path counterpart to
// TestUpdateHelperViaOptionsFlow_PresetFieldReachesPresetsStep: unlike
// TestCreateHelperViaConfigFlow_GenericThermostatPresetsStepSubmitsEmptyConfig
// above (which uses steps with no DataSchema at all, so
// forwardEverythingUnnested's degrade path handles them), this uses a
// realistic schema for both steps - matching what HA actually returns - to
// prove buildStepSubmission's flowModeCreate branch routes a field
// declared only by a later step there instead of dropping/misrouting it,
// the same property already pinned for flowModeUpdate.
func TestCreateHelperViaConfigFlow_PresetFieldReachesPresetsStep(t *testing.T) {
	t.Parallel()

	var submittedPayloads []map[string]any
	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flow202create",
				Type:   flowTypeForm,
				StepID: "user",
				DataSchema: []OptionsFlowField{
					{Name: "name"},
					{Name: "heater"},
					{Name: "target_sensor"},
					{Name: "ac_mode"},
				},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*ConfigEntryFlowResult, error) {
			submittedPayloads = append(submittedPayloads, data)
			step++
			if step == 1 {
				return &ConfigEntryFlowResult{
					FlowID:     "flow202create",
					Type:       flowTypeForm,
					StepID:     "presets",
					DataSchema: []OptionsFlowField{{Name: "away_temp"}, {Name: "eco_temp"}},
				}, nil
			}
			return &ConfigEntryFlowResult{FlowID: "flow202create", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "generic_thermostat",
		Config: map[string]any{
			"name":          "my_thermostat",
			"heater":        "switch.heater",
			"target_sensor": "sensor.temp",
			"ac_mode":       false,
			"away_temp":     16.0,
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(submittedPayloads) != 2 {
		t.Fatalf("got %d submissions, want 2", len(submittedPayloads))
	}
	if _, present := submittedPayloads[0]["away_temp"]; present {
		t.Errorf("user step payload = %#v, want away_temp NOT present - user's schema doesn't declare it", submittedPayloads[0])
	}
	presetsPayload := submittedPayloads[1]
	if presetsPayload["away_temp"] != 16.0 {
		t.Errorf("presets step payload = %#v, want away_temp = 16.0", presetsPayload)
	}
	if _, present := presetsPayload["eco_temp"]; present {
		t.Errorf("presets step payload = %#v, want eco_temp NOT present - caller never supplied it", presetsPayload)
	}
}

// TestCreateHelperViaConfigFlow_PresetsStepAbsentReportsUnaccepted guards
// this observable behavior: on an HA version whose generic_thermostat
// config flow has no trailing "presets" step, the flow completes
// (create_entry) before away_temp is ever claimed by any step's schema,
// and the resulting error must still name the field - the entry
// already exists at that point. It must be a *PartialApplyError, not a
// plain error: internal/handlers (which predicts the created entity id
// with more platform knowledge than this client has) is what turns this
// into a "do not retry create" warning on a successful result - the client
// layer's job is only to report which fields were rejected and by which
// platform's flow.
func TestCreateHelperViaConfigFlow_PresetsStepAbsentReportsUnaccepted(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryFlowFunc: func(context.Context, string) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{
				FlowID: "flow202noPresets",
				Type:   flowTypeForm,
				StepID: "user",
				DataSchema: []OptionsFlowField{
					{Name: "name"},
					{Name: "heater"},
					{Name: "target_sensor"},
					{Name: "ac_mode"},
				},
			}, nil
		},
		submitConfigEntryFlowStepFunc: func(context.Context, string, map[string]any) (*ConfigEntryFlowResult, error) {
			return &ConfigEntryFlowResult{FlowID: "flow202noPresets", Type: flowTypeCreateEntry}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	_, err := client.createHelperViaConfigFlow(context.Background(), HelperConfig{
		Platform: "generic_thermostat",
		Config: map[string]any{
			"name":          "my_thermostat",
			"heater":        "switch.heater",
			"target_sensor": "sensor.temp",
			"ac_mode":       false,
			"away_temp":     16.0,
		},
	})

	var partial *PartialApplyError
	if !errors.As(err, &partial) {
		t.Fatalf("error = %v (%T), want a *PartialApplyError", err, err)
	}
	if partial.Op != PartialApplyCreate {
		t.Errorf("partial.Op = %q, want %q", partial.Op, PartialApplyCreate)
	}
	if partial.Platform != "generic_thermostat" {
		t.Errorf("partial.Platform = %q, want %q", partial.Platform, "generic_thermostat")
	}
	if !slices.Contains(partial.Fields, "away_temp") {
		t.Errorf("partial.Fields = %v, want it to contain \"away_temp\"", partial.Fields)
	}
}

// TestGroupEntityDomains pins that GroupEntityDomains lists each group type's
// entity domain once, sorted, and includes every domain handlers allow for the
// config-entry group helper (issue #350 added switch).
func TestGroupEntityDomains(t *testing.T) {
	t.Parallel()

	want := []string{"binary_sensor", "cover", "fan", "light", "lock", "sensor", "switch"}
	if got := GroupEntityDomains(); !slices.Equal(got, want) {
		t.Errorf("GroupEntityDomains() = %v, want %v", got, want)
	}
}
