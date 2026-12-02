//go:build integration

package integration

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// JSONPageBudgetTestSuite walks a paginated format=json listing under a small
// JSON byte budget, through the real registry + handler layer.
type JSONPageBudgetTestSuite struct {
	IntegrationTestSuite
}

func TestJSONPageBudget(t *testing.T) {
	suite.Run(t, new(JSONPageBudgetTestSuite))
}

// jsonPageBudgetBytes is small enough that a 50-entity registry page shrinks.
const jsonPageBudgetBytes = 4096

// registryEntitiesPage is the get_registry type=entities JSON page shape.
type registryEntitiesPage struct {
	Items []struct {
		EntityID string `json:"entity_id"`
	} `json:"items"`
	Pagination struct {
		Total      int    `json:"total"`
		Count      int    `json:"count"`
		HasMore    bool   `json:"has_more"`
		NextCursor string `json:"next_cursor"`
	} `json:"pagination"`
}

// TestGetRegistryEntities_JSONPageBudget walks every page with next_cursor:
// each page is valid JSON within the budget, no entity repeats, and the walk
// covers the first page's total.
func (s *JSONPageBudgetTestSuite) TestGetRegistryEntities_JSONPageBudget() {
	ctx := mcp.WithJSONResponseBudget(s.Context(), jsonPageBudgetBytes)
	args := map[string]any{"type": "entities", "limit": 50, "format": "json"}
	seen := make(map[string]bool)
	total := -1

	for range 10000 {
		result := s.dispatchTool(ctx, "get_registry", args)
		s.Require().False(result.IsError, "get_registry failed: %v", result.Content)
		text := result.Content[0].Text
		s.Require().True(json.Valid([]byte(text)), "page is not valid JSON: %.200s", text)
		s.LessOrEqual(len(text), jsonPageBudgetBytes, "page exceeds the byte budget")

		var page registryEntitiesPage
		s.Require().NoError(json.Unmarshal([]byte(text), &page))
		if total < 0 {
			total = page.Pagination.Total
			if total < 20 {
				s.T().Skipf("entity registry holds %d entities, need at least 20", total)
			}
		}
		s.LessOrEqual(page.Pagination.Count, 50)
		s.Len(page.Items, page.Pagination.Count)
		for _, item := range page.Items {
			s.False(seen[item.EntityID], "entity %s returned twice", item.EntityID)
			seen[item.EntityID] = true
		}
		if !page.Pagination.HasMore {
			break
		}
		s.Require().NotEmpty(page.Pagination.NextCursor, "has_more without next_cursor")
		args = map[string]any{"type": "entities", "format": "json", "cursor": page.Pagination.NextCursor}
	}

	s.Len(seen, total, "walked entities must equal the first page's total")
}
