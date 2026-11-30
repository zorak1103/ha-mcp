//go:build integration

package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// DisabledEntityToolDispatchTestSuite covers analyze_entity and get_state for
// an entity that is in the entity registry but has no state because it is
// disabled (#401). Both tools used to report such an entity as "not found".
type DisabledEntityToolDispatchTestSuite struct {
	AutomationTestSuite
}

func TestDisabledEntityToolDispatch(t *testing.T) {
	suite.Run(t, new(DisabledEntityToolDispatchTestSuite))
}

// createDisabledBoolean creates the input_boolean GenerateTestID(suffix),
// disables it through the real manage_entity tool and waits until its state is
// gone. Cleanup deletes the helper and falls back to removing the registry
// entry, because the states-based cleanup sweep cannot see a stateless entity.
func (s *DisabledEntityToolDispatchTestSuite) createDisabledBoolean(suffix string) string {
	name := GenerateTestID(suffix)
	entityID := BuildEntityID("input_boolean", name)

	s.RegisterCleanup(func() {
		if err := s.Client().DeleteHelper(s.Context(), entityID); err != nil {
			_ = s.Client().RemoveEntityRegistryEntry(s.Context(), entityID)
		}
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": name},
	})
	s.Require().NoError(err, "failed to create input_boolean %s", entityID)
	_, err = s.WaitForEntity(entityID, 10*time.Second)
	s.Require().NoError(err, "input_boolean %s did not appear", entityID)

	result := s.CallTool("manage_entity", map[string]any{
		"action":      "update",
		"entity_id":   entityID,
		"disabled_by": "user",
	})
	s.Require().False(result.IsError, "manage_entity disable should succeed, got: %s", resultText(result))

	s.Require().NoError(s.WaitForEntityGone(entityID, 15*time.Second), "disabled entity %s still has a state", entityID)
	return entityID
}

// decodeObject parses a tool result text as a JSON object.
func (s *DisabledEntityToolDispatchTestSuite) decodeObject(text string) map[string]any {
	var obj map[string]any
	s.Require().NoError(json.Unmarshal([]byte(text), &obj), "result is not a JSON object: %s", text)
	return obj
}

// stringsOf returns the string items of a JSON array value.
func stringsOf(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if str, ok := item.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

// TestAnalyzeEntityDisabledEntity: a disabled entity has no state, but
// analyze_entity still reports its registry data and runs every reference
// scan instead of answering "entity not found".
func (s *DisabledEntityToolDispatchTestSuite) TestAnalyzeEntityDisabledEntity() {
	entityID := s.createDisabledBoolean("ae_disabled")

	automationID := GenerateTestID("ae_auto")
	automationEntityID := BuildEntityID("automation", automationID)
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
	})
	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: automationID,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": entityID},
		},
		Actions: []any{
			map[string]any{"delay": "00:00:01"},
		},
	})
	s.Require().NoError(err, "failed to create automation")
	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "automation did not appear")

	result := s.CallTool("analyze_entity", map[string]any{
		"entity_id": entityID,
		"format":    "json",
	})
	text := resultText(result)
	s.Require().False(result.IsError, "analyze_entity on a disabled entity should succeed, got: %s", text)
	s.Contains(text, `"state": ""`, "a stateless entity keeps the empty state field")

	analysis := s.decodeObject(text)
	s.Equal("disabled by user", analysis["no_state"], "no_state should say why there is no state")
	s.Equal(strings.TrimPrefix(entityID, "input_boolean."), analysis["friendly_name"], "a stateless entity is named by its registry original_name")

	registry, ok := analysis["registry"].(map[string]any)
	s.Require().True(ok, "registry block missing: %s", text)
	s.Equal("user", registry["disabled_by"])
	s.Equal("input_boolean", registry["platform"])

	references, ok := analysis["references"].(map[string]any)
	s.Require().True(ok, "references block missing: %s", text)
	var automationRefs []string
	automationItems, _ := references["automations"].([]any)
	for _, item := range automationItems {
		if ref, ok := item.(map[string]any); ok {
			if id, ok := ref["entity_id"].(string); ok {
				automationRefs = append(automationRefs, id)
			}
		}
	}
	s.Contains(automationRefs, automationEntityID, "the referencing automation should be found")
	scanned := stringsOf(references["scanned_sources"])
	for _, source := range []string{"automations", "scripts", "dashboards"} {
		s.Contains(scanned, source, "scanned_sources should list %s", source)
	}
	s.Empty(stringsOf(references["failed_sources"]), "no scan should fail")

	// Control: an id in neither the states nor the registry stays not found.
	missingID := BuildEntityID("input_boolean", GenerateTestID("ae_missing"))
	missing := s.CallTool("analyze_entity", map[string]any{
		"entity_id": missingID,
		"format":    "json",
	})
	s.True(missing.IsError, "analyze_entity on a missing id should fail, got: %s", resultText(missing))
	s.Contains(resultText(missing), "entity not found")
}

// TestGetStateDisabledEntity: get_state tells a disabled entity apart from a
// missing one, for a single id and in a batch.
func (s *DisabledEntityToolDispatchTestSuite) TestGetStateDisabledEntity() {
	entityID := s.createDisabledBoolean("gs_disabled")
	missingID := BuildEntityID("input_boolean", GenerateTestID("gs_missing"))

	for _, format := range []string{"natural", "json"} {
		single := s.CallTool("get_state", map[string]any{
			"entity_id": entityID,
			"format":    format,
		})
		s.True(single.IsError, "format=%s: single get_state on a disabled entity is an error result", format)
		s.Contains(resultText(single), entityID+": disabled (by user), no state", "format=%s", format)
	}

	batchIDs := []any{"sun.sun", entityID, missingID}

	batchJSON := s.CallTool("get_state", map[string]any{
		"entity_ids": batchIDs,
		"format":     "json",
	})
	jsonText := resultText(batchJSON)
	s.Require().False(batchJSON.IsError, "batch get_state json should succeed, got: %s", jsonText)
	batch := s.decodeObject(jsonText)

	var registryOnly map[string]any
	items, _ := batch["registry_only"].([]any)
	for _, item := range items {
		if entry, ok := item.(map[string]any); ok && entry["entity_id"] == entityID {
			registryOnly = entry
		}
	}
	s.Require().NotNil(registryOnly, "registry_only should list %s, got: %s", entityID, jsonText)
	s.Equal("input_boolean", registryOnly["platform"])
	s.Equal("user", registryOnly["disabled_by"])

	notFound := stringsOf(batch["not_found"])
	s.Contains(notFound, entityID, "the disabled id stays in not_found")
	s.Contains(notFound, missingID, "the missing id stays in not_found")

	batchNatural := s.CallTool("get_state", map[string]any{
		"entity_ids": batchIDs,
	})
	naturalText := resultText(batchNatural)
	s.Require().False(batchNatural.IsError, "batch get_state natural should succeed, got: %s", naturalText)
	s.Contains(naturalText, missingID+": not found")
}
