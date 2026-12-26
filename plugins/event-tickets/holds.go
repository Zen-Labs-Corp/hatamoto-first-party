package main

import (
	"encoding/json"
	"errors"
	"time"
)

// A paid cart takes its seats before the buyer pays, and keeps them for the
// hold_minutes setting (holdIn.HoldMinutes). Every statement here is one call and changes taken in the same
// statement that flips the attendee rows, so the counter cannot drift from the
// rows it counts. The free paths (reserve, reserveMore, releaseOrder) are not
// used for paid carts: they take type after type and compensate on failure.

// holdWindow is the late-payment window, not the hold: a payment that arrives
// after its hold lapsed takes the places again (retakeHold) within it, and a
// lapsed order younger than it keeps its Stripe session open (releaseLapsed).
const holdWindow = "15 minutes"

// holdCode is the code of one ticket of a cart, the type it is for. A seated
// ticket also names its seat and the label printed on it; a zone ticket has a
// label only.
type holdCode struct {
	Type  int64  `json:"type"`
	Code  string `json:"code"`
	Seat  int64  `json:"seat,omitempty"`
	Label string `json:"label,omitempty"`
}

// holdIn is everything holdCart writes. The lines and amounts come from
// priceCart over database prices; nothing in it comes from a price the buyer sent.
type holdIn struct {
	EventID  string
	Buyer    orderIn
	Q        quote
	Codes    []holdCode
	Provider string // stripe, paypal or none (a zero total)
	PayCode  string

	// HoldCode is the seat hold code whose live seat holds the cart converts
	// (the seats named in Codes); empty for a cart without picked seats.
	HoldCode string

	// SlotID is the time a slot cart books (holdSlot); 0 for holdCart.
	SlotID int64
	// WindowDays is slot_window_days for holdSlot; 0 means defaultSlotWindow.
	WindowDays int
	// HoldMinutes is how long the hold lasts (hold_minutes); outside 1..30 it is defaultHoldMinutes.
	HoldMinutes int
}

// minutes is the hold length in minutes, bound as a query parameter.
func (h holdIn) minutes() int {
	if h.HoldMinutes < 1 || h.HoldMinutes > 30 {
		return defaultHoldMinutes
	}
	return h.HoldMinutes
}

// holdResult is the answer of holdCart: OrderID is nil when nothing was held.
// Full lists the types that cannot give their seats or are off sale, Changed
// the types whose price is no longer the quoted one or that are not the event's,
// CouponGone a coupon that is no longer valid, HoldGone that a seat of the
// cart is no longer held by its hold code (the hold lapsed or was taken over).
type holdResult struct {
	OrderID    *int64  `json:"order_id"`
	Full       []int64 `json:"full"`
	Changed    []int64 `json:"changed"`
	CouponGone bool    `json:"coupon_gone"`
	HoldGone   bool    `json:"hold_gone"`

	// Only holdSlot sets these: the time is full for the cart, is not open to
	// sales (status, notice or window), or the party is outside the limits.
	SlotFull   bool `json:"slot_full"`
	SlotClosed bool `json:"slot_closed"`
	Party      bool `json:"party"`
}

// heldShareOK limits the seats that unpaid, unexpired holds may take of one
// ticket type to max(1, half of its total capacity) (holdShare). The share is
// of the capacity, not of the seats left: once half of a type is sold, the rest
// can all sit in holds. A cart that meets no other hold is never refused by the
// share (its size is bounded by maxTicketsPerOrder); with other holds there, the
// sum must fit.
// Counted from a snapshot, so requests racing each other may overshoot by a
// few seats; the capacity check on taken stays exact. Seated (grid) types are
// not limited here: their seat holds have their own cap (holdSeat).
const heldShareOK = `(lk.held = 0 OR lk.held + w.qty <= greatest(1, lk.capacity / 2))`

