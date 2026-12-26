package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const (
	multiHistTS1 = 1700000000
	multiHistTS2 = 1700003600
)

// multiHistoryRows returns two rows for sensor.a and one for sensor.b.
func multiHistoryRows() map[string][]homeassistant.HistoryEntry {
	return map[string][]homeassistant.HistoryEntry{
		"sensor.a": {
			{EntityID: "sensor.a", State: "20.5", LastChanged: multiHistTS1, Attributes: map[string]any{"friendly_name": "Alpha"}},
			{EntityID: "sensor.a", State: "21.0", LastChanged: multiHistTS2},
		},
		"sensor.b": {
			{EntityID: "sensor.b", State: "on", LastChanged: multiHistTS1, Attributes: map[string]any{"friendly_name": "Beta"}},
		},
	}
}

// historyCall records the entity IDs passed to GetHistory and the entities checked via GetState.
type historyCall struct {
	mu        sync.Mutex
	ids       []string
	stateKeys []string
}

func (c *historyCall) client(rows map[string][]homeassistant.HistoryEntry, existing ...string) *UniversalMockClient {
	return &UniversalMockClient{
		GetHistoryFn: func(_ context.Context, ids []string, _, _ time.Time, _ homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.ids = slices.Clone(ids)
			return rows, nil
		},
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.stateKeys = append(c.stateKeys, entityID)
			if slices.Contains(existing, entityID) {
				return &homeassistant.Entity{EntityID: entityID, State: "ok"}, nil
			}
			return nil, errors.New("entity not found")
		},
	}
}

func runMultiHistory(t *testing.T, client *UniversalMockClient, args map[string]any) (string, bool) {
	t.Helper()

	full := map[string]any{"mode": modeHistory}
	maps.Copy(full, args)
	result, err := NewConsolidatedEntityQueryHandlers().handleQueryEntities(context.Background(), client, full)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("len(Content) = %d, want 1", len(result.Content))
	}
	return result.Content[0].Text, result.IsError
}

// runHistoryJSON runs mode=history with format=json and returns the single, pure JSON block.
func runHistoryJSON(t *testing.T, client *UniversalMockClient, args map[string]any) string {
	t.Helper()

	full := map[string]any{"mode": modeHistory, "format": "json"}
	maps.Copy(full, args)
	result, err := NewConsolidatedEntityQueryHandlers().handleQueryEntities(context.Background(), client, full)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := pureJSONText(t, result)
	if len(result.Content) != 1 {
		t.Fatalf("len(Content) = %d, want 1", len(result.Content))
	}
	return text
}

func TestHistoryJSON_SingleEntityObject(t *testing.T) {
	t.Parallel()

	rows := make([]homeassistant.HistoryEntry, 5)
	for i := range rows {
		rows[i] = homeassistant.HistoryEntry{State: fmt.Sprint(i), LastChanged: float64(multiHistTS1 + i*60)}
	}
	var call historyCall
	text := runHistoryJSON(t, call.client(map[string][]homeassistant.HistoryEntry{"sensor.a": rows}), map[string]any{
		"entity_id": "sensor.a", "limit": float64(2),
	})

	var got map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("one entity must return one JSON object: %v\n%s", err, text)
	}
	if got["entity_id"] != "sensor.a" {
		t.Errorf("entity_id = %v, want sensor.a", got["entity_id"])
	}
	if entries, _ := got["entries"].([]any); len(entries) != 2 {
		t.Errorf("entries = %v, want 2 rows", got["entries"])
	}
	if got["total_count"] != float64(5) {
		t.Errorf("total_count = %v, want 5 (count before the limit)", got["total_count"])
	}
	if _, has := got["not_found"]; has {
		t.Errorf("an existing entity must not carry not_found: %s", text)
	}
}

func TestHistoryJSON_TotalCountWithoutLimit(t *testing.T) {
	t.Parallel()

	rows := []homeassistant.HistoryEntry{
		{State: "1", LastChanged: multiHistTS1},
		{State: "2", LastChanged: multiHistTS1 + 60},
		{State: "3", LastChanged: multiHistTS2},
	}
	var call historyCall
	text := runHistoryJSON(t, call.client(map[string][]homeassistant.HistoryEntry{"sensor.a": rows}), map[string]any{
		"entity_id": "sensor.a",
	})

	var got map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, text)
	}
	if got["total_count"] != float64(3) {
		t.Errorf("total_count = %v, want 3 (present even without a limit cut)", got["total_count"])
	}
}

