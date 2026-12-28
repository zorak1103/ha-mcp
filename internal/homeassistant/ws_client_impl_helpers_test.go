package homeassistant

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWSClientImpl_ListHelpers(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "input_boolean.guest_mode", State: "off"},
		{EntityID: "input_number.temperature_target", State: "21"},
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "input_text.welcome_message", State: "Hello"},
		{EntityID: "input_select.house_mode", State: "home"},
		{EntityID: "input_datetime.alarm_time", State: "07:00:00"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			return nil, errors.New("unexpected command")
		},
	})

	ctx := context.Background()
	helpers, err := impl.ListHelpers(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(helpers) != 5 {
		t.Errorf("got %d helpers, want 5", len(helpers))
	}
}

func TestWSClientImplWithSender_ListHelpers(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "input_boolean.test", State: "on"},
		{EntityID: "input_number.value", State: "50"},
		{EntityID: "input_text.msg", State: "hello"},
		{EntityID: "input_select.mode", State: "home"},
		{EntityID: "input_datetime.alarm", State: "08:00"},
		{EntityID: "light.test", State: "on"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	helpers, err := client.ListHelpers(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(helpers) != 5 {
		t.Errorf("got %d helpers, want 5", len(helpers))
	}
}

func TestWSClientImplWithSender_CreateHelper(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "input_boolean/create" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			// CreateHelper no longer sends platform_id for create - HA derives entity ID from name
			if _, hasID := params["input_boolean_id"]; hasID {
				t.Errorf("unexpected input_boolean_id in create params")
			}
			if params["name"] != "Test Helper" {
				t.Errorf("name mismatch: %v", params["name"])
			}
			return makeWSResultMsg(nil), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.CreateHelper(context.Background(), HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": "Test Helper"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_UpdateHelper(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "input_number/update" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["input_number_id"] != "test" {
				t.Errorf("id mismatch: %v", params["input_number_id"])
			}
			return makeWSResultMsg(nil), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.UpdateHelper(context.Background(), "test", HelperConfig{
		Platform: "input_number",
		Config:   map[string]any{"min": 0, "max": 100},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_UpdateHelper_FullEntityID(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "input_number/update" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			// Full entity_id ("input_number.test") must be stripped to the bare id
			// before being sent as "input_number_id" - HA rejects a prefixed value.
			if params["input_number_id"] != "test" {
				t.Errorf("id mismatch: %v", params["input_number_id"])
			}
			return makeWSResultMsg(nil), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.UpdateHelper(context.Background(), "input_number.test", HelperConfig{
		Platform: "input_number",
		Config:   map[string]any{"min": 0, "max": 100},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_UpdateHelper_ConfigEntryPlatformRejected(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			t.Fatalf("SendCommand should not be called for config-entry platform, got cmdType: %s", cmdType)
			return nil, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.UpdateHelper(context.Background(), "sensor.my_template", HelperConfig{
		Platform: "sensor",
		Config:   map[string]any{"state": "{{ 42 }}"},
	})

	if err == nil {
		t.Fatal("expected error for config-entry platform")
	}
	if !strings.Contains(err.Error(), "sensor") || !strings.Contains(err.Error(), "options flow") {
		t.Errorf("error should explain config-entry helpers require options flow: %v", err)
	}
}

func TestWSClientImplWithSender_DeleteHelper(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "input_boolean/delete" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["input_boolean_id"] != "test" {
				t.Errorf("id mismatch: %v", params["input_boolean_id"])
			}
			return makeWSResultMsg(nil), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.DeleteHelper(context.Background(), "input_boolean.test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_DeleteHelper_UnknownPlatform(t *testing.T) {
	t.Parallel()

	client := newWSClientImplWithSender(&mockWSClientSender{})
	err := client.DeleteHelper(context.Background(), "unknown.test")

	if err == nil {
		t.Fatal("expected error for unknown platform")
	}
	if !strings.Contains(err.Error(), "unable to determine platform") {
		t.Errorf("error should mention platform: %v", err)
	}
}

func TestWSClientImplWithSender_DeleteHelper_ConfigEntryPlatformRejected(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			t.Fatalf("SendCommand should not be called for config-entry platform, got cmdType: %s", cmdType)
			return nil, nil
		},
	}

	// "group" is a Config Entry platform (see configEntryPlatforms) even though
	// extractPlatform recognizes its entity_id prefix - there is no group/delete
	// WS command, so this must be rejected rather than sent as unknown_command.
	client := newWSClientImplWithSender(mock)
	err := client.DeleteHelper(context.Background(), "group.my_group")

	if err == nil {
		t.Fatal("expected error for config-entry platform")
	}
	if !strings.Contains(err.Error(), "group") {
		t.Errorf("error should mention platform: %v", err)
	}
}

func TestWSClientImplWithSender_SetHelperValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		entityID string
		value    any
		service  string
	}{
		{"input_boolean_on", "input_boolean.test", true, "turn_on"},
		{"input_boolean_off", "input_boolean.test", false, "turn_off"},
		{"input_number", "input_number.test", 50.0, "set_value"},
		{"input_text", "input_text.test", "hello", "set_value"},
		{"input_select", "input_select.test", "option1", "select_option"},
		{"input_datetime_string", "input_datetime.test", "2024-01-01 08:00:00", "set_datetime"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					if params["service"] != tt.service {
						t.Errorf("service mismatch: got %v, want %v", params["service"], tt.service)
					}
					return makeWSResultMsg(map[string]any{}), nil
				},
			}

			client := newWSClientImplWithSender(mock)
			err := client.SetHelperValue(context.Background(), tt.entityID, tt.value)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestWSClientImplWithSender_SetHelperValue_DatetimeMap(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			serviceData := params["service_data"].(map[string]any)
			if serviceData["time"] != "08:00" {
				t.Errorf("time mismatch: %v", serviceData["time"])
			}
			return makeWSResultMsg(map[string]any{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.SetHelperValue(context.Background(), "input_datetime.test", map[string]any{"time": "08:00"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_SetHelperValue_InvalidBoolean(t *testing.T) {
	t.Parallel()

	client := newWSClientImplWithSender(&mockWSClientSender{})
	err := client.SetHelperValue(context.Background(), "input_boolean.test", "not_a_bool")

	if err == nil {
		t.Fatal("expected error for invalid boolean value")
	}
	if !strings.Contains(err.Error(), "requires a boolean value") {
		t.Errorf("error should mention boolean: %v", err)
	}
}

func TestWSClientImplWithSender_SetHelperValue_UnknownPlatform(t *testing.T) {
	t.Parallel()

	client := newWSClientImplWithSender(&mockWSClientSender{})
	err := client.SetHelperValue(context.Background(), "unknown.test", "value")

	if err == nil {
		t.Fatal("expected error for unknown platform")
	}
}

func TestWSClientImplWithSender_GetHelperConfig_Schedule(t *testing.T) {
	t.Parallel()

	schedules := []map[string]any{
		{"id": "test", "name": "Test Schedule", "monday": []map[string]any{{"from": "08:00", "to": "09:00"}}},
		{"id": "other", "name": "Other"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "schedule/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(schedules), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	config, err := client.GetHelperConfig(context.Background(), "schedule", "schedule.test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if config["name"] != "Test Schedule" {
		t.Errorf("name mismatch: %v", config["name"])
	}
}

func TestWSClientImplWithSender_GetHelperConfig_NotFound(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg([]map[string]any{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHelperConfig(context.Background(), "schedule", "nonexistent")

	if err == nil {
		t.Fatal("expected error for not found schedule")
	}
	if !strings.Contains(err.Error(), "schedule not found") {
		t.Errorf("error should mention not found: %v", err)
	}
}

// TestWSClientImplWithSender_GetHelperConfig_RejectsConfigEntryPlatform
// mirrors UpdateHelper's own isWSHelperPlatform gate: a Config Entry
// platform (e.g. "threshold") has no "<platform>/list" WS command, so
// GetHelperConfig must reject it before sending a command HA never
// registered, rather than surfacing HA's opaque unknown_command error.
func TestWSClientImplWithSender_GetHelperConfig_RejectsConfigEntryPlatform(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			t.Fatal("SendCommand must not be called for a non-WS-helper platform")
			return nil, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHelperConfig(context.Background(), "threshold", "binary_sensor.test")

	if err == nil {
		t.Fatal("expected error for a config-entry platform")
	}
	if !strings.Contains(err.Error(), "config-entry helpers") {
		t.Errorf("error should explain the config-entry-helper gate: %v", err)
	}
}

func TestWSClientImplWithSender_ListHelpers_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("get states error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.ListHelpers(context.Background())

	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestWSClientImplWithSender_CreateHelper_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("create failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.CreateHelper(context.Background(), HelperConfig{Platform: "input_boolean"})

	if err == nil || !strings.Contains(err.Error(), "create helper failed") {
		t.Errorf("expected create helper failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_UpdateHelper_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("update failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.UpdateHelper(context.Background(), "test", HelperConfig{Platform: "input_boolean"})

	if err == nil || !strings.Contains(err.Error(), "update helper failed") {
		t.Errorf("expected update helper failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_DeleteHelper_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("delete failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.DeleteHelper(context.Background(), "input_boolean.test")

	if err == nil || !strings.Contains(err.Error(), "delete helper failed") {
		t.Errorf("expected delete helper failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetHelperConfig_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("list failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHelperConfig(context.Background(), "schedule", "test")

	if err == nil || !strings.Contains(err.Error(), "get schedule list failed") {
		t.Errorf("expected get schedule list failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetHelperConfig_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHelperConfig(context.Background(), "schedule", "test")

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_CreateHelper_NoID(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "input_text/create" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			// ID should not be present when not provided
			if _, hasID := params["input_text_id"]; hasID {
				t.Error("input_text_id should not be set when not provided")
			}
			if params["name"] != "Test Text" {
				t.Errorf("name mismatch: %v", params["name"])
			}
			return makeWSResultMsg(nil), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.CreateHelper(context.Background(), HelperConfig{
		Platform: "input_text",
		Config:   map[string]any{"name": "Test Text"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_SetHelperValue_UnsupportedPlatform(t *testing.T) {
	t.Parallel()

	client := newWSClientImplWithSender(&mockWSClientSender{})
	err := client.SetHelperValue(context.Background(), "schedule.test", "value")

	if err == nil || !strings.Contains(err.Error(), "unsupported helper platform") {
		t.Errorf("expected unsupported helper platform error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetHelperConfig_NoMatchingID(t *testing.T) {
	t.Parallel()

	schedules := []map[string]any{
		{"id": "other", "name": "Other Schedule"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(schedules), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHelperConfig(context.Background(), "schedule", "schedule.nonexistent")

	if err == nil || !strings.Contains(err.Error(), "schedule not found") {
		t.Errorf("expected schedule not found error, got: %v", err)
	}
}

func TestWSClientImplWithSender_SetHelperValue_DatetimeOtherValue(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			serviceData := params["service_data"].(map[string]any)
			// The int value should be set as datetime
			if serviceData["datetime"] != 123456789 {
				t.Errorf("datetime mismatch: %v", serviceData["datetime"])
			}
			return makeWSResultMsg(map[string]any{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	// Test with an int value (not string or map)
	err := client.SetHelperValue(context.Background(), "input_datetime.test", 123456789)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
