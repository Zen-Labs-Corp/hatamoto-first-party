package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestPriceNightsRange(t *testing.T) {
	got, err := nights("2027-02-27", "2027-03-02")
	if err != nil || len(got) != 3 || got[0] != "2027-02-27" || got[2] != "2027-03-01" {
		t.Fatalf("nights = %v, %v", got, err)
	}
	for _, c := range [][2]string{{"2027-03-02", "2027-03-02"}, {"2027-03-03", "2027-03-02"}, {"x", "2027-03-02"}, {"2027-06-01", "2027-09-01"}} {
		if _, err := nights(c[0], c[1]); err == nil {
			t.Errorf("nights(%v) accepted", c)
		}
	}
	if got, err := nights("2027-03-01", "2027-03-31"); err != nil || len(got) != 30 {
		t.Errorf("30 nights = %d, %v", len(got), err)
	}
	if got, err := nights("2027-06-01", "2027-08-30"); err != nil || len(got) != 90 {
		t.Errorf("90 nights = %d, %v", len(got), err)
	}
	if got, err := nights("2027-06-01", "2027-07-31"); err != nil || len(got) != 60 {
		t.Errorf("60 nights = %d, %v", len(got), err)
	}
}

func TestMaxStay(t *testing.T) {
	for _, c := range []struct {
		kind    string
		setting int64
		want    int
	}{{"room", 0, 30}, {"", 0, 30}, {"entire_place", 0, 90}, {"room", 45, 45}, {"entire_place", 14, 14}} {
		if got := maxStay(c.kind, c.setting); got != c.want {
			t.Errorf("maxStay(%q, %d) = %d, want %d", c.kind, c.setting, got, c.want)
		}
	}
}

// Brief check 6a: base 10000, season "high" 2027-07-03..2027-07-31 at 15000.
// Stay 07-01..07-04 = nights 07-01, 07-02, 07-03: 10000 + 10000 + 15000 = 35000.
func TestPriceSeasonStay(t *testing.T) {
	p := plan{ID: 1}
	ss := []season{{ID: 7, RatePlanID: ptr(int64(1)), First: "2027-07-03", Last: "2027-07-31"}}
	rows := []priceRow{
		{RatePlanID: 1, RoomTypeID: "r", Adults: 2, Cents: 10000},
		{RatePlanID: 1, RoomTypeID: "r", SeasonID: ptr(int64(7)), Adults: 2, Cents: 15000},
	}
	days, _ := nights("2027-07-01", "2027-07-04")
	var total int64
	for _, d := range days {
		n, ok := nightPrice(d, p, "r", 2, nil, 4, ss, rows)
		if !ok {
			t.Fatalf("%s: no price", d)
		}
		total += n.Cents
	}
	if total != 35000 {
		t.Errorf("total = %d, want 35000", total)
	}
}

// Brief check 6b: rows 1 adult = 8000, 2 adults = 10000, extra adult 2500.
func TestPriceOccupancy(t *testing.T) {
	p := plan{ID: 1, ExtraAdultCents: 2500}
	rows := []priceRow{
		{RatePlanID: 1, RoomTypeID: "r", Adults: 1, Cents: 8000},
		{RatePlanID: 1, RoomTypeID: "r", Adults: 2, Cents: 10000},
	}
	for adults, want := range map[int]int64{1: 8000, 2: 10000, 3: 12500, 4: 15000} { // 3: 10000+1*2500
		n, ok := nightPrice("2027-01-01", p, "r", adults, nil, 4, nil, rows)
		if !ok || n.Cents != want {
			t.Errorf("%d adults = %d, %v, want %d", adults, n.Cents, ok, want)
		}
	}
}

// Brief check 6c: free under 4, supplement 1500, base 10000.
func TestPriceChildren(t *testing.T) {
	p := plan{ID: 1, ChildSupplementCents: 1500}
	rows := []priceRow{{RatePlanID: 1, RoomTypeID: "r", Adults: 2, Cents: 10000}}
	for _, c := range []struct {
		ages []int
		want int64
	}{
		{[]int{3}, 10000},     // under 4: free
		{[]int{4}, 11500},     // 4 pays
		{[]int{3, 10}, 11500}, // only the 10-year-old pays
		{[]int{4, 10}, 13000}, // both pay
		{nil, 10000},
	} {
		n, ok := nightPrice("2027-01-01", p, "r", 2, c.ages, 4, nil, rows)
		if !ok || n.Cents != c.want {
			t.Errorf("ages %v = %d, want %d", c.ages, n.Cents, c.want)
		}
	}
}

