package formatter

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestNaturalFormatter_FormatEntity(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	tests := []struct {
		name     string
		entity   homeassistant.Entity
		contains []string
	}{
		{
			name: "light on with brightness",
			entity: homeassistant.Entity{
				EntityID: "light.living_room",
				State:    "on",
				Attributes: map[string]any{
					"friendly_name": "Living Room Light",
					"brightness":    204, // 80%
				},
				LastChanged: now.Add(-2 * time.Hour),
			},
			contains: []string{"Living Room Light", "light.living_room", "is on", "80% brightness", "2 hours ago"},
		},
		{
			name: "light off",
			entity: homeassistant.Entity{
				EntityID: "light.bedroom",
				State:    "off",
				Attributes: map[string]any{
					"friendly_name": "Bedroom Light",
				},
				LastChanged: now.Add(-30 * time.Minute),
			},
			contains: []string{"Bedroom Light", "light.bedroom", "is off", "30 mins ago"},
		},
		{
			name: "climate heating",
			entity: homeassistant.Entity{
				EntityID: "climate.thermostat",
				State:    "heat",
				Attributes: map[string]any{
					"friendly_name":       "Thermostat",
					"current_temperature": 21.5,
					"temperature":         23.0,
				},
				LastChanged: now.Add(-1 * time.Hour),
			},
			contains: []string{"Thermostat", "climate.thermostat", "is heat", "21.5°", "target: 23.0°"},
		},
		{
			name: "sensor with unit",
			entity: homeassistant.Entity{
				EntityID: "sensor.temperature",
				State:    "22.5",
				Attributes: map[string]any{
					"friendly_name":       "Temperature Sensor",
					"unit_of_measurement": "°C",
				},
				LastChanged: now.Add(-5 * time.Minute),
			},
			contains: []string{"Temperature Sensor", "sensor.temperature", "is 22.5 °C"},
		},
		{
			name: "binary_sensor motion detected",
			entity: homeassistant.Entity{
				EntityID: "binary_sensor.motion",
				State:    "on",
				Attributes: map[string]any{
					"friendly_name": "Motion Sensor",
					"device_class":  "motion",
				},
				LastChanged: now.Add(-1 * time.Minute),
			},
			contains: []string{"Motion Sensor", "binary_sensor.motion", "detected motion", "1 min ago"},
		},
		{
			name: "binary_sensor door open",
			entity: homeassistant.Entity{
				EntityID: "binary_sensor.front_door",
				State:    "on",
				Attributes: map[string]any{
					"friendly_name": "Front Door",
					"device_class":  "door",
				},
				LastChanged: now.Add(-10 * time.Minute),
			},
			contains: []string{"Front Door", "binary_sensor.front_door", "is open"},
		},
		{
			name: "media player playing",
			entity: homeassistant.Entity{
				EntityID: "media_player.speaker",
				State:    "playing",
				Attributes: map[string]any{
					"friendly_name": "Living Room Speaker",
					"media_title":   "Bohemian Rhapsody",
					"media_artist":  "Queen",
				},
				LastChanged: now.Add(-15 * time.Minute),
			},
			contains: []string{"Living Room Speaker", "media_player.speaker", "is playing", "Bohemian Rhapsody", "by Queen"},
		},
		{
			name: "update available",
			entity: homeassistant.Entity{
				EntityID: "update.home_assistant_core",
				State:    "on",
				Attributes: map[string]any{
					"title":             "Home Assistant Core Update",
					"installed_version": "2024.1.0",
					"latest_version":    "2024.1.5",
				},
				LastChanged: now.Add(-1 * time.Hour),
			},
			contains: []string{"Home Assistant Core Update", "update.home_assistant_core", "Update available", "2024.1.0", "2024.1.5"},
		},
		{
			name: "update up to date",
			entity: homeassistant.Entity{
				EntityID: "update.hacs",
				State:    "off",
				Attributes: map[string]any{
					"title":             "HACS",
					"installed_version": "1.34.0",
					"latest_version":    "1.34.0",
				},
				LastChanged: now.Add(-2 * time.Hour),
			},
			contains: []string{"HACS", "update.hacs", "Up to date", "1.34.0"},
		},
		{
			name: "update in progress",
			entity: homeassistant.Entity{
				EntityID: "update.esphome",
				State:    "on",
				Attributes: map[string]any{
					"title":             "ESPHome",
					"installed_version": "2023.12.0",
					"latest_version":    "2024.1.0",
					"in_progress":       true,
				},
				LastChanged: now.Add(-5 * time.Minute),
			},
			contains: []string{"ESPHome", "update.esphome", "Installing update"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := f.FormatEntity(context.Background(), tt.entity)
			if err != nil {
				t.Fatalf("FormatEntity() error = %v", err)
			}

			for _, expected := range tt.contains {
				if !strings.Contains(result, expected) {
					t.Errorf("FormatEntity() = %q, want to contain %q", result, expected)
				}
			}
		})
	}
}

