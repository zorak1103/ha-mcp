package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// renamedScriptsClient mocks the registry of issue #556: script.example was renamed and has the
// scripts.yaml key old_name, while the key example belongs to script.example_2. script.renamed
// (key first_name) collides with nothing. scripts.yaml holds exactly these three keys.
func renamedScriptsClient() *mockScriptClient {
	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.old_name", UniqueID: "first_name", Platform: "hue"},
		{EntityID: "script.example", UniqueID: "old_name", Platform: "script"},
		{EntityID: "script.example_2", UniqueID: "example", Platform: "script"},
		{EntityID: "script.renamed", UniqueID: "first_name", Platform: "script"},
	}
	client := &mockScriptClient{
		getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return entries, nil
		},
		getEntityRegistryEntryFn: registryEntryByID(entries...),
	}
	client.listScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
		var scripts []homeassistant.Entity
		for _, e := range entries {
			if strings.HasPrefix(e.EntityID, "script.") {
				scripts = append(scripts, homeassistant.Entity{
					EntityID: e.EntityID, State: "off",
					Attributes: map[string]any{"friendly_name": "Name of " + e.EntityID},
				})
			}
		}
		return scripts, nil
	}
	client.getScriptFn = func(_ context.Context, id string) (*homeassistant.Script, error) {
		entityID, _ := normalizeScriptID(id)
		for _, e := range entries {
			if e.EntityID == entityID {
				return &homeassistant.Script{
					EntityID: entityID,
					Config: &homeassistant.ScriptConfig{
						Alias:    "Alias",
						Mode:     "single",
						Sequence: []any{map[string]any{"action": "light.turn_on"}},
					},
				}, nil
			}
		}
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	client.getScriptConfigFn = func(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
		script, err := client.getScriptFn(ctx, entityID)
		if err != nil {
			return nil, err
		}
		return script.Config, nil
	}
	client.getConfigFileEntryFn = func(_ context.Context, _, key string) (json.RawMessage, bool, error) {
		switch key {
		case "old_name", "example", "first_name":
			return json.RawMessage("{}"), true, nil
		}
		return nil, false, nil
	}
	return client
}

func callManageScript(t *testing.T, client homeassistant.Client, args map[string]any) (text string, isError bool) {
	t.Helper()
	result, err := NewScriptHandlers().handleManageScript(fastAutomationCtx(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return result.Content[0].Text, result.IsError
}

func scriptWriteArgs(action, scriptID string) map[string]any {
	args := map[string]any{"action": action, "script_id": scriptID}
	switch action {
	case scriptActionUpdate:
		args["alias"] = "Changed"
	case scriptActionPatch:
		args["operations"] = []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}}
	}
	return args
}

func TestManageScript_Writes_UseRegistryKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, scriptID, wantKey, wantErr string
	}{
		{name: "entity id whose slug is another script's key", scriptID: "script.example", wantKey: "old_name"},
		{name: "entity id of the colliding script", scriptID: "script.example_2", wantKey: "example"},
		{name: "renamed entity id", scriptID: "script.renamed", wantKey: "first_name"},
		{name: "bare slug of a renamed entity", scriptID: "renamed", wantKey: "first_name"},
		{name: "bare key of a renamed entity", scriptID: "first_name", wantKey: "first_name"},
		{name: "bare name of two scripts", scriptID: "example", wantErr: "ambiguous"},
		{name: "missing entity whose slug is another script's key", scriptID: "script.first_name", wantErr: "script.renamed"},
	}
	for _, action := range []string{scriptActionUpdate, scriptActionPatch, scriptActionDelete} {
		for _, tt := range tests {
			t.Run(action+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				client := renamedScriptsClient()
				text, isError := callManageScript(t, client, scriptWriteArgs(action, tt.scriptID))

				gotKey := client.lastUpdateScriptID + client.lastDeleteScriptID
				if gotKey != tt.wantKey {
					t.Errorf("written key = %q, want %q (result: %s)", gotKey, tt.wantKey, text)
				}
				if isError != (tt.wantErr != "") || !strings.Contains(text, tt.wantErr) {
					t.Errorf("isError = %v, text = %q, want error containing %q", isError, text, tt.wantErr)
				}
			})
		}
	}
}

