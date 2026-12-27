package main

// grantSQL records a paid purchase in one statement. It is state guarded: the
// purchase goes pending (or expired) to paid exactly once, so a replay or a
// retry after a crash changes nothing. Args: $1 purchase id (the metadata of
// the session), $2 Checkout session id (must be the one stored), $3 payment
// intent (” none), $4 Stripe customer (” none), $5 subscription id (” none),
// $6 invoice id (” none), $7 what Stripe charged (amount_total, after any
// promotion code; null when the event does not say). Refunds are computed from
// it, never from the list price.
//
// A membership's row is made from the purchase as read (pre), so the purchase
// is updated once, with its membership. A held booking of the purchase becomes
// booked, even when its hold ran out but the tick has not released it yet.
// Card bookings spend the credits of this purchase ("-1 booking", same lot);
// a booking the plan covers (allowance_used > 0) keeps source membership and
// spends none.
// A day purchase (several held days) queues ONE booked mail, for its first
// booking: the mail lists every date.
// d: a room hold left to the desk whose Checkout was paid after all: that
// booking is the card one now (the Checkout expire call is best effort), so the
// charge always has a booking.
// known says the purchase was paid before this statement (a replay), so a
// caller can tell a replay from a purchase that is not stored yet.
// lapsed_booking names a booking the tick released before the payment
// arrived; it is reported on a replay too, so the caller always retries the
// rebook until it has happened.
const grantSQL = `WITH pre AS (SELECT x.id, x.customer_id, x.product_id FROM cb_purchases x
    WHERE x.id = $1::bigint AND x.stripe_checkout_id = $2::text AND x.status IN ('pending', 'expired')),
 kind AS (SELECT pr.kind FROM cb_products pr WHERE pr.id = (SELECT product_id FROM pre)),
 m AS (INSERT INTO cb_memberships (customer_id, product_id, stripe_subscription_id, status, stripe_mode)
        SELECT pre.customer_id, pre.product_id, $5::text, 'active', (SELECT mode FROM cb_stripe_state) FROM pre, kind WHERE kind.kind = 'membership' AND $5::text <> ''
        ON CONFLICT ON CONSTRAINT cb_memberships_subscription_key DO NOTHING RETURNING id),
 mid AS (SELECT COALESCE((SELECT id FROM m), (SELECT id FROM cb_memberships WHERE stripe_subscription_id = NULLIF($5::text, ''))) AS id),
 p AS (UPDATE cb_purchases x SET status = 'paid', paid_at = now(), checkout_url = NULL,
         stripe_payment_intent_id = NULLIF($3::text, ''), stripe_invoice_id = NULLIF($6::text, ''), charged_cents = $7::integer,
         membership_id = CASE WHEN (SELECT kind FROM kind) = 'membership' THEN (SELECT id FROM mid) END
       WHERE x.id = $1::bigint AND x.stripe_checkout_id = $2::text AND x.status IN ('pending', 'expired')
       RETURNING x.id, x.customer_id, x.credits, x.validity_days, x.paid_at),
 cu AS (UPDATE cb_customers SET
           stripe_customer_id = CASE WHEN stripe_customer_id IS NULL OR stripe_customer_mode IS DISTINCT FROM (SELECT mode FROM cb_stripe_state) THEN NULLIF($4::text, '') ELSE stripe_customer_id END,
           stripe_customer_mode = CASE WHEN stripe_customer_id IS NULL OR stripe_customer_mode IS DISTINCT FROM (SELECT mode FROM cb_stripe_state) THEN (SELECT mode FROM cb_stripe_state) ELSE stripe_customer_mode END
         WHERE id = (SELECT customer_id FROM p) AND anonymised_at IS NULL AND NULLIF($4::text, '') IS NOT NULL RETURNING id),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, expires_at)
        SELECT p.customer_id, p.credits, 'purchase', p.id, p.paid_at + make_interval(days => p.validity_days)
          FROM p WHERE (SELECT kind FROM kind) <> 'membership' AND p.credits IS NOT NULL RETURNING id, expires_at),
 b AS (UPDATE cb_bookings y SET status = 'booked', hold_expires_at = NULL, updated_at = now(),
          source = CASE WHEN y.source = 'membership' AND y.allowance_used > 0 THEN 'membership'
                        WHEN (SELECT kind FROM kind) = 'membership' THEN 'membership' ELSE 'card' END,
          membership_id = CASE WHEN (SELECT kind FROM kind) = 'membership' THEN (SELECT id FROM mid) END
        FROM p WHERE y.purchase_id = p.id AND y.status = 'held' AND y.starts_at > now() RETURNING y.id, y.source, y.session_id),
 d AS (UPDATE cb_bookings y SET purchase_id = p.id, source = 'card', updated_at = now()
        FROM p WHERE y.hold_id = p.id AND y.room_id IS NOT NULL AND y.status = 'booked' AND y.source = 'desk' AND y.purchase_id IS NULL RETURNING y.id),
 kb AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
         SELECT (SELECT customer_id FROM p), -1, 'booking', (SELECT id FROM p), b.id, (SELECT expires_at FROM k)
           FROM b WHERE b.source = 'card' AND EXISTS (SELECT 1 FROM k) RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'purchase_receipt', id FROM p UNION ALL SELECT 'booked', b.id FROM b
          WHERE b.id = (SELECT min(b2.id) FROM b b2) OR NOT EXISTS (SELECT 1 FROM cb_sessions z WHERE z.id = b.session_id AND z.kind = 'day')
        ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('granted', EXISTS (SELECT 1 FROM p), 'booked', EXISTS (SELECT 1 FROM b),
  'known', EXISTS (SELECT 1 FROM cb_purchases x WHERE x.id = $1::bigint AND x.stripe_checkout_id = $2::text AND x.status = 'paid'),
  'lapsed_booking', (SELECT y.id FROM cb_bookings y JOIN cb_purchases ly ON ly.id = y.purchase_id AND ly.stripe_checkout_id = $2::text
                       WHERE y.purchase_id = $1::bigint AND y.status = 'cancelled' AND y.source = 'card'
                       AND y.hold_expires_at IS NOT NULL LIMIT 1),
  'lapsed_room', EXISTS (SELECT 1 FROM cb_bookings y JOIN cb_purchases ly ON ly.id = y.purchase_id AND ly.stripe_checkout_id = $2::text
                       WHERE y.purchase_id = $1::bigint AND y.status = 'cancelled' AND y.source = 'card' AND y.hold_expires_at IS NOT NULL AND y.room_id IS NOT NULL),
  'lapsed_day', EXISTS (SELECT 1 FROM cb_bookings y JOIN cb_sessions z ON z.id = y.session_id JOIN cb_purchases ly ON ly.id = y.purchase_id AND ly.stripe_checkout_id = $2::text
                       WHERE y.purchase_id = $1::bigint AND y.status = 'cancelled' AND y.source = 'card' AND y.hold_expires_at IS NOT NULL AND z.kind = 'day'))`

