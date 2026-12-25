package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// phoneReq is the body of POST /admin/bookings: a quote (quote_only) or a
// booking taken by staff, by phone or at the desk.
type phoneReq struct {
	QuoteOnly   bool   `json:"quote_only"`
	CheckIn     string `json:"check_in"`
	CheckOut    string `json:"check_out"`
	Adults      int    `json:"adults"`
	Children    int    `json:"children"`
	RoomTypeID  string `json:"room_type_id"`
	RatePlanID  int64  `json:"rate_plan_id"`
	UnitID      int64  `json:"unit_id"`
	GuestName   string `json:"guest_name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	ArrivalTime string `json:"arrival_time"`
	Note        string `json:"note"`
	Payment     string `json:"payment"` // paid_desk or pay_at_hotel
	// Override books against the changeover weekdays and the turnover nights.
	Override bool `json:"override"`
}

// overridable are the refusals staff may book against, with a warning. A
// capacity, closed, stay length or overlap refusal never is.
var overridable = map[string]bool{"arrival_day": true, "departure_day": true, "gap": true}

// ruleMessage is the staff sentence of a refusal: the guest sentence of a
// stay rule when there is one, else the short staff reason.
func ruleMessage(quote quoteResult, q stayQuery) string {
	if t := ruleText(quote.Reason, quote.Rule, quote.kind, q, now().UTC().Format(dateLayout)); t != "" {
		return t
	}
	return quoteReason(quote.Reason)
}

// overrideWarning is the warning of a booking made with Override: the rule
// that the same stay breaks without it, "" when it breaks none.
func overrideWarning(q stayQuery, in phoneReq, planID int64) (string, error) {
	plain, err := quoteStay(q, in.RoomTypeID, planID)
	if err != nil || plain.OK || !overridable[plain.Reason] {
		return "", err
	}
	return "Booked against a stay rule. " + ruleMessage(plain, q), nil
}

// overridableReply is a refusal that staff may override: the message and the flag.
func overridableReply(code int, msg string) sdk.HTTPResponse {
	return jsonReply(code, map[string]any{"ok": false, "error": msg, "overridable": true})
}

// quoteReasons say why a stay cannot be sold, for the staff form.
var quoteReasons = map[string]string{
	"invalid": "check the dates and guests", "capacity": "too many guests for this room type",
	"closed": "the hotel is closed on those nights", "closed_arrival": "no arrivals on that day",
	"closed_departure": "no departures on that day", "min_stay": "shorter than the minimum stay", "max_stay": "longer than the longest stay",
	"arrival_day": "no arrivals on that weekday", "departure_day": "no departures on that weekday",
	"gap":      "too close to another stay (turnover)",
	"sold_out": "no free room of this type on those nights", "no_price": "no price for these guests",
	"not_found": "unknown room type or rate plan",
}

func quoteReason(code string) string {
	if m, ok := quoteReasons[code]; ok {
		return m
	}
	return "not available"
}

// freeUnitsSQL ($1 room type, $2 check-in, $3 check-out, $4 ignore the
// turnover window) lists the units a hold could take: the predicate of
// holdUnitSQL (no live night in the stay or its turnover window, not closed).
// It reads only.
const freeUnitsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', su.id, 'label', su.label) ORDER BY su.label, su.id), '[]'::jsonb)
FROM stay_units su,
     LATERAL (SELECT CASE WHEN $4::boolean THEN 0 ELSE COALESCE((SELECT turnover_nights FROM stay_room_types WHERE id = su.room_type_id), 0) END AS n) t,
     LATERAL (SELECT COALESCE((SELECT k.stay_kind = 'entire_place' FROM stay_room_types k WHERE k.id = su.room_type_id), false) AS home) hm
WHERE su.room_type_id = $1 AND su.active
  AND NOT EXISTS (SELECT 1 FROM stay_nights n
                  WHERE (n.unit_id = su.id OR (hm.home AND n.unit_id IN (SELECT x.id FROM stay_units x WHERE x.room_type_id = su.room_type_id)))
                    AND n.night >= $2::date - t.n AND n.night < $3::date + t.n
                    AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
  AND NOT EXISTS (SELECT 1 FROM stay_closed_dates c
                  WHERE c.first_night < $3::date AND c.last_night >= $2::date
                    AND (c.unit_id = su.id OR (c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = su.room_type_id))))`

func freeUnits(rt, in, out string, ignoreTurnover bool) ([]meUnit, error) {
	units := []meUnit{}
	err := dbJSON(freeUnitsSQL, &units, rt, in, out, ignoreTurnover)
	return units, err
}

// validPhone checks the fields both forms share and returns the stay, the plan
// and an error message ("" when fine).
func validPhone(in phoneReq) (q stayQuery, plan ratePlan, msg string) {
	q = stayQuery{CheckIn: in.CheckIn, CheckOut: in.CheckOut, Adults: in.Adults, Children: in.Children}
	if !roomTypeIDRe.MatchString(in.RoomTypeID) || in.RatePlanID < 1 {
		return q, plan, "pick a room type and a rate plan"
	}
	s, err := loadSettings()
	if err != nil {
		return q, plan, "unavailable"
	}
	if err := validQuery(toAvailQuery(q, s, in.RoomTypeID, in.RatePlanID)); err != nil {
		return q, plan, "check the dates and guests"
	}
	plans, err := ratePlans()
	if err != nil {
		return q, plan, "unavailable"
	}
	for _, p := range plans {
		if p.ID == in.RatePlanID {
			return q, p, ""
		}
	}
	return q, plan, "pick an active rate plan"
}

// validGuest checks the guest fields of a booking.
func validGuest(in phoneReq) string {
	name := strings.TrimSpace(in.GuestName)
	switch {
	case name == "" || utf8.RuneCountInString(name) > 200 || !utf8.ValidString(name) || hasControl(name):
		return "the guest name is 1 to 200 characters"
	case in.Email != "" && !validEmail(in.Email):
		return "the email address is not valid"
	case utf8.RuneCountInString(in.Phone) > 40 || hasControl(in.Phone):
		return "the phone number is up to 40 characters"
	case utf8.RuneCountInString(in.ArrivalTime) > 20 || hasControl(in.ArrivalTime):
		return "the arrival time is up to 20 characters"
	case utf8.RuneCountInString(in.Note) > maxNoteChars || !utf8.ValidString(in.Note):
		return "a note is up to 2000 characters"
	case in.Payment != "paid_desk" && in.Payment != "pay_at_hotel":
		return "payment is paid_desk or pay_at_hotel"
	}
	return ""
}

// servePhoneBook is POST /admin/bookings for owner and editor. It goes the way
// of the web flow, with staff inputs and without the web abuse gates: price
// (quoteStay), hold (holdRoom: the lowest free unit, all nights or none),
// booking (source manual), guest, confirm, mail. A chosen unit is applied by a
// move after the confirmation, because the hold always takes the lowest unit.
// Nothing is created when the hold is lost; a booking that fails halfway is
// failed and its hold released.
func servePhoneBook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var in phoneReq
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	q, plan, msg := validPhone(in)
	switch msg {
	case "":
	case "unavailable":
		return unavailable()
	default:
		return failReply(http.StatusBadRequest, msg)
	}
	quote, err := quoteStayWith(q, in.RoomTypeID, plan.ID, in.Override)
	if err != nil {
		return unavailable()
	}
	warning := ""
	if in.Override && quote.OK {
		if warning, err = overrideWarning(q, in, plan.ID); err != nil {
			return unavailable()
		}
	}
	if in.QuoteOnly {
		return phoneQuote(in, q, quote, warning)
	}
	if msg := validGuest(in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if !quote.OK {
		if overridable[quote.Reason] {
			return overridableReply(http.StatusConflict, ruleMessage(quote, q))
		}
		return failReply(http.StatusConflict, quoteReason(quote.Reason))
	}
	pay := payPlan{Mode: "full", PayNow: quote.Total}
	if in.Payment == "pay_at_hotel" {
		pay = planPayment(quote, plan, true)
	}
	h, err := holdRoomWith(q, in.RoomTypeID, plan.ID, in.Override)
	switch {
	case err != nil:
		return unavailable()
	case h.Status == "invalid":
		return failReply(http.StatusBadRequest, "check the dates and guests")
	case h.Status != "held" && overridable[h.Reason]:
		return overridableReply(http.StatusConflict, quoteReason(h.Reason))
	case h.Status != "held":
		return failReply(http.StatusConflict, "taken: "+quoteReason("sold_out"))
	}
	id, code, _, full, err := createBooking(bookingIn{Source: "manual", Q: q, RoomTypeID: in.RoomTypeID, Plan: plan,
		HoldID: h.HoldID, UnitID: h.UnitID, Quote: quote, Pay: pay, Origin: siteOrigin()})
	switch {
	case err != nil:
		_ = releaseRoomHold(h.HoldID)
		return unavailable()
	case full:
		_ = releaseRoomHold(h.HoldID)
		return failReply(http.StatusConflict, "an extra is full")
	}
	abandon := func(code int, msg string) sdk.HTTPResponse {
		_, _ = failBooking(id, "failed")
		return failReply(code, msg)
	}
	saved, err := saveGuest(id, guestIn{Name: strings.TrimSpace(in.GuestName), Email: in.Email, Phone: in.Phone, Arrival: in.ArrivalTime})
	if err != nil || !saved {
		return abandon(http.StatusServiceUnavailable, "unavailable")
	}
	switch out, err := confirmBooking(id, pay.PayNow, quote.Currency); {
	case err != nil:
		return abandon(http.StatusServiceUnavailable, "unavailable")
	case out != outConfirmed:
		return abandon(http.StatusConflict, "the room could not be held, try again")
	}
	// The booking is confirmed: from here nothing fails the request.
	if err := enqueueMail(mailConfirm, id, ""); err != nil {
		logLine("stay-booking confirmation mail not queued")
	}
	if note := strings.TrimSpace(in.Note); note != "" {
		if _, err := insertNote(id, note, r.User.ID); err != nil {
			logLine("stay-booking note not saved")
		}
	}
	reply := map[string]any{"ok": true, "id": id, "code": code, "unit_id": h.UnitID}
	if warning != "" {
		reply["warning"] = warning
	}
	if in.UnitID > 0 && in.UnitID != h.UnitID {
		moved, err := moveBooking(id, in.UnitID)
		if err == nil && moved {
			reply["unit_id"] = in.UnitID
		} else {
			reply["moved"] = false
			reply["message"] = "booked, but that room is not free on those nights: the booking stays on the room it was given"
			var label string
			if dbJSON(`SELECT COALESCE((SELECT to_jsonb(label) FROM stay_units WHERE id = $1), '""'::jsonb)`, &label, h.UnitID) == nil {
				reply["unit"] = label
			}
		}
	}
	return jsonReply(http.StatusOK, reply)
}

// phoneQuote answers quote_only: the price and the free units, nothing written.
// A refusal that staff may override says so; an overridden stay carries the warning.
func phoneQuote(in phoneReq, q stayQuery, quote quoteResult, warning string) sdk.HTTPResponse {
	units := []meUnit{}
	if quote.OK {
		var err error
		if units, err = freeUnits(in.RoomTypeID, q.CheckIn, q.CheckOut, in.Override); err != nil {
			return unavailable()
		}
	}
	if !quote.OK || len(units) == 0 {
		reason := quote.Reason
		if quote.OK {
			reason = "sold_out"
		}
		reply := map[string]any{"ok": true, "available": false, "reason": reason,
			"message": quoteReason(reason), "available_units": []meUnit{}}
		if !quote.OK && overridable[reason] {
			reply["message"], reply["overridable"] = ruleMessage(quote, q), true
		}
		return jsonReply(http.StatusOK, reply)
	}
	reply := map[string]any{"ok": true, "available": true, "available_units": units,
		"total_cents": quote.Total, "currency": quote.Currency, "lines": quote.Lines}
	if warning != "" {
		reply["warning"] = warning
	}
	return jsonReply(http.StatusOK, reply)
}