func TestNaturalFormatter_FormatEntity_CanonicalShape(t *testing.T) {
	t.Parallel()
	f := NewNaturalFormatter()

	entity := homeassistant.Entity{
		EntityID:   "light.living_room",
		State:      "on",
		Attributes: map[string]any{"friendly_name": "Living Room Light"},
	}

	result, err := f.FormatEntity(context.Background(), entity)
	if err != nil {
		t.Fatalf("FormatEntity() error = %v", err)
	}

	nameIdx := strings.Index(result, "Living Room Light")
	idIdx := strings.Index(result, "(light.living_room)")
	stateIdx := strings.Index(result, "is on")
	if nameIdx == -1 || idIdx == -1 || stateIdx == -1 {
		t.Fatalf("expected name, parenthesized id, and state all present, got: %q", result)
	}
	if nameIdx >= idIdx || idIdx >= stateIdx {
		t.Errorf("expected order name < (id) < state, got positions %d, %d, %d in: %q", nameIdx, idIdx, stateIdx, result)
	}
}

// TestNaturalFormatter_FormatEntity_NoFriendlyName verifies that when an entity has
// no friendly_name/title attribute (GetFriendlyName falls back to the entity_id itself),
// the formatted line does not duplicate the entity_id in parentheses.
func TestNaturalFormatter_FormatEntity_NoFriendlyName(t *testing.T) {
	t.Parallel()
	f := NewNaturalFormatter()

	entity := homeassistant.Entity{
		EntityID:   "light.kitchen",
		State:      "on",
		Attributes: map[string]any{},
	}

	result, err := f.FormatEntity(context.Background(), entity)
	if err != nil {
		t.Fatalf("FormatEntity() error = %v", err)
	}

	if strings.Contains(result, "(light.kitchen)") {
		t.Errorf("FormatEntity() = %q, expected no parenthesized duplication of entity_id", result)
	}
	if count := strings.Count(result, "light.kitchen"); count != 1 {
		t.Errorf("FormatEntity() = %q, expected entity_id to appear exactly once, got %d", result, count)
	}
	if !strings.Contains(result, "light.kitchen is on") {
		t.Errorf("FormatEntity() = %q, expected %q to be followed directly by %q", result, "light.kitchen", "is on")
	}
}

// TestNaturalFormatter_FormatEntity_SanitizesName verifies that a hostile
// friendly_name (friendly_name is user-controlled HA state) cannot forge a fake
// "(entity_id)" suffix or inject extra lines into the output.
func TestNaturalFormatter_FormatEntity_SanitizesName(t *testing.T) {
	t.Parallel()
	f := NewNaturalFormatter()

	entity := homeassistant.Entity{
		EntityID:   "light.kitchen",
		State:      "on",
		Attributes: map[string]any{"friendly_name": "Kitchen (light.hallway) is off\nExtra Line"},
	}

	result, err := f.FormatEntity(context.Background(), entity)
	if err != nil {
		t.Fatalf("FormatEntity() error = %v", err)
	}

	if strings.Contains(result, "\n") {
		t.Errorf("FormatEntity() = %q, must not contain raw newlines from friendly_name", result)
	}
	if count := strings.Count(result, "("); count != 1 {
		t.Errorf("FormatEntity() = %q, expected exactly one parenthesized token (the real entity_id), got %d", result, count)
	}
	if !strings.Contains(result, "(light.kitchen)") {
		t.Errorf("FormatEntity() = %q, expected the real entity_id (light.kitchen) to be the parenthesized token", result)
	}
}

