package main

import (
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxSeasons       = 50
	maxPriceRows     = 2000
	maxSpecials      = 400
	maxSeasonNameLen = 80
	maxSpecialLabel  = 80
)

// priceSaveIn is the body of POST /admin/prices. It replaces the seasons, the
// prices of those seasons and the special dates of one year.
type priceSaveIn struct {
	Year    int `json:"year"`
	Seasons []struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Year  int    `json:"year"`
		Start string `json:"from"`
		End   string `json:"to"`
	} `json:"seasons"`
	Prices []struct {
		Resource    string `json:"resource"`
		SeasonID    int64  `json:"season_id"`
		SeasonIndex *int   `json:"season_index"`
		DayGroup    string `json:"day_group"`
		Amount      int64  `json:"amount_minor"`
	} `json:"prices"`
	Specials []struct {
		Date     string `json:"date"`
		Resource string `json:"resource"`
		DayGroup string `json:"day_group"`
		Amount   *int64 `json:"amount_minor"`
		Closed   bool   `json:"closed"`
		Label    string `json:"label"`
	} `json:"specials"`
}

// priceSaveSQL replaces one year of prices in one statement. $1 year, $2
// seasons (with idx), $3 prices (with season_index), $4 special dates. Rows
// that stay are upserted and rows that go are deleted by a key the upserts do
// not touch, so no key is deleted and inserted by the same statement. A season
// without an id gets one from the sequence in the first CTE.
const priceSaveSQL = `WITH sin AS (
  SELECT x.idx, COALESCE(x.id, nextval('seasons_id_seq')) AS id, x.name, x.year, x."from", x."to"
  FROM jsonb_to_recordset($2::jsonb) AS x(idx int, id bigint, name text, year int, "from" date, "to" date)
  WHERE x.id IS NULL OR EXISTS (SELECT 1 FROM seasons o WHERE o.id = x.id AND o.year = $1::int)),
delseasons AS (DELETE FROM seasons WHERE year = $1::int AND id NOT IN (SELECT id FROM sin)),
upseasons AS (
  INSERT INTO seasons (id, name, year, "from", "to") SELECT id, name, year, "from", "to" FROM sin
  ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, "from" = EXCLUDED."from", "to" = EXCLUDED."to"
  WHERE seasons.year = EXCLUDED.year),
np AS (
  SELECT p.resource, sin.id AS season_id, p.day_group, p.amount_minor
  FROM jsonb_to_recordset($3::jsonb) AS p(resource text, season_index int, day_group text, amount_minor bigint)
  JOIN sin ON sin.idx = p.season_index),
delprices AS (
  DELETE FROM date_prices dp WHERE dp.season_id IN (SELECT id FROM sin)
    AND NOT EXISTS (SELECT 1 FROM np WHERE np.resource = dp.resource AND np.season_id = dp.season_id AND np.day_group = dp.day_group)),
upprices AS (
  INSERT INTO date_prices (resource, season_id, day_group, amount_minor) SELECT resource, season_id, day_group, amount_minor FROM np
  ON CONFLICT (resource, season_id, day_group) DO UPDATE SET amount_minor = EXCLUDED.amount_minor),
sp AS (
  SELECT * FROM jsonb_to_recordset($4::jsonb) AS x(date date, resource text, day_group text, amount_minor bigint, closed boolean, label text)),
delspecials AS (
  DELETE FROM special_dates d WHERE d.date BETWEEN make_date($1::int, 1, 1) AND make_date($1::int, 12, 31)
    AND NOT EXISTS (SELECT 1 FROM sp WHERE sp.date = d.date AND coalesce(sp.resource, '') = coalesce(d.resource, '')))
INSERT INTO special_dates (date, resource, day_group, amount_minor, closed, label)
SELECT date, NULLIF(resource, ''), NULLIF(day_group, ''), amount_minor, COALESCE(closed, false), COALESCE(label, '') FROM sp
ON CONFLICT (date, (coalesce(resource, ''))) DO UPDATE SET day_group = EXCLUDED.day_group,
  amount_minor = EXCLUDED.amount_minor, closed = EXCLUDED.closed, label = EXCLUDED.label`

