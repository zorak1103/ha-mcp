//go:build integration

package integration

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// LogbookToolDispatchTestSuite covers get_logbook through the real registry +
// handler layer, which is where the entity_ids argument is parsed and turned
// into Home Assistant's comma-separated `entity` query parameter.
type LogbookToolDispatchTestSuite struct {
	IntegrationTestSuite
}

func TestLogbookToolDispatch(t *testing.T) {
	suite.Run(t, new(LogbookToolDispatchTestSuite))
}

// logbookEntityIDs returns the entity_id of every entry in a get_logbook
// entries-mode result (one pure JSON document).
func (s *LogbookToolDispatchTestSuite) logbookEntityIDs(text string) []string {
	body := text
	var parsed struct {
		Entries []struct {
			EntityID string `json:"entity_id"`
		} `json:"entries"`
	}
	s.Require().NoError(json.Unmarshal([]byte(body), &parsed), "logbook JSON must be one pure document: %s", body)

	ids := make([]string, 0, len(parsed.Entries))
	for _, e := range parsed.Entries {
		ids = append(ids, e.EntityID)
	}
	return ids
}

// TestGetLogbookEntityIDsFiltersToRequestedEntities verifies that a
// get_logbook call with entity_ids returns entries for exactly those entities
// and none for a third entity that also changed state, which confirms Home
// Assistant honors the comma-separated entity filter.
func (s *LogbookToolDispatchTestSuite) TestGetLogbookEntityIDsFiltersToRequestedEntities() {
	var entityIDs [3]string
	for i, suffix := range []string{"lb_a", "lb_b", "lb_c"} {
		name := GenerateTestID(suffix)
		entityID := BuildEntityID("input_boolean", name)
		entityIDs[i] = entityID

		s.RegisterCleanup(func() {
			_ = s.Client().DeleteHelper(s.Context(), entityID)
		})

		err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
			Platform: "input_boolean",
			Config:   map[string]any{"name": name, "initial": false},
		})
		s.Require().NoError(err, "failed to create input_boolean %s", suffix)
		_, err = s.WaitForEntity(entityID, 10*time.Second)
		s.Require().NoError(err)
	}

	for _, entityID := range entityIDs {
		_, err := s.Client().CallService(s.Context(), "input_boolean", "toggle", map[string]any{
			"entity_id": entityID,
		})
		s.Require().NoError(err, "failed to toggle %s", entityID)
	}

	idA, idB, idC := entityIDs[0], entityIDs[1], entityIDs[2]
	args := map[string]any{
		"entity_ids": []any{idA, idB},
		"hours":      1.0,
	}

	// The recorder commits asynchronously, so poll until both entities appear.
	var text string
	var seen []string
	deadline := time.Now().Add(15 * time.Second)
	for {
		result := s.CallTool("get_logbook", args)
		s.Require().False(result.IsError, "get_logbook should succeed, got: %s", resultText(result))

		text = resultText(result)
		seen = s.logbookEntityIDs(text)
		if slices.Contains(seen, idA) && slices.Contains(seen, idB) {
			break
		}
		if time.Now().After(deadline) {
			s.Require().Fail("timed out waiting for logbook entries", "entities seen: %v\n%s", seen, text)
		}
		time.Sleep(500 * time.Millisecond)
	}

	s.True(json.Valid([]byte(text)), "the result must be one pure JSON document: %s", text)
	for _, id := range seen {
		s.Contains([]string{idA, idB}, id, "entry for unrequested entity %q returned", id)
	}
	s.NotContains(seen, idC, "the third entity changed state but was not requested")
}

// TestGetLogbookTimeRangeCanBePassedBack verifies that time_range names the time zone this Home
// Assistant instance is configured with, and that the two times copied from it select the same
// window and entries as the original bounds with an explicit offset.
func (s *LogbookToolDispatchTestSuite) TestGetLogbookTimeRangeCanBePassedBack() {
	cfg, err := s.Client().GetConfig(s.Context())
	s.Require().NoError(err)

	name := GenerateTestID("lb_zone")
	entityID := BuildEntityID("input_boolean", name)
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})
	s.Require().NoError(s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": name, "initial": false},
	}))
	_, err = s.WaitForEntity(entityID, 10*time.Second)
	s.Require().NoError(err)
	_, err = s.Client().CallService(s.Context(), "input_boolean", "toggle", map[string]any{"entity_id": entityID})
	s.Require().NoError(err)

	query := func(start, end string) (timeRange, entries string, count int) {
		result := s.CallTool("get_logbook", map[string]any{"entity_id": entityID, "start_time": start, "end_time": end})
		s.Require().False(result.IsError, "get_logbook should succeed, got: %s", resultText(result))
		var parsed struct {
			TimeRange  string          `json:"time_range"`
			EntryCount int             `json:"entry_count"`
			Entries    json.RawMessage `json:"entries"`
		}
		s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &parsed))
		return parsed.TimeRange, string(parsed.Entries), parsed.EntryCount
	}

	// Whole minutes, since time_range shows no seconds; the end lies ahead of the toggle. The
	// window is short, so a misread offset would miss the entries.
	now := time.Now().UTC().Truncate(time.Minute)
	start, end := now.Add(-5*time.Minute).Format(time.RFC3339), now.Add(5*time.Minute).Format(time.RFC3339)

	var timeRange, entries string
	deadline := time.Now().Add(15 * time.Second)
	for {
		var count int
		timeRange, entries, count = query(start, end)
		if count >= 1 { // the toggle; Home Assistant does not log the creation
			break
		}
		if time.Now().After(deadline) {
			s.Require().Fail("timed out waiting for logbook entries", entries)
		}
		time.Sleep(500 * time.Millisecond)
	}

	window, found := strings.CutSuffix(timeRange, " ("+cfg.TimeZone+")")
	s.Require().True(found, "time_range %q must name the zone %s", timeRange, cfg.TimeZone)
	shownStart, shownEnd, found := strings.Cut(window, " to ")
	s.Require().True(found, "time_range %q must hold two times", timeRange)

	copiedRange, copiedEntries, _ := query(shownStart, shownEnd)
	s.Equal(timeRange, copiedRange, "the copied times must select the same window")
	s.JSONEq(entries, copiedEntries, "the copied times must return the same entries")
}
