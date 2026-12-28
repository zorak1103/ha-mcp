package handlers

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

const optionsTestEntity = "sensor.flow"

// sensorOptionsMock serves optionsTestEntity with the given stored options and
// reported unit, and records the update it receives in got.
func sensorOptionsMock(stored map[string]any, reportedUnit string, got *homeassistant.EntityRegistryUpdateConfig) *UniversalMockClient {
	return &UniversalMockClient{
		GetEntityRegistryEntryFn: func(_ context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
			if entityID != optionsTestEntity {
				return nil, errors.New("wrong entity: " + entityID)
			}
			return &homeassistant.EntityRegistryEntry{EntityID: entityID, Options: stored}, nil
		},
		UpdateEntityRegistryEntryFn: func(_ context.Context, entityID string, cfg homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
			*got = cfg
			if cfg.NewEntityID != nil {
				entityID = *cfg.NewEntityID
			}
			return &homeassistant.EntityRegistryEntry{EntityID: entityID, Options: map[string]any{cfg.OptionsDomain: cfg.Options}}, nil
		},
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: entityID, State: "1", Attributes: map[string]any{"unit_of_measurement": reportedUnit}}, nil
		},
	}
}

func runEntityUpdate(t *testing.T, client homeassistant.Client, entityID string, extra map[string]any) *mcp.ToolsCallResult {
	t.Helper()
	args := map[string]any{"action": "update", "entity_id": entityID}
	maps.Copy(args, extra)
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := NewEntityManageHandlers().handleManageEntity(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return result
}

func allResultText(result *mcp.ToolsCallResult) string {
	var b strings.Builder
	for _, c := range result.Content {
		b.WriteString(c.Text)
		b.WriteString("\n")
	}
	return b.String()
}

func TestManageEntity_UpdateSensorOptions_Merge(t *testing.T) {
	t.Parallel()

	stored := func() map[string]any {
		return map[string]any{
			"sensor":       map[string]any{"unit_of_measurement": "m³/h", "display_precision": 3.0, "suggested_display_precision": 2.0},
			"conversation": map[string]any{"should_expose": true},
		}
	}
	tests := []struct {
		name   string
		stored map[string]any
		args   map[string]any
		want   map[string]any
	}{
		{"unit keeps the other stored options", stored(), map[string]any{"unit_of_measurement": "L/min"},
			map[string]any{"unit_of_measurement": "L/min", "display_precision": 3.0, "suggested_display_precision": 2.0}},
		{"precision keeps the other stored options", stored(), map[string]any{"display_precision": 0.0},
			map[string]any{"unit_of_measurement": "m³/h", "display_precision": 0, "suggested_display_precision": 2.0}},
		{"numeric string precision", nil, map[string]any{"display_precision": "4"},
			map[string]any{"display_precision": 4}},
		{"both on an entity without options", nil, map[string]any{"unit_of_measurement": "L/min", "display_precision": 1.0},
			map[string]any{"unit_of_measurement": "L/min", "display_precision": 1}},
		{"empty strings clear only their own key", stored(), map[string]any{"unit_of_measurement": "", "display_precision": ""},
			map[string]any{"suggested_display_precision": 2.0}},
		{"clearing the last key removes the block", map[string]any{"sensor": map[string]any{"display_precision": 1.0}},
			map[string]any{"display_precision": ""}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got homeassistant.EntityRegistryUpdateConfig
			result := runEntityUpdate(t, sensorOptionsMock(tt.stored, "L/min", &got), optionsTestEntity, tt.args)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", allResultText(result))
			}
			if got.OptionsDomain != "sensor" {
				t.Errorf("OptionsDomain = %q, want sensor", got.OptionsDomain)
			}
			if !reflect.DeepEqual(got.Options, tt.want) {
				t.Errorf("Options = %#v, want %#v", got.Options, tt.want)
			}
		})
	}
}

func TestManageEntity_UpdateSensorOptions_DoesNotMutateStoredEntry(t *testing.T) {
	t.Parallel()
	stored := map[string]any{"sensor": map[string]any{"display_precision": 1.0}}
	var got homeassistant.EntityRegistryUpdateConfig
	runEntityUpdate(t, sensorOptionsMock(stored, "L/min", &got), optionsTestEntity, map[string]any{"unit_of_measurement": "L/min"})
	if want := (map[string]any{"sensor": map[string]any{"display_precision": 1.0}}); !reflect.DeepEqual(stored, want) {
		t.Errorf("stored options were mutated: %v", stored)
	}
}

