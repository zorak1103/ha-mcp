package handlers

import (
	"cmp"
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

// TestNaturalTimes_RepeatedHourIsDistinguishable pins that the two instants sharing one wall
// clock time when daylight saving time ends are shown differently, while all other timestamps
// stay without a suffix.
func TestNaturalTimes_RepeatedHourIsDistinguishable(t *testing.T) {
	t.Parallel()

	const summer = 1792888200 // 2026-10-25T00:30:00Z, 02:30 CEST in Berlin
	const winter = summer + 3600
	client := zonedHistoryClient("Europe/Berlin", nil)
	client.GetHistoryFn = func(context.Context, []string, time.Time, time.Time, homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
		row := func(ts float64, level float64) homeassistant.HistoryEntry {
			return homeassistant.HistoryEntry{State: "on", Attributes: map[string]any{"level": level}, LastChanged: ts, LastUpdated: ts}
		}
		return map[string][]homeassistant.HistoryEntry{"sensor.a": {row(summer-3600, 1), row(summer, 2), row(winter, 3), row(winter+3600, 4)}}, nil
	}
	client.GetLogbookFn = func(_ context.Context, _, _ string, ids []string) ([]homeassistant.LogbookEntry, error) {
		entries := make([]homeassistant.LogbookEntry, 0, 2*len(ids))
		for _, id := range ids {
			for _, when := range []string{"2026-10-25T00:30:00+00:00", "2026-10-25T01:30:00+00:00"} {
				entries = append(entries, homeassistant.LogbookEntry{When: when, Name: id, EntityID: id, State: "on"})
			}
		}
		return entries, nil
	}

	history := func(args map[string]any) string {
		t.Helper()
		args["entity_id"], args["format"] = "sensor.a", "natural"
		text, isErr := runMultiHistory(t, client, args)
		if isErr {
			t.Fatalf("unexpected error result: %s", text)
		}
		return text
	}
	result, err := NewLogbookHandlers().handleGetLogbook(context.Background(), client, map[string]any{
		"mode": "correlation", "format": "natural", "entity_ids": []any{"light.a", "light.b"},
		"start_time": "2026-10-25T00:30:00Z", "end_time": "2026-10-25T01:30:00Z",
	})
	if err != nil || result.IsError {
		t.Fatalf("handleGetLogbook() = %+v, %v", result, err)
	}

	outputs := []struct {
		name, text string
		want       []string
	}{
		{"state rows", history(map[string]any{}), []string{
			"\n2026-10-25 01:30 → on\n2026-10-25 02:30 CEST → on\n2026-10-25 02:30 CET → on\n2026-10-25 03:30 → on",
		}},
		{"attribute changes", history(map[string]any{"attribute": "level"}), []string{
			"\n2026-10-25 01:30 (start) → 1\n2026-10-25 02:30 CEST 1 → 2\n2026-10-25 02:30 CET 2 → 3\n2026-10-25 03:30 3 → 4",
		}},
		{"correlation", result.Content[0].Text, []string{
			"Time Range: 2026-10-25 02:30 CEST to 2026-10-25 02:30 CET (Europe/Berlin)\n",
			"1. 2026-10-25 02:30:00 CEST\n",
			"2. 2026-10-25 02:30:00 CET\n",
		}},
	}
	for _, out := range outputs {
		for _, want := range out.want {
			if !strings.Contains(out.text, want) {
				t.Errorf("%s: missing %q, got:\n%s", out.name, want, out.text)
			}
		}
	}
}

// TestGetLogbook_OffsetlessBoundsInInstanceZone pins that a start_time or end_time without an
// offset is read in the zone time_range is shown in, while an explicit offset always wins (#499).
func TestGetLogbook_OffsetlessBoundsInInstanceZone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, start, end   string
		zone               string // default Europe/Berlin
		cfgErr             error
		wantStart, wantEnd string // the instants Home Assistant is asked for
		wantRange          string
	}{
		{
			name: "winter", start: "2026-12-25T13:05:00", end: "2026-12-25T14:05:00",
			wantStart: "2026-12-25T12:05:00Z", wantEnd: "2026-12-25T13:05:00Z",
			wantRange: "2026-12-25 13:05 to 2026-12-25 14:05 (Europe/Berlin)",
		},
		{
			name: "summer", start: "2026-07-01T13:05:00", end: "2026-07-01T14:05:00",
			wantStart: "2026-07-01T11:05:00Z", wantEnd: "2026-07-01T12:05:00Z",
			wantRange: "2026-07-01 13:05 to 2026-07-01 14:05 (Europe/Berlin)",
		},
		{
			name: "explicit offsets win", start: "2026-12-25T12:05:00Z", end: "2026-12-25T18:35:00+05:30",
			wantStart: "2026-12-25T12:05:00Z", wantEnd: "2026-12-25T13:05:00Z",
			wantRange: "2026-12-25 13:05 to 2026-12-25 14:05 (Europe/Berlin)",
		},
		{
			name: "unreadable zone means labeled UTC", start: "2026-12-25T13:05:00", end: "2026-12-25T14:05:00",
			cfgErr:    errors.New("connection lost"),
			wantStart: "2026-12-25T13:05:00Z", wantEnd: "2026-12-25T14:05:00Z",
			wantRange: "2026-12-25 13:05 to 2026-12-25 14:05 (UTC)",
		},
		{
			name: "copied from the output", start: "2026-12-25 13:05", end: "2026-12-25 14:05:00",
			wantStart: "2026-12-25T12:05:00Z", wantEnd: "2026-12-25T13:05:00Z",
			wantRange: "2026-12-25 13:05 to 2026-12-25 14:05 (Europe/Berlin)",
		},
		{
			name: "repeated hour covers both passes", start: "2026-10-25T02:00:00", end: "2026-10-25T02:30:00",
			wantStart: "2026-10-25T00:00:00Z", wantEnd: "2026-10-25T01:30:00Z",
			wantRange: "2026-10-25 02:00 CEST to 2026-10-25 02:30 CET (Europe/Berlin)",
		},
		{
			name: "repeated hour west of UTC", zone: "America/New_York", start: "2026-11-01T01:00:00", end: "2026-11-01T01:30:00",
			wantStart: "2026-11-01T05:00:00Z", wantEnd: "2026-11-01T06:30:00Z",
			wantRange: "2026-11-01 01:00 EDT to 2026-11-01 01:30 EST (America/New_York)",
		},
		{
			name: "copied abbreviation picks the second pass", start: "2026-10-25 02:15 CET", end: "2026-10-25 02:30:00 CET",
			wantStart: "2026-10-25T01:15:00Z", wantEnd: "2026-10-25T01:30:00Z",
			wantRange: "2026-10-25 02:15 CET to 2026-10-25 02:30 CET (Europe/Berlin)",
		},
		{
			name: "copied abbreviation picks the first pass", start: "2026-10-25 02:15 CEST", end: "2026-10-25 02:30 CEST",
			wantStart: "2026-10-25T00:15:00Z", wantEnd: "2026-10-25T00:30:00Z",
			wantRange: "2026-10-25 02:15 CEST to 2026-10-25 02:30 CEST (Europe/Berlin)",
		},
	}
	for _, tt := range tests {
		for _, mode := range []string{"entries", "correlation"} {
			t.Run(tt.name+" "+mode, func(t *testing.T) {
				t.Parallel()

				client := zonedHistoryClient(cmp.Or(tt.zone, "Europe/Berlin"), tt.cfgErr)
				client.GetLogbookFn = func(_ context.Context, start, end string, _ []string) ([]homeassistant.LogbookEntry, error) {
					for _, bound := range [][2]string{{start, tt.wantStart}, {end, tt.wantEnd}} {
						got, err := time.Parse(time.RFC3339, bound[0])
						if err != nil {
							t.Errorf("bound %q is not RFC 3339: %v", bound[0], err)
							continue
						}
						if utc := got.UTC().Format(time.RFC3339); utc != bound[1] {
							t.Errorf("Home Assistant asked for %s, want %s", utc, bound[1])
						}
					}
					return nil, nil
				}
				result, err := NewLogbookHandlers().handleGetLogbook(context.Background(), client, map[string]any{
					"mode": mode, "format": "json", "entity_ids": []any{"light.a", "light.b"},
					"start_time": tt.start, "end_time": tt.end,
				})
				if err != nil || result.IsError {
					t.Fatalf("handleGetLogbook() = %+v, %v", result, err)
				}
				if want := "\"time_range\":\"" + tt.wantRange + "\""; !strings.Contains(result.Content[0].Text, want) {
					t.Errorf("missing %s, got:\n%s", want, result.Content[0].Text)
				}
			})
		}
	}
}

// TestGetLogbook_RejectsUnreadableBounds pins that a bound that cannot be read, or whose zone
// abbreviation does not apply at that time, is an error instead of a guess.
func TestGetLogbook_RejectsUnreadableBounds(t *testing.T) {
	t.Parallel()

	for _, bound := range []string{"yesterday", "2026-12-25", "2026-12-25 13:05 CEST", "2026-10-25 02:30 PST", "2026-12-25 13:05 (Europe/Berlin)"} {
		for _, arg := range []string{"start_time", "end_time"} {
			t.Run(arg+" "+bound, func(t *testing.T) {
				t.Parallel()

				result, err := NewLogbookHandlers().handleGetLogbook(context.Background(), zonedLogbookClient(), map[string]any{arg: bound})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !result.IsError || !strings.Contains(result.Content[0].Text, "invalid "+arg+" format") {
					t.Errorf("want an invalid %s error, got %+v", arg, result)
				}
			})
		}
	}
}
