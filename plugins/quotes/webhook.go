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
	// harmless repeat and is recorded as ignored. Only a session of the latest
	// sent version matches: a superseded version matches nothing and goes to
	// the unmatched owner mail, so a newer quote is never accepted at the old
	// price.
	webhookPaidSQL = `WITH p AS (
  UPDATE payments SET status = 'paid', paid_at = $5::timestamptz, payment_intent = NULLIF($4::text, ''), updated_at = $5::timestamptz
  WHERE session_id = $2::text AND status IN ('pending', 'expired') AND amount_minor = $6::bigint AND currency = upper($7::text)
    AND NOT EXISTS (SELECT 1 FROM webhook_events WHERE event_id = $1::text)
    AND EXISTS (SELECT 1 FROM acceptances ac WHERE ac.id = payments.acceptance_id
      AND ac.version = (SELECT max(v.version) FROM quote_versions v WHERE v.quote_id = ac.quote_id AND v.sent_at IS NOT NULL))
  RETURNING acceptance_id),
a AS (
  UPDATE acceptances SET state = 'accepted', paid_at = $5::timestamptz, updated_at = $5::timestamptz
  WHERE id IN (SELECT acceptance_id FROM p) AND state = 'pending' RETURNING quote_id),
m AS (
  UPDATE requests r SET status = 'accepted', updated_at = $5::timestamptz
  FROM quotes q WHERE q.id IN (SELECT quote_id FROM a) AND r.id = q.request_id AND r.status = 'quoted' RETURNING r.id),
e AS (
  INSERT INTO request_events (request_id, from_status, to_status, actor, created_at)
  SELECT id, 'quoted', 'accepted', 'webhook', $5::timestamptz FROM m),
rq AS (
  SELECT q.request_id, q.id AS quote_id, q.date_resource, q.date_on FROM quotes q WHERE q.id IN (SELECT quote_id FROM a) AND $10::boolean),
hb AS (
  UPDATE dates d SET state = 'booked', expires_at = NULL, updated_at = $5::timestamptz FROM rq
  WHERE $8::text <> '' AND d.id = NULLIF($8::text, '')::bigint AND d.state = 'held' AND d.parent_id IS NULL
    AND d.hold_version = $9::int AND d.request_id = rq.request_id
  RETURNING d.id),
ho AS (
  UPDATE dates d SET state = 'booked', expires_at = NULL, updated_at = $5::timestamptz FROM rq
  WHERE $8::text = '' AND rq.date_on IS NOT NULL AND d.resource = rq.date_resource AND d.date = rq.date_on
    AND d.state = 'held' AND d.parent_id IS NULL AND d.request_id = rq.request_id
  RETURNING d.id),
nid AS (SELECT nextval('dates_id_seq') AS id),
want AS (
  SELECT rq.date_resource AS resource FROM rq WHERE $8::text = '' AND rq.date_on IS NOT NULL
  UNION
  SELECT jsonb_array_elements_text(rc.covers) FROM resources_cache rc, rq WHERE $8::text = '' AND rc.slug = rq.date_resource),
fok AS (
  SELECT 1 FROM rq WHERE $8::text = '' AND rq.date_on IS NOT NULL AND rq.date_resource IN (SELECT resource FROM want)
    AND NOT EXISTS (SELECT 1 FROM dates WHERE date = rq.date_on AND resource IN (SELECT resource FROM want))),
fb AS (
  INSERT INTO dates (id, resource, date, state, request_id, quote_id, created_at, updated_at)
  SELECT nid.id, rq.date_resource, rq.date_on, 'booked', rq.request_id, rq.quote_id, $5::timestamptz, $5::timestamptz
  FROM nid, rq, fok WHERE $8::text = '' RETURNING id),
fc AS (
  INSERT INTO dates (resource, date, state, parent_id, created_at, updated_at)
  SELECT w.resource, rq.date_on, 'covered', nid.id, $5::timestamptz, $5::timestamptz
  FROM want w, rq, nid, fok WHERE w.resource <> rq.date_resource RETURNING id),
expect AS (
  SELECT 1 FROM rq WHERE $8::text <> '' OR rq.date_on IS NOT NULL)
INSERT INTO webhook_events (event_id, type, session_id, outcome, received_at)
SELECT $1::text, $3::text, $2::text,
  CASE WHEN EXISTS (SELECT 1 FROM p) THEN
    CASE WHEN EXISTS (SELECT 1 FROM expect) AND NOT EXISTS (SELECT 1 FROM hb) AND NOT EXISTS (SELECT 1 FROM ho) AND NOT EXISTS (SELECT 1 FROM fb) THEN 'lost_date' ELSE 'paid' END
  ELSE 'ignored' END, $5::timestamptz
WHERE EXISTS (SELECT 1 FROM p) OR EXISTS (SELECT 1 FROM payments WHERE session_id = $2::text AND status = 'paid')
ON CONFLICT (event_id) DO NOTHING`

	// markLostDateSQL records on the payment that its date was lost. The event
	// row (outcome lost_date) is the source of truth; this is for reading.
	markLostDateSQL = `UPDATE payments SET lost_date_at = $2::timestamptz WHERE session_id = $1::text AND lost_date_at IS NULL`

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
  'latest', (SELECT max(v.version) FROM quote_versions v WHERE v.quote_id = q.id AND v.sent_at IS NOT NULL),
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
		dateID, holdVersion, on := "", 0, datesOn(s)
		if on {
			dateID, holdVersion = holdMetadata(obj.Metadata)
		}
		n, err = guardedExec(webhookPaidSQL, ev.ID, obj.ID, ev.Type, pi, at, obj.AmountTotal, obj.Currency, dateID, holdVersion, on)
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
	switch outcome {
	case "paid":
		notifyPaid(s, obj.ID)
	case "lost_date":
		if err := dbExec(markLostDateSQL, obj.ID, at); err != nil {
			logf("warn", "quotes: lost date not marked on the payment")
		}
		notifyLostDate(s, obj.ID)
	}
	return webhookReply(http.StatusOK, outcome)
}

