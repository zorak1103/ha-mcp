//go:build integration

package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// EntitiesQueryTestSuite covers query_entities through the real registry +
// handler layer. mode=history is the first mode covered; entity_ids is parsed in
// the handler and sent to history/history_during_period as a list.
type EntitiesQueryTestSuite struct {
	IntegrationTestSuite
}

func TestQueryEntitiesHistory(t *testing.T) {
	suite.Run(t, new(EntitiesQueryTestSuite))
}

// createToggledBoolean creates an input_boolean named after suffix and toggles it
// once, so the recorder holds a second state row for it.
func (s *EntitiesQueryTestSuite) createToggledBoolean(suffix string) string {
	name := GenerateTestID(suffix)
	entityID := BuildEntityID("input_boolean", name)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})
	s.Require().NoError(s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": name, "initial": false},
	}), "failed to create input_boolean %s", suffix)
	_, err := s.WaitForEntity(entityID, 10*time.Second)
	s.Require().NoError(err)

	_, err = s.Client().CallService(s.Context(), "input_boolean", "toggle", map[string]any{"entity_id": entityID})
	s.Require().NoError(err, "failed to toggle %s", entityID)
	return entityID
}

type historyJSONSection struct {
	EntityID string `json:"entity_id"`
	Entries  []struct {
		State string `json:"state"`
	} `json:"entries"`
	TotalCount int  `json:"total_count"`
	NotFound   bool `json:"not_found"`
}

// historySections parses the multi-entity json output, a pure JSON array of
// {entity_id, entries, total_count, not_found} objects.
func (s *EntitiesQueryTestSuite) historySections(text string) []historyJSONSection {
	var sections []historyJSONSection
	s.Require().NoError(json.Unmarshal([]byte(text), &sections), "history JSON must be one pure JSON array: %s", text)
	return sections
}

// TestQueryEntitiesHistory_SingleAndMultipleEntities verifies that entity_ids returns one
// section per entity in request order, that every section holds that entity's own rows
// (HA's compressed rows carry no entity_id), and that entity_id returns one section object.
func (s *EntitiesQueryTestSuite) TestQueryEntitiesHistory_SingleAndMultipleEntities() {
	idA := s.createToggledBoolean("qh_a")
	idB := s.createToggledBoolean("qh_b")

	// The recorder commits asynchronously: poll until both entities show their toggle.
	var sections []historyJSONSection
	deadline := time.Now().Add(15 * time.Second)
	for {
		// Request order is b, a on purpose.
		result := s.CallTool("query_entities", map[string]any{
			"mode": "history", "entity_ids": []any{idB, idA}, "hours": 1.0, "format": "json",
		})
		s.Require().False(result.IsError, "query_entities should succeed, got: %s", resultText(result))

		sections = s.historySections(resultText(result))
		if len(sections) == 2 && len(sections[0].Entries) >= 2 && len(sections[1].Entries) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			s.Require().Fail("timed out waiting for history rows", "%+v", sections)
		}
		time.Sleep(500 * time.Millisecond)
	}

	s.Equal(idB, sections[0].EntityID, "sections must follow request order")
	s.Equal(idA, sections[1].EntityID, "sections must follow request order")
	for _, section := range sections {
		s.Equal("off", section.Entries[0].State, "%s starts off", section.EntityID)
		s.Equal("on", section.Entries[len(section.Entries)-1].State, "%s was toggled on", section.EntityID)
	}

	single := s.CallTool("query_entities", map[string]any{
		"mode": "history", "entity_id": idA, "hours": 1.0, "format": "json",
	})
	s.Require().False(single.IsError, "single-entity query should succeed, got: %s", resultText(single))
	var one historyJSONSection
	s.Require().NoError(json.Unmarshal([]byte(resultText(single)), &one), "entity_id returns one pure JSON object: %s", resultText(single))
	s.Equal(idA, one.EntityID)
	s.Len(one.Entries, len(sections[1].Entries), "entity_id and entity_ids must see the same rows")
	s.Equal(len(one.Entries), one.TotalCount, "without a limit total_count equals the rows shown")

	both := s.CallTool("query_entities", map[string]any{
		"mode": "history", "entity_id": idA, "entity_ids": []any{idB},
	})
	s.True(both.IsError, "entity_id together with entity_ids must be rejected")
	s.Contains(resultText(both), "Cannot specify both entity_id and entity_ids")
}

