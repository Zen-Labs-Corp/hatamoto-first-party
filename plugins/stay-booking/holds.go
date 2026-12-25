package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
)

// holdRequest is what a guest wants to hold: one unit of a room type for
// the nights [CheckIn, CheckOut).
type holdRequest struct {
	RoomTypeID string
	RatePlanID int64
	CheckIn    string
	CheckOut   string
	Adults     int
	ChildAges  []int
	// Override is the phone owner's choice: skip changeover days and turnover.
	Override bool
}

// holdResult is the answer of hold. Status is held, unavailable or invalid.
type holdResult struct {
	Status    string `json:"status"`
	HoldID    int64  `json:"hold_id,omitempty"`
	Code      string `json:"code,omitempty"`
	UnitID    int64  `json:"unit_id,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// maxHoldAttempts caps the tries of one hold: a room type has at most 60 free
// units (maxFreeUnits), plus one more for a code collision.
const maxHoldAttempts = maxFreeUnits + 1

// codeAlphabet has no 0, O, 1, I: codes are read aloud and typed.
const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newHoldCode is a 10-character random code from codeAlphabet.
func newHoldCode() (string, error) {
	max := big.NewInt(int64(len(codeAlphabet)))
	b := make([]byte, 10)
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b), nil
}

// holdUnitSQL is the whole hold, one statement. It picks the first free unit,
// takes every night of [ci, co) and writes the hold row with the count of
// nights really taken. A night that is live for someone else is skipped by
// ON CONFLICT ... WHERE, the count is short and the stay_holds_all_nights
// CHECK aborts the statement: no partial nights ever remain. A lapsed hold's
// nights are taken over here and never block.
//
// Changeover: ck tests the ISO weekday bit (Mon=1 ... Sun=64) of the check-in
// and check-out day against the arrival_days / departure_days masks of the
// matching restrictions. Turnover: the unit needs no live night within
// turnover_nights of the stay (a window of [ci - t, co + t), t = 0 for hotels).
// Unit lock: for a home or a type with turnover, bump bumps hold_seq of the
// picked unit only if it is unchanged, so two holds that pick the same unit
// (adjacent stays included) serialise on the row lock and the loser, which
// wrote nothing, reports picked without held (errLostRace) and is retried on a
// fresh snapshot. A hotel type without turnover takes no lock: UNIQUE
// (unit_id, night) alone guards it, as in 0.2.1. The result's rule names the
// refusal: arrival_day, departure_day or gap.
//
// Arguments: $1 room type, $2 check-in, $3 check-out, $4 hold minutes,
// $5 code, $6 rate plan, $7 adults, $8 children ages (JSON), $9 price
// snapshot (JSON), $10 override (phone owner: skips changeover and turnover).
const holdUnitSQL = `WITH w AS (SELECT $1::text AS rt, $2::date AS ci, $3::date AS co, $10::boolean AS ov),
t AS (SELECT CASE WHEN w.ov THEN 0 ELSE COALESCE((SELECT turnover_nights FROM stay_room_types WHERE id = w.rt), 0) END AS n FROM w),
ck AS (SELECT
  w.ov OR NOT EXISTS (SELECT 1 FROM stay_restrictions z
     WHERE (z.rate_plan_id IS NULL OR z.rate_plan_id = $6::bigint) AND (z.room_type_id IS NULL OR z.room_type_id = w.rt)
       AND w.ci BETWEEN z.first_night AND z.last_night
       AND z.arrival_days IS NOT NULL AND (z.arrival_days::int & (1 << (extract(isodow FROM w.ci)::int - 1))) = 0) AS arrive_ok,
  w.ov OR NOT EXISTS (SELECT 1 FROM stay_restrictions z
     WHERE (z.rate_plan_id IS NULL OR z.rate_plan_id = $6::bigint) AND (z.room_type_id IS NULL OR z.room_type_id = w.rt)
       AND w.co BETWEEN z.first_night AND z.last_night
       AND z.departure_days IS NOT NULL AND (z.departure_days::int & (1 << (extract(isodow FROM w.co)::int - 1))) = 0) AS depart_ok
  FROM w),
hm AS (SELECT COALESCE((SELECT k.stay_kind = 'entire_place' FROM stay_room_types k, w WHERE k.id = w.rt), false) AS home),
base AS (SELECT su.id, su.hold_seq FROM stay_units su, w, hm
      WHERE su.room_type_id = w.rt AND su.active
        AND NOT EXISTS (SELECT 1 FROM stay_nights n
                        WHERE (n.unit_id = su.id OR (hm.home AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = w.rt))) AND n.night >= w.ci AND n.night < w.co
                          AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
        AND NOT EXISTS (SELECT 1 FROM stay_closed_dates c
                        WHERE c.first_night < w.co AND c.last_night >= w.ci
                          AND (c.unit_id = su.id OR (c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = su.room_type_id))))
      ORDER BY su.id),
u AS (SELECT b.id, b.hold_seq FROM base b, ck, t, w, hm
      WHERE ck.arrive_ok AND ck.depart_ok
        AND NOT EXISTS (SELECT 1 FROM stay_nights n
                        WHERE (n.unit_id = b.id OR (hm.home AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = w.rt))) AND n.night >= w.ci - t.n AND n.night < w.co + t.n
                          AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
      ORDER BY b.id LIMIT 1),
bump AS (UPDATE stay_units su SET hold_seq = su.hold_seq + 1 FROM u, t, hm
      WHERE su.id = u.id AND su.hold_seq = u.hold_seq AND (t.n > 0 OR hm.home) RETURNING su.id),
