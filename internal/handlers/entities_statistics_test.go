package handlers

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// statisticsRangeCall records what the handler asked the client for.
type statisticsRangeCall struct {
	called     bool
	ids        []string
	start, end time.Time
}

func (c *statisticsRangeCall) client(rows []homeassistant.StatisticsResult, timeZone string) *UniversalMockClient {
	return &UniversalMockClient{
		GetStatisticsFn: func(_ context.Context, ids []string, _ string, start, end time.Time) ([]homeassistant.StatisticsResult, error) {
			c.called, c.ids, c.start, c.end = true, ids, start, end
			return rows, nil
		},
		GetConfigFn: func(context.Context) (*homeassistant.Config, error) {
			return &homeassistant.Config{TimeZone: timeZone}, nil
		},
	}
}

func runStatistics(t *testing.T, client homeassistant.Client, args map[string]any) (text string, isErr bool) {
	t.Helper()
	full := map[string]any{"mode": modeStatistics}
	maps.Copy(full, args)
	result, err := NewConsolidatedEntityQueryHandlers().handleQueryEntities(context.Background(), client, full)
	if err != nil {
		t.Fatalf("handleQueryEntities() error = %v", err)
	}
	return result.Content[0].Text, result.IsError
}

// dailyStatistics returns n daily rows of sensor.a starting at first; row i has mean i.
func dailyStatistics(first time.Time, n int) []homeassistant.StatisticsResult {
	rows := make([]homeassistant.StatisticsResult, n)
	for i := range rows {
		mean := float64(i)
		rows[i] = homeassistant.StatisticsResult{StatisticID: "sensor.a", Start: float64(first.AddDate(0, 0, i).UnixMilli()), Mean: &mean}
	}
	return rows
}

func TestQueryEntitiesStatistics_TimeRange(t *testing.T) {
	t.Parallel()

	ids := []any{"sensor.a"}

	t.Run("start_time and end_time reach the client", func(t *testing.T) {
		t.Parallel()

		var call statisticsRangeCall
		text, isErr := runStatistics(t, call.client(nil, "UTC"), map[string]any{
			"statistic_ids": ids, "start_time": "2026-02-01T00:00:00Z", "end_time": "2026-02-04T00:00:00Z",
		})
		if isErr {
			t.Fatalf("unexpected error result: %s", text)
		}
		if want := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC); !call.start.Equal(want) {
			t.Errorf("start = %s, want %s", call.start, want)
		}
		if want := time.Date(2026, 2, 4, 0, 0, 0, 0, time.UTC); !call.end.Equal(want) {
			t.Errorf("end = %s, want %s", call.end, want)
		}
	})

	for name, tt := range map[string]struct {
		args map[string]any
		want time.Duration
	}{
		"hours":             {map[string]any{"statistic_ids": ids, "hours": float64(72)}, 72 * time.Hour},
		"numeric string":    {map[string]any{"statistic_ids": ids, "hours": "72"}, 72 * time.Hour},
		"default is 1 day":  {map[string]any{"statistic_ids": ids}, 24 * time.Hour},
		"fraction of hours": {map[string]any{"statistic_ids": ids, "hours": 1.5}, 90 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var call statisticsRangeCall
			if text, isErr := runStatistics(t, call.client(nil, "UTC"), tt.args); isErr {
				t.Fatalf("unexpected error result: %s", text)
			}
			if got := call.end.Sub(call.start).Round(time.Second); got != tt.want {
				t.Errorf("window = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestQueryEntitiesStatistics_InvalidTimeRange(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"malformed start_time": {map[string]any{"start_time": "last week"}, "invalid start_time format"},
		"start after end":      {map[string]any{"start_time": "2026-02-04T00:00:00Z", "end_time": "2026-02-01T00:00:00Z"}, "must be before"},
		"hours not numeric":    {map[string]any{"hours": "soon"}, "hours must be a positive number"},
		"hours zero":           {map[string]any{"hours": float64(0)}, "hours must be a positive number"},
		"hours negative":       {map[string]any{"hours": float64(-3)}, "hours must be a positive number"},
		"hours NaN":            {map[string]any{"hours": "NaN"}, "hours must be a positive number"},
		"hours with old end":   {map[string]any{"hours": float64(1), "end_time": "2026-02-01T00:00:00Z"}, "must be before"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var call statisticsRangeCall
			tt.args["statistic_ids"] = []any{"sensor.a"}
			text, isErr := runStatistics(t, call.client(nil, "UTC"), tt.args)
			if !isErr || !strings.Contains(text, tt.want) {
				t.Errorf("got error=%v %q, want an error containing %q", isErr, text, tt.want)
			}
			if call.called {
				t.Error("GetStatistics must not be called for an invalid time range")
			}
		})
	}
}

func TestQueryEntitiesStatistics_RejectsInvalidIDs(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		ids  any
		want string
	}{
		"object":       {[]any{"sensor.a", map[string]any{"id": "sensor.b"}}, "statistic_ids[1] must be a non-empty string"},
		"number":       {[]any{float64(123), "sensor.a"}, "statistic_ids[0] must be a non-empty string"},
		"null":         {[]any{"sensor.a", nil}, "statistic_ids[1] must be a non-empty string"},
		"empty string": {[]any{"sensor.a", ""}, "statistic_ids[1] must be a non-empty string"},
		"empty array":  {[]any{}, "statistic_ids is required"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var call statisticsRangeCall
			text, isErr := runStatistics(t, call.client(nil, "UTC"), map[string]any{"statistic_ids": tt.ids})
			if !isErr || !strings.Contains(text, tt.want) {
				t.Errorf("got error=%v %q, want an error containing %q", isErr, text, tt.want)
			}
			if call.called {
				t.Error("GetStatistics must not be called for invalid ids")
			}
		})
	}
}

