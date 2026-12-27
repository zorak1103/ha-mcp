package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

type registryItem struct{ id, name string }

// fastWaitContext keeps the post-delete wait of tools that poll for the entity short.
func fastWaitContext() context.Context {
	return mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
}

// registryTool runs one manage_<kind> call against items and reports the ids it wrote to.
type registryTool struct {
	kind string
	call func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error)
}

func registryTools() []registryTool {
	return []registryTool{
		{
			kind: "area",
			call: func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error) {
				var written []string
				client := &UniversalMockClient{
					GetAreaRegistryFn: func(context.Context) ([]homeassistant.AreaRegistryEntry, error) {
						entries := make([]homeassistant.AreaRegistryEntry, len(items))
						for i, item := range items {
							entries[i] = homeassistant.AreaRegistryEntry{AreaID: item.id, Name: item.name}
						}
						return entries, nil
					},
					UpdateAreaFn: func(_ context.Context, id string, _ homeassistant.AreaConfig) (*homeassistant.AreaRegistryEntry, error) {
						written = append(written, id)
						return &homeassistant.AreaRegistryEntry{AreaID: id}, nil
					},
					DeleteAreaFn: func(_ context.Context, id string) error {
						written = append(written, id)
						return nil
					},
				}
				result, err := NewAreaHandlers().handleManageArea(ctx, client, args)
				return result, written, err
			},
		},
		{
			kind: "floor",
			call: func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error) {
				var written []string
				client := &UniversalMockClient{
					GetFloorRegistryFn: func(context.Context) ([]homeassistant.FloorRegistryEntry, error) {
						entries := make([]homeassistant.FloorRegistryEntry, len(items))
						for i, item := range items {
							entries[i] = homeassistant.FloorRegistryEntry{FloorID: item.id, Name: item.name}
						}
						return entries, nil
					},
					UpdateFloorFn: func(_ context.Context, id string, _ homeassistant.FloorConfig) (*homeassistant.FloorRegistryEntry, error) {
						written = append(written, id)
						return &homeassistant.FloorRegistryEntry{FloorID: id}, nil
					},
					DeleteFloorFn: func(_ context.Context, id string) error {
						written = append(written, id)
						return nil
					},
				}
				result, err := NewFloorHandlers().handleManageFloor(ctx, client, args)
				return result, written, err
			},
		},
		{
			kind: "label",
			call: func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error) {
				var written []string
				client := &UniversalMockClient{
					GetLabelRegistryFn: func(context.Context) ([]homeassistant.LabelRegistryEntry, error) {
						entries := make([]homeassistant.LabelRegistryEntry, len(items))
						for i, item := range items {
							entries[i] = homeassistant.LabelRegistryEntry{LabelID: item.id, Name: item.name}
						}
						return entries, nil
					},
					UpdateLabelFn: func(_ context.Context, id string, _ homeassistant.LabelConfig) (*homeassistant.LabelRegistryEntry, error) {
						written = append(written, id)
						return &homeassistant.LabelRegistryEntry{LabelID: id}, nil
					},
					DeleteLabelFn: func(_ context.Context, id string) error {
						written = append(written, id)
						return nil
					},
				}
				result, err := NewLabelHandlers().handleManageLabel(ctx, client, args)
				return result, written, err
			},
		},
		{
			kind: "zone",
			call: func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error) {
				var written []string
				client := &UniversalMockClient{
					GetZonesFn: func(context.Context) ([]homeassistant.ZoneRegistryEntry, error) {
						entries := make([]homeassistant.ZoneRegistryEntry, len(items))
						for i, item := range items {
							entries[i] = homeassistant.ZoneRegistryEntry{ID: item.id, Name: item.name}
						}
						return entries, nil
					},
					UpdateZoneFn: func(_ context.Context, id string, _ homeassistant.ZoneConfig) (*homeassistant.ZoneRegistryEntry, error) {
						written = append(written, id)
						return &homeassistant.ZoneRegistryEntry{ID: id}, nil
					},
					DeleteZoneFn: func(_ context.Context, id string) error {
						written = append(written, id)
						return nil
					},
				}
				result, err := NewZoneHandlers().handleManageZone(ctx, client, args)
				return result, written, err
			},
		},
		{
			kind: "tag",
			call: func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error) {
				var written []string
				client := &UniversalMockClient{
					GetTagsFn: func(context.Context) ([]homeassistant.TagRegistryEntry, error) {
						entries := make([]homeassistant.TagRegistryEntry, len(items))
						for i, item := range items {
							entries[i] = homeassistant.TagRegistryEntry{TagID: item.id, Name: item.name}
						}
						return entries, nil
					},
					UpdateTagFn: func(_ context.Context, id string, _ homeassistant.TagConfig) (*homeassistant.TagRegistryEntry, error) {
						written = append(written, id)
						return &homeassistant.TagRegistryEntry{TagID: id}, nil
					},
					DeleteTagFn: func(_ context.Context, id string) error {
						written = append(written, id)
						return nil
					},
				}
				result, err := NewTagHandlers().handleManageTag(ctx, client, args)
				return result, written, err
			},
		},
		{
			kind: "person",
			call: func(ctx context.Context, items []registryItem, args map[string]any) (*mcp.ToolsCallResult, []string, error) {
				var written []string
				client := &UniversalMockClient{
					GetPersonsFn: func(context.Context) ([]homeassistant.PersonRegistryEntry, error) {
						entries := make([]homeassistant.PersonRegistryEntry, len(items))
						for i, item := range items {
							entries[i] = homeassistant.PersonRegistryEntry{ID: item.id, Name: item.name}
						}
						return entries, nil
					},
					UpdatePersonFn: func(_ context.Context, id string, _ homeassistant.PersonConfig) (*homeassistant.PersonRegistryEntry, error) {
						written = append(written, id)
						return &homeassistant.PersonRegistryEntry{ID: id}, nil
					},
					DeletePersonFn: func(_ context.Context, id string) error {
						written = append(written, id)
						return nil
					},
				}
				result, err := NewPersonHandlers().handleManagePerson(ctx, client, args)
				return result, written, err
			},
		},
	}
}

