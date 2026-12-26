package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func datesTestSettings() settings {
	s := settings{Currency: "GBP", Dates: cleanDates(rawDates{ResourceType: "room"})}
	s.Dates.WindowMonths = 60
	return s
}

func setSiteNow(t *testing.T, day string) {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return d.Add(10 * time.Hour) }
}

func publicRes() []resource {
	return []resource{
		{Slug: "hall", Name: "Great Hall", Capacity: 120},
		{Slug: "lawn", Name: "Lawn", Capacity: 40},
		{Slug: "yard", Name: "Yard"},
	}
}

func TestPublicState(t *testing.T) {
	for _, c := range []struct{ row, parent, show, want string }{
		{"", "", "held", "free"},
		{"held", "", "held", "held"},
		{"held", "", "free", "free"},
		{"booked", "", "free", "booked"},
		{"closed", "", "held", "closed"},
		{"covered", "held", "held", "held"},
		{"covered", "held", "free", "free"},
		{"covered", "booked", "free", "booked"},
		{"covered", "", "held", "free"},
	} {
		if got := publicState(c.row, c.parent, c.show); got != c.want {
			t.Errorf("publicState(%q, %q, %q) = %q, want %q", c.row, c.parent, c.show, got, c.want)
		}
	}
}

func TestDateCheck(t *testing.T) {
	s := datesTestSettings()
	b := fixtureBook()
	day := "2030-03-02" // Saturday: hall 250000, lawn 50000, yard none
	rows := []dateRow{{Resource: "lawn", Date: day, State: "held"}, {Resource: "yard", Date: day, State: "covered", ParentState: "booked"}}
	got := dateCheck(s, publicRes(), b, rows, day, 60)
	if len(got) != 3 {
		t.Fatalf("rows = %+v", got)
	}
	hall, lawn, yard := got[0], got[1], got[2]
	if hall.State != "free" || hall.Price != "£2,500" || !hall.Fits || hall.Note != "Up to 120 people." ||
		hall.EnquireURL != "/enquire?date=2030-03-02&resource=Great+Hall&units=60" {
		t.Errorf("hall = %+v", hall)
	}
	if lawn.State != "held" || lawn.Price != "" || lawn.Fits || lawn.Note != "Up to 40 people. Too small for 60." || lawn.EnquireURL != "" {
		t.Errorf("lawn = %+v", lawn)
	}
	if yard.State != "booked" || yard.Fits || yard.EnquireURL != "" {
		t.Errorf("yard = %+v", yard)
	}
	// Prices off.
	s.Dates.ShowPrices = false
	if got := dateCheck(s, publicRes(), b, nil, day, 0); got[0].Price != "" {
		t.Errorf("price shown with show_prices off: %+v", got[0])
	}
}

func TestDateCheckExclusiveFollowsCovers(t *testing.T) {
	setSiteNow(t, "2030-03-01")
	s := datesTestSettings()
	b := fixtureBook()
	day := "2030-03-02"
	all := resource{Slug: "all", Name: "Whole site", Covers: []string{"hall", "lawn"}}
	rs := []resource{publicRes()[0], publicRes()[1], all}
	state := func(s settings, rows []dateRow) checkRow {
		return dateCheck(s, rs, b, rows, day, 0)[2]
	}
	if got := state(s, []dateRow{{Resource: "lawn", Date: day, State: "booked"}}); got.State != "booked" || got.EnquireURL != "" {
		t.Errorf("covered booked = %+v", got)
	}
	if got := dateCheck(s, rs, b, []dateRow{{Resource: "lawn", Date: day, State: "booked"}}, day, 0)[0]; got.State != "free" {
		t.Errorf("sibling space = %+v", got)
	}
	held := []dateRow{{Resource: "lawn", Date: day, State: "held"}}
	if got := state(s, held); got.State != "held" || got.EnquireURL == "" {
		t.Errorf("covered held = %+v", got)
	}
	s.Dates.ShowHeld = "free"
	if got := state(s, held); got.State != "free" {
		t.Errorf("show_held free = %+v", got)
	}
	s.Dates.ShowHeld = "held"
	if got := state(s, []dateRow{{Resource: "hall", Date: day, State: "covered", ParentState: "booked"}}); got.State != "booked" {
		t.Errorf("covered by another exclusive = %+v", got)
	}
	// A closed covered space cannot be held either: no free state, no link.
	if got := state(s, []dateRow{{Resource: "lawn", Date: day, State: "closed"}}); got.State != "closed" || got.EnquireURL != "" {
		t.Errorf("covered closed = %+v", got)
	}
	cm := calendarMonth(s, all, b, []dateRow{{Resource: "lawn", Date: day, State: "booked"}}, "2030-03", "UTC", 0)
	for _, w := range cm.Weeks {
		for _, c := range w {
			if c.Date == day && (c.State != "booked" || c.Link != "") {
				t.Errorf("calendar cell = %+v", c)
			}
		}
	}
	// The reverse: a booked exclusive shows its spaces booked through covered rows.
	rev := []dateRow{{Resource: "all", Date: day, State: "booked"}, {Resource: "lawn", Date: day, State: "covered", ParentState: "booked"}}
	if got := dateCheck(s, rs, b, rev, day, 0)[1]; got.State != "booked" {
		t.Errorf("reverse = %+v", got)
	}
}

