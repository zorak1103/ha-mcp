package handlers

import (
	"errors"
	"strings"
	"testing"
)

func TestMarketplaceErrorResult(t *testing.T) {
	const fallbackPrefix = "Marketplace operation failed:"

	tests := []struct {
		name     string
		code     string
		message  string
		contains []string // fragments required by the brief
		hintOnly []string // fragments that only the hint text contains (never the code or HA message)
		fallback bool
	}{
		{"unknown_command", "unknown_command", "Unknown command.", []string{"requires Home Assistant 2026.11", "manage_hacs"}, nil, false},
		{"not_loaded", "not_loaded", "Marketplace is not loaded", []string{"Marketplace integration is not loaded"}, nil, false},
		{"warning_not_accepted", "warning_not_accepted", "Accept the warning first", []string{"Settings → Marketplace", "accept"}, []string{"must accept it"}, false},
		{"github_not_connected", "github_not_connected", "No GitHub token", []string{"connect GitHub", "Settings → Marketplace"}, nil, false},
		{"github_rate_limited", "github_rate_limited", "Too many requests", []string{"rate limit"}, nil, false},
		{"repository_busy", "repository_busy", "Another operation is running", []string{"busy"}, []string{"wait a moment"}, false},
		{"replaces_built_in", "replaces_built_in", "Would replace the built-in integration", []string{"confirm_replace_built_in=true", "only after the user"}, nil, false},
		{"repository_not_found", "repository_not_found", "No such repository", []string{"action=list"}, nil, false},
		{"other code falls back", "install_failed", "Download failed: 404", []string{fallbackPrefix}, nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errText := "hacs command failed: command failed: " + tt.code + " - " + tt.message
			result := marketplaceErrorResult(errors.New(errText))

			if result == nil || !result.IsError {
				t.Fatalf("expected an error result, got %+v", result)
			}
			text := resultText(t, result)
			for _, want := range append(append([]string{}, tt.contains...), tt.hintOnly...) {
				if !strings.Contains(text, want) {
					t.Errorf("result text %q does not contain %q", text, want)
				}
			}
			if !strings.Contains(text, tt.message) {
				t.Errorf("result text %q lost the original HA message %q", text, tt.message)
			}
			if !strings.Contains(text, errText) {
				t.Errorf("result text %q does not contain the original error %q", text, errText)
			}

			if tt.fallback {
				if strings.Contains(text, "(Home Assistant:") {
					t.Errorf("fallback result %q must not carry a hint", text)
				}
				return
			}
			if strings.Contains(text, fallbackPrefix) {
				t.Errorf("result text %q took the fallback path, want a mapped hint", text)
			}
			if !strings.Contains(text, "(Home Assistant:") {
				t.Errorf("result text %q is missing the hint wrapper", text)
			}
		})
	}
}