// pricesView is the reply of GET /admin/prices: everything the Prices tab edits.
type pricesView struct {
	Year      int              `json:"year"`
	Currency  string           `json:"currency"`
	Seasons   []season         `json:"seasons"`
	Groups    []dayGroup       `json:"groups"`
	Resources []map[string]any `json:"resources"`
	Prices    []map[string]any `json:"prices"`
	Specials  []special        `json:"specials"`
}

func buildPricesView(s settings, rs []resource, year int) (pricesView, error) {
	b, err := loadPriceBook(s, strconv.Itoa(year)+"-01-01", strconv.Itoa(year)+"-12-31")
	if err != nil {
		return pricesView{}, err
	}
	v := pricesView{Year: year, Currency: s.Currency, Seasons: b.Seasons, Groups: s.Dates.DayGroups, Specials: b.Specials,
		Resources: []map[string]any{}, Prices: []map[string]any{}}
	if v.Seasons == nil {
		v.Seasons = []season{}
	}
	if v.Specials == nil {
		v.Specials = []special{}
	}
	for _, r := range rs {
		v.Resources = append(v.Resources, map[string]any{"slug": r.Slug, "name": r.Name})
		for _, sn := range b.Seasons {
			for _, g := range s.Dates.DayGroups {
				if a, ok := b.Prices[r.Slug][sn.ID][g.Key]; ok {
					v.Prices = append(v.Prices, map[string]any{"resource": r.Slug, "season_id": sn.ID, "day_group": g.Key, "amount_minor": a})
				}
			}
		}
	}
	return v, nil
}

// servePrices is GET /admin/prices?year= (the tab) or ?resource=&date= (the
// price of one day and its quote line), and POST /admin/prices (save a year).
func servePrices(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	if !datesOn(s) {
		return notFound()
	}
	if r.Method == http.MethodPost {
		return savePrices(r, s)
	}
	rs, err := ensureResources(s)
	if err != nil {
		return unavailable()
	}
	if slug, day := queryValue(r, "resource"), queryValue(r, "date"); slug != "" || day != "" {
		return priceOfDay(s, rs, slug, day)
	}
	year, _ := strconv.Atoi(siteToday()[:4])
	if v := queryValue(r, "year"); v != "" {
		y, err := strconv.Atoi(v)
		if err != nil || y < 2000 || y > 2200 {
			return failReply(http.StatusBadRequest, "Check the year.")
		}
		year = y
	}
	v, err := buildPricesView(s, rs, year)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, v)
}

// priceOfDay answers the hire-line lookup of the quote editor, from the same
// resolver as the public pages.
func priceOfDay(s settings, rs []resource, slug, day string) sdk.HTTPResponse {
	var res *resource
	for i := range rs {
		if rs[i].Slug == slug {
			res = &rs[i]
		}
	}
	t, err := time.Parse(dateLayout, day)
	if res == nil || err != nil || t.Format(dateLayout) != day {
		return failReply(http.StatusBadRequest, "Pick a resource and a date.")
	}
	b, err := loadPriceBook(s, day, day)
	if err != nil {
		return unavailable()
	}
	p := priceFor(b, slug, day)
	reply := map[string]any{"ok": true, "amount_minor": p.Amount, "has": p.Has, "closed": p.Closed, "label": p.Label, "line": nil}
	if line, ok := hireLine(b, *res, day); ok {
		reply["line"] = line
	}
	return jsonReply(http.StatusOK, reply)
}

func savePrices(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
	var in priceSaveIn
	if msg := decodeBodyMax(r, &in, maxQuoteBody); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	rs, err := ensureResources(s)
	if err != nil {
		return unavailable()
	}
	seasons, prices, specials, msg := checkPriceSave(s, rs, in)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if err := dbExec(priceSaveSQL, in.Year, seasons, prices, specials); err != nil {
		return unavailable()
	}
	v, err := buildPricesView(s, rs, in.Year)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "prices": v})
}

