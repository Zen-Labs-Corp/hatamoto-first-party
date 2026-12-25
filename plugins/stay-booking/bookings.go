package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// The bookings store. Every statement is one host call. Writes to the
// inventory tables (stay_nights, stay_holds) happen only in the guarded
// statements of this file and in inventory_adapter.go.

// bookingIn is a held booking to create. It has no guest: the hold route
// creates the booking before the guest types any details.
type bookingIn struct {
	Source     string // direct or manual
	Q          stayQuery
	RoomTypeID string
	Plan       ratePlan
	HoldID     int64
	UnitID     int64
	Extras     []extra     // the chosen extras, each once
	Quote      quoteResult // with the extras merged in (withExtras)
	Pay        payPlan
	Origin     string // site origin for links in mails
	Offer      string // offer slug, "" for none
}

// guestIn is what the details form gives a held booking.
type guestIn struct {
	Name, Email, Phone, Arrival string
	OptIn                       bool
}

// bookingView is a booking row as pages and mails read it. Dates are
// YYYY-MM-DD, times RFC 3339. HoldLive is true while its hold row exists and
// has not run out: a row the inventory's expiry already deleted counts as
// lapsed.
type bookingView struct {
	ID              int64       `json:"id"`
	Code            string      `json:"code"`
	Secret          string      `json:"secret"`
	PayCode         string      `json:"pay_code"`
	Source          string      `json:"source"`
	Status          string      `json:"status"`
	RoomTypeID      string      `json:"room_type_id"`
	UnitID          int64       `json:"unit_id"`
	RatePlanID      int64       `json:"rate_plan_id"`
	RatePlanName    string      `json:"rate_plan_name"`
	HoldID          int64       `json:"hold_id"`
	CheckIn         string      `json:"check_in"`
	CheckOut        string      `json:"check_out"`
	Adults          int         `json:"adults"`
	Children        int         `json:"children"`
	GuestName       string      `json:"guest_name"`
	GuestEmail      string      `json:"guest_email"`
	GuestPhone      string      `json:"guest_phone"`
	ArrivalTime     string      `json:"arrival_time"`
	MarketingOptIn  bool        `json:"marketing_opt_in"`
	PayMode         string      `json:"pay_mode"`
	Currency        string      `json:"currency"`
	TotalCents      int64       `json:"total_cents"`
	PayNowCents     int64       `json:"pay_now_cents"`
	BalanceCents    int64       `json:"balance_cents"`
	CityTaxCents    int64       `json:"city_tax_cents"`
	PaidCents       int64       `json:"paid_cents"`
	RefundedCents   int64       `json:"refunded_cents"`
	Quote           quoteResult `json:"quote"`
	CancelDeadline  string      `json:"cancel_deadline"` // "" = non-refundable
	Problem         string      `json:"problem"`
	SiteOrigin      string      `json:"site_origin"`
	OfferSlug       string      `json:"offer_slug"`
	ConfirmedAt     string      `json:"confirmed_at"`
	MailedAt        string      `json:"mailed_at"`
	HoldLive        bool        `json:"hold_live"`
	HoldUntil       string      `json:"hold_until"`
	BalanceDue      string      `json:"balance_due"` // YYYY-MM-DD, "" = no balance step
	BalancePaidAt   string      `json:"balance_paid_at"`
	BalanceReminded int         `json:"balance_reminded"`
}

// refund is the part of the booking the cancellation rule reads.
func (b bookingView) refund() refundInput {
	return refundInput{PaidCents: b.PaidCents, RefundedCents: b.RefundedCents,
		CheckIn: b.CheckIn, CancelDeadline: b.CancelDeadline}
}

const maxCodeTries = 5

