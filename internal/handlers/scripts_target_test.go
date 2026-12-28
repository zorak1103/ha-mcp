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
		args["operations"] = []any{map[string]any{"op": "add", "path": "/mode", "value": "queued"}}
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

func TestManageScript_Writes_RefuseWhenRegistryUnreadable(t *testing.T) {
	t.Parallel()
	for _, action := range []string{scriptActionUpdate, scriptActionPatch, scriptActionDelete} {
		for _, scriptID := range []string{"script.example", "first_name", "script.unknown"} {
			t.Run(action+"/"+scriptID, func(t *testing.T) {
				t.Parallel()
				client := renamedScriptsClient()
				client.getEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return nil, errors.New("connection lost")
				}
				text, isError := callManageScript(t, client, scriptWriteArgs(action, scriptID))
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

// staleCacheClient mocks a CachedClient whose cached registry list predates changes made in the Home
// Assistant UI; current is what Home Assistant returns now.
type staleCacheClient struct {
	*mockScriptClient
	current []homeassistant.EntityRegistryEntry
}

func (c *staleCacheClient) GetEntityRegistryUncached(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	return c.current, nil
}

func TestManageScript_Writes_IgnoreStaleRegistryCache(t *testing.T) {
	t.Parallel()
	stale := []homeassistant.EntityRegistryEntry{
		{EntityID: "script.x", UniqueID: "x"}, {EntityID: "script.a", UniqueID: "k"}, {EntityID: "script.old", UniqueID: "old"},
	}
	tests := []struct {
		name, scriptID, wantKey, wantErr string
		current                          []homeassistant.EntityRegistryEntry
	}{
		{name: "entity id from before the rename", scriptID: "script.x", wantErr: "belongs to script.y",
			current: []homeassistant.EntityRegistryEntry{{EntityID: "script.y", UniqueID: "x"}}},
		{name: "key of a renamed script", scriptID: "x", wantKey: "x",
			current: []homeassistant.EntityRegistryEntry{{EntityID: "script.y", UniqueID: "x"}}},
		{name: "key whose old entity id another script took", scriptID: "k", wantKey: "k",
			current: []homeassistant.EntityRegistryEntry{{EntityID: "script.b", UniqueID: "k"}, {EntityID: "script.a", UniqueID: "l"}}},
		{name: "slug another script took from the key's owner", scriptID: "x", wantErr: "ambiguous",
			current: []homeassistant.EntityRegistryEntry{{EntityID: "script.y", UniqueID: "x"}, {EntityID: "script.x", UniqueID: "old"}}},
		{name: "slug that became another script's key", scriptID: "new", wantErr: "ambiguous",
			current: []homeassistant.EntityRegistryEntry{{EntityID: "script.new", UniqueID: "old"}, {EntityID: "script.new_2", UniqueID: "new"}}},
		{name: "key that became another script's slug", scriptID: "k", wantErr: "ambiguous",
			current: []homeassistant.EntityRegistryEntry{{EntityID: "script.a", UniqueID: "k"}, {EntityID: "script.k", UniqueID: "old"}}},
	}
	for _, action := range []string{scriptActionUpdate, scriptActionPatch, scriptActionDelete} {
		for _, tt := range tests {
			t.Run(action+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				client := &staleCacheClient{current: tt.current, mockScriptClient: &mockScriptClient{
					getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return stale, nil
					},
				}}
				text, isError := callManageScript(t, client, scriptWriteArgs(action, tt.scriptID))
				if key := client.lastUpdateScriptID + client.lastDeleteScriptID; key != tt.wantKey {
					t.Errorf("written key = %q, want %q (result: %s)", key, tt.wantKey, text)
				}
				if isError != (tt.wantErr != "") || !strings.Contains(text, tt.wantErr) {
					t.Errorf("isError = %v, text = %q, want error containing %q", isError, text, tt.wantErr)
				}
			})
		}
	}
}

// A disabled script has a registry entry but no state; its id must not match another script's name.
func TestManageScript_Update_DisabledScript_NoNameSearch(t *testing.T) {
	t.Parallel()
	client := renamedScriptsClient()
	client.getEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{{EntityID: "script.name", UniqueID: "name", DisabledBy: "user"}}, nil
	}
	text, isError := callManageScript(t, client, scriptWriteArgs(scriptActionUpdate, "name"))
	if !isError || !strings.Contains(text, "disabled") || client.lastUpdateScriptID != "" {
		t.Errorf("want a refusal, wrote %q, got: %s", client.lastUpdateScriptID, text)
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

func TestManageScript_Create_RefusesExistingKey(t *testing.T) {
	t.Parallel()
	registryDown := func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return nil, errors.New("connection lost")
	}
	tests := []struct {
		name, scriptID, wantErr string
		registryFn              func(context.Context) ([]homeassistant.EntityRegistryEntry, error)
		entryErr                error
	}{
		{name: "key of a renamed script names that script", scriptID: "first_name", wantErr: "used by script.renamed"},
		{name: "existing key, registry unreadable", scriptID: "first_name", registryFn: registryDown, wantErr: "already exists in scripts.yaml"},
		{name: "stored entry unreadable", scriptID: "brand_new", entryErr: errors.New("boom"), wantErr: "boom"},
		{name: "free key", scriptID: "brand_new"},
		{name: "free key that is a renamed script's slug", scriptID: "renamed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := renamedScriptsClient()
			if tt.registryFn != nil {
				client.getEntityRegistryFn = tt.registryFn
			}
			if tt.entryErr != nil {
				client.getConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
					return nil, false, tt.entryErr
				}
			}
			var written string
			client.createScriptFn = func(_ context.Context, key string, _ homeassistant.ScriptConfig) error {
				written = key
				return nil
			}
			text, isError := callManageScript(t, client, map[string]any{
				"action": "create", "script_id": tt.scriptID, "alias": "New",
				"sequence": []any{map[string]any{"delay": 1}},
			})
			if isError != (tt.wantErr != "") || !strings.Contains(text, tt.wantErr) {
				t.Errorf("isError = %v, text = %q, want error containing %q", isError, text, tt.wantErr)
			}
			wantWritten := tt.scriptID
			if tt.wantErr != "" {
				wantWritten = ""
			}
			if written != wantWritten {
				t.Errorf("written key = %q, want %q", written, wantWritten)
			}
		})
	}
}

