package main

import (
	"errors"
	"time"
)

// Limits that keep one availability answer small.
const (
	maxAdults    = 20
	maxChildren  = 20
	maxChildAge  = 17
	maxFreeUnits = 60
)

type availQuery struct {
	CheckIn    string
	CheckOut   string
	Adults     int
	ChildAges  []int
	RoomTypeID string // "" = every room type
	RatePlanID int64  // 0 = every rate plan
	// IgnoreChangeover skips the arrival_day, departure_day and gap rules: the
	// phone owner's override.
	IgnoreChangeover bool
}

type roomType struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	MaxAdults   int     `json:"max_adults"`
	MaxChildren int     `json:"max_children"`
	Closed      bool    `json:"closed"`     // a room-type or hotel block overlaps a night
	FreeUnits   []int64 `json:"free_units"` // ascending ids
	// StayKind is room (or empty) or entire_place; TurnoverNights is the
	// nights kept free after each stay of a whole home.
	StayKind       string `json:"stay_kind,omitempty"`
	TurnoverNights int    `json:"turnover_nights,omitempty"`
	// Gap is set when no unit is free only because of the turnover window.
	Gap *gapNear `json:"gap,omitempty"`
}

// gapNear are the neighbour stays that close the turnover window: the last
// live night before the check-in and the first at or after the check-out
// (dates, "" when that side is clear).
type gapNear struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

type restriction struct {
	RatePlanID      *int64  `json:"rate_plan_id"`
	RoomTypeID      *string `json:"room_type_id"`
	First           string  `json:"first_night"`
	Last            string  `json:"last_night"`
	MinStay         *int    `json:"min_stay"`
	ClosedArrival   bool    `json:"closed_arrival"`
	ClosedDeparture bool    `json:"closed_departure"`
	// ArrivalDays and DepartureDays are weekday masks (Mon=1 ... Sun=64), nil = every day.
	ArrivalDays   *int `json:"arrival_days"`
	DepartureDays *int `json:"departure_days"`
}

// weekdayBit is the mask bit of a date's weekday: Mon=1 ... Sun=64.
func weekdayBit(date string) int {
	d, err := time.Parse(dateLayout, date)
	if err != nil {
		return 0
	}
	return 1 << ((int(d.Weekday()) + 6) % 7)
}

type availData struct {
	RoomTypes    []roomType    `json:"room_types"`
	Plans        []plan        `json:"plans"`
	Seasons      []season      `json:"seasons"`
	Prices       []priceRow    `json:"prices"`
	Restrictions []restriction `json:"restrictions"`
	Fees         []fee         `json:"fees"`
}

type offer struct {
	RoomTypeID string `json:"room_type_id"`
	RatePlanID int64  `json:"rate_plan_id"`
	Available  bool   `json:"available"`
	Reason     string `json:"reason,omitempty"`
	UnitID     int64  `json:"unit_id,omitempty"`
	FreeUnits  int    `json:"free_units"`
	Quote      *quote `json:"quote,omitempty"`
	// Rule explains a refusal by a stay rule, for the guest text.
	Rule *ruleInfo `json:"rule,omitempty"`
	// Kind is the stay_kind of the room type (not part of the JSON).
	Kind string `json:"-"`
}

// ruleInfo is the detail behind arrival_day, departure_day, min_stay, max_stay
// and gap: the allowed weekday mask, the limit in nights, or the neighbour
// nights of a gap.
type ruleInfo struct {
	Days      int    `json:"days,omitempty"`
	Nights    int    `json:"nights,omitempty"`
	GapBefore string `json:"gap_before,omitempty"`
	GapAfter  string `json:"gap_after,omitempty"`
	Turnover  int    `json:"turnover,omitempty"` // nights a gap must leave
}

