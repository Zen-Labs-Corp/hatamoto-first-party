package slots

import (
	"fmt"
	"testing"
	"time"
)

func loc(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func span(from, to int) Span { return Span{Start: from, End: to} }

// everyDay gives one set of spans to all seven weekdays.
func everyDay(spans ...Span) map[int][]Span {
	h := map[int][]Span{}
	for d := 1; d <= 7; d++ {
		h[d] = spans
	}
	return h
}

// base is a UTC-zone input for one person, now at 2027-01-01 00:00Z with no
// notice.
func base(l *time.Location, now time.Time, spans ...Span) Input {
	return Input{
		Loc: l, Now: now, StepMin: 15, HorizonDays: 90,
		People: []Person{{ID: 1, Hours: everyDay(spans...)}},
		Busy:   map[Owner]map[int64]bool{},
	}
}

// offered is the plain single-service rule: the start is a candidate, the
// service ends inside its span and the person's cells up to the buffer are
// free. It returns the starts as local "15:04" labels.
func offered(in Input, day time.Time, minutes, buf int) []string {
	var out []string
	p := in.People[0]
	for _, c := range starts(in, p, day) {
		end := c.Start.Add(time.Duration(minutes) * time.Minute)
		if end.After(c.SpanEnd) {
			continue
		}
		if !free(in, Owner{KindStaff, p.ID}, c.Start, end.Add(time.Duration(buf)*time.Minute)) {
			continue
		}
		out = append(out, c.Start.In(in.Loc).Format("15:04"))
	}
	return out
}

func busyRange(in Input, o Owner, s, e time.Time) {
	if in.Busy[o] == nil {
		in.Busy[o] = map[int64]bool{}
	}
	for c := cell(s); c*cellSeconds < e.Unix(); c++ {
		in.Busy[o][c] = true
	}
}

func TestHours(t *testing.T) {
	utc := time.UTC
	in := base(utc, time.Date(2027, 1, 1, 0, 0, 0, 0, utc), span(9*60, 17*60))
	got := offered(in, time.Date(2027, 1, 4, 0, 0, 0, 0, utc), 60, 0)
	if len(got) == 0 || got[0] != "09:00" || got[len(got)-1] != "16:00" {
		t.Errorf("offered = %v", got)
	}
	if len(got) != 29 {
		t.Errorf("%d starts, want 29 (09:00 to 16:00 every 15 min)", len(got))
	}
}

func TestBreak(t *testing.T) {
	utc := time.UTC
	in := base(utc, time.Date(2027, 1, 1, 0, 0, 0, 0, utc), span(9*60, 12*60), span(13*60, 17*60))
	got := offered(in, time.Date(2027, 1, 4, 0, 0, 0, 0, utc), 60, 0)
	has := map[string]bool{}
	for _, g := range got {
		has[g] = true
	}
	if has["11:15"] || has["11:45"] || has["12:00"] || has["12:45"] {
		t.Errorf("a start crosses or sits in the break: %v", got)
	}
	if !has["11:00"] || !has["13:00"] || !has["16:00"] || has["16:15"] {
		t.Errorf("edges wrong: %v", got)
	}
}

func TestBusy(t *testing.T) {
	utc := time.UTC
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, utc)
	in := base(utc, now, span(9*60, 17*60))
	day := time.Date(2027, 1, 4, 0, 0, 0, 0, utc)
	busyRange(in, Owner{KindStaff, 1}, time.Date(2027, 1, 4, 10, 0, 0, 0, utc), time.Date(2027, 1, 4, 11, 0, 0, 0, utc))
	got := offered(in, day, 60, 0)
	has := map[string]bool{}
	for _, g := range got {
		has[g] = true
	}
	for _, drop := range []string{"09:15", "09:30", "09:45", "10:00", "10:45"} {
		if has[drop] {
			t.Errorf("%s offered over busy cells", drop)
		}
	}
	if !has["09:00"] || !has["11:00"] {
		t.Errorf("09:00 and 11:00 must stay: %v", got)
	}
}

func TestNotice(t *testing.T) {
	utc := time.UTC
	in := base(utc, time.Date(2027, 1, 4, 9, 10, 0, 0, utc), span(9*60, 17*60))
	in.NoticeMin = 120
	got := offered(in, time.Date(2027, 1, 4, 0, 0, 0, 0, utc), 60, 0)
	if len(got) == 0 || got[0] != "11:15" {
		t.Errorf("first = %v, want 11:15", got)
	}
}

