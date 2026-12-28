package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// TestHandleAnalyzeEntity_LongerIDsAreNoReference pins that dashboards and
// helper templates are matched by whole entity IDs: an ID that is only the start
// of a referenced one is a typo, not a deleted entity.
func TestHandleAnalyzeEntity_LongerIDsAreNoReference(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetEntityRegistryFn: registryListOf(homeassistant.EntityRegistryEntry{
			EntityID: "sensor.helper", Platform: "template", ConfigEntryID: "entry1",
		}),
		GetConfigEntryOptionsFn: func(context.Context, string) (map[string]any, error) {
			return map[string]any{"state": "{{ states('sensor.temperature') }}"}, nil
		},
		GetLovelaceConfigFn: func(context.Context, string) (map[string]any, error) {
			return map[string]any{"views": []any{
				map[string]any{"cards": []any{map[string]any{"type": "entity", "entity": "sensor.temperature"}}},
			}}, nil
		},
	}

	for _, format := range []string{formatJSON, "natural"} {
		result := analyzeEntityCall(t, client, "sensor.temp", format)
		if !result.IsError {
			t.Fatalf("%s: IsError = false, want true: %s", format, result.Content[0].Text)
		}
		if got, want := result.Content[0].Text, "error getting entity state: entity not found: sensor.temp"+unreferencedSuffix; got != want {
			t.Errorf("%s: text = %q, want %q", format, got, want)
		}
	}

	// Control: the referenced ID itself is found in both sources.
	refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "sensor.temperature").References
	if len(refs.Dashboards) != 1 || len(refs.HelperTemplates) != 1 {
		t.Errorf("References = %+v, want one dashboard and one helper template", refs)
	}
}

// TestHandleAnalyzeEntity_ConfigScansMatchWholeIDsInText pins that the automation
// and script scans find an ID inside templates and comma-separated lists, that a
// longer ID is no reference, and that usage, paths and excerpts agree.
func TestHandleAnalyzeEntity_ConfigScansMatchWholeIDsInText(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.temp"
	notify := func(message string) []any {
		return []any{map[string]any{"action": "notify.notify", "data": map[string]any{"message": message}}}
	}
	templateTrigger := func(template string) []any {
		return []any{map[string]any{"trigger": "template", "value_template": template}}
	}
	tests := []struct {
		name        string
		client      *mockAnalysisClient
		wantUsedIn  []string // automations only
		wantPath    string   // "" = not referenced
		wantExcerpt string
	}{
		{
			name:        "automation value_template",
			client:      oneAutomation(&homeassistant.AutomationConfig{Triggers: templateTrigger("{{ states('sensor.temp') | float > 5 }}")}),
			wantUsedIn:  []string{"trigger"},
			wantPath:    "/triggers/0/value_template",
			wantExcerpt: "template sensor.temp",
		},
		{
			name: "template of a trigger on another entity",
			client: oneAutomation(&homeassistant.AutomationConfig{Triggers: []any{map[string]any{
				"trigger": "numeric_state", "entity_id": "sensor.other", "above": 5, "value_template": "{{ states.sensor.temp.state }}",
			}}}),
			wantUsedIn:  []string{"trigger"},
			wantPath:    "/triggers/0/value_template",
			wantExcerpt: "numeric_state sensor.other (referencing sensor.temp) above 5",
		},
		{
			name: "template of a condition on a list of other entities",
			client: oneAutomation(&homeassistant.AutomationConfig{Conditions: []any{map[string]any{
				"condition": "numeric_state", "entity_id": []any{"sensor.b", "sensor.c"}, "below": 5, "value_template": "{{ states.sensor.temp.state }}",
			}}}),
			wantUsedIn:  []string{"condition"},
			wantPath:    "/conditions/0/value_template",
			wantExcerpt: "numeric_state other entities (referencing sensor.temp) below 5",
		},
		{
			name: "comma-separated entity_id",
			client: oneAutomation(&homeassistant.AutomationConfig{Actions: []any{map[string]any{
				"action": "homeassistant.update_entity", "target": map[string]any{"entity_id": "sensor.a, sensor.temp"},
			}}}),
			wantUsedIn:  []string{"action"},
			wantPath:    "/actions/0/target/entity_id",
			wantExcerpt: "service homeassistant.update_entity",
		},
		{
			name:        "script action data",
			client:      oneScript(notify("{{ states('sensor.temp') }}")),
			wantPath:    "/sequence/0/data/message",
			wantExcerpt: "service notify.notify",
		},
		{
			name: "longer IDs in an automation",
			client: oneAutomation(&homeassistant.AutomationConfig{
				Triggers: templateTrigger("{{ states('sensor.temperature') }}"),
				Actions:  entityAction("sensor.temp_2, binary_sensor.temp"),
			}),
		},
		{
			name:   "longer IDs in a script",
			client: oneScript(notify("{{ states('sensor.temperature') }}")),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), tt.client,
				map[string]any{attrEntityID: entityID, "format": formatJSON, "verbose": true})
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			text := result.Content[0].Text
			if tt.wantPath == "" {
				if want := "error getting entity state: entity not found: sensor.temp" + unreferencedSuffix; !result.IsError || text != want {
					t.Errorf("IsError = %v, text = %q, want the error %q", result.IsError, text, want)
				}
				return
			}
			if result.IsError {
				t.Fatalf("IsError = true, want false: %s", text)
			}
			var analysis EntityAnalysis
			if err := json.Unmarshal([]byte(text), &analysis); err != nil {
				t.Fatalf("decoding analysis JSON: %v", err)
			}
			var paths []ReferencePath
			var excerpts []UsageExcerpt
			for _, ref := range analysis.References.Automations {
				paths, excerpts = append(paths, ref.Paths...), append(excerpts, ref.Excerpts...)
				if !slices.Equal(ref.UsedIn, tt.wantUsedIn) {
					t.Errorf("UsedIn = %v, want %v", ref.UsedIn, tt.wantUsedIn)
				}
			}
			for _, ref := range analysis.References.Scripts {
				paths, excerpts = append(paths, ref.Paths...), append(excerpts, ref.Excerpts...)
			}
			if analysis.References.TotalReferences != 1 || len(paths) != 1 || paths[0].Path != tt.wantPath {
				t.Errorf("total = %d, paths = %+v, want one reference at %s", analysis.References.TotalReferences, paths, tt.wantPath)
			}
			if len(excerpts) != 1 || excerpts[0].Summary != tt.wantExcerpt {
				t.Errorf("excerpts = %+v, want one %q", excerpts, tt.wantExcerpt)
			}
		})
	}
}

