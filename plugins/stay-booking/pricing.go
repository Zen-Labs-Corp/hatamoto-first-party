package main

import (
	"errors"
	"time"
)

// Prices are int64 minor units (cents); there are no floats. Every function in
// this file is pure: it reads neither settings nor the database.

// maxNights is the longest stay.
const maxNights = 30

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
	if n < 1 || n > maxNights {
		return nil, errors.New("a stay is 1 to 30 nights")
	}
	days := make([]string, n)
	for i := range days {
		days[i] = in.AddDate(0, 0, i).Format(dateLayout)
	}
	return days, nil
}

// seasonFor is the season that prices a night: among the seasons covering day
// that belong to the plan (or to every plan), the highest priority, then the
// narrowest range, then the lowest id. Dates compare as strings (ISO order).
func seasonFor(day string, planID int64, ss []season) *season {
	var best *season
	for i := range ss {
		s := &ss[i]
		if day < s.First || day > s.Last || (s.RatePlanID != nil && *s.RatePlanID != planID) {
			continue
		}
		if best == nil || beats(*s, *best) {
			best = s
		}
	}
	return best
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
// season (else the base row) for exactly `adults`, else the highest row below
// it plus extra_adult_cents per missing adult; plus child_supplement_cents per
// child aged freeUnder or more. ok is false when there is no price row.
func nightPrice(day string, p plan, roomType string, adults int, childAges []int, freeUnder int, ss []season, rows []priceRow) (night, bool) {
	n := night{Date: day}
	if s := seasonFor(day, p.ID, ss); s != nil {
		if cents, ok := occupancyPrice(p, roomType, &s.ID, adults, rows); ok {
			n.Cents, n.SeasonID = cents, &s.ID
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