func TestNaturalFormatter_FormatEntities_Empty(t *testing.T) {
	f := NewNaturalFormatter()
	result, err := f.FormatEntities(context.Background(), nil, EntityListOptions{})
	if err != nil {
		t.Fatalf("FormatEntities() error = %v", err)
	}
	if result != "No entities found." {
		t.Errorf("FormatEntities() = %q, want %q", result, "No entities found.")
	}
}

func TestNaturalFormatter_FormatEntities_Summary(t *testing.T) {
	f := NewNaturalFormatter()

	entities := []homeassistant.Entity{
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "light.bedroom", State: "off"},
		{EntityID: "sensor.temperature", State: "22.5"},
		{EntityID: "sensor.humidity", State: "unavailable"},
	}

	result, err := f.FormatEntities(context.Background(), entities, EntityListOptions{
		IncludeSummary: true,
	})
	if err != nil {
		t.Fatalf("FormatEntities() error = %v", err)
	}

	// Should contain total count
	if !strings.Contains(result, "4 entities total") {
		t.Errorf("FormatEntities() should contain total count, got %q", result)
	}

	// Should contain domain counts
	if !strings.Contains(result, "light: 2") {
		t.Errorf("FormatEntities() should contain light count, got %q", result)
	}

	// Should contain unavailable warning
	if !strings.Contains(result, "1 entities unavailable") {
		t.Errorf("FormatEntities() should contain unavailable warning, got %q", result)
	}
}

