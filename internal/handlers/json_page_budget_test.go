package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// budgetCall runs a handler with args under ctx and returns its text.
type budgetCall func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error)

// budgetPageKeys parses a JSON page: the id field of every element of
// itemsKey, and the pagination block.
func budgetPageKeys(t *testing.T, text, itemsKey, idKey string) ([]string, PaginationMetadata) {
	t.Helper()
	var page map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		t.Fatalf("page is not a JSON object: %v (%.200s)", err, text)
	}
	var items []map[string]any
	if err := json.Unmarshal(page[itemsKey], &items); err != nil {
		t.Fatalf("%s is not an array: %v", itemsKey, err)
	}
	var meta PaginationMetadata
	if err := json.Unmarshal(page["pagination"], &meta); err != nil {
		t.Fatalf("pagination missing: %v", err)
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, fmt.Sprint(item[idKey]))
	}
	return ids, meta
}

func budgetCallText(t *testing.T, call budgetCall, ctx context.Context, args map[string]any) string {
	t.Helper()
	result, err := call(ctx, args)
	if err != nil || result == nil || result.IsError {
		t.Fatalf("call failed: err=%v result=%+v", err, result)
	}
	return result.Content[0].Text
}

// assertJSONBudgetPage is the shared budget test: args request a JSON page of
// all n items; with half the full size as budget, the page shrinks to fit,
// keeps has_more and a cursor whose next page starts at the first item left out.
func assertJSONBudgetPage(t *testing.T, call budgetCall, args map[string]any, n int, itemsKey, idKey string) {
	t.Helper()

	full := budgetCallText(t, call, context.Background(), args)
	fullIDs, fullMeta := budgetPageKeys(t, full, itemsKey, idKey)
	if len(fullIDs) != n || fullMeta.HasMore {
		t.Fatalf("full page holds %d items (has_more %v), want all %d", len(fullIDs), fullMeta.HasMore, n)
	}

	budget := len(full) / 2
	ctx := mcp.WithJSONResponseBudget(context.Background(), budget)
	text := budgetCallText(t, call, ctx, args)
	if !json.Valid([]byte(text)) {
		t.Fatalf("budgeted page is not valid JSON: %.200s", text)
	}
	if len(text) > budget {
		t.Errorf("budgeted page is %d bytes, budget %d", len(text), budget)
	}
	ids, meta := budgetPageKeys(t, text, itemsKey, idKey)
	if meta.Count < 1 || meta.Count >= n || len(ids) != meta.Count {
		t.Fatalf("count = %d (items %d), want 1 <= count < %d", meta.Count, len(ids), n)
	}
	if !meta.HasMore || meta.NextCursor == nil {
		t.Fatalf("pagination = %+v, want has_more and next_cursor", meta)
	}

	next := maps.Clone(args)
	delete(next, "limit")
	next["cursor"] = *meta.NextCursor
	nextIDs, _ := budgetPageKeys(t, budgetCallText(t, call, ctx, next), itemsKey, idKey)
	if len(nextIDs) == 0 || nextIDs[0] != fullIDs[meta.Count] {
		t.Errorf("next page starts at %v, want %q (item %d)", nextIDs, fullIDs[meta.Count], meta.Count)
	}
}

// budgetPad is a 150-byte filler that makes each item roughly 200 bytes of JSON.
var budgetPad = strings.Repeat("p", 150)

func budgetAutomations(n int) []homeassistant.Automation {
	out := make([]homeassistant.Automation, n)
	for i := range out {
		out[i] = homeassistant.Automation{
			EntityID: fmt.Sprintf("automation.a%03d", i), State: "on", FriendlyName: budgetPad,
		}
	}
	return out
}

func budgetStates(n int) []homeassistant.Entity {
	out := make([]homeassistant.Entity, n)
	for i := range out {
		out[i] = homeassistant.Entity{
			EntityID: fmt.Sprintf("sensor.s%03d", i), State: "1",
			Attributes: map[string]any{"friendly_name": budgetPad},
		}
	}
	return out
}

// countingAutomationClient counts GetAutomation calls (config fetches).
type countingAutomationClient struct {
	*mockAutomationClient
	gets int
}

func (c *countingAutomationClient) GetAutomation(ctx context.Context, id string) (*homeassistant.Automation, error) {
	c.gets++
	return c.mockAutomationClient.GetAutomation(ctx, id)
}

func TestAutomationList_JSONBudget(t *testing.T) {
	t.Parallel()

	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%v", verbose), func(t *testing.T) {
			t.Parallel()
			client := &mockAutomationClient{automations: budgetAutomations(20)}
			call := func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error) {
				return (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
			}
			args := map[string]any{"action": "list", "format": "json", "limit": float64(20), "verbose": verbose}
			assertJSONBudgetPage(t, call, args, 20, "items", "entity_id")
		})
	}
}

