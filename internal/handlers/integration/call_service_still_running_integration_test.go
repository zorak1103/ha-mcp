//go:build integration

package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// CallServiceStillRunningTestSuite checks that call_service answers "still running" (not an
// error) when a service outlasts the deadline.
type CallServiceStillRunningTestSuite struct {
	ScriptTestSuite
}

func TestCallServiceStillRunningIntegration(t *testing.T) {
	suite.Run(t, new(CallServiceStillRunningTestSuite))
}

// TestSlowScriptByName calls a script by object id (a blocking call in Home Assistant) that
// delays longer than the deadline given to the handler.
func (s *CallServiceStillRunningTestSuite) TestSlowScriptByName() {
	scriptID := GenerateTestID("slow")
	scriptEntityID := BuildEntityID("script", scriptID)
	s.RegisterCleanup(func() {
		_, _ = s.Client().CallService(s.Context(), "script", "turn_off", map[string]any{"entity_id": scriptEntityID})
		_ = s.Client().DeleteScript(s.Context(), scriptID)
	})

	err := s.Client().CreateScript(s.Context(), scriptID, homeassistant.ScriptConfig{
		Alias:    "Slow script",
		Mode:     "single",
		Sequence: []any{map[string]any{"delay": "00:00:20"}},
	})
	s.Require().NoError(err, "failed to create the slow script")
	_, err = s.WaitForEntity(scriptEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "slow script did not appear")

	// The handler stops waiting postWriteHeadroom (2 s) before this deadline.
	result := s.CallToolWithin(6*time.Second, "call_service", map[string]any{
		"domain":  "script",
		"service": scriptID,
		"format":  "json",
	})
	s.False(result.IsError, "a call still running must not be an error: %s", resultText(result))

	var doc map[string]any
	s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &doc), "result is not one JSON document")
	s.Equal(true, doc["still_running"])
	s.NotEmpty(doc["note"])

	state, err := s.Client().GetState(s.Context(), scriptEntityID)
	s.Require().NoError(err)
	s.Equal("on", state.State, "the script keeps running in Home Assistant")
}
