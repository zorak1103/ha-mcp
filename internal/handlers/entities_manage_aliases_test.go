package handlers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const aliasTestEntity = "light.living_room"

// aliasMock serves aliasTestEntity with the stored aliases from the single-entry
// lookup only. Its registry list has no aliases, as in Home Assistant. The
// update it receives is recorded in got.
func aliasMock(stored []string, got *homeassistant.EntityRegistryUpdateConfig) *UniversalMockClient {
	return &UniversalMockClient{
		GetEntityRegistryFn:      registryFn(homeassistant.EntityRegistryEntry{EntityID: aliasTestEntity}),
		GetEntityRegistryEntryFn: registryEntryByID(homeassistant.EntityRegistryEntry{EntityID: aliasTestEntity, Aliases: stored}),
		UpdateEntityRegistryEntryFn: func(_ context.Context, entityID string, cfg homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
			*got = cfg
			return &homeassistant.EntityRegistryEntry{EntityID: entityID, Aliases: cfg.Aliases}, nil
		},
	}
}

// Issue #530: add and remove must start from the stored aliases, which only the
// single-entry lookup returns, and keep the computed-name placeholder ("").
func TestManageEntity_UpdateAliases_Merge(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		stored   []string
		mode     string
		provided []any
		want     []string
	}{
		{"default mode adds", []string{"old"}, "", []any{"new"}, []string{"old", "new"}},
		{"add keeps the placeholder", []string{"", "old"}, arrayModeAdd, []any{"new"}, []string{"", "old", "new"}},
		{"add skips a stored alias", []string{"", "old"}, arrayModeAdd, []any{"old"}, []string{"", "old"}},
		{"remove keeps the others", []string{"", "keep", "drop"}, arrayModeRemove, []any{"drop"}, []string{"", "keep"}},
		{"remove the last alias", []string{"drop"}, arrayModeRemove, []any{"drop"}, []string{}},
		{"add ignores blank aliases", []string{"old"}, arrayModeAdd, []any{"", "  ", "new"}, []string{"old", "new"}},
		{"remove ignores blank aliases", []string{"", "old"}, arrayModeRemove, []any{""}, []string{"", "old"}},
		{"replace keeps the placeholder", []string{"", "old"}, arrayModeReplace, []any{"new"}, []string{"", "new"}},
		{"replace keeps a later placeholder behind the aliases", []string{"old", ""}, arrayModeReplace, []any{"new"}, []string{"new", ""}},
		{"replace adds no placeholder", []string{"old"}, arrayModeReplace, []any{"", "new"}, []string{"new"}},
		{"replace with an empty array leaves the placeholder", []string{"", "old"}, arrayModeReplace, []any{}, []string{""}},
		{"replace with an empty array clears", []string{"old"}, arrayModeReplace, []any{}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got homeassistant.EntityRegistryUpdateConfig
			result := runEntityUpdate(t, aliasMock(tt.stored, &got), aliasTestEntity,
				map[string]any{"aliases": tt.provided, "alias_mode": tt.mode})
			if result.IsError {
				t.Fatalf("unexpected error result: %s", allResultText(result))
			}
			if got.Aliases == nil || !slices.Equal(got.Aliases, tt.want) {
				t.Errorf("written aliases = %#v, want %#v", got.Aliases, tt.want)
			}
		})
	}
}

func TestManageEntity_UpdateAliases_LookupFailureWritesNothing(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		lookup func(context.Context, string) (*homeassistant.EntityRegistryEntry, error)
		want   string
	}{
		"not registered": {registryEntryByID(), "entity 'light.living_room' not found in registry"},
		"connection lost": {func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
			return nil, errors.New("connection lost")
		}, "connection lost"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got homeassistant.EntityRegistryUpdateConfig
			mock := aliasMock(nil, &got)
			mock.GetEntityRegistryEntryFn = tt.lookup
			mock.UpdateEntityRegistryEntryFn = func(context.Context, string, homeassistant.EntityRegistryUpdateConfig) (*homeassistant.EntityRegistryEntry, error) {
				t.Error("nothing may be written when the stored aliases are unknown")
				return nil, errors.New("unexpected write")
			}
			for _, mode := range []string{arrayModeAdd, arrayModeRemove, arrayModeReplace} {
				result := runEntityUpdate(t, mock, aliasTestEntity, map[string]any{"aliases": []any{"new"}, "alias_mode": mode})
				if text := allResultText(result); !result.IsError || !strings.Contains(text, tt.want) {
					t.Errorf("%s: want an error with %q, got: %s", mode, tt.want, text)
				}
			}
		})
	}
}

func TestManageEntity_GetShowsAliases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, format string
		stored       []string
		want, unwant string
	}{
		{"natural", formatNatural, []string{"", "main light", "big light"}, "Aliases: main light, big light", "Aliases: ,"},
		{"json", formatJSON, []string{"", "main light", "big light"}, `"aliases":["main light","big light"]`, `"aliases":[""`},
		{"natural placeholder only", formatNatural, []string{""}, aliasTestEntity, "Aliases"},
		{"json placeholder only", formatJSON, []string{""}, aliasTestEntity, "aliases"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got homeassistant.EntityRegistryUpdateConfig
			result, err := NewEntityManageHandlers().handleManageEntity(context.Background(), aliasMock(tt.stored, &got), map[string]any{
				"action": "get", "entity_id": aliasTestEntity, "format": tt.format,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if text := allResultText(result); !strings.Contains(text, tt.want) || strings.Contains(text, tt.unwant) {
				t.Errorf("want %q and not %q in:\n%s", tt.want, tt.unwant, text)
			}
		})
	}
}