func TestHorizon(t *testing.T) {
	utc := time.UTC
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, utc)
	in := base(utc, now, span(9*60, 17*60))
	today := time.Date(2027, 1, 1, 0, 0, 0, 0, utc)
	if got := offered(in, today.AddDate(0, 0, 90), 60, 0); len(got) == 0 {
		t.Error("day 90 has no slots")
	}
	if got := offered(in, today.AddDate(0, 0, 91), 60, 0); len(got) != 0 {
		t.Errorf("day 91 has slots: %v", got)
	}
}

func TestPastDay(t *testing.T) {
	utc := time.UTC
	in := base(utc, time.Date(2027, 1, 4, 20, 0, 0, 0, utc), span(9*60, 17*60))
	if got := offered(in, time.Date(2027, 1, 4, 0, 0, 0, 0, utc), 60, 0); len(got) != 0 {
		t.Errorf("slots in the past: %v", got)
	}
}

// dstCase checks one clock-change day with a 00:00-04:00 span.
type dstCase struct {
	name, zone string
	day        time.Time
	wallStarts int // 16 at step 15, less the skipped wall times
	absent     []string
}

func TestDST(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	cases := []dstCase{
		{"dst_london_spring", "Europe/London", d(2027, 3, 28), 12, []string{"01:00", "01:15", "01:30", "01:45"}},
		{"dst_london_autumn", "Europe/London", d(2027, 10, 31), 16, nil},
		{"dst_ny_spring", "America/New_York", d(2027, 3, 14), 12, []string{"02:00", "02:15", "02:30", "02:45"}},
		{"dst_ny_autumn", "America/New_York", d(2027, 11, 7), 16, nil},
		{"normal_london", "Europe/London", d(2027, 6, 1), 16, nil},
		{"normal_ny", "America/New_York", d(2027, 6, 1), 16, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := loc(t, c.zone)
			in := base(l, c.day.AddDate(0, 0, -10), span(0, 240))
			got := offered(in, c.day, 15, 0)
			if len(got) != c.wallStarts {
				t.Errorf("%d starts %v, want %d", len(got), got, c.wallStarts)
			}
			seen := map[string]int{}
			for _, g := range got {
				seen[g]++
			}
			for w, n := range seen {
				if n != 1 {
					t.Errorf("%s offered %d times", w, n)
				}
			}
			for _, a := range c.absent {
				if seen[a] != 0 {
					t.Errorf("%s exists in the gap but is offered", a)
				}
			}
			for _, cd := range starts(in, in.People[0], c.day) {
				if cd.Start.Unix()%300 != 0 {
					t.Errorf("%v is off the 5-minute grid", cd.Start)
				}
			}
		})
	}
}

func TestDSTNormalDayInstants(t *testing.T) {
	for _, z := range []string{"Europe/London", "America/New_York"} {
		l := loc(t, z)
		day := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
		in := base(l, day.AddDate(0, 0, -10), span(9*60, 10*60))
		for _, c := range starts(in, in.People[0], day) {
			want := time.Date(2027, 6, 1, c.Start.In(l).Hour(), c.Start.In(l).Minute(), 0, 0, l)
			if !c.Start.Equal(want) {
				t.Errorf("%s: %v != %v", z, c.Start, want)
			}
		}
	}
}

// TestDSTElapsed: durations are elapsed minutes, and the span end is a real
// instant.
func TestDSTElapsed(t *testing.T) {
	l := loc(t, "Europe/London")
	day := time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC)
	in := base(l, day.AddDate(0, 0, -10), span(0, 240))
	var c cand
	for _, x := range starts(in, in.People[0], day) {
		if x.Start.In(l).Format("15:04") == "00:45" {
			c = x
		}
	}
	end := c.Start.Add(60 * time.Minute)
	if got := end.In(l).Format("15:04"); got != "02:45" {
		t.Errorf("00:45 plus 60 min ends %s local, want 02:45", got)
	}
	if got := c.SpanEnd.Sub(c.Start); got != 2*time.Hour+15*time.Minute {
		t.Errorf("span end is %v after 00:45, want 2h15m (04:00 local is 03:00 GMT)", got)
	}
	// 03:00 local with 60 min ends at 04:00 local: still inside the span.
	got := offered(in, day, 60, 0)
	if last := got[len(got)-1]; last != "03:00" {
		t.Errorf("last 60 min start = %s, want 03:00 (got %v)", last, fmt.Sprint(got))
	}
}