func TestManageScript_Writes_ByFriendlyName_UseRegistryKey(t *testing.T) {
	t.Parallel()
	client := renamedScriptsClient()
	text, isError := callManageScript(t, client, scriptWriteArgs(scriptActionUpdate, "Name of script.renamed"))
	if isError || client.lastUpdateScriptID != "first_name" {
		t.Errorf("written key = %q, want first_name (result: %s)", client.lastUpdateScriptID, text)
	}
}

// Home Assistant rejects a lookup by alias as an invalid entity id; that must not end the alias search.
func TestManageScript_Update_AliasWithInvalidEntityIDFormat(t *testing.T) {
	t.Parallel()
	client := renamedScriptsClient()
	lookup := client.getEntityRegistryEntryFn
	client.getEntityRegistryEntryFn = func(ctx context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
		if strings.Contains(entityID, " ") {
			return nil, &homeassistant.CommandRejectedError{Code: "invalid_format", Message: "invalid entity ID"}
		}
		return lookup(ctx, entityID)
	}
	text, isError := callManageScript(t, client, scriptWriteArgs(scriptActionUpdate, "Name of script.renamed"))
	if isError || client.lastUpdateScriptID != "first_name" {
		t.Errorf("written key = %q, want first_name (result: %s)", client.lastUpdateScriptID, text)
	}
}

func TestManageScript_Writes_RefuseWhenRegistryUnreadable(t *testing.T) {
	t.Parallel()
	failList := func(c *mockScriptClient) {
		c.getEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return nil, errors.New("connection lost")
		}
	}
	failEntry := func(c *mockScriptClient) {
		c.getEntityRegistryEntryFn = func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
			return nil, errors.New("connection lost")
		}
	}
	tests := []struct {
		name, scriptID string
		breakClient    func(*mockScriptClient)
	}{
		{"entry lookup fails", "script.example", failEntry},
		{"list fails for a bare id", "example", failList},
		{"list fails for an unregistered entity", "script.unknown", failList},
		{"scripts.yaml read fails for a bare slug", "renamed", func(c *mockScriptClient) {
			c.getConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
				return nil, false, errors.New("connection lost")
			}
		}},
	}
	for _, action := range []string{scriptActionUpdate, scriptActionPatch, scriptActionDelete} {
		for _, tt := range tests {
			t.Run(action+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				client := renamedScriptsClient()
				tt.breakClient(client)
				text, isError := callManageScript(t, client, scriptWriteArgs(action, tt.scriptID))
				if !isError || !strings.Contains(text, "connection lost") {
					t.Errorf("want the registry error, got isError=%v: %s", isError, text)
				}
				if key := client.lastUpdateScriptID + client.lastDeleteScriptID; key != "" {
					t.Errorf("nothing must be written, wrote %q", key)
				}
			})
		}
	}
}

// With the registry cache on, the list can predate a rename made in the Home Assistant UI; the
// single-entry read is current.
func TestManageScript_Writes_StaleRegistryList(t *testing.T) {
	t.Parallel()
	stale := []homeassistant.EntityRegistryEntry{{EntityID: "script.x", UniqueID: "x"}, {EntityID: "script.a", UniqueID: "k"}}
	const gone, ambiguous = "renamed or removed", "ambiguous"
	tests := []struct {
		name, scriptID, wantErr string
		current                 []homeassistant.EntityRegistryEntry
	}{
		{"old entity id", "script.x", gone, []homeassistant.EntityRegistryEntry{{EntityID: "script.y", UniqueID: "x"}}},
		{"old entity id, bare", "x", gone, []homeassistant.EntityRegistryEntry{{EntityID: "script.y", UniqueID: "x"}}},
		{"key whose entity id another script took", "k", gone, []homeassistant.EntityRegistryEntry{
			{EntityID: "script.b", UniqueID: "k"}, {EntityID: "script.a", UniqueID: "l"}}},
		{"key whose entity id is gone", "k", gone, []homeassistant.EntityRegistryEntry{{EntityID: "script.b", UniqueID: "k"}}},
		{"slug another script took from the key's owner", "x", ambiguous, []homeassistant.EntityRegistryEntry{
			{EntityID: "script.y", UniqueID: "x"}, {EntityID: "script.x", UniqueID: "old"}}},
		{"slug whose key a script unknown to the list has", "new", ambiguous, []homeassistant.EntityRegistryEntry{
			{EntityID: "script.new", UniqueID: "old"}, {EntityID: "script.new_2", UniqueID: "new"}}},
	}
	for _, action := range []string{scriptActionUpdate, scriptActionPatch, scriptActionDelete} {
		for _, tt := range tests {
			t.Run(action+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				client := &mockScriptClient{
					getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return stale, nil
					},
					getEntityRegistryEntryFn: registryEntryByID(tt.current...),
				}
				text, isError := callManageScript(t, client, scriptWriteArgs(action, tt.scriptID))
				if !isError || !strings.Contains(text, tt.wantErr) {
					t.Errorf("want a refusal, got isError=%v: %s", isError, text)
				}
				if key := client.lastUpdateScriptID + client.lastDeleteScriptID; key != "" {
					t.Errorf("nothing must be written, wrote %q", key)
				}
			})
		}
	}
}

