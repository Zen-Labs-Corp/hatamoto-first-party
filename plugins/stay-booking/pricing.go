package main

import (
	"errors"
	"sort"
	"strconv"
	"time"
)

// Prices are int64 minor units (cents); there are no floats. Every function in
// this file is pure: it reads neither settings nor the database.

// maxNightsCap is the longest stay of any kind; a room type may allow less (see maxStay).
const maxNightsCap = 90

// maxStay is the longest stay of a room type: the setting when set, else 30
// nights for a room and 90 for a whole home.
func maxStay(kind string, setting int64) int {
	if setting > 0 {
		return int(setting)
	}
	if kind == kindHome {
		return maxNightsCap
	}
	return 30
}

const dateLayout = "2006-01-02"

type season struct {
	ID         int64  `json:"id"`
	RatePlanID *int64 `json:"rate_plan_id"` // nil applies to every plan
	First      string `json:"first_night"`
	Last       string `json:"last_night"` // inclusive
	Priority   int    `json:"priority"`
}

type priceRow struct {
	RatePlanID int64  `json:"rate_plan_id"`
	RoomTypeID string `json:"room_type_id"`
	SeasonID   *int64 `json:"season_id"` // nil is the base price
	Adults     int    `json:"adults"`
	Cents      int64  `json:"cents"`
}

type plan struct {
	ID                   int64  `json:"id"`
	Code                 string `json:"code"`
	Name                 string `json:"name"`
	PaymentMode          string `json:"payment_mode"`
	DepositPercent       int    `json:"deposit_percent"`
	ChildSupplementCents int64  `json:"child_supplement_cents"`
	ExtraAdultCents      int64  `json:"extra_adult_cents"`
	// Discount percents for stays of 7+ and 28+ nights (0 = none).
	WeeklyDiscountPercent  int `json:"weekly_discount_percent"`
	MonthlyDiscountPercent int `json:"monthly_discount_percent"`
}

// discount is the long-stay reduction of one quote.
type discount struct {
	Label   string
	Percent int
}

// stayDiscount is the monthly discount from 28 nights, else the weekly one
// from 7 nights, never both.
func stayDiscount(p plan, n int) discount {
	switch {
	case n >= 28 && p.MonthlyDiscountPercent > 0:
		return discount{Label: "Monthly discount (" + strconv.Itoa(p.MonthlyDiscountPercent) + "%)", Percent: p.MonthlyDiscountPercent}
	case n >= 7 && p.WeeklyDiscountPercent > 0:
		return discount{Label: "Weekly discount (" + strconv.Itoa(p.WeeklyDiscountPercent) + "%)", Percent: p.WeeklyDiscountPercent}
	}
	return discount{}
}

type night struct {
	Date     string `json:"date"`
	Cents    int64  `json:"cents"`
	SeasonID *int64 `json:"season_id"`
}

// nights lists the nights of a stay, [checkIn, checkOut), as YYYY-MM-DD.
func nights(checkIn, checkOut string) ([]string, error) {
	in, err := time.Parse(dateLayout, checkIn)
	if err != nil {
		return nil, errors.New("check_in is not a date")
	}
	out, err := time.Parse(dateLayout, checkOut)
	if err != nil {
		return nil, errors.New("check_out is not a date")
	}
	n := int(out.Sub(in).Hours() / 24) // both UTC midnights: exact days
	if n < 1 || n > maxNightsCap {
		return nil, errors.New("a stay is 1 to 90 nights")
	}
	days := make([]string, n)
	for i := range days {
		days[i] = in.AddDate(0, 0, i).Format(dateLayout)
	}
	return days, nil
}

// coveringSeasons lists the seasons covering day that belong to the plan (or
// to every plan), best first: the highest priority, then the narrowest range,
// then the lowest id. Dates compare as strings (ISO order).
func coveringSeasons(day string, planID int64, ss []season) []season {
	var out []season
	for _, s := range ss {
		if day < s.First || day > s.Last || (s.RatePlanID != nil && *s.RatePlanID != planID) {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return beats(out[i], out[j]) })
	return out
}

// seasonFor is the best covering season, nil when there is none.
func seasonFor(day string, planID int64, ss []season) *season {
	if c := coveringSeasons(day, planID, ss); len(c) > 0 {
		return &c[0]
	}
	return nil
}

func beats(a, b season) bool {
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	if wa, wb := span(a), span(b); wa != wb {
		return wa < wb
	}
	return a.ID < b.ID
}

// span is last - first in days; a malformed date counts as the widest range.
func span(s season) int {
	f, err1 := time.Parse(dateLayout, s.First)
	l, err2 := time.Parse(dateLayout, s.Last)
	if err1 != nil || err2 != nil {
		return 1 << 30
	}
	return int(l.Sub(f).Hours() / 24)
}

