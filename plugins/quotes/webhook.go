package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// maxWebhookBody is the most a webhook body may be. Stripe events pass 4 KiB.
const maxWebhookBody = 256 << 10

var (
	stripeEventRe   = regexp.MustCompile(`^evt_[A-Za-z0-9]{1,250}$`)
	paymentIntentRe = regexp.MustCompile(`^pi_[A-Za-z0-9_]{1,250}$`)
)

// stripeEvent is the part of a Stripe event the plugin reads. It is decoded
// only after the signature is verified, and leniently: unknown keys are fine.
type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID            string            `json:"id"`
			PaymentStatus string            `json:"payment_status"`
			AmountTotal   int64             `json:"amount_total"`
			Currency      string            `json:"currency"`
			PaymentIntent string            `json:"payment_intent"`
			Metadata      map[string]string `json:"metadata"`
		} `json:"object"`
	} `json:"data"`
}

const (
	// webhookPaidSQL marks the session paid, accepts the acceptance, moves the
	// request and records the event, all in one statement. The payment changes
	// only when the amount and currency are the ones stored and the event was
	// not seen. The event row is the one row the statement inserts, so
	// rows_affected 0 means a repeated event id, or an event that matched
	// nothing: that one is left unrecorded, so Stripe may send it again once
	// the owner fixed the cause. A session that is already paid is the one
	// harmless repeat and is recorded as ignored.
	webhookPaidSQL = `WITH p AS (
  UPDATE payments SET status = 'paid', paid_at = $5::timestamptz, payment_intent = NULLIF($4::text, ''), updated_at = $5::timestamptz
  WHERE session_id = $2::text AND status IN ('pending', 'expired') AND amount_minor = $6::bigint AND currency = upper($7::text)
    AND NOT EXISTS (SELECT 1 FROM webhook_events WHERE event_id = $1::text)
  RETURNING acceptance_id),
a AS (
  UPDATE acceptances SET state = 'accepted', paid_at = $5::timestamptz, updated_at = $5::timestamptz
  WHERE id IN (SELECT acceptance_id FROM p) AND state = 'pending' RETURNING quote_id),
m AS (
  UPDATE requests r SET status = 'accepted', updated_at = $5::timestamptz
  FROM quotes q WHERE q.id IN (SELECT quote_id FROM a) AND r.id = q.request_id AND r.status = 'quoted' RETURNING r.id),
e AS (
  INSERT INTO request_events (request_id, from_status, to_status, actor, created_at)
  SELECT id, 'quoted', 'accepted', 'webhook', $5::timestamptz FROM m)
INSERT INTO webhook_events (event_id, type, session_id, outcome, received_at)
SELECT $1::text, $3::text, $2::text, CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'paid' ELSE 'ignored' END, $5::timestamptz
WHERE EXISTS (SELECT 1 FROM p) OR EXISTS (SELECT 1 FROM payments WHERE session_id = $2::text AND status = 'paid')
ON CONFLICT (event_id) DO NOTHING`

	// webhookExpiredSQL closes a pending session and records the event.
	webhookExpiredSQL = `WITH p AS (
  UPDATE payments SET status = 'expired', updated_at = $4::timestamptz
  WHERE session_id = $2::text AND status = 'pending'
    AND NOT EXISTS (SELECT 1 FROM webhook_events WHERE event_id = $1::text)
  RETURNING id)
INSERT INTO webhook_events (event_id, type, session_id, outcome, received_at)
SELECT $1::text, $3::text, $2::text, CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'expired' ELSE 'ignored' END, $4::timestamptz
ON CONFLICT (event_id) DO NOTHING`

	// webhookOutcomeSQL reads what a recorded event did.
	// It gives null for an event that was not recorded.
	webhookOutcomeSQL = `SELECT COALESCE((SELECT to_jsonb(outcome) FROM webhook_events WHERE event_id = $1::text), 'null'::jsonb)`

	// paidInfoSQL is what the owner mail about a paid session names.
	paidInfoSQL = `SELECT COALESCE((SELECT jsonb_build_object('ref', q.prefix || q.number, 'version', a.version,
  'customer_name', c.name, 'customer_email', c.email, 'amount_minor', p.amount_minor, 'currency', p.currency)
  FROM payments p JOIN acceptances a ON a.id = p.acceptance_id JOIN quotes q ON q.id = a.quote_id
  JOIN requests r ON r.id = q.request_id JOIN customers c ON c.id = r.customer_id
  WHERE p.session_id = $1::text), 'null'::jsonb)`
)

