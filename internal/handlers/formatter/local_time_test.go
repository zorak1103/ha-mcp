package formatter

import (
	"testing"
	"time"
)

func TestFormatLocalTime(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, zone, at, want string
	}{
		{"winter", "Europe/Berlin", "2026-12-25T12:59:00Z", "2026-12-25 13:59"},
		{"summer", "Europe/Berlin", "2026-07-01T12:00:00Z", "2026-07-01 14:00"},
		{"minute before the repeated hour", "Europe/Berlin", "2026-10-24T23:59:00Z", "2026-10-25 01:59"},
		{"first pass starts", "Europe/Berlin", "2026-10-25T00:00:00Z", "2026-10-25 02:00 CEST"},
		{"first pass ends", "Europe/Berlin", "2026-10-25T00:59:59Z", "2026-10-25 02:59 CEST"},
		{"second pass starts", "Europe/Berlin", "2026-10-25T01:00:00Z", "2026-10-25 02:00 CET"},
		{"second pass ends", "Europe/Berlin", "2026-10-25T01:59:59Z", "2026-10-25 02:59 CET"},
		{"after the repeated hour", "Europe/Berlin", "2026-10-25T02:00:00Z", "2026-10-25 03:00"},
		{"clocks forward, before", "Europe/Berlin", "2026-03-29T00:59:00Z", "2026-03-29 01:59"},
		{"clocks forward, after", "Europe/Berlin", "2026-03-29T01:00:00Z", "2026-03-29 03:00"},
		{"half-hour setback, first pass", "Australia/Lord_Howe", "2026-04-04T14:30:00Z", "2026-04-05 01:30 +11"},
		{"half-hour setback, outside", "Australia/Lord_Howe", "2026-04-04T14:29:00Z", "2026-04-05 01:29"},
		{"no clock changes", "UTC", "2026-10-25T00:30:00Z", "2026-10-25 00:30"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			loc, err := time.LoadLocation(tt.zone)
			if err != nil {
				t.Fatalf("LoadLocation() error = %v", err)
			}
			at, err := time.Parse(time.RFC3339, tt.at)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if got := FormatLocalTime(at, loc, MinuteLayout); got != tt.want {
				t.Errorf("FormatLocalTime() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRepeatedWallClock(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatalf("LoadLocation() error = %v", err)
	}
	firstPass := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)
	secondPass := firstPass.Add(time.Hour)
	unique := firstPass.Add(-time.Hour)

	tests := []struct {
		name                string
		at, wantFirst, last time.Time
	}{
		{"first pass", firstPass, firstPass, secondPass},
		{"second pass", secondPass, firstPass, secondPass},
		{"unique time", unique, unique, unique},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			first, last := RepeatedWallClock(tt.at.In(loc))
			if !first.Equal(tt.wantFirst) || !last.Equal(tt.last) {
				t.Errorf("RepeatedWallClock() = %s, %s, want %s, %s", first, last, tt.wantFirst, tt.last)
			}
		})
	}
}