// insertBookingSQL creates the held booking and its extras in one statement,
// gated on the extras' capacity (extrasCapCTE locks the wanted extras in id
// order). $1 ids as a Postgres array literal, $2 check-in, $3 check-out,
// $4 code, $5 secret, $6 pay code, $7 source, $8 room type, $9 unit,
// $10 plan, $11 plan name, $12 hold, $13 adults, $14 children, $15 pay mode,
// $16 currency, $17 total, $18 pay now, $19 balance, $20 city tax, $21 quote,
// $22 cancel deadline, $23 origin, $24 offer, $25 extras (JSON),
// $26 how many extras are wanted. Nothing is inserted, and full is true, when
// a wanted extra is capped out or is not offered any more.
var insertBookingSQL = `WITH ` + extrasCapCTE(1, 2, 3) + `,
ins AS (INSERT INTO stay_bookings (code, secret, pay_code, source, status, room_type_id, unit_id, rate_plan_id,
    rate_plan_name, hold_id, check_in, check_out, adults, children, pay_mode, currency, total_cents,
    pay_now_cents, balance_cents, city_tax_cents, quote, cancel_deadline, site_origin, offer_slug)
  SELECT $4::text, $5::text, $6::text, $7::text, 'held', $8::text, $9::bigint, $10::bigint,
    $11::text, $12::bigint, $2::date, $3::date, $13::int, $14::int, $15::text, $16::text, $17::bigint,
    $18::bigint, $19::bigint, $20::bigint, $21::jsonb, $22::date, $23::text, $24::text
  WHERE (SELECT ok FROM xok) AND (SELECT count(*) FROM xlk) = $26::int
  RETURNING id),
ex AS (INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents)
  SELECT ins.id, x.extra_id, 1, x.unit_cents, x.total_cents
  FROM ins, jsonb_to_recordset($25::jsonb) AS x(extra_id bigint, unit_cents bigint, total_cents bigint)
  RETURNING 1)
SELECT jsonb_build_object('id', (SELECT id FROM ins), 'full', NOT EXISTS (SELECT 1 FROM ins))`

// withdrawOverCapSQL ($1 booking id) is the recount after the insert. The
// insert counted on its statement's snapshot, so two holds that started at the
// same instant could both have seen the last unit free. Here every held or
// confirmed booking is visible, this one included: if a capped extra of this
// booking is over its cap on any night, the booking is withdrawn (failed, its
// extras deleted). Of two such racers the later committer always sees both;
// both may withdraw, which is safe, and neither is ever over the cap.
const withdrawOverCapSQL = `WITH ` + overCapCTE + `,
w AS (UPDATE stay_bookings SET status = 'failed', problem = 'extras_full', updated_at = now()
  WHERE id = $1 AND status = 'held' AND EXISTS (SELECT 1 FROM over) RETURNING id),
del AS (DELETE FROM stay_booking_extras WHERE booking_id IN (SELECT id FROM w))
SELECT jsonb_build_object('withdrawn', EXISTS (SELECT 1 FROM w))`

// overCapCTE ($1 booking id) is one row when a capped extra of the booking is
// over its cap on any night, counting held and confirmed bookings.
const overCapCTE = `over AS (
  SELECT 1 FROM stay_booking_extras me
  JOIN stay_bookings mb ON mb.id = me.booking_id
  JOIN stay_extras e ON e.id = me.extra_id AND e.cap_per_night IS NOT NULL
  CROSS JOIN generate_series(mb.check_in, mb.check_out - 1, interval '1 day') AS d(night)
  WHERE me.booking_id = $1
    AND COALESCE((SELECT sum(be.qty) FROM stay_booking_extras be
        JOIN stay_bookings b ON b.id = be.booking_id
        WHERE be.extra_id = e.id AND b.status IN ('held', 'confirmed', 'arrived')
          AND b.check_in <= d.night::date AND b.check_out > d.night::date), 0) > e.cap_per_night
  LIMIT 1)`

