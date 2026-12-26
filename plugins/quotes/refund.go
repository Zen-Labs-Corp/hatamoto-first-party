package main

import (
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The owner's refund of a deposit that was paid for a date that was no longer
// free (outcome lost_date). Only such a payment can be refunded here: a
// payment that booked its date is not.

// refundablePaymentSQL reads a paid lost-date payment of $1 with its Stripe
// payment intent. The event row is the source of truth for the lost date;
// payments.lost_date_at is set after it.
const refundablePaymentSQL = `SELECT COALESCE((SELECT jsonb_build_object('payment_intent', COALESCE(p.payment_intent, ''),
    'amount_minor', p.amount_minor, 'refunded', p.refunded_at IS NOT NULL)
  FROM payments p WHERE p.id = $1::bigint AND p.status = 'paid'
    AND (p.lost_date_at IS NOT NULL OR EXISTS (SELECT 1 FROM webhook_events w WHERE w.session_id = p.session_id AND w.outcome = 'lost_date'))),
  'null'::jsonb)`

const markRefundedSQL = `UPDATE payments SET refunded_at = $2::timestamptz, refund_id = $3::text, updated_at = $2::timestamptz
WHERE id = $1::bigint AND refunded_at IS NULL`

// servePaymentRefund is POST /admin/payments/{id}/refund (owner only). A
// second click is harmless: the idempotency key per payment makes Stripe
// return the first refund, and a payment already marked refunded answers ok.
func servePaymentRefund(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	var pay *struct {
		PaymentIntent string `json:"payment_intent"`
		AmountMinor   int64  `json:"amount_minor"`
		Refunded      bool   `json:"refunded"`
	}
	if err := dbJSON(refundablePaymentSQL, &pay, id); err != nil {
		return unavailable()
	}
	if pay == nil {
		return notFound()
	}
	if pay.Refunded {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true})
	}
	if s.StripeKey == "" || pay.PaymentIntent == "" {
		return failReply(http.StatusConflict, "This payment cannot be refunded from here. Refund it in your Stripe dashboard.")
	}
	refundID, err := stripeRefund(s.StripeKey, pay.PaymentIntent, pay.AmountMinor, "quotes-refund-"+strconv.FormatInt(id, 10), newDeadline(checkoutBudget))
	switch err {
	case nil:
	case errProviderDown:
		logf("warn", "quotes: refund not made, Stripe unreachable")
		return failReply(http.StatusBadGateway, "Stripe could not be reached. Try again in a moment.")
	default:
		logf("warn", "quotes: refund refused")
		return failReply(http.StatusConflict, "Stripe did not make the refund. Check the payment in your Stripe dashboard.")
	}
	if _, err := dbExecN(markRefundedSQL, id, now().UTC().Format(time.RFC3339Nano), refundID); err != nil {
		logf("warn", "quotes: refund made but not saved")
		return failReply(http.StatusServiceUnavailable, "The refund was made but not saved here. Press Refund again to record it.")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// pendingSessionsSQL lists the open Checkout sessions made for a hold.
const pendingSessionsSQL = `SELECT COALESCE(jsonb_agg(session_id ORDER BY id), '[]'::jsonb) FROM payments WHERE date_id = $1::bigint AND status = 'pending'`

// pendingSessions reads the open session ids of a hold before it is released
// (releasing sets payments.date_id to null).
func pendingSessions(dateID int64) []string {
	var ids []string
	if err := dbJSON(pendingSessionsSQL, &ids, dateID); err != nil {
		return nil
	}
	return ids
}

// olderSessionsSQL lists the open Checkout sessions of the versions of a quote
// before version $2.
const olderSessionsSQL = `SELECT COALESCE(jsonb_agg(p.session_id ORDER BY p.id DESC), '[]'::jsonb) FROM payments p
  JOIN acceptances a ON a.id = p.acceptance_id WHERE a.quote_id = $1::bigint AND a.version < $2::int AND p.status = 'pending'`

// maxOlderSessions caps how many sessions one send closes (the newest first).
const maxOlderSessions = 10

// expireBudget is the time one send may spend closing older sessions, all
// together, so a slow provider cannot run the send past the hook timeout.
const expireBudget = 3 * time.Second

// olderSessions reads the open session ids of the versions of a quote before
// version; nil when the read fails.
func olderSessions(quoteID int64, version int) []string {
	var ids []string
	if err := dbJSON(olderSessionsSQL, &ids, quoteID, version); err != nil {
		return nil
	}
	if len(ids) > maxOlderSessions {
		ids = ids[:maxOlderSessions]
	}
	return ids
}

// expireSessions closes the given sessions within dl, best effort: a failure is
// logged and never undoes the release.
func expireSessions(s settings, ids []string, dl deadline) {
	for _, id := range ids {
		if s.StripeKey == "" {
			return
		}
		if err := stripeExpireSession(s.StripeKey, id, dl); err != nil {
			logf("warn", "quotes: session of a released hold not closed")
		}
	}
}