// availabilitySQL reads everything in one statement. Free unit = active, no
// live night in the range (a booked night, or a hold that has not lapsed) or in
// the turnover window around it, no unit-level closed date. gap names the
// neighbour nights of the first unit that is free except for the window.
// Arguments: $1 check-in, $2 check-out, $3 room type, $4 rate plan, $5 ignore
// the turnover window. Closed room types: a hotel- or room-type-level block
// overlaps a night. Restrictions are read up to and including the check-out day.
const availabilitySQL = `WITH w AS (SELECT $1::date AS ci, $2::date AS co, $3::text AS rt, $4::bigint AS rp),
rts AS (
  SELECT r.id, r.name, r.max_adults, r.max_children, r.stay_kind, r.turnover_nights,
         CASE WHEN $5::boolean THEN 0 ELSE r.turnover_nights END AS tn FROM stay_room_types r, w
  WHERE r.active AND (w.rt = '' OR r.id = w.rt) ORDER BY r.id LIMIT 100
),
pl AS (
  SELECT p.* FROM stay_rate_plans p, w WHERE p.active AND (w.rp = 0 OR p.id = w.rp) ORDER BY p.id LIMIT 100
),
se AS (
  SELECT s.* FROM stay_seasons s, w
  WHERE s.first_night < w.co AND s.last_night >= w.ci AND (s.rate_plan_id IS NULL OR s.rate_plan_id IN (SELECT id FROM pl))
)
SELECT jsonb_build_object(
  'room_types', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'id', r.id, 'name', r.name, 'max_adults', r.max_adults, 'max_children', r.max_children,
      'stay_kind', r.stay_kind, 'turnover_nights', r.turnover_nights,
      'closed', EXISTS (SELECT 1 FROM stay_closed_dates c, w
                        WHERE c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = r.id)
                          AND c.first_night < w.co AND c.last_night >= w.ci),
      'free_units', COALESCE((SELECT jsonb_agg(f.id ORDER BY f.id) FROM (
          SELECT su.id FROM stay_units su, w
          WHERE su.room_type_id = r.id AND su.active
            AND NOT EXISTS (SELECT 1 FROM stay_nights n
                            WHERE (n.unit_id = su.id OR (r.stay_kind = 'entire_place' AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = r.id))) AND n.night >= w.ci - r.tn AND n.night < w.co + r.tn
                              AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
            AND NOT EXISTS (SELECT 1 FROM stay_closed_dates c
                            WHERE c.unit_id = su.id AND c.first_night < w.co AND c.last_night >= w.ci)
          ORDER BY su.id LIMIT 60) f), '[]'::jsonb),
      'gap', (SELECT jsonb_build_object(
          'before', (SELECT to_char(max(n.night), 'YYYY-MM-DD') FROM stay_nights n
                     WHERE (n.unit_id = g.id OR (r.stay_kind = 'entire_place' AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = r.id))) AND n.night >= w.ci - r.tn AND n.night < w.ci
                       AND (n.booking_id IS NOT NULL OR n.expires_at > now())),
          'after', (SELECT to_char(min(n.night), 'YYYY-MM-DD') FROM stay_nights n
                    WHERE (n.unit_id = g.id OR (r.stay_kind = 'entire_place' AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = r.id))) AND n.night >= w.co AND n.night < w.co + r.tn
                      AND (n.booking_id IS NOT NULL OR n.expires_at > now())))
        FROM (SELECT su.id FROM stay_units su, w
              WHERE r.tn > 0 AND su.room_type_id = r.id AND su.active
                AND NOT EXISTS (SELECT 1 FROM stay_nights n
                                WHERE (n.unit_id = su.id OR (r.stay_kind = 'entire_place' AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = r.id))) AND n.night >= w.ci AND n.night < w.co
                                  AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
                AND NOT EXISTS (SELECT 1 FROM stay_closed_dates c
                                WHERE c.unit_id = su.id AND c.first_night < w.co AND c.last_night >= w.ci)
              ORDER BY su.id LIMIT 1) g, w)
    ) ORDER BY r.id) FROM rts r), '[]'::jsonb),
  'plans', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'id', p.id, 'code', p.code, 'name', p.name, 'payment_mode', p.payment_mode,
      'deposit_percent', p.deposit_percent, 'child_supplement_cents', p.child_supplement_cents,
      'extra_adult_cents', p.extra_adult_cents,
      'weekly_discount_percent', p.weekly_discount_percent, 'monthly_discount_percent', p.monthly_discount_percent) ORDER BY p.id) FROM pl p), '[]'::jsonb),
  'seasons', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'id', s.id, 'rate_plan_id', s.rate_plan_id, 'first_night', to_char(s.first_night, 'YYYY-MM-DD'),
      'last_night', to_char(s.last_night, 'YYYY-MM-DD'), 'priority', s.priority) ORDER BY s.id) FROM se s), '[]'::jsonb),
  'prices', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'rate_plan_id', x.rate_plan_id, 'room_type_id', x.room_type_id, 'season_id', x.season_id,
      'adults', x.adults, 'cents', x.cents) ORDER BY x.id)
    FROM stay_prices x WHERE x.rate_plan_id IN (SELECT id FROM pl) AND x.room_type_id IN (SELECT id FROM rts)
      AND (x.season_id IS NULL OR x.season_id IN (SELECT id FROM se))), '[]'::jsonb),
  'restrictions', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'rate_plan_id', z.rate_plan_id, 'room_type_id', z.room_type_id,
      'first_night', to_char(z.first_night, 'YYYY-MM-DD'), 'last_night', to_char(z.last_night, 'YYYY-MM-DD'),
      'min_stay', z.min_stay, 'closed_arrival', z.closed_arrival, 'closed_departure', z.closed_departure,
      'arrival_days', z.arrival_days, 'departure_days', z.departure_days) ORDER BY z.id)
    FROM stay_restrictions z, w WHERE z.first_night <= w.co AND z.last_night >= w.ci), '[]'::jsonb),
  'fees', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'id', e.id, 'name', e.name, 'kind', e.kind, 'cents', e.cents, 'taxable', e.taxable) ORDER BY e.id)
    FROM stay_fees e WHERE e.active), '[]'::jsonb)
)`