// releaseSQL gives a Checkout that ended unpaid up: its pending purchase
// ($2, with the session $1 stored on it) expires and its held booking is
// cancelled, keeping the hold time like the tick does, so a payment that
// still arrives (a slow bank debit) can book the place again if it is free.
// A purchase that is paid is not touched. ids are the cancelled bookings that
// spent plan units (allowanceReturnSQL gives those back).
const releaseSQL = `WITH p AS (UPDATE cb_purchases SET status = 'expired', checkout_url = NULL
        WHERE id = $2::bigint AND stripe_checkout_id = $1::text AND status = 'pending' RETURNING id),
 b AS (UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now()
        WHERE purchase_id = (SELECT id FROM p) AND status = 'held' RETURNING id, allowance_used)
SELECT jsonb_build_object('released', EXISTS (SELECT 1 FROM p), 'bookings', (SELECT count(*) FROM b),
  'ids', COALESCE((SELECT jsonb_agg(id) FROM b WHERE allowance_used > 0), '[]'::jsonb))`

// rebookSQL books the place again for a card booking the tick released before
// the payment arrived ($1 booking). It is the same rule as a booking: the
// session must be scheduled, not started and have a place, the customer must
// not be anonymised nor hold the session already, and the place and the
// credit are taken under the claim_seq and spend_seq guards (an answer of
// "retry" means a race was lost). Replays change nothing: only a cancelled
// card booking with a hold time of a paid purchase is rebooked, once.
const rebookSQL = `WITH bk AS (SELECT b.id, b.session_id, b.customer_id, b.purchase_id, p.membership_id, pr.kind
    FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id JOIN cb_products pr ON pr.id = p.product_id
   WHERE b.id = $1::bigint AND b.source = 'card' AND b.status = 'cancelled' AND b.hold_expires_at IS NOT NULL AND p.status = 'paid'),
 s AS (SELECT s.id, s.starts_at, s.capacity, s.claim_seq, s.status, ` + spacesLeftExpr + ` AS spaces_left FROM cb_sessions s WHERE s.id = (SELECT session_id FROM bk)),
 c AS (SELECT id, spend_seq FROM cb_customers WHERE id = (SELECT customer_id FROM bk) AND anonymised_at IS NULL),
 lot AS (SELECT sum(k.delta) AS lot_left, min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at FROM cb_credits k
          WHERE k.purchase_id = (SELECT purchase_id FROM bk) AND k.customer_id = (SELECT customer_id FROM bk) AND k.kind = 'session'),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM bk) OR NOT EXISTS (SELECT 1 FROM s) OR (SELECT status FROM s) <> 'scheduled' OR (SELECT starts_at FROM s) <= now()
      OR NOT EXISTS (SELECT 1 FROM c) THEN 'closed'
    WHEN (SELECT kind FROM bk) <> 'membership' AND COALESCE((SELECT lot_left FROM lot), 0) < 1 THEN 'closed'
    WHEN (SELECT kind FROM bk) = 'membership' AND (SELECT membership_id FROM bk) IS NULL THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings a WHERE a.session_id = (SELECT session_id FROM bk) AND a.customer_id = (SELECT customer_id FROM bk)
                   AND a.status IN ('held', 'booked')) THEN 'already'
    WHEN (SELECT spaces_left FROM s) < 1 THEN 'full'
    ELSE 'ok' END AS reason),
 ls AS (UPDATE cb_sessions x SET claim_seq = x.claim_seq + 1 FROM s WHERE x.id = s.id AND x.claim_seq = s.claim_seq
    AND x.capacity > s.capacity - s.spaces_left AND (SELECT reason FROM why) = 'ok' RETURNING x.id),
 lc AS (UPDATE cb_customers y SET spend_seq = y.spend_seq + 1 FROM c WHERE y.id = c.id AND y.spend_seq = c.spend_seq AND EXISTS (SELECT 1 FROM ls) RETURNING y.id),
 u AS (UPDATE cb_bookings y SET status = 'booked', hold_expires_at = NULL, cancelled_at = NULL, updated_at = now(),
          source = CASE WHEN bk.kind = 'membership' THEN 'membership' ELSE 'card' END,
          membership_id = CASE WHEN bk.kind = 'membership' THEN bk.membership_id END
        FROM bk WHERE y.id = bk.id AND EXISTS (SELECT 1 FROM lc) RETURNING y.id, y.customer_id, y.purchase_id, y.source),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
        SELECT u.customer_id, -1, 'booking', u.purchase_id, u.id, (SELECT expires_at FROM lot) FROM u WHERE u.source = 'card' RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booked', u.id FROM u
        WHERE NOT EXISTS (SELECT 1 FROM cb_sessions z JOIN cb_bookings w ON w.session_id = z.id WHERE w.id = u.id AND z.kind = 'day')
        ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM u) THEN 'booked' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END)`