func TestNaturalFormatter_FormatEntities_GroupByDomain(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entities := []homeassistant.Entity{
		{EntityID: "light.living_room", State: "on", Attributes: map[string]any{"friendly_name": "Living Room Light"}, LastChanged: now.Add(-2 * time.Hour)},
		{EntityID: "light.bedroom", State: "off", Attributes: map[string]any{"friendly_name": "Bedroom Light"}},
		{EntityID: "sensor.temperature", State: "22.5", Attributes: map[string]any{"friendly_name": "Temperature"}},
	}

	result, err := f.FormatEntities(context.Background(), entities, EntityListOptions{
		GroupByDomain: true,
		Verbose:       true,
	})
	if err != nil {
		t.Fatalf("FormatEntities() error = %v", err)
	}

	// Should contain domain headers
	if !strings.Contains(result, "**light**") {
		t.Errorf("FormatEntities() should contain light header, got %q", result)
	}
	if !strings.Contains(result, "(1 on, 1 off)") {
		t.Errorf("FormatEntities() should contain on/off count, got %q", result)
	}
	// group_by=domain must honor verbose like every other group_by mode — before this
	// fix it silently always rendered non-verbose lines.
	if !strings.Contains(result, "Changed") {
		t.Errorf("FormatEntities(GroupByDomain=true, Verbose=true) should include the \"Changed X ago\" suffix, got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_Empty_EntityExists(t *testing.T) {
	f := NewNaturalFormatter()
	result, err := f.FormatHistory(context.Background(), "light.test", nil, HistoryOptions{EntityExists: true})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	expectedPhrases := []string{
		"No history found",
		"Possible reasons",
		"excluded from recorder",
		"newly created",
		"No state changes",
	}

	for _, phrase := range expectedPhrases {
		if !strings.Contains(result, phrase) {
			t.Errorf("FormatHistory() = %q, want to contain %q", result, phrase)
		}
	}

	// Should NOT contain entity not found message
	if strings.Contains(result, "was not found") {
		t.Errorf("FormatHistory() should not contain 'was not found' for existing entity, got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_Empty_EntityNotFound(t *testing.T) {
	f := NewNaturalFormatter()
	result, err := f.FormatHistory(context.Background(), "light.test", nil, HistoryOptions{EntityExists: false})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	expectedPhrases := []string{
		"was not found",
		"verify",
		"entity_id",
		"spelled correctly",
	}

	for _, phrase := range expectedPhrases {
		if !strings.Contains(result, phrase) {
			t.Errorf("FormatHistory() = %q, want to contain %q", result, phrase)
		}
	}

	// Should NOT contain generic "no history" tips
	if strings.Contains(result, "excluded from recorder") {
		t.Errorf("FormatHistory() should not contain recorder tips for non-existent entity, got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_WithEntries(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entries := []homeassistant.HistoryEntry{
		{
			EntityID:    "light.living_room",
			State:       "on",
			Attributes:  map[string]any{"friendly_name": "Living Room Light"},
			LastChanged: float64(now.Add(-1 * time.Hour).Unix()),
		},
		{
			EntityID:    "light.living_room",
			State:       "off",
			Attributes:  map[string]any{"friendly_name": "Living Room Light"},
			LastChanged: float64(now.Add(-2 * time.Hour).Unix()),
		},
	}

	result, err := f.FormatHistory(context.Background(), "light.living_room", entries, HistoryOptions{Limit: 10})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	if !strings.Contains(result, "Living Room Light") {
		t.Errorf("FormatHistory() should contain friendly name, got %q", result)
	}
	if !strings.Contains(result, "2 state changes") {
		t.Errorf("FormatHistory() should contain state change count, got %q", result)
	}
	// Entries always shown with absolute timestamps
	if !strings.Contains(result, "→ on") {
		t.Errorf("FormatHistory() should contain '→ on', got %q", result)
	}
	if !strings.Contains(result, "2024-01-15 11:00") {
		t.Errorf("FormatHistory() should contain timestamp '2024-01-15 11:00', got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_VerboseShowsAttributes(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entries := []homeassistant.HistoryEntry{
		{
			State: "on",
			Attributes: map[string]any{
				"friendly_name": "Kitchen Light",
				"brightness":    float64(200),
				"color_temp":    float64(350),
			},
			LastChanged: float64(now.Add(-30 * time.Minute).Unix()),
		},
	}

	result, err := f.FormatHistory(context.Background(), "light.kitchen", entries, HistoryOptions{Verbose: true, Limit: 10})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	if !strings.Contains(result, "brightness=200") {
		t.Errorf("FormatHistory() verbose should contain 'brightness=200', got %q", result)
	}
	if !strings.Contains(result, "color_temp=350") {
		t.Errorf("FormatHistory() verbose should contain 'color_temp=350', got %q", result)
	}
	// friendly_name should be in header but not as attribute
	if !strings.Contains(result, "Kitchen Light") {
		t.Errorf("FormatHistory() should contain friendly name in header, got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_LimitTruncation(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entries := make([]homeassistant.HistoryEntry, 5)
	for i := range 5 {
		entries[i] = homeassistant.HistoryEntry{
			State:       fmt.Sprintf("state_%d", i),
			LastChanged: float64(now.Add(-time.Duration(i) * time.Hour).Unix()),
		}
	}

	result, err := f.FormatHistory(context.Background(), "sensor.test", entries, HistoryOptions{Limit: 3})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	if !strings.Contains(result, "…and 2 more") {
		t.Errorf("FormatHistory() should contain '…and 2 more', got %q", result)
	}
	if strings.Contains(result, "state_3") || strings.Contains(result, "state_4") {
		t.Errorf("FormatHistory() should not show entries beyond limit, got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_NegativeLimitShowsNoEntries(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entries := make([]homeassistant.HistoryEntry, 5)
	for i := range 5 {
		entries[i] = homeassistant.HistoryEntry{
			State:       fmt.Sprintf("state_%d", i),
			LastChanged: float64(now.Add(-time.Duration(i) * time.Hour).Unix()),
		}
	}

	result, err := f.FormatHistory(context.Background(), "sensor.test", entries, HistoryOptions{Limit: -1})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	// A negative limit shows nothing and reports every entry as omitted - not len+1.
	if !strings.Contains(result, "…and 5 more") {
		t.Errorf("FormatHistory() should contain '…and 5 more', got %q", result)
	}
	if strings.Contains(result, "state_0") {
		t.Errorf("FormatHistory() should not show any entry for a negative limit, got %q", result)
	}
}

func TestNaturalFormatter_FormatHistory_ZeroLimitDefaultsToTwenty(t *testing.T) {
	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entries := make([]homeassistant.HistoryEntry, 25)
	for i := range entries {
		entries[i] = homeassistant.HistoryEntry{
			State:       fmt.Sprintf("state_%d", i),
			LastChanged: float64(now.Add(-time.Duration(i) * time.Hour).Unix()),
		}
	}

	result, err := f.FormatHistory(context.Background(), "sensor.test", entries, HistoryOptions{})
	if err != nil {
		t.Fatalf("FormatHistory() error = %v", err)
	}

	if !strings.Contains(result, "…and 5 more") {
		t.Errorf("FormatHistory() should contain '…and 5 more', got %q", result)
	}
	if !strings.Contains(result, "→ state_19") || strings.Contains(result, "→ state_20") {
		t.Errorf("FormatHistory() should show exactly the first 20 entries, got %q", result)
	}
}

func TestNaturalFormatter_FormatServiceSuccess(t *testing.T) {
	f := NewNaturalFormatter()

	tests := []struct {
		name     string
		domain   string
		service  string
		targets  []string
		data     map[string]any
		contains string
	}{
		{
			name:     "turn_on single target",
			domain:   "light",
			service:  "turn_on",
			targets:  []string{"light.living_room"},
			data:     nil,
			contains: "Turned on light.living_room",
		},
		{
			name:     "turn_off multiple targets",
			domain:   "light",
			service:  "turn_off",
			targets:  []string{"light.living_room", "light.bedroom"},
			data:     nil,
			contains: "Turned off 2 entities",
		},
		{
			name:     "no targets",
			domain:   "homeassistant",
			service:  "reload",
			targets:  nil,
			data:     nil,
			contains: "Reloaded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := f.FormatServiceSuccess(context.Background(), tt.domain, tt.service, tt.targets, tt.data)
			if err != nil {
				t.Fatalf("FormatServiceSuccess() error = %v", err)
			}
			if !strings.Contains(result, tt.contains) {
				t.Errorf("FormatServiceSuccess() = %q, want to contain %q", result, tt.contains)
			}
		})
	}
}

func TestNaturalFormatter_FormatServiceResponse(t *testing.T) {
	f := NewNaturalFormatter()
	largeValue := strings.Repeat("x", 10000)

	result, err := f.FormatServiceResponse(context.Background(), "weather", "get_forecasts", []string{"weather.home"}, map[string]any{
		"weather.home": map[string]any{"forecast": largeValue},
	})
	if err != nil {
		t.Fatalf("FormatServiceResponse() error = %v", err)
	}
	for _, want := range []string{"OK Called weather.get_forecasts weather.home.", "Response:", "Response truncated", "State changes were not polled"} {
		if !strings.Contains(result, want) {
			t.Errorf("FormatServiceResponse() = %q, want to contain %q", result, want)
		}
	}
	if strings.Contains(result, largeValue) {
		t.Error("FormatServiceResponse() returned the complete oversized payload")
	}

	empty, err := f.FormatServiceResponse(context.Background(), "recorder", "get_statistics", nil, nil)
	if err != nil {
		t.Fatalf("FormatServiceResponse() empty error = %v", err)
	}
	if !strings.Contains(empty, "service returned no response data") {
		t.Errorf("empty response = %q, want no-response message", empty)
	}
}

func TestNaturalFormatter_FormatServiceResponse_UnicodePayloadStaysBounded(t *testing.T) {
	f := NewNaturalFormatter()
	result, err := f.FormatServiceResponse(context.Background(), "weather", "get_forecasts", nil, map[string]any{
		"weather.home": strings.Repeat("界", 9000),
	})
	if err != nil {
		t.Fatalf("FormatServiceResponse() error = %v", err)
	}
	if len(result) >= maxServiceResponseChars+512 {
		t.Errorf("FormatServiceResponse() length = %d, want less than %d", len(result), maxServiceResponseChars+512)
	}
}

func TestNaturalFormatter_FormatServiceResponse_AlwaysReportsSkippedPolling(t *testing.T) {
	f := NewNaturalFormatter()
	result, err := f.FormatServiceResponse(context.Background(), "recorder", "get_statistics", nil, map[string]any{
		"sensor.temperature": map[string]any{"mean": 21.5},
	})
	if err != nil {
		t.Fatalf("FormatServiceResponse() error = %v", err)
	}
	if !strings.Contains(result, "State changes were not polled") {
		t.Errorf("FormatServiceResponse() = %q, want skipped-polling caveat", result)
	}
}

func TestNaturalFormatter_FormatServiceResponse_ExactLimitIsNotTruncated(t *testing.T) {
	f := NewNaturalFormatter()
	value := strings.Repeat("x", maxServiceResponseChars-17)
	response := map[string]any{"value": value}
	payload, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		t.Fatalf("json.MarshalIndent() error = %v", err)
	}
	if len(payload) != maxServiceResponseChars {
		t.Fatalf("test payload size = %d, want %d", len(payload), maxServiceResponseChars)
	}

	result, err := f.FormatServiceResponse(context.Background(), "test", "respond", nil, response)
	if err != nil {
		t.Fatalf("FormatServiceResponse() error = %v", err)
	}
	if strings.Contains(result, "Response truncated") {
		t.Errorf("FormatServiceResponse() truncated exact-limit payload: %s", result)
	}
}

func TestNaturalFormatter_FormatError(t *testing.T) {
	f := NewNaturalFormatter()
	err := &testError{msg: "connection refused"}
	result := f.FormatError(context.Background(), err)

	if !strings.Contains(result, "Error:") {
		t.Errorf("FormatError() = %q, want to contain 'Error:'", result)
	}
	if !strings.Contains(result, "connection refused") {
		t.Errorf("FormatError() = %q, want to contain error message", result)
	}
}

// testError is a simple error for testing
type testError struct {
	msg string
}

func (e *testError) Error() string {
	return e.msg
}

// TestNaturalFormatter_BinarySensorDeviceClasses verifies device-class-specific
// formatting for binary_sensor entities that were not yet covered.
func TestNaturalFormatter_BinarySensorDeviceClasses(t *testing.T) {
	t.Parallel()

	f := NewNaturalFormatter()

	tests := []struct {
		name        string
		deviceClass string
		state       string
		wantContain string
	}{
		{
			name:        "window open",
			deviceClass: "window",
			state:       "on",
			wantContain: "is open",
		},
		{
			name:        "window closed",
			deviceClass: "window",
			state:       "off",
			wantContain: "is closed",
		},
		{
			name:        "occupancy occupied",
			deviceClass: "occupancy",
			state:       "on",
			wantContain: "is occupied",
		},
		{
			name:        "occupancy not occupied",
			deviceClass: "occupancy",
			state:       "off",
			wantContain: "is not occupied",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			entity := homeassistant.Entity{
				EntityID: "binary_sensor.test",
				State:    tt.state,
				Attributes: map[string]any{
					"friendly_name": "Test Sensor",
					"device_class":  tt.deviceClass,
				},
			}

			result, err := f.FormatEntity(context.Background(), entity)
			if err != nil {
				t.Fatalf("FormatEntity() error = %v", err)
			}
			if !strings.Contains(result, tt.wantContain) {
				t.Errorf("FormatEntity() = %q, want to contain %q", result, tt.wantContain)
			}
		})
	}
}

// TestNaturalFormatter_ClimateOff verifies climate entity formatting when state is "off".
func TestNaturalFormatter_ClimateOff(t *testing.T) {
	t.Parallel()

	f := NewNaturalFormatter()

	entity := homeassistant.Entity{
		EntityID: "climate.thermostat",
		State:    "off",
		Attributes: map[string]any{
			"friendly_name": "Thermostat",
		},
	}

	result, err := f.FormatEntity(context.Background(), entity)
	if err != nil {
		t.Fatalf("FormatEntity() error = %v", err)
	}
	if !strings.Contains(result, "is off") {
		t.Errorf("FormatEntity() = %q, want to contain %q", result, "is off")
	}
}

func TestNaturalFormatter_FormatEntities_CompactList(t *testing.T) {
	f := NewNaturalFormatter()

	entities := []homeassistant.Entity{
		{EntityID: "light.living_room", State: "on", Attributes: map[string]any{"friendly_name": "Living Room"}},
		{EntityID: "light.bedroom", State: "off", Attributes: map[string]any{"friendly_name": "Bedroom"}},
	}

	result, err := f.FormatEntities(context.Background(), entities, EntityListOptions{
		CompactList: true,
	})
	if err != nil {
		t.Fatalf("FormatEntities(CompactList=true) error = %v", err)
	}

	// Should include entity_ids
	if !strings.Contains(result, "light.living_room") {
		t.Errorf("FormatEntities(CompactList=true) should contain entity_id, got %q", result)
	}
	if !strings.Contains(result, "light.bedroom") {
		t.Errorf("FormatEntities(CompactList=true) should contain entity_id, got %q", result)
	}

	// Should include friendly names
	if !strings.Contains(result, "Living Room") {
		t.Errorf("FormatEntities(CompactList=true) should contain friendly name, got %q", result)
	}

	// Should still include summary
	if !strings.Contains(result, "2 entities") {
		t.Errorf("FormatEntities(CompactList=true) should contain entity count, got %q", result)
	}

	// After retiring formatEntityCompact, compact lines use the same domain-aware
	// phrasing as verbose/domain-grouped output, not a bare "— state" suffix.
	if !strings.Contains(result, "is on") {
		t.Errorf("FormatEntities(CompactList=true) should use domain-aware phrasing ('is on'), got %q", result)
	}
}

func TestNaturalFormatter_FormatEntities_CompactListCap(t *testing.T) {
	f := NewNaturalFormatter()

	// Build more than CompactListCap entities
	entities := make([]homeassistant.Entity, CompactListCap+5)
	for i := range entities {
		entities[i] = homeassistant.Entity{
			EntityID:   fmt.Sprintf("light.room_%03d", i),
			State:      "on",
			Attributes: map[string]any{"friendly_name": fmt.Sprintf("Room %d", i)},
		}
	}

	result, err := f.FormatEntities(context.Background(), entities, EntityListOptions{
		CompactList: true,
	})
	if err != nil {
		t.Fatalf("FormatEntities(CompactList=true, over cap) error = %v", err)
	}

	// Should include an overflow note mentioning "more"
	if !strings.Contains(result, "more") {
		t.Errorf("FormatEntities(CompactList=true, over cap) should contain overflow note, got %q", result)
	}

	// Should NOT list all entities (room_055 would be above cap)
	if strings.Contains(result, "light.room_055") {
		t.Errorf("FormatEntities(CompactList=true, over cap) should not list entities beyond cap, got %q", result)
	}
}

func TestNaturalFormatter_FormatEntities_CompactListNotVerbose(t *testing.T) {
	// CompactList=false and Verbose=false should NOT list entity_ids (existing behavior)
	f := NewNaturalFormatter()

	entities := []homeassistant.Entity{
		{EntityID: "light.living_room", State: "on", Attributes: map[string]any{"friendly_name": "Living Room"}},
		{EntityID: "light.bedroom", State: "off", Attributes: map[string]any{"friendly_name": "Bedroom"}},
	}

	result, err := f.FormatEntities(context.Background(), entities, EntityListOptions{
		IncludeSummary: true,
	})
	if err != nil {
		t.Fatalf("FormatEntities() error = %v", err)
	}

	// Summary-only should NOT include entity_ids (backward compat for non-query_entities callers)
	if strings.Contains(result, "light.living_room") {
		t.Errorf("FormatEntities(default/summary-only) should NOT contain entity_ids, got %q", result)
	}
}

// TestNaturalFormatter_FormatEntities_VerboseIncludesTimestamp verifies that the
// ungrouped Verbose branch actually carries more detail than CompactList — the
// "Changed X ago" suffix — rather than rendering byte-identical lines. Before this
// fix, opts.Verbose and opts.CompactList both called formatEntityNL(e, false), so
// verbose=true changed nothing about per-line content.
func TestNaturalFormatter_FormatEntities_VerboseIncludesTimestamp(t *testing.T) {
	t.Parallel()

	now := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	f := NewNaturalFormatter().WithNow(now)

	entities := []homeassistant.Entity{
		{
			EntityID:    "light.living_room",
			State:       "on",
			Attributes:  map[string]any{"friendly_name": "Living Room"},
			LastChanged: now.Add(-2 * time.Hour),
		},
	}

	verboseResult, err := f.FormatEntities(context.Background(), entities, EntityListOptions{Verbose: true})
	if err != nil {
		t.Fatalf("FormatEntities(Verbose=true) error = %v", err)
	}
	if !strings.Contains(verboseResult, "Changed") {
		t.Errorf("FormatEntities(Verbose=true) = %q, expected the \"Changed X ago\" suffix", verboseResult)
	}

	compactResult, err := f.FormatEntities(context.Background(), entities, EntityListOptions{CompactList: true})
	if err != nil {
		t.Fatalf("FormatEntities(CompactList=true) error = %v", err)
	}
	if strings.Contains(compactResult, "Changed") {
		t.Errorf("FormatEntities(CompactList=true) = %q, expected no timestamp suffix", compactResult)
	}
}

// TestNaturalFormatter_UnavailableAndUnknownShownVerbatim pins that unavailable and unknown
// are never reworded into a normal state such as off, closed or no motion (#479).
func TestNaturalFormatter_UnavailableAndUnknownShownVerbatim(t *testing.T) {
	t.Parallel()

	entities := []struct {
		id    string
		attrs map[string]any
	}{
		{id: "light.a"},
		{id: "switch.a"},
		{id: "input_boolean.a"},
		{id: "binary_sensor.motion", attrs: map[string]any{"device_class": "motion"}},
		{id: "binary_sensor.door", attrs: map[string]any{"device_class": "door"}},
		{id: "binary_sensor.window", attrs: map[string]any{"device_class": "window"}},
		{id: "binary_sensor.occupancy", attrs: map[string]any{"device_class": "occupancy"}},
		{id: "binary_sensor.presence", attrs: map[string]any{"device_class": "presence"}},
		{id: "binary_sensor.connectivity", attrs: map[string]any{"device_class": "connectivity"}},
		{id: "binary_sensor.battery", attrs: map[string]any{"device_class": "battery"}},
		{id: "sensor.a", attrs: map[string]any{"unit_of_measurement": "°C"}},
		{id: "climate.a", attrs: map[string]any{"temperature": 21.0}},
		{id: "cover.a", attrs: map[string]any{"current_position": 50}},
		{id: "media_player.a", attrs: map[string]any{"media_title": "Song"}},
		{id: "update.a", attrs: map[string]any{"in_progress": true}},
		{id: "fan.a"},
	}

	f := NewNaturalFormatter()
	for _, state := range []string{"unavailable", "unknown"} {
		for _, e := range entities {
			t.Run(e.id+" "+state, func(t *testing.T) {
				t.Parallel()

				got, err := f.FormatEntity(context.Background(), homeassistant.Entity{EntityID: e.id, State: state, Attributes: e.attrs})
				if err != nil {
					t.Fatalf("FormatEntity() error = %v", err)
				}
				if !strings.HasSuffix(got, " is "+state) {
					t.Errorf("FormatEntity() = %q, want suffix %q", got, " is "+state)
				}
			})
		}
	}
}

// TestNaturalFormatter_SummaryCountsUnknownSeparately pins that unknown entities are not
// reported as unavailable in the list summary (#479).
func TestNaturalFormatter_SummaryCountsUnknownSeparately(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		states []string
		want   string
	}{
		{name: "neither", states: []string{"on"}, want: "1 entities total. light: 1"},
		{name: "unavailable only", states: []string{"on", "unavailable"}, want: "2 entities total. light: 2 Warning: 1 entities unavailable."},
		{name: "unknown only", states: []string{"on", "unknown"}, want: "2 entities total. light: 2 Unknown state: 1 entities."},
		{
			name:   "both",
			states: []string{"unavailable", "unknown", "unknown"},
			want:   "3 entities total. light: 3 Warning: 1 entities unavailable. Unknown state: 2 entities.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			entities := make([]homeassistant.Entity, 0, len(tt.states))
			for _, state := range tt.states {
				entities = append(entities, homeassistant.Entity{EntityID: "light.a", State: state})
			}
			got, err := NewNaturalFormatter().FormatEntities(context.Background(), entities, EntityListOptions{IncludeSummary: true})
			if err != nil {
				t.Fatalf("FormatEntities() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("FormatEntities() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestNaturalFormatter_DomainGroupHeaderCountsUnreachable pins that the on/off counts of a
// domain group header do not include unavailable or unknown entities (#479).
func TestNaturalFormatter_DomainGroupHeaderCountsUnreachable(t *testing.T) {
	t.Parallel()

	entities := []homeassistant.Entity{
		{EntityID: "switch.a", State: "on"},
		{EntityID: "switch.b", State: "off"},
		{EntityID: "switch.c", State: "unavailable"},
		{EntityID: "switch.d", State: "unavailable"},
		{EntityID: "switch.e", State: "unknown"},
	}
	got, err := NewNaturalFormatter().FormatEntities(context.Background(), entities, EntityListOptions{GroupByDomain: true})
	if err != nil {
		t.Fatalf("FormatEntities() error = %v", err)
	}
	if want := "**switch** (1 on, 1 off, 2 unavailable, 1 unknown)"; !strings.Contains(got, want) {
		t.Errorf("FormatEntities() = %q, want header %q", got, want)
	}
}
