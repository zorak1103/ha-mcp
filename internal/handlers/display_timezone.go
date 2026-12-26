package handlers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// displayLocation returns the Home Assistant instance's time zone for showing timestamps. It
// falls back to UTC, never to this process's own zone, when the config cannot be read or names
// a zone the time zone database does not know. The result's String() is the label to show.
func displayLocation(ctx context.Context, client homeassistant.Client) *time.Location {
	cfg, err := client.GetConfig(ctx)
	if err != nil {
		return time.UTC
	}
	return locationFromConfig(cfg)
}

// locationFromConfig is displayLocation for a caller that has already read the config.
func locationFromConfig(cfg *homeassistant.Config) *time.Location {
	if cfg == nil {
		return time.UTC
	}
	loc, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// naturalTimesLine names the zone of the timestamps below it.
func naturalTimesLine(loc *time.Location) string {
	return fmt.Sprintf("Times in %s.", loc)
}

// naturalTimesHeader is naturalTimesLine as the first paragraph of an output.
func naturalTimesHeader(loc *time.Location) string {
	return naturalTimesLine(loc) + "\n\n"
}

// formatTimeRange renders a query window in loc, naming the zone once at the end.
func formatTimeRange(start, end time.Time, loc *time.Location) string {
	return fmt.Sprintf("%s to %s (%s)",
		formatter.FormatLocalTime(start, loc, formatter.MinuteLayout),
		formatter.FormatLocalTime(end, loc, formatter.MinuteLayout), loc)
}

// parseLocalTime reads a time argument: RFC 3339, or a time without an offset in loc, as ISO 8601
// or as output shows it ("2026-12-25 13:05", seconds optional). Of the two instants of a repeated
// wall clock time it returns the last one if last is set, else the first one, unless the zone
// abbreviation output appends ("02:30 CET") names one of them.
func parseLocalTime(s string, loc *time.Location, last bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}

	const dateLen = len(time.DateOnly)
	clock := s
	if len(s) > dateLen && s[dateLen] == ' ' {
		clock = s[:dateLen] + "T" + s[dateLen+1:]
	}
	clock, abbreviation, _ := strings.Cut(clock, " ")

	t, err := time.ParseInLocation("2006-01-02T15:04:05", clock, loc)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04", clock, loc)
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not an ISO 8601 time such as 2024-01-15T10:00:00", s)
	}

	first, final := formatter.RepeatedWallClock(t)
	if abbreviation != "" {
		for _, candidate := range []time.Time{first, final} {
			if name, _ := candidate.Zone(); name == abbreviation {
				return candidate, nil
			}
		}
		return time.Time{}, fmt.Errorf("%q: %q does not apply at that time in %s; use an offset such as +01:00", s, abbreviation, loc)
	}
	if last {
		return final, nil
	}
	return first, nil
}
