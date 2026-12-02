package handlers

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const (
	// blueprintRefKey is the key of the blueprint reference in a stored automation/script entry.
	blueprintRefKey = "use_blueprint"
	// blueprintNoPath is shown for a blueprint reference without a usable path.
	blueprintNoPath = "(no path)"
)

// storedEntry is the result of reading one entry as stored in automations.yaml or
// scripts.yaml. Home Assistant expands a working blueprint automation or script, so the
// stored entry is the only place its use_blueprint reference can be read.
type storedEntry struct {
	Raw   json.RawMessage
	Found bool
	Err   error
}

// fetchStoredEntry reads the stored entry of configID in domain's config file.
func fetchStoredEntry(ctx context.Context, client homeassistant.Client, domain, configID string) storedEntry {
	raw, found, err := client.GetConfigFileEntry(ctx, domain, configID)
	return storedEntry{Raw: raw, Found: found, Err: err}
}

// blueprintRef returns the raw use_blueprint member of the stored entry when it is present
// and not null; false when the entry was not found, the read failed or the body is invalid.
func (e storedEntry) blueprintRef() (json.RawMessage, bool) {
	if e.Err != nil || !e.Found {
		return nil, false
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(e.Raw, &top); err != nil {
		return nil, false
	}
	ref, ok := top[blueprintRefKey]
	if !ok || bytes.Equal(bytes.TrimSpace(ref), []byte("null")) {
		return nil, false
	}
	return ref, true
}

// blueprintPath returns the path string of a blueprint reference, "(no path)" when the
// reference is not an object or has no string path.
func blueprintPath(ref json.RawMessage) string {
	var m struct {
		Path *string `json:"path"`
	}
	if err := json.Unmarshal(ref, &m); err != nil || m.Path == nil {
		return blueprintNoPath
	}
	return *m.Path
}

// storedBlueprintRef reads the stored entry for get and returns its blueprint reference, or
// nil. A failed or empty read is ignored: get must not fail because of this extra lookup.
func storedBlueprintRef(ctx context.Context, client homeassistant.Client, domain, configID string) json.RawMessage {
	if configID == "" {
		return nil
	}
	ref, _ := fetchStoredEntry(ctx, client, domain, configID).blueprintRef()
	return ref
}
