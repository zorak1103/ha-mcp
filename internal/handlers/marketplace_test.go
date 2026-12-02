package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// marketplaceCall records one command sent through SendHACSCommand.
type marketplaceCall struct {
	cmd  string
	data map[string]any
}

// marketplaceMock answers only the commands listed in responses; every other
// command fails, so a handler that sends an unexpected command is caught.
type marketplaceMock struct {
	responses map[string]any
	calls     []marketplaceCall
	// failWith, when set, makes every command fail with this error text.
	failWith string
}

func (m *marketplaceMock) send(_ context.Context, cmd string, data map[string]any) (any, error) {
	m.calls = append(m.calls, marketplaceCall{cmd: cmd, data: data})
	if m.failWith != "" {
		return nil, errors.New(m.failWith)
	}
	resp, ok := m.responses[cmd]
	if !ok {
		return nil, fmt.Errorf("unexpected command: %s", cmd)
	}
	return resp, nil
}

// runMarketplace calls the handler against a hardened mock and returns the result.
func runMarketplace(t *testing.T, responses map[string]any, args map[string]any) (*mcp.ToolsCallResult, *marketplaceMock) {
	t.Helper()

	m := &marketplaceMock{responses: responses}
	return runMarketplaceWith(t, m, args), m
}

// runMarketplaceWith calls the handler against the given mock and returns the result.
func runMarketplaceWith(t *testing.T, m *marketplaceMock, args map[string]any) *mcp.ToolsCallResult {
	t.Helper()

	client := &UniversalMockClient{SendHACSCommandFn: m.send}

	result, err := NewMarketplaceHandlers().HandleManageMarketplace(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handler returned unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("handler returned nil result")
	}
	return result
}

var marketplaceSampleRepos = []any{
	map[string]any{
		"id": "1234", "name": "Sample Theme", "full_name": "owner/repo", "category": "theme",
		"installed": true, "installed_version": "1.0.0", "pending_upgrade": true, "available_version": "1.1.0",
		"description": "A theme",
	},
	map[string]any{
		"id": "5678", "name": "Other Plugin", "full_name": "someone/other", "category": "plugin",
		"installed": false, "description": "A plugin",
	},
}

func TestMarketplaceHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	NewMarketplaceHandlers().RegisterTools(registry)

	tool, found := registry.GetTool("manage_marketplace")
	if !found {
		t.Fatal("manage_marketplace tool not registered")
	}
	if len(registry.ListTools()) != 1 {
		t.Errorf("expected exactly one tool, got %d", len(registry.ListTools()))
	}

	schema := tool.InputSchema
	if !slices.Equal(schema.Required, []string{"action"}) {
		t.Errorf("Required = %v, want [action]", schema.Required)
	}
	if got := len(schema.Properties["action"].Enum); got != 15 {
		t.Errorf("action enum has %d entries, want 15", got)
	}
	wantCategories := []string{"integration", "plugin", "template", "theme"}
	if got := schema.Properties["category"].Enum; !slices.Equal(got, wantCategories) {
		t.Errorf("category enum = %v, want %v", got, wantCategories)
	}
	if got := len(schema.Properties["format"].Enum); got != 2 {
		t.Errorf("format enum has %d entries, want 2", got)
	}
	for _, name := range []string{
		"repository_id", "repository", "search", "installed_only", "pending_update",
		"version", "show_beta", "confirm_replace_built_in",
	} {
		if _, ok := schema.Properties[name]; !ok {
			t.Errorf("property %q missing from schema", name)
		}
	}
	if !strings.Contains(tool.Description, "use manage_hacs") {
		t.Errorf("description does not point to manage_hacs: %q", tool.Description)
	}
}