func TestPriceGridEmpty(t *testing.T) {
	s := datesTestSettings()
	if g := buildPriceGrid(s, publicRes(), priceBook{Groups: defaultDayGroups()}, 2030); !g.Empty {
		t.Errorf("unpriced grid not empty: %+v", g)
	}
	if g := buildPriceGrid(s, publicRes(), fixtureBook(), 2030); g.Empty {
		t.Errorf("priced grid is empty: %+v", g)
	}
	s.Dates.ShowPrices = false
	if g := buildPriceGrid(s, publicRes(), fixtureBook(), 2030); g.Empty || !g.Hidden {
		t.Errorf("hidden grid = %+v", g)
	}
}

func TestCalendarMonth(t *testing.T) {
	setSiteNow(t, "2030-03-10")
	s := datesTestSettings()
	b := fixtureBook()
	rows := []dateRow{{Resource: "hall", Date: "2030-03-16", State: "booked"}, {Resource: "hall", Date: "2030-03-23", State: "held"}}
	cm := calendarMonth(s, publicRes()[0], b, rows, "2030-03", "UTC", 0)
	if cm.Title != "March 2030" || cm.Prev != "" || cm.Next != "/dates?month=2030-04&resource=hall" {
		t.Errorf("header = %+v", cm)
	}
	cells := map[string]calCell{}
	for _, w := range cm.Weeks {
		if len(w) != 7 {
			t.Fatalf("week of %d cells", len(w))
		}
		for _, c := range w {
			if c.Day > 0 {
				cells[c.Date] = c
			}
		}
	}
	if len(cells) != 31 || cm.Weeks[0][4].Day != 1 { // 2030-03-01 is a Friday
		t.Errorf("cells = %d, first row %+v", len(cells), cm.Weeks[0])
	}
	for day, want := range map[string]string{"2030-03-09": "past", "2030-03-16": "booked", "2030-03-23": "held", "2030-03-30": "free"} {
		if cells[day].State != want {
			t.Errorf("%s state = %q, want %q", day, cells[day].State, want)
		}
	}
	if c := cells["2030-03-30"]; c.Price != "£2,500" || !strings.HasPrefix(c.Link, "/enquire?") {
		t.Errorf("free cell = %+v", c)
	}
	if c := cells["2030-03-16"]; c.Price != "" || c.Link != "" {
		t.Errorf("booked cell = %+v", c)
	}
	// A month in the past falls back to the current one; the next month has a Prev.
	if got := calendarMonth(s, publicRes()[0], b, nil, "2020-01", "UTC", 0); got.Month != "2030-03" {
		t.Errorf("past month = %s", got.Month)
	}
	if got := calendarMonth(s, publicRes()[0], b, nil, "2030-04", "UTC", 0); got.Prev != "/dates?month=2030-03&resource=hall" {
		t.Errorf("prev = %q", got.Prev)
	}
	s.Dates.WindowMonths = 1
	if got := calendarMonth(s, publicRes()[0], b, nil, "2030-04", "UTC", 0); got.Next != "" {
		t.Errorf("next beyond the window = %q", got.Next)
	}
}

// ISC-9: the date check, the calendar, the price grid and the quote hire line
// show the same amount for the same resource and day.
func TestPricePathsAgree(t *testing.T) {
	setSiteNow(t, "2030-01-10")
	s := datesTestSettings()
	b := fixtureBook()
	rs := publicRes()
	for _, c := range []struct {
		res int
		day string
	}{
		{0, "2030-03-02"}, {0, "2030-07-06"}, {0, "2030-12-31"}, {0, "2030-05-06"}, {1, "2030-03-02"}, {1, "2030-12-31"},
	} {
		r := rs[c.res]
		want := priceFor(b, r.Slug, c.day)
		if !want.Has {
			t.Fatalf("fixture has no price for %s %s", r.Slug, c.day)
		}
		text := clientMoney(want.Amount, "GBP")

		check := dateCheck(s, rs, b, nil, c.day, 0)[c.res]
		if check.Price != text {
			t.Errorf("%s %s: date check %q, resolver %q", r.Slug, c.day, check.Price, text)
		}
		var cell calCell
		for _, w := range calendarMonth(s, r, b, nil, c.day[:7], "UTC", 0).Weeks {
			for _, x := range w {
				if x.Date == c.day {
					cell = x
				}
			}
		}
		if cell.Price != text {
			t.Errorf("%s %s: calendar %q, resolver %q", r.Slug, c.day, cell.Price, text)
		}
		line, ok := hireLine(b, r, c.day)
		if !ok || line.UnitPriceMinor != want.Amount {
			t.Errorf("%s %s: hire line %+v, resolver %d", r.Slug, c.day, line, want.Amount)
		}
	}
	// The grid shows the season prices the resolver reads (a plain Saturday in Year).
	grid := buildPriceGrid(s, rs, b, 2030)
	var year priceGridSeason
	for _, sn := range grid.Resources[0].Seasons {
		if sn.Name == "Year" {
			year = sn
		}
	}
	if len(year.Prices) != 4 || year.Prices[3] != clientMoney(priceFor(b, "hall", "2030-03-02").Amount, "GBP") {
		t.Errorf("grid Year row = %+v", year)
	}
	if len(grid.Groups) != 4 || grid.Groups[3] != "Saturday" {
		t.Errorf("grid groups = %v", grid.Groups)
	}
}

