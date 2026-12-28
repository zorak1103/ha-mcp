package handlers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestFindReferencesHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	h := NewFindReferencesHandlers()
	if h == nil {
		t.Fatal("NewFindReferencesHandlers() returned nil")
	}
}

func TestFindReferencesHandlers_Schema(t *testing.T) {
	t.Parallel()

	h := NewFindReferencesHandlers()
	tool := h.findReferencesTool()

	if tool.Name != "find_references" {
		t.Errorf("Tool name = %q, want %q", tool.Name, "find_references")
	}
	if _, ok := tool.InputSchema.Properties["search"]; !ok {
		t.Error("expected 'search' property in schema")
	}
	if len(tool.InputSchema.Required) != 1 || tool.InputSchema.Required[0] != "search" {
		t.Errorf("Required = %v, want [search]", tool.InputSchema.Required)
	}
	if !strings.Contains(tool.Description, "scanned_sources") || !strings.Contains(tool.Description, "failed_sources") {
		t.Errorf("Description should mention scanned_sources/failed_sources trust guarantee, got: %s", tool.Description)
	}
	if !strings.Contains(tool.Description, "required argument search") || !strings.Contains(tool.Description, "match_mode") {
		t.Errorf("Description should explain the required search argument and match_mode, got: %s", tool.Description)
	}
	searchDesc := tool.InputSchema.Properties["search"].Description
	if !strings.Contains(searchDesc, "entity_id") || !strings.Contains(searchDesc, "substring") {
		t.Errorf("search property description should mention entity_id and substring, got: %s", searchDesc)
	}
}

