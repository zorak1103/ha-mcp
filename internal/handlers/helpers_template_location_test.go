package handlers

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const (
	testTrackerEntityID = "device_tracker.my_tracker"
	testTrackerEntryID  = "tracker-entry"
)

// TestManageHelper_Create_DeviceTrackerLocation pins the field combinations Home Assistant can set
// up: its config flow accepts every combination and only the later entry setup fails.
func TestManageHelper_Create_DeviceTrackerLocation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		fields  map[string]any
		wantErr string // empty: accepted
	}{
		{"no location field", nil, "requires in_zones, or both latitude and longitude"},
		{"only accuracy", map[string]any{"location_accuracy": "{{ 5 }}"}, "requires in_zones, or both latitude and longitude"},
		{"latitude only", map[string]any{"latitude": "{{ 48 }}"}, "longitude is missing"},
		{"longitude only", map[string]any{"longitude": "{{ 11 }}"}, "latitude is missing"},
		{"empty longitude", map[string]any{"latitude": "{{ 48 }}", "longitude": ""}, "longitude is missing"},
		{"zones and latitude only", map[string]any{"in_zones": "{{ ['zone.home'] }}", "latitude": "{{ 48 }}"}, "longitude is missing"},
		{"zones only", map[string]any{"in_zones": "{{ ['zone.home'] }}"}, ""},
		{"both coordinates", map[string]any{"latitude": "{{ 48 }}", "longitude": "{{ 11 }}"}, ""},
		{"all", map[string]any{"in_zones": "{{ ['zone.home'] }}", "latitude": "{{ 48 }}", "longitude": "{{ 11 }}"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			args := map[string]any{"name": "My Tracker"}
			maps.Copy(args, tt.fields)
			_, err := buildHelperConfig("template_device_tracker", "My Tracker", args)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// TestManageHelper_Update_DeviceTrackerLocation pins that update judges the stored options merged
// with the arguments, and reads the stored options only when the arguments do not settle it.
func TestManageHelper_Update_DeviceTrackerLocation(t *testing.T) {
	t.Parallel()

	const zones = "{{ ['zone.home'] }}"
	tests := []struct {
		name       string
		stored     map[string]any
		storedErr  error
		fields     map[string]any
		wantErr    string // empty: accepted
		wantNoRead bool
	}{
		{name: "latitude added to zones only", stored: map[string]any{"in_zones": zones}, fields: map[string]any{"latitude": "{{ 48 }}"}, wantErr: "longitude is missing"},
		{name: "longitude added to zones only", stored: map[string]any{"in_zones": zones}, fields: map[string]any{"longitude": "{{ 11 }}"}, wantErr: "latitude is missing"},
		{name: "stored null is not set", stored: map[string]any{"in_zones": zones, "longitude": nil}, fields: map[string]any{"latitude": "{{ 48 }}"}, wantErr: "longitude is missing"},
		{name: "latitude with stored longitude", stored: map[string]any{"latitude": "{{ 1 }}", "longitude": "{{ 11 }}"}, fields: map[string]any{"latitude": "{{ 48 }}"}},
		{name: "longitude repairs stored latitude", stored: map[string]any{"in_zones": zones, "latitude": "{{ 48 }}"}, fields: map[string]any{"longitude": "{{ 11 }}"}},
		{name: "zones added to stored coordinates", stored: map[string]any{"latitude": "{{ 48 }}", "longitude": "{{ 11 }}"}, fields: map[string]any{"in_zones": zones}},
		{name: "zones do not repair a lone latitude", stored: map[string]any{"latitude": "{{ 48 }}"}, fields: map[string]any{"in_zones": zones}, wantErr: "longitude is missing"},
		{name: "unreadable options", storedErr: errors.New("connection lost"), fields: map[string]any{"latitude": "{{ 48 }}"}, wantErr: "connection lost"},
		{name: "both coordinates need no read", storedErr: errors.New("must not be read"), fields: map[string]any{"latitude": "{{ 48 }}", "longitude": "{{ 11 }}"}, wantNoRead: true},
		{name: "other fields need no read", storedErr: errors.New("must not be read"), fields: map[string]any{"location_accuracy": "{{ 5 }}"}, wantNoRead: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var read, updated bool
			client := &UniversalMockClient{}
			client.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{
					{EntityID: testTrackerEntityID, Platform: platformTemplate, ConfigEntryID: testTrackerEntryID},
				}, nil
			}
			client.GetConfigEntryOptionsFn = func(_ context.Context, entryID string) (map[string]any, error) {
				read = true
				if entryID != testTrackerEntryID {
					t.Errorf("read options of entry %q, want %q", entryID, testTrackerEntryID)
				}
				return tt.stored, tt.storedErr
			}
			client.UpdateHelperFn = func(_ context.Context, _ string, helper homeassistant.HelperConfig) error {
				updated = true
				if len(helper.Config) != len(tt.fields) {
					t.Errorf("sent config = %v, want only the caller's fields %v", helper.Config, tt.fields)
				}
				return nil
			}

			args := map[string]any{"action": "update", "entity_id": testTrackerEntityID}
			maps.Copy(args, tt.fields)
			result, err := NewConsolidatedHelperHandlers().handleManageHelper(context.Background(), client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if tt.wantErr == "" {
				if result.IsError || !updated {
					t.Fatalf("update not applied: %s", text)
				}
			} else {
				if !result.IsError || !strings.Contains(text, tt.wantErr) {
					t.Errorf("result = %q (error %v), want an error containing %q", text, result.IsError, tt.wantErr)
				}
				if updated {
					t.Error("UpdateHelper was called for a refused update")
				}
			}
			if tt.wantNoRead && read {
				t.Error("stored options were read although the arguments settle the check")
			}
		})
	}
}

// TestTemplateDeviceTracker_InZonesDescriptionNamesFormat pins that callers learn the value format:
// Home Assistant only logs an error for anything but a list of zone entity IDs.
func TestTemplateDeviceTracker_InZonesDescriptionNamesFormat(t *testing.T) {
	t.Parallel()

	desc := templateHelperProperties()["in_zones"].Description
	for _, want := range []string{"list of zone entity IDs", "{{ ['zone.home'] }}"} {
		if !strings.Contains(desc, want) {
			t.Errorf("in_zones description = %q, want it to contain %q", desc, want)
		}
	}
}
