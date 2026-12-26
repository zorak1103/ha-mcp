package formatter

import "time"

// MinuteLayout is the timestamp layout of natural output. It carries no offset, so output
// using it must name the zone once.
const MinuteLayout = "2006-01-02 15:04"

// FormatLocalTime renders t in loc with a layout that has no offset. A wall clock time that
// occurs twice, when the clocks are set back, gets the zone abbreviation (CEST, CET) appended.
func FormatLocalTime(t time.Time, loc *time.Location, layout string) string {
	t = t.In(loc)
	if first, last := RepeatedWallClock(t); !first.Equal(last) {
		layout += " MST"
	}
	return t.Format(layout)
}

// RepeatedWallClock returns the first and the last instant showing t's wall clock time in t's
// location. They differ only for a time that occurs twice because the clocks are set back.
func RepeatedWallClock(t time.Time) (first, last time.Time) {
	_, offset := t.Zone()
	start, end := t.ZoneBounds()
	if !end.IsZero() {
		_, next := end.Zone()
		if setback := time.Duration(offset-next) * time.Second; setback > 0 && !t.Before(end.Add(-setback)) {
			return t, t.Add(setback)
		}
	}
	if !start.IsZero() {
		_, prev := start.Add(-time.Second).Zone()
		if setback := time.Duration(prev-offset) * time.Second; setback > 0 && t.Before(start.Add(setback)) {
			return t.Add(-setback), t
		}
	}
	return t, t
}