func TestHandleFindReferences(t *testing.T) {
	t.Parallel()

	h := NewFindReferencesHandlers()

	automationConfig := &homeassistant.AutomationConfig{
		Actions: []any{
			map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"entity_id": "device_tracker.example_phone"},
			},
		},
	}

	scriptEntity := homeassistant.Entity{
		EntityID: "script.example",
	}
	scriptConfig := &homeassistant.ScriptConfig{
		Sequence: []any{
			map[string]any{"action": "notify.mobile_app", "target": map[string]any{"entity_id": "device_tracker.example_phone"}},
		},
	}

	sceneEntity := homeassistant.Entity{
		EntityID:   "scene.example",
		Attributes: map[string]any{"entity_id": []any{"device_tracker.example_phone", "light.desk"}},
	}

	dashboardConfig := map[string]any{
		"views": []any{
			map[string]any{
				"cards": []any{
					map[string]any{"type": "entity", "entity": "device_tracker.example_phone"},
				},
			},
		},
	}

	tests := []handlerTestCase{
		{
			name:         "missing search",
			args:         map[string]any{},
			wantError:    true,
			wantContains: []string{"search is required: pass the entity_id"},
		},
		{
			name:         "non-string search",
			args:         map[string]any{"search": 42},
			wantError:    true,
			wantContains: []string{"search must be a string, got int"},
		},
		{
			name:         "empty search",
			args:         map[string]any{"search": ""},
			wantError:    true,
			wantContains: []string{"search is required: pass the entity_id"},
		},
		{
			name: "substring match across all types by default",
			args: map[string]any{
				"search": "device_tracker.example_phone",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.example"}}, nil
				}
				m.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{EntityID: "automation.example", Config: automationConfig}, nil
				}
				m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{scriptEntity}, nil
				}
				m.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
					t.Error("find_references must not call GetScript")
					return nil, nil
				}
				m.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) {
					return scriptConfig, nil
				}
				m.ListScenesFn = func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{sceneEntity}, nil
				}
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, nil
				}
				m.GetLovelaceConfigFn = func(context.Context, string) (map[string]any, error) {
					return dashboardConfig, nil
				}
				m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return nil, nil
				}
			},
			wantError: false,
			wantContains: []string{
				"Found 4 match(es)",
				"automation.example",
				"script.example",
				"scene.example",
			},
		},
		{
			name: "types filter restricts scan to dashboards only",
			args: map[string]any{
				"search": "device_tracker.example_phone",
				"types":  []any{"dashboard"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					t.Fatal("automations should not be scanned when types=[dashboard]")
					return nil, nil
				}
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, nil
				}
				m.GetLovelaceConfigFn = func(context.Context, string) (map[string]any, error) {
					return dashboardConfig, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Found 1 match(es)"},
		},
		{
			name: "exact match mode does not match template substrings",
			args: map[string]any{
				"search":     "device_tracker.example_phone",
				"match_mode": "exact",
				"types":      []any{"dashboard"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, nil
				}
				m.GetLovelaceConfigFn = func(context.Context, string) (map[string]any, error) {
					return map[string]any{
						"views": []any{
							map[string]any{
								"cards": []any{
									map[string]any{
										"type":       "tile",
										"icon_color": "{{ presence_icon_formatter('device_tracker.example_phone') }}",
									},
								},
							},
						},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"No references found"},
		},
		{
			name: "no matches",
			args: map[string]any{
				"search": "device_tracker.nonexistent",
				"types":  []any{"dashboard"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, nil
				}
				m.GetLovelaceConfigFn = func(context.Context, string) (map[string]any, error) {
					return dashboardConfig, nil
				}
			},
			wantError:    false,
			wantContains: []string{"No references found"},
		},
		{
			name: "invalid types value returns error",
			args: map[string]any{
				"search": "device_tracker.example_phone",
				"types":  []any{"automations"},
			},
			wantError:    true,
			wantContains: []string{"invalid types", "automations"},
		},
		{
			name: "json format",
			args: map[string]any{
				"search": "device_tracker.example_phone",
				"types":  []any{"dashboard"},
				"format": "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, nil
				}
				m.GetLovelaceConfigFn = func(context.Context, string) (map[string]any, error) {
					return dashboardConfig, nil
				}
			},
			wantError:    false,
			wantContains: []string{`"type":"dashboard"`, `"object_id"`},
		},
		{
			name: "default dashboard listed as lovelace is reported once",
			args: map[string]any{
				"search": "device_tracker.example_phone",
				"types":  []any{"dashboard"},
				"format": "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return []homeassistant.DashboardEntry{{URLPath: "lovelace"}}, nil
				}
				m.GetLovelaceConfigFn = func(context.Context, string) (map[string]any, error) {
					return dashboardConfig, nil
				}
			},
			wantError:       false,
			wantContains:    []string{`"object_id":"lovelace"`},
			wantNotContains: []string{`"object_id":""`},
		},
	}

	runHandlerTestCases(t, tests, h.handleFindReferences)
}

