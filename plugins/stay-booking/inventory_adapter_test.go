package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// twoPlanCell: room type r1 (units 11, 12), plans 1 (flex, 10000 for 2 adults)
// and 2 (saver, 8000), no tax.
const twoPlanCell = `{"room_types":[{"id":"r1","name":"Double","max_adults":2,"max_children":1,"closed":false,"free_units":[11,12]},
{"id":"r2","name":"Suite","max_adults":2,"max_children":1,"closed":false,"free_units":[]}],
"plans":[{"id":1,"code":"flex","name":"Flex","payment_mode":"full","child_supplement_cents":500},
{"id":2,"code":"saver","name":"Saver","payment_mode":"full"}],
"prices":[{"rate_plan_id":1,"room_type_id":"r1","adults":2,"cents":10000},
{"rate_plan_id":2,"room_type_id":"r1","adults":2,"cents":8000},
{"rate_plan_id":1,"room_type_id":"r2","adults":2,"cents":20000}]}`

func adapterQuery() stayQuery {
	return stayQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13", Adults: 2}
}

func TestAdapterAvailGroupsByRoomType(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return twoPlanCell, nil }
	rooms, err := availRooms(adapterQuery(), nil)
	if err != nil || len(rooms) != 2 {
		t.Fatalf("%+v %v", rooms, err)
	}
	// r1: min(3 x 10000, 3 x 8000) = 24000, two units.
	if r := rooms[0]; r.RoomTypeID != "r1" || !r.Available || r.FromTotal != 24000 || r.UnitsLeft != 2 || r.Reason != "" || r.Currency != "EUR" {
		t.Errorf("r1 = %+v", r)
	}
	if r := rooms[1]; r.RoomTypeID != "r2" || r.Available || r.Reason != "sold_out" {
		t.Errorf("r2 = %+v", r)
	}
	if n := len(h.dbCalls()); n != 1 {
		t.Errorf("%d db calls, want one availability read", n)
	}
}

func TestAdapterAvailInvalid(t *testing.T) {
	newFakeHost(t)
	q := adapterQuery()
	q.Adults = 0
	if _, err := availRooms(q, nil); !errors.Is(err, errInvalidSearch) {
		t.Errorf("err = %v", err)
	}
}

func TestAdapterRoomRatesAndQuoteStay(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return twoPlanCell, nil }
	rates, err := roomRates(adapterQuery(), "r1")
	if err != nil || len(rates) != 2 || !rates[1].OK || rates[1].Total != 30000 || rates[2].Total != 24000 {
		t.Fatalf("%+v %v", rates, err)
	}
	r, err := quoteStay(adapterQuery(), "r1", 2)
	if err != nil || !r.OK || r.Total != 24000 || r.Nights != 3 {
		t.Errorf("quote = %+v %v", r, err)
	}
	r, _ = quoteStay(adapterQuery(), "r2", 2)
	if r.OK || r.Reason != "no_price" && r.Reason != "sold_out" {
		t.Errorf("unpriced = %+v", r)
	}
}

func TestAdapterQuoteLinesSum(t *testing.T) {
	sum := func(r quoteResult) (n int64) {
		for _, l := range r.Lines {
			if l.Kind != "tax_included" && l.Kind != "city_tax_hotel" {
				n += l.Cents
			}
		}
		return n
	}
	base := quote{Nights: make([]night, 3), RoomCents: 30000, Fees: []line{{Name: "Cleaning", Cents: 2000}}, Currency: "EUR"}
	// Included tax 10%: tax 3091 is part of the 32000, not added.
	inc := base
	inc.TaxCents, inc.TotalCents = 3091, 32000
	r := toQuoteResult(inc, settings{PricesIncludeTax: true})
	if r.Total != 32000 || sum(r) != r.Total || !r.TaxIncluded {
		t.Errorf("included: total %d sum %d", r.Total, sum(r))
	}
	// Exclusive: 10% = 3200 added, total 35200.
	exc := base
	exc.TaxCents, exc.TotalCents = 3200, 35200
	r = toQuoteResult(exc, settings{})
	if r.Total != 35200 || sum(r) != r.Total || r.TaxIncluded {
		t.Errorf("exclusive: total %d sum %d", r.Total, sum(r))
	}
	// City tax 600 at the hotel: in the inventory total, not in ours.
	hotel := base
	hotel.CityTaxCents, hotel.CityTaxAtHotel, hotel.DueAtHotelCents, hotel.TotalCents = 600, true, 600, 32600
	r = toQuoteResult(hotel, settings{PricesIncludeTax: true})
	if r.Total != 32000 || sum(r) != r.Total || r.CityTaxHotel != 600 || r.CityTaxOnline != 0 {
		t.Errorf("hotel city tax: %+v", r)
	}
}