func TestHistoryJSON_NotFound(t *testing.T) {
	t.Parallel()

	t.Run("single entity", func(t *testing.T) {
		t.Parallel()

		var call historyCall
		text := runHistoryJSON(t, call.client(map[string][]homeassistant.HistoryEntry{}), map[string]any{
			"entity_id": "sensor.gone",
		})
		want := compactJSON(t, `{"entity_id":"sensor.gone","entries":[],"total_count":0,"not_found":true}`)
		if got := compactJSON(t, text); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("two entities", func(t *testing.T) {
		t.Parallel()

		var call historyCall
		text := runHistoryJSON(t, call.client(multiHistoryRows()), map[string]any{
			"entity_ids": []any{"sensor.a", "sensor.gone"},
		})
		var sections []map[string]any
		if err := json.Unmarshal([]byte(text), &sections); err != nil || len(sections) != 2 {
			t.Fatalf("want 2 sections, got %d (%v)\n%s", len(sections), err, text)
		}
		if _, has := sections[0]["not_found"]; has {
			t.Errorf("sensor.a has history and must not carry not_found: %v", sections[0])
		}
		if sections[1]["not_found"] != true {
			t.Errorf("sensor.gone must carry not_found=true: %v", sections[1])
		}
		if entries, ok := sections[1]["entries"].([]any); !ok || len(entries) != 0 {
			t.Errorf("sensor.gone entries = %v, want []", sections[1]["entries"])
		}
	})
}

func TestHandleHistory_MultiEntity_NaturalSectionsInRequestOrder(t *testing.T) {
	t.Parallel()

	var call historyCall
	// Request order is b, a: the output must follow it, not alphabetical order.
	text, isErr := runMultiHistory(t, call.client(multiHistoryRows()), map[string]any{
		"entity_ids": []any{"sensor.b", "sensor.a"}, "format": "natural",
	})
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}

	if !slices.Equal(call.ids, []string{"sensor.b", "sensor.a"}) {
		t.Errorf("GetHistory ids = %v, want [sensor.b sensor.a]", call.ids)
	}
	minute := func(ts int64) string { return time.Unix(ts, 0).UTC().Format("2006-01-02 15:04") }
	want := "Times in UTC.\n\nHistory for Beta: 1 state changes.\n" + minute(multiHistTS1) + " → on" +
		"\n\n" +
		"History for Alpha: 2 state changes.\n" + minute(multiHistTS1) + " → 20.5\n" + minute(multiHistTS2) + " → 21.0"
	if text != want {
		t.Errorf("output mismatch\ngot:\n%s\nwant:\n%s", text, want)
	}
	if len(call.stateKeys) != 0 {
		t.Errorf("GetState must not be called when every entity has history, got %v", call.stateKeys)
	}
}

func TestHandleHistory_MultiEntity_JSONSections(t *testing.T) {
	t.Parallel()

	var call historyCall
	text := runHistoryJSON(t, call.client(multiHistoryRows()), map[string]any{
		"entity_ids": []any{"sensor.b", "sensor.a"},
	})
	if strings.Contains(text, VerboseHint) {
		t.Errorf("json output must not carry the verbose hint, got: %s", text)
	}

	var sections []struct {
		EntityID   string           `json:"entity_id"`
		Entries    []map[string]any `json:"entries"`
		TotalCount int              `json:"total_count"`
	}
	if err := json.Unmarshal([]byte(text), &sections); err != nil {
		t.Fatalf("output is not a JSON array of sections: %v\n%s", err, text)
	}
	if len(sections) != 2 || sections[0].EntityID != "sensor.b" || sections[1].EntityID != "sensor.a" {
		t.Fatalf("sections = %+v, want sensor.b then sensor.a", sections)
	}
	if len(sections[0].Entries) != 1 || len(sections[1].Entries) != 2 {
		t.Errorf("entry counts = %d, %d; want 1, 2", len(sections[0].Entries), len(sections[1].Entries))
	}
	if sections[0].TotalCount != 1 || sections[1].TotalCount != 2 {
		t.Errorf("total_count = %d, %d; want 1, 2", sections[0].TotalCount, sections[1].TotalCount)
	}
	if sections[1].Entries[0]["state"] != "20.5" {
		t.Errorf("compact entry = %v, want state 20.5", sections[1].Entries[0])
	}
}

func TestHandleHistory_MultiEntity_VerboseJSONKeepsAttributes(t *testing.T) {
	t.Parallel()

	var call historyCall
	text, _ := runMultiHistory(t, call.client(multiHistoryRows()), map[string]any{
		"entity_ids": []any{"sensor.a", "sensor.b"}, "format": "json", "verbose": true,
	})
	if !strings.Contains(text, `"friendly_name":"Alpha"`) || !strings.Contains(text, `"friendly_name":"Beta"`) {
		t.Errorf("verbose output must keep attributes of every entity, got: %s", text)
	}
	if strings.Contains(text, VerboseHint) {
		t.Errorf("verbose output must not carry the verbose hint, got: %s", text)
	}
}

// A one-element entity_ids list is the same request as entity_id and must render identically.
func TestHandleHistory_SingleEntityIDsMatchesEntityID(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"natural", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()

			var call historyCall
			single, _ := runMultiHistory(t, call.client(multiHistoryRows()), map[string]any{
				"entity_id": "sensor.a", "format": format,
			})
			list, _ := runMultiHistory(t, call.client(multiHistoryRows()), map[string]any{
				"entity_ids": []any{"sensor.a"}, "format": format,
			})
			if single != list {
				t.Errorf("entity_ids=[x] differs from entity_id=x\nentity_id:\n%s\nentity_ids:\n%s", single, list)
			}
		})
	}
}