func TestMarketplaceReadActions(t *testing.T) {
	t.Parallel()

	info := map[string]any{
		"version": "1.0.0", "stage": "running", "github_connected": true, "warning_accepted": false,
		"categories": []any{"integration", "theme"}, "has_pending_tasks": false,
	}
	repoInfo := map[string]any{"id": "1234", "name": "Sample Theme", "update_entity_id": "update.sample"}

	tests := []struct {
		name      string
		args      map[string]any
		responses map[string]any
		wantCalls []marketplaceCall
		contains  []string
		excludes  []string
	}{
		{
			name:      "info",
			args:      map[string]any{"action": "info"},
			responses: map[string]any{"marketplace/info": info},
			wantCalls: []marketplaceCall{{cmd: "marketplace/info"}},
			contains:  []string{"Version: 1.0.0", "Warning accepted: no"},
		},
		{
			name:      "list without filters",
			args:      map[string]any{"action": "list"},
			responses: map[string]any{"marketplace/repositories/list": marketplaceSampleRepos},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repositories/list"}},
			contains:  []string{"2 repositories", "id=1234", "[owner/repo]", "id=5678"},
		},
		{
			name:      "list with category sends categories",
			args:      map[string]any{"action": "list", "category": "theme"},
			responses: map[string]any{"marketplace/repositories/list": marketplaceSampleRepos[:1]},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repositories/list", data: map[string]any{"categories": []string{"theme"}}}},
			contains:  []string{"id=1234"},
		},
		{
			name:      "list installed_only drops uninstalled repositories",
			args:      map[string]any{"action": "list", "installed_only": true},
			responses: map[string]any{"marketplace/repositories/list": marketplaceSampleRepos},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repositories/list"}},
			contains:  []string{"id=1234"},
			excludes:  []string{"id=5678"},
		},
		{
			name:      "list search matches full_name",
			args:      map[string]any{"action": "list", "search": "SOMEONE/"},
			responses: map[string]any{"marketplace/repositories/list": marketplaceSampleRepos},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repositories/list"}},
			contains:  []string{"id=5678"},
			excludes:  []string{"id=1234"},
		},
		{
			name:      "get",
			args:      map[string]any{"action": "get", "repository_id": "1234"},
			responses: map[string]any{"marketplace/repository/info": repoInfo},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repository/info", data: map[string]any{"repository_id": "1234"}}},
			contains:  []string{"Name: Sample Theme", "Update entity: update.sample"},
		},
		{
			name:      "get accepts a numeric repository_id",
			args:      map[string]any{"action": "get", "repository_id": float64(1234)},
			responses: map[string]any{"marketplace/repository/info": repoInfo},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repository/info", data: map[string]any{"repository_id": "1234"}}},
			contains:  []string{"Name: Sample Theme"},
		},
		{
			name: "releases",
			args: map[string]any{"action": "releases", "repository_id": "1234"},
			responses: map[string]any{"marketplace/repository/releases": []any{
				map[string]any{"tag": "v1.1.0", "prerelease": false, "published_at": "2026-11-01"},
			}},
			wantCalls: []marketplaceCall{{cmd: "marketplace/repository/releases", data: map[string]any{"repository_id": "1234"}}},
			contains:  []string{"- v1.1.0 — 2026-11-01"},
		},
		{
			name: "critical",
			args: map[string]any{"action": "critical"},
			responses: map[string]any{"marketplace/critical/list": []any{
				map[string]any{"repository": "owner/repo", "reason": "broken", "acknowledged": false},
			}},
			wantCalls: []marketplaceCall{{cmd: "marketplace/critical/list"}},
			contains:  []string{"- owner/repo: broken"},
		},
		{
			name:      "info as json",
			args:      map[string]any{"action": "info", "format": "json"},
			responses: map[string]any{"marketplace/info": info},
			wantCalls: []marketplaceCall{{cmd: "marketplace/info"}},
			contains:  []string{`"version":"1.0.0"`},
			excludes:  []string{"Version:"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, m := runMarketplace(t, tt.responses, tt.args)
			text := resultText(t, result)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}
			if !reflect.DeepEqual(m.calls, tt.wantCalls) {
				t.Errorf("calls = %#v, want %#v", m.calls, tt.wantCalls)
			}
			assertContainsAll(t, text, tt.contains)
			assertNotContainsAny(t, text, tt.excludes)
		})
	}
}