func TestPriceSeasonOverlap(t *testing.T) {
	ss := []season{
		{ID: 1, RatePlanID: ptr(int64(1)), First: "2027-07-01", Last: "2027-07-31", Priority: 0}, // 30 days
		{ID: 2, RatePlanID: ptr(int64(1)), First: "2027-07-10", Last: "2027-07-12", Priority: 0}, // 2 days: narrower
		{ID: 3, RatePlanID: ptr(int64(1)), First: "2027-07-01", Last: "2027-07-31", Priority: 5}, // higher priority
		{ID: 4, RatePlanID: ptr(int64(1)), First: "2027-07-01", Last: "2027-07-31", Priority: 5}, // same as 3, later id
		{ID: 5, RatePlanID: ptr(int64(2)), First: "2027-08-01", Last: "2027-08-10", Priority: 9}, // other plan
		{ID: 6, RatePlanID: nil, First: "2027-09-01", Last: "2027-09-10", Priority: 0},           // global
	}
	for _, c := range []struct {
		name string
		day  string
		plan int64
		want int64 // 0 = none
	}{
		{"higher priority beats narrower", "2027-07-11", 1, 3},
		{"lowest id on a full tie", "2027-07-20", 1, 3},
		{"other plan season ignored", "2027-08-05", 1, 0},
		{"own plan season", "2027-08-05", 2, 5},
		{"global season any plan", "2027-09-05", 1, 6},
		{"outside", "2027-10-01", 1, 0},
	} {
		got := seasonFor(c.day, c.plan, ss)
		switch {
		case c.want == 0 && got != nil, c.want != 0 && (got == nil || got.ID != c.want):
			t.Errorf("%s: season = %+v, want id %d", c.name, got, c.want)
		}
	}
	// Narrower wins at the same priority.
	if s := seasonFor("2027-07-11", 1, ss[:2]); s == nil || s.ID != 2 {
		t.Errorf("narrower = %+v, want id 2", s)
	}
}

func TestPriceNoRow(t *testing.T) {
	p := plan{ID: 1}
	rows := []priceRow{{RatePlanID: 1, RoomTypeID: "r", Adults: 2, Cents: 10000}}
	if _, ok := nightPrice("2027-01-01", p, "other", 2, nil, 4, nil, rows); ok {
		t.Error("other room type priced")
	}
	if _, ok := nightPrice("2027-01-01", p, "r", 1, nil, 4, nil, rows); ok {
		t.Error("1 adult priced from a 2-adult row")
	}
	// A season without rows falls back to the base price.
	ss := []season{{ID: 9, First: "2027-01-01", Last: "2027-01-31"}}
	n, ok := nightPrice("2027-01-01", p, "r", 2, nil, 4, ss, rows)
	if !ok || n.Cents != 10000 || n.SeasonID != nil {
		t.Errorf("fallback = %+v, %v", n, ok)
	}
}

func stayOf(cents ...int64) []night {
	ns := make([]night, len(cents))
	for i, c := range cents {
		ns[i] = night{Cents: c}
	}
	return ns
}