func TestManageEntity_UpdateWithoutSensorOptions_SendsNoOptions(t *testing.T) {
	t.Parallel()
	for _, extra := range []map[string]any{
		{"name": "Flow"},
		{"name": "Flow", "unit_of_measurement": nil, "display_precision": nil},
	} {
		var got homeassistant.EntityRegistryUpdateConfig
		mock := sensorOptionsMock(nil, "", &got)
		mock.GetEntityRegistryEntryFn = func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
			t.Error("the entry must not be read when no option is supplied")
			return nil, errors.New("unexpected")
		}
		runEntityUpdate(t, mock, optionsTestEntity, extra)
		if got.OptionsDomain != "" || got.Options != nil {
			t.Errorf("args %v: got options %q %v, want none", extra, got.OptionsDomain, got.Options)
		}
	}
}

func TestManageEntity_UpdateSensorOptions_Refusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		entityID string
		args     map[string]any
		readErr  error
		want     string
	}{
		{"non-sensor entity", "number.flow", map[string]any{"display_precision": 1.0}, nil, "only apply to sensor entities"},
		{"rename does not change the check", "number.flow", map[string]any{"unit_of_measurement": "W", "new_entity_id": "sensor.x"}, nil, "only apply to sensor entities"},
		{"precision above range", optionsTestEntity, map[string]any{"display_precision": 7.0}, nil, "display_precision must be"},
		{"negative precision", optionsTestEntity, map[string]any{"display_precision": -1.0}, nil, "display_precision must be"},
		{"fractional precision", optionsTestEntity, map[string]any{"display_precision": 1.5}, nil, "display_precision must be"},
		{"object precision", optionsTestEntity, map[string]any{"display_precision": map[string]any{}}, nil, "display_precision must be"},
		{"non-string unit", optionsTestEntity, map[string]any{"unit_of_measurement": 5.0}, nil, "unit_of_measurement must be a string"},
		{"stored options unreadable", optionsTestEntity, map[string]any{"display_precision": 1.0}, errors.New("boom"), "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got homeassistant.EntityRegistryUpdateConfig
			mock := sensorOptionsMock(nil, "", &got)
			if tt.readErr != nil {
				mock.GetEntityRegistryEntryFn = func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
					return nil, tt.readErr
				}
			}
			mock.UpdateEntityRegistryEntryFn = func(context.Context, string, homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
				t.Error("nothing may be written")
				return nil, errors.New("unexpected write")
			}
			result := runEntityUpdate(t, mock, tt.entityID, tt.args)
			if !result.IsError || !strings.Contains(allResultText(result), tt.want) {
				t.Errorf("got IsError=%v %q, want an error containing %q", result.IsError, allResultText(result), tt.want)
			}
		})
	}
}

// Home Assistant stores a display unit it cannot convert to and then ignores it.
func TestManageEntity_UpdateSensorOptions_UnitConfirmation(t *testing.T) {
	t.Parallel()

	noState := func(context.Context, string) (*homeassistant.Entity, error) {
		return nil, homeassistant.ErrEntityNotFound
	}
	// The state HA keeps while the entity's integration is not loaded.
	placeholder := func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{EntityID: entityID, State: "unavailable", Attributes: map[string]any{
			"restored": true, "unit_of_measurement": "m³/h",
		}}, nil
	}
	tests := []struct {
		name     string
		reported string
		args     map[string]any
		state    func(context.Context, string) (*homeassistant.Entity, error)
		want     string // "" = no warning
	}{
		{"unit is live", "L/min", map[string]any{"unit_of_measurement": "L/min"}, nil, ""},
		{"unit ignored by HA", "m³/h", map[string]any{"unit_of_measurement": "kg"}, nil, `still reports "m³/h"`},
		{"no state to check", "", map[string]any{"unit_of_measurement": "L/min"}, noState, "could not be confirmed"},
		{"entity not loaded", "", map[string]any{"unit_of_measurement": "L/min"}, placeholder, "could not be confirmed"},
		{"clearing is not checked", "m³/h", map[string]any{"unit_of_measurement": ""}, noState, ""},
		{"precision is not checked", "m³/h", map[string]any{"display_precision": 1.0}, noState, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got homeassistant.EntityRegistryUpdateConfig
			mock := sensorOptionsMock(nil, tt.reported, &got)
			if tt.state != nil {
				mock.GetStateFn = tt.state
			}
			result := runEntityUpdate(t, mock, optionsTestEntity, tt.args)
			text := allResultText(result)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}
			if tt.want == "" && strings.Contains(text, "WARNING:") {
				t.Errorf("unexpected warning: %s", text)
			}
			if tt.want != "" && (!strings.Contains(text, "WARNING:") || !strings.Contains(text, tt.want)) {
				t.Errorf("got %q, want a WARNING containing %q", text, tt.want)
			}
		})
	}
}

