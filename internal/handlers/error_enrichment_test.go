// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestEnrichConfigError_ScriptTemplateSyntaxError(t *testing.T) {
	tests := []struct {
		name           string
		msg            string
		err            error
		wantContain    string
		wantNotContain string
	}{
		{
			name: "template syntax error triggers specific split-expression hint",
			msg:  "Error updating script: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid script config: {\"message\":\"Message malformed: invalid template (TemplateSyntaxError: unexpected '}') for dictionary value @ data['sequence'][0]['data']['message']\"}",
			},
			wantContain: "{% set %}",
		},
		{
			name: "generic invalid template still falls back",
			msg:  "Error updating script: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid script config: {\"message\":\"invalid template\"}",
			},
			wantContain:    "Jinja2",
			wantNotContain: "{% set %}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := enrichConfigError(tt.msg, tt.err, scriptErrorHints)

			if tt.wantContain != "" && !strings.Contains(result, tt.wantContain) {
				t.Errorf("expected result to contain %q, got %q", tt.wantContain, result)
			}
			if tt.wantNotContain != "" && strings.Contains(result, tt.wantNotContain) {
				t.Errorf("expected result to NOT contain %q, got %q", tt.wantNotContain, result)
			}
		})
	}
}

// TestEnrichConfigError_BareTriggerShapeHintIsAutomationOnly pins that a bare
// options/target gets the legacy trigger-shape hint for automations only: scripts
// have triggers only in wait_for_trigger and scenes have none, so the same HA body
// gets their own unknown-key hint instead.
func TestEnrichConfigError_BareTriggerShapeHintIsAutomationOnly(t *testing.T) {
	const msg = "Error saving: HA error"
	err := &homeassistant.APIError{
		StatusCode: 400,
		Message:    "invalid config: {\"message\":\"Message malformed: not a valid option at 'options'\"}",
	}

	tests := []struct {
		name  string
		hints []configErrorHint
	}{
		{name: "script hints", hints: scriptErrorHints},
		{name: "scene hints", hints: sceneErrorHints},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := enrichConfigError(msg, err, tt.hints)
			if strings.Contains(got, legacyTriggerShapeHint) {
				t.Errorf("expected no trigger-shape hint, got %q", got)
			}
			if !strings.Contains(got, "unrecognized key") {
				t.Errorf("expected the unknown-key hint, got %q", got)
			}
		})
	}
}

// TestEnrichConfigError_UnknownKeyWording pins that scripts and scenes get their
// unknown-key hint for both wordings: "extra keys not allowed" from older Home
// Assistant versions and "not a valid option at '<path>'" from 2026.12.
func TestEnrichConfigError_UnknownKeyWording(t *testing.T) {
	const msg = "Error saving: HA error"

	tests := []struct {
		name        string
		body        string
		hints       []configErrorHint
		wantContain string
	}{
		{
			name:        "script old wording",
			body:        `invalid script config: {"message":"Message malformed: extra keys not allowed @ data['sequence'][0]['foo']"}`,
			hints:       scriptErrorHints,
			wantContain: "script config contains an unrecognized key",
		},
		{
			name:        "script HA 2026.12 wording",
			body:        `invalid script config: {"message":"Message malformed: not a valid option at 'sequence[0].foo'","errors":[{"message":"not a valid option","path":["sequence",0,"foo"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			hints:       scriptErrorHints,
			wantContain: "script config contains an unrecognized key",
		},
		{
			name:        "scene old wording",
			body:        `invalid scene config: {"message":"Message malformed: extra keys not allowed @ data['foo']"}`,
			hints:       sceneErrorHints,
			wantContain: "scene config contains an unrecognized key",
		},
		{
			name:        "scene HA 2026.12 wording",
			body:        `invalid scene config: {"message":"Message malformed: not a valid option, did you mean 'icon'? at 'icons'"}`,
			hints:       sceneErrorHints,
			wantContain: "scene config contains an unrecognized key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := &homeassistant.APIError{StatusCode: 400, Message: tt.body}
			if got := enrichConfigError(msg, err, tt.hints); !strings.Contains(got, tt.wantContain) {
				t.Errorf("expected result to contain %q, got %q", tt.wantContain, got)
			}
		})
	}
}

// TestEnrichConfigError_ScriptWaitForTriggerShape pins that a script gets the legacy
// trigger-shape hint only for options/target directly on a wait_for_trigger entry.
func TestEnrichConfigError_ScriptWaitForTriggerShape(t *testing.T) {
	const msg = "Error saving: HA error"

	tests := []struct {
		name           string
		body           string
		wantContain    string
		wantNotContain string
	}{
		{
			name:           "options on a wait_for_trigger entry",
			body:           `invalid script config: {"message":"Message malformed: not a valid option at 'sequence[0].wait_for_trigger[0].options'","errors":[{"message":"not a valid option","path":["sequence",0,"wait_for_trigger",0,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name:           "target on a nested wait_for_trigger without index",
			body:           `invalid script config: {"message":"Message malformed: not a valid option at 'sequence[0].then[1].wait_for_trigger.target'","errors":[{"message":"not a valid option","path":["sequence",0,"then",1,"wait_for_trigger","target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name:           "an action's target keeps the script hint",
			body:           `invalid script config: {"message":"Message malformed: not a valid option at 'sequence[0].target'","errors":[{"message":"not a valid option","path":["sequence",0,"target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name:           "options nested deeper in a wait_for_trigger entry keeps the script hint",
			body:           `invalid script config: {"message":"Message malformed: not a valid option at 'sequence[0].wait_for_trigger[0].for.options'","errors":[{"message":"not a valid option","path":["sequence",0,"wait_for_trigger",0,"for","options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := &homeassistant.APIError{StatusCode: 400, Message: tt.body}
			got := enrichConfigError(msg, err, scriptErrorHints)
			if !strings.Contains(got, tt.wantContain) {
				t.Errorf("expected result to contain %q, got %q", tt.wantContain, got)
			}
			if strings.Contains(got, tt.wantNotContain) {
				t.Errorf("expected result to NOT contain %q, got %q", tt.wantNotContain, got)
			}
		})
	}
}