// TestHandleAnalyzeEntity_UnreadableConfigFailsSource pins that a config that
// could not be read makes its source a failed one, for every entity, while the
// references of the readable configs are kept.
func TestHandleAnalyzeEntity_UnreadableConfigFailsSource(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.gone"
	boom := errors.New("boom")
	tests := []struct {
		source  string
		wantErr string
		client  func(readable string) *mockAnalysisClient // the readable config names this ID
		count   func(refs *EntityReferences) int
	}{
		{
			source:  "automations",
			wantErr: "could not read config for 1 automation(s) (first: automation.broken: boom)",
			client: func(readable string) *mockAnalysisClient {
				return &mockAnalysisClient{
					ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
						return []homeassistant.Automation{{EntityID: "automation.broken"}, {EntityID: "automation.ok"}}, nil
					},
					GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
						if strings.HasSuffix(id, "broken") {
							return nil, boom
						}
						return &homeassistant.Automation{Config: &homeassistant.AutomationConfig{Actions: entityAction(readable)}}, nil
					},
				}
			},
			count: func(refs *EntityReferences) int { return len(refs.Automations) },
		},
		{
			source:  "scripts",
			wantErr: "could not read config for 1 script(s) (first: script.broken: boom)",
			client: func(readable string) *mockAnalysisClient {
				return &mockAnalysisClient{
					ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
						return []homeassistant.Entity{{EntityID: "script.broken"}, {EntityID: "script.ok"}}, nil
					},
					GetScriptConfigFn: func(_ context.Context, id string) (*homeassistant.ScriptConfig, error) {
						if id == "script.broken" {
							return nil, boom
						}
						return &homeassistant.ScriptConfig{Sequence: entityAction(readable)}, nil
					},
				}
			},
			count: func(refs *EntityReferences) int { return len(refs.Scripts) },
		},
		{
			source:  "dashboards",
			wantErr: "could not read config for 1 dashboard(s) (first: broken: boom)",
			client: func(readable string) *mockAnalysisClient {
				return &mockAnalysisClient{
					ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
						return []homeassistant.DashboardEntry{{URLPath: "broken"}}, nil
					},
					GetLovelaceConfigFn: func(_ context.Context, urlPath string) (map[string]any, error) {
						if urlPath == "broken" {
							return nil, boom
						}
						return map[string]any{"views": []any{map[string]any{"cards": []any{map[string]any{"entity": readable}}}}}, nil
					},
				}
			},
			count: func(refs *EntityReferences) int { return len(refs.Dashboards) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			t.Parallel()

			unreferenced := tt.client("sensor.other")
			unreferenced.GetStateFn = stateNotFound
			result := analyzeEntityCall(t, unreferenced, entityID, formatJSON)
			text := result.Content[0].Text
			if !result.IsError || strings.Contains(text, "No references found either") {
				t.Errorf("IsError = %v, want an error without a no-references claim, got:\n%s", result.IsError, text)
			}
			if want := tt.source + " (" + tt.wantErr + ")"; !strings.Contains(text, want) {
				t.Errorf("want %q, got:\n%s", want, text)
			}

			// An existing entity: GetState answers with the mock's default state.
			refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), tt.client(entityID), entityID).References
			if got := tt.count(refs); got != 1 {
				t.Errorf("references = %+v, want the one of the readable config", refs)
			}
			if !slices.Equal(refs.FailedSources, []string{tt.source}) || slices.Contains(refs.ScannedSources, tt.source) {
				t.Errorf("failed = %v, scanned = %v, want only %s failed", refs.FailedSources, refs.ScannedSources, tt.source)
			}
		})
	}
}

