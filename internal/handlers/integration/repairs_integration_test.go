//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
)

// RepairsIntegrationTestSuite is read-only and must pass on an instance without open repair
// issues, since a test cannot create one on purpose.
type RepairsIntegrationTestSuite struct {
	IntegrationTestSuite
}

func TestRepairsIntegration(t *testing.T) {
	suite.Run(t, new(RepairsIntegrationTestSuite))
}

func (s *RepairsIntegrationTestSuite) TestListRepairIssues() {
	issues, err := s.Client().ListRepairIssues(context.Background())
	s.Require().NoError(err, "ListRepairIssues should not return an error")

	for _, issue := range issues {
		s.NotEmpty(issue.Domain, "each issue should have a Domain")
		s.NotEmpty(issue.IssueID, "each issue should have an IssueID")
		s.NotEmpty(issue.Created, "each issue should have a Created time")
	}
}

// TestGetTranslations checks the text path even when no issue is open.
func (s *RepairsIntegrationTestSuite) TestGetTranslations() {
	resources, err := s.Client().GetTranslations(context.Background(), "en", "issues", []string{"homeassistant"})
	s.Require().NoError(err, "GetTranslations should not return an error")
	s.NotEmpty(resources["component.homeassistant.issues.integration_not_found.title"])
}

func (s *RepairsIntegrationTestSuite) TestManageRepairsList() {
	issues, err := s.Client().ListRepairIssues(context.Background())
	s.Require().NoError(err)

	natural := s.CallTool("manage_repairs", map[string]any{"action": "list", "include_ignored": true})
	s.Require().False(natural.IsError, "natural list failed: %+v", natural.Content)
	s.Require().NotEmpty(natural.Content)
	s.Contains(natural.Content[0].Text, "repair issue")

	result := s.CallTool("manage_repairs", map[string]any{"action": "list", "include_ignored": true, "format": "json"})
	s.Require().False(result.IsError, "JSON list failed: %+v", result.Content)
	s.Require().NotEmpty(result.Content)
	var list struct {
		Count  int    `json:"count"`
		Note   string `json:"note"`
		Issues []struct {
			Title string `json:"title"`
		} `json:"issues"`
	}
	s.Require().NoError(json.Unmarshal([]byte(result.Content[0].Text), &list))
	s.Equal(len(issues), list.Count, "count should equal the number of issues")
	s.Len(list.Issues, list.Count)
	s.Empty(list.Note, "texts should be loaded")
	for _, issue := range list.Issues {
		s.NotEmpty(issue.Title)
	}
}