// TestManageScript_Create_ReportsRegistryEntityID pins issue #568: create waits for the script whose
// registry unique_id is the new key, not for whatever script holds script.<script_id>.
func TestManageScript_Create_ReportsRegistryEntityID(t *testing.T) {
	t.Parallel()
	const pending = "Home Assistant has not loaded it yet"
	other := homeassistant.EntityRegistryEntry{EntityID: "script.renamed", UniqueID: "first_name", Platform: "script"}
	foreign := homeassistant.EntityRegistryEntry{EntityID: "light.x", UniqueID: "renamed", Platform: "hue"}
	suffixed := homeassistant.EntityRegistryEntry{EntityID: "script.renamed_2", UniqueID: "renamed", Platform: "script"}
	own := homeassistant.EntityRegistryEntry{EntityID: "script.renamed", UniqueID: "renamed", Platform: "script"}

	tests := []struct {
		name          string
		after         []homeassistant.EntityRegistryEntry // the registry once Home Assistant reloaded
		registryErr   error
		missingState  string
		want, notWant []string
	}{
		{
			name: "slug taken by a renamed script", after: []homeassistant.EntityRegistryEntry{other, foreign, suffixed},
			want: []string{"created successfully", "entity_id: script.renamed_2"}, notWant: []string{"warning"},
		},
		{
			name: "slug free", after: []homeassistant.EntityRegistryEntry{foreign, own},
			want: []string{"created successfully"}, notWant: []string{"warning", "entity_id"},
		},
		{
			name: "never registered", after: []homeassistant.EntityRegistryEntry{other, foreign},
			want: []string{"created successfully", pending, "may differ from script.renamed"},
		},
		{
			name: "registered but without a state", after: []homeassistant.EntityRegistryEntry{other, suffixed},
			missingState: "script.renamed_2",
			want:         []string{"entity_id: script.renamed_2", pending}, notWant: []string{"may differ"},
		},
		{
			name: "registry unreadable", registryErr: errors.New("connection lost"),
			want: []string{"created successfully", "warning", "may differ from script.renamed"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			reads := 0
			client := &mockScriptClient{getConfigFileEntryFn: freeConfigFileKey}
			client.getEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				reads++
				if tt.registryErr != nil {
					return nil, tt.registryErr
				}
				if reads == 1 { // Home Assistant has not reloaded yet
					return []homeassistant.EntityRegistryEntry{other}, nil
				}
				return tt.after, nil
			}
			client.getStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				if entityID == tt.missingState {
					return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
				}
				return &homeassistant.Entity{EntityID: entityID, State: "off"}, nil
			}
			text, isError := callManageScript(t, client, map[string]any{
				"action": "create", "script_id": "renamed", "alias": "New",
				"sequence": []any{map[string]any{"delay": 1}},
			})
			if isError {
				t.Fatalf("unexpected error result: %s", text)
			}
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("text = %q, want it to contain %q", text, want)
				}
			}
			for _, notWant := range tt.notWant {
				if strings.Contains(text, notWant) {
					t.Errorf("text = %q, must not contain %q", text, notWant)
				}
			}
		})
	}
}