func loadAvailability(q availQuery) (availData, error) {
	var d availData
	err := dbJSON(availabilitySQL, &d, q.CheckIn, q.CheckOut, q.RoomTypeID, q.RatePlanID, q.IgnoreChangeover)
	return d, err
}

// validQuery checks the input of an availability question.
func validQuery(q availQuery) error {
	if _, err := nights(q.CheckIn, q.CheckOut); err != nil {
		return err
	}
	if err := checkInBounds(q.CheckIn); err != nil {
		return err
	}
	if q.Adults < 1 || q.Adults > maxAdults {
		return errors.New("adults is 1 to 20")
	}
	if len(q.ChildAges) > maxChildren {
		return errors.New("too many children")
	}
	for _, a := range q.ChildAges {
		if a < 0 || a > maxChildAge {
			return errors.New("a child age is 0 to 17")
		}
	}
	return nil
}

// checkInBounds refuses a check-in in the past, too far ahead, or in a year
// the database does not take. UTC today minus one day tolerates every hotel
// time zone without knowing the hotel's.
func checkInBounds(checkIn string) error {
	d, err := time.Parse(dateLayout, checkIn)
	if err != nil {
		return err
	}
	today := now().UTC().Truncate(24 * time.Hour)
	switch {
	case d.Year() < 2000 || d.Year() > 2100:
		return errors.New("check_in year is 2000 to 2100")
	case d.Before(today.AddDate(0, 0, -1)):
		return errors.New("check_in is in the past")
	case d.After(today.AddDate(maxAheadYears, 0, 0)):
		return errors.New("check_in is too far ahead")
	}
	return nil
}

// maxAheadYears is how far ahead a stay may start.
const maxAheadYears = 2

// invalidOffers is the answer to a malformed question.
func invalidOffers() []offer { return []offer{{Reason: "invalid"}} }

// availability answers a question with one offer per room type and rate plan.
// Malformed input is not an error: it gives one unavailable offer, reason "invalid".
func availability(q availQuery) ([]offer, error) {
	if validQuery(q) != nil {
		return invalidOffers(), nil
	}
	s, err := loadSettings()
	if err != nil {
		return nil, err
	}
	d, err := loadAvailability(q)
	if err != nil {
		return nil, err
	}
	return evaluate(d, q, s), nil
}

