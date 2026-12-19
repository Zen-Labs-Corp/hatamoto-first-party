package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const maxWebhookBody = 256 << 10

// placedCacheKey is the kv key of the cached list of active site placements.
const placedCacheKey = "placed:site"

var stripeEventRe = regexp.MustCompile(`^evt_[A-Za-z0-9]{1,250}$`)

// stripeEvent is the part of a Stripe event the plugin reads. It is decoded
// only after the signature is verified, and leniently: unknown keys are fine.
type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID              string `json:"id"`
			ClientReference string `json:"client_reference_id"`
			PaymentStatus   string `json:"payment_status"`
			AmountTotal     int64  `json:"amount_total"`
			Currency        string `json:"currency"`
			PaymentIntent   string `json:"payment_intent"`
			TotalDetails    struct {
				AmountDiscount int64 `json:"amount_discount"`
			} `json:"total_details"`
		} `json:"object"`
	} `json:"data"`
}

// webhookReply is the answer of the webhook route: a status word only, never a
// header, a secret or anything Stripe sent.
func webhookReply(code int, status string) sdk.HTTPResponse {
	return jsonReply(code, map[string]string{"status": status})
}

// headerValue reads a request header whatever its case.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// webhookBody checks the request shape: JSON content type, no base64 body, not
// empty, at most maxWebhookBody. false is a 400.
func webhookBody(r sdk.HTTPRequest) bool {
	if r.BodyB64 != "" || len(r.Body) == 0 || len(r.Body) > maxWebhookBody {
		return false
	}
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	return err == nil && mt == "application/json"
}

// dropPlacedCache forgets the cached site placements. A failure only leaves
// the cache to expire on its own.
func dropPlacedCache() {
	_ = callHost(sdk.FnKVDelete, map[string]any{"key": placedCacheKey}, nil)
	_ = callHost(sdk.FnKVDelete, map[string]any{"key": placedHomeKey}, nil)
}

// placementOfSession is our placement row of a Stripe session: the session id
// and the client reference must both name it.
const placementOfSessionSQL = `SELECT coalesce((SELECT jsonb_build_object('id', x.id, 'status', x.status,
 'amount_minor', x.amount_minor, 'currency', x.currency, 'kind', p.scope_kind)
 FROM lst_placements x JOIN lst_plans p ON p.id = x.plan_id
 WHERE x.session_id = $1::text AND 'lst-' || x.id::text = $2::text), 'null'::jsonb)`

// activateSQL starts a held placement at payment time. Guarded by the status,
// so a repeat changes nothing.
const activateSQL = `UPDATE lst_placements SET status = 'active', starts_at = $2::timestamptz,
 ends_at = $2::timestamptz + make_interval(days => (SELECT days FROM lst_plans WHERE id = plan_id)),
 payment_intent = $3::text, hold_until = NULL, updated_at = $2::timestamptz
 WHERE id = $1::bigint AND status = 'held'`

// paidLateSQL keeps the payment of a placement that is no longer held (its
// hold ran out), so the owner can see it and refund it.
const paidLateSQL = `UPDATE lst_placements SET payment_intent = $2::text, updated_at = $3::timestamptz
 WHERE id = $1::bigint AND payment_intent = ''`

// paidMismatchSQL keeps the intent of a payment that does not match our row
// and ends the hold, so the admin shows it as paid-not-placed and Refund works.
const paidMismatchSQL = `UPDATE lst_placements SET payment_intent = $2::text, updated_at = $3::timestamptz,
 status = CASE WHEN status = 'held' THEN 'cancelled' ELSE status END
 WHERE id = $1::bigint AND payment_intent = ''`

const sessionEndedSQL = `UPDATE lst_placements SET status = 'cancelled', updated_at = $3::timestamptz
 WHERE id = $1::bigint AND status = 'held' AND session_id = $2::text`

type sessionPlacement struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Kind        string `json:"kind"`
}