func TestQuoteCityTaxOnlineInTotal(t *testing.T) {
	q := quote{Nights: make([]night, 3), RoomCents: 30000, CityTaxCents: 600, TotalCents: 30600, Currency: "EUR"}
	r := toQuoteResult(q, settings{PricesIncludeTax: true})
	if r.Total != 30600 || r.CityTaxOnline != 600 || r.CityTaxHotel != 0 {
		t.Errorf("%+v", r)
	}
}

func TestAdapterHoldStatuses(t *testing.T) {
	cases := []struct {
		name, units, status, reason string
		write                       any
	}{
		{"held", "[11,12]", "held", "", heldCell},
		{"sold out", "[]", "unavailable", "sold_out", heldCell},
		{"lost every race", "[11]", "unavailable", "sold_out", lostRace},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			holdHost(t, c.units, c.write)
			out, err := holdRoom(adapterQuery(), "r1", 1)
			if err != nil || out.Status != c.status || out.Reason != c.reason {
				t.Fatalf("%+v %v", out, err)
			}
			if c.status == "held" && (out.HoldID != 7 || out.UnitID != 11) {
				t.Errorf("%+v", out)
			}
		})
	}
	t.Run("invalid", func(t *testing.T) {
		holdHost(t, "[11]")
		q := adapterQuery()
		q.Adults = 0
		if out, err := holdRoom(q, "r1", 1); err != nil || out.Status != "invalid" {
			t.Errorf("%+v %v", out, err)
		}
	})
}

func TestChildAgesChargeSupplement(t *testing.T) {
	s := settings{ChildFreeUnderAge: 4}
	if got := childAges(2, s); len(got) != 2 || got[0] != 4 || got[1] != 4 {
		t.Errorf("ages = %v", got)
	}
	if got := childAges(1, settings{ChildFreeUnderAge: 17}); got[0] != 17 {
		t.Errorf("ages = %v", got)
	}
	if got := childAges(0, s); len(got) != 0 {
		t.Errorf("ages = %v", got)
	}
	// One child at the free age pays the supplement: 3 x (10000 + 500).
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return twoPlanCell, nil }
	q := adapterQuery()
	q.Children = 1
	r, err := quoteStay(q, "r1", 1)
	if err != nil || r.Total != 31500 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestRatePlansNullCancelIsNonRefundable(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":1,"code":"flex","name":"Flex","payment_mode":"full","deposit_percent":0,"cancel_days_before":7},
{"id":2,"code":"nr","name":"Saver","payment_mode":"deposit","deposit_percent":30,"cancel_days_before":null}]`, nil
	}
	plans, err := ratePlans()
	if err != nil || len(plans) != 2 {
		t.Fatalf("%+v %v", plans, err)
	}
	if plans[0].CancelDaysBefore == nil || *plans[0].CancelDaysBefore != 7 || plans[1].CancelDaysBefore != nil {
		t.Errorf("plans = %+v", plans)
	}
	assertOneStatement(t, h, "cancel_days_before")
}

func TestPlanByCode(t *testing.T) {
	plans := []ratePlan{{ID: 1, Code: "flex"}, {ID: 2, Code: "nr"}}
	if p, ok := planByCode(plans, "nr"); !ok || p.ID != 2 {
		t.Errorf("%+v %v", p, ok)
	}
	if _, ok := planByCode(plans, "id.1"); ok {
		t.Error("found a plan by id form")
	}
}

// assertOneStatement checks the host saw one db call with args only and that
// the statement passes the guard and holds want.
func assertOneStatement(t *testing.T, h *fakeHost, want string) call {
	t.Helper()
	calls := h.dbCalls()
	if len(calls) != 1 {
		t.Fatalf("%d db calls, want 1", len(calls))
	}
	c := calls[0]
	assertGuardWords(t, c.sql)
	if !strings.Contains(c.sql, want) {
		t.Errorf("SQL lacks %q", want)
	}
	if strings.Contains(c.sql, ";") {
		t.Error("SQL holds more than one statement")
	}
	return c
}

func TestExtendRoomHoldOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"extended":true}`, nil }
	ok, err := extendRoomHold(7, 35)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	c := assertOneStatement(t, h, "GREATEST(expires_at")
	if len(c.args) != 2 || c.args[0] != int64(7) || c.args[1] != 35 {
		t.Errorf("args = %v", c.args)
	}
	if !strings.Contains(c.sql, "booking_id IS NULL") || !strings.Contains(c.sql, "expires_at > now()") {
		t.Error("extend must skip booked nights and lapsed holds")
	}
	h.answer = func(call) (string, error) { return `{"extended":false}`, nil }
	if ok, err := extendRoomHold(7, 35); ok || err != nil {
		t.Errorf("lapsed hold: %v %v", ok, err)
	}
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if _, err := extendRoomHold(7, 35); err == nil {
		t.Error("host error swallowed")
	}
}

