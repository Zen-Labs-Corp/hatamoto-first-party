package main

import (
	"errors"
	"net/url"
	"time"
)

// Outcomes of chargeNoShow.
const (
	feeCharged       = "charged"        // the saved card paid the fee
	feeLinkSent      = "link_sent"      // the bank asked the client to confirm: a payment link is mailed
	feeDeclined      = "declined"       // the card was refused
	feeAlready       = "already"        // a fee is paid or in progress for this booking
	feeNotAllowed    = "not_allowed"    // not a no-show with a saved card and an agreed fee, or the role may not charge
	feeNotConfigured = "not_configured" // no Stripe keys
	feeUnavailable   = "unavailable"    // Stripe or the database did not answer: try again later
)

const (
	// feeLinkLife is how long the payment link of a fee stays open.
	feeLinkLife = 23 * time.Hour
	// feeStale is how long a fee row may wait for Stripe before a new charge
	// may replace it.
	feeStale = "10 minutes"
	// feeCallTimeout is the deadline of the off-session charge call.
	feeCallTimeout = 8 * time.Second
	// feeInFlight is how long a pending fee row may still have its charge call
	// running: just above feeCallTimeout. Past it, a success event for the
	// booking's ref settles the row.
	feeInFlight = "30 seconds"
)

// noShowResult is what chargeNoShow did. The amount is what the booking
// agreed to, in minor units.
type noShowResult struct {
	Outcome  string `json:"outcome"`
	Amount   int64  `json:"amount_cents"`
	Currency string `json:"currency"`
}

// expireStaleFeesSQL closes the fee rows that can no longer finish, so that
// sbk_payments_fee_once does not block a new charge: a pending row Stripe never
// answered for (it becomes unsettled, not failed: the charge may have gone
// through, so the next claim reuses its idempotency key), and a row that waited for the client to confirm after its link
// lapsed (or that never got a link). $1 the booking id.
const expireStaleFeesSQL = `UPDATE sbk_payments SET updated_at = now(),
   status = CASE WHEN status = 'pending' THEN 'unsettled' ELSE 'expired' END
 WHERE booking_id = $1::bigint AND kind = 'fee' AND (
   (status = 'pending' AND updated_at < now() - interval '` + feeStale + `')
   OR (status = 'requires_action' AND COALESCE(session_expires_at, updated_at + interval '` + feeStale + `') < now()))`

// claimFeeSQL checks the conditions of a charge and, only when they hold,
// inserts the pending fee row and the audit row, in one statement. The amount
// and currency are the booking's own. The unique index sbk_payments_fee_once
// makes a second claim fail while a fee is pending or paid; a fee row in any
// other state than failed, expired or unsettled (refund_due, refund_failed,
// refunded, ...) refuses the claim too, so a refunded fee is never charged
// again. The attempt counts the rows with a known outcome,
// so a retry after an unsettled row repeats its idempotency key and Stripe
// answers with the charge the first call made. $1 the booking id, $2 the actor's role.
const claimFeeSQL = `WITH b AS (SELECT id, ref, secret, currency, noshow_fee_cents AS cents, stripe_customer_id AS cus, stripe_payment_method_id AS pm
   FROM sbk_bookings WHERE id = $1::bigint AND status = 'no_show' AND payment_mode = 'card' AND fee_agreed_at IS NOT NULL
     AND noshow_fee_cents > 0 AND stripe_customer_id IS NOT NULL AND stripe_payment_method_id IS NOT NULL
     AND NOT EXISTS (SELECT 1 FROM sbk_payments x WHERE x.booking_id = sbk_bookings.id AND x.kind = 'fee'
       AND x.status NOT IN ('failed', 'expired', 'unsettled'))
   FOR UPDATE),
 s AS (SELECT EXISTS (SELECT 1 FROM sbk_payments x WHERE x.booking_id = $1::bigint AND x.kind = 'fee'
   AND x.status NOT IN ('failed', 'expired', 'unsettled')) AS settled),
 n AS (SELECT count(*) AS n FROM sbk_payments p, b WHERE p.booking_id = b.id AND p.kind = 'fee' AND p.status <> 'unsettled'),
 p AS (INSERT INTO sbk_payments (booking_id, kind, method, amount_cents, currency, status)
   SELECT id, 'fee', 'card', cents, currency, 'pending' FROM b RETURNING id),
 a AS (INSERT INTO sbk_audit (actor_role, action, booking_id) SELECT $2::text, 'no_show_fee', b.id FROM b, p RETURNING 1)
SELECT jsonb_build_object('allowed', EXISTS (SELECT 1 FROM b), 'settled', (SELECT settled FROM s), 'payment_id', (SELECT id FROM p), 'attempt', (SELECT n FROM n),
  'ref', (SELECT ref FROM b), 'secret', (SELECT secret FROM b), 'cents', (SELECT cents FROM b), 'currency', (SELECT currency FROM b),
  'customer', (SELECT cus FROM b), 'method', (SELECT pm FROM b), 'audited', (SELECT count(*) FROM a))`

type feeClaim struct {
	Allowed   bool    `json:"allowed"`
	Settled   bool    `json:"settled"`
	PaymentID int64   `json:"payment_id"`
	Attempt   int     `json:"attempt"`
	Ref       string  `json:"ref"`
	Secret    *string `json:"secret"`
	Cents     int64   `json:"cents"`
	Currency  string  `json:"currency"`
	Customer  string  `json:"customer"`
	Method    string  `json:"method"`
}