lk AS (SELECT bump.id FROM bump UNION ALL SELECT u.id FROM u, t, hm WHERE NOT (t.n > 0 OR hm.home)),
hid AS (SELECT nextval('stay_holds_id_seq') AS id FROM lk),
n AS (INSERT INTO stay_nights (unit_id, night, hold_id, expires_at)
      SELECT lk.id, w.ci + i, hid.id, now() + make_interval(mins => $4::int)
      FROM lk, hid, w, generate_series(0, (w.co - w.ci) - 1) AS i
      ON CONFLICT (unit_id, night) DO UPDATE SET hold_id = EXCLUDED.hold_id, expires_at = EXCLUDED.expires_at
        WHERE stay_nights.booking_id IS NULL AND stay_nights.expires_at <= now()
      RETURNING night),
h AS (INSERT INTO stay_holds (id, code, unit_id, room_type_id, rate_plan_id, check_in, check_out, adults, children, price, expires_at, nights_held)
      SELECT hid.id, $5, lk.id, w.rt, $6::bigint, w.ci, w.co, $7::int, $8::jsonb, $9::jsonb, now() + make_interval(mins => $4::int), (SELECT count(*) FROM n)
      FROM lk, hid, w RETURNING id, code, unit_id, expires_at)
SELECT jsonb_build_object('held', EXISTS (SELECT 1 FROM h), 'picked', EXISTS (SELECT 1 FROM u), 'hold_id', (SELECT id FROM h), 'code', (SELECT code FROM h),
                          'unit_id', (SELECT unit_id FROM h), 'expires_at', (SELECT expires_at FROM h),
                          'rule', CASE WHEN NOT (SELECT arrive_ok FROM ck) THEN 'arrival_day'
                                       WHEN NOT (SELECT depart_ok FROM ck) THEN 'departure_day'
                                       WHEN NOT EXISTS (SELECT 1 FROM u) AND EXISTS (SELECT 1 FROM base) THEN 'gap' END)`

// errLostRace is a hold that picked a unit and lost it to a concurrent hold
// before writing anything; isLostRace recognises it and hold retries.
var errLostRace = errors.New("hold lost the unit to a concurrent hold")

// holdUnit makes one attempt: exactly one database call. A lost race comes
// back as an error that isLostRace recognises; a refused rule is unavailable
// with that rule as reason; no free unit is sold_out.
func holdUnit(r holdRequest, minutes int64, code string, price quote) (holdResult, error) {
	ages := r.ChildAges
	if ages == nil {
		ages = []int{}
	}
	childrenJSON, err := json.Marshal(ages)
	if err != nil {
		return holdResult{}, err
	}
	priceJSON, err := json.Marshal(price)
	if err != nil {
		return holdResult{}, err
	}
	var out struct {
		Held      bool   `json:"held"`
		Picked    bool   `json:"picked"`
		Rule      string `json:"rule"`
		HoldID    int64  `json:"hold_id"`
		Code      string `json:"code"`
		UnitID    int64  `json:"unit_id"`
		ExpiresAt string `json:"expires_at"`
	}
	err = dbJSON(holdUnitSQL, &out, r.RoomTypeID, r.CheckIn, r.CheckOut, minutes, code, r.RatePlanID,
		r.Adults, string(childrenJSON), string(priceJSON), r.Override)
	if err != nil {
		return holdResult{}, err
	}
	if out.Rule != "" {
		return holdResult{Status: "unavailable", Reason: out.Rule}, nil
	}
	if out.Picked && !out.Held {
		return holdResult{}, errLostRace
	}
	if !out.Held {
		return holdResult{Status: "unavailable", Reason: "sold_out"}, nil
	}
	return holdResult{Status: "held", HoldID: out.HoldID, Code: out.Code, UnitID: out.UnitID, ExpiresAt: out.ExpiresAt}, nil
}

// hold reads availability once, then tries holdUnit: a lost race means the
// next try, up to one try per free unit plus one. Any other error is returned.
func hold(r holdRequest) (holdResult, error) {
	q := availQuery{CheckIn: r.CheckIn, CheckOut: r.CheckOut, Adults: r.Adults, ChildAges: r.ChildAges,
		RoomTypeID: r.RoomTypeID, RatePlanID: r.RatePlanID, IgnoreChangeover: r.Override}
	if r.RoomTypeID == "" || r.RatePlanID == 0 || validQuery(q) != nil {
		return holdResult{Status: "invalid", Reason: "invalid"}, nil
	}
	offers, err := availability(q)
	if err != nil {
		return holdResult{}, err
	}
	if len(offers) != 1 {
		return holdResult{Status: "unavailable", Reason: "not_found"}, nil
	}
	o := offers[0]
	if !o.Available {
		if o.Reason == "invalid" {
			return holdResult{Status: "invalid", Reason: "invalid"}, nil
		}
		return holdResult{Status: "unavailable", Reason: o.Reason}, nil
	}
	s, err := loadSettings()
	if err != nil {
		return holdResult{}, err
	}
	for range min(o.FreeUnits+1, maxHoldAttempts) {
		code, err := newHoldCode()
		if err != nil {
			return holdResult{}, err
		}
		res, err := holdUnit(r, s.HoldMinutes, code, *o.Quote)
		if isLostRace(err) {
			continue
		}
		if err != nil {
			return holdResult{}, err
		}
		return res, nil
	}
	return holdResult{Status: "unavailable", Reason: "sold_out"}, nil
}