func TestAutomationList_JSONBudget_VerboseFetchesConfigsOnce(t *testing.T) {
	t.Parallel()

	autos := budgetAutomations(20)
	configs := make(map[string]*homeassistant.Automation, len(autos))
	for _, a := range autos {
		id := strings.TrimPrefix(a.EntityID, "automation.")
		configs[id] = &homeassistant.Automation{EntityID: a.EntityID, Config: &homeassistant.AutomationConfig{ID: id, Alias: budgetPad}}
	}
	client := &countingAutomationClient{mockAutomationClient: &mockAutomationClient{automations: autos, automationMap: configs}}
	args := map[string]any{"action": "list", "format": "json", "limit": float64(10), "verbose": true}

	result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), client, args)
	if err != nil || result.IsError {
		t.Fatalf("call failed: err=%v result=%+v", err, result)
	}
	budget := len(result.Content[0].Text) / 2

	client.gets = 0
	ctx := mcp.WithJSONResponseBudget(context.Background(), budget)
	result, err = (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
	if err != nil || result.IsError {
		t.Fatalf("budgeted call failed: err=%v result=%+v", err, result)
	}
	if client.gets != 10 {
		t.Errorf("GetAutomation calls = %d, want 10 (one per item of the requested page)", client.gets)
	}
	_, meta := budgetPageKeys(t, result.Content[0].Text, "items", "entity_id")
	if meta.Count >= 10 {
		t.Errorf("count = %d, want a shrunk page", meta.Count)
	}
}

func queryEntitiesCall(client homeassistant.Client) budgetCall {
	return func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error) {
		return NewConsolidatedEntityQueryHandlers().handleQueryEntities(ctx, client, args)
	}
}

func TestQueryEntitiesCurrent_JSONBudget(t *testing.T) {
	t.Parallel()

	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%v", verbose), func(t *testing.T) {
			t.Parallel()
			client := &UniversalMockClient{GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return budgetStates(20), nil
			}}
			args := map[string]any{"mode": "current", "format": "json", "limit": float64(20), "verbose": verbose}
			assertJSONBudgetPage(t, queryEntitiesCall(client), args, 20, "items", "entity_id")
		})
	}
}

func TestQueryEntitiesCurrent_NaturalIgnoresBudget(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
		return budgetStates(20), nil
	}}
	args := map[string]any{"mode": "current", "format": "natural", "limit": float64(20)}
	call := queryEntitiesCall(client)
	plain := budgetCallText(t, call, context.Background(), args)
	budgeted := budgetCallText(t, call, mcp.WithJSONResponseBudget(context.Background(), 100), args)
	if plain != budgeted {
		t.Errorf("natural output changed under a budget:\n%s\n---\n%s", plain, budgeted)
	}
}

func TestQueryEntitiesStatistics_JSONBudget(t *testing.T) {
	t.Parallel()

	rows := make([]homeassistant.StatisticsResult, 20)
	for i := range rows {
		mean := float64(i)
		rows[i] = homeassistant.StatisticsResult{StatisticID: "sensor.energy_" + budgetPad, Start: float64(1704067200 + 3600*i), Mean: &mean}
	}
	client := &UniversalMockClient{GetStatisticsFn: func(context.Context, []string, string) ([]homeassistant.StatisticsResult, error) {
		return rows, nil
	}}
	args := map[string]any{"mode": modeStatistics, "statistic_ids": []any{"sensor.energy"}, "format": "json", "limit": float64(20)}
	assertJSONBudgetPage(t, queryEntitiesCall(client), args, 20, "items", "start")
}

func TestGetLogbook_JSONBudget(t *testing.T) {
	t.Parallel()

	entries := make([]homeassistant.LogbookEntry, 20)
	for i := range entries {
		entries[i] = homeassistant.LogbookEntry{
			When: fmt.Sprintf("2024-01-15T10:%02d:00Z", i), Name: budgetPad, EntityID: "light.a", State: "on",
		}
	}
	client := &UniversalMockClient{GetLogbookFn: func(context.Context, string, string, []string) ([]homeassistant.LogbookEntry, error) {
		return entries, nil
	}}
	call := func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error) {
		return NewLogbookHandlers().handleGetLogbook(ctx, client, args)
	}
	args := map[string]any{"start_time": "2024-01-15T00:00:00Z", "end_time": "2024-01-16T00:00:00Z", "limit": float64(20)}
	assertJSONBudgetPage(t, call, args, 20, "entries", "when")
}