// Rounding rule: tax is rounded half up per line, then the lines are summed.
func TestPriceTaxes(t *testing.T) {
	cases := []struct {
		name                 string
		ns                   []night
		fees                 []fee
		incl                 bool
		wantTax, wantTotal   int64
		wantRoom, wantFeeSum int64
	}{
		// 33333 * 10 = 333330, +50 = 333380, /100 = 3333; total 33333 + 3333 = 36666.
		{"exclusive", stayOf(33333), nil, false, 3333, 36666, 33333, 0},
		// Gross 11000 at 10%: (110000 + 55) / 110 = 1000; total stays 11000.
		{"inclusive", stayOf(11000), nil, true, 1000, 11000, 11000, 0},
		// Room 10000 -> 1000; taxable fee 2000 -> 200; total 10000 + 2000 + 1200.
		{"taxable per-stay fee", stayOf(10000), []fee{{Name: "Cleaning", Kind: "per_stay", Cents: 2000, Taxable: true}}, false, 1200, 13200, 10000, 2000},
		// Untaxed per-stay fee: no tax on it.
		{"untaxed fee", stayOf(10000), []fee{{Name: "Cleaning", Kind: "per_stay", Cents: 2000}}, false, 1000, 13000, 10000, 2000},
		// 500 x 3 nights = 1500.
		{"per night", stayOf(0, 0, 0), []fee{{Name: "Linen", Kind: "per_night", Cents: 500}}, false, 0, 1500, 0, 1500},
		// 100 x 2 persons x 3 nights = 600.
		{"per person night", stayOf(0, 0, 0), []fee{{Name: "Breakfast", Kind: "per_person_night", Cents: 100}}, false, 0, 600, 0, 600},
		// 5 cents at 10%: (50 + 50) / 100 = 1; 4 cents: (40 + 50) / 100 = 0.
		{"half up edge", stayOf(5), nil, false, 1, 6, 5, 0},
		{"below half", stayOf(4), nil, false, 0, 4, 4, 0},
		// Per line: 5 -> 1 and 5 -> 1 (sum 2), not 10 -> 1.
		{"rounded per line", stayOf(5), []fee{{Name: "A", Kind: "per_stay", Cents: 5, Taxable: true}}, false, 2, 12, 5, 5},
	}
	for _, c := range cases {
		s := defaultSettings()
		s.TaxPercent, s.PricesIncludeTax, s.CityTaxCents = 10, c.incl, 0
		q := buildQuote(c.ns, c.fees, 2, nil, s, discount{})
		if q.TaxCents != c.wantTax || q.TotalCents != c.wantTotal || q.RoomCents != c.wantRoom {
			t.Errorf("%s: tax %d total %d room %d, want %d %d %d", c.name, q.TaxCents, q.TotalCents, q.RoomCents, c.wantTax, c.wantTotal, c.wantRoom)
		}
		var sum int64
		for _, l := range q.Fees {
			sum += l.Cents
		}
		if sum != c.wantFeeSum {
			t.Errorf("%s: fees %d, want %d", c.name, sum, c.wantFeeSum)
		}
	}
}

func TestPriceTaxOfEdges(t *testing.T) {
	for _, c := range []struct {
		cents, pct int64
		incl       bool
		want       int64
	}{
		{5, 10, false, 1}, {4, 10, false, 0}, {0, 10, true, 0}, {100, 0, true, 0}, {100, 0, false, 0},
		{110, 10, true, 10}, // (1100 + 55) / 110 = 10
	} {
		if got := taxOf(c.cents, c.pct, c.incl); got != c.want {
			t.Errorf("taxOf(%d, %d, %v) = %d, want %d", c.cents, c.pct, c.incl, got, c.want)
		}
	}
}

// City tax 150: 2 adults + a 10-year-old (a 3-year-old is free under 4) = 3
// persons; 10 nights capped at 7: 150 x 3 x 7 = 3150, never taxed.
func TestPriceCityTax(t *testing.T) {
	ns := make([]night, 10)
	for _, c := range []struct {
		collect string
		ages    []int
		tax     int64
		hotel   bool
		due     int64
	}{
		{"hotel", []int{10, 3}, 3150, true, 3150},
		{"online", []int{10, 3}, 3150, false, 0},
		{"hotel", nil, 2100, true, 2100}, // 150 x 2 x 7
	} {
		s := defaultSettings()
		s.PricesIncludeTax, s.CityTaxCents, s.CityTaxMaxNights, s.ChildFreeUnderAge, s.CityTaxCollect = false, 150, 7, 4, c.collect
		q := buildQuote(ns, nil, 2, c.ages, s, discount{})
		if q.CityTaxCents != c.tax || q.CityTaxAtHotel != c.hotel || q.DueAtHotelCents != c.due || q.TotalCents != c.tax {
			t.Errorf("%s %v: %+v", c.collect, c.ages, q)
		}
	}
}

