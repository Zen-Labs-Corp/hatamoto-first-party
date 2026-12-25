package main

import (
	"strings"
	"time"
)

// Date prices have one source. Everything that shows or charges a price for a
// (resource, day), the date check, the calendar, the price grid and the hire
// line of a quote, calls priceFor on a priceBook loaded for the window.

type season struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Year  int    `json:"year"`
	Start string `json:"from"`
	End   string `json:"to"`
}

// special is a special date. Exactly one of Closed, Amount and DayGroup is set.
// Resource "" means every resource.
type special struct {
	ID       int64  `json:"id"`
	Date     string `json:"date"`
	Resource string `json:"resource"`
	DayGroup string `json:"day_group"`
	Amount   *int64 `json:"amount_minor"`
	Closed   bool   `json:"closed"`
	Label    string `json:"label"`
}

// priceBook holds what priceFor needs for a window of days.
type priceBook struct {
	Seasons []season
	// Prices maps resource -> season id -> day group key -> amount in minor units.
	Prices   map[string]map[int64]map[string]int64
	Specials []special
	Groups   []dayGroup
}

// dayPrice is the answer of priceFor. Has is false when no price is set.
type dayPrice struct {
	Amount int64
	Has    bool
	Closed bool
	Season string
	Group  string // key of the day group that priced the day
	Label  string // label of the special date, when one decided
}

// priceFor resolves the price of resource on day (YYYY-MM-DD).
//
// A special date wins: the one for the resource, else the one for all
// resources. It closes the day, sets the amount, or moves the day into another
// day group. Otherwise the season that contains the day (shortest span, then
// highest id) is looked up with the day group of the weekday.
func priceFor(b priceBook, resource, day string) dayPrice {
	t, err := time.Parse(dateLayout, day)
	if err != nil {
		return dayPrice{}
	}
	group := groupOfWeekday(b.Groups, weekDays[(int(t.Weekday())+6)%7])
	var res dayPrice
	if sp := specialFor(b.Specials, resource, day); sp != nil {
		res.Label = sp.Label
		switch {
		case sp.Closed:
			res.Closed = true
			return res
		case sp.Amount != nil:
			res.Amount, res.Has = *sp.Amount, true
			return res
		case sp.DayGroup != "":
			group = sp.DayGroup
		}
	}
	res.Group = group
	best := seasonFor(b.Seasons, day)
	if best == nil || group == "" {
		return res
	}
	res.Season = best.Name
	if amount, ok := b.Prices[resource][best.ID][group]; ok {
		res.Amount, res.Has = amount, true
	}
	return res
}

// groupOfWeekday is the key of the group holding the weekday, "" when none.
func groupOfWeekday(groups []dayGroup, wd string) string {
	for _, g := range groups {
		for _, d := range g.Days {
			if d == wd {
				return g.Key
			}
		}
	}
	return ""
}

// specialFor is the special date of the resource on day, else the one for all.
func specialFor(list []special, resource, day string) *special {
	var all *special
	for i := range list {
		sp := &list[i]
		if sp.Date != day {
			continue
		}
		if sp.Resource == resource {
			return sp
		}
		if sp.Resource == "" {
			all = sp
		}
	}
	return all
}

// seasonFor is the season containing day: shortest span, then highest id.
func seasonFor(seasons []season, day string) *season {
	var best *season
	var bestSpan time.Duration
	for i := range seasons {
		s := &seasons[i]
		if day < s.Start || day > s.End {
			continue
		}
		from, err1 := time.Parse(dateLayout, s.Start)
		to, err2 := time.Parse(dateLayout, s.End)
		if err1 != nil || err2 != nil {
			continue
		}
		span := to.Sub(from)
		if best == nil || span < bestSpan || (span == bestSpan && s.ID > best.ID) {
			best, bestSpan = s, span
		}
	}
	return best
}

const priceBookSQL = `SELECT jsonb_build_object(
  'seasons', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.id, 'name', s.name, 'year', s.year, 'from', s."from", 'to', s."to")
      ORDER BY s."from", s.id) FROM seasons s WHERE s."to" >= $1::date AND s."from" <= $2::date), '[]'::jsonb),
  'prices', COALESCE((SELECT jsonb_agg(jsonb_build_object('resource', p.resource, 'season_id', p.season_id,
      'day_group', p.day_group, 'amount_minor', p.amount_minor))
      FROM date_prices p JOIN seasons s ON s.id = p.season_id WHERE s."to" >= $1::date AND s."from" <= $2::date), '[]'::jsonb),
  'specials', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', d.id, 'date', d.date, 'resource', d.resource, 'day_group', d.day_group,
      'amount_minor', d.amount_minor, 'closed', d.closed, 'label', d.label) ORDER BY d.date, d.id)
      FROM special_dates d WHERE d.date BETWEEN $1::date AND $2::date), '[]'::jsonb))`

// loadPriceBook reads the seasons, prices and special dates that touch the
// days from..to (YYYY-MM-DD), with the day groups of the settings.
func loadPriceBook(s settings, from, to string) (priceBook, error) {
	var raw struct {
		Seasons []season `json:"seasons"`
		Prices  []struct {
			Resource string `json:"resource"`
			SeasonID int64  `json:"season_id"`
			DayGroup string `json:"day_group"`
			Amount   int64  `json:"amount_minor"`
		} `json:"prices"`
		Specials []special `json:"specials"`
	}
	b := priceBook{Prices: map[string]map[int64]map[string]int64{}, Groups: s.Dates.DayGroups}
	if err := dbJSON(priceBookSQL, &raw, from, to); err != nil {
		return b, err
	}
	b.Seasons, b.Specials = raw.Seasons, raw.Specials
	for _, p := range raw.Prices {
		if b.Prices[p.Resource] == nil {
			b.Prices[p.Resource] = map[int64]map[string]int64{}
		}
		if b.Prices[p.Resource][p.SeasonID] == nil {
			b.Prices[p.Resource][p.SeasonID] = map[string]int64{}
		}
		b.Prices[p.Resource][p.SeasonID][p.DayGroup] = p.Amount
	}
	return b, nil
}

// hireLine is the quote line for hiring r on day: one unit at the date price.
// It reports false when the day is closed or has no price.
func hireLine(b priceBook, r resource, day string) (quoteLine, bool) {
	p := priceFor(b, r.Slug, day)
	t, err := time.Parse(dateLayout, day)
	if err != nil || !p.Has || p.Closed {
		return quoteLine{}, false
	}
	desc := strings.TrimSpace("Hire " + r.Name + " " + t.Format("Mon 2 Jan 2006"))
	return quoteLine{Description: capRunes(desc, maxDescRunes), QtyH: 100, UnitPriceMinor: p.Amount}, true
}