// extrasOverCap reports whether a held or confirmed booking's extras are over
// their caps, this booking counted.
func extrasOverCap(id int64) (bool, error) {
	var over bool
	err := dbJSON(`WITH `+overCapCTE+` SELECT to_jsonb(EXISTS (SELECT 1 FROM over))`, &over, id)
	return over, err
}

// createBooking inserts a held booking. full is true when an extra is capped
// out, or went over its cap in a race (then the booking is withdrawn): the
// caller releases the hold and tells the guest. A code collision retries with
// a new code, up to five times.
func createBooking(in bookingIn) (id int64, code, secret string, full bool, err error) {
	s, err := loadSettings()
	if err != nil {
		return 0, "", "", false, err
	}
	extrasJSON, err := extraRows(in)
	if err != nil {
		return 0, "", "", false, err
	}
	quoteJSON, err := json.Marshal(in.Quote)
	if err != nil {
		return 0, "", "", false, err
	}
	if secret, err = newCode(); err != nil {
		return 0, "", "", false, err
	}
	payCode, err := newPayCode()
	if err != nil {
		return 0, "", "", false, err
	}
	var deadline any
	if d, ok := cancelDeadline(in.Q.CheckIn, in.Plan); ok {
		deadline = d
	}
	var offer any
	if in.Offer != "" {
		offer = in.Offer
	}
	source := in.Source
	if source == "" {
		source = "direct"
	}
	for range maxCodeTries {
		if code, err = newBookingCode(codePrefix(s.HotelName)); err != nil {
			return 0, "", "", false, err
		}
		var out struct {
			ID   *int64 `json:"id"`
			Full bool   `json:"full"`
		}
		err = dbJSON(insertBookingSQL, &out, idArray(in.Extras), in.Q.CheckIn, in.Q.CheckOut,
			code, secret, payCode, source, in.RoomTypeID, nullID(in.UnitID), nullID(in.Plan.ID),
			capRunes(in.Plan.Name, 80), nullID(in.HoldID), in.Q.Adults, in.Q.Children, in.Pay.Mode,
			in.Quote.Currency, in.Quote.Total, in.Pay.PayNow, in.Pay.Balance,
			in.Quote.CityTaxHotel+in.Quote.CityTaxOnline, string(quoteJSON), deadline,
			capRunes(in.Origin, 200), offer, string(extrasJSON), len(in.Extras))
		if isCodeCollision(err) {
			continue
		}
		if err != nil {
			return 0, "", "", false, err
		}
		if out.ID == nil {
			return 0, "", "", true, nil
		}
		id = *out.ID
		if len(in.Extras) > 0 {
			var w struct {
				Withdrawn bool `json:"withdrawn"`
			}
			if err := dbJSON(withdrawOverCapSQL, &w, id); err != nil {
				return 0, "", "", false, err
			}
			if w.Withdrawn {
				return 0, "", "", true, nil
			}
		}
		return id, code, secret, false, nil
	}
	return 0, "", "", false, errors.New("booking code collision")
}

// extraRows is the JSON the insert reads: one row per chosen extra, priced for
// the stay (priceExtras). qty is 1: a chosen extra counts once against its
// cap; unit_cents is its list price and total_cents the price for the stay.
func extraRows(in bookingIn) ([]byte, error) {
	lines, _ := priceExtras(in.Extras, in.Q)
	rows := make([]map[string]any, len(in.Extras))
	for i, e := range in.Extras {
		rows[i] = map[string]any{"extra_id": e.ID, "unit_cents": e.PriceCents, "total_cents": lines[i].Cents}
	}
	return json.Marshal(rows)
}