// TestQueryEntitiesHistory_UnknownEntityGetsItsOwnNote verifies that an entity HA has no
// rows for is reported on its own without hiding the entity that does have history.
func (s *EntitiesQueryTestSuite) TestQueryEntitiesHistory_UnknownEntityGetsItsOwnNote() {
	idA := s.createToggledBoolean("qh_known")
	unknown := BuildEntityID("input_boolean", GenerateTestID("qh_missing"))

	var text string
	deadline := time.Now().Add(15 * time.Second)
	for {
		result := s.CallTool("query_entities", map[string]any{
			"mode": "history", "entity_ids": []any{idA, unknown}, "hours": 1.0, "format": "natural",
		})
		s.Require().False(result.IsError, "query_entities should succeed, got: %s", resultText(result))

		text = resultText(result)
		if strings.Contains(text, "History for") {
			break
		}
		if time.Now().After(deadline) {
			s.Require().Fail("timed out waiting for history rows", text)
		}
		time.Sleep(500 * time.Millisecond)
	}

	s.Contains(text, "Entity "+unknown+" was not found in Home Assistant.")
	// The natural section is titled with the friendly name, which for a helper is its name.
	s.Contains(text, strings.TrimPrefix(idA, "input_boolean."), "the known entity keeps its own section")
}

// createInputNumber creates an input_number and returns its entity ID and name.
// input_number is not one of the domains HA's default history query keeps attribute-only
// updates for, so it exercises the significant_changes_only=false request. Its
// friendly_name attribute is recorded; min, max, step and mode are not (the integration
// excludes them from the recorder), so they can never show up in history.
func (s *EntitiesQueryTestSuite) createInputNumber(suffix string) (entityID, name string) {
	name = GenerateTestID(suffix)
	entityID = BuildEntityID("input_number", name)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})
	s.Require().NoError(s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_number",
		Config:   map[string]any{"name": name, "min": 0.0, "max": 100.0, "initial": 50.0, "step": 1.0},
	}), "failed to create input_number %s", suffix)
	_, err := s.WaitForEntity(entityID, 10*time.Second)
	s.Require().NoError(err)
	return entityID, name
}

// renameInputNumber changes the helper's name through a config update: the entity_id and the
// state stay, only the friendly_name attribute changes.
func (s *EntitiesQueryTestSuite) renameInputNumber(entityID, newName string) {
	s.Require().NoError(s.Client().UpdateHelper(s.Context(), ExtractEntityID(entityID), homeassistant.HelperConfig{
		Platform: "input_number",
		Config:   map[string]any{"name": newName, "min": 0.0, "max": 100.0, "step": 1.0},
	}), "failed to rename %s to %s", entityID, newName)
}

