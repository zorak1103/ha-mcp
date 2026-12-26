package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

const (
	repairsNewDate = "2026-12-20T08:14:02+00:00"
	repairsOldDate = "2026-11-01T08:14:02+00:00"
)

// repairsClient returns a client with the given issues, a German config and no translations.
func repairsClient(issues ...homeassistant.RepairIssue) *UniversalMockClient {
	return &UniversalMockClient{
		ListRepairIssuesFn: func(context.Context) ([]homeassistant.RepairIssue, error) { return issues, nil },
		GetConfigFn: func(context.Context) (*homeassistant.Config, error) {
			return &homeassistant.Config{Language: "de", TimeZone: "Europe/Berlin"}, nil
		},
	}
}

func repairIssue(id, severity, created string) homeassistant.RepairIssue {
	return homeassistant.RepairIssue{Domain: "demo", IssueID: id, Severity: severity, Created: created}
}

func ignoredRepairIssue(id string) homeassistant.RepairIssue {
	issue := repairIssue(id, "warning", repairsNewDate)
	issue.Ignored = true
	issue.DismissedVersion = "2026.12.3"
	return issue
}

// callRepairs runs action=list with extra args and returns the text of a successful result.
func callRepairs(t *testing.T, client homeassistant.Client, args map[string]any) string {
	t.Helper()

	callArgs := map[string]any{"action": "list"}
	maps.Copy(callArgs, args)
	result, err := NewRepairsHandlers().handleManageRepairs(context.Background(), client, callArgs)
	if err != nil {
		t.Fatalf("handleManageRepairs() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleManageRepairs() returned an error result: %s", resultText(t, result))
	}
	return resultText(t, result)
}

// repairsJSON is the format=json document as a client reads it.
type repairsJSON struct {
	Count         int              `json:"count"`
	IgnoredHidden int              `json:"ignored_hidden"`
	Note          string           `json:"note"`
	Issues        []map[string]any `json:"issues"`
}

func callRepairsJSON(t *testing.T, client homeassistant.Client, args map[string]any) repairsJSON {
	t.Helper()

	jsonArgs := map[string]any{"format": "json"}
	maps.Copy(jsonArgs, args)
	text := callRepairs(t, client, jsonArgs)
	var parsed repairsJSON
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, text)
	}
	return parsed
}

func (r repairsJSON) ids() []string {
	ids := make([]string, 0, len(r.Issues))
	for _, issue := range r.Issues {
		id, _ := issue["issue_id"].(string)
		ids = append(ids, id)
	}
	return ids
}

func TestRepairsHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	RegisterRepairsTools(registry)

	tools := registry.ListTools()
	if len(tools) != 1 || tools[0].Name != "manage_repairs" {
		t.Fatalf("registered tools = %+v, want only manage_repairs", tools)
	}
}

func TestRepairsHandlers_Schema(t *testing.T) {
	t.Parallel()

	tool := NewRepairsHandlers().manageRepairsTool()

	params := make([]string, 0, len(tool.InputSchema.Properties))
	for name := range tool.InputSchema.Properties {
		params = append(params, name)
	}
	slices.Sort(params)
	wantParams := []string{"action", "domain", "format", "include_description", "include_ignored", "severity"}
	if !slices.Equal(params, wantParams) {
		t.Errorf("parameters = %v, want %v", params, wantParams)
	}
	if want := []string{"action"}; !slices.Equal(tool.InputSchema.Required, want) {
		t.Errorf("required = %v, want %v", tool.InputSchema.Required, want)
	}
	if want := []string{"list"}; !slices.Equal(tool.InputSchema.Properties["action"].Enum, want) {
		t.Errorf("action enum = %v, want %v", tool.InputSchema.Properties["action"].Enum, want)
	}
	if want := []string{"critical", "error", "warning"}; !slices.Equal(tool.InputSchema.Properties["severity"].Enum, want) {
		t.Errorf("severity enum = %v, want %v", tool.InputSchema.Properties["severity"].Enum, want)
	}
	if !strings.Contains(tool.Description, "disabled") {
		t.Errorf("description does not mention disabled config entries: %s", tool.Description)
	}
}

