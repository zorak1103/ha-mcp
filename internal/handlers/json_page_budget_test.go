package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// budgetCall runs a handler with args under ctx and returns its text.
type budgetCall func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error)

// budgetPage is what the budget test reads from a JSON page.
type budgetPage struct {
	ids     []string
	hasMore bool
	next    *string
}

// budgetPageParser reads a budgetPage from a tool's JSON text.
type budgetPageParser func(t *testing.T, text string) budgetPage

// paginationParser parses pages shaped {itemsKey: [...], "pagination": {...}}.
func paginationParser(itemsKey, idKey string) budgetPageParser {
	return func(t *testing.T, text string) budgetPage {
		t.Helper()
		ids, meta := budgetPageKeys(t, text, itemsKey, idKey)
		if meta.Count != len(ids) {
			t.Errorf("pagination.count = %d, items %d", meta.Count, len(ids))
		}
		return budgetPage{ids: ids, hasMore: meta.HasMore, next: meta.NextCursor}
	}
}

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

// budgetCallText calls the handler with args under a JSON byte budget (0 =
// none) and returns its text.
func budgetCallText(t *testing.T, call budgetCall, budget int, args map[string]any) string {
	t.Helper()
	ctx := context.Background()
	if budget > 0 {
		ctx = mcp.WithJSONResponseBudget(ctx, budget)
	}
	result, err := call(ctx, args)
	if err != nil || result == nil || result.IsError {
		t.Fatalf("call failed: err=%v result=%+v", err, result)
	}
	return result.Content[0].Text
}

// assertJSONBudgetPage is the shared budget test: args request a JSON page of
// all items; with half the full size as budget, the page shrinks to fit,
// keeps has_more and a cursor whose next page starts at the first item left out.
func assertJSONBudgetPage(t *testing.T, call budgetCall, args map[string]any, parse budgetPageParser) {
	t.Helper()

	full := budgetCallText(t, call, 0, args)
	fullPage := parse(t, full)
	n := len(fullPage.ids)
	if n < 2 || fullPage.hasMore {
		t.Fatalf("full page holds %d items (has_more %v), want all items, at least 2", n, fullPage.hasMore)
	}

	budget := len(full) / 2
	text := budgetCallText(t, call, budget, args)
	if !json.Valid([]byte(text)) {
		t.Fatalf("budgeted page is not valid JSON: %.200s", text)
	}
	if len(text) > budget {
		t.Errorf("budgeted page is %d bytes, budget %d", len(text), budget)
	}
	page := parse(t, text)
	count := len(page.ids)
	if count < 1 || count >= n {
		t.Fatalf("count = %d, want 1 <= count < %d", count, n)
	}
	if !page.hasMore || page.next == nil {
		t.Fatalf("page has_more=%v next=%v, want has_more and next_cursor", page.hasMore, page.next)
	}

	next := maps.Clone(args)
	delete(next, "limit")
	next["cursor"] = *page.next
	nextPage := parse(t, budgetCallText(t, call, budget, next))
	if len(nextPage.ids) == 0 || nextPage.ids[0] != fullPage.ids[count] {
		t.Errorf("next page starts at %v, want %q (item %d)", nextPage.ids, fullPage.ids[count], count)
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
			assertJSONBudgetPage(t, call, args, paginationParser("items", "entity_id"))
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
			assertJSONBudgetPage(t, queryEntitiesCall(client), args, paginationParser("items", "entity_id"))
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
	plain := budgetCallText(t, call, 0, args)
	budgeted := budgetCallText(t, call, 100, args)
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
	client := &UniversalMockClient{GetStatisticsFn: func(context.Context, []string, string, time.Time, time.Time) ([]homeassistant.StatisticsResult, error) {
		return rows, nil
	}}
	args := map[string]any{"mode": modeStatistics, "statistic_ids": []any{"sensor.energy"}, "format": "json", "limit": float64(20)}
	assertJSONBudgetPage(t, queryEntitiesCall(client), args, paginationParser("items", "start"))
}

// logbookBudgetCall returns a get_logbook call over 20 roughly 200-byte entries.
func logbookBudgetCall() budgetCall {
	entries := make([]homeassistant.LogbookEntry, 20)
	for i := range entries {
		entries[i] = homeassistant.LogbookEntry{
			When: fmt.Sprintf("2024-01-15T10:%02d:00Z", i), Name: budgetPad, EntityID: "light.a", State: "on",
		}
	}
	client := &UniversalMockClient{GetLogbookFn: func(context.Context, string, string, []string) ([]homeassistant.LogbookEntry, error) {
		return entries, nil
	}}
	return func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error) {
		return NewLogbookHandlers().handleGetLogbook(ctx, client, args)
	}
}

