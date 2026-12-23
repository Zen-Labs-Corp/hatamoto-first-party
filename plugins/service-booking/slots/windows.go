package slots

import "time"

// Window is an arrival window of a visit at the customer's address, in local
// minutes from midnight (multiples of 5, StartMin < EndMin <= 1440).
type Window struct {
	Label            string
	StartMin, EndMin int
}

// Bounds is the window's [start, end) instants on the local day of day; an
// EndMin of 1440 is the next local midnight.
func (w Window) Bounds(day time.Time, loc *time.Location) (time.Time, time.Time) {
	return localInstant(day, w.StartMin, loc), localInstant(day, w.EndMin, loc)
}

// minuteOf is the local minute from midnight of t in loc.
func minuteOf(t time.Time, loc *time.Location) int {
	l := t.In(loc)
	return l.Hour()*60 + l.Minute()
}

// InWindow keeps the slots whose start lies in [w.StartMin, w.EndMin) of its
// local day in loc.
func InWindow(day []Slot, w Window, loc *time.Location) []Slot {
	var out []Slot
	for _, s := range day {
		if m := minuteOf(s.Start, loc); m >= w.StartMin && m < w.EndMin {
			out = append(out, s)
		}
	}
	return out
}

// WindowOf is the index of the first window holding start, or -1.
func WindowOf(ws []Window, start time.Time, loc *time.Location) int {
	m := minuteOf(start, loc)
	for i, w := range ws {
		if m >= w.StartMin && m < w.EndMin {
			return i
		}
	}
	return -1
}