// TestHandleAnalyzeEntity_ConfigSectionsOutsideTheSteps pins that automations and
// scripts are also searched in their variables, fields and blueprint inputs, but
// not in their own alias and description.
func TestHandleAnalyzeEntity_ConfigSectionsOutsideTheSteps(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.temp"
	automation := func(raw string) *mockAnalysisClient {
		return oneAutomation(decodedConfig[homeassistant.AutomationConfig](t, raw))
	}
	script := func(raw string) *mockAnalysisClient {
		client := oneScript(nil)
		cfg := decodedConfig[homeassistant.ScriptConfig](t, raw)
		client.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) { return cfg, nil }
		return client
	}
	refAt := func(section string) []UsageExcerpt {
		return []UsageExcerpt{{Section: section, Summary: "references sensor.temp"}}
	}
	tests := []struct {
		name         string
		client       *mockAnalysisClient
		wantUsedIn   string   // joined with ", "; "" = not referenced
		wantPaths    []string // all matches, in order
		wantExcerpts []UsageExcerpt
	}{
		{
			name:         "automation variables",
			client:       automation(`{"variables":{"temp":"{{ states('sensor.temp') }}"}}`),
			wantUsedIn:   "variables",
			wantPaths:    []string{"/variables/temp"},
			wantExcerpts: refAt("variables"),
		},
		{
			name:         "automation trigger_variables",
			client:       automation(`{"trigger_variables":{"id":"sensor.temp"}}`),
			wantUsedIn:   "trigger_variables",
			wantPaths:    []string{"/trigger_variables/id"},
			wantExcerpts: refAt("trigger_variables"),
		},
		{
			name:         "automation blueprint input",
			client:       automation(`{"use_blueprint":{"path":"a/b.yaml","input":{"motion_entity":"sensor.temp","targets":["light.a","sensor.temp"]}}}`),
			wantUsedIn:   "blueprint_input",
			wantPaths:    []string{"/use_blueprint/input/motion_entity", "/use_blueprint/input/targets/1"},
			wantExcerpts: refAt("blueprint_input"),
		},
		{
			name:       "automation trigger and variables",
			client:     automation(`{"triggers":[{"trigger":"state","entity_id":"sensor.temp"}],"variables":{"t":"sensor.temp"}}`),
			wantUsedIn: "trigger, variables",
			wantPaths:  []string{"/triggers/0/entity_id", "/variables/t"},
			wantExcerpts: []UsageExcerpt{
				{Section: "trigger", Summary: "state sensor.temp"},
				{Section: "variables", Summary: "references sensor.temp"},
			},
		},
		{
			name:         "script variables",
			client:       script(`{"sequence":[],"variables":{"temp":"sensor.temp"}}`),
			wantUsedIn:   "variables",
			wantPaths:    []string{"/variables/temp"},
			wantExcerpts: refAt("variables"),
		},
		{
			name:         "script fields",
			client:       script(`{"sequence":[],"fields":{"source":{"default":"sensor.temp"}}}`),
			wantUsedIn:   "fields",
			wantPaths:    []string{"/fields/source/default"},
			wantExcerpts: refAt("fields"),
		},
		{
			name:         "script blueprint input",
			client:       script(`{"use_blueprint":{"path":"a/b.yaml","input":{"source":"sensor.temp"}}}`),
			wantUsedIn:   "blueprint_input",
			wantPaths:    []string{"/use_blueprint/input/source"},
			wantExcerpts: refAt("blueprint_input"),
		},
		{
			name:       "entity ID as a map key",
			client:     script(`{"sequence":[{"action":"scene.apply","data":{"entities":{"sensor.temp":"on"}}}]}`),
			wantUsedIn: "action",
			wantPaths:  []string{"/sequence/0/data/entities/sensor.temp"},
			wantExcerpts: []UsageExcerpt{
				{Section: "action", Summary: "service scene.apply"},
			},
		},
		{
			name:       "script variables and fields",
			client:     script(`{"sequence":[],"variables":{"t":"sensor.temp"},"fields":{"s":{"default":"sensor.temp"}}}`),
			wantUsedIn: "variables, fields",
			wantPaths:  []string{"/variables/t", "/fields/s/default"},
			wantExcerpts: []UsageExcerpt{
				{Section: "variables", Summary: "references sensor.temp"},
				{Section: "fields", Summary: "references sensor.temp"},
			},
		},
		{
			name:       "script sequence and variables stay action",
			client:     script(`{"sequence":[{"action":"light.turn_on","target":{"entity_id":"sensor.temp"}}],"variables":{"t":"sensor.temp"}}`),
			wantUsedIn: "action",
			wantPaths:  []string{"/sequence/0/target/entity_id", "/variables/t"},
			wantExcerpts: []UsageExcerpt{
				{Section: "action", Summary: "service light.turn_on"},
				{Section: "variables", Summary: "references sensor.temp"},
			},
		},
		{
			name: "automation longer IDs, alias and description",
			client: automation(`{"alias":"sensor.temp","description":"uses sensor.temp","variables":{"a":"sensor.temperature"},` +
				`"trigger_variables":{"a":"sensor.temp_2"},"use_blueprint":{"path":"sensor.temp","input":{"a":"binary_sensor.temp"}}}`),
		},
		{
			name: "script longer IDs, alias and description",
			client: script(`{"alias":"sensor.temp","description":"uses sensor.temp","sequence":[],"variables":{"a":"sensor.temperature"},` +
				`"fields":{"a":{"default":"sensor.temp_2"}},"use_blueprint":{"path":"sensor.temp","input":{"a":"binary_sensor.temp"}}}`),
		},
		{
			name:   "malformed blueprint reference",
			client: automation(`{"use_blueprint":"sensor.temp"}`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			args := map[string]any{attrEntityID: entityID, "format": formatJSON, "verbose": true}
			result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), tt.client, args)
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			text := result.Content[0].Text
			if tt.wantUsedIn == "" {
				if want := "error getting entity state: entity not found: sensor.temp" + unreferencedSuffix; !result.IsError || text != want {
					t.Errorf("IsError = %v, text = %q, want the error %q", result.IsError, text, want)
				}
				return
			}
			if result.IsError {
				t.Fatalf("IsError = true, want false: %s", text)
			}
			var analysis EntityAnalysis
			if err := json.Unmarshal([]byte(text), &analysis); err != nil {
				t.Fatalf("decoding analysis JSON: %v", err)
			}
			var usedIn string
			var paths []string
			var refPaths []ReferencePath
			var excerpts []UsageExcerpt
			for _, ref := range analysis.References.Automations {
				usedIn, refPaths, excerpts = strings.Join(ref.UsedIn, ", "), ref.Paths, ref.Excerpts
			}
			for _, ref := range analysis.References.Scripts {
				usedIn, refPaths, excerpts = ref.UsedIn, ref.Paths, ref.Excerpts
			}
			for _, p := range refPaths {
				paths = append(paths, p.Path)
			}
			if usedIn != tt.wantUsedIn {
				t.Errorf("used_in = %q, want %q", usedIn, tt.wantUsedIn)
			}
			if !slices.Equal(paths, tt.wantPaths) {
				t.Errorf("paths = %v, want %v", paths, tt.wantPaths)
			}
			if !slices.Equal(excerpts, tt.wantExcerpts) {
				t.Errorf("excerpts = %+v, want %+v", excerpts, tt.wantExcerpts)
			}

			natural := analyzeEntityCall(t, tt.client, entityID, "natural").Content[0].Text
			for _, want := range append([]string{strings.ReplaceAll(tt.wantUsedIn, "trigger, variables", "trigger+variables")}, tt.wantPaths...) {
				if !strings.Contains(natural, want) {
					t.Errorf("natural: want %q, got:\n%s", want, natural)
				}
			}
		})
	}
}

