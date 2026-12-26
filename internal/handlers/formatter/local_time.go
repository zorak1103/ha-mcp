package formatter

import "time"

// MinuteLayout is the timestamp layout of natural output. It carries no offset, so output
// using it must name the zone once.
const MinuteLayout = "2006-01-02 15:04"

// FormatLocalTime renders t in loc with a layout that has no offset. A wall clock time that
// occurs twice, when the clocks are set back, gets the zone abbreviation (CEST, CET) appended.
func FormatLocalTime(t time.Time, loc *time.Location, layout string) string {
	t = t.In(loc)
	if isRepeatedWallClock(t) {
		layout += " MST"
	}
	return t.Format(layout)
}

// isRepeatedWallClock reports whether another instant shows the same wall clock time in t's
// location: t is within the setback before the clocks go back, or within it afterwards.
func isRepeatedWallClock(t time.Time) bool {
	_, offset := t.Zone()
	start, end := t.ZoneBounds()
	if !end.IsZero() {
		_, next := end.Zone()
		if setback := time.Duration(offset-next) * time.Second; setback > 0 && !t.Before(end.Add(-setback)) {
			return true
		}
	}
	if !start.IsZero() {
		_, prev := start.Add(-time.Second).Zone()
		if setback := time.Duration(prev-offset) * time.Second; setback > 0 && t.Before(start.Add(setback)) {
			return true
		}
	}
	return false
}
