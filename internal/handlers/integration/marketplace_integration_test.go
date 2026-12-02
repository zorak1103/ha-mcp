//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

const (
	marketplaceTool = "manage_marketplace"

	// marketplaceRepoEnv names an opt-in repository for the install/uninstall
	// round trip: installing writes files into the production configuration.
	marketplaceRepoEnv = "HA_INTEGRATION_TEST_MARKETPLACE_REPO_ID"

	marketplaceArgAction = "action"
	marketplaceArgRepoID = "repository_id"
	marketplaceFormat    = "format"
	marketplaceJSON      = "json"
	marketplaceInstalled = "installed"
)

// MarketplaceIntegrationTestSuite covers manage_marketplace against Home Assistant 2026.11+.
// The whole suite is skipped on older versions, where marketplace/* is an unknown command.
type MarketplaceIntegrationTestSuite struct {
	IntegrationTestSuite

	warningAccepted bool
}

func TestMarketplaceIntegration(t *testing.T) {
	suite.Run(t, new(MarketplaceIntegrationTestSuite))
}

// SetupSuite probes marketplace/info and skips the suite when the Marketplace does not exist.
func (s *MarketplaceIntegrationTestSuite) SetupSuite() {
	s.IntegrationTestSuite.SetupSuite()
	if s.Client() == nil {
		return
	}

	info, err := s.Client().SendHACSCommand(s.Context(), "marketplace/info", nil)
	if err != nil {
		if strings.Contains(err.Error(), "unknown_command") {
			s.T().Skip("Marketplace requires Home Assistant 2026.11+")
			return
		}
		s.Require().NoError(err, "marketplace/info failed")
	}

	infoMap, ok := info.(map[string]any)
	s.Require().True(ok, "marketplace/info should return an object, got %T", info)
	s.warningAccepted, _ = infoMap["warning_accepted"].(bool)
	s.T().Logf("Home Assistant Marketplace version=%v stage=%v warning_accepted=%v github_connected=%v",
		infoMap["version"], infoMap["stage"], s.warningAccepted, infoMap["github_connected"])
}

// marketplace calls manage_marketplace with the given action and extra arguments.
func (s *MarketplaceIntegrationTestSuite) marketplace(action string, extra map[string]any) (text string, isError bool) {
	args := map[string]any{marketplaceArgAction: action}
	for k, v := range extra {
		args[k] = v
	}
	result := s.CallTool(marketplaceTool, args)
	return resultText(result), result.IsError
}

// marketplaceJSONResult calls an action with format=json, requires success and decodes the result.
func (s *MarketplaceIntegrationTestSuite) marketplaceJSONResult(action string, extra map[string]any) any {
	args := map[string]any{marketplaceFormat: marketplaceJSON}
	for k, v := range extra {
		args[k] = v
	}
	text, isError := s.marketplace(action, args)
	s.Require().False(isError, "%s should succeed, got: %s", action, text)

	var decoded any
	s.Require().NoError(json.Unmarshal([]byte(text), &decoded), "%s should return JSON, got: %s", action, text)
	return decoded
}

// listRepos returns the repositories of a format=json list call.
func (s *MarketplaceIntegrationTestSuite) listRepos(extra map[string]any) []map[string]any {
	decoded := s.marketplaceJSONResult("list", extra)
	if decoded == nil {
		return nil
	}
	items, ok := decoded.([]any)
	s.Require().True(ok, "list should return an array, got %T", decoded)

	repos := make([]map[string]any, 0, len(items))
	for _, item := range items {
		repo, isMap := item.(map[string]any)
		s.Require().True(isMap, "list entries should be objects, got %T", item)
		repos = append(repos, repo)
	}
	return repos
}

// getRepo returns the format=json detail of one repository.
func (s *MarketplaceIntegrationTestSuite) getRepo(repoID any) map[string]any {
	repo, ok := s.marketplaceJSONResult("get", map[string]any{marketplaceArgRepoID: repoID}).(map[string]any)
	s.Require().True(ok, "get should return an object")
	return repo
}

// isRateLimited reports whether text carries the GitHub rate-limit hint.
func isRateLimited(text string) bool {
	return strings.Contains(strings.ToLower(text), "rate limit")
}

func (s *MarketplaceIntegrationTestSuite) TestInfo() {
	text, isError := s.marketplace("info", nil)
	s.Require().False(isError, "info should succeed, got: %s", text)
	s.Contains(text, "Warning accepted:")
}

func (s *MarketplaceIntegrationTestSuite) TestListAndFilters() {
	text, isError := s.marketplace("list", nil)
	s.Require().False(isError, "list should succeed, got: %s", text)

	themes := s.listRepos(map[string]any{"category": "theme"})
	s.T().Logf("Found %d theme repositories", len(themes))
	for _, repo := range themes {
		s.Equal("theme", repo["category"], "category filter must only return themes (repository %v)", repo["id"])
	}
}

