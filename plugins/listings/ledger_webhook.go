package main

import (
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// ledgerOfSessionSQL is our purchase row of a Stripe session: the row id in
// the client reference and the stored session id must both name it. $1 id,
// $2 session id.
const ledgerOfSessionSQL = `SELECT coalesce((SELECT jsonb_build_object('id', id, 'status', status, 'currency', currency, 'amount_minor', amount_minor)
 FROM lst_credits WHERE id = $1::bigint AND reason = 'purchase' AND session_id = $2::text AND session_id <> ''), 'null'::jsonb)`

// ledgerEndedSQL closes an open purchase whose session ended unpaid.
const ledgerEndedSQL = `UPDATE lst_credits SET status = 'expired', updated_at = $3::timestamptz
 WHERE id = $1::bigint AND session_id = $2::text AND reason = 'purchase' AND status = 'open'`

const ledgerEventSQL = `INSERT INTO lst_stripe_events (event_id, type, placement_id, received_at) VALUES ($1::text, $2::text, NULL, $3::timestamptz)
 ON CONFLICT (event_id) DO NOTHING`

// ledgerPurchaseRow is the row ledgerOfSessionSQL answers.
type ledgerPurchaseRow struct {
	ID       int64  `json:"id"`
	Status   string `json:"status"`
	Currency string `json:"currency"`

	AmountMinor int64 `json:"amount_minor"`
}

// ledgerWebhook applies one verified, not yet seen checkout.session event
// whose client reference is ours (lcr-<id>). It is called by
// serveStripeWebhook after the signature, the event type and the replay
// check, so only the shipped four event types arrive here. The grant is
// guarded by the row status; the event is recorded after its effect. The
// amount is compared with the stored price: a total below it is refused
// unless Stripe reports a discount (the plugin allows promotion codes), and a
// higher total (tax) is accepted.
func ledgerWebhook(ev stripeEvent) sdk.HTTPResponse {
	obj := ev.Data.Object
	unavailable := func() sdk.HTTPResponse { return webhookReply(http.StatusServiceUnavailable, "unavailable") }
	id, err := strconv.ParseInt(strings.TrimPrefix(obj.ClientReference, ledgerRefPrefix), 10, 64)
	if err != nil || id < 1 || !stripeIDRe.MatchString(obj.ID) {
		return webhookReply(http.StatusOK, "ignored")
	}
	var row *ledgerPurchaseRow
	if err := dbJSON(ledgerOfSessionSQL, &row, id, obj.ID); err != nil {
		return unavailable()
	}
	if row == nil { // not a purchase of ours: the account may serve other checkouts
		return webhookReply(http.StatusOK, "ignored")
	}
	outcome, err := ledgerEffect(ev.Type, row, obj.ID, obj.PaymentStatus, obj.PaymentIntent, obj.AmountTotal, obj.TotalDetails.AmountDiscount, obj.Currency)
	if err != nil {
		return unavailable()
	}
	if dbExec(ledgerEventSQL, ev.ID, ev.Type, stamp(now())) != nil {
		return unavailable()
	}
	return webhookReply(http.StatusOK, outcome)
}

// ledgerEffect applies one event to the purchase row and names the outcome.
func ledgerEffect(typ string, row *ledgerPurchaseRow, sessionID, payStatus, intent string, amount, discount int64, currency string) (string, error) {
	rid := strconv.FormatInt(row.ID, 10)
	at := now()
	switch {
	case typ == "checkout.session.expired" || typ == "checkout.session.async_payment_failed":
		n, err := dbExecN(ledgerEndedSQL, row.ID, sessionID, stamp(at))
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "ignored", nil
		}
		return "cancelled", nil
	case payStatus != "paid" && payStatus != "no_payment_required":
		return "pending", nil
	case !strings.EqualFold(currency, row.Currency) || (payStatus == "paid" && !stripeIDRe.MatchString(intent)):
		logID("credits payment mismatch", rid)
		return "mismatch", nil
	case amount < row.AmountMinor && discount <= 0: // less than the price with no promotion code
		logID("credits payment mismatch", rid)
		return "mismatch", nil
	}
	if payStatus != "paid" { // a free order has no payment intent
		intent = ""
	}
	got, err := ledgerGrant(row.ID, sessionID, intent, max(amount, 0), at)
	switch {
	case err != nil:
		return "", err
	case got != nil && row.Status == "expired":
		logID("credits paid late", rid)
		return "late", nil
	case got != nil:
		return "granted", nil
	case row.Status == "paid":
		return "duplicate", nil
	}
	logID("credits payment not granted", rid)
	return "ignored", nil
}
