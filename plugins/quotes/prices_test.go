package main

import "testing"

func amt(n int64) *int64 { return &n }

// fixtureBook is the price fixture of the A2 checks: two seasons (the short
// one inside the long one), the default day groups, hall and lawn prices and
// three special dates. 2030-07-06 is a Saturday.
func fixtureBook() priceBook {
	return priceBook{
		Groups: defaultDayGroups(),
		Seasons: []season{
			{ID: 1, Name: "Year", Year: 2030, Start: "2030-01-01", End: "2030-12-31"},
			{ID: 2, Name: "Summer", Year: 2030, Start: "2030-06-01", End: "2030-08-31"},
			{ID: 3, Name: "Peak", Year: 2030, Start: "2030-07-01", End: "2030-07-31"},
			{ID: 4, Name: "Peak copy", Year: 2030, Start: "2030-07-01", End: "2030-07-31"},
		},
		Prices: map[string]map[int64]map[string]int64{
			"hall": {
				1: {"mon-tue-wed": 100000, "thu-sun": 150000, "fri": 200000, "sat": 250000},
				2: {"mon-tue-wed": 120000, "thu-sun": 170000, "fri": 220000, "sat": 270000},
				3: {"sat": 300000},
				4: {"sat": 310000},
			},
			"lawn": {1: {"sat": 50000}},
		},
		Specials: []special{
			{ID: 1, Date: "2030-12-25", Closed: true, Label: "Closed"},
			{ID: 2, Date: "2030-12-31", Resource: "hall", Amount: amt(500000), Label: "New Year"},
			{ID: 3, Date: "2030-05-06", Resource: "hall", DayGroup: "sat", Label: "Bank holiday"},
			{ID: 4, Date: "2030-12-31", Amount: amt(1), Label: "all resources"},
		},
	}
}

func TestPriceFor(t *testing.T) {
	b := fixtureBook()
	cases := []struct {
		name, resource, day string
		want                dayPrice
	}{
		{"plain season, Monday", "hall", "2030-03-04", dayPrice{Amount: 100000, Has: true, Season: "Year", Group: "mon-tue-wed"}},
		{"plain season, Sunday is Thu and Sun", "hall", "2030-03-03", dayPrice{Amount: 150000, Has: true, Season: "Year", Group: "thu-sun"}},
		{"shorter season wins", "hall", "2030-06-10", dayPrice{Amount: 120000, Has: true, Season: "Summer", Group: "mon-tue-wed"}},
		{"shortest span, then highest id", "hall", "2030-07-06", dayPrice{Amount: 310000, Has: true, Season: "Peak copy", Group: "sat"}},
		{"season with no price for the group", "hall", "2030-07-08", dayPrice{Season: "Peak copy", Group: "mon-tue-wed"}},
		{"resource without prices", "bar", "2030-03-04", dayPrice{Season: "Year", Group: "mon-tue-wed"}},
		{"another resource", "lawn", "2030-03-02", dayPrice{Amount: 50000, Has: true, Season: "Year", Group: "sat"}},
		{"special for all closes", "hall", "2030-12-25", dayPrice{Closed: true, Label: "Closed"}},
		{"special for the resource beats the one for all", "hall", "2030-12-31", dayPrice{Amount: 500000, Has: true, Label: "New Year"}},
		{"special for all applies to the rest", "lawn", "2030-12-31", dayPrice{Amount: 1, Has: true, Label: "all resources"}},
		{"day group override", "hall", "2030-05-06", dayPrice{Amount: 250000, Has: true, Season: "Year", Group: "sat", Label: "Bank holiday"}},
		{"day outside every season", "hall", "2031-01-06", dayPrice{Group: "mon-tue-wed"}},
		{"bad day", "hall", "2030-13-01", dayPrice{}},
	}
	for _, c := range cases {
		if got := priceFor(b, c.resource, c.day); got != c.want {
			t.Errorf("%s: priceFor(%s, %s) = %+v, want %+v", c.name, c.resource, c.day, got, c.want)
		}
	}
}

func TestPriceForDayWithoutGroup(t *testing.T) {
	b := fixtureBook()
	b.Groups = cleanDayGroups([]dayGroup{{Label: "Weekend", Days: []string{"sat", "sun"}}})
	if got := priceFor(b, "hall", "2030-03-04"); got.Has || got.Group != "" {
		t.Errorf("a Monday with no group = %+v", got)
	}
}

func TestHireLine(t *testing.T) {
	b := fixtureBook()
	l, ok := hireLine(b, resource{Slug: "hall", Name: "Great Hall"}, "2030-03-02")
	if !ok || l.Description != "Hire Great Hall Sat 2 Mar 2030" || l.QtyH != 100 || l.UnitPriceMinor != 250000 {
		t.Errorf("line = %+v, %v", l, ok)
	}
	if _, ok := hireLine(b, resource{Slug: "hall", Name: "Great Hall"}, "2030-12-25"); ok {
		t.Error("a closed day produced a line")
	}
	if _, ok := hireLine(b, resource{Slug: "bar", Name: "Bar"}, "2030-03-02"); ok {
		t.Error("a day without a price produced a line")
	}
}
