package handlers

import (
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestMaxSubInterval_CreateAndUpdateConfig(t *testing.T) {
	t.Parallel()

	builders := map[string]func(args map[string]any) (map[string]any, error){
		"create derivative": func(args map[string]any) (map[string]any, error) { return buildHelperConfig("derivative", "x", args) },
		"create integral":   func(args map[string]any) (map[string]any, error) { return buildHelperConfig("integral", "x", args) },
		"update": func(args map[string]any) (map[string]any, error) {
			return buildConfigEntryUpdateConfig(configEntryUpdateContext{entityDomain: "sensor"}, args)
		},
	}
	tests := []struct {
		name    string
		value   any
		want    any
		present bool
	}{
		{"duration", "00:01:00", "00:01:00", true},
		{"none clears", "none", nil, true},
		{"none in any case", "None", nil, true},
		{"empty is not supplied", "", nil, false},
		{"null is not supplied", nil, nil, false},
	}
	for label, build := range builders {
		for _, tt := range tests {
			t.Run(label+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				config, err := build(map[string]any{"max_sub_interval": tt.value})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				got, present := config["max_sub_interval"]
				if present != tt.present || got != tt.want {
					t.Errorf("config value = %v (present %v), want %v (present %v)", got, present, tt.want, tt.present)
				}
			})
		}
	}
}

func TestGetDetails_ShowsMaxSubInterval(t *testing.T) {
	t.Parallel()
	mock := &UniversalMockClient{
		GetStateFn: stateFn("0", map[string]any{"friendly_name": "Flow"}),
		GetEntityRegistryFn: registryFn(homeassistant.EntityRegistryEntry{
			EntityID: "sensor.flow", Platform: "derivative", ConfigEntryID: "ce",
		}),
		GetConfigEntryOptionsFn: optionsFn(map[string]any{
			"max_sub_interval": map[string]any{"hours": 0.0, "minutes": 1.0, "seconds": 0.0},
		}),
	}
	out := runGetDetails(t, mock, "sensor.flow", "natural").Content[0].Text
	if want := "Max sub interval: 00:01:00"; !strings.Contains(out, want) {
		t.Errorf("output missing %q:\n%s", want, out)
	}
}
