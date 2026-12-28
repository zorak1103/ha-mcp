package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// errCodeInvalidFormat is Home Assistant's rejection code for a malformed command argument, here
// an alias passed as entity id.
const errCodeInvalidFormat = "invalid_format"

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
// key, unless a script owns that key. A failed registry read is an error, never a guess.
// An input that names nothing (an alias) resolves to its slug form, which no script has.
//
// Only the single-entry read is never cached; the list can predate a rename. So the key always
// comes from the entry, and a list that contradicts it is an error.
func resolveScriptTarget(ctx context.Context, client homeassistant.Client, scriptID string) (scriptTarget, error) {
	entityID, _ := normalizeScriptID(scriptID)
	byKey := false
	if entityID != scriptID {
		owner, err := scriptEntityOfBareID(ctx, client, scriptID)
		if err != nil {
			return scriptTarget{}, err
		}
		byKey = owner != entityID
		entityID = owner
	}

	entry, err := client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil && !isUnregisteredEntityError(err) {
		return scriptTarget{}, fmt.Errorf("reading the scripts.yaml key of %s from the entity registry: %w", entityID, err)
	}
	// Home Assistant lowercases the requested id: an entry of another spelling is no exact match.
	registered := err == nil && entry != nil && entry.UniqueID != "" && entry.EntityID == entityID
	if byKey && (!registered || entry.UniqueID != scriptID) {
		return scriptTarget{}, fmt.Errorf("%s no longer has the scripts.yaml key %q (it was renamed or removed) - use the current entity_id",
			entityID, scriptID)
	}
	if registered {
		if entityID != scriptID && entry.UniqueID != scriptID {
			err = checkBareIDIsNoKey(ctx, client, scriptID, entityID)
		}
		if err != nil {
			return scriptTarget{}, err
		}
		return scriptTarget{EntityID: entityID, ConfigID: entry.UniqueID, Registered: true}, nil
	}
	return unregisteredScriptTarget(ctx, client, entityID)
}

// unregisteredScriptTarget is resolveScriptTarget for an entity without a registry entry: its slug
// is the key, unless the registry list knows a script with that key.
func unregisteredScriptTarget(ctx context.Context, client homeassistant.Client, entityID string) (scriptTarget, error) {
	_, slug := normalizeScriptID(entityID)
	registry, err := client.GetEntityRegistry(ctx)
	if err != nil {
		return scriptTarget{}, fmt.Errorf("checking the scripts.yaml key %q in the entity registry: %w", slug, err)
	}
	switch owner := scriptEntityByKey(registry, slug); owner {
	case "":
		return scriptTarget{EntityID: entityID, ConfigID: slug}, nil
	case entityID:
		return scriptTarget{}, fmt.Errorf("%s is no longer in the entity registry (it was renamed or removed) - use the current entity_id", entityID)
	default:
		return scriptTarget{}, fmt.Errorf("%s is not in the entity registry, and the scripts.yaml key %q belongs to %s - use that entity_id if you mean it",
			entityID, slug, owner)
	}
}

// checkBareIDIsNoKey refuses bareID, the slug of the renamed script entityID, when it is also a
// key in scripts.yaml. That read is current, while the list scriptEntityOfBareID used may predate
// the other script.
func checkBareIDIsNoKey(ctx context.Context, client homeassistant.Client, bareID, entityID string) error {
	entry := fetchStoredEntry(ctx, client, scriptDomain, bareID)
	if entry.Err != nil {
		return fmt.Errorf("checking whether %q is also a scripts.yaml key: %w", bareID, entry.Err)
	}
	if entry.Found {
		return fmt.Errorf("script identifier %q is ambiguous: it is the entity %s and the scripts.yaml key of another script - use the exact entity_id",
			bareID, entityID)
	}
	return nil
}

// scriptEntityOfBareID returns the entity id a script_id without "script." prefix names: the
// script with that key, else the entity with that slug (which need not exist).
func scriptEntityOfBareID(ctx context.Context, client homeassistant.Client, bareID string) (string, error) {
	registry, err := client.GetEntityRegistry(ctx)
	if err != nil {
		return "", fmt.Errorf("looking up script %q in the entity registry: %w", bareID, err)
	}
	named, _ := normalizeScriptID(bareID)
	owner := scriptEntityByKey(registry, bareID)
	if owner == "" || owner == named {
		return named, nil
	}
	for i := range registry {
		if registry[i].EntityID == named {
			return "", fmt.Errorf("script identifier %q is ambiguous: it is the entity %s and the scripts.yaml key of %s - use the exact entity_id",
				bareID, named, owner)
		}
	}
	return owner, nil
}

// scriptEntityByKey returns the entity id of the script whose scripts.yaml key is key, or "".
func scriptEntityByKey(registry []homeassistant.EntityRegistryEntry, key string) string {
	for i := range registry {
		if registry[i].UniqueID == key && strings.HasPrefix(registry[i].EntityID, "script.") {
			return registry[i].EntityID
		}
	}
	return ""
}

// isUnregisteredEntityError reports whether a registry entry lookup failed because no such entity
// is registered, including an input that is no valid entity id at all.
func isUnregisteredEntityError(err error) bool {
	var rejected *homeassistant.CommandRejectedError
	if errors.As(err, &rejected) && rejected.Code == errCodeInvalidFormat {
		return true
	}
	return isNotFoundError(err)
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
