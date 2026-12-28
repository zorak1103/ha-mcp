package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// scriptTarget is the script a script_id names.
type scriptTarget struct {
	EntityID string
	ConfigID string // the key in scripts.yaml
	// Registered is true when ConfigID comes from the entity's registry entry; otherwise it is
	// the slug of EntityID, which may name no script at all.
	Registered bool
}

// resolveScriptTarget maps a script_id to the script's entity id and its key in scripts.yaml. The
// key is the unique_id of the entity registry entry; the slug of the entity id equals it only
// until the entity is renamed, and can then be the key of another script.
//
// "script.x" always names the entity. A bare "x" is an entity slug or a key and is refused when
// the two readings name different scripts. For an entity without a registry entry the slug is the
// key, unless another script owns that key. A failed registry read is an error, never a guess.
// An input that names nothing (an alias) resolves to its slug form, which no script has.
//
// Everything is decided on one uncached registry snapshot. Do not mix in the cached registry or
// further reads: they can disagree after a rename, and the write then hits another script.
func resolveScriptTarget(ctx context.Context, client homeassistant.Client, scriptID string) (scriptTarget, error) {
	registry, err := uncachedEntityRegistry(ctx, client)
	if err != nil {
		return scriptTarget{}, fmt.Errorf("looking up script %q in the entity registry: %w", scriptID, err)
	}
	return matchScriptTarget(registry, scriptID)
}

// matchScriptTarget is resolveScriptTarget's decision on a registry snapshot.
func matchScriptTarget(registry []homeassistant.EntityRegistryEntry, scriptID string) (scriptTarget, error) {
	entityID, slug := normalizeScriptID(scriptID)
	var key, keyOwner string // the key of entityID; the script whose key is slug
	for i := range registry {
		entry := &registry[i]
		if !strings.HasPrefix(entry.EntityID, "script.") {
			continue
		}
		if entry.EntityID == entityID {
			key = entry.UniqueID
		}
		if entry.UniqueID == slug {
			keyOwner = entry.EntityID
		}
	}

	bare := entityID != scriptID
	slugIsForeignKey := keyOwner != "" && keyOwner != entityID
	switch {
	case slugIsForeignKey && bare && key != "":
		return scriptTarget{}, fmt.Errorf("script identifier %q is ambiguous: it is the entity %s and the scripts.yaml key of %s - use the exact entity_id",
			scriptID, entityID, keyOwner)
	case slugIsForeignKey && bare:
		return scriptTarget{EntityID: keyOwner, ConfigID: slug, Registered: true}, nil
	case key != "":
		return scriptTarget{EntityID: entityID, ConfigID: key, Registered: true}, nil
	case slugIsForeignKey:
		return scriptTarget{}, fmt.Errorf("%s is not in the entity registry, and the scripts.yaml key %q belongs to %s - use that entity_id if you mean it",
			entityID, slug, keyOwner)
	default:
		return scriptTarget{EntityID: entityID, ConfigID: slug}, nil
	}
}

// existingScriptKeyError refuses a create whose key is already in scripts.yaml: Home Assistant's
// config write is a full replace, so it would overwrite that script. A failed read refuses too.
// Returns nil when the key is free.
func existingScriptKeyError(ctx context.Context, client homeassistant.Client, key string) *mcp.ToolsCallResult {
	entry := fetchStoredEntry(ctx, client, scriptDomain, key)
	fileName := configFileName(scriptDomain)
	if entry.Err != nil {
		return errorResult(fmt.Sprintf("Error creating script: could not check whether the key %q already exists in %s: %v - nothing was written",
			key, fileName, entry.Err))
	}
	if !entry.Found {
		return nil
	}
	// The entity id only helps the caller; the refusal stands without it.
	usedBy := ""
	if registry, err := uncachedEntityRegistry(ctx, client); err == nil {
		if owner := scriptKeyOwner(registry, key); owner != "" {
			usedBy = " and is used by " + owner
		}
	}
	return errorResult(fmt.Sprintf("Error creating script: the key %q already exists in %s%s - nothing was written. Use another script_id, or the update action to change the existing script",
		key, fileName, usedBy))
}

// scriptKeyOwner returns the entity id of the script whose scripts.yaml key is key, or "".
func scriptKeyOwner(registry []homeassistant.EntityRegistryEntry, key string) string {
	for i := range registry {
		if registry[i].UniqueID == key && strings.HasPrefix(registry[i].EntityID, "script.") {
			return registry[i].EntityID
		}
	}
	return ""
}

