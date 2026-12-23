// Package slots is the pure slot engine of service-booking: it turns working
// hours, busy cells and a visit into the start times a client can pick. It
// makes no host call and knows nothing of the database.
//
// Time is handled in 5-minute UTC cells (unix/300), the same grid as
// sbk_cells. Start candidates are walked in local wall-clock minutes and then
// turned into instants, so a day that has a clock change keeps its real
// length (see starts).
package slots

import (
	"sort"
	"time"
	_ "time/tzdata" // wasm has no zoneinfo; tests and the plugin agree
)

const (
	// KindStaff and KindResource are the sbk_cells owner kinds.
	KindStaff    = "staff"
	KindResource = "resource"

	cellSeconds = 300
)

// Span is a working span in local minutes from midnight (multiples of 5).
// The end may be 1440 (the next midnight).
type Span struct{ Start, End int }

// Owner is a person or a room.
type Owner struct {
	Kind string
	ID   int64
}

// Person is one bookable team member. Hours maps an ISO weekday (Monday 1 to
// Sunday 7) to the working spans of that day; the gap between two spans is a
// break.
type Person struct {
	ID    int64
	Hours map[int][]Span
}

// Override is a per-person change of a service. Minutes 0 means no change of
// the duration. Has says PriceCents is set (0 is a valid price).
type Override struct {
	Minutes    int
	PriceCents int64
	Has        bool
}

// Service is one chosen service with the rules that matter for timing.
type Service struct {
	ID         string
	Name       string
	Minutes    int
	BufferMin  int
	PriceCents int64
	// TravelMin is kept free for the person before and after the visit (a
	// visit at the customer's address); 0 for everything else.
	TravelMin int
	// Staff lists the people who do it; empty means everyone.
	Staff []int64
	// Overrides is per person.
	Overrides map[int64]Override
	// Resources is the room list in order (sort, name, id); empty means no
	// room is needed.
	Resources []int64
}

// Input is everything the engine needs. The caller loads Loc and fills the
// rest from one availability read.
type Input struct {
	Loc         *time.Location
	Now         time.Time
	StepMin     int
	NoticeMin   int
	HorizonDays int
	// People are in team order.
	People []Person
	// Services are the chosen services, in visit order.
	Services []Service
	// Busy holds the live cells per owner (cell index = unix/300).
	Busy map[Owner]map[int64]bool
	// StaffID is the chosen person; 0 means anyone.
	StaffID int64
}

// cand is one start candidate and the end of the working span it lies in.
type cand struct {
	Start   time.Time
	SpanEnd time.Time
}

func cell(t time.Time) int64 { return t.Unix() / cellSeconds }

// free reports that no cell of o in [s, e) is busy.
func free(in Input, o Owner, s, e time.Time) bool {
	busy := in.Busy[o]
	if len(busy) == 0 {
		return true
	}
	for c := cell(s); c*cellSeconds < e.Unix(); c++ {
		if busy[c] {
			return false
		}
	}
	return true
}

// dateOf is the calendar date of t as a UTC midnight, the day key used for
// weekday and horizon maths (the zone of t is kept: the date is read there).
func dateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func isoWeekday(day time.Time) int {
	if w := int(day.Weekday()); w != 0 {
		return w
	}
	return 7
}

// earliest is the first instant a visit may start: now plus the notice,
// rounded up to a whole cell.
func earliest(in Input) time.Time {
	t := in.Now.Add(time.Duration(in.NoticeMin) * time.Minute)
	if r := t.Unix() % cellSeconds; r != 0 || t.Nanosecond() != 0 {
		t = time.Unix(t.Unix()-r+cellSeconds, 0)
	}
	return t
}

// lastDay is the last bookable date (UTC midnight marker): the local today
// plus the horizon.
func lastDay(in Input) time.Time {
	return dateOf(in.Now.In(in.Loc)).AddDate(0, 0, in.HorizonDays)
}

// starts lists the start candidates of one local day for one person, in
// order. A candidate is a wall-clock minute inside a span, every StepMin from
// local midnight. It is dropped when:
//   - its instant does not read back as the same wall time (the hour skipped
//     by a clock change forward);
//   - the instant is not on the 5-minute grid;
//   - it is before the notice limit.
//
// A wall time repeated by a clock change back is offered once, at its first
// occurrence. A day after the horizon has no candidates.
func starts(in Input, p Person, day time.Time) []cand {
	d := dateOf(day)
	if d.After(lastDay(in)) || in.StepMin <= 0 {
		return nil
	}
	spans := append([]Span(nil), p.Hours[isoWeekday(d)]...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	min := earliest(in)
	var out []cand
	for _, sp := range spans {
		end := localInstant(d, sp.End, in.Loc)
		for m := 0; m < sp.End; m += in.StepMin {
			if m < sp.Start {
				continue
			}
			t := localInstant(d, m, in.Loc)
			if l := t.In(in.Loc); l.Hour()*60+l.Minute() != m || l.Day() != d.Day() {
				continue
			}
			if t.Unix()%cellSeconds != 0 || t.Before(min) {
				continue
			}
			out = append(out, cand{Start: t, SpanEnd: end})
		}
	}
	return out
}

// localInstant is the instant of min minutes after local midnight of day in
// loc; 24:00 is the next local midnight.
func localInstant(day time.Time, min int, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), min/60, min%60, 0, 0, loc)
}
