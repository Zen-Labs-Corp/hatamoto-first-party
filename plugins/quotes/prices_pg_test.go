package main

import (
	"reflect"
	"testing"
)

// seedFixtureBook writes fixtureBook's data to the database.
func seedFixtureBook(t *testing.T, e *pgEnvT) {
	t.Helper()
	b := fixtureBook()
	for _, s := range b.Seasons {
		seed(t, e, `INSERT INTO seasons (id, name, year, "from", "to") VALUES ($1, $2, $3, $4::date, $5::date)`, s.ID, s.Name, s.Year, s.Start, s.End)
	}
	for res, bySeason := range b.Prices {
		for sid, byGroup := range bySeason {
			for g, a := range byGroup {
				seed(t, e, `INSERT INTO date_prices (resource, season_id, day_group, amount_minor) VALUES ($1, $2, $3, $4)`, res, sid, g, a)
			}
		}
	}
	for _, sp := range b.Specials {
		var res any
		if sp.Resource != "" {
			res = sp.Resource
		}
		var grp any
		if sp.DayGroup != "" {
			grp = sp.DayGroup
		}
		seed(t, e, `INSERT INTO special_dates (date, resource, day_group, amount_minor, closed, label) VALUES ($1::date, $2, $3, $4, $5, $6)`,
			sp.Date, res, grp, sp.Amount, sp.Closed, sp.Label)
	}
}

func TestPGLoadPriceBookMatchesFixture(t *testing.T) {
	e := openPG(t)
	seedFixtureBook(t, e)
	s := settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
	got, err := loadPriceBook(s, "2030-01-01", "2030-12-31")
	if err != nil {
		t.Fatal(err)
	}
	want := fixtureBook()
	if !reflect.DeepEqual(got.Prices, want.Prices) || len(got.Seasons) != 4 || len(got.Specials) != 4 {
		t.Fatalf("loaded book differs: %+v", got)
	}
	for _, c := range []struct{ res, day string }{{"hall", "2030-07-06"}, {"hall", "2030-12-31"}, {"lawn", "2030-12-31"}, {"hall", "2030-12-25"}, {"hall", "2030-05-06"}} {
		if a, b := priceFor(got, c.res, c.day), priceFor(want, c.res, c.day); a != b {
			t.Errorf("%s %s: loaded %+v, fixture %+v", c.res, c.day, a, b)
		}
	}
	// The window cuts what is loaded.
	june, err := loadPriceBook(s, "2030-06-10", "2030-06-20")
	if err != nil || len(june.Seasons) != 2 || len(june.Specials) != 0 {
		t.Errorf("window book = %d seasons, %d specials, %v", len(june.Seasons), len(june.Specials), err)
	}
}