func TestHandleFindReferences_ConcurrentScannersPreserveRequestOrder(t *testing.T) {
	t.Parallel()

	h := NewFindReferencesHandlers()

	client := &UniversalMockClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			time.Sleep(20 * time.Millisecond) // slowest scanner - must not reorder output
			return []homeassistant.Automation{{EntityID: "automation.example"}}, nil
		},
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation.example",
				Config: &homeassistant.AutomationConfig{
					Actions: []any{map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": "device_tracker.example_phone"}}},
				},
			}, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.example"}}, nil
		},
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			t.Error("find_references must not call GetScript")
			return nil, nil
		},
		GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
			return &homeassistant.ScriptConfig{Sequence: []any{map[string]any{"action": "notify.mobile_app", "target": map[string]any{"entity_id": "device_tracker.example_phone"}}}}, nil
		},
	}

	result, err := h.handleFindReferences(context.Background(), client, map[string]any{
		"search": "device_tracker.example_phone",
		"types":  []any{"automation", "script"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	text := result.Content[0].Text
	autoIdx := strings.Index(text, "automation.example")
	scriptIdx := strings.Index(text, "script.example")
	if autoIdx == -1 || scriptIdx == -1 {
		t.Fatalf("expected both references in output, got:\n%s", text)
	}
	if autoIdx > scriptIdx {
		t.Errorf("expected automation section before script section (requested order) despite finishing last, got:\n%s", text)
	}
}

// TestFindReferences_HelperTemplateOptionsFailureIsReported verifies that a
// template helper whose options cannot be read is reported as a failed scan
// instead of silently looking like a complete one, while the hits from the
// helpers that could be read are still returned.
func TestFindReferences_HelperTemplateOptionsFailureIsReported(t *testing.T) {
	t.Parallel()

	h := NewFindReferencesHandlers()
	client := &UniversalMockClient{
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.ok", Platform: "template", ConfigEntryID: "ce-ok"},
				{EntityID: "sensor.bad", Platform: "template", ConfigEntryID: "ce-bad"},
			}, nil
		},
		GetConfigEntryOptionsFn: func(_ context.Context, entryID string) (map[string]any, error) {
			if entryID == "ce-bad" {
				return nil, errors.New("flow aborted")
			}
			return map[string]any{"state": "{{ states('sensor.src') }}"}, nil
		},
	}

	result, err := h.handleFindReferences(context.Background(), client, map[string]any{
		"search": "sensor.src",
		"types":  []any{"helper_template"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := result.Content[0].Text
	if !strings.Contains(text, "sensor.ok") {
		t.Errorf("expected the readable helper's hit in the output, got:\n%s", text)
	}
	if !strings.Contains(text, "could not be scanned") || !strings.Contains(text, "helper_template") {
		t.Errorf("expected a could-not-be-scanned warning naming helper_template, got:\n%s", text)
	}
	if !strings.Contains(text, "sensor.bad") {
		t.Errorf("expected the warning to name the unreadable helper, got:\n%s", text)
	}
}

func TestSearchMatchFunc(t *testing.T) {
	t.Parallel()

	substring := searchMatchFunc("substring", "foo")
	if !substring("xfoox") {
		t.Error("substring mode should match a substring")
	}

	exact := searchMatchFunc("exact", "foo")
	if exact("xfoox") {
		t.Error("exact mode should not match a substring")
	}
	if !exact("foo") {
		t.Error("exact mode should match an identical value")
	}

	defaultMode := searchMatchFunc("", "foo")
	if !defaultMode("xfoox") {
		t.Error("empty match_mode should default to substring")
	}
}

func TestFindReferencesRequestedTypes(t *testing.T) {
	t.Parallel()

	allTypes := findReferencesRequestedTypes(map[string]any{})
	if len(allTypes) != len(findReferencesTypes) {
		t.Errorf("expected all %d types by default, got %d", len(findReferencesTypes), len(allTypes))
	}

	filtered := findReferencesRequestedTypes(map[string]any{"types": []any{"dashboard", "script"}})
	if len(filtered) != 2 || !filtered["dashboard"] || !filtered["script"] {
		t.Errorf("expected {dashboard, script}, got %v", filtered)
	}
}

func TestFormatFindReferencesNatural_Empty(t *testing.T) {
	t.Parallel()

	got := formatFindReferencesNatural("sensor.x", nil, nil)
	if !strings.Contains(got, "No references found") {
		t.Errorf("expected no-references message, got %q", got)
	}
}

func TestHandleFindReferences_PartialScanFailureReportedInBothFormats(t *testing.T) {
	t.Parallel()

	h := NewFindReferencesHandlers()

	tests := []handlerTestCase{
		{
			name: "natural format shows failed source warning",
			args: map[string]any{
				"search": "device_tracker.example_phone",
				"types":  []any{"script", "dashboard"},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
					return nil, nil
				}
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, errors.New("connection failed")
				}
			},
			wantError: false,
			wantContains: []string{
				"No references found",
				"1 source(s) could not be scanned: dashboard (connection failed)",
			},
		},
		{
			name: "json format includes scanned_sources and failed_sources",
			args: map[string]any{
				"search": "device_tracker.example_phone",
				"types":  []any{"script", "dashboard"},
				"format": "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
					return nil, nil
				}
				m.ListDashboardsFn = func(context.Context) ([]homeassistant.DashboardEntry, error) {
					return nil, errors.New("connection failed")
				}
			},
			wantError: false,
			wantContains: []string{
				`"scanned_sources"`,
				`"script"`,
				`"failed_sources"`,
				`"dashboard"`,
			},
		},
	}

	runHandlerTestCases(t, tests, h.handleFindReferences)
}