func TestReleaseRoomHoldKeepsBookedNights(t *testing.T) {
	h := newFakeHost(t)
	if err := releaseRoomHold(7); err != nil {
		t.Fatal(err)
	}
	c := assertOneStatement(t, h, "booking_id IS NULL")
	if c.fn != sdk.FnDBExec || len(c.args) != 1 || c.args[0] != int64(7) {
		t.Errorf("call = %+v", c)
	}
}

func TestMinNightlyOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"cents":13900}`, nil }
	c, ok, err := minNightly("r1", settings{PricesIncludeTax: true, TaxPercent: 10}, false)
	if err != nil || !ok || c != 13900 {
		t.Fatalf("%d %v %v", c, ok, err)
	}
	c2 := assertOneStatement(t, h, "current_date")
	if len(c2.args) != 2 || c2.args[0] != "r1" || c2.args[1] != false {
		t.Errorf("args = %v", c2.args)
	}
	// Exclusive: 10000 + 10% = 11000.
	h.answer = func(call) (string, error) { return `{"cents":10000}`, nil }
	if c, _, _ := minNightly("r1", settings{TaxPercent: 10}, false); c != 11000 {
		t.Errorf("exclusive = %d", c)
	}
	h.answer = func(call) (string, error) { return `{"cents":null}`, nil }
	if _, ok, err := minNightly("r1", settings{}, false); ok || err != nil {
		t.Errorf("no price: %v %v", ok, err)
	}
}

func TestAdapterStatementsPassGuard(t *testing.T) {
	for _, s := range []string{ratePlansSQL, releaseRoomHoldSQL, extendRoomHoldSQL, minNightlySQL} {
		assertGuardWords(t, s)
	}
}

// The from-price counts base prices and seasons of the coming 365 days only;
// the fake host runs no SQL, so the clause is pinned as text.
func TestMinNightlyBoundsSeasons(t *testing.T) {
	for _, want := range []string{"x.season_id IS NULL OR (", "s.last_night >= current_date", "s.first_night <= current_date + 365"} {
		if !strings.Contains(minNightlySQL, want) {
			t.Errorf("minNightlySQL lacks %q", want)
		}
	}
}

func TestAdapterAvailSellableFilter(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return twoPlanCell, nil }
	rooms, err := availRooms(adapterQuery(), func(id int64) bool { return id == 1 })
	if err != nil || len(rooms) != 2 || rooms[0].FromTotal != 30000 {
		t.Errorf("only plan 1 counts, from 3 x 10000: %+v %v", rooms, err)
	}
	rooms, _ = availRooms(adapterQuery(), func(int64) bool { return false })
	if rooms[0].Available {
		t.Errorf("no sellable plan: %+v", rooms[0])
	}
}

func TestMinNightlyHotelOnlyArg(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"cents":100}`, nil }
	for _, hotelOnly := range []bool{true, false} {
		h.calls = nil
		if _, _, err := minNightly("r1", settings{}, hotelOnly); err != nil {
			t.Fatal(err)
		}
		if c := h.dbCalls(); len(c) != 1 || c[0].args[1] != hotelOnly {
			t.Errorf("hotelOnly %v: %+v", hotelOnly, c)
		}
	}
	if !strings.Contains(minNightlySQL, "p.payment_mode = 'pay_at_hotel'") {
		t.Error("minNightlySQL lacks the plan filter")
	}
}

func TestQuoteResultDiscountLine(t *testing.T) {
	q := quote{Nights: make([]night, 7), RoomCents: 89600, DiscountLabel: "Weekly discount (10%)", DiscountCents: 8960, TotalCents: 80640, Currency: "EUR"}
	r := toQuoteResult(q, settings{PricesIncludeTax: true})
	if len(r.Lines) != 2 || r.Lines[0].Kind != "room" || r.Lines[0].Cents != 89600 ||
		r.Lines[1] != (quoteLine{Label: "Weekly discount (10%)", Cents: -8960, Kind: "discount"}) {
		t.Errorf("lines %+v", r.Lines)
	}
	if r.RoomTotal != 80640 || r.Total != 80640 {
		t.Errorf("room total %d total %d", r.RoomTotal, r.Total)
	}
}
