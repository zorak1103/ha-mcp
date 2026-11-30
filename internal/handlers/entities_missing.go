package handlers

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// registryOnlyEntity is an entity get_state could not find in the state
// machine but that is in the entity registry (typically a disabled entity,
// which HA keeps no state for). Field names mirror EntityRegistryEntry.
type registryOnlyEntity struct {
	EntityID   string `json:"entity_id"`
	Platform   string `json:"platform,omitempty"`
	DisabledBy string `json:"disabled_by,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
}

// lookupRegistryOnly returns the entity registry entries of the given entity
// IDs that have no state, keyed by entity ID. IDs are de-duplicated first; one
// unique ID uses a single-entry lookup, more use one registry list (P1, D1). An
// entry with an empty EntityID counts as a miss. Any registry error is logged
// at debug level and yields nil, so the caller keeps its "not found" text.
func lookupRegistryOnly(ctx context.Context, client homeassistant.Client, ids []string) map[string]homeassistant.EntityRegistryEntry {
	wanted := make(map[string]struct{}, len(ids))
	var unique []string
	for _, id := range ids {
		if _, seen := wanted[id]; seen {
			continue
		}
		wanted[id] = struct{}{}
		unique = append(unique, id)
	}

	switch len(unique) {
	case 0:
		return nil
	case 1:
		entry, err := client.GetEntityRegistryEntry(ctx, unique[0])
		if err != nil {
			slog.DebugContext(ctx, "get_state registry entry lookup failed", attrEntityID, unique[0], "error", err)
			return nil
		}
		if entry == nil || entry.EntityID == "" {
			return nil
		}
		return map[string]homeassistant.EntityRegistryEntry{unique[0]: *entry}
	}

	entries, err := client.GetEntityRegistry(ctx)
	if err != nil {
		slog.DebugContext(ctx, "get_state registry list lookup failed", "entity_ids", unique, "error", err)
		return nil
	}
	found := make(map[string]homeassistant.EntityRegistryEntry)
	for _, entry := range entries {
		if entry.EntityID == "" {
			continue
		}
		if _, ok := wanted[entry.EntityID]; ok {
			found[entry.EntityID] = entry
		}
	}
	return found
}

// describeMissingState renders the get_state line for an entity without a
// state: "<id>: not found" when it is not registered (entry nil), otherwise
// whether it is disabled or just registered without a state (P2).
func describeMissingState(entityID string, entry *homeassistant.EntityRegistryEntry) string {
	switch {
	case entry == nil:
		return entityID + ": not found"
	case entry.DisabledBy != "":
		return fmt.Sprintf("%s: disabled (by %s), no state", entityID, entry.DisabledBy)
	case entry.Platform != "":
		return fmt.Sprintf("%s: in entity registry (platform: %s), no state", entityID, entry.Platform)
	default:
		return entityID + ": in entity registry, no state"
	}
}

// registeredEntry returns the registry entry of entityID from a
// lookupRegistryOnly result, or nil when it has none.
func registeredEntry(registered map[string]homeassistant.EntityRegistryEntry, entityID string) *homeassistant.EntityRegistryEntry {
	entry, ok := registered[entityID]
	if !ok {
		return nil
	}
	return &entry
}

// registryOnlyEntities lists the registered entries of notFound in request
// order; a duplicated ID repeats, as it does in not_found.
func registryOnlyEntities(notFound []string, registered map[string]homeassistant.EntityRegistryEntry) []registryOnlyEntity {
	var out []registryOnlyEntity
	for _, id := range notFound {
		entry, ok := registered[id]
		if !ok {
			continue
		}
		out = append(out, registryOnlyEntity{
			EntityID:   id,
			Platform:   entry.Platform,
			DisabledBy: entry.DisabledBy,
			DeviceID:   entry.DeviceID,
		})
	}
	return out
}