// A season without a row for the room type or occupancy does not hide the
// next covering season.
func TestPriceFallsToNextSeason(t *testing.T) {
	p := plan{ID: 1}
	outer, inner := int64(1), int64(2)
	ss := []season{
		{ID: outer, First: "2027-07-01", Last: "2027-08-31"},
		{ID: inner, First: "2027-07-10", Last: "2027-07-12", Priority: 10},
	}
	rows := []priceRow{
		{RatePlanID: 1, RoomTypeID: "double", Adults: 2, Cents: 10000},
		{RatePlanID: 1, RoomTypeID: "double", SeasonID: &outer, Adults: 2, Cents: 18000},
		{RatePlanID: 1, RoomTypeID: "suite", SeasonID: &inner, Adults: 2, Cents: 30000},
		{RatePlanID: 1, RoomTypeID: "single", Adults: 1, Cents: 7000},
		{RatePlanID: 1, RoomTypeID: "single", SeasonID: &outer, Adults: 1, Cents: 9000},
		{RatePlanID: 1, RoomTypeID: "single", SeasonID: &inner, Adults: 2, Cents: 20000},
	}
	n, ok := nightPrice("2027-07-11", p, "double", 2, nil, 4, ss, rows)
	if !ok || n.Cents != 18000 || n.SeasonID == nil || *n.SeasonID != outer {
		t.Errorf("room type: %+v, %v, want 18000 from season 1", n, ok)
	}
	n, ok = nightPrice("2027-07-11", p, "single", 1, nil, 4, ss, rows)
	if !ok || n.Cents != 9000 {
		t.Errorf("occupancy: %+v, %v, want 9000", n, ok)
	}
	n, ok = nightPrice("2027-07-11", p, "suite", 2, nil, 4, ss, rows)
	if !ok || n.Cents != 30000 {
		t.Errorf("suite: %+v, %v, want 30000", n, ok)
	}
}

func TestStayDiscountPicksOne(t *testing.T) {
	p := plan{WeeklyDiscountPercent: 10, MonthlyDiscountPercent: 20}
	for n, want := range map[int]string{1: "", 6: "", 7: "Weekly discount (10%)", 27: "Weekly discount (10%)", 28: "Monthly discount (20%)", 90: "Monthly discount (20%)"} {
		if got := stayDiscount(p, n).Label; got != want {
			t.Errorf("%d nights: %q, want %q", n, got, want)
		}
	}
	if d := stayDiscount(plan{WeeklyDiscountPercent: 10}, 40); d.Label != "Weekly discount (10%)" {
		t.Errorf("no monthly percent falls back to weekly: %+v", d)
	}
	if d := stayDiscount(plan{}, 40); d != (discount{}) {
		t.Errorf("percent 0: %+v", d)
	}
}

func TestBuildQuoteDiscount(t *testing.T) {
	ns := make([]night, 7)
	for i := range ns {
		ns[i] = night{Cents: 12800}
	}
	s := defaultSettings()
	s.TaxPercent, s.CityTaxCents, s.PricesIncludeTax = 10, 0, false
	fees := []fee{{Name: "Cleaning", Kind: "per_stay", Cents: 2000, Taxable: true}}
	disc := stayDiscount(plan{WeeklyDiscountPercent: 10}, 7)
	q := buildQuote(ns, fees, 2, nil, s, disc)
	// Room 89600, discount 8960 -> 80640; tax 10% on 80640 and on the fee 2000.
	if q.RoomCents != 89600 || q.DiscountCents != 8960 || q.DiscountLabel != "Weekly discount (10%)" || q.TaxCents != 8064+200 || q.TotalCents != 80640+2000+8264 {
		t.Errorf("exclusive: %+v", q)
	}
	s.PricesIncludeTax = true
	q = buildQuote(ns, nil, 2, nil, s, disc)
	// Inclusive: the tax is the part of the net 80640: (806400+55)/110 = 7330.
	if q.TaxCents != 7331 || q.TotalCents != 80640 {
		t.Errorf("inclusive: tax %d total %d", q.TaxCents, q.TotalCents)
	}
	// Half up: 5 cents at 10% is 1 (rounded from 0.5).
	if q := buildQuote(stayOf(5), nil, 2, nil, s, discount{Label: "x", Percent: 10}); q.DiscountCents != 1 {
		t.Errorf("rounding: %d", q.DiscountCents)
	}
}

// With no discount the quote JSON is what 0.2.1 wrote, and an old snapshot decodes.
func TestQuoteDiscountOmitted(t *testing.T) {
	q := buildQuote(stayOf(10000), nil, 2, nil, defaultSettings(), stayDiscount(plan{}, 7))
	raw, err := json.Marshal(q)
	if err != nil || strings.Contains(string(raw), "discount") {
		t.Fatalf("%s %v", raw, err)
	}
	var old quote
	if err := json.Unmarshal(raw, &old); err != nil || old.DiscountCents != 0 {
		t.Errorf("%+v %v", old, err)
	}
}
