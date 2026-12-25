package main

import (
	"errors"
	"strconv"
)

// This file is the only place the booking flow calls the inventory layer
// (availability, quote, hold) and writes its tables. Nothing here prices or
// holds on its own: availability and hold are the inventory functions, called
// unchanged. Only the single-hold release and extend, the rate plan list and
// the minimum nightly price are SQL of this file.

// stayQuery is a guest's search: nights [CheckIn, CheckOut), YYYY-MM-DD.
type stayQuery struct {
	CheckIn, CheckOut string
	Adults, Children  int
}

// roomAvail is one room type's answer to a search. FromTotal is the lowest
// flow total over its available offers.
type roomAvail struct {
	Rule       *ruleInfo
	Kind       string
	RoomTypeID string
	Available  bool
	UnitsLeft  int
	Reason     string
	FromTotal  int64
	Currency   string
}

// quoteLine kinds: room, fee, extra, tax_included, tax_added, city_tax_hotel,
// city_tax_online.
type quoteLine struct {
	Label string `json:"label"`
	Cents int64  `json:"cents"`
	Kind  string `json:"kind"`
}

// quoteResult is a priced stay. Total is what the flow charges: the inventory
// total without the city tax due at the hotel. It holds CityTaxOnline and any
// tax added on top of the prices, never CityTaxHotel.
//
// The JSON tags are the snapshot a booking stores in stay_bookings.quote.
type quoteResult struct {
	OK            bool        `json:"ok"`
	Reason        string      `json:"reason,omitempty"`
	Lines         []quoteLine `json:"lines"`
	RoomTotal     int64       `json:"room_total"`
	Tax           int64       `json:"tax"`
	TaxIncluded   bool        `json:"tax_included"`
	CityTaxHotel  int64       `json:"city_tax_hotel"`
	CityTaxOnline int64       `json:"city_tax_online"`
	Total         int64       `json:"total"`
	Currency      string      `json:"currency"`
	Nights        int         `json:"nights"`
	Rule          *ruleInfo   `json:"rule,omitempty"` // detail of a rule refusal
	kind          string      // stay_kind of the room type, for the guest wording
}

// ratePlan is an active rate plan. CancelDaysBefore nil means non-refundable.
type ratePlan struct {
	ID                int64  `json:"id"`
	Code              string `json:"code"`
	Name              string `json:"name"`
	PayMode           string `json:"payment_mode"`
	DepositPct        int    `json:"deposit_percent"`
	CancelDaysBefore  *int   `json:"cancel_days_before"`
	BalanceDaysBefore int    `json:"balance_days_before"` // whole homes with a deposit only
}

// holdOut is the answer of holdRoom.
type holdOut struct {
	Status    string // held, unavailable or invalid
	HoldID    int64
	UnitID    int64
	ExpiresAt string
	Reason    string
}

var errInvalidSearch = errors.New("invalid search")

// childAges treats every child as at the free age, so each is charged the
// plan's child supplement and city tax (the search asks a count only).
func childAges(n int, s settings) []int {
	ages := make([]int, n)
	for i := range ages {
		ages[i] = int(min(s.ChildFreeUnderAge, maxChildAge))
	}
	return ages
}

func toAvailQuery(q stayQuery, s settings, roomTypeID string, planID int64) availQuery {
	return availQuery{CheckIn: q.CheckIn, CheckOut: q.CheckOut, Adults: q.Adults,
		ChildAges: childAges(q.Children, s), RoomTypeID: roomTypeID, RatePlanID: planID}
}

// toQuoteResult maps an inventory quote. Total = TotalCents - DueAtHotelCents.
func toQuoteResult(q quote, s settings) quoteResult {
	r := quoteResult{OK: true, Lines: []quoteLine{}, RoomTotal: q.RoomCents - q.DiscountCents, Tax: q.TaxCents,
		TaxIncluded: s.PricesIncludeTax, Total: q.TotalCents - q.DueAtHotelCents,
		Currency: q.Currency, Nights: len(q.Nights)}
	r.Lines = append(r.Lines, quoteLine{Label: nightsLabel(len(q.Nights)), Cents: q.RoomCents, Kind: "room"})
	if q.DiscountCents > 0 {
		r.Lines = append(r.Lines, quoteLine{Label: q.DiscountLabel, Cents: -q.DiscountCents, Kind: "discount"})
	}
	for _, f := range q.Fees {
		r.Lines = append(r.Lines, quoteLine{Label: f.Name, Cents: f.Cents, Kind: "fee"})
	}
	if q.TaxCents > 0 {
		kind := "tax_added"
		if s.PricesIncludeTax {
			kind = "tax_included"
		}
		r.Lines = append(r.Lines, quoteLine{Label: "Tax", Cents: q.TaxCents, Kind: kind})
	}
	if q.CityTaxCents > 0 {
		if q.CityTaxAtHotel {
			r.CityTaxHotel = q.CityTaxCents
			r.Lines = append(r.Lines, quoteLine{Label: "City tax", Cents: q.CityTaxCents, Kind: "city_tax_hotel"})
		} else {
			r.CityTaxOnline = q.CityTaxCents
			r.Lines = append(r.Lines, quoteLine{Label: "City tax", Cents: q.CityTaxCents, Kind: "city_tax_online"})
		}
	}
	return r
}