func TestQueryEntitiesStatistics_NaturalNamesRangeInHAZone(t *testing.T) {
	t.Parallel()

	// A daily bucket starts at local midnight, which is the day before in UTC.
	first := time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC)
	var call statisticsRangeCall
	text, isErr := runStatistics(t, call.client(dailyStatistics(first, 3), "Europe/Berlin"), map[string]any{
		"statistic_ids": []any{"sensor.a", "sensor.none"}, "period": "day",
		"start_time": "2026-02-01T00:00:00+01:00", "end_time": "2026-02-04T00:00:00+01:00",
	})
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertContainsAll(t, text, []string{
		"2026-02-01 00:00 to 2026-02-04 00:00 (Europe/Berlin)",
		"- 2026-02-01T00:00:00+01:00: mean=0.00",
		"No statistics in this range for: sensor.none",
	})
}

func TestQueryEntitiesStatistics_NaturalRowCap(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	base := map[string]any{"statistic_ids": []any{"sensor.a"}, "period": "day", "start_time": "2026-01-01T00:00:00Z", "end_time": "2026-04-11T00:00:00Z"}

	t.Run("without limit the newest rows are shown and the cut is named", func(t *testing.T) {
		t.Parallel()

		var call statisticsRangeCall
		text, _ := runStatistics(t, call.client(dailyStatistics(first, 100), "UTC"), base)
		if got := strings.Count(text, "mean="); got != statisticsNaturalRowCap {
			t.Errorf("rows = %d, want %d", got, statisticsNaturalRowCap)
		}
		assertContainsAll(t, text, []string{"100 data points", "mean=99.00", "50 older rows not shown"})
	})

	t.Run("an explicit limit shows the whole page", func(t *testing.T) {
		t.Parallel()

		args := map[string]any{"limit": float64(80)}
		maps.Copy(args, base)
		var call statisticsRangeCall
		text, _ := runStatistics(t, call.client(dailyStatistics(first, 100), "UTC"), args)
		if got := strings.Count(text, "mean="); got != 80 {
			t.Errorf("rows = %d, want 80", got)
		}
		if strings.Contains(text, "not shown") {
			t.Errorf("a page must not hide rows: %s", text)
		}
	})
}

func TestQueryEntitiesStatistics_Empty(t *testing.T) {
	t.Parallel()

	const purgeNote = "purge_keep_days"
	for period, wantNote := range map[string]bool{"5minute": true, "day": false} {
		t.Run(period, func(t *testing.T) {
			t.Parallel()

			var call statisticsRangeCall
			text, isErr := runStatistics(t, call.client(nil, "UTC"), map[string]any{
				"statistic_ids": []any{"sensor.a"}, "period": period,
				"start_time": "2026-02-01T00:00:00Z", "end_time": "2026-02-02T00:00:00Z",
			})
			if isErr {
				t.Fatalf("unexpected error result: %s", text)
			}
			assertContainsAll(t, text, []string{"No statistics in this range for: sensor.a", "2026-02-01 00:00 to 2026-02-02 00:00 (UTC)"})
			if got := strings.Contains(text, purgeNote); got != wantNote {
				t.Errorf("mentions %s = %v, want %v: %s", purgeNote, got, wantNote, text)
			}
		})
	}
}

func TestQueryEntitiesStatistics_JSONPageNamesRange(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	var call statisticsRangeCall
	fields := jsonObjectFields(t, runQueryEntitiesJSON(t, call.client(dailyStatistics(first, 3), "UTC"), map[string]any{
		"mode": modeStatistics, "statistic_ids": []any{"sensor.a"}, "limit": float64(2),
		"start_time": "2026-02-01T00:00:00Z", "end_time": "2026-02-04T00:00:00Z",
	}))
	want := `{"start_time":"2026-02-01T00:00:00Z","end_time":"2026-02-04T00:00:00Z"}`
	if fields["time_range"] != want {
		t.Errorf("time_range = %s, want %s", fields["time_range"], want)
	}
}