func TestMarketplaceReadActions_ErrorsAndMissingArgs(t *testing.T) {
	t.Parallel()

	for _, action := range []string{"get", "releases", "release_notes"} {
		t.Run(action+" without repository_id sends nothing", func(t *testing.T) {
			t.Parallel()
			result, m := runMarketplace(t, nil, map[string]any{"action": action})
			if !result.IsError || !strings.Contains(resultText(t, result), "repository_id parameter is required") {
				t.Errorf("want repository_id error, got %q", resultText(t, result))
			}
			if len(m.calls) != 0 {
				t.Errorf("no command must be sent, got %v", m.calls)
			}
		})
	}

	t.Run("search must be a string", func(t *testing.T) {
		t.Parallel()
		result, m := runMarketplace(t, nil, map[string]any{"action": "list", "search": float64(1)})
		if !result.IsError || !strings.Contains(resultText(t, result), "search must be a string, got float64") {
			t.Errorf("want search type error, got %q", resultText(t, result))
		}
		if len(m.calls) != 0 {
			t.Errorf("no command must be sent, got %v", m.calls)
		}
	})

	t.Run("missing action", func(t *testing.T) {
		t.Parallel()
		result, _ := runMarketplace(t, nil, map[string]any{})
		if !result.IsError || !strings.Contains(resultText(t, result), "action parameter is required") {
			t.Errorf("want action error, got %q", resultText(t, result))
		}
	})

	t.Run("unknown_command points to manage_hacs", func(t *testing.T) {
		t.Parallel()
		client := &UniversalMockClient{SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
			return nil, fmt.Errorf("command failed: unknown_command - Unknown command")
		}}
		result, err := NewMarketplaceHandlers().HandleManageMarketplace(context.Background(), client, map[string]any{"action": "info"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError || !strings.Contains(resultText(t, result), "manage_hacs") {
			t.Errorf("want manage_hacs hint, got %q", resultText(t, result))
		}
	})
}

func TestMarketplaceReleaseNotes(t *testing.T) {
	t.Parallel()

	t.Run("installed repository reads notes through its update entity", func(t *testing.T) {
		t.Parallel()
		result, m := runMarketplace(t, map[string]any{
			"marketplace/repository/info": map[string]any{"update_entity_id": "update.foo_update"},
			"update/release_notes":        "Fixed all the bugs",
		}, map[string]any{"action": "release_notes", "repository_id": "1234"})

		text := resultText(t, result)
		if result.IsError {
			t.Fatalf("unexpected error: %s", text)
		}
		want := []marketplaceCall{
			{cmd: "marketplace/repository/info", data: map[string]any{"repository_id": "1234"}},
			{cmd: "update/release_notes", data: map[string]any{"entity_id": "update.foo_update"}},
		}
		if !reflect.DeepEqual(m.calls, want) {
			t.Errorf("calls = %#v, want %#v", m.calls, want)
		}
		assertContainsAll(t, text, []string{"Fixed all the bugs", "update.foo_update"})
	})

	t.Run("json output carries the three fields", func(t *testing.T) {
		t.Parallel()
		result, _ := runMarketplace(t, map[string]any{
			"marketplace/repository/info": map[string]any{"update_entity_id": "update.foo_update"},
			"update/release_notes":        "notes",
		}, map[string]any{"action": "release_notes", "repository_id": "1234", "format": "json"})

		var got map[string]any
		if err := json.Unmarshal([]byte(resultText(t, result)), &got); err != nil {
			t.Fatalf("output is not JSON: %v", err)
		}
		want := map[string]any{"repository_id": "1234", "update_entity_id": "update.foo_update", "release_notes": "notes"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("json = %v, want %v", got, want)
		}
	})

	for name, info := range map[string]any{
		"null update entity":  map[string]any{"update_entity_id": nil},
		"empty update entity": map[string]any{"update_entity_id": ""},
		"absent key":          map[string]any{},
	} {
		t.Run("not installed: "+name, func(t *testing.T) {
			t.Parallel()
			result, m := runMarketplace(t, map[string]any{"marketplace/repository/info": info},
				map[string]any{"action": "release_notes", "repository_id": "1234"})

			if !result.IsError || !strings.Contains(resultText(t, result), "has no update entity") {
				t.Errorf("want 'has no update entity' error, got %q", resultText(t, result))
			}
			for _, c := range m.calls {
				if c.cmd == "update/release_notes" {
					t.Error("update/release_notes must not be sent without an update entity")
				}
			}
		})
	}
}

func TestMarketplaceRepoIDArg(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		args   map[string]any
		want   string
		wantOK bool
	}{
		{"string", map[string]any{"repository_id": "1234"}, "1234", true},
		{"whole float64", map[string]any{"repository_id": float64(1234)}, "1234", true},
		{"large whole float64 has no exponent", map[string]any{"repository_id": float64(123456789012)}, "123456789012", true},
		{"fractional float64", map[string]any{"repository_id": 12.5}, "", false},
		{"empty string", map[string]any{"repository_id": ""}, "", false},
		{"missing", map[string]any{}, "", false},
		{"bool", map[string]any{"repository_id": true}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := marketplaceRepoID(tt.args)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("marketplaceRepoID = (%q, %v), want (%q, %v)", got, ok, tt.want, tt.wantOK)
			}

			id, errResult := requireMarketplaceRepoID(tt.args)
			if tt.wantOK {
				if errResult != nil || id != tt.want {
					t.Errorf("requireMarketplaceRepoID = (%q, %v), want (%q, nil)", id, errResult, tt.want)
				}
				return
			}
			if errResult == nil || !errResult.IsError || errResult.Content[0].Text != "repository_id parameter is required" {
				t.Errorf("requireMarketplaceRepoID error = %v", errResult)
			}
		})
	}
}

