package main

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func dinner(first, last string) service {
	return service{ID: 1, Name: "Dinner", First: first, Last: last, Turn: [4]int{90, 105, 120, 150}}
}

func TestSlotsKeepLocalTimeOnDSTDays(t *testing.T) {
	for _, tc := range []struct {
		zone       string
		before, on civilDate
		utcOn      string
	}{
		{"Europe/Lisbon", civilDate{2027, 3, 27}, civilDate{2027, 3, 28}, "2027-03-28T19:15:00Z"},
		{"Europe/Lisbon", civilDate{2027, 10, 30}, civilDate{2027, 10, 31}, "2027-10-31T20:15:00Z"},
		{"America/New_York", civilDate{2027, 3, 13}, civilDate{2027, 3, 14}, "2027-03-15T00:15:00Z"},
		{"America/New_York", civilDate{2027, 11, 6}, civilDate{2027, 11, 7}, "2027-11-08T01:15:00Z"},
	} {
		loc := mustLoc(t, tc.zone)
		svc := dinner("18:00", "21:00")
		var offs [2]int
		for i, day := range []civilDate{tc.before, tc.on} {
			var got time.Time
			for _, s := range seatings(svc, day, loc) {
				if s.Hour() == 20 && s.Minute() == 15 {
					got = s
				}
			}
			if got.IsZero() {
				t.Fatalf("%s %v: no 20:15 seating", tc.zone, day)
			}
			_, offs[i] = got.Zone()
			if i == 1 && got.UTC().Format(time.RFC3339) != tc.utcOn {
				t.Errorf("%s %v: 20:15 is %s, want %s", tc.zone, day, got.UTC().Format(time.RFC3339), tc.utcOn)
			}
		}
		if offs[0] == offs[1] {
			t.Errorf("%s %v: the UTC offset did not change on the clock change day", tc.zone, tc.on)
		}
	}
}

func TestSeatingsSkipMissingWallTimeAndNeverRepeat(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	got := seatings(dinner("01:00", "03:00"), civilDate{2027, 3, 14}, ny)
	var wall []string
	for _, s := range got {
		wall = append(wall, s.Format("15:04"))
	}
	want := []string{"01:00", "01:15", "01:30", "01:45", "03:00"}
	if len(wall) != len(want) {
		t.Fatalf("spring seatings = %v, want %v", wall, want)
	}
	for i := range want {
		if wall[i] != want[i] {
			t.Fatalf("spring seatings = %v, want %v", wall, want)
		}
	}
	for _, day := range []civilDate{{2027, 3, 14}, {2027, 11, 7}} {
		seen := map[int64]bool{}
		for _, s := range seatings(dinner("00:00", "23:45"), day, ny) {
			if seen[s.Unix()] {
				t.Errorf("%v: instant %v twice", day, s)
			}
			seen[s.Unix()] = true
		}
	}
	if got := seatings(dinner("bad", "21:00"), civilDate{2027, 1, 1}, time.UTC); got != nil {
		t.Errorf("bad time gave %v", got)
	}
}

// TestDwellAcrossFallBack: a four hour dwell is sixteen cells of real time
// even when the clock goes back during it.
func TestDwellAcrossFallBack(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	start := time.Date(2027, 11, 6, 22, 0, 0, 0, ny)
	got := cells(start, 4*time.Hour)
	if len(got) != 16 {
		t.Fatalf("cells = %d, want 16", len(got))
	}
	if !got[15].Equal(start.Add(4*time.Hour - cellLen)) {
		t.Errorf("last cell = %v", got[15])
	}
	// Unaligned ends round outwards.
	u := time.Date(2027, 1, 1, 0, 10, 0, 0, time.UTC)
	got = cells(u, 20*time.Minute)
	if len(got) != 2 || !got[0].Equal(u.Add(-10*time.Minute)) || !got[1].Equal(u.Add(5*time.Minute)) {
		t.Errorf("unaligned cells = %v", got)
	}
	if len(cells(u.Add(-10*time.Minute), 0)) != 0 {
		t.Error("a zero dwell has cells")
	}
}

func TestWindowAndCutoffUseTimezone(t *testing.T) {
	tokyo := mustLoc(t, "Asia/Tokyo")
	at := time.Date(2027, 6, 1, 23, 30, 0, 0, time.UTC) // 08:30 on 2 June in Tokyo
	setNow(t, at)
	if d := today(tokyo); d != (civilDate{2027, 6, 2}) {
		t.Fatalf("today in Tokyo = %v", d)
	}
	if d := today(time.UTC); d != (civilDate{2027, 6, 1}) {
		t.Fatalf("today in UTC = %v", d)
	}
	s := engineSettings{Loc: tokyo, WindowDays: 1, CutoffMin: 120}
	in := time.Date(2027, 6, 3, 20, 0, 0, 0, tokyo)
	out := time.Date(2027, 6, 4, 20, 0, 0, 0, tokyo)
	if !bookable(in, s) || bookable(out, s) {
		t.Errorf("window: 3 June %v, 4 June %v, want true false", bookable(in, s), bookable(out, s))
	}
	s.Loc = time.UTC // "today" is still 1 June there, so 3 June is outside a one day window
	if bookable(in, s) {
		t.Error("3 June is inside a one day window that starts on 1 June")
	}
	s = engineSettings{Loc: time.UTC, WindowDays: 60, CutoffMin: 120}
	if bookable(at.Add(119*time.Minute), s) || bookable(at.Add(120*time.Minute), s) || !bookable(at.Add(121*time.Minute), s) {
		t.Error("the cut-off of 120 minutes is not applied at 119, 120 and 121 minutes")
	}
	s.CutoffMin = 0
	if !bookable(at.Add(time.Minute), s) || bookable(at, s) {
		t.Error("no cut-off still refuses a start in the past")
	}
}

func TestTurnBands(t *testing.T) {
	s := dinner("18:00", "21:00")
	for party, want := range map[int]int{1: 90, 2: 90, 3: 105, 4: 105, 5: 120, 6: 120, 7: 150, 20: 150} {
		if got := turnFor(s, party); got != time.Duration(want)*time.Minute {
			t.Errorf("party %d: %v, want %d min", party, got, want)
		}
	}
}

func TestCivilDate(t *testing.T) {
	if d, ok := parseDate("2027-02-28"); !ok || d.addDays(1) != (civilDate{2027, 3, 1}) || d.isoWeekday() != 7 {
		t.Errorf("2027-02-28: %v %v", d, ok)
	}
	for _, bad := range []string{"", "2027-02-30", "2027-2-3", "x", "2027-01-01T00:00"} {
		if _, ok := parseDate(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	if (civilDate{2027, 3, 28}).String() != "2027-03-28" {
		t.Error("String")
	}
}
