package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestAnalysisHandlers_matchAreaIDField(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		field  any
		areaID string
		want   bool
	}{
		{
			name:   "nil field returns false",
			field:  nil,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "matching string field",
			field:  "living_room",
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "non-matching string field",
			field:  "bedroom",
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "matching in slice field",
			field:  []any{"bedroom", "living_room", "kitchen"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "not matching in slice field",
			field:  []any{"bedroom", "kitchen"},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "empty slice field",
			field:  []any{},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "slice with non-string elements",
			field:  []any{123, true, nil},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "unsupported type returns false",
			field:  123,
			areaID: "living_room",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.matchAreaIDField(tt.field, tt.areaID)
			if got != tt.want {
				t.Errorf("matchAreaIDField() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_searchAreaInMap(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		m      map[string]any
		areaID string
		want   bool
	}{
		{
			name:   "direct area_id string match",
			m:      map[string]any{"area_id": "living_room"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "direct area_id slice match",
			m:      map[string]any{"area_id": []any{"bedroom", "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "target.area_id string match",
			m:      map[string]any{"target": map[string]any{"area_id": "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "target.area_id slice match",
			m:      map[string]any{"target": map[string]any{"area_id": []any{"living_room"}}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "nested match in subvalue",
			m:      map[string]any{"data": map[string]any{"area_id": "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "deeply nested match",
			m:      map[string]any{"outer": map[string]any{"inner": map[string]any{"area_id": "living_room"}}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "no match",
			m:      map[string]any{"area_id": "bedroom", "target": map[string]any{"area_id": "kitchen"}},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "empty map",
			m:      map[string]any{},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "target is not a map",
			m:      map[string]any{"target": "not_a_map"},
			areaID: "living_room",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.searchAreaInMap(tt.m, tt.areaID)
			if got != tt.want {
				t.Errorf("searchAreaInMap() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_searchAreaInValue(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		val    any
		areaID string
		want   bool
	}{
		{
			name:   "nil value returns false",
			val:    nil,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "matching string",
			val:    "living_room",
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "non-matching string",
			val:    "bedroom",
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "slice with match",
			val:    []any{"bedroom", "living_room"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "slice without match",
			val:    []any{"bedroom", "kitchen"},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "map with area_id match",
			val:    map[string]any{"area_id": "living_room"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "unsupported type returns false",
			val:    123,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "bool type returns false",
			val:    true,
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "float type returns false",
			val:    3.14,
			areaID: "living_room",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.searchAreaInValue(tt.val, tt.areaID)
			if got != tt.want {
				t.Errorf("searchAreaInValue() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_searchAreaInSlice(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name   string
		items  []any
		areaID string
		want   bool
	}{
		{
			name:   "empty slice",
			items:  []any{},
			areaID: "living_room",
			want:   false,
		},
		{
			name:   "direct string match in slice",
			items:  []any{"bedroom", "living_room", "kitchen"},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "map with area_id in slice",
			items:  []any{map[string]any{"area_id": "living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "nested slice with match",
			items:  []any{[]any{"living_room"}},
			areaID: "living_room",
			want:   true,
		},
		{
			name:   "no match in slice",
			items:  []any{"bedroom", map[string]any{"area_id": "kitchen"}},
			areaID: "living_room",
			want:   false,
		},
		{
			name: "complex Home Assistant action structure",
			items: []any{
				map[string]any{
					"service": "light.turn_on",
					"target": map[string]any{
						"area_id": "living_room",
					},
				},
			},
			areaID: "living_room",
			want:   true,
		},
		{
			name: "multiple areas in target",
			items: []any{
				map[string]any{
					"service": "light.turn_off",
					"target": map[string]any{
						"area_id": []any{"bedroom", "living_room"},
					},
				},
			},
			areaID: "living_room",
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := h.searchAreaInSlice(tt.items, tt.areaID)
			if got != tt.want {
				t.Errorf("searchAreaInSlice() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestHandleAnalyzeEntity_AreaScanFailureIsReported verifies that area-reference API failures
// are not presented as a complete scan with missing references.
func TestHandleAnalyzeEntity_AreaScanFailureIsReported(t *testing.T) {
	t.Parallel()

	entityID := "light.area_entity"
	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "on"}, nil
		},
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{{EntityID: entityID, AreaID: "living_room"}}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, errors.New("automation list unavailable")
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return nil, nil
		},
	}

	result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), client, map[string]any{
		"entity_id": entityID,
		"format":    "natural",
	})
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "areas (listing automations: automation list unavailable)") {
		t.Fatalf("expected area scan failure warning, got:\n%s", text)
	}
	if strings.Contains(text, "scanned: scripts, scenes, dashboards, helper_templates, groups, areas") {
		t.Fatalf("failed area scan was reported as scanned, got:\n%s", text)
	}
}

func TestFindAreaAutomationReferences_ReportsFetchFailureAndSkipsNilConfig(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{
				{EntityID: "automation.failed", FriendlyName: "Failed"},
				{EntityID: "automation.empty", FriendlyName: "Empty"},
			}, nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			if id == "failed" {
				return nil, errors.New("automation unavailable")
			}
			return &homeassistant.Automation{EntityID: "automation.empty"}, nil
		},
	}

	refs := &EntityReferences{}
	err := NewAnalysisHandlers().findAreaAutomationReferences(context.Background(), client, "living_room", refs)
	if err == nil || !strings.Contains(err.Error(), "getting automation automation.failed: automation unavailable") {
		t.Fatalf("expected fetch failure, got %v", err)
	}
	if len(refs.AreaReferences) != 0 {
		t.Fatalf("nil-config automation should not create references: %+v", refs.AreaReferences)
	}
}

func TestFindAreaScriptReferences_SkipsScriptsWithoutAreaMatch(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{
				{EntityID: "script.other"},
				{EntityID: "script.no_sequence"},
			}, nil
		},
		GetScriptConfigFn: func(_ context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
			if entityID == "script.other" {
				return &homeassistant.ScriptConfig{Sequence: []any{
					map[string]any{"action": "light.turn_off", "target": map[string]any{"area_id": "kitchen"}},
				}}, nil
			}
			return &homeassistant.ScriptConfig{}, nil
		},
	}

	refs := &EntityReferences{}
	err := NewAnalysisHandlers().findAreaScriptReferences(context.Background(), client, "living_room", refs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(refs.AreaReferences) != 0 {
		t.Fatalf("scripts without an area match should be skipped: %+v", refs.AreaReferences)
	}
}

func TestFindAreaReferencesWithSnapshot_UnassignedEntitySkipsScans(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			t.Fatal("unassigned entities must not scan automations")
			return nil, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			t.Fatal("unassigned entities must not scan scripts")
			return nil, nil
		},
	}

	err := NewAnalysisHandlers().findAreaReferencesWithSnapshot(
		context.Background(), client, &AnalysisSnapshot{}, "light.unassigned", &EntityReferences{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFindAreaReferencesWithSnapshot_ReportsScriptScanFailure(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return nil, errors.New("script list unavailable")
		},
	}
	snapshot := &AnalysisSnapshot{
		EntityRegistry: []homeassistant.EntityRegistryEntry{{EntityID: "light.assigned", AreaID: "living_room"}},
	}

	err := NewAnalysisHandlers().findAreaReferencesWithSnapshot(
		context.Background(), client, snapshot, "light.assigned", &EntityReferences{},
	)
	if err == nil || !strings.Contains(err.Error(), "listing scripts: script list unavailable") {
		t.Fatalf("expected script scan failure, got %v", err)
	}
}
