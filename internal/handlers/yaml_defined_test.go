package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestStoredEntryGuardError_EntryExists_Proceeds(t *testing.T) {
	entry := storedEntry{Raw: json.RawMessage("{}"), Found: true}

	result := storedEntryGuardError(context.Background(), &UniversalMockClient{}, entry, "script", "update", "example_toggle", "script.example_toggle", "example_toggle")
	if result != nil {
		t.Fatalf("expected nil (proceed) when the stored entry exists, got: %s", result.Content[0].Text)
	}
}

func TestStoredEntryGuardError_EntryMissing_Refuses(t *testing.T) {
	result := storedEntryGuardError(context.Background(), &UniversalMockClient{}, storedEntry{}, "script", "update", "example_toggle", "script.example_toggle", "example_toggle")
	if result == nil {
		t.Fatal("expected a refusal when the stored entry is missing")
	}
	assertContainsAll(t, result.Content[0].Text, []string{
		"example_toggle",
		"script.example_toggle",
		"scripts.yaml",
		"script.example_toggle_2",
		"script.reload",
	})
}

// TestStoredEntryGuardError_ReadFails_Refuses pins the fail-closed rule for automation and
// script writes: a failed stored-entry read could hide a blueprint reference, so the write is
// refused and names the read error.
func TestStoredEntryGuardError_ReadFails_Refuses(t *testing.T) {
	entry := storedEntry{Err: errors.New("connection reset")}

	result := storedEntryGuardError(context.Background(), &UniversalMockClient{}, entry, "automation", "patch", "morning_routine", "automation.morning_routine", "morning_routine")
	if result == nil || !result.IsError {
		t.Fatal("expected a refusal when the stored-entry read fails")
	}
	assertContainsAll(t, result.Content[0].Text, []string{
		"could not read the stored automation config",
		"connection reset",
		"nothing was written",
	})
}

// TestConfigWriteGuardError_ReadFails_Proceeds pins that scenes keep the old guard: a failed
// config-file read lets the write proceed.
func TestConfigWriteGuardError_ReadFails_Proceeds(t *testing.T) {
	client := &UniversalMockClient{
		GetConfigFileEntryFn: func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, errors.New("connection reset")
		},
	}

	result := configWriteGuardError(context.Background(), client, "scene", "patch", "evening", "scene.evening", "evening")
	if result != nil {
		t.Fatalf("expected nil (graceful degradation) when the config-file read itself fails, got: %s", result.Content[0].Text)
	}
}

func TestConfigWriteGuardError_EntryMissing_Refuses(t *testing.T) {
	client := &UniversalMockClient{
		GetConfigFileEntryFn: func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		},
	}

	result := configWriteGuardError(context.Background(), client, "scene", "update", "evening", "scene.evening", "evening")
	if result == nil {
		t.Fatal("expected a refusal when the read confirms the entry is missing")
	}
	assertContainsAll(t, result.Content[0].Text, []string{"evening", "scene.evening", "scenes.yaml", "scene.reload"})
}

func TestStoredEntryGuardError_UsesActionInMessage(t *testing.T) {
	client := &UniversalMockClient{}

	updateResult := storedEntryGuardError(context.Background(), client, storedEntry{}, "script", "update", "x", "script.x", "x")
	patchResult := storedEntryGuardError(context.Background(), client, storedEntry{}, "script", "patch", "x", "script.x", "x")

	assertContainsAll(t, updateResult.Content[0].Text, []string{"cannot update"})
	assertContainsAll(t, patchResult.Content[0].Text, []string{"cannot patch"})
}

func TestStoredEntryGuardError_PatchMessage_MentionsDryRun(t *testing.T) {
	result := storedEntryGuardError(context.Background(), &UniversalMockClient{}, storedEntry{}, "automation", "patch", "x", "automation.x", "x")
	if !strings.Contains(result.Content[0].Text, "dry_run") {
		t.Errorf("expected the patch refusal to point at dry_run for previewing the intended result, got: %s", result.Content[0].Text)
	}
}

func TestStoredEntryGuardError_DomainSpecificFileNames(t *testing.T) {
	tests := []struct {
		domain   string
		wantFile string
	}{
		{"automation", "automations.yaml"},
		{"script", "scripts.yaml"},
	}
	for _, tt := range tests {
		result := storedEntryGuardError(context.Background(), &UniversalMockClient{}, storedEntry{}, tt.domain, "update", "x", tt.domain+".x", "x")
		if !strings.Contains(result.Content[0].Text, tt.wantFile) {
			t.Errorf("domain %q: expected refusal to name %q, got: %s", tt.domain, tt.wantFile, result.Content[0].Text)
		}
	}
}

func TestConfigWriteGuardError_ProbeReceivesDomainAndConfigID(t *testing.T) {
	var gotDomain, gotConfigID string
	client := &UniversalMockClient{
		GetConfigFileEntryFn: func(_ context.Context, domain, configID string) (json.RawMessage, bool, error) {
			gotDomain, gotConfigID = domain, configID
			return json.RawMessage("{}"), true, nil
		},
	}

	configWriteGuardError(context.Background(), client, "scene", "update", "evening (display)", "scene.evening", "evening_actual_id")

	if gotDomain != "scene" {
		t.Errorf("expected probe domain %q, got %q", "scene", gotDomain)
	}
	if gotConfigID != "evening_actual_id" {
		t.Errorf("expected the probe to receive the exact id the write will target, not the display id, got %q", gotConfigID)
	}
}
