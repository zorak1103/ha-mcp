package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestManageAutomation_List(t *testing.T) {
	t.Parallel()

	testAutomations := []homeassistant.Automation{
		{EntityID: "automation.turn_on_lights", State: "on", FriendlyName: "Turn On Lights", LastTriggered: "2024-01-15T10:30:00Z"},
		{EntityID: "automation.turn_off_lights", State: "off", FriendlyName: "Turn Off Lights", LastTriggered: "2024-01-14T22:00:00Z"},
		{EntityID: "automation.morning_routine", State: "on", FriendlyName: "Morning Routine", LastTriggered: "2024-01-15T07:00:00Z"},
	}

	tests := []struct {
		name            string
		args            map[string]any
		client          *mockAutomationClient
		wantError       bool
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:         "success - no filters (json)",
			args:         map[string]any{"action": "list", "format": "json"},
			client:       &mockAutomationClient{automations: testAutomations},
			wantContains: []string{"automation.turn_on_lights"},
		},
		{
			name:         "success - no filters (natural)",
			args:         map[string]any{"action": "list"},
			client:       &mockAutomationClient{automations: testAutomations},
			wantContains: []string{"3 automations", "enabled", "disabled"},
		},
		{
			name:            "success - filter by state (json)",
			args:            map[string]any{"action": "list", "state": "on", "format": "json"},
			client:          &mockAutomationClient{automations: testAutomations},
			wantContains:    []string{"automation.turn_on_lights", "automation.morning_routine"},
			wantNotContains: []string{"automation.turn_off_lights"},
		},
		{
			name:            "success - filter by alias (json)",
			args:            map[string]any{"action": "list", "alias": "lights", "format": "json"},
			client:          &mockAutomationClient{automations: testAutomations},
			wantContains:    []string{"automation.turn_on_lights", "automation.turn_off_lights"},
			wantNotContains: []string{"automation.morning_routine"},
		},
		{
			name:         "error - client error",
			args:         map[string]any{"action": "list"},
			client:       &mockAutomationClient{automationsErr: errors.New("connection refused")},
			wantError:    true,
			wantContains: []string{"Error listing automations"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q", want)
				}
			}
			for _, notWant := range tt.wantNotContains {
				if strings.Contains(content, notWant) {
					t.Errorf("Expected content NOT to contain %q", notWant)
				}
			}
		})
	}
}

func TestParseAutomationFilters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		args     map[string]any
		expected automationFilters
	}{
		{"empty args", map[string]any{}, automationFilters{}},
		{"all filters", map[string]any{"state": "on", "alias": "test", "entity_id": "light.test"}, automationFilters{state: "on", alias: "test", entityID: "light.test"}},
		{"partial filters", map[string]any{"state": "off"}, automationFilters{state: "off"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseAutomationFilters(tt.args)
			if err != nil {
				t.Fatalf("parseAutomationFilters() error = %v", err)
			}
			if got != tt.expected {
				t.Errorf("parseAutomationFilters() = %+v, want %+v", got, tt.expected)
			}
		})
	}
}

