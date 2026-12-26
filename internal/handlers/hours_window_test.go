package handlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// TestHoursArgument_KeepsFraction pins that every tool with an hours argument looks back the
// requested time including its fraction: cut to whole hours, 0.5 is an empty window.
func TestHoursArgument_KeepsFraction(t *testing.T) {
	t.Parallel()

	type call func(client homeassistant.Client, hours float64) (*mcp.ToolsCallResult, error)
	ctx := context.Background()
	tools := map[string]call{
		"get_logbook": func(client homeassistant.Client, hours float64) (*mcp.ToolsCallResult, error) {
			return NewLogbookHandlers().handleGetLogbook(ctx, client, map[string]any{"hours": hours})
		},
		"query_entities history": func(client homeassistant.Client, hours float64) (*mcp.ToolsCallResult, error) {
			return NewConsolidatedEntityQueryHandlers().handleHistory(ctx, client, map[string]any{"entity_id": "sensor.a", "hours": hours})
		},
		"manage_trace debug": func(client homeassistant.Client, hours float64) (*mcp.ToolsCallResult, error) {
			return NewTraceHandlers().handleDebugTrace(ctx, client, map[string]any{"entity_id": "automation.a", "hours": hours}, "natural")
		},
	}

	for name, run := range tools {
		for hours, want := range map[float64]time.Duration{0.5: 30 * time.Minute, 1.5: 90 * time.Minute, 6: 6 * time.Hour} {
			t.Run(name+" "+want.String(), func(t *testing.T) {
				t.Parallel()

				var start, end time.Time
				client := &UniversalMockClient{
					GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
						return &homeassistant.Automation{EntityID: "automation.a"}, nil
					},
					GetLogbookFn: func(_ context.Context, from, to string, _ []string) ([]homeassistant.LogbookEntry, error) {
						var err error
						if start, err = time.Parse(time.RFC3339, from); err != nil {
							return nil, err
						}
						end, err = time.Parse(time.RFC3339, to)
						return nil, err
					},
					GetHistoryFn: func(_ context.Context, _ []string, from, to time.Time, _ homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
						start, end = from, to
						return nil, nil
					},
				}
				result, err := run(client, hours)
				if err != nil || result.IsError {
					t.Fatalf("call failed: %+v, %v", result, err)
				}
				if got := end.Sub(start).Round(time.Second); got != want {
					t.Errorf("window = %s, want %s", got, want)
				}
			})
		}
	}
}

// TestHandleDebugTrace_LogbookHeadingKeepsFraction pins that the heading names the window asked for.
func TestHandleDebugTrace_LogbookHeadingKeepsFraction(t *testing.T) {
	t.Parallel()

	for hours, want := range map[float64]string{1.5: "(last 1.5 hours)", 6: "(last 6 hours)"} {
		if got := formatDebugLogbookSection(nil, hours, time.UTC); !strings.Contains(got, want) {
			t.Errorf("heading for %v hours lacks %q: %s", hours, want, got)
		}
	}
}
