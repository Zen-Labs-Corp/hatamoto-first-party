package main

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// arrivableSlow is the old arrivable: every plan's full departure list.
func arrivableSlow(x calIndex, day string) bool {
	if x.taken(day) {
		return false
	}
	for _, p := range x.c.Plans {
		if len(x.planDepartures(p, day)) > 0 {
			return true
		}
	}
	return false
}

func benchCal() guestCal {
	two, three := 2, 3
	mon := 1 | 2 | 4 | 8 | 16
	c := guestCal{Found: true, Kind: kindHome, Turnover: 1, Units: 1, Plans: []int64{1, 2, 3}, MaxNights: 90,
		From: "2027-01-01", To: "2027-06-30"}
	for i, d := range []string{"2027-01-10", "2027-01-11", "2027-01-12", "2027-02-02", "2027-02-20", "2027-03-05"} {
		_ = i
		c.Live = append(c.Live, d)
	}
	id1 := int64(1)
	c.Rules = []restriction{
		{First: "2027-01-01", Last: "2027-06-30", MinStay: &two},
		{RatePlanID: &id1, First: "2027-02-01", Last: "2027-03-31", MinStay: &three, ArrivalDays: &mon},
		{First: "2027-03-10", Last: "2027-03-12", ClosedArrival: true},
	}
	return c
}

// The calendar grid asks only whether a day has a departure; stopping at the
// first one must give the same grid as listing them all (qa L4).
func TestArrivableMatchesFullDepartureList(t *testing.T) {
	c := benchCal()
	x := newCalIndex(c, "2027-01-01")
	for d := "2027-01-01"; d <= "2027-04-30"; d = addDays(d, 1) {
		if got, want := x.arrivable(d), arrivableSlow(x, d); got != want {
			t.Errorf("%s: arrivable %v, full list says %v", d, got, want)
		}
	}
	if got := x.planDeparturesUpTo(1, "2027-03-01", 1); len(got) != 1 || got[0] != x.planDepartures(1, "2027-03-01")[0] {
		t.Errorf("first departure = %v", got)
	}
	if all, none := x.planDeparturesUpTo(1, "2027-03-01", 0), x.planDepartures(1, "2027-03-01"); !reflect.DeepEqual(all, none) {
		t.Errorf("limit 0 must list all")
	}
}

func BenchmarkGuestDaysTwoMonths(b *testing.B) {
	c := benchCal()
	for range b.N {
		guestDays(c, "2027-01-01", "2027-01-01", "2027-02-28")
	}
}

func BenchmarkGuestDaysTwoMonthsFullLists(b *testing.B) {
	c := benchCal()
	x := newCalIndex(c, "2027-01-01")
	for range b.N {
		for d := "2027-01-01"; d <= "2027-02-28"; d = addDays(d, 1) {
			arrivableSlow(x, d)
		}
	}
}

func TestRatesCardLinesOnlyForHomes(t *testing.T) {
	q := quoteResult{OK: true, Total: 30000, Currency: "EUR", Lines: []quoteLine{
		{Label: "3 nights", Cents: 24000, Kind: "nights"}, {Label: "Cleaning", Cents: 6000, Kind: "fee"},
		{Label: "City tax", Cents: 900, Kind: "city_tax_hotel"}}}
	pl := ratePlan{Code: "flex", Name: "Flex"}
	st := stepState{Q: stayQuery{CheckIn: "2027-06-19", CheckOut: "2027-06-22"}}
	home := planCard(pl, q, st, false, kindHome, "2027-01-01")
	if home["lines"] != "3 nights EUR 240.00, Cleaning EUR 60.00" {
		t.Errorf("home lines = %v", home["lines"])
	}
	if _, ok := planCard(pl, q, st, false, "hotel_room", "2027-01-01")["lines"]; ok {
		t.Errorf("a hotel room keeps totals only")
	}
	html := renderSection(t, "stay_rates", map[string]any{"plans": []map[string]any{home}})
	if !strings.Contains(html, `<span class="sb-plan-lines">3 nights EUR 240.00, Cleaning EUR 60.00</span>`) {
		t.Errorf("html = %s", html)
	}
}

func TestStayPageWithoutTokenSaysWhy(t *testing.T) {
	newStayHost(t)
	out := stayPageOf(t, map[string]string{})
	c := out.Blocks[0].Content
	if c["title"] != "Use your booking link" || !strings.Contains(c["text"].(string), "booking email") {
		t.Errorf("no token: %+v", c)
	}
	if strings.Contains(pageText(t, out), "Hot tub") {
		t.Errorf("the guide must stay private without a token")
	}
	out = stayPageOf(t, map[string]string{"t": "bad token!"})
	if out.Blocks[0].Content["title"] != "This link does not work" {
		t.Errorf("bad token: %+v", out.Blocks[0].Content)
	}
}

func TestSearchHeadingSaysHomeOnAHomesSite(t *testing.T) {
	h := roomsHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == allHomesSQL {
			return `{"all_homes":true}`, nil
		}
		return `{}`, nil
	}
	out, err := pageFilter(sdk.PageContext{Path: pathBook, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || out.Blocks[0].Content["title"] != "Find a home" {
		t.Fatalf("%+v %v", out.Blocks[0], err)
	}
	if o, _ := bookPage(t, twoPlanCell, nil); o.Blocks[0].Content["title"] != "Find a room" {
		t.Errorf("hotel heading = %v", o.Blocks[0].Content["title"])
	}
}