// checkPriceSave validates a save and returns the rows for priceSaveSQL.
func checkPriceSave(s settings, rs []resource, in priceSaveIn) (seasons, prices, specials []map[string]any, msg string) {
	if in.Year < 2000 || in.Year > 2200 {
		return nil, nil, nil, "Check the year."
	}
	if len(in.Seasons) > maxSeasons || len(in.Prices) > maxPriceRows || len(in.Specials) > maxSpecials {
		return nil, nil, nil, "Too many rows."
	}
	slugs := map[string]bool{}
	for _, r := range rs {
		slugs[r.Slug] = true
	}
	groups := map[string]bool{}
	for _, g := range s.Dates.DayGroups {
		groups[g.Key] = true
	}
	validDay := func(d string) (time.Time, bool) {
		t, err := time.Parse(dateLayout, d)
		return t, err == nil && t.Format(dateLayout) == d
	}
	seasons, prices, specials = []map[string]any{}, []map[string]any{}, []map[string]any{}
	byID := map[int64]int{}
	for i, sn := range in.Seasons {
		from, ok1 := validDay(sn.Start)
		to, ok2 := validDay(sn.End)
		if n := utf8.RuneCountInString(sn.Name); n < 1 || n > maxSeasonNameLen || !ok1 || !ok2 || to.Before(from) {
			return nil, nil, nil, "Each season needs a name and a start and end date."
		}
		if sn.Year != 0 && sn.Year != in.Year {
			return nil, nil, nil, "Every season must be in the year you are saving."
		}
		row := map[string]any{"idx": i, "name": sn.Name, "year": in.Year, "from": sn.Start, "to": sn.End}
		if sn.ID != 0 {
			if sn.ID < 0 {
				return nil, nil, nil, "Check the season."
			}
			if _, dup := byID[sn.ID]; dup {
				return nil, nil, nil, "A season is listed twice."
			}
			byID[sn.ID] = i
			row["id"] = sn.ID
		}
		seasons = append(seasons, row)
	}
	seen := map[string]bool{}
	for _, p := range in.Prices {
		idx := -1
		switch {
		case p.SeasonIndex != nil:
			idx = *p.SeasonIndex
		case p.SeasonID != 0:
			if i, ok := byID[p.SeasonID]; ok {
				idx = i
			}
		}
		key := p.Resource + "|" + strconv.Itoa(idx) + "|" + p.DayGroup
		switch {
		case idx < 0 || idx >= len(in.Seasons):
			return nil, nil, nil, "A price names a season that is not in the list."
		case !slugs[p.Resource]:
			return nil, nil, nil, "A price names an unknown resource."
		case !groups[p.DayGroup]:
			return nil, nil, nil, "A price names an unknown day group."
		case p.Amount < 0 || p.Amount > maxAmountMinor:
			return nil, nil, nil, "Check the prices."
		case seen[key]:
			return nil, nil, nil, "A price is listed twice."
		}
		seen[key] = true
		prices = append(prices, map[string]any{"resource": p.Resource, "season_index": idx, "day_group": p.DayGroup, "amount_minor": p.Amount})
	}
	seen = map[string]bool{}
	for _, sp := range in.Specials {
		t, ok := validDay(sp.Date)
		kinds := 0
		if sp.Closed {
			kinds++
		}
		if sp.Amount != nil {
			kinds++
		}
		if sp.DayGroup != "" {
			kinds++
		}
		key := sp.Date + "|" + sp.Resource
		switch {
		case !ok || t.Year() != in.Year:
			return nil, nil, nil, "A special date must be a day of the year you are saving."
		case sp.Resource != "" && !slugs[sp.Resource]:
			return nil, nil, nil, "A special date names an unknown resource."
		case kinds != 1:
			return nil, nil, nil, "A special date either closes the day, sets a price or uses a day group."
		case sp.DayGroup != "" && !groups[sp.DayGroup]:
			return nil, nil, nil, "A special date names an unknown day group."
		case sp.Amount != nil && (*sp.Amount < 0 || *sp.Amount > maxAmountMinor):
			return nil, nil, nil, "Check the prices."
		case utf8.RuneCountInString(sp.Label) > maxSpecialLabel:
			return nil, nil, nil, "A label can have up to 80 characters."
		case seen[key]:
			return nil, nil, nil, "A special date is listed twice."
		}
		seen[key] = true
		row := map[string]any{"date": sp.Date, "resource": sp.Resource, "day_group": sp.DayGroup, "closed": sp.Closed, "label": sp.Label}
		if sp.Amount != nil {
			row["amount_minor"] = *sp.Amount
		}
		specials = append(specials, row)
	}
	return seasons, prices, specials, ""
}