func TestGetLogbook_JSONBudget(t *testing.T) {
	t.Parallel()

	args := map[string]any{
		"start_time": "2024-01-15T00:00:00Z", "end_time": "2024-01-16T00:00:00Z", "limit": float64(20), "format": "json",
	}
	assertJSONBudgetPage(t, logbookBudgetCall(), args, paginationParser("entries", "when"))
}

// Entries mode answers in JSON whatever the format, but the server enforces
// the size limit only for format=json, so only that format is budgeted.
func TestGetLogbook_DefaultFormatIgnoresBudget(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"", "natural"} {
		t.Run("format="+format, func(t *testing.T) {
			t.Parallel()
			args := map[string]any{"start_time": "2024-01-15T00:00:00Z", "end_time": "2024-01-16T00:00:00Z", "limit": float64(20)}
			if format != "" {
				args["format"] = format
			}
			call := logbookBudgetCall()
			plain := budgetCallText(t, call, 0, args)
			budgeted := budgetCallText(t, call, 100, args)
			if plain != budgeted {
				t.Errorf("format %q output changed under a budget (%d -> %d bytes)", format, len(plain), len(budgeted))
			}
		})
	}
}

func registryCall(client homeassistant.Client) budgetCall {
	return func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error) {
		return NewConsolidatedRegistryHandlers().handleGetRegistry(ctx, client, args)
	}
}

func budgetRegistry(n int) ([]homeassistant.EntityRegistryEntry, []homeassistant.DeviceRegistryEntry) {
	entities := make([]homeassistant.EntityRegistryEntry, n)
	devices := make([]homeassistant.DeviceRegistryEntry, n)
	for i := range n {
		devices[i] = homeassistant.DeviceRegistryEntry{ID: fmt.Sprintf("d%03d", i), Name: budgetPad}
		entities[i] = homeassistant.EntityRegistryEntry{
			EntityID: fmt.Sprintf("sensor.s%03d", i), Platform: "demo", Name: budgetPad, DeviceID: devices[i].ID,
		}
	}
	return entities, devices
}

func TestGetRegistryEntities_JSONBudget(t *testing.T) {
	t.Parallel()

	entities, devices := budgetRegistry(20)
	client := &mockConsolidatedRegistryClient{entityRegistry: entities, deviceRegistry: devices}
	args := map[string]any{"type": "entities", "format": "json", "limit": float64(20)}
	assertJSONBudgetPage(t, registryCall(client), args, paginationParser("items", "entity_id"))
}

func TestGetRegistryDevices_JSONBudget(t *testing.T) {
	t.Parallel()

	for _, includeEntities := range []bool{false, true} {
		t.Run(fmt.Sprintf("include_entities=%v", includeEntities), func(t *testing.T) {
			t.Parallel()
			entities, devices := budgetRegistry(20)
			client := &mockConsolidatedRegistryClient{entityRegistry: entities, deviceRegistry: devices}
			args := map[string]any{"type": "devices", "format": "json", "limit": float64(20), "include_entities": includeEntities}
			assertJSONBudgetPage(t, registryCall(client), args, paginationParser("items", "id"))
		})
	}
}

func statisticsCall(client homeassistant.Client) budgetCall {
	return func(ctx context.Context, args map[string]any) (*mcp.ToolsCallResult, error) {
		return (&StatisticsHandlers{}).handleManageStatistics(ctx, client, args)
	}
}

func budgetStatisticMetas(n int) []homeassistant.StatisticMeta {
	metas := make([]homeassistant.StatisticMeta, n)
	for i := range metas {
		metas[i] = homeassistant.StatisticMeta{StatisticID: fmt.Sprintf("sensor.s%03d", i), Name: &budgetPad, Source: "recorder"}
	}
	return metas
}

