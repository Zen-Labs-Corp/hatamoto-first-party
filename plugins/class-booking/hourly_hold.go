package main

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /rooms/hold", serveRoomHold) }

// Hold modes: online (Stripe or the desk later), desk (a booking made by the
// studio, booked at once, no purchase) and link (a hold paid through a link the
// studio sends).
const (
	holdOnline = "online"
	holdDesk   = "desk"
	holdLink   = "link"
)

// hourlyHoldSQL holds one slot of an hourly room in ONE statement. $1 room, $2
// customer, $3 starts_at, $4 ends_at, $5 price in cents, $6 currency, $7 hold
// minutes, $8 the room's hold_seq as Go read it, $9 mode, $10 the currency step
// (moneyStep).
//
// An online hold of a customer with a spendable plan takes room hours from
// the plan's lot that expires first (allowanceCTEs): the spend row, the
// booking's allowance_used and the guarded spend_seq bump are written in this
// statement, in which the balance was read, so parallel holds never spend the
// same hours. The purchase and the booking carry only the card part. Desk and
// link holds spend nothing.
//
// why decides closed (no enabled room or a customer that is gone), already (an
// online hold when the customer has another live room hold: one at a time, as
// the desk day does), taken (a
// live booking with the room buffer after it, an owner block or a scheduled
// class session overlaps) or ok. lk bumps hold_seq guarded by the value read:
// a concurrent hold that committed first changed the row, the guard no longer
// matches, nothing is written and the answer is "retry" on a fresh snapshot.
// The purchase and the held booking exist only when lk returned its row.
var hourlyHoldSQL = `WITH h AS (SELECT h.* FROM cb_room_hours h JOIN cb_rooms r ON r.id = h.room_id WHERE h.room_id = $1::bigint AND h.enabled AND r.active),
 c AS (SELECT id FROM cb_customers WHERE id = $2::bigint AND anonymised_at IS NULL),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM h) OR NOT EXISTS (SELECT 1 FROM c) THEN 'closed'
    WHEN $9::text = 'online' AND EXISTS (SELECT 1 FROM cb_bookings a WHERE a.customer_id = $2::bigint AND a.room_id IS NOT NULL
          AND a.status = 'held' AND a.hold_expires_at > now()) THEN 'already'
    WHEN EXISTS (SELECT 1 FROM cb_bookings b, h WHERE b.room_id = $1::bigint
          AND (b.status IN ('booked', 'attended', 'no_show') OR (b.status = 'held' AND b.hold_expires_at > now()))
          AND $3::timestamptz < b.ends_at + make_interval(mins => h.buffer_minutes)
          AND $4::timestamptz + make_interval(mins => h.buffer_minutes) > b.starts_at)
      OR EXISTS (SELECT 1 FROM cb_room_blocks k WHERE k.room_id = $1::bigint AND $3::timestamptz < k.ends_at AND $4::timestamptz > k.starts_at)
      OR EXISTS (SELECT 1 FROM cb_sessions se WHERE se.room_id = $1::bigint AND se.status = 'scheduled' AND $3::timestamptz < se.ends_at AND $4::timestamptz > se.starts_at)
      THEN 'taken'
    ELSE 'ok' END AS reason),
` + allowanceCTEs("hour", "room", "$2::bigint", "(extract(epoch FROM $4::timestamptz - $3::timestamptz) / 60)", "$5::integer", "$10", "$9") + `,
 lk AS (UPDATE cb_room_hours SET hold_seq = hold_seq + 1 WHERE room_id = $1::bigint AND hold_seq = $8::bigint AND (SELECT reason FROM why) = 'ok' RETURNING room_id),
 ls AS (UPDATE cb_customers y SET spend_seq = y.spend_seq + 1 FROM c2 WHERE y.id = c2.id AND y.spend_seq = c2.spend_seq
         AND (SELECT use FROM sp) > 0 AND NOT (SELECT unlimited FROM sp) AND EXISTS (SELECT 1 FROM lk) RETURNING y.id),
 ok AS (SELECT 1 WHERE EXISTS (SELECT 1 FROM lk) AND ((SELECT use FROM sp) = 0 OR (SELECT unlimited FROM sp) OR EXISTS (SELECT 1 FROM ls))),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status)
        SELECT $2::bigint, NULL, (SELECT card FROM sp), $6::text, 'stripe', 'pending' WHERE EXISTS (SELECT 1 FROM ok) AND $9::text <> 'desk' RETURNING id),
 b AS (INSERT INTO cb_bookings (session_id, room_id, customer_id, starts_at, ends_at, status, source, purchase_id, hold_id, hold_expires_at, price_cents, allowance_used, card_amount)
        SELECT NULL, $1::bigint, $2::bigint, $3::timestamptz, $4::timestamptz,
               CASE $9::text WHEN 'desk' THEN 'booked' ELSE 'held' END,
               CASE WHEN $9::text = 'desk' THEN 'desk' WHEN (SELECT use FROM sp) > 0 AND (SELECT card FROM sp) = 0 THEN 'membership' ELSE 'card' END,
               (SELECT id FROM p), (SELECT id FROM p),
               CASE $9::text WHEN 'desk' THEN NULL ELSE now() + make_interval(mins => $7::int + 5) END,
               (SELECT card FROM sp), (SELECT use FROM sp), (SELECT card FROM sp)
         WHERE EXISTS (SELECT 1 FROM ok) RETURNING id),
 kx AS (INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at)
         SELECT $2::bigint, 'hour', -(SELECT use FROM sp), 'booking', lot.purchase_id, b.id, lot.expires_at FROM b, lot
          WHERE EXISTS (SELECT 1 FROM ls) RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM b) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'purchase_id', (SELECT id FROM p), 'booking_id', (SELECT id FROM b), 'use', (SELECT use FROM sp), 'card', (SELECT card FROM sp))`