func TestRepairsList_Filters(t *testing.T) {
	t.Parallel()

	own := repairIssue("own", "error", repairsNewDate)
	own.Domain = "mqtt"
	about := repairIssue("about", "warning", repairsNewDate)
	about.Domain, about.IssueDomain = "homeassistant", "mqtt"
	other := repairIssue("other", "error", repairsNewDate)
	other.Domain = "mqtt_x"
	ignoredOwn := ignoredRepairIssue("ignored_own")
	ignoredOwn.Domain = "mqtt"
	ignoredOther := ignoredRepairIssue("ignored_other")

	tests := []struct {
		name       string
		args       map[string]any
		wantIDs    []string
		wantHidden int
	}{
		{"no filter hides ignored", nil, []string{"own", "other", "about"}, 2},
		{"domain matches domain and issue_domain", map[string]any{"domain": "MQTT"}, []string{"own", "about"}, 1},
		{"severity", map[string]any{"severity": "error"}, []string{"own", "other"}, 0},
		{"domain and severity", map[string]any{"domain": "mqtt", "severity": "warning"}, []string{"about"}, 1},
		{
			"include_ignored", map[string]any{"domain": "mqtt", "include_ignored": true},
			[]string{"own", "about", "ignored_own"}, 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := callRepairsJSON(t, repairsClient(own, about, other, ignoredOwn, ignoredOther), tt.args)
			if !slices.Equal(got.ids(), tt.wantIDs) {
				t.Errorf("issues = %v, want %v", got.ids(), tt.wantIDs)
			}
			if got.Count != len(tt.wantIDs) || got.IgnoredHidden != tt.wantHidden {
				t.Errorf("count = %d, ignored_hidden = %d, want %d and %d", got.Count, got.IgnoredHidden, len(tt.wantIDs), tt.wantHidden)
			}
		})
	}
}

func TestRepairsList_Order(t *testing.T) {
	t.Parallel()

	got := callRepairsJSON(t, repairsClient(
		repairIssue("warning", "warning", repairsNewDate),
		repairIssue("null", "", repairsNewDate),
		repairIssue("error_unreadable", "error", "soon"),
		repairIssue("error_old", "error", repairsOldDate),
		repairIssue("critical", "critical", repairsOldDate),
		repairIssue("error_new", "error", repairsNewDate),
	), nil)

	want := []string{"critical", "error_new", "error_old", "error_unreadable", "warning", "null"}
	if !slices.Equal(got.ids(), want) {
		t.Errorf("order = %v, want %v", got.ids(), want)
	}
}

func TestRepairsList_Empty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		issues []homeassistant.RepairIssue
		args   map[string]any
		want   string
	}{
		{"no issues", nil, nil, "No open repair issues found."},
		{"no issues, ignored included", nil, map[string]any{"include_ignored": true}, "No repair issues found."},
		{
			"filter", []homeassistant.RepairIssue{repairIssue("a", "error", repairsNewDate)},
			map[string]any{"domain": "mqtt"}, "No open repair issues found matching the given filters.",
		},
		{
			"only one ignored", []homeassistant.RepairIssue{ignoredRepairIssue("a")}, nil,
			"No open repair issues found. 1 ignored issue not shown; use include_ignored=true to list it.",
		},
		{
			"only two ignored, filtered", []homeassistant.RepairIssue{ignoredRepairIssue("a"), ignoredRepairIssue("b")},
			map[string]any{"severity": "warning"},
			"No open repair issues found matching the given filters. 2 ignored issues not shown; use include_ignored=true to list them.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := repairsClient(tt.issues...)
			client.GetTranslationsFn = func(context.Context, string, string, []string) (map[string]string, error) {
				t.Error("GetTranslations must not be called when nothing is shown")
				return nil, nil
			}
			if got := callRepairs(t, client, tt.args); got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
			jsonArgs := map[string]any{"format": "json"}
			maps.Copy(jsonArgs, tt.args)
			if got := callRepairs(t, client, jsonArgs); !strings.Contains(got, `"issues":[]`) {
				t.Errorf("JSON = %s, want an empty issues array", got)
			}
		})
	}
}