// grantIn is what a paid Checkout session tells.
type grantIn struct {
	PurchaseID                                       int64
	SessionID, PaymentIntent, Customer, Subscription string
	Invoice                                          string
	Charged                                          *int64 // amount_total of the session, nil when unknown
}

// grantOut is what grantPurchase did. Rebook is the answer of rebookSeat, ""
// when the booking needed none.
type grantOut struct {
	Granted       bool   `json:"granted"`
	Booked        bool   `json:"booked"`
	Known         bool   `json:"known"`
	LapsedBooking int64  `json:"lapsed_booking"`
	LapsedDay     bool   `json:"lapsed_day"`
	LapsedRoom    bool   `json:"lapsed_room"`
	Rebook        string `json:"-"`
}

// grantPurchase grants a paid Checkout once, and books the place again when
// the hold had lapsed. The caller decides that the session is paid
// (payment_status paid, or an async payment that succeeded). A replay is a
// no-op that still finishes a rebook a crash left undone.
func grantPurchase(in grantIn) (grantOut, error) {
	var out grantOut
	if err := dbJSON(grantSQL, &out, in.PurchaseID, in.SessionID, in.PaymentIntent, in.Customer, in.Subscription, in.Invoice, in.Charged); err != nil {
		return out, err
	}
	if out.LapsedBooking > 0 && out.LapsedRoom {
		res, err := rebookRoom(out.LapsedBooking)
		if err != nil {
			return out, err
		}
		out.Rebook = res
		out.Booked = out.Booked || res == "booked"
	} else if out.LapsedBooking > 0 && out.LapsedDay {
		booked, err := rebookDayPurchase(in.PurchaseID, out.Booked)
		if err != nil {
			return out, err
		}
		out.Rebook = "day"
		out.Booked = out.Booked || booked
	} else if out.LapsedBooking > 0 {
		res, err := rebookSeat(out.LapsedBooking)
		if err != nil {
			return out, err
		}
		out.Rebook = res
		out.Booked = out.Booked || res == "booked"
	}
	return out, nil
}

// releaseCheckout expires the pending purchase of a session that ended
// unpaid. It reports whether anything was released.
func releaseCheckout(sessionID string, purchaseID int64) (bool, error) {
	var out struct {
		Released bool    `json:"released"`
		IDs      []int64 `json:"ids"`
	}
	err := dbJSON(releaseSQL, &out, sessionID, purchaseID)
	returnAllowances(out.IDs)
	return out.Released, err
}

// rebookSeat runs rebookSQL until it does not lose a race. The answer is
// booked, full, closed, already or (after bookTries tries) busy.
func rebookSeat(bookingID int64) (string, error) {
	for range bookTries {
		var res struct {
			Reason string `json:"reason"`
		}
		if err := dbJSON(rebookSQL, &res, bookingID); err != nil {
			if lostToActiveBooking(err, activeBookingOfSQL, bookingID) {
				return "already", nil
			}
			return "", err
		}
		if res.Reason != "retry" {
			return res.Reason, nil
		}
	}
	return "busy", nil
}