// nightPrice prices one night for a room type and party: the price row of the
// best covering season that can price it (else the base row) for exactly `adults`, else the highest row below
// it plus extra_adult_cents per missing adult; plus child_supplement_cents per
// child aged freeUnder or more. ok is false when there is no price row.
func nightPrice(day string, p plan, roomType string, adults int, childAges []int, freeUnder int, ss []season, rows []priceRow) (night, bool) {
	n := night{Date: day}
	for _, s := range coveringSeasons(day, p.ID, ss) {
		if cents, ok := occupancyPrice(p, roomType, &s.ID, adults, rows); ok {
			id := s.ID
			n.Cents, n.SeasonID = cents, &id
			return withChildren(n, p, childAges, freeUnder), true
		}
	}
	cents, ok := occupancyPrice(p, roomType, nil, adults, rows)
	if !ok {
		return night{}, false
	}
	n.Cents = cents
	return withChildren(n, p, childAges, freeUnder), true
}

func withChildren(n night, p plan, ages []int, freeUnder int) night {
	for _, a := range ages {
		if a >= freeUnder {
			n.Cents += p.ChildSupplementCents
		}
	}
	return n
}

// occupancyPrice reads the rows of one season (nil = base) for the plan and
// room type.
func occupancyPrice(p plan, roomType string, seasonID *int64, adults int, rows []priceRow) (int64, bool) {
	var below *priceRow
	for i := range rows {
		r := &rows[i]
		if r.RatePlanID != p.ID || r.RoomTypeID != roomType || !sameID(r.SeasonID, seasonID) {
			continue
		}
		if r.Adults == adults {
			return r.Cents, true
		}
		if r.Adults < adults && (below == nil || r.Adults > below.Adults) {
			below = r
		}
	}
	if below == nil {
		return 0, false
	}
	return below.Cents + int64(adults-below.Adults)*p.ExtraAdultCents, true
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

type fee struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // per_stay | per_night | per_person_night
	Cents   int64  `json:"cents"`
	Taxable bool   `json:"taxable"`
}

type line struct {
	Name  string `json:"name"`
	Cents int64  `json:"cents"`
}

// quote is what a stay costs. TotalCents is everything, city tax included;
// DueAtHotelCents is the part paid at the hotel (the city tax when it is
// collected there).
type quote struct {
	Nights          []night `json:"nights"`
	RoomCents       int64   `json:"room_cents"`
	Fees            []line  `json:"fees"`
	TaxCents        int64   `json:"tax_cents"`
	CityTaxCents    int64   `json:"city_tax_cents"`
	CityTaxAtHotel  bool    `json:"city_tax_at_hotel"`
	TotalCents      int64   `json:"total_cents"`
	DueAtHotelCents int64   `json:"due_at_hotel_cents"`
	Currency        string  `json:"currency"`
	// DiscountCents is the long-stay reduction of RoomCents (before fees and
	// tax), labelled DiscountLabel.
	DiscountLabel string `json:"discount_label,omitempty"`
	DiscountCents int64  `json:"discount_cents,omitempty"`
}

// taxOf is the tax on one line, rounded half up to the cent. Inclusive: cents
// is the gross and the tax is the part of it, cents*pct/(100+pct). Exclusive:
// cents is the net and the tax is cents*pct/100. Taxes are rounded per line,
// then summed.
func taxOf(cents, pct int64, inclusive bool) int64 {
	if inclusive {
		return (cents*pct + (100+pct)/2) / (100 + pct)
	}
	return (cents*pct + 50) / 100
}

// buildQuote totals a priced stay. Tax lines are the room subtotal (nights,
// child supplements included) and each taxable fee. Exclusive prices add the
// tax to the total, inclusive prices already hold it. City tax is never taxed.
// A discount reduces the room subtotal first: tax is on the net amount.
func buildQuote(ns []night, fees []fee, adults int, childAges []int, s settings, disc discount) quote {
	q := quote{Nights: ns, Fees: []line{}, Currency: s.Currency, CityTaxAtHotel: s.CityTaxCollect == "hotel"}
	for _, n := range ns {
		q.RoomCents += n.Cents
	}
	count := int64(len(ns))
	paying := int64(adults) // persons who pay city tax
	for _, a := range childAges {
		if int64(a) >= s.ChildFreeUnderAge {
			paying++
		}
	}
	persons := int64(adults + len(childAges))

	if disc.Percent > 0 {
		q.DiscountLabel = disc.Label
		q.DiscountCents = (q.RoomCents*int64(disc.Percent) + 50) / 100
	}
	taxable := []int64{q.RoomCents - q.DiscountCents}
	var feesTotal int64
	for _, f := range fees {
		var c int64
		switch f.Kind {
		case "per_stay":
			c = f.Cents
		case "per_night":
			c = f.Cents * count
		case "per_person_night":
			c = f.Cents * persons * count
		default:
			continue
		}
		q.Fees = append(q.Fees, line{Name: f.Name, Cents: c})
		feesTotal += c
		if f.Taxable {
			taxable = append(taxable, c)
		}
	}
	for _, c := range taxable {
		q.TaxCents += taxOf(c, s.TaxPercent, s.PricesIncludeTax)
	}
	q.CityTaxCents = s.CityTaxCents * paying * min(count, s.CityTaxMaxNights)

	q.TotalCents = q.RoomCents - q.DiscountCents + feesTotal + q.CityTaxCents
	if !s.PricesIncludeTax {
		q.TotalCents += q.TaxCents
	}
	if q.CityTaxAtHotel {
		q.DueAtHotelCents = q.CityTaxCents
	}
	return q
}
