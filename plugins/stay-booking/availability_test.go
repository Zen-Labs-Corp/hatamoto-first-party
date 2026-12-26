package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// fixture: one room type (max 2 adults, 1 child, units 11 and 12), one plan,
// base price 10000 for 2 adults, a 3-night stay 2027-05-10..13.
func fixture() (availData, availQuery) {
	d := availData{
		RoomTypes: []roomType{{ID: "r1", Name: "Double", MaxAdults: 2, MaxChildren: 1, FreeUnits: []int64{11, 12}}},
		Plans:     []plan{{ID: 1, Code: "flex", PaymentMode: "full"}},
		Prices:    []priceRow{{RatePlanID: 1, RoomTypeID: "r1", Adults: 2, Cents: 10000}},
	}
	return d, availQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13", Adults: 2}
}

func reasonOf(t *testing.T, d availData, q availQuery) offer {
	t.Helper()
	got := evaluate(d, q, defaultSettings())
	if len(got) != 1 {
		t.Fatalf("offers = %+v", got)
	}
	return got[0]
}

func TestAvailabilityAvailable(t *testing.T) {
	d, q := fixture()
	o := reasonOf(t, d, q)
	// 3 nights x 10000, no tax (0%), no city tax, no fees.
	if !o.Available || o.Reason != "" || o.UnitID != 11 || o.FreeUnits != 2 || o.Quote == nil || o.Quote.TotalCents != 30000 {
		t.Errorf("offer = %+v", o)
	}
}

// Brief check 6d: min_stay applies when its row covers the arrival night only.
func TestAvailabilityMinStay(t *testing.T) {
	d, q := fixture()
	q.CheckOut = "2027-05-12" // 2 nights
	d.Restrictions = []restriction{{First: "2027-05-09", Last: "2027-05-10", MinStay: ptr(3)}}
	if o := reasonOf(t, d, q); o.Available || o.Reason != "min_stay" {
		t.Errorf("covering arrival = %+v", o)
	}
	d.Restrictions = []restriction{{First: "2027-05-11", Last: "2027-05-11", MinStay: ptr(3)}}
	if o := reasonOf(t, d, q); !o.Available {
		t.Errorf("middle night only = %+v", o)
	}
	// Largest min stay of the rows covering the arrival wins; a row of another plan is ignored.
	d.Restrictions = []restriction{
		{First: "2027-05-10", Last: "2027-05-10", MinStay: ptr(2)},
		{First: "2027-05-10", Last: "2027-05-10", MinStay: ptr(3)},
		{RatePlanID: ptr(int64(2)), First: "2027-05-10", Last: "2027-05-10", MinStay: ptr(9)},
	}
	if o := reasonOf(t, d, q); o.Reason != "min_stay" {
		t.Errorf("max of rows = %+v", o)
	}
}

// Brief check 6e: closed arrival counts on check-in, closed departure on
// check-out; a closed-arrival night inside the stay does not matter.
func TestAvailabilityClosedArrivalDeparture(t *testing.T) {
	d, q := fixture()
	d.Restrictions = []restriction{{First: "2027-05-10", Last: "2027-05-10", ClosedArrival: true}}
	if o := reasonOf(t, d, q); o.Reason != "closed_arrival" {
		t.Errorf("CTA on check-in = %+v", o)
	}
	d.Restrictions = []restriction{{First: "2027-05-13", Last: "2027-05-14", ClosedDeparture: true}}
	if o := reasonOf(t, d, q); o.Reason != "closed_departure" {
		t.Errorf("CTD on check-out = %+v", o)
	}
	d.Restrictions = []restriction{{First: "2027-05-11", Last: "2027-05-11", ClosedArrival: true}}
	if o := reasonOf(t, d, q); !o.Available {
		t.Errorf("CTA on a middle night = %+v", o)
	}
	d.Restrictions = []restriction{{RoomTypeID: ptr("other"), First: "2027-05-10", Last: "2027-05-10", ClosedArrival: true}}
	if o := reasonOf(t, d, q); !o.Available {
		t.Errorf("other room type restriction = %+v", o)
	}
}