func TestHandleFindReferences_ScriptScanUsesGetScriptConfig(t *testing.T) {
	t.Parallel()

	const search = "light.kitchen"
	var configCalls atomic.Int32
	client := &UniversalMockClient{
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.first"}, {EntityID: "script.second"}}, nil
		},
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			t.Error("find_references must not call GetScript")
			return nil, nil
		},
		GetScriptConfigFn: func(_ context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
			configCalls.Add(1)
			if entityID == "script.first" {
				return &homeassistant.ScriptConfig{Sequence: []any{
					map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": search}},
				}}, nil
			}
			return &homeassistant.ScriptConfig{Sequence: []any{map[string]any{"action": "light.turn_off"}}}, nil
		},
	}

	payload := decodeFindReferencesJSON(context.Background(), t, NewFindReferencesHandlers(), client, map[string]any{
		"search": search,
		"types":  []any{"script"},
	})

	if len(payload.Hits) != 1 {
		t.Fatalf("hits = %+v, want exactly one", payload.Hits)
	}
	if hit := payload.Hits[0]; hit.ObjectID != "script.first" || hit.Path != "/sequence/0/target/entity_id" {
		t.Errorf("hit = %+v, want script.first at /sequence/0/target/entity_id", hit)
	}
	if got := configCalls.Load(); got != 2 {
		t.Errorf("GetScriptConfig calls = %d, want 2", got)
	}
}

func TestHandleFindReferences_ParallelCallsShareLoads(t *testing.T) {
	t.Parallel()

	const search = "light.kitchen"
	var lists, gets atomic.Int32
	release := make(chan struct{})
	client := &UniversalMockClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			lists.Add(1)
			<-release
			return []homeassistant.Automation{{EntityID: "automation.a"}, {EntityID: "automation.b"}}, nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			gets.Add(1)
			return &homeassistant.Automation{
				EntityID: "automation." + id,
				Config: &homeassistant.AutomationConfig{Actions: []any{
					map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": search}},
				}},
			}, nil
		},
	}
	loader := newConfigLoader(configFetchLimit, time.Minute)
	joined := joinSignal(t, loader)
	h := NewFindReferencesHandlersWithLoader(loader)

	texts := make([]string, 2)
	var wg sync.WaitGroup
	for i := range texts {
		wg.Go(func() {
			result, err := h.handleFindReferences(context.Background(), client, map[string]any{
				"search": search,
				"types":  []any{"automation"},
				"format": "json",
			})
			if err != nil || result.IsError {
				t.Errorf("call %d failed: %v %+v", i, err, result)
				return
			}
			texts[i] = result.Content[0].Text
		})
	}
	waitJoins(t, joined, 2)
	close(release)
	wg.Wait()
	expectNoMoreJoins(t, joined)

	if got := lists.Load(); got != 1 {
		t.Errorf("ListAutomations calls = %d, want 1", got)
	}
	if got := gets.Load(); got != 2 {
		t.Errorf("GetAutomation calls = %d, want 2 (once per automation)", got)
	}
	if texts[0] == "" || texts[0] != texts[1] {
		t.Errorf("payloads differ or are empty:\n%s\n---\n%s", texts[0], texts[1])
	}
}

func TestFindReferences_RejectsNonStringSearch(t *testing.T) {
	t.Parallel()

	runFilterTypeCases(t, NewFindReferencesHandlers().handleFindReferences, []filterTypeCase{
		{
			name:      "numeric search",
			args:      map[string]any{"search": float64(1)},
			want:      "search must be a string, got float64",
			setupMock: mustNotCallHA,
		},
		{
			name: "empty search keeps the required error",
			args: map[string]any{"search": ""},
			want: "search is required: pass the entity_id",
		},
	})
}