// A disabled script has a registry entry but no state; its id must not match another script's name.
func TestManageScript_Update_DisabledScript_NoNameSearch(t *testing.T) {
	t.Parallel()
	client := renamedScriptsClient()
	client.getEntityRegistryEntryFn = registryEntryByID(homeassistant.EntityRegistryEntry{
		EntityID: "script.name", UniqueID: "name", DisabledBy: "user",
	})
	text, isError := callManageScript(t, client, scriptWriteArgs(scriptActionUpdate, "name"))
	if !isError || !strings.Contains(text, "disabled") || client.lastUpdateScriptID != "" {
		t.Errorf("want a refusal, wrote %q, got: %s", client.lastUpdateScriptID, text)
	}
}

// Home Assistant lowercases the id of an entry lookup; delete matches no names, so "Example" is
// not script.example.
func TestManageScript_Delete_OtherSpellingIsNoMatch(t *testing.T) {
	t.Parallel()
	client := renamedScriptsClient()
	client.getEntityRegistryEntryFn = func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
		return &homeassistant.EntityRegistryEntry{EntityID: "script.example", UniqueID: "old_name"}, nil
	}
	callManageScript(t, client, scriptWriteArgs(scriptActionDelete, "Example"))
	if client.lastDeleteScriptID == "old_name" {
		t.Error("deleted script.example for the input \"Example\"")
	}
}

func TestManageScript_Get_RenamedScript(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, scriptID, wantEntity, wantKey string
	}{
		{"entity id", "script.example", "script.example", "old_name"},
		{"bare key", "first_name", "script.renamed", "first_name"},
		{"ambiguous bare name prefers the entity", "example", "script.example", "old_name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := renamedScriptsClient()
			var gotKey string
			client.getConfigFileEntryFn = func(_ context.Context, _, key string) (json.RawMessage, bool, error) {
				gotKey = key
				return nil, false, nil
			}
			text, isError := callManageScript(t, client, map[string]any{"action": "get", "script_id": tt.scriptID, "format": "json"})
			if isError || !strings.Contains(text, `"`+tt.wantEntity+`"`) {
				t.Errorf("want %s, got isError=%v: %s", tt.wantEntity, isError, text)
			}
			if gotKey != tt.wantKey {
				t.Errorf("stored entry read with key %q, want %q", gotKey, tt.wantKey)
			}
		})
	}
}

func TestManageScript_PatchDryRun_NamesRefusal(t *testing.T) {
	t.Parallel()
	const note = "a real run would be refused"
	tests := []struct {
		name  string
		value string
		found bool
		err   error
		want  string
	}{
		{name: "stored entry present", value: "queued", found: true},
		{name: "not in scripts.yaml", value: "queued", want: "not present in scripts.yaml"},
		{name: "stored entry unreadable", value: "queued", err: errors.New("boom"), want: "boom"},
		{name: "no-op patch is not refused", value: "single"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := renamedScriptsClient()
			client.getConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
				return json.RawMessage("{}"), tt.found, tt.err
			}
			args := map[string]any{
				"action": "patch", "script_id": "script.renamed", "dry_run": true,
				"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": tt.value}},
			}
			text, isError := callManageScript(t, client, args)
			if isError || !strings.Contains(text, "Dry-run result") {
				t.Fatalf("want a preview, got isError=%v: %s", isError, text)
			}
			if got := strings.Contains(text, note); got != (tt.want != "") || !strings.Contains(text, tt.want) {
				t.Errorf("refusal note = %v, want %q in: %s", got, tt.want, text)
			}
		})
	}
}