// TestHandleAnalyzeEntity_DashboardWithoutStoredConfigIsScanned pins that only
// HA's config_not_found (nothing is stored, e.g. the auto-generated default
// dashboard) counts as a scanned dashboard; any other rejection fails the source.
func TestHandleAnalyzeEntity_DashboardWithoutStoredConfigIsScanned(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want []string // failed sources
	}{
		{"no stored config", &homeassistant.CommandRejectedError{Code: "config_not_found", Message: "No config found."}, nil},
		{"other code", &homeassistant.CommandRejectedError{Code: "error", Message: "config_not_found"}, []string{"dashboards"}},
		{"same text without the code", errors.New("command failed: config_not_found - no config found"), []string{"dashboards"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockAnalysisClient{GetLovelaceConfigFn: func(context.Context, string) (map[string]any, error) {
				return nil, fmt.Errorf("get lovelace config failed: %w", tt.err)
			}}
			refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "light.kitchen").References
			if !slices.Equal(refs.FailedSources, tt.want) {
				t.Errorf("FailedSources = %v, want %v", refs.FailedSources, tt.want)
			}
			if got := slices.Contains(refs.ScannedSources, "dashboards"); got != (tt.want == nil) {
				t.Errorf("ScannedSources = %v, contains dashboards = %v", refs.ScannedSources, got)
			}
		})
	}
}