func TestRepairsList_TranslationRequest(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, language, want string }{
		{"configured language", "de", "de"},
		{"empty language", "", "en"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			zwave := repairIssue("z", "error", repairsNewDate)
			zwave.Domain = "zwave_js"
			hidden := ignoredRepairIssue("hidden")
			hidden.Domain = "hidden_domain"
			client := repairsClient(zwave, repairIssue("a", "error", repairsNewDate), repairIssue("b", "error", repairsNewDate), hidden)
			client.GetConfigFn = func(context.Context) (*homeassistant.Config, error) {
				return &homeassistant.Config{Language: tt.language}, nil
			}
			calls := 0
			client.GetTranslationsFn = func(_ context.Context, language, category string, integrations []string) (map[string]string, error) {
				calls++
				if language != tt.want || category != "issues" {
					t.Errorf("language, category = %q, %q, want %q, issues", language, category, tt.want)
				}
				if want := []string{"demo", "zwave_js"}; !slices.Equal(integrations, want) {
					t.Errorf("integrations = %v, want %v", integrations, want)
				}
				return nil, nil
			}

			callRepairs(t, client, nil)
			if calls != 1 {
				t.Errorf("GetTranslations called %d times, want 1", calls)
			}
		})
	}
}

// fullRepairIssue sets every field; fullRepairTexts are its translations.
func fullRepairIssue() homeassistant.RepairIssue {
	return homeassistant.RepairIssue{
		Domain: "homeassistant", IssueID: "id_1", IssueDomain: "mqtt", Severity: "error",
		Created: repairsNewDate, IsFixable: true, Ignored: true, DismissedVersion: "2026.12.3",
		BreaksInHAVersion: "2027.1", LearnMoreURL: "https://example.com/x", TranslationKey: "key_1",
		TranslationPlaceholders: map[string]any{"missing": "- sensor.a\n- sensor.b", "entity": "sensor.x", "count": float64(2)},
	}
}

func fullRepairTexts(context.Context, string, string, []string) (map[string]string, error) {
	return map[string]string{
		"component.homeassistant.issues.key_1.title":       "Broken {entity}",
		"component.homeassistant.issues.key_1.description": "First line.\nSecond line.",
	}, nil
}

func TestRepairsList_NaturalLayout(t *testing.T) {
	t.Parallel()

	client := repairsClient(fullRepairIssue(), repairIssue("plain", "", "soon"))
	client.GetTranslationsFn = fullRepairTexts

	want := `Found 2 repair issues (1 ignored)
Times in Europe/Berlin.

[ERROR] Broken sensor.x
  Issue: homeassistant / id_1
  For integration: mqtt
  Translation key: key_1
  Created: 2026-12-20 09:14 | Fixable: yes | Ignored: yes (since 2026.12.3) | Breaks in: 2027.1
  Description: First line.
  Second line.
  Placeholders: count=2, entity=sensor.x, missing=- sensor.a
  - sensor.b
  Learn more: https://example.com/x

[UNKNOWN] demo: plain
  Issue: demo / plain
  Created: soon | Fixable: no
`
	if got := callRepairs(t, client, map[string]any{"include_ignored": true}); got != want {
		t.Errorf("text = %s\nwant %s", got, want)
	}
}

func TestRepairsList_NaturalHeader(t *testing.T) {
	t.Parallel()

	open := repairIssue("a", "error", repairsNewDate)
	tests := []struct {
		name   string
		issues []homeassistant.RepairIssue
		args   map[string]any
		want   string
	}{
		{"one open", []homeassistant.RepairIssue{open}, nil, "Found 1 open repair issue\n"},
		{"ignored hidden", []homeassistant.RepairIssue{open, open, ignoredRepairIssue("i")}, nil, "Found 2 open repair issues (1 ignored not shown)\n"},
		{"included, none ignored", []homeassistant.RepairIssue{open, open}, map[string]any{"include_ignored": true}, "Found 2 repair issues\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := callRepairs(t, repairsClient(tt.issues...), tt.args); !strings.HasPrefix(got, tt.want) {
				t.Errorf("text = %q, want prefix %q", got, tt.want)
			}
		})
	}
}

func TestRepairsList_IncludeDescriptionFalse(t *testing.T) {
	t.Parallel()

	client := repairsClient(fullRepairIssue())
	client.GetTranslationsFn = fullRepairTexts
	args := map[string]any{"include_ignored": true, "include_description": false}

	text := callRepairs(t, client, args)
	if !strings.Contains(text, "Broken sensor.x") || strings.Contains(text, "First line.") {
		t.Errorf("want the title without the description, got: %s", text)
	}
	issue := callRepairsJSON(t, client, args).Issues[0]
	if _, ok := issue["description"]; ok || issue["title"] != "Broken sensor.x" {
		t.Errorf("want title without description key, got: %v", issue)
	}
}