func TestHandleHistory_MultiEntity_DuplicateIDsCollapse(t *testing.T) {
	t.Parallel()

	var call historyCall
	text, _ := runMultiHistory(t, call.client(multiHistoryRows()), map[string]any{
		"entity_ids": []any{"sensor.a", "sensor.b", "sensor.a"}, "format": "natural",
	})
	if !slices.Equal(call.ids, []string{"sensor.a", "sensor.b"}) {
		t.Errorf("GetHistory ids = %v, want duplicates dropped", call.ids)
	}
	if strings.Count(text, "History for Alpha") != 1 {
		t.Errorf("sensor.a must appear once, got: %s", text)
	}
}

func TestHandleHistory_MultiEntity_EmptyHistoryChecksOnlyThatEntity(t *testing.T) {
	t.Parallel()

	ids := []any{"sensor.a", "sensor.quiet", "sensor.nope"}

	t.Run("natural", func(t *testing.T) {
		t.Parallel()

		var call historyCall
		text, isErr := runMultiHistory(t, call.client(multiHistoryRows(), "sensor.quiet"), map[string]any{
			"entity_ids": ids, "format": "natural",
		})
		if isErr {
			t.Fatalf("unexpected error result: %s", text)
		}
		for _, want := range []string{
			"History for Alpha: 2 state changes.",
			"No history found for sensor.quiet.",
			"Entity sensor.nope was not found in Home Assistant.",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
		if !slices.Equal(call.stateKeys, []string{"sensor.quiet", "sensor.nope"}) {
			t.Errorf("GetState calls = %v, want only the entities without history", call.stateKeys)
		}
	})

	t.Run("json", func(t *testing.T) {
		t.Parallel()

		var call historyCall
		text := runHistoryJSON(t, call.client(multiHistoryRows(), "sensor.quiet"), map[string]any{"entity_ids": ids})
		var sections []map[string]any
		if err := json.Unmarshal([]byte(text), &sections); err != nil || len(sections) != 3 {
			t.Fatalf("want 3 sections, got %v (%v)\n%s", len(sections), err, text)
		}
		for i, wantNotFound := range []bool{false, false, true} {
			_, has := sections[i]["not_found"]
			if has != wantNotFound || (has && sections[i]["not_found"] != true) {
				t.Errorf("section %d (%v): not_found = %v, want present=%v", i, sections[i]["entity_id"], sections[i]["not_found"], wantNotFound)
			}
		}
		if sections[1]["total_count"] != float64(0) || sections[2]["total_count"] != float64(0) {
			t.Errorf("entities without rows must report total_count 0, got %v / %v", sections[1]["total_count"], sections[2]["total_count"])
		}
		if !slices.Equal(call.stateKeys, []string{"sensor.quiet", "sensor.nope"}) {
			t.Errorf("GetState calls = %v, want only the entities without history", call.stateKeys)
		}
	})
}

// state and limit apply to each entity separately, not to the merged rows.
func TestHandleHistory_MultiEntity_StateAndLimitPerEntity(t *testing.T) {
	t.Parallel()

	rows := map[string][]homeassistant.HistoryEntry{
		"sensor.a": {
			{State: "on", LastChanged: 1700000000},
			{State: "off", LastChanged: 1700000100},
			{State: "on", LastChanged: 1700000200},
			{State: "on", LastChanged: 1700000300},
		},
		"sensor.b": {
			{State: "on", LastChanged: 1700000050},
			{State: "off", LastChanged: 1700000150},
		},
	}
	type section struct {
		EntityID   string           `json:"entity_id"`
		Entries    []map[string]any `json:"entries"`
		TotalCount int              `json:"total_count"`
	}
	parse := func(t *testing.T, text string) []section {
		t.Helper()
		var sections []section
		if err := json.Unmarshal([]byte(text), &sections); err != nil || len(sections) != 2 {
			t.Fatalf("want 2 sections, got %d (%v)\n%s", len(sections), err, text)
		}
		return sections
	}

	t.Run("limit keeps the newest rows of each entity", func(t *testing.T) {
		t.Parallel()

		var call historyCall
		sections := parse(t, runHistoryJSON(t, call.client(rows), map[string]any{
			"entity_ids": []any{"sensor.a", "sensor.b"}, "limit": float64(2),
		}))
		if len(sections[0].Entries) != 2 || sections[0].TotalCount != 4 {
			t.Errorf("sensor.a must be limited on its own: %d entries of %d, want 2 of 4", len(sections[0].Entries), sections[0].TotalCount)
		}
		if len(sections[1].Entries) != 2 || sections[1].TotalCount != 2 {
			t.Errorf("sensor.b has exactly the limit: %d entries of %d, want 2 of 2", len(sections[1].Entries), sections[1].TotalCount)
		}
	})

	t.Run("state filter applies to each entity", func(t *testing.T) {
		t.Parallel()

		var call historyCall
		sections := parse(t, runHistoryJSON(t, call.client(rows), map[string]any{
			"entity_ids": []any{"sensor.a", "sensor.b"}, "state": "on",
		}))
		if sections[0].TotalCount != 3 || sections[1].TotalCount != 1 {
			t.Errorf("total_count = %d, %d; want 3, 1", sections[0].TotalCount, sections[1].TotalCount)
		}
		for _, s := range sections {
			for _, e := range s.Entries {
				if e["state"] != "on" {
					t.Errorf("%s: entry %v does not match the state filter", s.EntityID, e)
				}
			}
		}
	})

	t.Run("natural default cap is per entity", func(t *testing.T) {
		t.Parallel()

		many := make([]homeassistant.HistoryEntry, 25)
		for i := range many {
			many[i] = homeassistant.HistoryEntry{State: "s", LastChanged: float64(1700000000 + i*60)}
		}
		var call historyCall
		text, _ := runMultiHistory(t, call.client(map[string][]homeassistant.HistoryEntry{"sensor.a": many, "sensor.b": many}), map[string]any{
			"entity_ids": []any{"sensor.a", "sensor.b"}, "format": "natural",
		})
		if got := strings.Count(text, "→ s"); got != 40 {
			t.Errorf("rows shown = %d, want 20 per entity (40)", got)
		}
	})
}

func TestParseHistoryParams_EntityArguments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    map[string]any
		want    []string
		wantErr string
	}{
		{name: "entity_id", args: map[string]any{"entity_id": "sensor.a"}, want: []string{"sensor.a"}},
		{name: "entity_ids", args: map[string]any{"entity_ids": []any{"sensor.a", "sensor.b"}}, want: []string{"sensor.a", "sensor.b"}},
		{
			name:    "both",
			args:    map[string]any{"entity_id": "sensor.a", "entity_ids": []any{"sensor.b"}},
			wantErr: "Cannot specify both entity_id and entity_ids",
		},
		{name: "neither", args: map[string]any{}, wantErr: "entity_id is required"},
		// An empty array counts as absent (isAbsentArg), like an empty entity_id string.
		{name: "empty list", args: map[string]any{"entity_ids": []any{}}, wantErr: "entity_id is required"},
		{name: "non-string element", args: map[string]any{"entity_ids": []any{"sensor.a", 5.0}}, wantErr: "entity_ids[1] must be a non-empty string"},
		{name: "empty entity_id", args: map[string]any{"entity_id": ""}, wantErr: "entity_id is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			params, err := parseHistoryParams(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(params.entityIDs, tt.want) {
				t.Errorf("entityIDs = %v, want %v", params.entityIDs, tt.want)
			}
		})
	}
}

func TestQueryEntities_EntityIDsArgumentDeclaredForHistoryOnly(t *testing.T) {
	t.Parallel()

	prop, ok := queryEntitiesProperties()[attrEntityIDs]
	if !ok {
		t.Fatal("query_entities schema must declare entity_ids")
	}
	if prop.Type != "array" || prop.Items == nil || prop.Items.Type != "string" {
		t.Errorf("entity_ids schema = %+v, want array of string", prop)
	}
	if modes := queryEntitiesArgModes[attrEntityIDs]; !slices.Equal(modes, []string{queryModeHistory}) {
		t.Errorf("entity_ids modes = %v, want [history]", modes)
	}

	client := &UniversalMockClient{}
	result, err := NewConsolidatedEntityQueryHandlers().handleQueryEntities(context.Background(), client, map[string]any{
		"mode": "current", "entity_ids": []any{"sensor.a"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Errorf("entity_ids must be rejected for mode=current, got: %s", result.Content[0].Text)
	}
}