// holdCart takes the seats of every line of a cart, counts the coupon use and
// writes the pending order with its pending attendees, or does nothing, in one
// statement. The ticket types are locked in id order, so two carts never wait
// on each other in a circle, and each is re-checked against the latest
// committed count once its lock is held (rows of an aggregate are all read
// before the update starts). The per-row check in t is the guard; ok only
// keeps the statement all-or-nothing.
//
// Seats: the live seat holds of HoldCode for the seats named in the codes are
// locked (sh), all of them must still be there, no live ticket may have the
// seat, and a seated line needs exactly its quantity of seats. The tickets are
// written with their seat and the hold rows are deleted, in the same statement.
func holdCart(h holdIn) (holdResult, error) {
	var res holdResult
	lines, err := json.Marshal(h.Q.Lines)
	if err != nil {
		return res, err
	}
	codes, err := json.Marshal(h.Codes)
	if err != nil {
		return res, err
	}
	answers, err := json.Marshal(h.Buyer.Answers)
	if err != nil {
		return res, err
	}
	var couponID any // NULL without a coupon
	if h.Q.CouponID != 0 {
		couponID = h.Q.CouponID
	}
	err = dbJSON(`WITH want AS (SELECT w."type" AS type_id, w.qty, w.unit
    FROM jsonb_to_recordset($2::jsonb) AS w("type" bigint, qty int, unit bigint)),
 sc AS (SELECT (x->>'type')::bigint AS type_id, (x->>'seat')::bigint AS seat_id
    FROM jsonb_array_elements($3::jsonb) AS x WHERE coalesce((x->>'seat')::bigint, 0) <> 0),
 lk AS (SELECT t.id, t.taken, t.capacity, (t.on_sale AND `+saleOpenSQL("t")+`) AS on_sale, t.price_cents,
        EXISTS (SELECT 1 FROM map_sections ms WHERE ms.id = t.section_id AND ms.kind = 'grid') AS seated,
        (SELECT count(*)::int FROM attendees a JOIN orders o ON o.id = a.order_id
            WHERE a.type_id = t.id AND a.status = 'pending' AND o.status = 'pending' AND o.expires_at > now()) AS held
    FROM ticket_types t
    WHERE t.event_id = $1 AND t.id IN (SELECT type_id FROM want) ORDER BY t.id FOR UPDATE),
 sh AS (SELECT h.seat_id FROM seat_holds h
    WHERE h.event_id = $1 AND h.code = $16 AND h.expires_at > now() AND h.seat_id IN (SELECT seat_id FROM sc) FOR UPDATE),
 cp AS (SELECT c.id FROM coupons c WHERE $8::bigint IS NOT NULL AND c.id = $8::bigint AND c.active
    AND (c.max_uses IS NULL OR c.used < c.max_uses) AND (c.expires_at IS NULL OR c.expires_at > now()) FOR UPDATE),
 ok AS (SELECT (SELECT count(*) FROM lk JOIN want w ON w.type_id = lk.id
        WHERE lk.on_sale AND lk.taken + w.qty <= lk.capacity AND (lk.seated OR `+heldShareOK+`) AND lk.price_cents = w.unit
        AND (NOT lk.seated OR (SELECT count(*) FROM sc WHERE sc.type_id = lk.id) = w.qty)) = (SELECT count(*) FROM want)
    AND (SELECT count(*) FROM sh) = (SELECT count(*) FROM sc)
    AND NOT EXISTS (SELECT 1 FROM attendees b WHERE b.event_id = $1 AND b.seat_id IN (SELECT seat_id FROM sc)
        AND b.status IN ('pending', 'active'))
    AND ($8::bigint IS NULL OR EXISTS (SELECT 1 FROM cp)) AS go),
 t AS (UPDATE ticket_types tt SET taken = tt.taken + w.qty, touched_at = now()
    FROM want w, ok WHERE ok.go AND tt.id = w.type_id AND tt.event_id = $1
    AND tt.taken + w.qty <= tt.capacity RETURNING tt.id),
 c AS (UPDATE coupons SET used = used + 1 FROM ok
    WHERE ok.go AND coupons.id = $8::bigint AND (SELECT count(*) FROM t) = (SELECT count(*) FROM want) RETURNING coupons.id),
 o AS (INSERT INTO orders (event_id, name, email, answers, status, currency, lines, subtotal_cents, discount_cents,
        fee_cents, fee_absorbed, total_cents, coupon_id, provider, pay_code, expires_at, company, company_address, tax_id)
    SELECT $1, $4, $5, $6::jsonb, 'pending', $7, $2::jsonb, $9, $10, $11, $12, $13, $8::bigint, $14, nullif($15::text, ''),
        now() + make_interval(mins => $17::int), nullif($18::text, ''), nullif($19::text, ''), nullif($20::text, '')
    FROM ok WHERE ok.go AND (SELECT count(*) FROM t) = (SELECT count(*) FROM want) RETURNING id),
 a AS (INSERT INTO attendees (order_id, event_id, type_id, code, status, seat_id, seat_label)
    SELECT o.id, $1, (x->>'type')::bigint, x->>'code', 'pending', nullif((x->>'seat')::bigint, 0), nullif(x->>'label', '')
    FROM o, jsonb_array_elements($3::jsonb) AS x RETURNING id),
 dh AS (DELETE FROM seat_holds WHERE event_id = $1 AND code = $16 AND seat_id IN (SELECT seat_id FROM sh)
    AND EXISTS (SELECT 1 FROM o) RETURNING seat_id)
SELECT jsonb_build_object(
    'order_id', (SELECT id FROM o),
    'full', (SELECT coalesce(jsonb_agg(lk.id ORDER BY lk.id), '[]'::jsonb) FROM lk JOIN want w ON w.type_id = lk.id
        WHERE NOT (lk.on_sale AND lk.taken + w.qty <= lk.capacity AND (lk.seated OR `+heldShareOK+`))),
    'changed', (SELECT coalesce(jsonb_agg(w.type_id ORDER BY w.type_id), '[]'::jsonb) FROM want w LEFT JOIN lk ON lk.id = w.type_id
        WHERE lk.id IS NULL OR lk.price_cents <> w.unit),
    'coupon_gone', ($8::bigint IS NOT NULL AND NOT EXISTS (SELECT 1 FROM cp)),
    'hold_gone', ((SELECT count(*) FROM sc) > 0 AND (SELECT count(*) FROM sh) < (SELECT count(*) FROM sc)))`,
		&res, h.EventID, string(lines), string(codes), h.Buyer.Name, h.Buyer.Email, string(answers), h.Q.Currency,
		couponID, h.Q.Subtotal, h.Q.Discount, h.Q.Fee, h.Q.FeeAbsorbed, h.Q.Total, h.Provider, h.PayCode, h.HoldCode, h.minutes(),
		h.Buyer.Company, h.Buyer.CompanyAddress, h.Buyer.TaxID)
	if res.Full == nil {
		res.Full = []int64{}
	}
	if res.Changed == nil {
		res.Changed = []int64{}
	}
	return res, err
}