// feeActionSQL records that the bank wants the client to confirm the charge.
const feeActionSQL = `UPDATE sbk_payments SET status = 'requires_action', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status = 'pending'`

// feeIntentSQL keeps the payment intent of a charge that is still under way.
const feeIntentSQL = `UPDATE sbk_payments SET stripe_intent_id = $2::text, updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status = 'pending'`

// feeLinkSQL stores the payment link on a fee row that waits for the client and
// queues the mail that carries it (once), in one statement. $1 the row, $2 the
// session, $3 the link, $4 when it lapses.
const feeLinkSQL = `WITH p AS (UPDATE sbk_payments SET stripe_session_id = $2::text, checkout_url = $3::text,
     session_expires_at = $4::timestamptz, updated_at = now()
   WHERE id = $1::bigint AND kind = 'fee' AND status = 'requires_action' RETURNING id, booking_id),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailPaymentLink + `', p.booking_id::text || ':' || p.id::text, cl.email
   FROM p JOIN sbk_bookings b ON b.id = p.booking_id JOIN sbk_clients cl ON cl.id = b.client_id WHERE cl.email <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('linked', (SELECT count(*) FROM p), 'mail', (SELECT count(*) FROM m))`

// chargeNoShow charges the fee the client agreed to when booking, off session,
// to the card saved then. The desk route POST /admin/bookings/{id}/no-show
// {charge:true} calls it after it set the booking to no_show (contract section
// 7). It charges only a no_show booking with a saved card, an agreed fee above
// 0 and a card payment mode, for the owner or an editor, and only once: a
// second call, or a second desk at the same moment, gets "already". The amount
// is the booking's own snapshot, never an input. When the bank asks the client
// to confirm, the client gets a payment_link mail with a Checkout link.
func chargeNoShow(bookingID int64, role string) (noShowResult, error) {
	keys := loadStripeKeys()
	if !keys.ready() {
		return noShowResult{Outcome: feeNotConfigured}, nil
	}
	if role != "owner" && role != "editor" {
		return noShowResult{Outcome: feeNotAllowed}, nil
	}
	origin := siteOrigin()
	if origin == "" {
		return noShowResult{Outcome: feeUnavailable}, nil
	}
	if err := dbExec(expireStaleFeesSQL, bookingID); err != nil {
		return noShowResult{Outcome: feeUnavailable}, err
	}
	var c feeClaim
	if err := dbJSON(claimFeeSQL, &c, bookingID, role); err != nil {
		if hostMessageHas(err, "sbk_payments_fee_once") {
			return noShowResult{Outcome: feeAlready}, nil
		}
		return noShowResult{Outcome: feeUnavailable}, err
	}
	if !c.Allowed {
		if c.Settled {
			return noShowResult{Outcome: feeAlready}, nil
		}
		return noShowResult{Outcome: feeNotAllowed}, nil
	}
	res := noShowResult{Amount: c.Cents, Currency: c.Currency}
	dl := newDeadline(feeCallTimeout)
	pi, status, dec, err := stripeChargeOffSession(keys, c.Customer, c.Method, c.Cents, c.Currency, c.Ref,
		idemKey("fee", bookingID, c.Attempt), dl)
	needsAction := status == "requires_action" || dec.Code == "authentication_required"
	switch {
	case err == nil && status == "succeeded":
		res.Outcome = feeCharged
		return res, markFeePaid(c.PaymentID, pi)
	case needsAction:
		if pi == "" {
			pi = dec.IntentID
		}
		return c.sendLink(keys, origin, pi, bookingID, res, dl)
	case errors.Is(err, errProviderRefused):
		res.Outcome = feeDeclined
		return res, markFeeFailed(c.PaymentID)
	case err == nil: // processing or another state: the webhook settles it
		_ = dbExec(feeIntentSQL, c.PaymentID, pi)
	}
	res.Outcome = feeUnavailable // the row stays pending; a later call replaces it once it is stale
	return res, nil
}

// sendLink marks the fee row as waiting for the client, opens a Checkout
// session for the fee on the saved customer, and queues the mail with its link.
func (c feeClaim) sendLink(keys stripeKeys, origin, pi string, bookingID int64, res noShowResult, dl deadline) (noShowResult, error) {
	res.Outcome = feeUnavailable
	if err := dbExec(feeActionSQL, c.PaymentID, pi); err != nil {
		return res, err
	}
	back := origin + pathManage
	if c.Secret != nil {
		if key, err := hmacSecret(); err == nil {
			back += "?" + url.Values{qToken: {signCode(key, kindBooking, *c.Secret)}}.Encode()
		}
	}
	expires := now().Add(feeLinkLife)
	id, pageURL, err := stripeCreateSession(keys, sessionIn{
		Mode: "payment", Kind: "fee", Ref: c.Ref, Amount: c.Cents, Currency: c.Currency,
		Label: "No-show fee, booking " + c.Ref, Customer: c.Customer, Success: back, Cancel: back,
		ExpiresAt: expires, Idem: idemKey("feelink", bookingID, c.Attempt),
	}, dl)
	if err != nil || !checkoutURLOK(pageURL) {
		return res, nil // the row waits without a link and is replaced once stale
	}
	if err := dbExec(feeLinkSQL, c.PaymentID, id, pageURL, expires.UTC().Format(time.RFC3339)); err != nil {
		return res, err
	}
	res.Outcome = feeLinkSent
	return res, nil
}