var digitsRe = regexp.MustCompile(`^[0-9]{1,18}$`)

// holdMetadata reads the date hold a session was made for: the id as digits
// ("" when absent or not digits) and the hold version. Neither is trusted for
// anything but naming the hold the webhook statement then checks.
func holdMetadata(md map[string]string) (dateID string, version int) {
	if id := md["date_id"]; digitsRe.MatchString(id) {
		dateID = id
	}
	if v, err := strconv.Atoi(md["hold_version"]); err == nil && v > 0 {
		version = v
	}
	return dateID, version
}

// lostInfoSQL names the date a paid session could not book.
const lostInfoSQL = `SELECT COALESCE((SELECT jsonb_build_object('ref', q.prefix || q.number, 'customer_name', c.name, 'customer_email', c.email,
  'amount_minor', p.amount_minor, 'currency', p.currency, 'resource_name', COALESCE(rc.name, q.date_resource, ''),
  'date', COALESCE(q.date_on::text, ''))
  FROM payments p JOIN acceptances a ON a.id = p.acceptance_id JOIN quotes q ON q.id = a.quote_id
  JOIN requests r ON r.id = q.request_id JOIN customers c ON c.id = r.customer_id
  LEFT JOIN resources_cache rc ON rc.slug = q.date_resource
  WHERE p.session_id = $1::text), 'null'::jsonb)`

// notifyLostDate mails the owner that a deposit came in for a date that is no
// longer free, so they can refund it. A failure is logged only.
func notifyLostDate(s settings, sessionID string) {
	var info *struct {
		Ref           string `json:"ref"`
		CustomerName  string `json:"customer_name"`
		CustomerEmail string `json:"customer_email"`
		AmountMinor   int64  `json:"amount_minor"`
		Currency      string `json:"currency"`
		ResourceName  string `json:"resource_name"`
		Date          string `json:"date"`
	}
	if err := dbJSON(lostInfoSQL, &info, sessionID); err != nil || info == nil {
		logf("warn", "quotes: lost date not readable for the owner mail")
		return
	}
	notifyOwner(s, ownerNote{Kind: "lost_date", Ref: info.Ref, Customer: info.CustomerName, Email: info.CustomerEmail,
		Deposit: formatMoney(info.AmountMinor, info.Currency), Resource: info.ResourceName, Day: info.Date})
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
		Ref     string `json:"ref"`
		Version int    `json:"version"`
		Latest  int    `json:"latest"`
	}
	if err := dbJSON(paidInfoSQL, &info, sessionID); err != nil {
		info = nil
	}
	n := ownerNote{Kind: "unmatched", Text: sessionID, Deposit: formatMoney(amount, strings.ToUpper(currency))}
	if info != nil {
		n.Ref, n.Version, n.Latest = info.Ref, info.Version, info.Latest
	}
	notifyOwner(s, n)
}