// roomHold is what hourlyHoldSQL answers; Reason is ok, closed, already, taken,
// or (from holdRoom) busy. Use is the minutes taken from the plan and Card
// what is left to pay, in minor units.
type roomHold struct {
	Reason     string `json:"reason"`
	PurchaseID int64  `json:"purchase_id"`
	BookingID  int64  `json:"booking_id"`
	Use        int    `json:"use"`
	Card       int    `json:"card"`
}

// roomHoldReason is the form message key of a refused slot check: a start that
// is not offered (closed, length, step, horizon) is "closed"; one that is
// inside the lead time or already busy is "taken".
func roomHoldReason(err error) string {
	switch {
	case errors.Is(err, slots.ErrTaken), errors.Is(err, slots.ErrLead):
		return "taken"
	default:
		return "closed"
	}
}

// holdRoom checks the request against the room's rules, prices it from them
// and holds the slot (staff modes skip the lead time), repeating the statement while it loses a race; after
// bookTries tries the answer is "busy". The price is always computed here from
// the stored rules, never taken from a caller.
func holdRoom(customer, room int64, start time.Time, length time.Duration, mode string, s settings) (roomHold, error) {
	for range bookTries {
		h, err := loadRoomHours(room)
		if err != nil {
			return roomHold{}, err
		}
		if h == nil {
			return roomHold{Reason: "closed"}, nil
		}
		rules := h.rules(s)
		if mode != holdOnline {
			rules.Lead = 0 // staff may book inside the lead time, never in the past
		}
		if err := slots.Check(start, s.Loc, rules, nil, length, now()); err != nil {
			return roomHold{Reason: roomHoldReason(err)}, nil
		}
		price := slots.Price(length, h.HourPrice, h.HalfDayPrice, h.DayPrice)
		var res roomHold
		err = dbJSON(hourlyHoldSQL, &res, room, customer, start.UTC().Format(time.RFC3339), start.Add(length).UTC().Format(time.RFC3339),
			price, s.Currency, s.HoldMinutes, h.HoldSeq, mode, moneyStep(s.Currency))
		if err != nil {
			return roomHold{}, err
		}
		if res.Reason != "retry" {
			return res, nil
		}
	}
	return roomHold{Reason: "busy"}, nil
}

// roomRequest is the slot a form asks for. Nothing in it is a price.
type roomRequest struct {
	Room   int64
	Day    string
	Time   string
	Length int
}

// parseRoomRequest reads room_id, day, time and length of a form; ok is false
// for anything that is not digits, a real date or HH:MM.
func parseRoomRequest(v url.Values) (roomRequest, bool) {
	var q roomRequest
	id, err1 := strconv.ParseInt(v.Get("room_id"), 10, 64)
	n, err2 := strconv.Atoi(v.Get("length"))
	q = roomRequest{Room: id, Day: v.Get("day"), Time: v.Get("time"), Length: n}
	if err1 != nil || err2 != nil || id <= 0 || len(v.Get("room_id")) > 18 || len(v.Get("length")) > 4 || n <= 0 || !dateRe.MatchString(q.Day) {
		return q, false
	}
	if _, err := time.Parse(dayLayout, q.Day); err != nil {
		return q, false
	}
	_, _, ok := slots.ParseHM(q.Time)
	return q, ok
}