type attributeChangeRow struct {
	At    string `json:"at"`
	Start bool   `json:"start"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// TestQueryEntitiesHistory_AttributeChanges verifies that attribute=<name> reports the
// value at the start plus every later change as old -> new, for a domain whose
// attribute-only updates HA drops by default (input_number), in both formats. Without the
// significant_changes_only=false request only the first row would come back.
func (s *EntitiesQueryTestSuite) TestQueryEntitiesHistory_AttributeChanges() {
	entityID, name := s.createInputNumber("qh_attr")
	second, third := name+"_b", name+"_c"
	s.renameInputNumber(entityID, second)
	time.Sleep(time.Second)
	s.renameInputNumber(entityID, third)

	// The recorder commits asynchronously: poll until both changes are visible.
	var rows []attributeChangeRow
	var text string
	var section struct {
		Changes    []attributeChangeRow `json:"changes"`
		TotalCount int                  `json:"total_count"`
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		result := s.CallTool("query_entities", map[string]any{
			"mode": "history", "entity_id": entityID, "attribute": "friendly_name", "hours": 1.0, "format": "json",
		})
		s.Require().False(result.IsError, "query_entities should succeed, got: %s", resultText(result))

		text = resultText(result)
		section.Changes = nil
		s.Require().NoError(json.Unmarshal([]byte(text), &section), "attribute history must be one pure JSON object: %s", text)
		rows = section.Changes
		if len(rows) >= 3 {
			break
		}
		if time.Now().After(deadline) {
			s.Require().Fail("timed out waiting for the friendly_name changes", text)
		}
		time.Sleep(500 * time.Millisecond)
	}

	s.Require().Len(rows, 3, "start row plus two changes: %s", text)
	s.True(rows[0].Start)
	s.Equal(name, rows[0].New, "the first row is the value at the start")
	s.Equal(name, rows[1].Old)
	s.Equal(second, rows[1].New)
	s.Equal(second, rows[2].Old)
	s.Equal(third, rows[2].New)
	s.Equal(2, section.TotalCount, "two changes after the start row: %s", text)

	natural := s.CallTool("query_entities", map[string]any{
		"mode": "history", "entity_id": entityID, "attribute": "friendly_name", "hours": 1.0,
	})
	s.Require().False(natural.IsError, "natural format should succeed, got: %s", resultText(natural))
	s.Contains(resultText(natural), "(start) → "+name)
	s.Contains(resultText(natural), name+" → "+second)
	s.Contains(resultText(natural), second+" → "+third)

	missing := s.CallTool("query_entities", map[string]any{
		"mode": "history", "entity_id": entityID, "attribute": "no_such_attribute", "hours": 1.0,
	})
	s.Require().False(missing.IsError, "an absent attribute is a note, not an error: %s", resultText(missing))
	s.Contains(resultText(missing), "is not present in any history row")

	both := s.CallTool("query_entities", map[string]any{
		"mode": "history", "entity_id": entityID, "attribute": "friendly_name", "state": "50",
	})
	s.True(both.IsError, "state together with attribute must be rejected")
}

// TestQueryEntitiesHistory_NaturalTimesInInstanceZone verifies that natural history names the
// time zone this Home Assistant instance is configured with and shows its rows in it, by
// comparing them with the offset-carrying timestamps of the json format.
func (s *EntitiesQueryTestSuite) TestQueryEntitiesHistory_NaturalTimesInInstanceZone() {
	cfg, err := s.Client().GetConfig(s.Context())
	s.Require().NoError(err)
	loc, err := time.LoadLocation(cfg.TimeZone)
	s.Require().NoError(err, "the instance's time zone must be known")

	entityID := s.createToggledBoolean("qh_zone")

	// Poll the json format until the recorder has committed the toggle, then read natural once.
	var section struct {
		Entries []struct {
			State       string `json:"state"`
			LastChanged string `json:"last_changed"`
		} `json:"entries"`
	}
	args := func(format string) map[string]any {
		return map[string]any{"mode": "history", "entity_id": entityID, "hours": 1.0, "format": format}
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		result := s.CallTool("query_entities", args("json"))
		s.Require().False(result.IsError, "query_entities should succeed, got: %s", resultText(result))
		s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &section))
		if len(section.Entries) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			s.Require().Fail("timed out waiting for history rows", resultText(result))
		}
		time.Sleep(500 * time.Millisecond)
	}

	natural := s.CallTool("query_entities", args("natural"))
	s.Require().False(natural.IsError, "natural format should succeed, got: %s", resultText(natural))
	text := resultText(natural)
	s.True(strings.HasPrefix(text, "Times in "+cfg.TimeZone+".\n"), "the first line must name %s, got: %s", cfg.TimeZone, text)
	for _, entry := range section.Entries {
		at, err := time.Parse(time.RFC3339, entry.LastChanged)
		s.Require().NoError(err)
		s.Contains(text, "\n"+formatter.FormatLocalTime(at, loc, formatter.MinuteLayout)+" → "+entry.State)
	}
}

// TestQueryEntitiesStatistics_TimeRange verifies that start_time/end_time reach the recorder: every
// row lies in the requested window, which ends before the default 24 hours. Read-only.
func (s *EntitiesQueryTestSuite) TestQueryEntitiesStatistics_TimeRange() {
	metas, err := s.Client().ListStatisticIDs(s.Context(), "")
	s.Require().NoError(err)
	if len(metas) == 0 {
		s.T().Skip("no statistics on this instance")
	}
	ids := make([]any, 0, 100)
	for _, meta := range metas[:min(100, len(metas))] {
		ids = append(ids, meta.StatisticID)
	}

	end := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	start := end.Add(-24 * time.Hour)
	args := func(format string) map[string]any {
		return map[string]any{
			"mode": "statistics", "statistic_ids": ids, "period": "hour", "limit": 20.0, "format": format,
			"start_time": start.Format(time.RFC3339), "end_time": end.Format(time.RFC3339),
		}
	}

	result := s.CallTool("query_entities", args("json"))
	s.Require().False(result.IsError, "query_entities should succeed, got: %s", resultText(result))
	var page struct {
		Items     []homeassistant.StatisticsResult `json:"items"`
		TimeRange struct {
			StartTime string `json:"start_time"`
			EndTime   string `json:"end_time"`
		} `json:"time_range"`
	}
	s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &page), "%s", resultText(result))
	s.Equal(start.Format(time.RFC3339), page.TimeRange.StartTime)
	s.Equal(end.Format(time.RFC3339), page.TimeRange.EndTime)
	if len(page.Items) == 0 {
		s.T().Skip("no statistics recorded two to three days ago")
	}
	for _, row := range page.Items {
		s.False(row.StartTime().Before(start) || !row.StartTime().Before(end), "row of %s at %s is outside the window", row.StatisticID, row.StartTime())
	}

	natural := s.CallTool("query_entities", args("natural"))
	s.Require().False(natural.IsError, "query_entities should succeed, got: %s", resultText(natural))
	s.Contains(resultText(natural), "period hour, ")

	invalid := s.CallTool("query_entities", map[string]any{"mode": "statistics", "statistic_ids": []any{ids[0], ""}})
	s.True(invalid.IsError, "an empty statistic id must be rejected")
}