// TestFindReferences_ConfigSectionsOutsideTheSteps pins that find_references also searches
// the variables, trigger variables, fields and blueprint inputs of automations and scripts,
// after their steps, but not their alias, description or blueprint path.
func TestFindReferences_ConfigSectionsOutsideTheSteps(t *testing.T) {
	t.Parallel()

	automation := func(raw string) *UniversalMockClient {
		cfg := decodedConfig[homeassistant.AutomationConfig](t, raw)
		return &UniversalMockClient{
			ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
				return []homeassistant.Automation{{EntityID: "automation.example"}}, nil
			},
			GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
				return &homeassistant.Automation{EntityID: "automation.example", Config: cfg}, nil
			},
		}
	}
	script := func(raw string) *UniversalMockClient {
		cfg := decodedConfig[homeassistant.ScriptConfig](t, raw)
		return &UniversalMockClient{
			ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{{EntityID: "script.example"}}, nil
			},
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) { return cfg, nil },
		}
	}

	tests := []struct {
		name       string
		client     *UniversalMockClient
		sourceType string
		want       []string
	}{
		{
			name: "automation",
			client: automation(`{"triggers":[{"trigger":"state","entity_id":"sensor.temp"}],"variables":{"t":"{{ states('sensor.temp') }}"},` +
				`"trigger_variables":{"id":"sensor.temp"},"use_blueprint":{"path":"a/b.yaml","input":{"motion_entity":"sensor.temp"}}}`),
			sourceType: "automation",
			want:       []string{"/triggers/0/entity_id", "/variables/t", "/trigger_variables/id", "/use_blueprint/input/motion_entity"},
		},
		{
			name: "script",
			client: script(`{"sequence":[{"action":"scene.apply","data":{"entities":{"sensor.temp":"on"}}}],"variables":{"t":"sensor.temp"},` +
				`"fields":{"s":{"default":"sensor.temp"}},"use_blueprint":{"path":"a/b.yaml","input":{"source":"sensor.temp"}}}`),
			sourceType: "script",
			want:       []string{"/sequence/0/data/entities/sensor.temp", "/variables/t", "/fields/s/default", "/use_blueprint/input/source"},
		},
		{
			name:       "alias, description and blueprint path",
			client:     automation(`{"alias":"sensor.temp","description":"sensor.temp","use_blueprint":{"path":"sensor.temp"}}`),
			sourceType: "automation",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			payload := decodeFindReferencesJSON(context.Background(), t, NewFindReferencesHandlers(), tt.client, map[string]any{
				"search": "sensor.temp",
				"types":  []any{tt.sourceType},
			})
			var paths []string
			for _, hit := range payload.Hits {
				paths = append(paths, hit.Path)
			}
			if !slices.Equal(paths, tt.want) {
				t.Errorf("paths = %v, want %v", paths, tt.want)
			}
		})
	}
}

// TestFindReferences_CommaSeparatedEntityID pins that find_references matches an entity
// inside a comma-separated entity_id string, in exact and substring mode (issue #387).
func TestFindReferences_CommaSeparatedEntityID(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"exact", "substring"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{
				ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.example"}}, nil
				},
				GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{EntityID: "automation.example", Config: &homeassistant.AutomationConfig{
						Actions: []any{map[string]any{
							"action": "light.turn_on",
							"target": map[string]any{"entity_id": "light.a, light.b"},
						}},
					}}, nil
				},
			}
			args := map[string]any{"search": "light.b", "match_mode": mode, "types": []any{"automation"}}
			result, err := NewFindReferencesHandlers().handleFindReferences(context.Background(), client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := resultText(t, result)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}
			if !strings.Contains(text, "/actions/0/target/entity_id") {
				t.Errorf("result does not contain the reference path:\n%s", text)
			}
		})
	}
}
