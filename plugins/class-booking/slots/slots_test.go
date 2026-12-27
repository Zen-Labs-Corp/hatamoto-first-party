package slots

import (
	"errors"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"
)

func loc(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func at(l *time.Location, y int, m time.Month, d, h, mi int) time.Time {
	return time.Date(y, m, d, h, mi, 0, 0, l)
}

// every weekday open from..to.
func openAll(from, to string) []Window {
	var w []Window
	for d := time.Sunday; d <= time.Saturday; d++ {
		w = append(w, Window{Day: d, Opens: from, Closes: to})
	}
	return w
}

func rules(w []Window) Rules {
	return Rules{Open: w, Step: 30 * time.Minute, Min: 30 * time.Minute, Max: 8 * time.Hour, HorizonDays: 60}
}

func labels(s []Slot, freeOnly bool) []string {
	var out []string
	for _, x := range s {
		if !freeOnly || x.Free {
			out = append(out, x.Label)
		}
	}
	return out
}

func TestStartsPlainDay(t *testing.T) {
	utc := time.UTC
	now := at(utc, 2026, 1, 1, 0, 0)
	got := Starts(2026, 2, 3, utc, rules(openAll("08:00", "18:00")), nil, 2*time.Hour, now)
	if len(got) != 17 || got[0].Label != "08:00" || got[len(got)-1].Label != "16:00" {
		t.Fatalf("starts = %v", labels(got, false))
	}
	if !got[0].End.Equal(at(utc, 2026, 2, 3, 10, 0)) || !got[0].Free {
		t.Errorf("first slot = %+v", got[0])
	}
}

func TestStartsDSTForward(t *testing.T) {
	berlin := loc(t, "Europe/Berlin")
	now := at(berlin, 2026, 3, 1, 0, 0)
	r := rules([]Window{{Day: time.Sunday, Opens: "00:00", Closes: "06:00"}})
	got := Starts(2026, 3, 29, berlin, r, nil, time.Hour, now)
	if l := labels(got, false); slices.Contains(l, "02:00") || slices.Contains(l, "02:30") || !slices.Contains(l, "01:30") || !slices.Contains(l, "03:00") {
		t.Fatalf("starts = %v", l)
	}
	for _, s := range got {
		if s.Label == "01:30" && s.End.In(berlin).Format("15:04") != "03:30" {
			t.Errorf("01:30 + 60 min ends %s, want 03:30", s.End.In(berlin).Format("15:04"))
		}
	}
	if err := Check(at(berlin, 2026, 3, 29, 1, 30), berlin, r, nil, time.Hour, now); err != nil {
		t.Errorf("Check 01:30 = %v", err)
	}
}

func TestStartsDSTBack(t *testing.T) {
	berlin := loc(t, "Europe/Berlin")
	now := at(berlin, 2026, 10, 1, 0, 0)
	r := rules([]Window{{Day: time.Sunday, Opens: "00:00", Closes: "06:00"}})
	got := Starts(2026, 10, 25, berlin, r, nil, time.Hour, now)
	n := 0
	for _, s := range got {
		if s.Label == "02:00" {
			n++
			if s.Start.UTC().Format("15:04") != "00:00" {
				t.Errorf("02:00 = %s UTC, want the first instant 00:00", s.Start.UTC().Format("15:04"))
			}
		}
		if s.Label == "01:30" && s.End.UTC().Format("15:04") != "00:30" {
			t.Errorf("01:30 + 60 min ends %s UTC, want 00:30", s.End.UTC().Format("15:04"))
		}
		if s.Label == "02:30" && s.End.UTC().Format("15:04") != "01:30" {
			t.Errorf("02:30 + 60 min ends %s UTC, want 01:30 (real duration)", s.End.UTC().Format("15:04"))
		}
	}
	if n != 1 {
		t.Errorf("02:00 listed %d times, want 1", n)
	}
	// 00:00 UTC is the first 02:00 local, 01:00 UTC the second: not a start.
	first, second := at(time.UTC, 2026, 10, 25, 0, 0), at(time.UTC, 2026, 10, 25, 1, 0)
	if first.In(berlin).Format("15:04") != "02:00" || second.In(berlin).Format("15:04") != "02:00" {
		t.Fatal("zone data: no repeated hour")
	}
	if err := Check(second, berlin, r, nil, time.Hour, now); !errors.Is(err, ErrStep) {
		t.Errorf("Check second 02:00 = %v, want step", err)
	}
	if err := Check(first, berlin, r, nil, time.Hour, now); err != nil {
		t.Errorf("Check first 02:00 = %v", err)
	}
}

func TestStartsNewYork(t *testing.T) {
	ny := loc(t, "America/New_York")
	now := at(ny, 2026, 1, 1, 0, 0)
	got := Starts(2026, 3, 8, ny, rules([]Window{{Day: time.Sunday, Opens: "01:00", Closes: "04:00"}}), nil, 30*time.Minute, now)
	if l := labels(got, false); !slices.Equal(l, []string{"01:00", "01:30", "03:00", "03:30"}) {
		t.Fatalf("starts = %v", l)
	}
}

func TestBuffer(t *testing.T) {
	utc := time.UTC
	now := at(utc, 2026, 1, 1, 0, 0)
	r := rules(openAll("08:00", "18:00"))
	r.Buffer = 15 * time.Minute
	r.Step = 15 * time.Minute
	booking := Busy{Start: at(utc, 2026, 2, 3, 10, 0), End: at(utc, 2026, 2, 3, 11, 0), Buffered: true}
	free := labels(Starts(2026, 2, 3, utc, r, []Busy{booking}, time.Hour, now), true)
	for _, l := range []string{"08:30", "08:45", "11:15"} {
		if !slices.Contains(free, l) {
			t.Errorf("%s is not free: %v", l, free)
		}
	}
	for _, l := range []string{"09:00", "10:00", "10:45", "11:00"} {
		if slices.Contains(free, l) {
			t.Errorf("%s is free next to a buffered booking", l)
		}
	}
	block := Busy{Start: at(utc, 2026, 2, 3, 12, 0), End: at(utc, 2026, 2, 3, 13, 0)}
	free = labels(Starts(2026, 2, 3, utc, r, []Busy{block}, time.Hour, now), true)
	if !slices.Contains(free, "13:00") || !slices.Contains(free, "10:45") || slices.Contains(free, "11:15") {
		t.Errorf("block frees 13:00 and 11:00 exactly: %v", free)
	}
	if !slices.Contains(free, "11:00") {
		t.Errorf("11:00-12:00 touches the block without overlap: %v", free)
	}
}

func TestStepAndLength(t *testing.T) {
	utc := time.UTC
	now := at(utc, 2026, 1, 1, 0, 0)
	r := rules(openAll("08:00", "18:00"))
	for _, c := range []struct {
		name   string
		step   time.Duration
		start  time.Time
		length time.Duration
		want   error
	}{
		{"hour grid ok", time.Hour, at(utc, 2026, 2, 3, 9, 0), time.Hour, nil},
		{"hour grid off", time.Hour, at(utc, 2026, 2, 3, 9, 30), time.Hour, ErrStep},
		{"quarter grid ok", 15 * time.Minute, at(utc, 2026, 2, 3, 9, 45), 45 * time.Minute, nil},
		{"length off the step", time.Hour, at(utc, 2026, 2, 3, 9, 0), 90 * time.Minute, ErrStep},
		{"length below min", 15 * time.Minute, at(utc, 2026, 2, 3, 9, 0), 15 * time.Minute, ErrLength},
		{"length above max", 30 * time.Minute, at(utc, 2026, 2, 3, 8, 0), 9 * time.Hour, ErrLength},
		{"seconds", 30 * time.Minute, at(utc, 2026, 2, 3, 9, 0).Add(time.Second), time.Hour, ErrStep},
	} {
		t.Run(c.name, func(t *testing.T) {
			rr := r
			rr.Step = c.step
			if got := Check(c.start, utc, rr, nil, c.length, now); !errors.Is(got, c.want) {
				t.Errorf("Check = %v, want %v", got, c.want)
			}
		})
	}
	if got := Starts(2026, 2, 3, utc, r, nil, 15*time.Minute, now); got != nil {
		t.Errorf("Starts below min = %v", got)
	}
}

func TestLeadAndHorizon(t *testing.T) {
	utc := time.UTC
	now := at(utc, 2026, 2, 3, 9, 10)
	r := rules(openAll("08:00", "18:00"))
	r.Lead = time.Hour
	if err := Check(at(utc, 2026, 2, 3, 9, 30), utc, r, nil, time.Hour, now); !errors.Is(err, ErrLead) {
		t.Errorf("start in 20 minutes = %v, want lead", err)
	}
	if err := Check(at(utc, 2026, 2, 3, 10, 30), utc, r, nil, time.Hour, now); err != nil {
		t.Errorf("start in 80 minutes = %v", err)
	}
	got := Starts(2026, 2, 3, utc, r, nil, time.Hour, now)
	for _, s := range got {
		if s.Label == "09:30" && (s.Free || s.Why != "past") {
			t.Errorf("09:30 = %+v, want past", s)
		}
		if s.Label == "10:30" && !s.Free {
			t.Errorf("10:30 = %+v, want free", s)
		}
	}
	last := time.Date(2026, 2, 3+60, 10, 0, 0, 0, utc)
	if err := Check(last, utc, r, nil, time.Hour, now); err != nil {
		t.Errorf("day 60 = %v", err)
	}
	if err := Check(last.AddDate(0, 0, 1), utc, r, nil, time.Hour, now); !errors.Is(err, ErrHorizon) {
		t.Errorf("day 61 = %v, want horizon", err)
	}
	far := last.AddDate(0, 0, 1)
	for _, s := range Starts(far.Year(), far.Month(), far.Day(), utc, r, nil, time.Hour, now) {
		if s.Free || s.Why != "past" {
			t.Fatalf("beyond the horizon: %+v", s)
		}
	}
}

func TestClosed(t *testing.T) {
	utc := time.UTC
	now := at(utc, 2026, 1, 1, 0, 0)
	r := rules([]Window{{Day: time.Tuesday, Opens: "08:00", Closes: "12:00"}, {Day: time.Tuesday, Opens: "13:00", Closes: "17:00"}})
	// 2026-02-03 is a Tuesday, 02-04 a Wednesday.
	if err := Check(at(utc, 2026, 2, 4, 9, 0), utc, r, nil, time.Hour, now); !errors.Is(err, ErrClosed) {
		t.Errorf("closed weekday = %v", err)
	}
	if got := Starts(2026, 2, 4, utc, r, nil, time.Hour, now); len(got) != 0 {
		t.Errorf("closed weekday lists %v", labels(got, false))
	}
	if err := Check(at(utc, 2026, 2, 3, 11, 30), utc, r, nil, time.Hour, now); !errors.Is(err, ErrClosed) {
		t.Errorf("past closing = %v", err)
	}
	if err := Check(at(utc, 2026, 2, 3, 12, 30), utc, r, nil, time.Hour, now); !errors.Is(err, ErrClosed) {
		t.Errorf("in the gap = %v", err)
	}
	if err := Check(at(utc, 2026, 2, 3, 16, 0), utc, r, nil, time.Hour, now); err != nil {
		t.Errorf("last fitting start = %v", err)
	}
	if l := labels(Starts(2026, 2, 3, utc, r, nil, 2*time.Hour, now), false); !slices.Equal(l, []string{"08:00", "08:30", "09:00", "09:30", "10:00", "13:00", "13:30", "14:00", "14:30", "15:00"}) {
		t.Errorf("two windows = %v", l)
	}
}

func TestTakenAndClassSession(t *testing.T) {
	utc := time.UTC
	now := at(utc, 2026, 1, 1, 0, 0)
	r := rules(openAll("08:00", "18:00"))
	busy := []Busy{{Start: at(utc, 2026, 2, 3, 12, 0), End: at(utc, 2026, 2, 3, 13, 0)}}
	if err := Check(at(utc, 2026, 2, 3, 11, 30), utc, r, busy, time.Hour, now); !errors.Is(err, ErrTaken) {
		t.Errorf("overlap = %v, want taken", err)
	}
	for _, s := range Starts(2026, 2, 3, utc, r, busy, time.Hour, now) {
		if (s.Label == "11:30" || s.Label == "12:30") && (s.Free || s.Why != "taken") {
			t.Errorf("%s = %+v, want taken", s.Label, s)
		}
	}
}

func TestParseHM(t *testing.T) {
	for v, want := range map[string]bool{"00:00": true, "23:59": true, "24:00": false, "9:00": false, "09:60": false, "0900": false, "ab:cd": false, "": false} {
		if _, _, ok := ParseHM(v); ok != want {
			t.Errorf("ParseHM(%q) ok=%v, want %v", v, ok, want)
		}
	}
}
