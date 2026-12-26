package handlers

import (
	"context"
	"fmt"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// displayLocation returns the Home Assistant instance's time zone for showing timestamps. It
// falls back to UTC, never to this process's own zone, when the config cannot be read or names
// a zone the time zone database does not know. The result's String() is the label to show.
func displayLocation(ctx context.Context, client homeassistant.Client) *time.Location {
	cfg, err := client.GetConfig(ctx)
	if err != nil || cfg == nil {
		return time.UTC
	}
	loc, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// naturalTimesHeader is the line that names the zone of all timestamps below it.
func naturalTimesHeader(loc *time.Location) string {
	return fmt.Sprintf("Times in %s.\n\n", loc)
}

// formatTimeRange renders a query window in loc, naming the zone once at the end.
func formatTimeRange(start, end time.Time, loc *time.Location) string {
	return fmt.Sprintf("%s to %s (%s)",
		formatter.FormatLocalTime(start, loc, formatter.MinuteLayout),
		formatter.FormatLocalTime(end, loc, formatter.MinuteLayout), loc)
}
