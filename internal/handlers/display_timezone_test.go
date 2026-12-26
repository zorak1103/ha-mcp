package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// 2026-12-25T12:59:19Z is 13:59:19 in Europe/Berlin.
const displayTZTestTS = 1798203559

// zonedHistoryClient serves two on rows of sensor.a and reports zone as the instance's time
// zone, or cfgErr instead of a config.
func zonedHistoryClient(zone string, cfgErr error) *UniversalMockClient {
	return &UniversalMockClient{
		GetConfigFn: func(context.Context) (*homeassistant.Config, error) {
			if cfgErr != nil {
				return nil, cfgErr
			}
			return &homeassistant.Config{TimeZone: zone}, nil
		},
		GetHistoryFn: func(context.Context, []string, time.Time, time.Time, homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
			row := func(level float64) homeassistant.HistoryEntry {
				return homeassistant.HistoryEntry{
					State: "on", Attributes: map[string]any{"level": level},
					LastChanged: displayTZTestTS, LastUpdated: displayTZTestTS,
				}
			}
			return map[string][]homeassistant.HistoryEntry{"sensor.a": {row(1)}, "sensor.b": {row(2)}}, nil
		},
	}
}

// TestHandleHistory_NaturalTimesInInstanceZone pins that natural history shows the instance's
// local time and names the zone once (#475).
func TestHandleHistory_NaturalTimesInInstanceZone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		client *UniversalMockClient
		args   map[string]any
		want   string
	}{
		{
			name:   "state rows",
			client: zonedHistoryClient("Europe/Berlin", nil),
			args:   map[string]any{"entity_id": "sensor.a"},
			want:   "Times in Europe/Berlin.\n\nHistory for sensor.a: 1 state changes.\n2026-12-25 13:59 → on",
		},
		{
			name:   "several entities name the zone once",
			client: zonedHistoryClient("Europe/Berlin", nil),
			args:   map[string]any{"entity_ids": []any{"sensor.a", "sensor.b"}},
			want: "Times in Europe/Berlin.\n\nHistory for sensor.a: 1 state changes.\n2026-12-25 13:59 → on\n\n" +
				"History for sensor.b: 1 state changes.\n2026-12-25 13:59 → on",
		},
		{
			name:   "attribute changes",
			client: zonedHistoryClient("Europe/Berlin", nil),
			args:   map[string]any{"entity_id": "sensor.a", "attribute": "level"},
			want:   "Times in Europe/Berlin.\n\nAttribute level of sensor.a: 0 changes.\n2026-12-25 13:59 (start) → 1",
		},
		{
			name:   "config not readable falls back to labeled UTC",
			client: zonedHistoryClient("", errors.New("connection lost")),
			args:   map[string]any{"entity_id": "sensor.a"},
			want:   "Times in UTC.\n\nHistory for sensor.a: 1 state changes.\n2026-12-25 12:59 → on",
		},
		{
			name:   "unknown zone name falls back to labeled UTC",
			client: zonedHistoryClient("Mars/Olympus", nil),
			args:   map[string]any{"entity_id": "sensor.a"},
			want:   "Times in UTC.\n\nHistory for sensor.a: 1 state changes.\n2026-12-25 12:59 → on",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.args["format"] = "natural"
			got, isErr := runMultiHistory(t, tt.client, tt.args)
			if isErr {
				t.Fatalf("unexpected error result: %s", got)
			}
			if got != tt.want {
				t.Errorf("output mismatch\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// TestHandleHistory_NoTimesNoZone pins that output without a timestamp carries no zone line.
func TestHandleHistory_NoTimesNoZone(t *testing.T) {
	t.Parallel()

	for _, args := range []map[string]any{
		{"entity_id": "sensor.none", "format": "natural"},
		{"entity_id": "sensor.a", "attribute": "missing", "format": "natural"},
	} {
		got, isErr := runMultiHistory(t, zonedHistoryClient("Europe/Berlin", nil), args)
		if isErr {
			t.Fatalf("unexpected error result: %s", got)
		}
		if strings.Contains(got, "Times in") {
			t.Errorf("args %v: zone line without any timestamp, got:\n%s", args, got)
		}
	}
}

// zonedLogbookClient serves two correlated events at displayTZTestTS on a Berlin instance.
func zonedLogbookClient() *UniversalMockClient {
	return &UniversalMockClient{
		GetConfigFn: func(context.Context) (*homeassistant.Config, error) {
			return &homeassistant.Config{TimeZone: "Europe/Berlin"}, nil
		},
		GetLogbookFn: func(_ context.Context, _, _ string, ids []string) ([]homeassistant.LogbookEntry, error) {
			entries := make([]homeassistant.LogbookEntry, 0, len(ids))
			for _, id := range ids {
				entries = append(entries, homeassistant.LogbookEntry{When: "2026-12-25T12:59:19+00:00", Name: id, EntityID: id, State: "on"})
			}
			return entries, nil
		},
	}
}

// TestGetLogbook_TimeRangeInInstanceZone pins that time_range shows the instance's local time
// with its zone in both modes, and that the natural correlation report uses that zone for its
// groups too (#475).
func TestGetLogbook_TimeRangeInInstanceZone(t *testing.T) {
	t.Parallel()

	const wantRange = "2026-12-25 13:05 to 2026-12-25 14:05 (Europe/Berlin)"
	run := func(t *testing.T, extra map[string]any) string {
		t.Helper()
		args := map[string]any{
			"entity_ids": []any{"light.a", "light.b"},
			"start_time": "2026-12-25T12:05:00Z", "end_time": "2026-12-25T13:05:00Z",
		}
		maps.Copy(args, extra)
		result, err := NewLogbookHandlers().handleGetLogbook(context.Background(), zonedLogbookClient(), args)
		if err != nil || result.IsError {
			t.Fatalf("handleGetLogbook() = %+v, %v", result, err)
		}
		return result.Content[0].Text
	}

	for name, extra := range map[string]map[string]any{
		"entries":          {},
		"correlation json": {"mode": "correlation", "format": "json"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var got struct {
				TimeRange string `json:"time_range"`
			}
			text := run(t, extra)
			if err := json.Unmarshal([]byte(text), &got); err != nil {
				t.Fatalf("output: %v\n%s", err, text)
			}
			if got.TimeRange != wantRange {
				t.Errorf("time_range = %q, want %q", got.TimeRange, wantRange)
			}
		})
	}

	t.Run("correlation natural", func(t *testing.T) {
		t.Parallel()

		text := run(t, map[string]any{"mode": "correlation", "format": "natural"})
		for _, want := range []string{"Time Range: " + wantRange + "\n", "1. 2026-12-25 13:59:19\n"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q, got:\n%s", want, text)
			}
		}
	})
}
