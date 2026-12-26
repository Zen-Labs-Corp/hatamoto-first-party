package main

import (
	"strings"
	"testing"
)

func TestPriceExtrasUnits(t *testing.T) {
	q := stayQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13", Adults: 2, Children: 1} // 3 nights, 3 guests
	sel := []extra{
		{Name: "Parking", Unit: "night", PriceCents: 1800},
		{Name: "Late checkout", Unit: "stay", PriceCents: 2500},
		{Name: "Breakfast", Unit: "guest", PriceCents: 1000},
		{Name: "Dinner", Unit: "guest_night", PriceCents: 2000},
	}
	lines, total := priceExtras(sel, q)
	// 18.00 x 3 = 54.00, 25.00, 10.00 x 3 = 30.00, 20.00 x 3 x 3 = 180.00.
	want := []int64{5400, 2500, 3000, 18000}
	for i, w := range want {
		if lines[i].Cents != w || lines[i].Kind != "extra" || lines[i].Label != sel[i].Name {
			t.Errorf("line %d = %+v, want %d", i, lines[i], w)
		}
	}
	if total != 28900 {
		t.Errorf("total = %d", total)
	}
	if l, tot := priceExtras(nil, q); len(l) != 0 || tot != 0 {
		t.Errorf("no extras = %v %d", l, tot)
	}
}

// Brief screen 4: room 462.00 + parking 54.00 at 10% included: VAT 42.00 + 4.91
// = 46.91 in a total of 516.00.
func TestWithExtrasTaxPerLine(t *testing.T) {
	s := settings{TaxPercent: 10, PricesIncludeTax: true}
	base := quoteResult{OK: true, RoomTotal: 46200, Tax: 4200, TaxIncluded: true, Total: 46200, Currency: "EUR", Nights: 3,
		Lines: []quoteLine{{"3 nights", 46200, "room"}, {"Tax", 4200, "tax_included"}, {"City tax", 600, "city_tax_hotel"}}}
	got := withExtras(base, []quoteLine{{"Parking", 5400, "extra"}}, s)
	if got.Tax != 4691 || got.Total != 51600 {
		t.Errorf("included: tax %d total %d", got.Tax, got.Total)
	}
	kinds := ""
	for _, l := range got.Lines {
		kinds += l.Kind + " "
	}
	if kinds != "room extra tax_included city_tax_hotel " || got.Lines[2].Cents != 4691 {
		t.Errorf("lines = %+v", got.Lines)
	}
	if len(base.Lines) != 3 || base.Total != 46200 || base.Tax != 4200 {
		t.Errorf("input changed: %+v", base)
	}

	// Exclusive: 462.00 net + 10% = 508.20; parking 54.00 + 5.40.
	s.PricesIncludeTax = false
	ex := quoteResult{OK: true, Tax: 4620, Total: 50820,
		Lines: []quoteLine{{"3 nights", 46200, "room"}, {"Tax", 4620, "tax_added"}}}
	got = withExtras(ex, []quoteLine{{"Parking", 5400, "extra"}}, s)
	if got.Tax != 5160 || got.Total != 56760 {
		t.Errorf("exclusive: tax %d total %d", got.Tax, got.Total)
	}
	var sum int64
	for _, l := range got.Lines {
		if l.Kind != "tax_included" && l.Kind != "city_tax_hotel" {
			sum += l.Cents
		}
	}
	if sum != got.Total {
		t.Errorf("lines sum %d, total %d", sum, got.Total)
	}
	// No tax at all: no tax line appears.
	got = withExtras(quoteResult{Total: 1000, Lines: []quoteLine{{"1 night", 1000, "room"}}}, []quoteLine{{"X", 500, "extra"}}, settings{PricesIncludeTax: true})
	if got.Total != 1500 || got.Tax != 0 || len(got.Lines) != 2 {
		t.Errorf("no tax = %+v", got)
	}
}