// Brief check 6f, 6h and the reason order.
func TestAvailabilityReasons(t *testing.T) {
	d, q := fixture()
	d.RoomTypes[0].Closed = true
	if o := reasonOf(t, d, q); o.Reason != "closed" {
		t.Errorf("closed = %+v", o)
	}
	d, q = fixture()
	q.Adults = 3
	if o := reasonOf(t, d, q); o.Reason != "capacity" {
		t.Errorf("3 adults = %+v", o)
	}
	d, q = fixture()
	q.ChildAges = []int{5, 6}
	if o := reasonOf(t, d, q); o.Reason != "capacity" {
		t.Errorf("2 children = %+v", o)
	}
	d, q = fixture()
	d.RoomTypes[0].FreeUnits = nil
	if o := reasonOf(t, d, q); o.Reason != "sold_out" || o.FreeUnits != 0 || o.UnitID != 0 || o.Quote != nil {
		t.Errorf("sold out = %+v", o)
	}
	d.Prices = nil // sold_out comes before no_price
	if o := reasonOf(t, d, q); o.Reason != "sold_out" {
		t.Errorf("sold out without price = %+v", o)
	}
	d, q = fixture()
	d.Prices = nil
	if o := reasonOf(t, d, q); o.Reason != "no_price" || o.Available {
		t.Errorf("no price = %+v", o)
	}
	// closed beats closed_arrival; capacity beats closed.
	d, q = fixture()
	d.RoomTypes[0].Closed = true
	d.Restrictions = []restriction{{First: "2027-05-10", Last: "2027-05-10", ClosedArrival: true}}
	if o := reasonOf(t, d, q); o.Reason != "closed" {
		t.Errorf("closed vs closed_arrival = %+v", o)
	}
	q.Adults = 3
	if o := reasonOf(t, d, q); o.Reason != "capacity" {
		t.Errorf("capacity vs closed = %+v", o)
	}
}

// A 60-night stay: a whole home sells it, a room refuses it with max_stay, and the
// setting lowers the limit of both kinds.
func TestAvailabilityMaxStay(t *testing.T) {
	d, q := fixture()
	q.CheckOut = addDays(q.CheckIn, 60)
	for _, c := range []struct {
		kind    string
		setting int64
		want    string
	}{
		{"entire_place", 0, ""}, {"room", 0, "max_stay"}, {"", 0, "max_stay"},
		{"entire_place", 30, "max_stay"}, {"room", 30, "max_stay"}, {"room", 60, ""}, {"entire_place", 59, "max_stay"},
	} {
		dd := d
		dd.RoomTypes = []roomType{d.RoomTypes[0]}
		dd.RoomTypes[0].StayKind = c.kind
		s := defaultSettings()
		s.MaxStayNights = c.setting
		got := evaluate(dd, q, s)
		if len(got) != 1 || got[0].Reason != c.want || got[0].Available != (c.want == "") {
			t.Errorf("%q setting %d: %+v, want reason %q", c.kind, c.setting, got, c.want)
		}
	}
	// Exactly the limit is allowed.
	q.CheckOut = addDays(q.CheckIn, 30)
	if o := reasonOf(t, d, q); !o.Available {
		t.Errorf("30 nights in a room = %+v", o)
	}
}