func TestMarketplaceFormatters(t *testing.T) {
	t.Parallel()

	t.Run("info", func(t *testing.T) {
		t.Parallel()
		got := formatMarketplaceInfo(map[string]any{
			"version": "1.2.3", "stage": "running", "github_connected": true, "warning_accepted": false,
			"categories": []any{"integration", "theme"}, "disabled_reason": "", "has_pending_tasks": true,
		})
		want := "Version: 1.2.3\nStage: running\nGitHub connected: yes\nWarning accepted: no\nCategories: integration, theme\nPending tasks: yes"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		withReason := formatMarketplaceInfo(map[string]any{"disabled_reason": "rate limited"})
		if !strings.Contains(withReason, "Disabled reason: rate limited") {
			t.Errorf("disabled reason missing: %q", withReason)
		}
		if got := formatMarketplaceInfo("nope"); got != "Marketplace information unavailable" {
			t.Errorf("non-map = %q", got)
		}
	})

	t.Run("list", func(t *testing.T) {
		t.Parallel()
		got := formatMarketplaceList([]any{
			map[string]any{"id": float64(1234), "name": "A", "full_name": "o/a", "category": "theme"},
			map[string]any{
				"id": "9", "name": "B", "full_name": "o/b", "category": "plugin",
				"installed": true, "installed_version": "1.0", "pending_upgrade": true, "available_version": "2.0",
			},
			map[string]any{"id": "10", "name": "C", "full_name": "o/c", "category": "plugin", "installed": true, "installed_version": "3.0"},
		})
		want := "3 repositories\n" +
			"- A [o/a] id=1234 (theme)\n" +
			"- B [o/b] id=9 (plugin) installed 1.0 → 2.0 available\n" +
			"- C [o/c] id=10 (plugin) installed 3.0"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if got := formatMarketplaceList([]any{}); got != "No repositories found" {
			t.Errorf("empty = %q", got)
		}
	})

	t.Run("repository prints only present keys", func(t *testing.T) {
		t.Parallel()
		got := formatMarketplaceRepository(map[string]any{
			"name": "A", "full_name": "o/a", "id": "7", "category": "theme", "status": "installed",
			"installed_version": "1.0", "available_version": "1.1", "pending_upgrade": true,
			"beta": false, "custom": true, "replaces_built_in": false, "update_entity_id": "update.a", "description": "Desc",
		})
		for _, want := range []string{
			"Name: A", "Full name: o/a", "ID: 7", "Category: theme", "Status: installed",
			"Installed version: 1.0", "Available version: 1.1", "Pending update: yes",
			"Beta: no", "Custom: yes", "Replaces built-in: no", "Update entity: update.a", "Description: Desc",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %q", want, got)
			}
		}
		sparse := formatMarketplaceRepository(map[string]any{"name": "A"})
		if sparse != "Name: A" {
			t.Errorf("sparse = %q", sparse)
		}
	})

	t.Run("releases", func(t *testing.T) {
		t.Parallel()
		got := formatMarketplaceReleases([]any{
			map[string]any{"tag": "v2.0.0-beta", "prerelease": true, "published_at": "2026-11-02"},
			map[string]any{"tag": "v1.0.0", "prerelease": false, "published_at": "2026-10-01"},
		})
		want := "- v2.0.0-beta (prerelease) — 2026-11-02\n- v1.0.0 — 2026-10-01"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if got := formatMarketplaceReleases([]any{}); got != "No releases found" {
			t.Errorf("empty = %q", got)
		}
	})

	t.Run("critical", func(t *testing.T) {
		t.Parallel()
		got := formatMarketplaceCritical([]any{
			map[string]any{"repository": "o/a", "reason": "broken", "acknowledged": true},
			map[string]any{"repository": "o/b"},
		})
		want := "- o/a: broken (acknowledged)\n- o/b"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if got := formatMarketplaceCritical([]any{}); got != "No critical repositories found" {
			t.Errorf("empty = %q", got)
		}
	})
}

func TestMarketplaceInvalidAction(t *testing.T) {
	t.Parallel()

	actions := []string{
		"info", "list", "get", "releases", "release_notes", "critical",
		"install", "uninstall", "add_repository", "remove_repository", "refresh",
		"toggle_beta", "set_version", "ignore", "acknowledge_critical",
	}

	result, m := runMarketplace(t, nil, map[string]any{"action": "bogus"})
	text := resultText(t, result)
	if !result.IsError || !strings.HasPrefix(text, "invalid action: bogus (valid: ") {
		t.Fatalf("want invalid action error, got %q", text)
	}
	want := "(valid: " + strings.Join(actions, ", ") + ")"
	if !strings.Contains(text, want) {
		t.Errorf("error %q does not list all actions %q", text, want)
	}
	if len(m.calls) != 0 {
		t.Errorf("no command must be sent, got %v", m.calls)
	}

	if got := buildMarketplaceSchema().InputSchema.Properties["action"].Enum; !slices.Equal(got, actions) {
		t.Errorf("schema enum = %v, want %v", got, actions)
	}
}
