//go:build integration

package integration

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/handlers"
)

type DeviceQueryToolDispatchTestSuite struct {
	IntegrationTestSuite
}

func TestDeviceQueryToolDispatch(t *testing.T) {
	suite.Run(t, new(DeviceQueryToolDispatchTestSuite))
}

// newDeviceHealthCategories are the categories added for issue #402.
var newDeviceHealthCategories = []string{"all_unavailable", "diagnostic_only", "duplicate_name"}

// TestQueryDevicesHealthNewCategories drives query_devices mode=health with the
// three new categories through the real tool. Read-only: a live instance may have
// no such devices, so it asserts that the call works and the JSON shape holds.
func (s *DeviceQueryToolDispatchTestSuite) TestQueryDevicesHealthNewCategories() {
	categories := []any{"all_unavailable", "diagnostic_only", "duplicate_name"}

	natural := s.CallTool("query_devices", map[string]any{"mode": "health", "categories": categories})
	s.Require().False(natural.IsError, "natural health check failed: %s", resultText(natural))
	s.Contains(resultText(natural), "# Device Health Report")

	res := s.CallTool("query_devices", map[string]any{"mode": "health", "categories": categories, "format": "json"})
	s.Require().False(res.IsError, "json health check failed: %s", resultText(res))

	var report handlers.DeviceHealthReport
	s.Require().NoError(json.Unmarshal([]byte(resultText(res)), &report), "block 1 must be one JSON document")
	s.Positive(report.Statistics.TotalDevices)

	for _, issue := range report.Issues {
		s.Contains(newDeviceHealthCategories, issue.Category, "issue %s has an unrequested category", issue.DeviceID)
		switch issue.Category {
		case "all_unavailable":
			s.NotEmpty(issue.Entities, "all_unavailable %s without entities", issue.DeviceID)
			_, err := time.Parse(time.RFC3339, issue.UnavailableSince)
			s.NoError(err, "all_unavailable %s: unavailable_since %q is not RFC 3339", issue.DeviceID, issue.UnavailableSince)
		case "diagnostic_only":
			s.NotEmpty(issue.Entities, "diagnostic_only %s without entities", issue.DeviceID)
		case "duplicate_name":
			s.NotEmpty(issue.Duplicates, "duplicate_name %s without duplicates", issue.DeviceID)
		}
	}
	for _, outage := range report.Outages {
		s.GreaterOrEqual(outage.DeviceCount, 3, "outage %s", outage.ConfigEntryID)
	}
	for _, source := range report.UncheckedReferenceSources {
		s.True(slices.Contains([]string{"automation", "script"}, source), "unchecked source %q", source)
	}

	invalid := s.CallTool("query_devices", map[string]any{"mode": "health", "categories": []any{"bogus"}})
	s.Require().True(invalid.IsError, "an unknown category must be rejected")
	s.True(strings.Contains(resultText(invalid), "invalid argument"), "got: %s", resultText(invalid))
}