// webhookReply is the answer of the webhook route: a status word only, never a
// header, a secret or anything Stripe sent.
func webhookReply(code int, status string) sdk.HTTPResponse {
	return jsonReply(code, map[string]string{"status": status})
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

// serveStripeWebhook is POST /stripe/webhook. The signature is checked over the
// raw body before any database call, and without the signing secret nothing is
// accepted or written. Bad input is a 400, trouble on our side a 503 (Stripe
// sends the event again), the rest a 200. The raw body is neither stored nor
// logged.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	s, err := loadSettings()
	if err != nil {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if s.StripeHook == "" {
		return webhookReply(http.StatusBadRequest, "not configured")
	}
	if !verifyStripeSignature(s.StripeHook, headerValue(r.Headers, "stripe-signature"), r.Body, now()) {
		logf("warn", "quotes: webhook signature check failed; check stripe_webhook_secret")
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
	if obj.Metadata["hm_plugin"] != "quotes" { // another plugin's checkout on the same account
		return webhookReply(http.StatusOK, "ignored")
	}
	if !idRe.MatchString(obj.ID) || !strings.HasPrefix(obj.ID, "cs_") {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	at := now()
	var n int64
	switch {
	case ev.Type == "checkout.session.expired" || ev.Type == "checkout.session.async_payment_failed":
		n, err = dbExecN(webhookExpiredSQL, ev.ID, obj.ID, ev.Type, at)
	case obj.PaymentStatus == "paid":
		pi := obj.PaymentIntent
		if !paymentIntentRe.MatchString(pi) {
			pi = ""
		}
		n, err = dbExecN(webhookPaidSQL, ev.ID, obj.ID, ev.Type, pi, at, obj.AmountTotal, obj.Currency)
	default: // completed with a delayed method: the money comes with async_payment_succeeded
		return webhookReply(http.StatusOK, "ignored")
	}
	if err != nil {
		logf("warn", "quotes: webhook event not stored")
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	var recorded *string
	if err := dbJSON(webhookOutcomeSQL, &recorded, ev.ID); err != nil {
		logf("warn", "quotes: webhook outcome unreadable")
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if recorded == nil { // a paid event that matched no deposit
		logf("warn", "quotes: a paid Stripe session matched no deposit (session %s)", obj.ID)
		notifyUnmatched(s, obj.ID, obj.AmountTotal, obj.Currency)
		return webhookReply(http.StatusOK, "unmatched")
	}
	if n == 0 {
		return webhookReply(http.StatusOK, "duplicate")
	}
	outcome := *recorded
	if outcome == "paid" {
		notifyPaid(s, obj.ID)
	}
	return webhookReply(http.StatusOK, outcome)
}

// notifyPaid mails the owner that a session was paid. A failure is logged and
// never undoes the payment.
func notifyPaid(s settings, sessionID string) {
	var info *struct {
		Ref           string `json:"ref"`
		Version       int    `json:"version"`
		CustomerName  string `json:"customer_name"`
		CustomerEmail string `json:"customer_email"`
		AmountMinor   int64  `json:"amount_minor"`
		Currency      string `json:"currency"`
	}
	if err := dbJSON(paidInfoSQL, &info, sessionID); err != nil || info == nil {
		logf("warn", "quotes: paid session not readable for the owner mail")
		return
	}
	notifyOwner(s, ownerNote{Kind: "paid", Ref: info.Ref, Customer: info.CustomerName, Email: info.CustomerEmail,
		Version: info.Version, Deposit: formatMoney(info.AmountMinor, info.Currency)})
}

// notifyUnmatched mails the owner that Stripe took money that the plugin could
// not match to a deposit (an unknown session, or another amount or currency
// than the stored one), so they can refund or reconcile it. The event is not
// recorded, so a redelivery from the Stripe dashboard is processed again.
func notifyUnmatched(s settings, sessionID string, amount int64, currency string) {
	var info *struct {
		Ref string `json:"ref"`
	}
	if err := dbJSON(paidInfoSQL, &info, sessionID); err != nil {
		info = nil
	}
	n := ownerNote{Kind: "unmatched", Text: sessionID, Deposit: formatMoney(amount, strings.ToUpper(currency))}
	if info != nil {
		n.Ref = info.Ref
	}
	notifyOwner(s, n)
}
