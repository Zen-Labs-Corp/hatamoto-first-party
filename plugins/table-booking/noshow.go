package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Outcomes of chargeNoShow.
const (
	feeCharged       = "charged"        // the saved card paid the fee
	feeLinkSent      = "link_sent"      // the bank asked the guest to confirm: a payment link is mailed
	feeDeclined      = "declined"       // the card was refused
	feeAlready       = "already"        // a fee is paid or in progress for this booking
	feeNotAllowed    = "not_allowed"    // not chargeable (no saved card, no agreed fee, not a no-show), or the role may not charge
	feeNotConfigured = "not_configured" // no Stripe keys
	feeUnavailable   = "unavailable"    // Stripe or the database did not answer: try again later
)

const (
	// feeLinkLife is how long the payment link of a fee stays open.
	feeLinkLife = 23 * time.Hour
	// feeStale is how long a fee row may wait for Stripe before a new charge
	// may replace it.
	feeStale = "10 minutes"
	// feeKeyLife is how long the retry of an unsettled fee may rely on Stripe
	// replaying the first call's answer for its idempotency key (Stripe keeps a
	// key 24 h). Past it the charge may have gone through unseen, so a new call
	// could charge twice: the claim refuses and the owner checks Stripe.
	feeKeyLife = "23 hours"
	// feeCallTimeout is the deadline of the off-session charge call.
	feeCallTimeout = 8 * time.Second
)

// noShowResult is what chargeNoShow did. The amount is what the booking
// agreed to, in minor units.
type noShowResult struct {
	Outcome  string `json:"outcome"`
	Amount   int64  `json:"amount_cents"`
	Currency string `json:"currency"`
}

// chargeableSQL is the rule of a no-show fee: a guarantee booking with an
// agreed fee and a saved card that is a no-show, or was cancelled at or after
// its cancel_by. The admin list and the claim share it ("b" is tb_bookings).
const chargeableSQL = `b.pay_kind = 'guarantee' AND b.fee_agreed_at IS NOT NULL AND b.noshow_fee_cents > 0
 AND b.stripe_customer_id IS NOT NULL AND b.stripe_payment_method_id IS NOT NULL
 AND (b.status = 'no_show' OR (b.status = 'cancelled' AND b.cancelled_at >= b.cancel_by))`

// expireStaleFeesSQL closes the fee rows that can no longer finish, so that
// tb_payments_fee_once does not block a new charge: a pending row Stripe never
// answered for (it becomes unsettled, not failed: the charge may have gone
// through, so the next claim reuses its idempotency key), and a row that waited
// for the guest to confirm after its link lapsed (or that never got a link).
// $1 the booking id, or 0 for every booking (the cron).
const expireStaleFeesSQL = `UPDATE tb_payments SET updated_at = now(),
   status = CASE WHEN status = 'pending' THEN 'unsettled' ELSE 'expired' END
 WHERE ($1::bigint = 0 OR booking_id = $1::bigint) AND kind = 'fee' AND (
   (status = 'pending' AND updated_at < now() - interval '` + feeStale + `')
   OR (status = 'requires_action' AND COALESCE(session_expires_at, updated_at + interval '` + feeStale + `') < now()))`

// claimFeeSQL checks the conditions of a charge and, only when they hold,
// inserts the pending fee row. The amount and currency are the booking's own
// snapshot. The unique index tb_payments_fee_once makes a second claim fail
// while a fee is pending or paid; a fee row in any other state than failed,
// expired or unsettled (refund_due, refund_failed, refunded, ...) refuses the
// claim too, so a refunded fee is never charged again. The attempt counts the
// rows with a known outcome, so a retry after an unsettled row repeats its
// idempotency key and Stripe answers with the charge the first call made.
// $1 the booking id.
const claimFeeSQL = `WITH b AS (SELECT b.id, b.token_sealed, b.currency, b.noshow_fee_cents AS cents, b.stripe_customer_id AS cus, b.stripe_payment_method_id AS pm
   FROM tb_bookings b WHERE b.id = $1::bigint AND ` + chargeableSQL + `
     AND NOT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = b.id AND x.kind = 'fee'
       AND x.status NOT IN ('failed', 'expired', 'unsettled'))
     AND NOT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = b.id AND x.kind = 'fee'
       AND x.status = 'unsettled' AND x.created_at < now() - interval '` + feeKeyLife + `')
   FOR UPDATE OF b),
 h AS (SELECT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = $1::bigint AND x.kind = 'fee'
   AND x.status = 'unsettled' AND x.created_at < now() - interval '` + feeKeyLife + `') AS held),
 s AS (SELECT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = $1::bigint AND x.kind = 'fee'
   AND x.status NOT IN ('failed', 'expired', 'unsettled')) AS settled),
 n AS (SELECT count(*) AS n FROM tb_payments p, b WHERE p.booking_id = b.id AND p.kind = 'fee' AND p.status <> 'unsettled'),
 p AS (INSERT INTO tb_payments (booking_id, kind, amount_cents, currency, status)
   SELECT id, 'fee', cents, currency, 'pending' FROM b RETURNING id)
SELECT jsonb_build_object('allowed', EXISTS (SELECT 1 FROM b), 'settled', (SELECT settled FROM s), 'held', (SELECT held FROM h), 'payment_id', (SELECT id FROM p), 'attempt', (SELECT n FROM n),
  'token_sealed', (SELECT token_sealed FROM b), 'cents', (SELECT cents FROM b), 'currency', (SELECT currency FROM b),
  'customer', (SELECT cus FROM b), 'method', (SELECT pm FROM b))`

