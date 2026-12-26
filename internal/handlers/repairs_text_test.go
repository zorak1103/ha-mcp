package handlers

import (
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestRepairIssueText(t *testing.T) {
	t.Parallel()

	const (
		prefix = "component.demo.issues.key_1"
		step   = prefix + ".fix_flow.step."
	)
	keyed := homeassistant.RepairIssue{
		Domain: "demo", IssueID: "id_1", TranslationKey: "key_1",
		TranslationPlaceholders: map[string]any{"entity": "sensor.x"},
	}
	withPlaceholders := func(placeholders map[string]any) homeassistant.RepairIssue {
		issue := keyed
		issue.TranslationPlaceholders = placeholders
		return issue
	}
	unkeyed := keyed
	unkeyed.TranslationKey = ""

	tests := []struct {
		name            string
		issue           homeassistant.RepairIssue
		resources       map[string]string
		wantTitle       string
		wantDescription string
	}{
		{
			name:      "title and description",
			issue:     keyed,
			resources: map[string]string{prefix + ".title": "Bad {entity}", prefix + ".description": "Fix {entity}"},
			wantTitle: "Bad sensor.x", wantDescription: "Fix sensor.x",
		},
		{
			name:  "no translation key uses the issue id",
			issue: unkeyed,
			resources: map[string]string{
				"component.demo.issues.id_1.title":       "Bad {entity}",
				"component.demo.issues.id_1.description": "Fix {entity}",
			},
			wantTitle: "Bad sensor.x", wantDescription: "Fix sensor.x",
		},
		{
			name:      "fix flow: init wins",
			issue:     keyed,
			resources: map[string]string{step + "confirm.description": "C", step + "init.description": "I"},
			wantTitle: "demo: key_1", wantDescription: "I",
		},
		{
			name:      "fix flow: confirm before other steps",
			issue:     keyed,
			resources: map[string]string{step + "alpha.description": "A", step + "confirm.description": "C"},
			wantTitle: "demo: key_1", wantDescription: "C",
		},
		{
			name:      "fix flow: first other step by name",
			issue:     keyed,
			resources: map[string]string{step + "beta.description": "B", step + "alpha.description": "A"},
			wantTitle: "demo: key_1", wantDescription: "A",
		},
		{
			name:  "fix flow: field descriptions are not step descriptions",
			issue: keyed,
			resources: map[string]string{
				step + "alpha.data_description.name": "field",
				step + "alpha.menu.description":      "nested",
			},
			wantTitle: "demo: key_1",
		},
		{
			name:      "description beats fix flow",
			issue:     keyed,
			resources: map[string]string{prefix + ".description": "D", step + "init.description": "I"},
			wantTitle: "demo: key_1", wantDescription: "D",
		},
		{
			name:      "no resources",
			issue:     keyed,
			wantTitle: "demo: key_1",
		},
		{
			name:      "neither key nor text",
			issue:     unkeyed,
			wantTitle: "demo: id_1",
		},
		{
			name:      "unknown placeholder stays",
			issue:     keyed,
			resources: map[string]string{prefix + ".title": "Bad {other}"},
			wantTitle: "Bad {other}",
		},
		{
			name:      "number placeholder",
			issue:     withPlaceholders(map[string]any{"n": float64(3)}),
			resources: map[string]string{prefix + ".title": "{n} left"},
			wantTitle: "3 left",
		},
		{
			name:      "large number placeholder has no exponent",
			issue:     withPlaceholders(map[string]any{"n": float64(12345678)}),
			resources: map[string]string{prefix + ".title": "{n} left"},
			wantTitle: "12345678 left",
		},
		{
			name:      "null placeholder is empty",
			issue:     withPlaceholders(map[string]any{"n": nil}),
			resources: map[string]string{prefix + ".title": "[{n}]"},
			wantTitle: "[]",
		},
		{
			name:      "value containing braces is not expanded again",
			issue:     withPlaceholders(map[string]any{"a": "{b}", "b": "no"}),
			resources: map[string]string{prefix + ".title": "{a}"},
			wantTitle: "{b}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			title, description := repairIssueText(tt.issue, tt.resources)
			if title != tt.wantTitle {
				t.Errorf("title = %q, want %q", title, tt.wantTitle)
			}
			if description != tt.wantDescription {
				t.Errorf("description = %q, want %q", description, tt.wantDescription)
			}
		})
	}
}
