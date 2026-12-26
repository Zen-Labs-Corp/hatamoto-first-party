package main

import (
	"fmt"
	"testing"
	"time"
)

func testSides(n int) []genSide {
	sides := make([]genSide, n)
	for i := range sides {
		sides[i] = genSide{ID: int64(i + 1), Name: fmt.Sprintf("Side %02d", i+1)}
	}
	return sides
}

func TestScheduleDoubleTwelve(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Paris")
	rounds, err := schedule(testSides(12), genOptions{Double: true, FirstDate: "2026-08-15", Time: "14:00"}, loc)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, r := range rounds {
		total += len(r.Matches)
		if r.Bye != "" {
			t.Fatalf("round %d has a bye", r.Round)
		}
	}
	if len(rounds) != 22 || total != 132 {
		t.Fatalf("%d rounds, %d matches", len(rounds), total)
	}
	want := time.Date(2026, 8, 15, 14, 0, 0, 0, loc)
	if got := rounds[0].Matches[0].Kickoff; !got.Equal(want) {
		t.Fatalf("first kickoff %v, want %v", got, want)
	}
	if got := rounds[1].Matches[0].Kickoff; !got.Equal(want.AddDate(0, 0, 7)) || rounds[1].Date != "2026-08-22" {
		t.Fatalf("round 2 kickoff %v date %s", got, rounds[1].Date)
	}
}

func TestScheduleKeepsLocalTimeAcrossClockChange(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/London")
	rounds, err := schedule(testSides(4), genOptions{FirstDate: "2026-10-24", Time: "14:00"}, loc)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rounds {
		for _, m := range r.Matches {
			if h, min, _ := m.Kickoff.In(loc).Clock(); h != 14 || min != 0 {
				t.Fatalf("round %d kicks off %v", r.Round, m.Kickoff.In(loc))
			}
		}
	}
	if _, off := rounds[0].Matches[0].Kickoff.Zone(); off != 3600 {
		t.Fatalf("round 1 offset %d", off)
	}
	if _, off := rounds[1].Matches[0].Kickoff.Zone(); off != 0 {
		t.Fatalf("round 2 offset %d (the clocks went back on 25 October)", off)
	}
}

func TestScheduleByesAndVenues(t *testing.T) {
	sides := testSides(5)
	sides[0].VenueEntityID, sides[0].VenueSlug, sides[0].VenueName = "v1", "north-ground", "North Ground"
	o := genOptions{FirstDate: "2026-08-15", Time: "10:30", DefaultVenueID: "v9", DefaultVenueSlug: "main", DefaultVenueName: "Main Ground"}
	rounds, err := schedule(sides, o, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(rounds) != 5 {
		t.Fatalf("%d rounds", len(rounds))
	}
	byes := map[string]bool{}
	for _, r := range rounds {
		if r.Bye == "" || len(r.Matches) != 2 {
			t.Fatalf("round %d: bye %q, %d matches", r.Round, r.Bye, len(r.Matches))
		}
		byes[r.Bye] = true
		for _, m := range r.Matches {
			if m.Home.ID == 1 && (m.VenueSlug != "north-ground" || m.VenueText != "North Ground" || m.VenueEntityID != "v1") {
				t.Fatalf("own venue lost: %+v", m)
			}
			if m.Home.ID != 1 && (m.VenueSlug != "main" || m.VenueEntityID != "v9") {
				t.Fatalf("default venue lost: %+v", m)
			}
		}
	}
	if len(byes) != 5 {
		t.Fatalf("byes %v", byes)
	}
	rounds, _ = schedule(testSides(4), genOptions{FirstDate: "2026-08-15", Time: "10:30"}, time.UTC)
	if m := rounds[0].Matches[0]; m.VenueEntityID != "" || m.VenueText != "" {
		t.Fatalf("venue invented: %+v", m)
	}
}

func TestScheduleRefusesBadOptions(t *testing.T) {
	ok := genOptions{FirstDate: "2026-08-15", Time: "14:00"}
	for name, mod := range map[string]func(*genOptions){
		"bad time":    func(o *genOptions) { o.Time = "25:00" },
		"empty time":  func(o *genOptions) { o.Time = "" },
		"bad date":    func(o *genOptions) { o.FirstDate = "15/08/2026" },
		"every 61":    func(o *genOptions) { o.EveryDays = 61 },
		"every minus": func(o *genOptions) { o.EveryDays = -1 },
	} {
		o := ok
		mod(&o)
		if _, err := schedule(testSides(4), o, time.UTC); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := schedule(testSides(1), ok, time.UTC); err == nil {
		t.Error("one side accepted")
	}
	if r, err := schedule(testSides(4), ok, time.UTC); err != nil || r[1].Date != "2026-08-22" {
		t.Errorf("default spacing: %v", err)
	}
}