func TestManageEntity_UpdateSensorOptions_ChecksRenamedEntity(t *testing.T) {
	t.Parallel()
	var got homeassistant.EntityRegistryUpdateConfig
	mock := sensorOptionsMock(nil, "", &got)
	mock.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		if entityID != "sensor.renamed" {
			return nil, homeassistant.ErrEntityNotFound
		}
		return &homeassistant.Entity{EntityID: entityID, Attributes: map[string]any{"unit_of_measurement": "L/min"}}, nil
	}
	result := runEntityUpdate(t, mock, optionsTestEntity, map[string]any{"unit_of_measurement": "L/min", "new_entity_id": "sensor.renamed"})
	if text := allResultText(result); strings.Contains(text, "WARNING:") {
		t.Errorf("unexpected warning: %s", text)
	}
}

func TestManageEntity_GetShowsSensorOptions(t *testing.T) {
	t.Parallel()
	mock := &UniversalMockClient{GetEntityRegistryEntryFn: registryEntryByID(homeassistant.EntityRegistryEntry{
		EntityID: optionsTestEntity,
		Options: map[string]any{
			"sensor":       map[string]any{"unit_of_measurement": "L/min", "display_precision": 1.0, "suggested_display_precision": nil},
			"conversation": map[string]any{"should_expose": true},
		},
	})}
	for format, want := range map[string]string{
		"natural": "Sensor options: display_precision=1, unit_of_measurement=L/min",
		"json":    `"sensor":{"display_precision":1,"suggested_display_precision":null,"unit_of_measurement":"L/min"}`,
	} {
		result, err := NewEntityManageHandlers().handleManageEntity(context.Background(), mock, map[string]any{
			"action": "get", "entity_id": optionsTestEntity, "format": format,
		})
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if text := allResultText(result); !strings.Contains(text, want) {
			t.Errorf("%s output missing %q:\n%s", format, want, text)
		}
	}
}

// Lock and alarm panel options hold default_code, a PIN that must not reach the client.
func TestManageEntity_JSONOmitsNonSensorOptions(t *testing.T) {
	t.Parallel()
	entry := homeassistant.EntityRegistryEntry{EntityID: "lock.door", Options: map[string]any{
		"lock": map[string]any{"default_code": "4711"},
	}}
	mock := &UniversalMockClient{
		GetEntityRegistryEntryFn: registryEntryByID(entry),
		UpdateEntityRegistryEntryFn: func(context.Context, string, homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
			updated := entry
			return &updated, nil
		},
	}
	for _, action := range []string{"get", "update"} {
		for _, format := range []string{"natural", "json"} {
			result, err := NewEntityManageHandlers().handleManageEntity(context.Background(), mock, map[string]any{
				"action": action, "entity_id": "lock.door", "name": "Door", "format": format,
			})
			if err != nil {
				t.Fatalf("%s/%s: %v", action, format, err)
			}
			text := allResultText(result)
			if !strings.Contains(text, "lock.door") || strings.Contains(text, "4711") || strings.Contains(text, "default_code") {
				t.Errorf("%s/%s must show the entry without its lock options: %s", action, format, text)
			}
		}
	}
	if entry.Options["lock"] == nil {
		t.Error("the registry entry was modified")
	}
}

// The poll usually ends in the middle of a state read; that failed read must
// not hide what an earlier one reported.
func TestManageEntity_UnitWarning_KeepsLastReadOnTimeout(t *testing.T) {
	t.Parallel()
	var got homeassistant.EntityRegistryUpdateConfig
	mock := sensorOptionsMock(nil, "", &got)
	calls := 0
	mock.GetStateFn = func(ctx context.Context, entityID string) (*homeassistant.Entity, error) {
		calls++
		if calls > 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &homeassistant.Entity{EntityID: entityID, State: "1", Attributes: map[string]any{"unit_of_measurement": "m³/h"}}, nil
	}
	text := allResultText(runEntityUpdate(t, mock, optionsTestEntity, map[string]any{"unit_of_measurement": "kg"}))
	if !strings.Contains(text, `still reports "m³/h"`) {
		t.Errorf("want the last reported unit in the warning, got: %s", text)
	}
}