// statisticListParser parses manage_statistics list JSON.
func statisticListParser(t *testing.T, text string) budgetPage {
	t.Helper()
	var resp struct {
		StatisticIDs []homeassistant.StatisticMeta `json:"statistic_ids"`
		Returned     int                           `json:"returned"`
		Truncated    bool                          `json:"truncated"`
		NextCursor   *string                       `json:"next_cursor"`
	}
	if err := json.Unmarshal([]byte(text), &resp); err != nil {
		t.Fatalf("list JSON: %v (%.200s)", err, text)
	}
	ids := make([]string, 0, len(resp.StatisticIDs))
	for _, m := range resp.StatisticIDs {
		ids = append(ids, m.StatisticID)
	}
	if resp.Returned != len(ids) {
		t.Errorf("returned = %d, items %d", resp.Returned, len(ids))
	}
	return budgetPage{ids: ids, hasMore: resp.Truncated, next: resp.NextCursor}
}

// statisticValidateParser parses manage_statistics validate JSON; ids are
// the issue map's keys in sorted order (the paging order).
func statisticValidateParser(t *testing.T, text string) budgetPage {
	t.Helper()
	var resp struct {
		Issues      map[string]json.RawMessage `json:"issues"`
		TotalIDs    int                        `json:"total_ids"`
		ReturnedIDs int                        `json:"returned_ids"`
		Truncated   bool                       `json:"truncated"`
		NextCursor  *string                    `json:"next_cursor"`
	}
	if err := json.Unmarshal([]byte(text), &resp); err != nil {
		t.Fatalf("validate JSON: %v (%.200s)", err, text)
	}
	ids := slices.Sorted(maps.Keys(resp.Issues))
	if resp.ReturnedIDs != len(ids) {
		t.Errorf("returned_ids = %d, issue ids %d", resp.ReturnedIDs, len(ids))
	}
	if resp.Truncated && resp.ReturnedIDs >= resp.TotalIDs {
		t.Errorf("truncated with returned_ids %d >= total_ids %d", resp.ReturnedIDs, resp.TotalIDs)
	}
	return budgetPage{ids: ids, hasMore: resp.Truncated, next: resp.NextCursor}
}

func TestManageStatisticsList_JSONBudget(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{ListStatisticIDsFn: func(context.Context, string) ([]homeassistant.StatisticMeta, error) {
		return budgetStatisticMetas(20), nil
	}}
	args := map[string]any{"action": statActionList, "format": "json", "limit": float64(20)}
	assertJSONBudgetPage(t, statisticsCall(client), args, statisticListParser)
}

func TestManageStatisticsList_JSONBudget_DefaultLimit(t *testing.T) {
	t.Parallel()

	metas := budgetStatisticMetas(150)
	client := &UniversalMockClient{ListStatisticIDsFn: func(context.Context, string) ([]homeassistant.StatisticMeta, error) {
		return metas, nil
	}}
	call := statisticsCall(client)
	tenPage := budgetCallText(t, call, 0,
		map[string]any{"action": statActionList, "format": "json", "limit": float64(10)})
	budget := len(tenPage) + 50

	text := budgetCallText(t, call, budget, map[string]any{"action": statActionList, "format": "json"})
	if len(text) > budget {
		t.Errorf("default page is %d bytes, budget %d", len(text), budget)
	}
	page := statisticListParser(t, text)
	if len(page.ids) != 10 || !page.hasMore || page.next == nil {
		t.Errorf("default page: %d ids, truncated %v, cursor %v; want 10 ids with truncated and a cursor",
			len(page.ids), page.hasMore, page.next)
	}
}

func TestManageStatisticsValidate_JSONBudget(t *testing.T) {
	t.Parallel()

	issues := make(map[string][]homeassistant.StatisticValidationIssue, 20)
	for i := range 20 {
		issues[fmt.Sprintf("sensor.s%03d", i)] = []homeassistant.StatisticValidationIssue{
			{Type: "no_state", Data: map[string]any{"statistic_id": budgetPad}},
		}
	}
	client := &UniversalMockClient{ValidateStatisticsFn: func(context.Context) (map[string][]homeassistant.StatisticValidationIssue, error) {
		return issues, nil
	}}
	args := map[string]any{"action": statActionValidate, "format": "json", "limit": float64(20)}
	assertJSONBudgetPage(t, statisticsCall(client), args, statisticValidateParser)
}
