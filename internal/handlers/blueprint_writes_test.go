package handlers

import (
	"slices"
	"strings"
	"testing"
)

func TestBlueprintWriteViolations(t *testing.T) {
	t.Parallel()

	ref := func() map[string]any {
		return map[string]any{"path": "a/b.yaml", "input": map[string]any{"x": 1.0}}
	}
	base := func() map[string]any {
		return map[string]any{"id": "bp1", "alias": "A", "use_blueprint": ref(), "variables": map[string]any{"v": 1.0}}
	}
	tests := []struct {
		name   string
		change func(m map[string]any)
		want   []string
	}{
		{"alias change", func(m map[string]any) { m["alias"] = "B" }, nil},
		{"input change", func(m map[string]any) {
			m["use_blueprint"].(map[string]any)["input"].(map[string]any)["x"] = 2.0
		}, nil},
		{"metadata added", func(m map[string]any) { m["description"] = "d"; m["mode"] = "restart"; m["max"] = 3.0 }, nil},
		{"triggers added", func(m map[string]any) { m["triggers"] = []any{map[string]any{"trigger": "state"}} }, []string{"triggers"}},
		{"existing variables changed", func(m map[string]any) { m["variables"] = map[string]any{"v": 2.0} }, []string{"variables"}},
		{"existing variables removed", func(m map[string]any) { delete(m, "variables") }, nil},
		{"use_blueprint removed", func(m map[string]any) { delete(m, "use_blueprint") }, []string{"use_blueprint"}},
		{"use_blueprint null", func(m map[string]any) { m["use_blueprint"] = nil }, []string{"use_blueprint"}},
		{"id changed", func(m map[string]any) { m["id"] = "other" }, []string{"id"}},
		{"id removed", func(m map[string]any) { delete(m, "id") }, []string{"id"}},
		{"max_exceeded added", func(m map[string]any) { m["max_exceeded"] = "silent" }, []string{"max_exceeded"}},
		{"several, sorted", func(m map[string]any) { m["triggers"] = []any{}; m["actions"] = []any{} }, []string{"actions", "triggers"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			before, after := base(), base()
			tt.change(after)
			got := blueprintWriteViolations(automationBlueprintKeys, before, after)
			if !slices.Equal(got, tt.want) {
				t.Errorf("blueprintWriteViolations() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBlueprintWriteViolations_ScriptIcon(t *testing.T) {
	t.Parallel()
	before := map[string]any{"use_blueprint": map[string]any{"path": "p.yaml"}}
	after := map[string]any{"use_blueprint": map[string]any{"path": "p.yaml"}, "icon": "mdi:x"}
	if got := blueprintWriteViolations(scriptBlueprintKeys, before, after); got != nil {
		t.Errorf("script icon: got %v, want none", got)
	}
	if got := blueprintWriteViolations(automationBlueprintKeys, before, after); !slices.Equal(got, []string{"icon"}) {
		t.Errorf("automation icon: got %v, want [icon]", got)
	}
}

func TestPresentArgs(t *testing.T) {
	t.Parallel()
	args := map[string]any{"variables": nil, "alias": "x", "trigger": []any{}}
	got := presentArgs(automationBlueprintRefusedArgs, args)
	if want := []string{"trigger", "variables"}; !slices.Equal(got, want) {
		t.Errorf("presentArgs() = %v, want %v", got, want)
	}
	if got := presentArgs(automationBlueprintRefusedArgs, map[string]any{"alias": "x"}); got != nil {
		t.Errorf("presentArgs() = %v, want nil", got)
	}
	scriptArgs := map[string]any{"variables": map[string]any{}, "fields": map[string]any{}, "sequence": []any{}, "icon": "mdi:x"}
	if got, want := presentArgs(scriptBlueprintRefusedArgs, scriptArgs), []string{"sequence", "fields", "variables"}; !slices.Equal(got, want) {
		t.Errorf("presentArgs(script) = %v, want %v", got, want)
	}
}

func TestBlueprintRefusal(t *testing.T) {
	t.Parallel()
	result := blueprintRefusal("automation", "Motion", "homeassistant/motion_light.yaml", []string{"trigger", "variables"})
	if !result.IsError {
		t.Fatal("expected an error result")
	}
	assertContainsAll(t, result.Content[0].Text, []string{
		"automation 'Motion'", "homeassistant/motion_light.yaml", "trigger, variables",
		"nothing was written", "patch", "/use_blueprint/input/<name>", "blueprint itself",
	})
}

func TestBlueprintKeptNote(t *testing.T) {
	t.Parallel()
	if got, want := blueprintKeptNote("a/b.yaml"), " (blueprint reference kept: a/b.yaml)"; got != want {
		t.Errorf("blueprintKeptNote() = %q, want %q", got, want)
	}
	if !strings.Contains(blueprintPatchPathHint, "/use_blueprint/input/<name>") {
		t.Errorf("blueprintPatchPathHint lacks the input path: %q", blueprintPatchPathHint)
	}
}