func TestPriceGridSpecialsAndHidden(t *testing.T) {
	s := datesTestSettings()
	grid := buildPriceGrid(s, publicRes(), fixtureBook(), 2030)
	text := map[string]string{}
	for _, sp := range grid.Specials {
		text[sp.Date+" "+sp.Resource] = sp.Text
	}
	if text["2030-12-25 All"] != "Closed" || text["2030-12-31 Great Hall"] != "£5,000" || text["2030-05-06 Great Hall"] != "Priced as Saturday" {
		t.Errorf("specials = %v", text)
	}
	s.Dates.ShowPrices = false
	if g := buildPriceGrid(s, publicRes(), fixtureBook(), 2030); !g.Hidden || len(g.Resources) != 0 || len(g.Specials) != 0 {
		t.Errorf("hidden grid = %+v", g)
	}
}

// ISC-10 (model side): nothing of a request fits in the view models.
func TestPublicViewsHoldNoRequestData(t *testing.T) {
	s := datesTestSettings()
	rows := []dateRow{{Resource: "hall", Date: "2030-03-02", State: "held"}}
	views := []any{
		dateCheck(s, publicRes(), fixtureBook(), rows, "2030-03-02", 10),
		calendarMonth(s, publicRes()[0], fixtureBook(), rows, "2030-03", "UTC", 0),
		buildPriceGrid(s, publicRes(), fixtureBook(), 2030),
	}
	for _, v := range views {
		raw, _ := json.Marshal(v)
		for _, banned := range []string{"request", "customer", "quote_id", "email"} {
			if strings.Contains(strings.ToLower(string(raw)), banned) {
				t.Errorf("%T holds %q: %.120s", v, banned, raw)
			}
		}
	}
}

func TestCalendarLabelsPastUnitsAndSkipLinks(t *testing.T) {
	setSiteNow(t, "2030-03-10")
	s := datesTestSettings()
	rows := []dateRow{{Resource: "hall", Date: "2030-03-16", State: "booked"}}
	cm := calendarMonth(s, publicRes()[0], fixtureBook(), rows, "2030-03", "UTC", 110)
	cells := map[string]calCell{}
	for _, w := range cm.Weeks {
		for _, c := range w {
			if c.Day > 0 {
				cells[c.Date] = c
			}
		}
	}
	if got, want := cells["2030-03-30"].Label, "Saturday 30 March 2030, "+publicRes()[0].Name+", free, £2,500"; got != want {
		t.Errorf("free label = %q, want %q", got, want)
	}
	if got, want := cells["2030-03-16"].Label, "Saturday 16 March 2030, "+publicRes()[0].Name+", booked"; got != want {
		t.Errorf("booked label = %q, want %q", got, want)
	}
	if cells["2030-03-09"].State != "past" {
		t.Errorf("past day = %+v", cells["2030-03-09"])
	}
	if !strings.Contains(cells["2030-03-30"].Link, "units=110") {
		t.Errorf("link = %q", cells["2030-03-30"].Link)
	}
	cals := []calMonth{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}}
	linkCalendars(cals)
	if cals[0].SkipHref != "#b" || cals[0].SkipLabel != "Skip to B" || cals[1].SkipHref != "#hm-quotes-cal-end" {
		t.Errorf("skip links = %+v", cals)
	}
	one := []calMonth{{ID: "a"}}
	linkCalendars(one)
	if one[0].SkipHref != "" {
		t.Errorf("single calendar skip = %q", one[0].SkipHref)
	}
}

func TestDateCheckUnknownCapacity(t *testing.T) {
	s := datesTestSettings()
	day := "2030-03-02"
	got := dateCheck(s, publicRes(), fixtureBook(), nil, day, 110)[2] // yard: no capacity
	if got.Fits || !strings.Contains(got.Note, "110") || got.EnquireURL == "" {
		t.Errorf("unknown capacity with a count = %+v", got)
	}
	got = dateCheck(s, publicRes(), fixtureBook(), nil, day, 0)[2]
	if !got.Fits || got.Note != "" {
		t.Errorf("unknown capacity, any size = %+v", got)
	}
	if resourceLabel("meeting-room") != "Meeting room" || resourceLabel("") != "Choice" || resourceLabel("space") != "Space" {
		t.Error("resourceLabel")
	}
}