func TestMatchesStateFilter(t *testing.T) {
	t.Parallel()

	auto := homeassistant.Automation{State: "on"}
	tests := []struct {
		name        string
		stateFilter string
		want        bool
	}{
		{"empty filter", "", true},
		{"matching state", "on", true},
		{"non-matching state", "off", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := matchesStateFilter(auto, tt.stateFilter); got != tt.want {
				t.Errorf("matchesStateFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesAliasFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, friendlyName, aliasFilter string
		want                            bool
	}{
		{"empty filter", "Test", "", true},
		{"exact match", "Test", "Test", true},
		{"partial match", "Turn On Lights", "on", true},
		{"case insensitive", "Turn On Lights", "LIGHTS", true},
		{"no match", "Turn On Lights", "switch", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			auto := homeassistant.Automation{FriendlyName: tt.friendlyName}
			if got := matchesAliasFilter(auto, tt.aliasFilter); got != tt.want {
				t.Errorf("matchesAliasFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesEntityIDFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		config         *homeassistant.AutomationConfig
		entityIDFilter string
		want           bool
	}{
		{"empty filter", nil, "", true},
		{"nil config with filter", nil, "light.test", false},
		{"entity in triggers", &homeassistant.AutomationConfig{Triggers: []any{map[string]any{"entity_id": "light.test"}}}, "light.test", true},
		{"entity in actions", &homeassistant.AutomationConfig{Actions: []any{map[string]any{"entity_id": "switch.test"}}}, "switch.test", true},
		{"entity not found", &homeassistant.AutomationConfig{Triggers: []any{map[string]any{"entity_id": "light.bedroom"}}}, "sensor.temp", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := matchesEntityIDFilter(tt.config, tt.entityIDFilter); got != tt.want {
				t.Errorf("matchesEntityIDFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAutomationFilters_NeedsConfigForFiltering(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		filters automationFilters
		want    bool
	}{
		{"no entity_id", automationFilters{state: "on"}, false},
		{"with entity_id", automationFilters{entityID: "light.test"}, true},
		{"empty filters", automationFilters{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.filters.needsConfigForFiltering(); got != tt.want {
				t.Errorf("needsConfigForFiltering() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildCompactAutomationOutput(t *testing.T) {
	t.Parallel()

	automations := []homeassistant.Automation{
		{EntityID: "automation.test1", State: "on", FriendlyName: "Test 1"},
		{EntityID: "automation.test2", State: "off", FriendlyName: "Test 2"},
	}

	output, err := buildCompactAutomationOutput(automations)
	if err != nil {
		t.Fatalf("buildCompactAutomationOutput() error = %v", err)
	}

	result := string(output)
	for _, expected := range []string{"automation.test1", "on", "Test 1", "automation.test2", "off"} {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected output to contain %q", expected)
		}
	}
}

func TestBuildCompactAutomationOutput_Empty(t *testing.T) {
	t.Parallel()

	output, err := buildCompactAutomationOutput([]homeassistant.Automation{})
	if err != nil {
		t.Fatalf("buildCompactAutomationOutput() error = %v", err)
	}
	if string(output) != "[]" {
		t.Errorf("Expected empty array '[]', got: %s", output)
	}
}

func TestCompactAutomationEntryJSON(t *testing.T) {
	t.Parallel()

	entry := compactAutomationEntry{
		EntityID:      "automation.test",
		State:         "on",
		Alias:         "Test Automation",
		LastTriggered: "2024-01-15T10:30:00Z",
	}

	output, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	result := string(output)
	for _, expected := range []string{"automation.test", "on", "Test Automation"} {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected output to contain %q", expected)
		}
	}
}

// TestFormatNaturalPaginationNote tests the formatNaturalPaginationNote helper.
func TestFormatNaturalPaginationNote(t *testing.T) {
	t.Parallel()

	cursor := "abc123"
	paginated := PaginatedResponse[homeassistant.Automation]{
		Items: make([]homeassistant.Automation, 2),
		Pagination: PaginationMetadata{
			Total:      10,
			NextCursor: &cursor,
		},
	}

	note := formatNaturalPaginationNote(paginated)
	if !strings.Contains(note, "2") {
		t.Errorf("note should contain item count, got %q", note)
	}
	if !strings.Contains(note, "10") {
		t.Errorf("note should contain total count, got %q", note)
	}
	if !strings.Contains(note, "abc123") {
		t.Errorf("note should contain cursor, got %q", note)
	}
}

// TestBuildPaginatedAutomationResponse tests buildPaginatedAutomationResponse.
func TestBuildPaginatedAutomationResponse(t *testing.T) {
	t.Parallel()

	t.Run("no pagination limit returns raw items", func(t *testing.T) {
		t.Parallel()
		items := json.RawMessage(`[{"id":"1"}]`)
		result := buildPaginatedAutomationResponse(PaginatedResponse[homeassistant.Automation]{
			Pagination: PaginationMetadata{Limit: 0},
		}, items)
		if string(result) != `[{"id":"1"}]` {
			t.Errorf("result = %s, want raw items", result)
		}
	})

	t.Run("with pagination wraps items", func(t *testing.T) {
		t.Parallel()
		items := json.RawMessage(`[{"id":"1"}]`)
		result := buildPaginatedAutomationResponse(PaginatedResponse[homeassistant.Automation]{
			Pagination: PaginationMetadata{Limit: 10, Total: 1},
		}, items)
		resultStr := string(result)
		if !strings.Contains(resultStr, "pagination") {
			t.Errorf("result should contain pagination, got %s", resultStr)
		}
	})
}

// TestSearchInConfigSliceValue tests the searchInConfigSliceValue helper.
func TestSearchInConfigSliceValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		items    []any
		entityID string
		want     bool
	}{
		{
			name:     "empty slice returns false",
			items:    []any{},
			entityID: "light.test",
			want:     false,
		},
		{
			name:     "string match returns true",
			items:    []any{"light.test", "sensor.temp"},
			entityID: "light.test",
			want:     true,
		},
		{
			name:     "no match returns false",
			items:    []any{"sensor.temp", "switch.fan"},
			entityID: "light.test",
			want:     false,
		},
		{
			name: "nested map match",
			items: []any{
				map[string]any{"entity_id": "light.test"},
			},
			entityID: "light.test",
			want:     true,
		},
		{
			name: "nested slice match",
			items: []any{
				[]any{"light.test", "sensor.other"},
			},
			entityID: "light.test",
			want:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := searchInConfigSliceValue(tt.items, tt.entityID)
			if got != tt.want {
				t.Errorf("searchInConfigSliceValue() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestSearchInConfigMapEntry tests searchInConfigMapEntry with target key.
func TestSearchInConfigMapEntry(t *testing.T) {
	t.Parallel()

	t.Run("target key with entity_id", func(t *testing.T) {
		t.Parallel()
		// "target" key should search for entity_id inside the target map
		val := map[string]any{
			"entity_id": "light.test",
		}
		got := searchInConfigMapEntry("target", val, "light.test")
		if !got {
			t.Error("searchInConfigMapEntry(target) should return true for matching entity_id")
		}
	})

	t.Run("target key no match", func(t *testing.T) {
		t.Parallel()
		val := map[string]any{
			"entity_id": "light.other",
		}
		got := searchInConfigMapEntry("target", val, "light.test")
		if got {
			t.Error("searchInConfigMapEntry(target) should return false for non-matching entity_id")
		}
	})

	t.Run("other key recurses into value", func(t *testing.T) {
		t.Parallel()
		got := searchInConfigMapEntry("entity_id", "light.test", "light.test")
		if !got {
			t.Error("searchInConfigMapEntry(entity_id) should return true for matching value")
		}
	})
}

// TestManageAutomation_List_WithPagination covers formatJSONPaginatedAutomations and formatNaturalPaginationNote.
func TestManageAutomation_List_WithPagination(t *testing.T) {
	t.Parallel()

	testAutomations := []homeassistant.Automation{
		{EntityID: "automation.first", State: "on", FriendlyName: "First"},
		{EntityID: "automation.second", State: "on", FriendlyName: "Second"},
		{EntityID: "automation.third", State: "on", FriendlyName: "Third"},
	}

	t.Run("json format with limit", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{automations: testAutomations}
		h := &AutomationHandlers{}
		result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
			"action": "list",
			"format": "json",
			"limit":  float64(2),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %v", result.Content)
		}
		content := result.Content[0].Text
		// Should be wrapped in pagination response
		if !strings.Contains(content, "pagination") {
			t.Errorf("paginated JSON should contain 'pagination', got: %s", content[:min(200, len(content))])
		}
	})

	t.Run("natural format with limit shows pagination note", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{automations: testAutomations}
		h := &AutomationHandlers{}
		result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
			"action": "list",
			"format": "natural",
			"limit":  float64(1),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %v", result.Content)
		}
		content := result.Content[0].Text
		// HasMore=true, should include pagination note
		if !strings.Contains(content, "Showing") {
			t.Errorf("paginated natural should contain 'Showing', got: %s", content[:min(300, len(content))])
		}
	})

	t.Run("json format verbose with limit", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{
			automations: testAutomations,
			automationMap: map[string]*homeassistant.Automation{
				"first": {
					EntityID: "automation.first",
					State:    "on",
					Config:   &homeassistant.AutomationConfig{Alias: "First", ID: "uuid-first"},
				},
			},
		}
		h := &AutomationHandlers{}
		result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
			"action":  "list",
			"format":  "json",
			"limit":   float64(1),
			"verbose": true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %v", result.Content)
		}
		content := result.Content[0].Text
		if !strings.Contains(content, "pagination") {
			t.Errorf("verbose paginated JSON should contain 'pagination', got: %s", content[:min(300, len(content))])
		}
	})
}

// TestBuildVerboseAutomationOutput tests buildVerboseAutomationOutput.
func TestBuildVerboseAutomationOutput(t *testing.T) {
	t.Parallel()

	automations := []homeassistant.Automation{
		{EntityID: "automation.test", State: "on", FriendlyName: "Test"},
	}

	// With pre-fetched configs
	configs := map[string]*homeassistant.AutomationConfig{
		"test": {Alias: "Test", ID: "uuid-test"},
	}

	result, err := buildVerboseAutomationOutput(context.Background(), &mockAutomationClient{}, automations, configs)
	if err != nil {
		t.Fatalf("buildVerboseAutomationOutput() error = %v", err)
	}
	if len(result) == 0 {
		t.Error("expected non-empty result")
	}
	if !strings.Contains(string(result), "automation.test") {
		t.Errorf("result should contain entity_id, got: %s", result)
	}
}

// TestFetchAutomationConfigs tests fetchAutomationConfigs.
func TestFetchAutomationConfigs(t *testing.T) {
	t.Parallel()

	t.Run("fetches configs for valid automations", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{
			automationMap: map[string]*homeassistant.Automation{
				"morning": {
					EntityID: "automation.morning",
					Config:   &homeassistant.AutomationConfig{Alias: "Morning Routine"},
				},
			},
		}

		automations := []homeassistant.Automation{
			{EntityID: "automation.morning", State: "on"},
		}

		configs := fetchAutomationConfigs(context.Background(), client, automations)
		if _, ok := configs["morning"]; !ok {
			t.Error("expected config for 'morning'")
		}
	})

	t.Run("skips automations without automation. prefix", func(t *testing.T) {
		t.Parallel()

		client := &mockAutomationClient{}
		// entity without automation. prefix
		automations := []homeassistant.Automation{
			{EntityID: "scene.morning", State: "on"},
		}

		configs := fetchAutomationConfigs(context.Background(), client, automations)
		if len(configs) != 0 {
			t.Errorf("expected empty configs for non-automation entity, got %d", len(configs))
		}
	})
}

func TestAutomationList_RejectsNonStringFilters(t *testing.T) {
	t.Parallel()

	mustNotList := func(t *testing.T, c *UniversalMockClient) {
		t.Helper()
		c.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			t.Errorf("HA must not be called for an invalid filter")
			return nil, nil
		}
	}

	runFilterTypeCases(t, NewAutomationHandlers().handleManageAutomation, []filterTypeCase{
		{
			name:      "numeric entity_id",
			args:      map[string]any{"action": "list", "entity_id": float64(1700000000001)},
			want:      "entity_id must be a string, got float64",
			setupMock: mustNotList,
		},
		{
			name:      "numeric alias",
			args:      map[string]any{"action": "list", "alias": float64(2024)},
			want:      "alias must be a string, got float64",
			setupMock: mustNotList,
		},
		{
			name:      "bool state",
			args:      map[string]any{"action": "list", "state": true},
			want:      "state must be a string, got bool",
			setupMock: mustNotList,
		},
		{
			name: "first wrong filter in read order wins",
			args: map[string]any{"action": "list", "alias": float64(1), "entity_id": float64(2)},
			want: "alias must be a string",
		},
		{
			name: "empty array entity_id means no filter",
			args: map[string]any{"action": "list", "entity_id": []any{}},
		},
		{
			name: "empty alias means no filter",
			args: map[string]any{"action": "list", "alias": ""},
		},
		{
			// alias is also the create payload's name; only the list path changes.
			name: "numeric alias on create keeps its required error",
			args: map[string]any{"action": "create", "alias": float64(2024)},
			want: "alias is required for create action",
		},
	})
}

func TestAutomationList_JSONIsPure(t *testing.T) {
	t.Parallel()

	three := []homeassistant.Automation{
		testAutomation("a", "on", "A"), testAutomation("b", "off", "B"), testAutomation("c", "on", "C"),
	}
	run := func(t *testing.T, automations []homeassistant.Automation, args map[string]any) string {
		t.Helper()
		full := map[string]any{"action": "list", "format": "json"}
		maps.Copy(full, args)
		result, err := (&AutomationHandlers{}).handleManageAutomation(context.Background(), &mockAutomationClient{automations: automations}, full)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return pureJSONText(t, result)
	}

	t.Run("paginated", func(t *testing.T) {
		t.Parallel()

		fields := jsonObjectFields(t, run(t, three, map[string]any{"limit": float64(2)}))
		var items []map[string]any
		if err := json.Unmarshal([]byte(fields["items"]), &items); err != nil || len(items) != 2 {
			t.Errorf("items = %s, want 2 entries", fields["items"])
		}
		var page PaginationMetadata
		if err := json.Unmarshal([]byte(fields["pagination"]), &page); err != nil || page.Total != 3 || !page.HasMore {
			t.Errorf("pagination = %s, want total 3 and has_more", fields["pagination"])
		}
	})

	t.Run("paginated without automations", func(t *testing.T) {
		t.Parallel()

		fields := jsonObjectFields(t, run(t, []homeassistant.Automation{}, map[string]any{"limit": float64(2)}))
		if fields["items"] != "[]" {
			t.Errorf("items = %s, want []", fields["items"])
		}
	})

	t.Run("unpaginated without automations", func(t *testing.T) {
		t.Parallel()

		if got := compactJSON(t, run(t, []homeassistant.Automation{}, nil)); got != "[]" {
			t.Errorf("got %s, want []", got)
		}
	})
}
