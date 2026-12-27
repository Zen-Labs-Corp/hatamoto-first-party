// Package slots computes the bookable start times of an hourly room. It is
// pure Go: no host calls, no package-level state, every time zone is passed in.
package slots

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Window is one opening of a weekday, in the local clock of the room.
type Window struct {
	Day           time.Weekday
	Opens, Closes string // "HH:MM", Closes after Opens
}

// Rules are the booking rules of one room.
type Rules struct {
	Open                         []Window
	Step, Min, Max, Buffer, Lead time.Duration
	HorizonDays                  int
}

// Busy is a span the room is not free: a booking (Buffered, the buffer applies
// after it) or an owner block or class session (plain overlap).
type Busy struct {
	Start, End time.Time
	Buffered   bool
}

// Slot is one start time of a day.
type Slot struct {
	Start, End time.Time
	Label      string // local "15:04"
	Free       bool
	Why        string // "", "past" or "taken"
}

// Reasons a request is refused.
var (
	ErrClosed  = errors.New("closed")
	ErrLead    = errors.New("lead")
	ErrHorizon = errors.New("horizon")
	ErrLength  = errors.New("length")
	ErrStep    = errors.New("step")
	ErrTaken   = errors.New("taken")
)

// ParseHM parses "HH:MM" (00:00..23:59) strictly.
func ParseHM(v string) (h, m int, ok bool) {
	if len(v) != 5 || v[2] != ':' {
		return 0, 0, false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if v[i] < '0' || v[i] > '9' {
			return 0, 0, false
		}
	}
	h, m = int(v[0]-'0')*10+int(v[1]-'0'), int(v[3]-'0')*10+int(v[4]-'0')
	return h, m, h <= 23 && m <= 59
}

// Overlaps reports whether [s, e) collides with b; buf is the room buffer and
// only applies to a buffered b: s < b.End+buf && e+buf > b.Start.
func Overlaps(s, e time.Time, b Busy, buf time.Duration) bool {
	if !b.Buffered {
		buf = 0
	}
	return s.Before(b.End.Add(buf)) && e.Add(buf).After(b.Start)
}

// wallStart is the instant of a local wall time: the first one when the time
// happens twice (clocks back), ok=false when it never happens (clocks forward).
func wallStart(y int, mo time.Month, d, h, m int, loc *time.Location) (time.Time, bool) {
	t := time.Date(y, mo, d, h, m, 0, 0, loc)
	if t.Hour() != h || t.Minute() != m || t.Day() != d {
		return time.Time{}, false
	}
	for _, back := range []time.Duration{time.Hour, 30 * time.Minute} {
		if e := t.Add(-back); e.Hour() == h && e.Minute() == m && e.Day() == d {
			return e, true
		}
	}
	return t, true
}

// opening is one window of a day as minutes of the local clock and the closing instant.
type opening struct {
	opens, closes int
	closesAt      time.Time
}

func openings(y int, mo time.Month, d int, loc *time.Location, r Rules) []opening {
	wd := time.Date(y, mo, d, 12, 0, 0, 0, loc).Weekday()
	var out []opening
	for _, w := range r.Open {
		oh, om, ok1 := ParseHM(w.Opens)
		ch, cm, ok2 := ParseHM(w.Closes)
		if w.Day != wd || !ok1 || !ok2 || ch*60+cm <= oh*60+om {
			continue
		}
		out = append(out, opening{opens: oh*60 + om, closes: ch*60 + cm, closesAt: time.Date(y, mo, d, ch, cm, 0, 0, loc)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].opens < out[j].opens })
	return out
}

func validLength(r Rules, length time.Duration) error {
	if length < r.Min || length > r.Max || length <= 0 {
		return ErrLength
	}
	if r.Step <= 0 || length%r.Step != 0 {
		return ErrStep
	}
	return nil
}

// refuse is the lead, horizon and overlap check shared by Starts and Check.
func refuse(start, end time.Time, loc *time.Location, r Rules, busy []Busy, now time.Time) error {
	if start.Before(now.Add(r.Lead)) {
		return ErrLead
	}
	ny, nm, nd := now.In(loc).Date()
	if !start.Before(time.Date(ny, nm, nd+r.HorizonDays+1, 0, 0, 0, 0, loc)) {
		return ErrHorizon
	}
	for _, b := range busy {
		if Overlaps(start, end, b, r.Buffer) {
			return ErrTaken
		}
	}
	return nil
}

// Starts lists every start of the local day y-mo-d for length, in clock order.
// Starts run from Opens by Step while start+length is not after the Closes
// instant. A wall time that does not exist is skipped; one that happens twice
// takes its first instant. A start is not Free ("past") inside the lead time or
// beyond the horizon, and ("taken") when it overlaps busy.
func Starts(y int, mo time.Month, d int, loc *time.Location, r Rules, busy []Busy, length time.Duration, now time.Time) []Slot {
	if validLength(r, length) != nil {
		return nil
	}
	var out []Slot
	for _, o := range openings(y, mo, d, loc, r) {
		for wall := o.opens; wall < o.closes; wall += int(r.Step / time.Minute) {
			start, ok := wallStart(y, mo, d, wall/60, wall%60, loc)
			if !ok {
				continue
			}
			end := start.Add(length)
			if end.After(o.closesAt) {
				break
			}
			s := Slot{Start: start, End: end, Label: fmt.Sprintf("%02d:%02d", wall/60, wall%60)}
			switch refuse(start, end, loc, r, busy, now) {
			case nil:
				s.Free = true
			case ErrTaken:
				s.Why = "taken"
			default:
				s.Why = "past"
			}
			out = append(out, s)
		}
	}
	return out
}

// Check validates one requested start, in the order closed, length, step,
// lead, horizon, taken.
func Check(start time.Time, loc *time.Location, r Rules, busy []Busy, length time.Duration, now time.Time) error {
	ls := start.In(loc)
	y, mo, d := ls.Date()
	wall := ls.Hour()*60 + ls.Minute()
	var in *opening
	for _, o := range openings(y, mo, d, loc, r) {
		if wall >= o.opens && wall < o.closes {
			o := o
			in = &o
			break
		}
	}
	if in == nil {
		return ErrClosed
	}
	if err := validLength(r, length); err != nil {
		return err
	}
	if first, _ := wallStart(y, mo, d, ls.Hour(), ls.Minute(), loc); !start.Equal(first) || ls.Second() != 0 || ls.Nanosecond() != 0 || (wall-in.opens)%int(r.Step/time.Minute) != 0 {
		return ErrStep
	}
	end := start.Add(length)
	if end.After(in.closesAt) {
		return ErrClosed
	}
	return refuse(start, end, loc, r, busy, now)
}