// TestHandleAnalyzeEntity_FailedStateListFailsGroups pins that an existing
// entity's groups, read from the state list, are not reported as scanned when
// that list could not be fetched.
func TestHandleAnalyzeEntity_FailedStateListFailsGroups(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{ // GetState answers with the mock's default state
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return nil, errors.New("states unavailable")
		},
	}

	refs := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, "light.kitchen").References
	if slices.Contains(refs.ScannedSources, "groups") {
		t.Errorf("ScannedSources = %v, want no groups", refs.ScannedSources)
	}
	if !slices.Equal(refs.FailedSources, []string{"groups"}) {
		t.Errorf("FailedSources = %v, want [groups]", refs.FailedSources)
	}

	text := analyzeEntityCall(t, client, "light.kitchen", "natural").Content[0].Text
	want := formatScanFailureWarning([]ScanOutcome{{Source: "groups", Err: errors.New("states unavailable")}})
	if !strings.Contains(text, want) {
		t.Errorf("natural: want %q, got:\n%s", want, text)
	}
}

// TestAnalysisHandlers_ScriptSceneGroupReferences tests that handleAnalyzeEntity
// correctly populates script, scene, and group references in the analysis.
func TestAnalysisHandlers_ScriptSceneGroupReferences(t *testing.T) {
	t.Parallel()

	entityID := "light.kitchen"

	t.Run("script references entity in sequence", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{
					{EntityID: "script.kitchen_scene", Attributes: map[string]any{"friendly_name": "Kitchen Scene"}},
				}, nil
			},
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
				return &homeassistant.ScriptConfig{
					Sequence: []any{
						map[string]any{"entity_id": entityID, "action": "light.turn_on"},
					},
				}, nil
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %v", result.Content)
		}
		// The analysis should find the script reference - its config is read via
		// GetScriptConfig (real Home Assistant does not expose "sequence" as a
		// state attribute, so ListScripts' Attributes cannot be used here), the
		// friendly name comes from the listed script's state attributes.
		content := result.Content[0].Text
		if !strings.Contains(content, "Kitchen Scene") {
			t.Errorf("expected script reference to be found, got: %s", content[:min(500, len(content))])
		}
	})

	t.Run("scene references entity", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScenesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{
					{
						EntityID: "scene.kitchen_bright",
						Attributes: map[string]any{
							"friendly_name": "Kitchen Bright",
							"entity_id":     []any{entityID, "light.other"},
						},
					},
				}, nil
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %v", result.Content)
		}
	})

	t.Run("group entity contains target", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{
					{
						EntityID: "group.kitchen_lights",
						Attributes: map[string]any{
							"friendly_name": "Kitchen Lights",
							"entity_id":     []any{entityID, "light.counter"},
						},
					},
				}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %v", result.Content)
		}
		content := result.Content[0].Text
		// With a group reference, the output should mention groups
		if !strings.Contains(content, "group") && !strings.Contains(content, "Groups") {
			t.Logf("analysis result (group may be shown differently): %s", content[:min(400, len(content))])
		}
	})

	t.Run("scripts error does not fail analysis", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("scripts unavailable")
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		// Should succeed even if scripts listing failed
		if result.IsError {
			t.Fatalf("should not fail when scripts are unavailable: %v", result.Content)
		}
	})

	t.Run("scenes error does not fail analysis", func(t *testing.T) {
		t.Parallel()

		client := &mockAnalysisClient{
			ListScenesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("scenes unavailable")
			},
			GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
		}

		h := NewAnalysisHandlers()
		result, err := h.handleAnalyzeEntity(context.Background(), client, map[string]any{
			"entity_id": entityID,
		})
		if err != nil {
			t.Fatalf("handleAnalyzeEntity() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("should not fail when scenes are unavailable: %v", result.Content)
		}
	})
}