// releaseHold ends a pending order that was not paid, as expired or cancelled:
// its attendees become expired, the seats go back per type from the rows that
// just changed, and the coupon use is given back, in one statement. false when
// the order was not pending any more (it was paid or released meanwhile).
func releaseHold(orderID int64, to string) (bool, error) {
	if to != "expired" && to != "cancelled" {
		return false, errors.New("bad status")
	}
	var done bool
	err := dbJSON(`WITH o AS (UPDATE orders SET status = $2 WHERE id = $1 AND status = 'pending' RETURNING id, coupon_id),
 a AS (UPDATE attendees SET status = 'expired' WHERE order_id IN (SELECT id FROM o) AND status = 'pending' RETURNING type_id, slot_id, places),
 t AS (UPDATE ticket_types t SET taken = t.taken - x.n, touched_at = now()
    FROM (SELECT type_id, (count(*) FILTER (WHERE slot_id IS NULL))::int AS n FROM a GROUP BY type_id HAVING count(*) FILTER (WHERE slot_id IS NULL) > 0) x WHERE t.id = x.type_id RETURNING t.id),
 s AS (UPDATE slots sl SET taken = sl.taken - x.n
    FROM (SELECT slot_id, sum(places)::int AS n FROM a WHERE slot_id IS NOT NULL GROUP BY slot_id) x WHERE sl.id = x.slot_id RETURNING sl.id),
 c AS (UPDATE coupons SET used = used - 1 WHERE id IN (SELECT coupon_id FROM o) AND used > 0 RETURNING id)
SELECT to_jsonb(EXISTS (SELECT 1 FROM o))`, &done, orderID, to)
	return done, err
}