// TestQueryEntitiesStatistics_CursorIsBoundToRange pins that a cursor keeps working for the same
// relative window and is refused once the caller asks for another one.
func TestQueryEntitiesStatistics_CursorIsBoundToRange(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	var call statisticsRangeCall
	client := call.client(dailyStatistics(first, 3), "UTC")
	args := map[string]any{"mode": modeStatistics, "statistic_ids": []any{"sensor.a"}, "limit": float64(2), "hours": float64(72)}

	var page PaginationMetadata
	if err := json.Unmarshal([]byte(jsonObjectFields(t, runQueryEntitiesJSON(t, client, args))["pagination"]), &page); err != nil || page.NextCursor == nil {
		t.Fatalf("no next cursor: %+v, %v", page, err)
	}

	args["cursor"] = *page.NextCursor
	if text, isErr := runStatistics(t, client, args); isErr || !strings.Contains(text, "mean=2.00") {
		t.Errorf("same window: got error=%v %s, want the last row", isErr, text)
	}
	args["hours"] = float64(48)
	if text, isErr := runStatistics(t, client, args); !isErr || !strings.Contains(text, "filters have changed") {
		t.Errorf("other window: got error=%v %s, want the cursor refused", isErr, text)
	}
}

func TestHistory_EmptyMentionsRetention(t *testing.T) {
	t.Parallel()

	const (
		retention = "older than the recorder retention"
		statsTip  = "mode=statistics"
	)
	now := time.Now()
	stamp := func(daysAgo int) string { return now.AddDate(0, 0, -daysAgo).Format(time.RFC3339) }
	oldRange := map[string]any{"start_time": stamp(300), "end_time": stamp(297)}
	recentRange := map[string]any{"start_time": stamp(3), "end_time": stamp(2)}

	for name, tt := range map[string]struct {
		window     map[string]any
		attribute  string
		stateClass string
		wantFirst  bool
		wantStats  bool
	}{
		"old period with state_class":    {oldRange, "", "measurement", true, true},
		"old period without state_class": {oldRange, "", "", true, false},
		"recent period":                  {recentRange, "", "measurement", false, true},
		"attribute view":                 {oldRange, "friendly_name", "measurement", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{
				GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
					attrs := map[string]any{}
					if tt.stateClass != "" {
						attrs["state_class"] = tt.stateClass
					}
					return &homeassistant.Entity{EntityID: id, State: "1", Attributes: attrs}, nil
				},
			}
			args := map[string]any{"mode": modeHistory, "entity_id": "sensor.a"}
			maps.Copy(args, tt.window)
			if tt.attribute != "" {
				args["attribute"] = tt.attribute
			}
			result, err := NewConsolidatedEntityQueryHandlers().handleQueryEntities(context.Background(), client, args)
			if err != nil || result.IsError {
				t.Fatalf("call failed: %+v, %v", result, err)
			}
			text := result.Content[0].Text

			lines := strings.Split(text, "\n")
			reasons := slices.Index(lines, "Possible reasons:")
			at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, retention) })
			if reasons < 0 || at < 0 {
				t.Fatalf("retention is not listed as a reason: %s", text)
			}
			if got := at == reasons+1; got != tt.wantFirst {
				t.Errorf("retention listed first = %v, want %v: %s", got, tt.wantFirst, text)
			}
			if got := strings.Contains(text, statsTip); got != tt.wantStats {
				t.Errorf("statistics tip = %v, want %v: %s", got, tt.wantStats, text)
			}
		})
	}
}

func TestQueryEntitiesStatistics_NaturalFollowsRequestOrder(t *testing.T) {
	t.Parallel()

	mean := 1.0
	var call statisticsRangeCall
	text, _ := runStatistics(t, call.client([]homeassistant.StatisticsResult{
		{StatisticID: "sensor.d", Start: 1704067200, Mean: &mean},
		{StatisticID: "sensor.a", Start: 1704067200, Mean: &mean},
	}, "UTC"), map[string]any{"statistic_ids": []any{"sensor.d", "sensor.a"}})
	d, a := strings.Index(text, "## sensor.d"), strings.Index(text, "## sensor.a")
	if d < 0 || a < 0 || d > a {
		t.Errorf("sections must follow the requested order: %s", text)
	}
}

// TestHistory_StateFilterWithoutMatchIsNotMissingHistory pins that recorded rows which the state
// filter removed are not explained with the recorder retention.
func TestHistory_StateFilterWithoutMatchIsNotMissingHistory(t *testing.T) {
	t.Parallel()

	end := time.Now().AddDate(0, 0, -30)
	client := &UniversalMockClient{
		GetHistoryFn: func(context.Context, []string, time.Time, time.Time, homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
			return map[string][]homeassistant.HistoryEntry{"sensor.a": {{State: "1"}, {State: "2"}}}, nil
		},
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "1", Attributes: map[string]any{"state_class": "measurement"}}, nil
		},
	}
	result, err := NewConsolidatedEntityQueryHandlers().handleQueryEntities(context.Background(), client, map[string]any{
		"mode": modeHistory, "entity_id": "sensor.a", "state": "unavailable",
		"start_time": end.AddDate(0, 0, -1).Format(time.RFC3339), "end_time": end.Format(time.RFC3339),
	})
	if err != nil || result.IsError {
		t.Fatalf("call failed: %+v, %v", result, err)
	}
	text := result.Content[0].Text
	assertContainsAll(t, text, []string{"sensor.a", "state='unavailable'", "none of the 2 recorded"})
	for _, unwanted := range []string{"purge_keep_days", "mode=statistics"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("output must not mention %s: %s", unwanted, text)
		}
	}
}
