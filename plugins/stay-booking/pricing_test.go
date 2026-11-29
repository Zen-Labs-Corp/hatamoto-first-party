package main

import "testing"

func ptr[T any](v T) *T { return &v }

func TestPriceNightsRange(t *testing.T) {
	got, err := nights("2027-02-27", "2027-03-02")
	if err != nil || len(got) != 3 || got[0] != "2027-02-27" || got[2] != "2027-03-01" {
		t.Fatalf("nights = %v, %v", got, err)
	}
	for _, c := range [][2]string{{"2027-03-02", "2027-03-02"}, {"2027-03-03", "2027-03-02"}, {"x", "2027-03-02"}, {"2027-03-01", "2027-04-01"}} {
		if _, err := nights(c[0], c[1]); err == nil {
			t.Errorf("nights(%v) accepted", c)
		}
	}
	if got, err := nights("2027-03-01", "2027-03-31"); err != nil || len(got) != 30 {
		t.Errorf("30 nights = %d, %v", len(got), err)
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