type feeClaim struct {
	Allowed     bool   `json:"allowed"`
	Settled     bool   `json:"settled"`
	Held        bool   `json:"held"`
	PaymentID   int64  `json:"payment_id"`
	Attempt     int    `json:"attempt"`
	TokenSealed string `json:"token_sealed"`
	Cents       int64  `json:"cents"`
	Currency    string `json:"currency"`
	Customer    string `json:"customer"`
	Method      string `json:"method"`
}

// feeActionSQL records that the bank wants the guest to confirm the charge.
const feeActionSQL = `UPDATE tb_payments SET status = 'requires_action', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status = 'pending'`

// feeIntentSQL keeps the payment intent of a charge that is still under way.
const feeIntentSQL = `UPDATE tb_payments SET stripe_intent_id = $2::text, updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status = 'pending'`

// feeLinkSQL stores the payment link on a fee row that waits for the guest and
// queues the mail that carries it, in one statement. The row takes a session
// once (stripe_session_id IS NULL), so the mail is queued once. $1 the row,
// $2 the session, $3 the link, $4 when it lapses.
const feeLinkSQL = `WITH p AS (UPDATE tb_payments SET stripe_session_id = $2::text, checkout_url = $3::text,
     session_expires_at = $4::timestamptz, updated_at = now()
   WHERE id = $1::bigint AND kind = 'fee' AND status = 'requires_action' AND stripe_session_id IS NULL RETURNING booking_id),
 m AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT '` + mailPayLink + `', p.booking_id FROM p
   JOIN tb_bookings b ON b.id = p.booking_id WHERE COALESCE(b.email, '') <> '' RETURNING 1)
SELECT jsonb_build_object('linked', (SELECT count(*) FROM p), 'mail', (SELECT count(*) FROM m))`

// hostMessageHas reports whether err is a host error whose message names s,
// for example a violated constraint.
func hostMessageHas(err error, s string) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, s)
}

// chargeNoShow charges the fee the guest agreed to when booking, off session,
// to the card saved then. The desk route POST /admin/bookings/{id}/no-show
// {charge:true} calls it after it set the booking to no_show. It charges only
// a chargeable booking (see chargeableSQL), for the owner or an editor, and
// only once: a second call, or a second desk at the same moment, gets
// "already". The amount is the booking's own snapshot, never an input. When
// the bank asks the guest to confirm, the guest gets a pay_link mail with a
// Checkout link.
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
	if _, err := installID(); err != nil { // before the claim, so a failure leaves no pending row
		return noShowResult{Outcome: feeUnavailable}, err
	}
	if err := dbExec(expireStaleFeesSQL, bookingID); err != nil {
		return noShowResult{Outcome: feeUnavailable}, err
	}
	var c feeClaim
	if err := dbJSON(claimFeeSQL, &c, bookingID); err != nil {
		if hostMessageHas(err, "tb_payments_fee_once") {
			return noShowResult{Outcome: feeAlready}, nil
		}
		return noShowResult{Outcome: feeUnavailable}, err
	}
	if !c.Allowed {
		if c.Settled {
			return noShowResult{Outcome: feeAlready}, nil
		}
		if c.Held {
			return noShowResult{Outcome: feeUnavailable}, nil
		}
		return noShowResult{Outcome: feeNotAllowed}, nil
	}
	res := noShowResult{Amount: c.Cents, Currency: c.Currency}
	dl := newDeadline(feeCallTimeout)
	idem, err := idemKey("fee", bookingID, c.Attempt)
	if err != nil {
		res.Outcome = feeUnavailable
		return res, err
	}
	pi, status, dec, err := stripeChargeOffSession(keys, c.Customer, c.Method, c.Cents, c.Currency, bookingID, idem, dl)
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

// sendLink marks the fee row as waiting for the guest, opens a Checkout
// session for the fee on the saved customer, and queues the mail with its link.
func (c feeClaim) sendLink(keys stripeKeys, origin, pi string, bookingID int64, res noShowResult, dl deadline) (noShowResult, error) {
	res.Outcome = feeUnavailable
	if err := dbExec(feeActionSQL, c.PaymentID, pi); err != nil {
		return res, err
	}
	back := origin + pathManage
	if tok, ok := open(c.TokenSealed, "tok:"+strconv.FormatInt(bookingID, 10)); ok && tokenRe.MatchString(tok) {
		back += "?" + url.Values{"t": {tok}}.Encode()
	}
	expires := now().Add(feeLinkLife)
	idem, err := idemKey("feelink", bookingID, c.Attempt)
	if err != nil {
		return res, err
	}
	id, pageURL, err := stripeCreateSession(keys, sessionIn{
		Mode: "payment", Kind: "fee", Booking: bookingID, Amount: c.Cents, Currency: c.Currency,
		Label: "No-show fee, booking " + strconv.FormatInt(bookingID, 10), Customer: c.Customer, Success: back, Cancel: back,
		ExpiresAt: expires, Idem: idem,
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