// TestRegistryTools_WriteTargetsExactly pins issue #510: update and delete never act on a guess.
func TestRegistryTools_WriteTargetsExactly(t *testing.T) {
	t.Parallel()

	offices := []registryItem{{"id_home", "Home Office"}, {"id_office", "Office"}}
	tests := []struct {
		name        string
		items       []registryItem
		input       string
		wantID      string
		wantContain []string
	}{
		{name: "exact id", items: offices, input: "id_home", wantID: "id_home"},
		{name: "exact name beats earlier partial match", items: offices, input: "Office", wantID: "id_office"},
		{name: "exact name ignores case", items: offices, input: "oFFICE", wantID: "id_office"},
		{name: "id beats another item's name", items: []registryItem{{"a", "office"}, {"office", "b"}}, input: "office", wantID: "office"},
		{name: "fragment of several", items: offices, input: "off", wantContain: []string{"not found: off", "Home Office (id_home)", "Office (id_office)"}},
		{name: "fragment of one", items: offices, input: "home", wantContain: []string{"not found: home", "Home Office (id_home)"}},
		{
			name:  "shared name",
			items: []registryItem{{"id_1", "Office"}, {"id_2", "office"}, {"id_3", "Home Office"}},
			input: "Office", wantContain: []string{"ambiguous", "matches 2", "Office (id_1)", "office (id_2)"},
		},
		{name: "no match", items: offices, input: "garage", wantContain: []string{"not found: garage"}},
	}

	for _, tool := range registryTools() {
		for _, action := range []string{"update", "delete"} {
			for _, tt := range tests {
				t.Run(tool.kind+"/"+action+"/"+tt.name, func(t *testing.T) {
					t.Parallel()
					result, written, err := tool.call(fastWaitContext(), tt.items, map[string]any{
						"action": action, tool.kind + "_id": tt.input, "icon": "mdi:desk",
					})
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					text := resultText(t, result)
					if tt.wantID == "" {
						if !result.IsError || len(written) != 0 {
							t.Fatalf("want a refusal without a write, got IsError=%v, written=%v: %s", result.IsError, written, text)
						}
						for _, want := range tt.wantContain {
							if !strings.Contains(text, want) {
								t.Errorf("error %q does not contain %q", text, want)
							}
						}
						return
					}
					if result.IsError || len(written) != 1 || written[0] != tt.wantID {
						t.Fatalf("written = %v, want [%s]: %s", written, tt.wantID, text)
					}
				})
			}
		}
	}
}

// TestRegistryTools_GetPrefersExactName pins that get keeps its partial match, after an exact name.
func TestRegistryTools_GetPrefersExactName(t *testing.T) {
	t.Parallel()

	items := []registryItem{{"id_home", "Home Office"}, {"id_office", "Office"}}
	for _, tool := range registryTools() {
		for input, wantID := range map[string]string{"id_home": "id_home", "office": "id_office", "off": "id_home"} {
			t.Run(tool.kind+"/"+input, func(t *testing.T) {
				t.Parallel()
				result, _, err := tool.call(fastWaitContext(), items, map[string]any{
					"action": "get", tool.kind + "_id": input, "format": "json",
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if text := resultText(t, result); result.IsError || !strings.Contains(text, `"`+wantID+`"`) {
					t.Errorf("get %q: want %s, got %s", input, wantID, text)
				}
			})
		}
	}
}

// TestRegistryLookup_HintsAreCapped pins that a short fragment does not list a whole registry.
func TestRegistryLookup_HintsAreCapped(t *testing.T) {
	t.Parallel()

	labels := make([]homeassistant.LabelRegistryEntry, maxRegistryHints+2)
	for i := range labels {
		labels[i] = homeassistant.LabelRegistryEntry{LabelID: fmt.Sprintf("id_%d", i), Name: fmt.Sprintf("Room %d", i)}
	}
	_, err := labelLookup.findForWrite(labels, "room")
	if !errors.Is(err, errRegistryItemNotFound) {
		t.Fatalf("err = %v, want errRegistryItemNotFound", err)
	}
	if got := strings.Count(err.Error(), "(id_"); got != maxRegistryHints {
		t.Errorf("%d candidates named, want %d: %v", got, maxRegistryHints, err)
	}
	if !strings.Contains(err.Error(), "or 2 more") {
		t.Errorf("error does not count the omitted candidates: %v", err)
	}
}