// start is the instant of the requested local wall time; ok is false when the
// wall time does not exist (clocks forward).
func (q roomRequest) start(loc *time.Location) (time.Time, bool) {
	d, _ := time.Parse(dayLayout, q.Day)
	h, m, _ := slots.ParseHM(q.Time)
	t := time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc)
	return t, t.Hour() == h && t.Minute() == m && t.Day() == d.Day()
}

// summaryQuery is the query of the room summary on /book for the request.
func (q roomRequest) summaryQuery() url.Values {
	return url.Values{"step": {"room"}, "room": {strconv.FormatInt(q.Room, 10)}, "day": {q.Day}, "time": {q.Time}, "length": {strconv.Itoa(q.Length)}}
}

// summaryPath is the summary as a place a sign-in may return to (the order of
// nextRe).
func (q roomRequest) summaryPath() string {
	return "/book?step=room&room=" + strconv.FormatInt(q.Room, 10) + "&day=" + q.Day + "&time=" + q.Time + "&length=" + strconv.Itoa(q.Length)
}

// seeRoomSummary sends the visitor back to the summary with a message key.
func seeRoomSummary(q roomRequest, e string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	v := q.summaryQuery()
	if e != "" {
		v.Set("e", e)
	}
	return privateNoStore(see303("/book", v, cookies...))
}

// serveRoomHold is POST /rooms/hold: holds one slot of an hourly room for the
// signed-in customer and sends them on to /book?step=details. The price comes
// from the room's stored rules. A visitor without a session (own sign-in mode)
// is a guest: honeypot, time token, an address and the sign-in caps apply, and
// nothing is held for an address nobody proved: they get a sign-in link back
// to the summary.
func serveRoomHold(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	q, ok := parseRoomRequest(v)
	if !ok {
		return privateNoStore(see303("/meeting-rooms", url.Values{"e": {"closed"}}))
	}
	s, refuse := publicSettings("room")
	if refuse != nil {
		return *refuse
	}
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("room session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	var customer int64
	switch {
	case sess != nil:
		if !ctEq(v.Get("csrf"), sess.CSRF) {
			return plain(http.StatusForbidden, "Forbidden")
		}
		customer = sess.CustomerID
	case s.siteSignin():
		return privateNoStore(signinRedirect(s, q.summaryPath()))
	default:
		return roomGuestSignin(v, q, s)
	}
	start, ok := q.start(s.Loc)
	if !ok {
		return seeRoomSummary(q, "closed", cookies...)
	}
	hold, err := holdRoom(customer, q.Room, start, time.Duration(q.Length)*time.Minute, holdOnline, s)
	if err != nil {
		logStep("room hold", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if hold.Reason == "already" {
		return privateNoStore(see303("/account", nil, cookies...))
	}
	if hold.Reason != "ok" {
		return seeRoomSummary(q, hold.Reason, cookies...)
	}
	key, err := signingKey()
	if err != nil {
		logStep("room key", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	return privateNoStore(see303("/book", url.Values{"step": {"details"}, "hold": {signID(key, "rhold", hold.PurchaseID)}}, cookies...))
}

// roomGuestSignin answers a visitor without a session in own mode, as the desk
// day form does: the same answer whoever the address is, a sign-in link that
// returns to the summary, no hold.
func roomGuestSignin(v url.Values, q roomRequest, s settings) sdk.HTTPResponse {
	if v.Get("cb-hp") != "" {
		return seeRoomSummary(q, "")
	}
	key, err := signingKey()
	if err != nil {
		logStep("room key", err)
		return seeRoomSummary(q, "busy")
	}
	if !tokenFresh(key, v.Get("ft"), signinMinAge) {
		return seeRoomSummary(q, "again")
	}
	email, ok := normEmail(v.Get("email"))
	if !ok {
		return seeRoomSummary(q, "email")
	}
	if !guestFormAllowed(email) {
		return seeRoomSummary(q, "busy")
	}
	if !signinPaused() && signinAllowed(email, s.SigninLinksPerHour) {
		sendSigninLink(email, q.summaryPath(), s)
	}
	return privateNoStore(see303("/signin", url.Values{"step": {"sent"}}))
}