func TestAvailabilityInvalid(t *testing.T) {
	d, q := fixture()
	for name, mod := range map[string]func(*availQuery){
		"bad date":     func(q *availQuery) { q.CheckIn = "2027-13-01" },
		"out == in":    func(q *availQuery) { q.CheckOut = q.CheckIn },
		"out < in":     func(q *availQuery) { q.CheckOut = "2027-05-01" },
		"91 nights":    func(q *availQuery) { q.CheckOut = "2027-08-09" },
		"0 adults":     func(q *availQuery) { q.Adults = 0 },
		"21 adults":    func(q *availQuery) { q.Adults = 21 },
		"age 18":       func(q *availQuery) { q.ChildAges = []int{18} },
		"negative age": func(q *availQuery) { q.ChildAges = []int{-1} },
		"21 children":  func(q *availQuery) { q.ChildAges = make([]int, 21) },
		"two days ago": func(q *availQuery) { q.CheckIn, q.CheckOut = "2026-12-30", "2026-12-31" },
		"3 years out":  func(q *availQuery) { q.CheckIn, q.CheckOut = "2030-01-01", "2030-01-02" },
		"year 0":       func(q *availQuery) { q.CheckIn, q.CheckOut = "0000-01-01", "0000-01-02" },
		"year 2101":    func(q *availQuery) { q.CheckIn, q.CheckOut = "2101-01-01", "2101-01-02" },
	} {
		qq := q
		mod(&qq)
		got := evaluate(d, qq, defaultSettings())
		if len(got) != 1 || got[0].Available || got[0].Reason != "invalid" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAvailabilityFilters(t *testing.T) {
	d, q := fixture()
	d.RoomTypes = append(d.RoomTypes, roomType{ID: "r2", MaxAdults: 2, FreeUnits: []int64{21}})
	d.Plans = append(d.Plans, plan{ID: 2})
	if got := evaluate(d, q, defaultSettings()); len(got) != 4 {
		t.Errorf("all = %d offers, want 4", len(got))
	}
	q.RoomTypeID, q.RatePlanID = "r2", 2
	if got := evaluate(d, q, defaultSettings()); len(got) != 1 || got[0].RoomTypeID != "r2" || got[0].RatePlanID != 2 {
		t.Errorf("filtered = %+v", got)
	}
}

func TestAvailabilityIsOneQuery(t *testing.T) {
	h := newFakeHost(t)
	const evil = "x'; DROP TABLE stay_units; --"
	h.answer = func(call) (string, error) {
		return `{"room_types":[{"id":"x'; DROP TABLE stay_units; --","name":"Double","max_adults":2,"max_children":1,"closed":false,"free_units":[5,6]}],
"plans":[{"id":1,"code":"flex","name":"Flex","payment_mode":"full"}],"seasons":[],
"prices":[{"rate_plan_id":1,"room_type_id":"x'; DROP TABLE stay_units; --","season_id":null,"adults":2,"cents":10000}],
"restrictions":[],"fees":[]}`, nil
	}
	got, err := availability(availQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-12", Adults: 2, RoomTypeID: evil})
	if err != nil || len(got) != 1 || !got[0].Available || got[0].UnitID != 5 {
		t.Fatalf("availability = %+v, %v", got, err)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].fn != sdk.FnDBQuery {
		t.Fatalf("db calls = %+v", c)
	}
	for _, want := range []string{"stay_nights", "expires_at > now()"} {
		if !strings.Contains(c[0].sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	if strings.Contains(c[0].sql, "DROP") || strings.Contains(c[0].sql, "2027") {
		t.Error("input is in the SQL text")
	}
	assertGuardWords(t, c[0].sql)
	if len(c[0].args) != 5 || c[0].args[2] != evil || c[0].args[4] != false {
		t.Errorf("args = %v", c[0].args)
	}
}

func TestAvailabilityInvalidSkipsDatabase(t *testing.T) {
	h := newFakeHost(t)
	got, err := availability(availQuery{CheckIn: "nope", CheckOut: "2027-05-12", Adults: 2})
	if err != nil || len(got) != 1 || got[0].Reason != "invalid" || len(h.dbCalls()) != 0 {
		t.Errorf("got %+v, %v, calls %d", got, err, len(h.dbCalls()))
	}
}

func TestAvailabilityDateBoundsEdges(t *testing.T) {
	// the clock is 2027-01-01 12:00 UTC
	for in, ok := range map[string]bool{
		"2026-12-31": true, "2026-12-30": false, "2027-01-01": true, "2028-12-31": true, "2029-01-01": true, "2029-01-02": false,
	} {
		d, _ := time.Parse(dateLayout, in)
		q := availQuery{CheckIn: in, CheckOut: d.AddDate(0, 0, 1).Format(dateLayout), Adults: 2}
		if got := validQuery(q) == nil; got != ok {
			t.Errorf("check_in %s valid = %v, want %v", in, got, ok)
		}
	}
}

// Changeover and turnover reasons: order, detail and the phone override.
func TestAvailabilityHomeRules(t *testing.T) {
	// 2027-05-10 is a Monday, 2027-05-13 a Thursday.
	mon, fri := 1, 16
	cases := []struct {
		name   string
		setup  func(d *availData, q *availQuery)
		reason string
		rule   ruleInfo
	}{
		{"arrival", func(d *availData, q *availQuery) {
			d.Restrictions = []restriction{{First: "2027-05-01", Last: "2027-05-31", ArrivalDays: &fri}}
		}, "arrival_day", ruleInfo{Days: 16}},
		{"departure", func(d *availData, q *availQuery) {
			d.Restrictions = []restriction{{First: "2027-05-01", Last: "2027-05-31", DepartureDays: &mon}}
		}, "departure_day", ruleInfo{Days: 1}},
		{"arrival before min stay", func(d *availData, q *availQuery) {
			d.Restrictions = []restriction{{First: "2027-05-01", Last: "2027-05-31", ArrivalDays: &fri, MinStay: ptr(7)}}
		}, "arrival_day", ruleInfo{Days: 16}},
		{"min stay", func(d *availData, q *availQuery) {
			d.Restrictions = []restriction{{First: "2027-05-01", Last: "2027-05-31", MinStay: ptr(7)}}
		}, "min_stay", ruleInfo{Nights: 7}},
		{"max stay", func(d *availData, q *availQuery) { q.CheckOut = "2027-07-01" }, "max_stay", ruleInfo{Nights: 30}},
		{"gap", func(d *availData, q *availQuery) {
			d.RoomTypes[0].FreeUnits = nil
			d.RoomTypes[0].Gap = &gapNear{Before: "2027-05-09"}
			d.RoomTypes[0].TurnoverNights = 2
		}, "gap", ruleInfo{GapBefore: "2027-05-09", Turnover: 2}},
		{"sold out without a gap", func(d *availData, q *availQuery) { d.RoomTypes[0].FreeUnits = nil }, "sold_out", ruleInfo{}},
	}
	for _, c := range cases {
		d, q := fixture()
		c.setup(&d, &q)
		o := reasonOf(t, d, q)
		if o.Reason != c.reason {
			t.Errorf("%s: reason %q, want %q", c.name, o.Reason, c.reason)
			continue
		}
		if c.rule != (ruleInfo{}) && (o.Rule == nil || *o.Rule != c.rule) {
			t.Errorf("%s: rule %+v, want %+v", c.name, o.Rule, c.rule)
		}
		if c.reason == "sold_out" && o.Rule != nil {
			t.Errorf("%s: rule %+v", c.name, o.Rule)
		}
		if c.reason == "arrival_day" || c.reason == "departure_day" || c.reason == "gap" {
			q.IgnoreChangeover = true
			if o := reasonOf(t, d, q); o.Reason == c.reason {
				t.Errorf("%s: the override still refuses with %q", c.name, c.reason)
			}
		}
	}
	// The mask of a day that is allowed is no refusal; a mask of 0 refuses every day.
	d, q := fixture()
	d.Restrictions = []restriction{{First: "2027-05-01", Last: "2027-05-31", ArrivalDays: &mon, DepartureDays: ptr(8)}}
	if o := reasonOf(t, d, q); !o.Available || o.Rule != nil {
		t.Errorf("allowed days: %+v", o)
	}
	d.Restrictions[0].ArrivalDays = ptr(0)
	if o := reasonOf(t, d, q); o.Reason != "arrival_day" {
		t.Errorf("mask 0: %+v", o)
	}
}

func TestWeekdayBit(t *testing.T) {
	for date, want := range map[string]int{"2027-05-10": 1, "2027-05-13": 8, "2027-05-16": 64, "nope": 0} {
		if got := weekdayBit(date); got != want {
			t.Errorf("%s: %d, want %d", date, got, want)
		}
	}
}

func TestAvailabilityQuoteDiscount(t *testing.T) {
	d, q := fixture()
	d.Plans[0].WeeklyDiscountPercent, d.Plans[0].MonthlyDiscountPercent = 10, 20
	q.CheckOut = "2027-05-17" // 7 nights
	o := reasonOf(t, d, q)
	if o.Quote == nil || o.Quote.DiscountCents != 7000 || o.Quote.DiscountLabel != "Weekly discount (10%)" || o.Quote.TotalCents != 63000 {
		t.Errorf("weekly: %+v", o.Quote)
	}
	q.CheckOut = "2027-06-07" // 28 nights
	o = reasonOf(t, d, q)
	if o.Quote == nil || o.Quote.DiscountLabel != "Monthly discount (20%)" || o.Quote.DiscountCents != 56000 {
		t.Errorf("monthly: %+v", o.Quote)
	}
}

// The home-wide probe is computed once per room type, so every night lookup is
// an index probe on (unit_id, night), not an OR over a correlated subquery.
func TestAvailabilitySQLNoOrProbe(t *testing.T) {
	if strings.Contains(availabilitySQL, "n.unit_id IN (SELECT x.id") {
		t.Fatal("availabilitySQL probes stay_nights with an OR over a unit subquery")
	}
	if got := strings.Count(availabilitySQL, "= ANY(COALESCE(r.home_units"); got != 4 {
		t.Fatalf("stay_nights probes by unit array = %d, want 4", got)
	}
}