// evaluate is pure. Reasons, first match wins: invalid, capacity, closed,
// closed_arrival, closed_departure, arrival_day, departure_day, min_stay,
// max_stay, sold_out, gap, no_price.
func evaluate(d availData, q availQuery, s settings) []offer {
	if validQuery(q) != nil {
		return invalidOffers()
	}
	days, _ := nights(q.CheckIn, q.CheckOut)
	offers := []offer{}
	for _, rt := range d.RoomTypes {
		if q.RoomTypeID != "" && rt.ID != q.RoomTypeID {
			continue
		}
		for _, p := range d.Plans {
			if q.RatePlanID != 0 && p.ID != q.RatePlanID {
				continue
			}
			o := offer{RoomTypeID: rt.ID, RatePlanID: p.ID, FreeUnits: len(rt.FreeUnits), Kind: rt.StayKind}
			if o.Reason, o.Rule = refusal(d, q, rt, p, len(days), s); o.Reason == "" {
				o.Reason = priceOffer(&o, d, q, rt, p, days, s)
			}
			o.Available = o.Reason == ""
			if !o.Available {
				o.UnitID, o.Quote = 0, nil
			} else {
				o.Rule = nil
			}
			offers = append(offers, o)
		}
	}
	return offers
}

// refusal is the first reason that rules the offer out before pricing, or "",
// with the detail of a rule refusal.
func refusal(d availData, q availQuery, rt roomType, p plan, count int, s settings) (string, *ruleInfo) {
	switch {
	case q.Adults > rt.MaxAdults || len(q.ChildAges) > rt.MaxChildren:
		return "capacity", nil
	case rt.Closed:
		return "closed", nil
	}
	minStay, arrival, departure := 1, false, false
	arriveDays, departDays := 127, 127 // weekdays every matching row allows
	arriveBit, departBit := weekdayBit(q.CheckIn), weekdayBit(q.CheckOut)
	for _, r := range d.Restrictions {
		if (r.RatePlanID != nil && *r.RatePlanID != p.ID) || (r.RoomTypeID != nil && *r.RoomTypeID != rt.ID) {
			continue
		}
		if q.CheckIn >= r.First && q.CheckIn <= r.Last {
			arrival = arrival || r.ClosedArrival
			if r.MinStay != nil {
				minStay = max(minStay, *r.MinStay)
			}
			if r.ArrivalDays != nil {
				arriveDays &= *r.ArrivalDays
			}
		}
		if q.CheckOut >= r.First && q.CheckOut <= r.Last {
			departure = departure || r.ClosedDeparture
			if r.DepartureDays != nil {
				departDays &= *r.DepartureDays
			}
		}
	}
	switch {
	case arrival:
		return "closed_arrival", nil
	case departure:
		return "closed_departure", nil
	case !q.IgnoreChangeover && arriveDays&arriveBit == 0:
		return "arrival_day", &ruleInfo{Days: arriveDays}
	case !q.IgnoreChangeover && departDays&departBit == 0:
		return "departure_day", &ruleInfo{Days: departDays}
	case count < minStay:
		return "min_stay", &ruleInfo{Nights: minStay}
	case count > maxStay(rt.StayKind, s.MaxStayNights):
		return "max_stay", &ruleInfo{Nights: maxStay(rt.StayKind, s.MaxStayNights)}
	case len(rt.FreeUnits) == 0 && rt.Gap != nil && !q.IgnoreChangeover:
		return "gap", &ruleInfo{GapBefore: rt.Gap.Before, GapAfter: rt.Gap.After, Turnover: rt.TurnoverNights}
	case len(rt.FreeUnits) == 0:
		return "sold_out", nil
	}
	return "", nil
}

// priceOffer fills the first free unit and the quote, or returns "no_price".
func priceOffer(o *offer, d availData, q availQuery, rt roomType, p plan, days []string, s settings) string {
	ns := make([]night, 0, len(days))
	for _, day := range days {
		n, ok := nightPrice(day, p, rt.ID, q.Adults, q.ChildAges, int(s.ChildFreeUnderAge), d.Seasons, d.Prices)
		if !ok {
			return "no_price"
		}
		ns = append(ns, n)
	}
	quoted := buildQuote(ns, d.Fees, q.Adults, q.ChildAges, s, stayDiscount(p, len(days)))
	o.Quote, o.UnitID = &quoted, rt.FreeUnits[0]
	return ""
}