// waitForCreatedScript polls (bounded by postWritePollerConfig and ctx) until the script whose
// scripts.yaml key is key is registered and has a state. Home Assistant appends a suffix to the
// entity id when script.<key> is taken, so only the registry names the new script. entityID is ""
// when it was never registered. Read errors mean "keep polling".
func waitForCreatedScript(ctx context.Context, client homeassistant.Client, key string) (entityID string, appeared bool) {
	appeared = pollUntil(ctx, postWritePollerConfig(ctx), func(pollCtx context.Context) bool {
		if entityID == "" {
			registry, err := uncachedEntityRegistry(pollCtx, client)
			if err != nil {
				return false
			}
			if entityID = scriptKeyOwner(registry, key); entityID == "" {
				return false
			}
		}
		state, err := client.GetState(pollCtx, entityID)
		return err == nil && state != nil
	})
	return entityID, appeared
}

// scriptCreatedMessage is the result text of a create. It names entityID, the script's registry
// entity id ("" when unknown), when that is not script.<key>.
func scriptCreatedMessage(key, entityID string, appeared bool) string {
	expected, _ := normalizeScriptID(key)
	msg := fmt.Sprintf("Script '%s' created successfully", key)
	if entityID != "" && entityID != expected {
		msg += fmt.Sprintf(" (entity_id: %s, not %s)", entityID, expected)
	}
	if appeared {
		return msg
	}
	msg += " (warning: script entity not yet visible, Home Assistant has not loaded it yet"
	if entityID == "" {
		msg += "; its entity_id may differ from " + expected
	}
	return msg + ")"
}

// resolveScriptForExecute resolves scriptID to the entity id of a script that can run. Home
// Assistant accepts script.turn_on for a missing or unavailable entity without an error and runs
// nothing, so both are refused here.
func resolveScriptForExecute(ctx context.Context, client homeassistant.Client, scriptID string) (string, error) {
	target, err := resolveScriptTarget(ctx, client, scriptID)
	if err != nil {
		return "", err
	}
	state, err := client.GetState(ctx, target.EntityID)
	switch {
	case errors.Is(err, homeassistant.ErrEntityNotFound) && target.Registered:
		return "", fmt.Errorf("%s is registered but not loaded (it may be disabled)", target.EntityID)
	case errors.Is(err, homeassistant.ErrEntityNotFound):
		return "", fmt.Errorf("%s does not exist; use the list action to find script IDs", target.EntityID)
	case err != nil:
		return "", fmt.Errorf("checking %s: %w", target.EntityID, err)
	case state.State == stateUnavailable:
		return "", fmt.Errorf("%s is unavailable; Home Assistant could not load its config, or the script no longer exists", target.EntityID)
	}
	return target.EntityID, nil
}

// uncachedEntityRegistry reads the entity registry past the cache when client has one (an optional
// capability of CachedClient): a rename in the Home Assistant UI does not invalidate the cache.
func uncachedEntityRegistry(ctx context.Context, client homeassistant.Client) ([]homeassistant.EntityRegistryEntry, error) {
	if c, ok := client.(interface {
		GetEntityRegistryUncached(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error)
	}); ok {
		return c.GetEntityRegistryUncached(ctx)
	}
	return client.GetEntityRegistry(ctx)
}

// resolveScriptForGet is resolveScriptTarget for reads, which must not fail on it: an ambiguous
// bare id names the entity, and configID is empty when the key cannot be determined.
func resolveScriptForGet(ctx context.Context, client homeassistant.Client, scriptID string) (entityID, configID string) {
	if target, err := resolveScriptTarget(ctx, client, scriptID); err == nil {
		return target.EntityID, target.ConfigID
	}
	named, _ := normalizeScriptID(scriptID)
	if target, err := resolveScriptTarget(ctx, client, named); err == nil {
		return named, target.ConfigID
	}
	return named, ""
}

// appendDryRunRefusal adds a note to a dry-run preview when storedEntryGuardError would refuse the
// real write because of the stored entry.
func appendDryRunRefusal(result *mcp.ToolsCallResult, entry storedEntry, entityID, configID string) {
	if result.IsError {
		return
	}
	var reason string
	switch {
	case entry.Err != nil:
		reason = fmt.Sprintf("the stored config of %s (id %q) could not be read: %v", entityID, configID, entry.Err)
	case !entry.Found:
		reason = fmt.Sprintf("%s (id %q) is not present in %s, so its source file must be edited by hand",
			entityID, configID, configFileName(scriptDomain))
	default:
		return
	}
	result.Content[0].Text += fmt.Sprintf("Note: a real run would be refused: %s\n", reason)
}