func nightsLabel(n int) string {
	if n == 1 {
		return "1 night"
	}
	return strconv.Itoa(n) + " nights"
}

// availRooms answers a search for every room type with one availability call.
// sellable limits the plans that count (nil: every plan).
func availRooms(q stayQuery, sellable func(planID int64) bool) ([]roomAvail, error) {
	s, err := loadSettings()
	if err != nil {
		return nil, err
	}
	offers, err := availability(toAvailQuery(q, s, "", 0))
	if err != nil {
		return nil, err
	}
	if len(offers) == 1 && offers[0].RoomTypeID == "" {
		return nil, errInvalidSearch
	}
	var out []roomAvail
	idx := map[string]int{}
	for _, o := range offers {
		i, ok := idx[o.RoomTypeID]
		if !ok {
			i = len(out)
			idx[o.RoomTypeID] = i
			out = append(out, roomAvail{RoomTypeID: o.RoomTypeID, Reason: o.Reason, Rule: o.Rule, Kind: o.Kind, Currency: s.Currency})
		}
		r := &out[i]
		if !o.Available || sellable != nil && !sellable(o.RatePlanID) {
			continue
		}
		total := toQuoteResult(*o.Quote, s).Total
		if !r.Available || total < r.FromTotal {
			r.FromTotal = total
		}
		r.Available, r.Reason, r.Rule = true, "", nil
		r.UnitsLeft = max(r.UnitsLeft, o.FreeUnits)
		r.Currency = o.Quote.Currency
	}
	return out, nil
}

// roomRates answers one room type with one availability call: plan id to quote
// (OK) or to the reason the plan cannot be sold.
func roomRates(q stayQuery, roomTypeID string) (map[int64]quoteResult, error) {
	s, err := loadSettings()
	if err != nil {
		return nil, err
	}
	offers, err := availability(toAvailQuery(q, s, roomTypeID, 0))
	if err != nil {
		return nil, err
	}
	out := map[int64]quoteResult{}
	for _, o := range offers {
		if o.RatePlanID == 0 {
			return nil, errInvalidSearch
		}
		if !o.Available {
			out[o.RatePlanID] = quoteResult{Reason: o.Reason, Rule: o.Rule, kind: o.Kind}
			continue
		}
		out[o.RatePlanID] = toQuoteResult(*o.Quote, s)
	}
	return out, nil
}

// quoteStay prices one room type and plan. (quote is the inventory's type.)
func quoteStay(q stayQuery, roomTypeID string, planID int64) (quoteResult, error) {
	return quoteStayWith(q, roomTypeID, planID, false)
}

// quoteStayWith is quoteStay; ignoreChangeover is the phone override: the
// weekday and gap rules do not refuse.
func quoteStayWith(q stayQuery, roomTypeID string, planID int64, ignoreChangeover bool) (quoteResult, error) {
	s, err := loadSettings()
	if err != nil {
		return quoteResult{}, err
	}
	aq := toAvailQuery(q, s, roomTypeID, planID)
	aq.IgnoreChangeover = ignoreChangeover
	offers, err := availability(aq)
	if err != nil {
		return quoteResult{}, err
	}
	if len(offers) != 1 {
		return quoteResult{Reason: "not_found"}, nil
	}
	o := offers[0]
	if !o.Available {
		return quoteResult{Reason: o.Reason, Rule: o.Rule, kind: o.Kind}, nil
	}
	return toQuoteResult(*o.Quote, s), nil
}

const ratePlansSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', p.id, 'code', p.code, 'name', p.name, 'payment_mode', p.payment_mode,
  'deposit_percent', p.deposit_percent, 'cancel_days_before', p.cancel_days_before,
  'balance_days_before', p.balance_days_before) ORDER BY p.id), '[]'::jsonb)
