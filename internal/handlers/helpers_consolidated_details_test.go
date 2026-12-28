package handlers

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// =============================================================================
// manage_helper - GetDetails Tests
// =============================================================================

func TestManageHelper_GetDetails(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "get_details for schedule with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "schedule.work_hours",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "Work Hours",
						},
					}, nil
				}
				m.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
					return map[string]any{
						"monday": []any{
							map[string]any{"from": "09:00:00", "to": "17:00:00"},
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"schedule.work_hours"},
		},
		{
			name: "get_details for schedule with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "schedule.work_hours",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "Work Hours",
						},
					}, nil
				}
				m.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
					return map[string]any{
						"monday": []any{
							map[string]any{"from": "09:00:00", "to": "17:00:00"},
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Work Hours", "on", "Mon"},
		},
		{
			name: "get_details for counter with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "counter.visitors",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "42",
						Attributes: map[string]any{
							"friendly_name": "Visitor Counter",
							"initial":       float64(0),
							"minimum":       float64(0),
							"maximum":       float64(100),
							"step":          float64(1),
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"counter.visitors", "42", "initial", "minimum", "maximum"},
		},
		{
			name: "get_details for counter with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "counter.visitors",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "42",
						Attributes: map[string]any{
							"friendly_name": "Visitor Counter",
							"initial":       float64(0),
							"minimum":       float64(0),
							"maximum":       float64(100),
							"step":          float64(1),
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Visitor Counter", "42", "Initial value", "Minimum", "Maximum"},
		},
		{
			name: "get_details for timer with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "timer.pomodoro",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "active",
						Attributes: map[string]any{
							"friendly_name": "Pomodoro Timer",
							"duration":      "0:25:00",
							"remaining":     "0:15:30",
							"finishes_at":   "2024-01-15T12:25:00+00:00",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"timer.pomodoro", "active", "duration", "remaining"},
		},
		{
			name: "get_details for timer with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "timer.pomodoro",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "idle",
						Attributes: map[string]any{
							"friendly_name": "Pomodoro Timer",
							"duration":      "0:25:00",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Pomodoro Timer", "idle", "Duration"},
		},
		{
			name: "get_details for input_boolean with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_boolean.living_room_light",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "Living Room Light",
							"icon":          "mdi:lightbulb",
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Toggle", "Living Room Light", "on", "Editable: true"},
		},
		{
			name: "get_details for input_boolean with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_boolean.living_room_light",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "Living Room Light",
							"icon":          "mdi:lightbulb",
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_boolean.living_room_light", "\"state\"", "\"on\"", "\"icon\""},
		},
		{
			name: "get_details for input_number with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_number.target_temperature",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "22.5",
						Attributes: map[string]any{
							"friendly_name":       "Target Temperature",
							"min":                 float64(15),
							"max":                 float64(30),
							"step":                float64(0.5),
							"mode":                "slider",
							"unit_of_measurement": "°C",
							"editable":            true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Number", "Target Temperature", "22.5", "Range: 15 - 30", "Step: 0.5", "°C"},
		},
		{
			name: "get_details for input_number with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_number.target_temperature",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "22.5",
						Attributes: map[string]any{
							"friendly_name":       "Target Temperature",
							"min":                 float64(15),
							"max":                 float64(30),
							"step":                float64(0.5),
							"mode":                "slider",
							"unit_of_measurement": "°C",
							"editable":            true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_number.target_temperature", "\"min\"", "\"max\"", "\"step\""},
		},
		{
			name: "get_details for input_text with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_text.notification_message",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "Hello World",
						Attributes: map[string]any{
							"friendly_name": "Notification Message",
							"min":           float64(0),
							"max":           float64(100),
							"mode":          "text",
							"pattern":       "[A-Za-z0-9 ]+",
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Text", "Notification Message", "Hello World", "Length: 0 - 100", "Pattern"},
		},
		{
			name: "get_details for input_text with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_text.notification_message",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "Hello World",
						Attributes: map[string]any{
							"friendly_name": "Notification Message",
							"min":           float64(0),
							"max":           float64(100),
							"mode":          "text",
							"pattern":       "[A-Za-z0-9 ]+",
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_text.notification_message", "\"min\"", "\"max\"", "\"pattern\""},
		},
		{
			name: "get_details for input_select with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_select.theme",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "dark",
						Attributes: map[string]any{
							"friendly_name": "Theme",
							"options":       []any{"light", "dark", "auto"},
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Select", "Theme", "Selected: dark", "Options: light, dark, auto"},
		},
		{
			name: "get_details for input_select with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_select.theme",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "dark",
						Attributes: map[string]any{
							"friendly_name": "Theme",
							"options":       []any{"light", "dark", "auto"},
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_select.theme", "\"options\"", "\"dark\""},
		},
		{
			name: "get_details for input_datetime with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_datetime.alarm_time",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "2024-01-15 07:30:00",
						Attributes: map[string]any{
							"friendly_name": "Alarm Time",
							"has_date":      true,
							"has_time":      true,
							"year":          float64(2024),
							"month":         float64(1),
							"day":           float64(15),
							"hour":          float64(7),
							"minute":        float64(30),
							"second":        float64(0),
							"timestamp":     float64(1705305000),
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Date/Time", "Alarm Time", "2024-01-15 07:30:00", "Date and time"},
		},
		{
			name: "get_details for input_datetime with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_datetime.alarm_time",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "2024-01-15 07:30:00",
						Attributes: map[string]any{
							"friendly_name": "Alarm Time",
							"has_date":      true,
							"has_time":      true,
							"year":          float64(2024),
							"month":         float64(1),
							"day":           float64(15),
							"hour":          float64(7),
							"minute":        float64(30),
							"second":        float64(0),
							"timestamp":     float64(1705305000),
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_datetime.alarm_time", "\"has_date\"", "\"has_time\"", "\"timestamp\""},
		},
		{
			name: "get_details for input_button with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_button.doorbell",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "2024-01-15T10:30:00+00:00",
						Attributes: map[string]any{
							"friendly_name": "Doorbell",
							"icon":          "mdi:doorbell",
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Button", "Doorbell", "Last pressed"},
		},
		{
			name: "get_details for input_button with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "input_button.doorbell",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "2024-01-15T10:30:00+00:00",
						Attributes: map[string]any{
							"friendly_name": "Doorbell",
							"icon":          "mdi:doorbell",
							"editable":      true,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_button.doorbell", "\"icon\""},
		},
		{
			name: "get_details for group with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "group.all_lights",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "All Lights",
							"entity_id":     []any{"light.living_room", "light.bedroom", "light.kitchen"},
							"all":           false,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Group", "All Lights", "on", "Mode: any", "Members (3)", "light.living_room"},
		},
		{
			name: "get_details for group with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "group.all_lights",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "All Lights",
							"entity_id":     []any{"light.living_room", "light.bedroom", "light.kitchen"},
							"all":           false,
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"group.all_lights", "\"members\"", "\"all\""},
		},
		{
			name: "get_details for sensor (Config Entry) with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.power_usage",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "125.5",
						Attributes: map[string]any{
							"friendly_name":       "Power Usage",
							"unit_of_measurement": "W",
							"device_class":        "power",
							"state_class":         "measurement",
							"source":              "sensor.raw_power",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Sensor", "Power Usage", "125.5", "W", "Device class: power"},
		},
		{
			name: "get_details for sensor (Config Entry) with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.power_usage",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "125.5",
						Attributes: map[string]any{
							"friendly_name":       "Power Usage",
							"unit_of_measurement": "W",
							"device_class":        "power",
							"state_class":         "measurement",
							"source":              "sensor.raw_power",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"sensor.power_usage", "\"unit_of_measurement\"", "\"device_class\""},
		},
		{
			name: "get_details for binary_sensor (Config Entry) with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "binary_sensor.garage_door",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "off",
						Attributes: map[string]any{
							"friendly_name": "Garage Door",
							"device_class":  "door",
							"entity_id":     "binary_sensor.raw_garage",
							"hysteresis":    float64(0.0),
							"sensor_value":  "off",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Binary Sensor", "Garage Door", "off", "Device class: door"},
		},
		{
			name: "get_details for binary_sensor (Config Entry) with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "binary_sensor.garage_door",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "off",
						Attributes: map[string]any{
							"friendly_name": "Garage Door",
							"device_class":  "door",
							"entity_id":     "binary_sensor.raw_garage",
							"hysteresis":    float64(0.0),
							"sensor_value":  "off",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"binary_sensor.garage_door", "\"device_class\"", "\"source_entity\""},
		},
		{
			name: "get_details for template sensor with options (natural)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.template_test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "42",
						Attributes: map[string]any{
							"friendly_name":       "Template Test",
							"unit_of_measurement": "°C",
							"device_class":        "temperature",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "sensor.template_test",
							Platform:      "template",
							ConfigEntryID: "config123",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{
						"state":               "{{ states('sensor.source') | float }}",
						"availability":        "{{ states('sensor.source') != 'unavailable' }}",
						"unit_of_measurement": "°C",
						"device_class":        "temperature",
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Sensor: Template Test", "Template Configuration:", "State template:", "{{ states('sensor.source') | float }}", "Availability template:"},
		},
		{
			name: "get_details for template sensor with options (json)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.template_test",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "42",
						Attributes: map[string]any{
							"friendly_name": "Template Test",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "sensor.template_test",
							Platform:      "template",
							ConfigEntryID: "config123",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{
						"state": "{{ states('sensor.source') | float }}",
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"\"state_template\"", "\"config_entry_type\"", "template"},
		},
		{
			name: "get_details for template binary_sensor with delays",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "binary_sensor.template_test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "Template Binary",
							"device_class":  "motion",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "binary_sensor.template_test",
							Platform:      "template",
							ConfigEntryID: "config456",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return templateBinarySensorFlatOptions(), nil
				}
			},
			wantError: false,
			wantContains: []string{
				"Binary Sensor: Template Binary", "Template Configuration:",
				"Delay before turning on: 00:00:05", "Delay before turning off: 00:03:00",
				"Availability template: {{ true }}", "Device: dev123",
			},
		},
		{
			name: "get_details for template binary_sensor with delays (json)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "binary_sensor.template_test",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Template Binary"},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "binary_sensor.template_test",
							Platform:      "template",
							ConfigEntryID: "config456",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return templateBinarySensorFlatOptions(), nil
				}
			},
			wantError:    false,
			wantContains: []string{"\"delay_off\"", "\"minutes\":3", "\"device_id\":\"dev123\""},
		},
		{
			name: "get_details for non-template sensor (no enrichment)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.derivative_test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "5.5",
						Attributes: map[string]any{
							"friendly_name":       "Derivative Test",
							"unit_of_measurement": "W",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "sensor.derivative_test",
							Platform:      "derivative",
							ConfigEntryID: "config789",
						},
					}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Sensor: Derivative Test", "5.5"},
			wantNotContains: []string{"Template Configuration"},
		},
		{
			name: "get_details for sensor not in registry (graceful)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.unknown",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "123",
						Attributes: map[string]any{
							"friendly_name": "Unknown Sensor",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Sensor: Unknown Sensor", "123"},
			wantNotContains: []string{"Template Configuration"},
		},
		{
			name: "get_details for template sensor with empty options (graceful)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.template_empty",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "100",
						Attributes: map[string]any{
							"friendly_name": "Empty Template",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "sensor.template_empty",
							Platform:      "template",
							ConfigEntryID: "config_empty",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Sensor: Empty Template", "100"},
			wantNotContains: []string{"Template Configuration"},
		},
		{
			name: "get_details for sensor with GetEntityRegistry error (graceful)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.error_test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "99",
						Attributes: map[string]any{
							"friendly_name": "Error Test",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return nil, fmt.Errorf("registry unavailable")
				}
			},
			wantError:       false,
			wantContains:    []string{"Sensor: Error Test", "99"},
			wantNotContains: []string{"Template Configuration"},
		},
		{
			name: "get_details for template sensor with GetConfigEntry error (graceful)",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "sensor.config_error",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "77",
						Attributes: map[string]any{
							"friendly_name": "Config Error",
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "sensor.config_error",
							Platform:      "template",
							ConfigEntryID: "config_err",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return nil, fmt.Errorf("config entry not found")
				}
			},
			wantError:       false,
			wantContains:    []string{"Sensor: Config Error", "77"},
			wantNotContains: []string{"Template Configuration"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestManageHelper_GetDetails_TemplateSubtypeDomains pins the fix routing
// the 15 new template_* subtype domains (issue #206) to the same generic
// get_details path already used for climate/humidifier/select, instead of
// hitting "get_details is not supported for helper type: %s". Both formats
// now succeed: JSON always ignored helperType (issue #216's layer 1 fix
// additionally populates its detail map with the entity's real attributes),
// and natural format uses the generic fallback renderer added for #216
// instead of the "unsupported helper type" error it used to return.
func TestManageHelper_GetDetails_TemplateSubtypeDomains(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "get_details for template_cover entity with json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "cover.my_cover",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "closed",
						Attributes: map[string]any{
							"friendly_name": "My Cover",
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"cover.my_cover", "\"state\"", "\"closed\""},
		},
		{
			name: "get_details for template_light entity with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "light.my_light",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "My Light",
							"brightness":    float64(128),
						},
					}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Light", "My Light (light.my_light)", "State: on", "Brightness: 128"},
			wantNotContains: []string{"unsupported helper type", "get_details is not supported for helper type"},
		},
		{
			name: "get_details for template light reads availability and device from options",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "light.tpl",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						State:      "off",
						Attributes: map[string]any{"friendly_name": "Tpl Light"},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "light.tpl", Platform: "template", ConfigEntryID: "ce"},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{
						"state":        "{{ 'off' }}",
						"availability": "{{ true }}",
						"device_id":    "dev1",
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"\"availability_template\":\"{{ true }}\"", "\"device_id\":\"dev1\"", "\"state\":\"off\""},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// templateBinarySensorFlatOptions is the realistic FLAT options shape a
// template binary_sensor yields after GetConfigEntryOptions lifts the
// "additional_options" section children to the top level.
func templateBinarySensorFlatOptions() map[string]any {
	return map[string]any{
		"state":        "{{ states('binary_sensor.source') }}",
		"availability": "{{ true }}",
		"device_id":    "dev123",
		"delay_on":     map[string]any{"hours": 0.0, "minutes": 0.0, "seconds": 5.0},
		"delay_off":    map[string]any{"hours": 0.0, "minutes": 3.0, "seconds": 0.0},
	}
}

// TestAddTemplateSubtypeOptionsToDetails_ReturnsConsumedKeys pins that the
// subtype reader reports exactly the option keys it rendered (domain fields
// plus the universal availability/device_id), so the generic configuration
// block can omit them.
func TestAddTemplateSubtypeOptionsToDetails_ReturnsConsumedKeys(t *testing.T) {
	t.Parallel()

	details := map[string]any{}
	options := map[string]any{
		"value_template": "x",
		"turn_on":        map[string]any{"action": "switch.turn_on"},
		"availability":   "y",
		"unrelated":      1.0,
	}

	consumed := addTemplateSubtypeOptionsToDetails("switch", options, details)

	want := map[string]bool{"value_template": true, "turn_on": true, "availability": true}
	if !reflect.DeepEqual(want, consumed) {
		t.Errorf("consumed keys = %v, want %v", consumed, want)
	}
	if details["state_template"] != "x" {
		t.Errorf("state_template = %v, want x", details["state_template"])
	}
	if details["availability_template"] != "y" {
		t.Errorf("availability_template = %v, want y", details["availability_template"])
	}
	if _, found := details["unrelated"]; found {
		t.Errorf("unrelated option leaked into details: %v", details)
	}
}

// TestManageHelper_GetDetails_ClimateHumidifierSelectNaturalFormat pins the
// issue #216 fix for the three pre-existing (pre-#206) domains that hit
// handleGetDetailsGeneric: natural format must render real attributes
// instead of erroring with "unsupported helper type", and the attribute
// skiplist (friendly_name/supported_features/attribution) must not leak
// into the rendered detail while other attributes (e.g. device_class) do.
func TestManageHelper_GetDetails_ClimateHumidifierSelectNaturalFormat(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "get_details for climate with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "climate.thermostat",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "heat",
						Attributes: map[string]any{
							"friendly_name":       "Wohnzimmer",
							"current_temperature": 21.5,
							"temperature":         22.0,
							"min_temp":            float64(7),
							"max_temp":            float64(35),
							"supported_features":  float64(17),
							"attribution":         "Data from local sensor",
						},
					}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Climate", "Wohnzimmer (climate.thermostat)", "State: heat", "Current temperature: 21.5", "Max temp: 35"},
			wantNotContains: []string{"unsupported helper type", "Supported features", "Attribution"},
		},
		{
			name: "get_details for humidifier with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "humidifier.basement",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "Basement Humidifier",
							"humidity":      float64(45),
							"device_class":  "humidifier",
							"min_humidity":  float64(30),
							"max_humidity":  float64(70),
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Humidifier", "Basement Humidifier (humidifier.basement)", "State: on", "Device class: humidifier"},
		},
		{
			name: "get_details for select with natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "select.mode",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "eco",
						Attributes: map[string]any{
							"friendly_name": "Mode",
							"options":       []any{"eco", "comfort", "boost"},
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Select", "Mode (select.mode)", "State: eco", "Options: eco, comfort, boost"},
		},
		{
			name: "get_details for climate with json format includes generic attributes",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "climate.thermostat",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "heat",
						Attributes: map[string]any{
							"friendly_name":       "Wohnzimmer",
							"current_temperature": 21.5,
							"supported_features":  float64(17),
						},
					}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"climate.thermostat", "\"current_temperature\""},
			wantNotContains: []string{"\"supported_features\""},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestManageHelper_GetDetails_SirenValve pins finding G1 discovered while
// reviewing this branch: handleGetDetails' dispatch used a third
// hand-maintained domain list (beside buildHelperDetails' and
// FormatHelperDetail's switches) that never included siren/valve - the two
// entity domains switch_as_x can target alongside cover/fan/light/lock.
// Before this fix, get_details on a siren/valve switch_as_x wrapper hit
// "get_details is not supported for helper type" even though update/delete
// on the same entity worked fine.
func TestManageHelper_GetDetails_SirenValve(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "get_details for siren entity succeeds",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "siren.alarm_wrapper",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Alarm Wrapper"},
					}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Alarm Wrapper (siren.alarm_wrapper)", "State: on"},
			wantNotContains: []string{"not supported for helper type"},
		},
		{
			name: "get_details for valve entity succeeds",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "valve.garden_wrapper",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						State:      "closed",
						Attributes: map[string]any{"friendly_name": "Garden Wrapper"},
					}, nil
				}
			},
			wantError:       false,
			wantContains:    []string{"Garden Wrapper (valve.garden_wrapper)", "State: closed"},
			wantNotContains: []string{"not supported for helper type"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestHelperDetailBuilders_MatchDedicatedRenderers pins finding W4: the set
// of helper types buildHelperDetails gives a dedicated builder to must match
// exactly the set formatter.NaturalHelperFormatter gives a dedicated
// renderer to. This is the drift issue #216 was filed for (a type reaching
// the formatter without a case errored in natural format while JSON quietly
// ignored helperType) - both switches are now built from map registries so
// this test can compare their key sets directly instead of trusting the two
// switches were edited together by hand.
func TestHelperDetailBuilders_MatchDedicatedRenderers(t *testing.T) {
	t.Parallel()

	builderTypes := make([]string, 0, len(helperDetailBuilders))
	for t := range helperDetailBuilders {
		builderTypes = append(builderTypes, t)
	}
	slices.Sort(builderTypes)

	rendererTypes := formatter.DedicatedDetailTypes()

	if !slices.Equal(builderTypes, rendererTypes) {
		t.Fatalf("buildHelperDetails' dedicated builder types = %v, formatter's dedicated renderer types = %v - these must match exactly", builderTypes, rendererTypes)
	}
}

// TestBuildHelperDetails_GenericFallback_EntityIDCollision pins finding C1:
// a group helper's "entity_id" state attribute (HA's group platform reports
// its member list this way) must not silently overwrite the real entity_id
// this detail map is keyed on. group_type's enum (light/cover/switch/fan/
// lock) routes a group helper's entity through the generic fallback path
// (none of those domains has a dedicated builder), so this collision is
// reachable in practice, not merely hypothetical.
func TestBuildHelperDetails_GenericFallback_EntityIDCollision(t *testing.T) {
	t.Parallel()

	state := &homeassistant.Entity{
		EntityID: "light.my_group",
		State:    "on",
		Attributes: map[string]any{
			"friendly_name": "My Group",
			"entity_id":     []any{"light.living_room", "light.kitchen"},
			"state":         "attribute-shaped collision",
		},
	}

	details := buildHelperDetails(state, "light")

	if details["entity_id"] != "light.my_group" {
		t.Errorf("details[entity_id] = %v, want the real entity_id preserved, not overwritten by the member-list attribute", details["entity_id"])
	}
	members, ok := details["members"].([]any)
	if !ok || len(members) != 2 {
		t.Errorf("details[members] = %v, want the member list rescued from the entity_id attribute", details["members"])
	}
	if details["state"] != "on" {
		t.Errorf("details[state] = %v, want the real runtime state preserved, not overwritten by the colliding attribute", details["state"])
	}
	if details["attr_state"] != "attribute-shaped collision" {
		t.Errorf("details[attr_state] = %v, want the colliding attribute rescued under attr_state", details["attr_state"])
	}
}

// TestPutDetail_SecondCollision_LoopsPastOccupiedFallback pins the fix for a
// second review round's finding: putDetail's fallback target ("attr_<key>")
// can itself already be occupied by an attribute literally named that, and a
// single occupancy check silently drops one of the two values depending on
// Go's randomized map iteration order. Calling putDetail directly (rather
// than through addGenericDetails, whose iteration order can't be controlled
// from a test) pins the exact collision chain regardless of order: seeding
// "state" first (the pre-existing detail) means the incoming "state" attribute
// collides into "attr_state", and a second "attr_state" attribute must then
// advance past that to "attr_attr_state" rather than overwriting it.
func TestPutDetail_SecondCollision_LoopsPastOccupiedFallback(t *testing.T) {
	t.Parallel()

	// Order matters for the bug: "attr_state" must occupy the fallback slot
	// BEFORE the "state" attribute collides into it, matching the case where
	// Go's randomized map iteration in addGenericDetails visits attr_state
	// first. With a single occupancy check, the second putDetail call simply
	// overwrites the first attribute's value at "attr_state" instead of
	// advancing further.
	details := map[string]any{"state": "running"}
	putDetail(details, "attr_state", "colliding-attr_state-attr")
	putDetail(details, "state", "colliding-state-attr")

	if details["state"] != "running" {
		t.Errorf("details[state] = %v, want the pre-seeded runtime state preserved", details["state"])
	}
	if details["attr_state"] != "colliding-attr_state-attr" {
		t.Errorf("details[attr_state] = %v, want the attr_state attribute preserved, not overwritten by the later state collision", details["attr_state"])
	}
	if details["attr_attr_state"] != "colliding-state-attr" {
		t.Errorf("details[attr_attr_state] = %v, want the state collision to advance past the occupied fallback instead of overwriting it", details["attr_attr_state"])
	}
}

// TestPutDetail_EntityIDCollision_FallbackNamingUnchanged pins that fixing the
// second-collision case above did not change the existing entity_id -> members
// -> attr_entity_id naming for the single-collision case (a naive "loop from
// target" fix that advances from "members" instead of from "attr_"+key would
// silently rename this to attr_members).
func TestPutDetail_EntityIDCollision_FallbackNamingUnchanged(t *testing.T) {
	t.Parallel()

	details := map[string]any{"entity_id": "light.my_group", "members": "pre-existing-members-value"}
	putDetail(details, "entity_id", []any{"light.living_room", "light.kitchen"})

	if details["entity_id"] != "light.my_group" {
		t.Errorf("details[entity_id] = %v, want the real entity_id preserved", details["entity_id"])
	}
	if details["members"] != "pre-existing-members-value" {
		t.Errorf("details[members] = %v, want the pre-existing members detail preserved", details["members"])
	}
	got, ok := details["attr_entity_id"].([]any)
	if !ok || len(got) != 2 {
		t.Errorf("details[attr_entity_id] = %v, want the entity_id attribute rescued here (unchanged fallback naming)", details["attr_entity_id"])
	}
}

// TestManageHelper_GetDetails_TemplateLight_StateVsStateTemplate pins C1/W5:
// widening get_details' template-config enrichment to the 15 template_*
// subtype domains must not let a subtype's Jinja "state" template field
// overwrite the entity's real runtime state - nine of the fifteen subtypes
// reuse the arg name "state" for their template field, which is exactly
// issue #216's C1 collision, reintroduced inside its own fix if written
// unsuffixed. It must also surface a non-template (tplAction) field like
// turn_on, so get_details is actually useful for a template_light and not
// just a state/state_template pair.
func TestManageHelper_GetDetails_TemplateLight_StateVsStateTemplate(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "get_details for template_light natural format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "light.my_template_light",
				"format":    "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: entityID,
						State:    "on",
						Attributes: map[string]any{
							"friendly_name": "My Light",
							"brightness":    float64(128),
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "light.my_template_light",
							Platform:      "template",
							ConfigEntryID: "config456",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{
						"state": "{{ is_state('switch.wrapped', 'on') }}",
						"turn_on": []any{
							map[string]any{"action": "switch.turn_on", "target": map[string]any{"entity_id": "switch.wrapped"}},
						},
						"turn_off": []any{
							map[string]any{"action": "switch.turn_off", "target": map[string]any{"entity_id": "switch.wrapped"}},
						},
					}, nil
				}
			},
			wantError: false,
			wantContains: []string{
				"State: on",
				"State template: {{ is_state('switch.wrapped', 'on') }}",
				"Turn on:",
				"switch.turn_on",
			},
			wantNotContains: []string{"State: {{ is_state"},
		},
		{
			name: "get_details for template_light json format",
			args: map[string]any{
				"action":    "get_details",
				"entity_id": "light.my_template_light",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   entityID,
						State:      "on",
						Attributes: map[string]any{"friendly_name": "My Light"},
					}, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID:      "light.my_template_light",
							Platform:      "template",
							ConfigEntryID: "config456",
						},
					}, nil
				}
				m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{
						"state": "{{ is_state('switch.wrapped', 'on') }}",
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{`"state":"on"`, `"state_template":"{{ is_state('switch.wrapped', 'on') }}"`},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}