// serveStripeWebhook is POST /stripe/webhook. The signature is checked over the
// raw body before anything is decoded or stored, and without both Stripe keys
// nothing is accepted or written. Bad input is a 400, trouble on our side a
// 503 (Stripe sends the event again), the rest a 200. The event is recorded
// after its effect, which is itself guarded by the row status, so a crash in
// between repeats the effect at most as a no-op. Nothing here refunds.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	s, ok := readSettings()
	if !ok {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if !s.Place.stripeReady() {
		return webhookReply(http.StatusBadRequest, "not configured")
	}
	if !verifyStripeSignature(s.Place.WebhookSecret, headerValue(r.Headers, "stripe-signature"), r.Body, now()) {
		return webhookReply(http.StatusBadRequest, "bad signature")
	}
	var ev stripeEvent
	if json.Unmarshal([]byte(r.Body), &ev) != nil || !stripeEventRe.MatchString(ev.ID) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	obj := ev.Data.Object
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded",
		"checkout.session.async_payment_failed", "checkout.session.expired":
	default:
		return webhookReply(http.StatusOK, "ignored")
	}
	unavailable := func() sdk.HTTPResponse { return webhookReply(http.StatusServiceUnavailable, "unavailable") }
	var seen bool
	if err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_stripe_events WHERE event_id = $1::text))`, &seen, ev.ID); err != nil {
		return unavailable()
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	if strings.HasPrefix(obj.ClientReference, ledgerRefPrefix) {
		return ledgerWebhook(ev)
	}
	var row *sessionPlacement
	if err := dbJSON(placementOfSessionSQL, &row, obj.ID, obj.ClientReference); err != nil {
		return unavailable()
	}
	if row == nil { // not a placement of ours: the account may serve other checkouts
		return webhookReply(http.StatusOK, "ignored")
	}

	outcome, err := placementEffect(ev.Type, obj.PaymentStatus, row, obj.ID, obj.PaymentIntent, obj.AmountTotal, obj.Currency)
	if err != nil {
		return unavailable()
	}
	if dbExec(`INSERT INTO lst_stripe_events (event_id, type, placement_id, received_at) VALUES ($1::text, $2::text, $3::bigint, $4::timestamptz)
 ON CONFLICT (event_id) DO NOTHING`, ev.ID, ev.Type, row.ID, stamp(now())) != nil {
		return unavailable()
	}
	return webhookReply(http.StatusOK, outcome)
}

// placementEffect applies one event to our row and names the outcome. The
// amount, currency and plan are always the row's own: a session that does
// not match them is never activated.
func placementEffect(typ, payStatus string, row *sessionPlacement, sessionID, intent string, amount int64, currency string) (string, error) {
	id := strconv.FormatInt(row.ID, 10)
	at := stamp(now())
	switch {
	case typ == "checkout.session.expired" || typ == "checkout.session.async_payment_failed":
		n, err := dbExecN(sessionEndedSQL, row.ID, sessionID, at)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "ignored", nil
		}
		if row.Kind == "site" {
			dropPlacedCache()
		}
		return "cancelled", nil
	case payStatus != "paid":
		return "pending", nil
	case amount != row.AmountMinor || !strings.EqualFold(currency, row.Currency) || !stripeIDRe.MatchString(intent):
		if stripeIDRe.MatchString(intent) {
			if _, err := dbExecN(paidMismatchSQL, row.ID, intent, at); err != nil {
				return "", err
			}
		}
		logID("placement amount mismatch", id)
		return "mismatch", nil
	}
	n, err := dbExecN(activateSQL, row.ID, at, intent)
	if err != nil {
		return "", err
	}
	if n > 0 {
		if row.Kind == "site" {
			dropPlacedCache()
		}
		return "activated", nil
	}
	if _, err := dbExecN(paidLateSQL, row.ID, intent, at); err != nil {
		return "", err
	}
	logID("placement paid late", id)
	return "late", nil
}