FROM (SELECT * FROM stay_rate_plans WHERE active ORDER BY id LIMIT 100) p`

// ratePlans lists the active rate plans with their cancellation rule.
func ratePlans() ([]ratePlan, error) {
	var out []ratePlan
	err := dbJSON(ratePlansSQL, &out)
	return out, err
}

func planByCode(plans []ratePlan, code string) (ratePlan, bool) {
	for _, p := range plans {
		if p.Code == code {
			return p, true
		}
	}
	return ratePlan{}, false
}

// holdRoom holds one unit with the inventory hold, unchanged: it keeps the
// hold for hold_minutes and retries lost races itself.
func holdRoom(q stayQuery, roomTypeID string, planID int64) (holdOut, error) {
	return holdRoomWith(q, roomTypeID, planID, false)
}

// holdRoomWith is holdRoom; override is the phone owner's: the weekday and
// turnover rules are skipped. Guest routes never set it.
func holdRoomWith(q stayQuery, roomTypeID string, planID int64, override bool) (holdOut, error) {
	s, err := loadSettings()
	if err != nil {
		return holdOut{}, err
	}
	res, err := hold(holdRequest{RoomTypeID: roomTypeID, RatePlanID: planID, CheckIn: q.CheckIn,
		CheckOut: q.CheckOut, Adults: q.Adults, ChildAges: childAges(q.Children, s), Override: override})
	if err != nil {
		return holdOut{}, err
	}
	return holdOut{Status: res.Status, HoldID: res.HoldID, UnitID: res.UnitID, ExpiresAt: res.ExpiresAt, Reason: res.Reason}, nil
}

// releaseRoomHoldSQL frees the nights of an unconfirmed hold and deletes it.
// Nights of a confirmed booking carry booking_id and are never touched.
const releaseRoomHoldSQL = `WITH n AS (DELETE FROM stay_nights WHERE hold_id = $1 AND booking_id IS NULL)
DELETE FROM stay_holds WHERE id = $1`

func releaseRoomHold(holdID int64) error {
	return dbExec(releaseRoomHoldSQL, holdID)
}

// extendRoomHoldSQL moves the expiry of a live hold and its nights to at
// least now + $2 minutes. It never shortens and never revives a lapsed hold.
const extendRoomHoldSQL = `WITH h AS (
  UPDATE stay_holds SET expires_at = GREATEST(expires_at, now() + make_interval(mins => $2::int))
  WHERE id = $1 AND expires_at > now() RETURNING id, expires_at),
n AS (
  UPDATE stay_nights SET expires_at = (SELECT expires_at FROM h)
  WHERE hold_id IN (SELECT id FROM h) AND booking_id IS NULL RETURNING 1)
SELECT jsonb_build_object('extended', EXISTS (SELECT 1 FROM h))`

// extendRoomHold reports false when the hold lapsed or is gone.
func extendRoomHold(holdID int64, minutes int) (bool, error) {
	var out struct {
		Extended bool `json:"extended"`
	}
	if err := dbJSON(extendRoomHoldSQL, &out, holdID, minutes); err != nil {
		return false, err
	}
	return out.Extended, nil
}

// minNightlySQL is the lowest nightly price of a room type at occupancy
// min(2, max_adults), over active plans, base prices and seasons that have not
// ended and start within the next 365 days.
const minNightlySQL = `SELECT jsonb_build_object('cents', min(x.cents))
FROM stay_prices x
JOIN stay_rate_plans p ON p.id = x.rate_plan_id AND p.active
JOIN stay_room_types r ON r.id = x.room_type_id AND r.active
LEFT JOIN stay_seasons s ON s.id = x.season_id
WHERE x.room_type_id = $1 AND x.adults = LEAST(2, r.max_adults)
  AND (x.season_id IS NULL OR (s.last_night >= current_date AND s.first_night <= current_date + 365))
  AND (NOT $2::boolean OR p.payment_mode = 'pay_at_hotel')`

// minNightly is the "from" price per night, tax included. No price: ok false.
// hotelOnly counts only pay at hotel plans (no Stripe keys).
func minNightly(roomTypeID string, s settings, hotelOnly bool) (cents int64, ok bool, err error) {
	var out struct {
		Cents *int64 `json:"cents"`
	}
	if err = dbJSON(minNightlySQL, &out, roomTypeID, hotelOnly); err != nil || out.Cents == nil {
		return 0, false, err
	}
	c := *out.Cents
	if !s.PricesIncludeTax {
		c += taxOf(c, s.TaxPercent, false)
	}
	return c, true, nil
}