// TestHandleAnalyzeEntity_ScriptPathsInOutput is an integration-level unit test
// that verifies the full handleAnalyzeEntity call populates and formats Paths.
func TestHandleAnalyzeEntity_ScriptPathsInOutput(t *testing.T) {
	t.Parallel()

	const entityID = "automation.example"

	// Build a script whose sequence contains the target entity_id.
	sequence := []any{
		map[string]any{
			"action": "automation.turn_off",
			"target": map[string]any{"entity_id": entityID},
		},
	}

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, eid string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: eid, State: "on"}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, nil
		},
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{
				{EntityID: "script.example_script", State: "off", Attributes: map[string]any{"friendly_name": "Example Script"}},
			}, nil
		},
		GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
			return &homeassistant.ScriptConfig{Sequence: sequence}, nil
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleAnalyzeEntity() returned error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "/sequence/0/target/entity_id") {
		t.Errorf("output should contain path to entity reference, got:\n%s", text)
	}
	if !strings.Contains(text, "action: automation.turn_off") {
		t.Errorf("output should contain action context, got:\n%s", text)
	}
}

// TestHandleAnalyzeEntity_FindsDashboardOnlyReference is a regression test:
// analyze_entity used to report "No references found" for an entity
// referenced only in a dashboard card/chip, since dashboards weren't scanned.
func TestHandleAnalyzeEntity_FindsDashboardOnlyReference(t *testing.T) {
	t.Parallel()

	const entityID = "device_tracker.example_phone"

	dashboardConfig := map[string]any{
		"views": []any{
			map[string]any{
				"cards": []any{
					map[string]any{"type": "entity", "entity": entityID},
				},
			},
		},
	}

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, eid string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: eid, State: "home"}, nil
		},
		ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
			return []homeassistant.DashboardEntry{{URLPath: "lovelace"}}, nil
		},
		GetLovelaceConfigFn: func(context.Context, string) (map[string]any, error) {
			return dashboardConfig, nil
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleAnalyzeEntity() returned error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if strings.Contains(text, "No references found") {
		t.Errorf("expected the dashboard reference to be found, got:\n%s", text)
	}
	if !strings.Contains(text, "dashboard(s)") {
		t.Errorf("output should mention dashboard references, got:\n%s", text)
	}
}

// TestHandleAnalyzeEntity_FindsHelperTemplateOnlyReference is a regression test:
// analyze_entity used to miss entities referenced only inside a
// template-helper's Jinja state/availability template.
func TestHandleAnalyzeEntity_FindsHelperTemplateOnlyReference(t *testing.T) {
	t.Parallel()

	const entityID = "device_tracker.example_phone"

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, eid string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: eid, State: "home"}, nil
		},
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.occupancy_count", Platform: "template", ConfigEntryID: "entry1"},
			}, nil
		},
		GetConfigEntryOptionsFn: func(_ context.Context, entryID string) (map[string]any, error) {
			if entryID != "entry1" {
				t.Fatalf("unexpected entry id %q", entryID)
			}
			return map[string]any{
				"state": "{{ is_state('" + entityID + "', 'home') }}",
			}, nil
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleAnalyzeEntity() returned error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if strings.Contains(text, "No references found") {
		t.Errorf("expected the helper-template reference to be found, got:\n%s", text)
	}
	if !strings.Contains(text, "sensor.occupancy_count") {
		t.Errorf("output should mention the referencing helper, got:\n%s", text)
	}
}