// idArray is the Postgres array literal of the extra ids, in id order.
func idArray(extras []extra) string {
	ids := make([]int64, len(extras))
	for i, e := range extras {
		ids[i] = e.ID
	}
	slices.Sort(ids)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// nullID is NULL for 0, the id otherwise.
func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// isCodeCollision reports a unique violation on the booking code.
func isCodeCollision(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument &&
		strings.Contains(he.Message, "stay_bookings_code_key")
}

// saveGuest stores the details form on a held booking. It reports false when
// the booking is not held (confirmed, expired, unknown).
func saveGuest(id int64, g guestIn) (bool, error) {
	n, err := dbExecN(`UPDATE stay_bookings SET guest_name = $2, guest_email = $3, guest_phone = $4,
  arrival_time = $5, marketing_opt_in = $6, terms_accepted_at = now(), updated_at = now()
WHERE id = $1 AND status = 'held'`,
		id, capRunes(g.Name, 200), capRunes(g.Email, 254), capRunes(g.Phone, 40), capRunes(g.Arrival, 20), g.OptIn)
	return n > 0, err
}

// setBookingHold points a booking at a new hold, after the room was taken
// again. It reports false when the booking is neither held nor in attention.
func setBookingHold(id, holdID, unitID int64) (bool, error) {
	n, err := dbExecN(`UPDATE stay_bookings SET hold_id = $2, unit_id = $3, updated_at = now()
WHERE id = $1 AND status IN ('held', 'attention')`, id, holdID, unitID)
	return n > 0, err
}

// enqueueMail queues one message, unless the same kind for the same booking
// is still pending. Later parts (check-in) use it for their own kinds.
func enqueueMail(kind string, ref int64, payload string) error {
	return dbExec(`INSERT INTO stay_mail_queue (kind, ref_id, payload)
SELECT $1::text, $2::bigint, $3::text
WHERE NOT EXISTS (SELECT 1 FROM stay_mail_queue WHERE kind = $1::text AND ref_id = $2::bigint)`,
		kind, ref, payload)
}

// confirmSQL ($1 booking, $2 amount, $3 currency) is the whole confirmation.
// The booking and its hold are locked; when the booking is held, its hold is
// live and amount and currency are what it asks now, the nights of the hold
// get the booking id, the hold row is deleted and the booking is confirmed.
// Booked nights stay live (booking_id is set) and the inventory's expiry and
// takeover skip them. A held booking with another amount goes to attention.
// A deposit booking of a whole home with a balance left gets balance_due
// (check-in minus the plan's balance_days_before, kept for good) and its
// balance_due mail row in the same statement, so a retry never queues twice.
const confirmSQL = `WITH b AS (SELECT id, hold_id, status, pay_now_cents, currency
  FROM stay_bookings WHERE id = $1 FOR UPDATE),
hl AS (SELECT h.id FROM stay_holds h WHERE h.id = (SELECT hold_id FROM b) AND h.expires_at > now() FOR UPDATE),
ok AS (SELECT b.id, b.hold_id FROM b
  WHERE b.status = 'held' AND b.pay_now_cents = $2::bigint AND b.currency = $3::text AND EXISTS (SELECT 1 FROM hl)),
n AS (UPDATE stay_nights SET booking_id = (SELECT id FROM ok)
  WHERE hold_id = (SELECT hold_id FROM ok) AND booking_id IS NULL RETURNING 1),
d AS (DELETE FROM stay_holds WHERE id = (SELECT hold_id FROM ok) RETURNING 1),
u AS (UPDATE stay_bookings SET status = 'confirmed', paid_cents = $2::bigint, confirmed_at = now(), updated_at = now(),
  balance_due = CASE WHEN pay_mode = 'deposit' AND balance_cents > 0
    AND (SELECT stay_kind FROM stay_room_types WHERE id = room_type_id) = 'entire_place'
    THEN check_in - COALESCE((SELECT balance_days_before FROM stay_rate_plans WHERE id = rate_plan_id), 30) END
  WHERE id = (SELECT id FROM ok) RETURNING id, balance_due),
bm AS (INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'balance_due', id, '' FROM u WHERE balance_due IS NOT NULL RETURNING 1),
m AS (UPDATE stay_bookings SET status = 'attention', problem = 'amount_mismatch', updated_at = now()
  WHERE id = $1 AND status = 'held' AND (pay_now_cents <> $2::bigint OR currency <> $3::text) RETURNING id)
SELECT jsonb_build_object('outcome', CASE
  WHEN EXISTS (SELECT 1 FROM u) THEN 'confirmed'
  WHEN EXISTS (SELECT 1 FROM m) THEN 'mismatch'
  WHEN (SELECT status FROM b) = 'confirmed' THEN 'duplicate'
  ELSE 'lapsed' END)`

// Outcomes of confirmBooking.
const (
	outConfirmed = "confirmed" // the booking is confirmed now
	outDuplicate = "duplicate" // it already was: nothing changed
	outMismatch  = "mismatch"  // amount or currency differ: flagged attention
	outLapsed    = "lapsed"    // not held any more, or its hold ran out
)

// confirmBooking confirms a held booking whose hold is live, once. amount is
// what was paid (0 for pay at hotel) and must equal pay_now_cents.
func confirmBooking(id int64, amount int64, cur string) (string, error) {
	var out struct {
		Outcome string `json:"outcome"`
	}
	if err := dbJSON(confirmSQL, &out, id, amount, cur); err != nil {
		return "", err
	}
	return out.Outcome, nil
}

// failBooking ends a held booking as failed or expired and frees its hold.
// It reports false when the booking was not held.
func failBooking(id int64, to string) (bool, error) {
	if to != "failed" && to != "expired" {
		return false, errors.New("bad status")
	}
	var out struct {
		Done   bool   `json:"done"`
		HoldID *int64 `json:"hold_id"`
	}
	err := dbJSON(`WITH u AS (UPDATE stay_bookings SET status = $2::text, updated_at = now()
  WHERE id = $1 AND status = 'held' RETURNING hold_id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u), 'hold_id', (SELECT hold_id FROM u))`, &out, id, to)
	if err != nil || !out.Done {
		return false, err
	}
	if out.HoldID != nil {
		return true, releaseRoomHold(*out.HoldID)
	}
	return true, nil
}

const bookingViewSQL = `SELECT COALESCE((SELECT to_jsonb(b) || jsonb_build_object(
    'hold_live', COALESCE(h.expires_at > now(), false), 'hold_until', h.expires_at)
  FROM stay_bookings b LEFT JOIN stay_holds h ON h.id = b.hold_id WHERE %s), 'null'::jsonb)`

// bookingByToken finds the booking of a signed link of the given kind. Any
// problem (bad format, bad signature, wrong kind, unknown booking, a host
// error) is the same answer: nil, false.
func bookingByToken(tok, kind string) (*bookingView, bool) {
	key, err := hmacSecret()
	if err != nil {
		return nil, false
	}
	secret, ok := verifyToken(key, kind, tok)
	if !ok {
		return nil, false
	}
	var v *bookingView
	if err := dbJSON(strings.Replace(bookingViewSQL, "%s", "b.secret = $1", 1), &v, secret); err != nil || v == nil {
		return nil, false
	}
	return v, true
}

// bookingByID reads a booking for a mail. nil, nil when there is none.
func bookingByID(id int64) (*bookingView, error) {
	var v *bookingView
	err := dbJSON(strings.Replace(bookingViewSQL, "%s", "b.id = $1", 1), &v, id)
	return v, err
}

// bookingByPayRef finds the booking of a Stripe session: the session id and
// the pay code (client_reference_id) must belong to the same booking. nil, nil
// when there is none.
func bookingByPayRef(sessionID, payCode string) (*bookingView, error) {
	var v *bookingView
	err := dbJSON(strings.Replace(bookingViewSQL, "%s",
		"b.pay_code = $2 AND EXISTS (SELECT 1 FROM stay_payments p WHERE p.booking_id = b.id AND p.session_id = $1)", 1),
		&v, sessionID, payCode)
	return v, err
}
