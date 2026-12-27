package main

import (
	"errors"
	"net/url"
	"strconv"
)

// A desk day that cannot be given (taken while the payment was on its way) or
// a card-paid day cancelled in time is refunded to the card for its own share
// of the purchase: the charged amount (amount_cents when unknown) / credits, never more. The state lives on the
// booking (refund_state due, then done) so the cron can retry a due refund and
// nothing is refunded twice: the update is guarded by the state and the Stripe
// call carries an idempotency key of the booking.

var errNoRefundIntent = errors.New("purchase has no payment intent to refund")

// refundDueSQL is what a due refund needs: $1 booking. Null when the booking
// is not due.
const refundDueSQL = `SELECT (SELECT jsonb_build_object('cents', b.refund_cents, 'intent', COALESCE(p.stripe_payment_intent_id, ''))
  FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id
 WHERE b.id = $1::bigint AND b.refund_state = 'due' AND b.refund_cents > 0 AND p.method = 'stripe' AND p.status IN ('paid', 'refunded'))`

// refundDoneSQL marks a due refund done, once. $1 booking.
const refundDoneSQL = `UPDATE cb_bookings SET refund_state = 'done', updated_at = now() WHERE id = $1::bigint AND refund_state = 'due'`

// refundBooking refunds the card share of one booking once: POST /v1/refunds
// with the payment intent of its purchase. A booking that is not due is left
// alone (nil). On any error the state stays due for the next try.
func refundBooking(cfg stripeConfig, bookingID int64, dl deadline) error {
	var due *struct {
		Cents  int64  `json:"cents"`
		Intent string `json:"intent"`
	}
	if err := dbJSON(refundDueSQL, &due, bookingID); err != nil {
		return err
	}
	if due == nil {
		return nil
	}
	if !stripeIDRe.MatchString(due.Intent) {
		return errNoRefundIntent
	}
	id := strconv.FormatInt(bookingID, 10)
	form := url.Values{
		"payment_intent":       {due.Intent},
		"amount":               {strconv.FormatInt(due.Cents, 10)},
		"metadata[cb_booking]": {id},
		"metadata[cb_site]":    {siteMarker()},
	}
	if err := stripeCall(cfg, "POST", "/v1/refunds", form, idemKey("cbrf", siteMarker(), id), dl, nil); err != nil {
		return err
	}
	return dbExec(refundDoneSQL, bookingID)
}
