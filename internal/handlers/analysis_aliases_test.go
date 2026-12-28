package handlers

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Issue #532: Home Assistant's registry list has no aliases, so analyze_entity
// must take them from the single entry, and hide the computed-name placeholder
// (null, decoded to "").
func TestHandleAnalyzeEntity_Aliases(t *testing.T) {
	t.Parallel()

	const entityID = "light.x"
	listed := homeassistant.EntityRegistryEntry{EntityID: entityID, Platform: "demo"}
	withAliases := func(aliases ...string) func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
		entry := listed
		entry.Aliases = aliases
		return registryEntryOK(entry)
	}
	inSnapshot := func(context.Context) ([]homeassistant.Entity, error) {
		return []homeassistant.Entity{{EntityID: entityID, State: "on"}}, nil
	}
	onlySingleState := func(context.Context, string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
	}

	tests := []struct {
		name   string
		client *mockAnalysisClient
		want   []string
	}{
		{"state in snapshot", &mockAnalysisClient{GetStatesFn: inSnapshot, GetEntityRegistryEntryFn: withAliases("", "lamp", "big lamp")}, []string{"lamp", "big lamp"}},
		{"state from single lookup", &mockAnalysisClient{GetStateFn: onlySingleState, GetEntityRegistryEntryFn: withAliases("lamp")}, []string{"lamp"}},
		{"no state", &mockAnalysisClient{GetStateFn: stateNotFound, GetEntityRegistryEntryFn: withAliases("", "lamp")}, []string{"lamp"}},
		{"placeholder only", &mockAnalysisClient{GetStatesFn: inSnapshot, GetEntityRegistryEntryFn: withAliases("")}, nil},
		{"lookup failure keeps the list entry", &mockAnalysisClient{GetStatesFn: inSnapshot, GetEntityRegistryEntryFn: registryEntryConnectionLost}, nil},
		{"rejected lookup keeps the list entry", &mockAnalysisClient{GetStatesFn: inSnapshot}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.client.GetEntityRegistryFn = registryListOf(listed)

			analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), tt.client, entityID)
			if analysis.Registry == nil || analysis.Registry.Platform != "demo" {
				t.Fatalf("Registry = %+v, want the registry entry", analysis.Registry)
			}
			if !slices.Equal(analysis.Registry.Aliases, tt.want) {
				t.Errorf("Aliases = %q, want %q", analysis.Registry.Aliases, tt.want)
			}

			result := analyzeEntityCall(t, tt.client, entityID, formatNatural)
			if result.IsError {
				t.Fatalf("natural: %s", result.Content[0].Text)
			}
			text := result.Content[0].Text
			if len(tt.want) == 0 {
				if strings.Contains(text, "Aliases:") {
					t.Errorf("natural: want no aliases line, got:\n%s", text)
				}
				return
			}
			if want := "- Aliases: " + strings.Join(tt.want, ", "); !slices.Contains(strings.Split(text, "\n"), want) {
				t.Errorf("natural: want line %q, got:\n%s", want, text)
			}
		})
	}
}

// An entity with a state but no registry entry (e.g. YAML without unique_id)
// is still analyzed, without a registry section.
func TestHandleAnalyzeEntity_UnregisteredWithState(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "light.yaml", State: "on"}}, nil
		},
	}
	analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "light.yaml")
	if analysis.State != "on" || analysis.Registry != nil {
		t.Errorf("State = %q, Registry = %+v, want on and nil", analysis.State, analysis.Registry)
	}
}