// expireHolds releases a batch of pending orders whose hold has lapsed, of one
// event or (empty eventID) of all, in one statement. It answers the Stripe
// sessions of the orders it released, so they can be expired at Stripe too.
func expireHolds(eventID string, limit int) (stripeSessions []string, err error) {
	stripeSessions, _, err = releaseLapsed(eventID, limit)
	return stripeSessions, err
}

// releaseLapsed is expireHolds that also counts the orders it released.
func releaseLapsed(eventID string, limit int) (stripeSessions []string, released int, err error) {
	var res struct {
		Released int      `json:"released"`
		Sessions []string `json:"sessions"`
	}
	err = dbJSON(`WITH o AS (UPDATE orders SET status = 'expired'
    WHERE status = 'pending' AND expires_at < now() AND id IN (SELECT id FROM orders
        WHERE status = 'pending' AND expires_at < now() AND ($1 = '' OR event_id = $1)
        ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED)
    RETURNING id, coupon_id, provider, provider_ref, created_at),
 a AS (UPDATE attendees SET status = 'expired' WHERE order_id IN (SELECT id FROM o) AND status = 'pending' RETURNING type_id, slot_id, places),
 t AS (UPDATE ticket_types t SET taken = t.taken - x.n, touched_at = now()
    FROM (SELECT type_id, (count(*) FILTER (WHERE slot_id IS NULL))::int AS n FROM a GROUP BY type_id HAVING count(*) FILTER (WHERE slot_id IS NULL) > 0) x WHERE t.id = x.type_id RETURNING t.id),
 s AS (UPDATE slots sl SET taken = sl.taken - x.n
    FROM (SELECT slot_id, sum(places)::int AS n FROM a WHERE slot_id IS NOT NULL GROUP BY slot_id) x WHERE sl.id = x.slot_id RETURNING sl.id),
 c AS (UPDATE coupons SET used = greatest(used - x.n, 0)
    FROM (SELECT coupon_id, count(*)::int AS n FROM o WHERE coupon_id IS NOT NULL GROUP BY coupon_id) x
    WHERE coupons.id = x.coupon_id RETURNING coupons.id)
SELECT jsonb_build_object('released', (SELECT count(*) FROM o),
    'sessions', coalesce((SELECT jsonb_agg(provider_ref) FROM o WHERE provider = 'stripe' AND provider_ref IS NOT NULL
        AND created_at < now() - interval '`+holdWindow+`'), '[]'::jsonb))`,
		&res, eventID, limit)
	if res.Sessions == nil {
		res.Sessions = []string{}
	}
	return res.Sessions, res.Released, err
}