func TestManageScript_Execute_ResolvesAndChecksScript(t *testing.T) {
	t.Parallel()
	state := func(value string, err error) func(context.Context, string) (*homeassistant.Entity, error) {
		return func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			if err != nil {
				return nil, err
			}
			return &homeassistant.Entity{EntityID: entityID, State: value}, nil
		}
	}
	notFound := state("", fmt.Errorf("%w: script", homeassistant.ErrEntityNotFound))
	tests := []struct {
		name, scriptID, wantEntity, wantErr string
		stateFn                             func(context.Context, string) (*homeassistant.Entity, error)
		registryErr                         error
	}{
		{name: "entity id", scriptID: "script.example", wantEntity: "script.example"},
		{name: "bare slug", scriptID: "renamed", wantEntity: "script.renamed"},
		{name: "key of a renamed script", scriptID: "first_name", wantEntity: "script.renamed"},
		{name: "already running script", scriptID: "renamed", stateFn: state("on", nil), wantEntity: "script.renamed"},
		{name: "bare name of two scripts", scriptID: "example", wantErr: "ambiguous"},
		{name: "old entity id of a renamed script", scriptID: "script.first_name", wantErr: "script.renamed"},
		{name: "unknown script", scriptID: "typo", stateFn: notFound, wantErr: "script.typo does not exist"},
		{name: "registered but not loaded", scriptID: "renamed", stateFn: notFound, wantErr: "disabled"},
		{name: "unavailable script", scriptID: "renamed", stateFn: state("unavailable", nil), wantErr: "unavailable"},
		{name: "state unreadable", scriptID: "renamed", stateFn: state("", errors.New("timeout")), wantErr: "timeout"},
		{name: "registry unreadable", scriptID: "renamed", registryErr: errors.New("connection lost"), wantErr: "connection lost"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := renamedScriptsClient()
			client.getStateFn = tt.stateFn
			if tt.registryErr != nil {
				client.getEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return nil, tt.registryErr
				}
			}
			text, isError := callManageScript(t, client, map[string]any{"action": "execute", "script_id": tt.scriptID})
			gotEntity, _ := client.lastServiceData["entity_id"].(string)
			if gotEntity != tt.wantEntity {
				t.Errorf("executed %q, want %q (result: %s)", gotEntity, tt.wantEntity, text)
			}
			if isError != (tt.wantErr != "") || !strings.Contains(text, tt.wantErr) {
				t.Errorf("isError = %v, text = %q, want error containing %q", isError, text, tt.wantErr)
			}
		})
	}
}