func TestRepairsList_JSON(t *testing.T) {
	t.Parallel()

	client := repairsClient(fullRepairIssue())
	client.GetTranslationsFn = fullRepairTexts

	got := callRepairsJSON(t, client, map[string]any{"include_ignored": true})
	want := repairsJSON{
		Count: 1,
		Issues: []map[string]any{{
			"domain": "homeassistant", "issue_id": "id_1", "issue_domain": "mqtt", "severity": "error",
			"created": repairsNewDate, "is_fixable": true, "ignored": true, "dismissed_version": "2026.12.3",
			"breaks_in_ha_version": "2027.1", "learn_more_url": "https://example.com/x", "translation_key": "key_1",
			"translation_placeholders": map[string]any{"missing": "- sensor.a\n- sensor.b", "entity": "sensor.x", "count": float64(2)},
			"title":                    "Broken sensor.x",
			"description":              "First line.\nSecond line.",
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON = %+v\nwant %+v", got, want)
	}
}

func TestRepairsList_TextFailuresKeepIssues(t *testing.T) {
	t.Parallel()

	failing := func(context.Context, string, string, []string) (map[string]string, error) {
		return nil, errors.New("translations down")
	}
	tests := []struct {
		name     string
		setup    func(*UniversalMockClient)
		wantNote string
		wantZone string
	}{
		{
			"translations fail", func(c *UniversalMockClient) { c.GetTranslationsFn = failing },
			"Issue texts could not be loaded (translations down); showing translation keys and placeholders.", "Times in Europe/Berlin.",
		},
		{
			"config fails", func(c *UniversalMockClient) {
				c.GetConfigFn = func(context.Context) (*homeassistant.Config, error) { return nil, errors.New("config down") }
			},
			"Issue texts could not be loaded (config down); showing translation keys and placeholders.", "Times in UTC.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := repairsClient(repairIssue("a", "error", repairsNewDate))
			tt.setup(client)

			text := callRepairs(t, client, nil)
			for _, want := range []string{"[ERROR] demo: a", tt.wantNote, tt.wantZone} {
				if !strings.Contains(text, want) {
					t.Errorf("text does not contain %q:\n%s", want, text)
				}
			}
			got := callRepairsJSON(t, client, nil)
			if got.Note != tt.wantNote || got.Count != 1 || got.Issues[0]["title"] != "demo: a" {
				t.Errorf("JSON = %+v, want one issue with fallback title and note %q", got, tt.wantNote)
			}
		})
	}
}

func TestRepairsHandlers_Errors(t *testing.T) {
	t.Parallel()

	runHandlerTestCases(t, []handlerTestCase{
		{
			name: "list fails",
			args: map[string]any{"action": "list"},
			setupMock: func(m *UniversalMockClient) {
				m.ListRepairIssuesFn = func(context.Context) ([]homeassistant.RepairIssue, error) {
					return nil, errors.New("connection failed")
				}
			},
			wantError:    true,
			wantContains: []string{"error listing repair issues", "connection failed"},
		},
		{
			name:         "invalid action",
			args:         map[string]any{"action": "ignore"},
			wantError:    true,
			wantContains: []string{"invalid action", "ignore", "[list]"},
		},
	}, NewRepairsHandlers().handleManageRepairs)
}

func TestRepairsList_RejectsWrongTypes(t *testing.T) {
	t.Parallel()

	runFilterTypeCases(t, NewRepairsHandlers().handleManageRepairs, []filterTypeCase{
		{"domain", map[string]any{"action": "list", "domain": float64(5)}, "domain", mustNotCallHA},
		{"severity", map[string]any{"action": "list", "severity": true}, "severity", mustNotCallHA},
		{"include_ignored", map[string]any{"action": "list", "include_ignored": "maybe"}, "include_ignored", mustNotCallHA},
		{"include_description", map[string]any{"action": "list", "include_description": "maybe"}, "include_description", mustNotCallHA},
	})
}