// retakeHold takes the seats of an expired or cancelled order back, for a
// payment that arrived after its hold ended: all of them or none, with the same
// lock order as holdCart (the order row is locked first and re-checked, so a
// request that lost a race to another one takes no seats), and the hold runs again for holdWindow.
// An order whose late refund was claimed is never taken back, even when the claim has
// lapsed: the provider may have refunded it. Only a definite refusal clears the claim. The coupon
// use is counted again without a limit check: the buyer already paid the price.
// Seats are part of "all": when another order has a live ticket on one of the
// order's seats, or a live seat hold is on it, nothing is taken back and the
// payment is refunded.
func retakeHold(orderID int64) (bool, error) {
	var done bool
	err := dbJSON(`WITH o AS (SELECT id, coupon_id, event_id FROM orders WHERE id = $1 AND status IN ('expired', 'cancelled') AND paid_at IS NULL
    AND refund_claimed_at IS NULL FOR UPDATE),
 want AS (SELECT a.type_id, count(*)::int AS qty FROM attendees a
    WHERE a.order_id IN (SELECT id FROM o) AND a.status = 'expired' AND a.slot_id IS NULL GROUP BY a.type_id),
 sw AS (SELECT a.slot_id, sum(a.places)::int AS n FROM attendees a
    WHERE a.order_id IN (SELECT id FROM o) AND a.status = 'expired' AND a.slot_id IS NOT NULL GROUP BY a.slot_id),
 sl AS (SELECT s.id, s.taken, s.capacity FROM slots s WHERE s.id IN (SELECT slot_id FROM sw)
    AND s.status = 'open' AND s.starts_at > now() FOR UPDATE),
 sd AS (SELECT a.seat_id FROM attendees a
    WHERE a.order_id IN (SELECT id FROM o) AND a.status = 'expired' AND a.seat_id IS NOT NULL),
 lk AS (SELECT t.id, t.taken, t.capacity FROM ticket_types t WHERE t.id IN (SELECT type_id FROM want) ORDER BY t.id FOR UPDATE),
 ok AS (SELECT (SELECT count(*) FROM o) = 1 AND (SELECT count(*) FROM want) + (SELECT count(*) FROM sw) > 0
    AND NOT EXISTS (SELECT 1 FROM attendees b WHERE b.event_id = (SELECT event_id FROM o) AND b.order_id <> $1
        AND b.seat_id IN (SELECT seat_id FROM sd) AND b.status IN ('pending', 'active'))
    AND NOT EXISTS (SELECT 1 FROM seat_holds h WHERE h.event_id = (SELECT event_id FROM o)
        AND h.seat_id IN (SELECT seat_id FROM sd) AND h.expires_at > now())
    AND (SELECT count(*) FROM lk JOIN want w ON w.type_id = lk.id WHERE lk.taken + w.qty <= lk.capacity) = (SELECT count(*) FROM want)
    AND (SELECT count(*) FROM sl JOIN sw ON sw.slot_id = sl.id WHERE sl.taken + sw.n <= sl.capacity) = (SELECT count(*) FROM sw) AS go),
 t AS (UPDATE ticket_types tt SET taken = tt.taken + w.qty, touched_at = now()
    FROM want w, ok WHERE ok.go AND tt.id = w.type_id AND tt.taken + w.qty <= tt.capacity RETURNING tt.id),
 s AS (UPDATE slots SET taken = slots.taken + sw.n FROM sw, ok
    WHERE ok.go AND slots.id = sw.slot_id AND slots.taken + sw.n <= slots.capacity RETURNING slots.id),
 u AS (UPDATE orders SET status = 'pending', expires_at = now() + interval '`+holdWindow+`'
    FROM ok WHERE ok.go AND orders.id = $1 AND orders.status IN ('expired', 'cancelled')
    AND (SELECT count(*) FROM t) = (SELECT count(*) FROM want)
    AND (SELECT count(*) FROM s) = (SELECT count(*) FROM sw) RETURNING orders.id),
 a AS (UPDATE attendees SET status = 'pending' WHERE order_id IN (SELECT id FROM u) AND status = 'expired' RETURNING id),
 c AS (UPDATE coupons SET used = used + 1 WHERE id IN (SELECT coupon_id FROM o) AND EXISTS (SELECT 1 FROM u) RETURNING id)
SELECT to_jsonb(EXISTS (SELECT 1 FROM u))`, &done, orderID)
	return done, err
}

// onHoldsExpired is called with the Stripe sessions of released holds, so the
// checkout page can be closed at Stripe. Replaced once Stripe is wired.
var onHoldsExpired = func([]string) {}

// expireHoldsStep releases lapsed holds of every event in batches for at most
// budget; the mail cron runs it before it sends mail.
func expireHoldsStep(budget time.Duration) {
	deadline := now().Add(budget)
	for range expireBatches {
		if !now().Before(deadline) {
			return
		}
		sessions, n, err := releaseLapsed("", expireBatch)
		if err != nil {
			return
		}
		if len(sessions) > 0 {
			onHoldsExpired(sessions)
		}
		if n < expireBatch {
			return
		}
	}
}