func (s *MarketplaceIntegrationTestSuite) TestGetAndReleases() {
	repos := s.listRepos(nil)
	if len(repos) == 0 {
		s.T().Skip("Marketplace lists no repositories")
	}
	repoID := repos[0]["id"]
	s.T().Logf("Using repository %v (%v)", repoID, repos[0]["full_name"])

	text, isError := s.marketplace("get", map[string]any{marketplaceArgRepoID: repoID})
	s.Require().False(isError, "get should succeed, got: %s", text)

	text, isError = s.marketplace("releases", map[string]any{marketplaceArgRepoID: repoID})
	if isError {
		// releases queries GitHub, which may be rate limited.
		s.True(isRateLimited(text), "releases should succeed or report the rate limit, got: %s", text)
		s.T().Logf("releases hit the GitHub rate limit: %s", text)
	}
}

func (s *MarketplaceIntegrationTestSuite) TestReleaseNotesNotInstalled() {
	var repoID any
	for _, repo := range s.listRepos(nil) {
		if installed, _ := repo[marketplaceInstalled].(bool); !installed {
			repoID = repo["id"]
			break
		}
	}
	if repoID == nil {
		s.T().Skip("Every Marketplace repository is installed")
	}

	text, isError := s.marketplace("release_notes", map[string]any{marketplaceArgRepoID: repoID})
	s.True(isError, "release_notes on a non-installed repository should fail, got: %s", text)
	s.Contains(text, "has no update entity")
}

// TestToggleBetaRoundTrip flips the beta flag of an installed repository and
// restores the original value on cleanup (the flag is persisted by Home Assistant).
func (s *MarketplaceIntegrationTestSuite) TestToggleBetaRoundTrip() {
	if !s.warningAccepted {
		s.T().Skip("Marketplace warning is not accepted; write actions are unavailable")
	}

	installed := s.listRepos(map[string]any{"installed_only": true})
	if len(installed) == 0 {
		s.T().Skip("No installed Marketplace repository to toggle beta on")
	}
	repoID := installed[0]["id"]

	original, ok := s.getRepo(repoID)["beta"].(bool)
	s.Require().True(ok, "get should report a boolean beta flag for repository %v", repoID)
	s.T().Logf("Repository %v: beta=%v before the test", repoID, original)

	s.RegisterCleanup(func() {
		text, isError := s.marketplace("toggle_beta", map[string]any{marketplaceArgRepoID: repoID, "show_beta": original})
		if isError {
			s.T().Errorf("failed to restore beta=%v on repository %v: %s", original, repoID, text)
			return
		}
		s.T().Logf("Restored beta=%v on repository %v", original, repoID)
	})

	text, isError := s.marketplace("toggle_beta", map[string]any{marketplaceArgRepoID: repoID, "show_beta": !original})
	s.Require().False(isError, "toggle_beta should succeed, got: %s", text)
	s.Equal(!original, s.getRepo(repoID)["beta"], "get should report the toggled beta flag")
}

// TestInstallUninstallOptIn installs and uninstalls the repository named by
// HA_INTEGRATION_TEST_MARKETPLACE_REPO_ID. It is opt-in because installing writes
// files into the production configuration.
func (s *MarketplaceIntegrationTestSuite) TestInstallUninstallOptIn() {
	repoID := os.Getenv(marketplaceRepoEnv)
	if repoID == "" {
		s.T().Skipf("%s is not set; installing touches production files", marketplaceRepoEnv)
	}
	if !s.warningAccepted {
		s.T().Skip("Marketplace warning is not accepted; write actions are unavailable")
	}

	// Never touch a repository that was installed before the test: the cleanup below
	// uninstalls, which would destroy pre-existing production state.
	if installed, _ := s.getRepo(repoID)[marketplaceInstalled].(bool); installed {
		s.T().Skipf("repository %s is already installed; refusing to uninstall pre-existing state", repoID)
	}

	// Registered only after the starting state was verified as not installed, so
	// uninstalling (even after a partially failed install) restores that state.
	s.RegisterCleanup(func() {
		if installed, _ := s.getRepo(repoID)[marketplaceInstalled].(bool); !installed {
			return
		}
		if text, isError := s.marketplace("uninstall", map[string]any{marketplaceArgRepoID: repoID}); isError {
			s.T().Errorf("failed to uninstall repository %s: %s", repoID, text)
		}
	})

	text, isError := s.marketplace("install", map[string]any{marketplaceArgRepoID: repoID})
	s.Require().False(isError, "install should succeed, got: %s", text)
	s.Equal(true, s.getRepo(repoID)[marketplaceInstalled], "get should report the repository as installed")

	text, isError = s.marketplace("uninstall", map[string]any{marketplaceArgRepoID: repoID})
	s.Require().False(isError, "uninstall should succeed, got: %s", text)
	s.Equal(false, s.getRepo(repoID)[marketplaceInstalled], "get should report the repository as not installed")
}

func (s *MarketplaceIntegrationTestSuite) TestHACSPointsToMarketplace() {
	result := s.CallTool("manage_hacs", map[string]any{marketplaceArgAction: "info"})
	s.True(result.IsError, "manage_hacs should fail on Home Assistant 2026.11+")
	s.Contains(resultText(result), "use manage_marketplace")
}
