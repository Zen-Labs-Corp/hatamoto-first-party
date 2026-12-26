package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// ISC-10: a held date carries a request and a customer name in the database;
// the public data and every view model built from it hold neither, and
// show_held=free turns the hold into a free day.
func TestPGPublicDatesLeakNothing(t *testing.T) {
	e := openPG(t)
	seedResources(t, e)
	seedFixtureBook(t, e)
	reqs := seedRequests(t, e, 1)
	s := guardSettings()
	s.Currency = "GBP"
	day := guardDay(3)
	if ok, err := placeHold(s, "hall", day, reqs[0], 1, time.Now().Add(48*time.Hour)); !ok || err != nil {
		t.Fatalf("hold = %v, %v", ok, err)
	}
	seed(t, e, `UPDATE requests SET message = 'Priya wants the hall for her party', service = 'Birthday' WHERE id = $1`, reqs[0])

	rows, err := loadPublicDates(day, day)
	if err != nil || len(rows) != 3 {
		t.Fatalf("public rows = %+v, %v", rows, err)
	}
	book, err := loadPriceBook(s, day, day)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := loadResources()
	if err != nil || len(rs) != 3 {
		t.Fatalf("resources = %+v, %v", rs, err)
	}
	month := day[:7]
	check := func(show string) string {
		s.Dates.ShowHeld = show
		var out []any
		out = append(out, dateCheck(s, rs, book, rows, day, 10))
		for _, r := range rs {
			out = append(out, calendarMonth(s, r, book, rows, month, "UTC", 0))
		}
		raw, _ := json.Marshal(out)
		return string(raw)
	}
	held := check("held")
	for _, banned := range []string{"Priya", "party", "Birthday", "priya@example.com"} {
		if strings.Contains(held, banned) {
			t.Errorf("public views hold %q", banned)
		}
	}
	// The hall is held and covers lawn and bar: three held cells on that day.
	if n := strings.Count(held, `"state":"held"`); n < 3 {
		t.Errorf("held states = %d, want the hall and its two covered resources", n)
	}
	free := check("free")
	if strings.Contains(free, `"state":"held"`) {
		t.Error("show_held=free still shows a held state")
	}
}