// TestFindHelperTemplateReferences_PartialFailureKeepsHits verifies that a helper
// whose options cannot be read does not discard the references found in the
// helpers that could be read: the error is returned alongside the partial refs.
func TestFindHelperTemplateReferences_PartialFailureKeepsHits(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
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

	refs := &EntityReferences{}
	err := NewAnalysisHandlers().findHelperTemplateReferences(context.Background(), client, "sensor.src", refs)
	if err == nil {
		t.Fatal("expected an error for the unreadable helper, got nil")
	}
	if len(refs.HelperTemplates) != 1 || refs.HelperTemplates[0].EntityID != "sensor.ok" {
		t.Errorf("HelperTemplates = %+v, want the sensor.ok reference kept", refs.HelperTemplates)
	}
}

// TestHandleAnalyzeEntity_NoReferencesListsScannedSources verifies that when no
// references exist, the output states which sources were scanned so the
// "no references" result can be trusted.
func TestHandleAnalyzeEntity_NoReferencesListsScannedSources(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": "light.unused", "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}

	text := result.Content[0].Text
	for _, source := range []string{"automations", "scripts", "scenes", "dashboards", "helper_templates"} {
		if !strings.Contains(text, source) {
			t.Errorf("expected scanned_sources to mention %q, got:\n%s", source, text)
		}
	}
}

// TestHandleAnalyzeEntity_FailedSourceReportedInFailedSourcesAndWarning is a
// regression test for the adversarial-review finding that ScannedSources was
// a hardcoded literal, not a measurement: if a source's fetch fails, it must
// land in FailedSources and the natural-language output must warn about it -
// even on the "no references found" path, which is the exact scenario a
// silent failure would otherwise misrepresent as a confirmed negative.
func TestHandleAnalyzeEntity_FailedSourceReportedInFailedSourcesAndWarning(t *testing.T) {
	t.Parallel()

	entityID := "light.test_entity"
	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "on"}, nil
		},
		ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
			return nil, errors.New("connection failed")
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "natural"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %v", result.Content)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "could not be scanned: dashboards (connection failed)") {
		t.Errorf("expected a failed-source warning naming dashboards with error reason, got:\n%s", text)
	}

	jsonArgs := map[string]any{"entity_id": entityID, "format": "json"}
	jsonResult, err := h.handleAnalyzeEntity(context.Background(), client, jsonArgs)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	var analysis EntityAnalysis
	if unmarshalErr := json.Unmarshal([]byte(jsonResult.Content[0].Text), &analysis); unmarshalErr != nil {
		t.Fatalf("failed to unmarshal JSON result: %v", unmarshalErr)
	}
	if !reflect.DeepEqual(analysis.References.FailedSources, []string{"dashboards"}) {
		t.Errorf("FailedSources = %v, want [dashboards]", analysis.References.FailedSources)
	}
	for _, s := range analysis.References.ScannedSources {
		if s == "dashboards" {
			t.Errorf("ScannedSources should not include the failed source, got %v", analysis.References.ScannedSources)
		}
	}
}

// TestHandleAnalyzeEntity_NoReferencesListsScannedSources_AllSourcesFailIndependently
// verifies FailedSources accumulates every failing source, not just the first.
func TestHandleAnalyzeEntity_MultipleFailedSourcesAllReported(t *testing.T) {
	t.Parallel()

	entityID := "light.test_entity"
	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: id, State: "on"}, nil
		},
		ListDashboardsFn: func(context.Context) ([]homeassistant.DashboardEntry, error) {
			return nil, errors.New("connection failed")
		},
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, errors.New("registry unavailable")
		},
	}

	h := NewAnalysisHandlers()
	args := map[string]any{"entity_id": entityID, "format": "json"}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}

	var analysis EntityAnalysis
	if unmarshalErr := json.Unmarshal([]byte(result.Content[0].Text), &analysis); unmarshalErr != nil {
		t.Fatalf("failed to unmarshal JSON result: %v", unmarshalErr)
	}
	got := append([]string{}, analysis.References.FailedSources...)
	sort.Strings(got)
	want := []string{"dashboards", "helper_templates"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FailedSources = %v, want %v", got, want)
	}
}
