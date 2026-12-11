package main

import (
	"encoding/json"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

const (
	sqlZones = `SELECT COALESCE(jsonb_agg(to_jsonb(z) ORDER BY z.position, z.id), '[]'::jsonb) FROM zones z WHERE z.active`

	sqlPickups = `SELECT COALESCE(jsonb_agg(to_jsonb(p) ORDER BY p.position, p.id), '[]'::jsonb)
FROM (SELECT * FROM pickup_locations WHERE active ORDER BY position, id LIMIT ` + maxPickupsText + `) p`

	// maxRates is the most rates a zone holds (CONTRACT.md § 15).
	maxRates = 5
)

// maxPickupsText is maxPickups for the statement text.
const maxPickupsText = "3"

// zone is an active delivery zone. Rates and Regions hold only the valid items.
type zone struct {
	ID        int64
	Name      string
	Countries []string
	Rates     []cartmath.Rate
	Regions   []cartmath.Region
}

// pickup is an active collection point.
type pickup struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	Instructions string `json:"instructions"`
	ReadyText    string `json:"ready_text"`
}

// zoneRow is a zones row as the database returns it.
type zoneRow struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Countries []string        `json:"countries"`
	Rates     json.RawMessage `json:"rates"`
	Regions   json.RawMessage `json:"regions"`
}

type rateRow struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Amount   int64  `json:"amount"`
	FreeOver int64  `json:"free_over"`
	DaysMin  int    `json:"days_min"`
	DaysMax  int    `json:"days_max"`

	Kind      string          `json:"kind,omitempty"`
	Bands     []cartmath.Band `json:"bands,omitempty"`
	Postcodes []string        `json:"postcodes,omitempty"`
	MinOrder  int64           `json:"min_order,omitempty"`
}

// rate turns a stored rate into a priced one; ok is false for a rate the
// contract does not allow (unknown kind, bad bands, bad postcodes).
func (x rateRow) rate() (cartmath.Rate, bool) {
	r := cartmath.Rate{Key: x.Key, Name: x.Name, Amount: x.Amount, FreeOver: x.FreeOver, DaysMin: x.DaysMin, DaysMax: x.DaysMax, MinOrder: x.MinOrder}
	switch x.Kind {
	case "", cartmath.KindFlat:
		r.Kind = cartmath.KindFlat
	case cartmath.KindWeight, cartmath.KindValue:
		if cartmath.ValidBands(x.Bands, maxMoney) != "" {
			return r, false
		}
		r.Kind, r.Bands = x.Kind, x.Bands
	default:
		return r, false
	}
	pcs, msg := cartmath.NormPostcodes(x.Postcodes)
	if msg != "" || x.MinOrder < 0 {
		return r, false
	}
	r.Postcodes = pcs
	return r, true
}

// loadZones reads the active zones in position order. A malformed row or rate
// is skipped, not fatal: the other zones still serve.
func loadZones() ([]zone, error) {
	var rows []json.RawMessage
	if err := dbJSON(sqlZones, &rows); err != nil {
		return nil, err
	}
	var out []zone
	for _, raw := range rows {
		var r zoneRow
		if json.Unmarshal(raw, &r) != nil || r.ID <= 0 || strings.TrimSpace(r.Name) == "" {
			continue
		}
		z := zone{ID: r.ID, Name: r.Name, Regions: cartmath.ParseRegions(r.Regions)}
		for _, c := range r.Countries {
			if countryRe.MatchString(c) {
				z.Countries = append(z.Countries, c)
			}
		}
		var rates []rateRow
		_ = json.Unmarshal(r.Rates, &rates)
		for _, x := range rates {
			if x.Key == "" || strings.TrimSpace(x.Name) == "" || x.Amount < 0 || x.FreeOver < 0 || len(z.Rates) == maxRates {
				continue
			}
			if rate, ok := x.rate(); ok {
				z.Rates = append(z.Rates, rate)
			}
		}
		out = append(out, z)
	}
	return out, nil
}

// zoneFor is the first zone, by position, that serves the country.
func zoneFor(zs []zone, country string) (zone, bool) {
	for _, z := range zs {
		for _, c := range z.Countries {
			if c == country {
				return z, true
			}
		}
	}
	return zone{}, false
}

// loadPickups reads the active collection points, at most maxPickups.
func loadPickups() ([]pickup, error) {
	var rows []pickup
	if err := dbJSON(sqlPickups, &rows); err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, p := range rows {
		if p.ID > 0 && strings.TrimSpace(p.Name) != "" && len(out) < maxPickups {
			out = append(out, p)
		}
	}
	return out, nil
}

// homeZoneFreeOver is the lowest free-delivery threshold among the rates of
// the zone serving the shop's country, and the zone's name. Any failure or a
// zone without a threshold shows no gap line.
func homeZoneFreeOver() (threshold int64, zoneName string, ok bool) {
	f, err := readFlow()
	if err != nil {
		return 0, "", false
	}
	zs, err := loadZones()
	if err != nil {
		return 0, "", false
	}
	z, found := zoneFor(zs, f.Country)
	if !found {
		return 0, "", false
	}
	for _, r := range z.Rates {
		if r.FreeOver > 0 && (!ok || r.FreeOver < threshold) {
			threshold, ok = r.FreeOver, true
		}
	}
	return threshold, z.Name, ok
}