func TestListExtrasLeft(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":1,"code":"parking","name":"Parking","unit":"night","price_cents":1800,"cap_per_night":5,"left":5},
{"id":2,"code":"late","name":"Late checkout","unit":"stay","price_cents":2500,"cap_per_night":null,"left":-1}]`, nil
	}
	got, err := listExtras(stayQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Left != 5 || got[0].CapPerNight == nil || *got[0].CapPerNight != 5 || got[1].CapPerNight != nil || got[1].Left != -1 {
		t.Errorf("extras = %+v", got)
	}
}

func TestListExtrasOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	if _, err := listExtras(stayQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13"}); err != nil {
		t.Fatal(err)
	}
	c := assertOneStatement(t, h, "generate_series")
	if len(c.args) != 2 || c.args[0] != "2027-05-10" || c.args[1] != "2027-05-13" {
		t.Errorf("args = %v", c.args)
	}
	if strings.Contains(c.sql, "2027") {
		t.Error("dates are inlined in the SQL")
	}
	for _, s := range []string{"'held', 'confirmed'", "booking_id"} {
		if !strings.Contains(c.sql, s) {
			t.Errorf("SQL lacks %s", s)
		}
	}
}

func TestExtrasCapCTE(t *testing.T) {
	cte := extrasCapCTE(5, 2, 3)
	assertGuardWords(t, cte)
	for _, s := range []string{"$5::bigint[]", "$2::date", "$3::date", "ORDER BY id FOR UPDATE", "xok"} {
		if !strings.Contains(cte, s) {
			t.Errorf("CTE lacks %s", s)
		}
	}
}

// The listing and the capacity gate run on a real Postgres when
// STAY_TEST_DATABASE_URL is set.
func TestExtrasPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stay_extras (code, name, price_cents, unit, cap_per_night) VALUES ('parking', 'Parking', 1800, 'night', 2), ('late', 'Late', 2500, 'stay', NULL)`)
	seed(t, e, `INSERT INTO stay_bookings (code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
		VALUES ('AA-2222', repeat('a', 32), 'sbpaycode0001', 'confirmed', 'r', '2027-05-11', '2027-05-13', 2),
		       ('AA-3333', repeat('b', 32), 'sbpaycode0002', 'cancelled', 'r', '2027-05-10', '2027-05-13', 2)`)
	pid := count(t, e, `SELECT id FROM stay_extras WHERE code = 'parking'`)
	seed(t, e, `INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents)
		SELECT id, $1, 1, 1800, 3600 FROM stay_bookings`, pid)
	got, err := listExtras(stayQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	// One live booking covers the nights of 11 and 12 of a cap of 2: one left.
	if got[0].Code != "parking" && got[1].Code != "parking" {
		t.Fatalf("extras = %+v", got)
	}
	for _, x := range got {
		switch x.Code {
		case "parking":
			if x.Left != 1 {
				t.Errorf("parking left = %d, want 1", x.Left)
			}
		case "late":
			if x.Left != -1 {
				t.Errorf("late left = %d, want -1", x.Left)
			}
		}
	}
	// A stay on a free night has the full cap.
	got, _ = listExtras(stayQuery{CheckIn: "2027-06-01", CheckOut: "2027-06-03"})
	for _, x := range got {
		if x.Code == "parking" && x.Left != 2 {
			t.Errorf("free nights: left = %d", x.Left)
		}
	}
	// The gate: ok while one is left, not once a second booking fills it.
	gate := `WITH ` + extrasCapCTE(1, 2, 3) + ` SELECT jsonb_build_object('ok', (SELECT ok FROM xok))`
	var out struct {
		OK bool `json:"ok"`
	}
	if err := dbJSON(gate, &out, []int64{pid}, "2027-05-10", "2027-05-13"); err != nil || !out.OK {
		t.Errorf("gate with one left: %v %v", out.OK, err)
	}
	seed(t, e, `UPDATE stay_bookings SET status = 'held' WHERE code = 'AA-3333'`)
	if err := dbJSON(gate, &out, []int64{pid}, "2027-05-10", "2027-05-13"); err != nil || out.OK {
		t.Errorf("gate when full: %v %v", out.OK, err)
	}
}

// The discount stays right under the nights line when an extra is added.
func TestWithExtrasKeepsDiscountUnderNights(t *testing.T) {
	s := settings{TaxPercent: 10}
	base := quoteResult{OK: true, RoomTotal: 80640, Total: 80640, Currency: "EUR", Nights: 7,
		Lines: []quoteLine{{"7 nights", 89600, "room"}, {"Weekly discount (10%)", -8960, "discount"}, {"Cleaning", 5000, "fee"}, {"City tax", 600, "city_tax_hotel"}}}
	got := withExtras(base, []quoteLine{{"Dog (per stay)", 2000, "extra"}}, s)
	kinds := ""
	for _, l := range got.Lines {
		kinds += l.Kind + " "
	}
	if kinds != "room discount fee extra tax_added city_tax_hotel " {
		t.Errorf("lines = %+v", got.Lines)
	}
}

// The booked quantities are aggregated once, not per extra and night.
func TestListExtrasNoPerNightSubquery(t *testing.T) {
	if strings.Contains(listExtrasSQL, "be.extra_id = e.id AND") {
		t.Fatal("listExtrasSQL counts booked quantities in a correlated subquery")
	}
}
