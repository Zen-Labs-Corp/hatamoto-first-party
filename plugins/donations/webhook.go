package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// maxWebhookBody is the most a webhook body may be. Stripe events pass 4 KiB.
const maxWebhookBody = 256 << 10

var stripeEventRe = regexp.MustCompile(`^evt_[A-Za-z0-9_]{1,250}$`)

// stripeEvent is the part of a Stripe event the plugin reads. It is decoded
// only after the signature is verified, and leniently.
type stripeEvent struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Created int64  `json:"created"`
	Data    struct {
		Object struct {
			ID              string            `json:"id"`
			ClientReference string            `json:"client_reference_id"`
			Metadata        map[string]string `json:"metadata"`
			PaymentStatus   string            `json:"payment_status"`
			AmountTotal     int64             `json:"amount_total"`
			Currency        string            `json:"currency"`
			PaymentIntent   string            `json:"payment_intent"`
			AmountRefunded  int64             `json:"amount_refunded"`
			Refunded        bool              `json:"refunded"`
			Mode            string            `json:"mode"`
		} `json:"object"`
	} `json:"data"`
}

// outcomeRetry is applyEvent's answer for an event that cannot be applied yet.
const outcomeRetry = "retry"

// refundRetryWindow is how long a refund that matches no gift is answered 503.
// A refund can outrun its paid event by seconds; after the window the charge is
// taken to belong to something else and the event is finished as a no-op, so
// unrelated refunds on the Stripe account do not fail for days.
const refundRetryWindow = 10 * time.Minute

const (
	claimEventSQL  = `INSERT INTO stripe_events (event_id, type) VALUES ($1, $2) ON CONFLICT (event_id) DO NOTHING`
	eventStateSQL  = `SELECT jsonb_build_object('outcome', outcome) FROM stripe_events WHERE event_id = $1`
	finishEventSQL = `UPDATE stripe_events SET outcome = $2, gift_id = $3 WHERE event_id = $1 AND (outcome = 'pending' OR (outcome IN ('noop', 'duplicate') AND $2::text NOT IN ('noop', 'duplicate')))`
	markPaidSQL    = `WITH g AS (UPDATE gifts SET status = 'paid', paid_at = now(), payment_intent = NULLIF($3::text, '')
WHERE id = $1::bigint AND stripe_session_id = $2::text AND status IN ('pending', 'expired') AND amount_minor = $4::bigint AND currency = upper($5::text)
RETURNING id, donor_id, marketing_consent, first_name, last_name, tribute_name, designation_label, currency, amount_minor, paid_at),
c AS (UPDATE donors SET last_gift_at = now(), marketing_consent = donors.marketing_consent OR g.marketing_consent,
 consent_at = CASE WHEN g.marketing_consent THEN COALESCE(donors.consent_at, now()) ELSE donors.consent_at END
 FROM g WHERE donors.id = g.donor_id)
SELECT jsonb_build_object('id', g.id, 'first_name', g.first_name, 'last_name', g.last_name,
 'email', COALESCE((SELECT email FROM donors WHERE donors.id = g.donor_id), ''),
 'tribute', g.tribute_name, 'label', g.designation_label, 'currency', g.currency,
 'amount_minor', g.amount_minor, 'paid_at', g.paid_at) FROM g`
	pendingGiftSQL = `SELECT jsonb_build_object('n', count(*)) FROM gifts WHERE id = $1::bigint AND stripe_session_id = $2::text AND status = 'pending'`
	markFailedSQL  = `UPDATE gifts SET status = 'failed' WHERE id = $1::bigint AND stripe_session_id = $2::text AND status = 'pending'`
	markRefundSQL  = `UPDATE gifts SET refunded_minor = GREATEST(refunded_minor, $2::bigint), status = CASE WHEN $3::boolean THEN 'refunded' ELSE status END
WHERE payment_intent = $1::text AND status IN ('paid', 'refunded')`
	receiptSentSQL   = `UPDATE gifts SET receipt_sent_at = now(), receipt_tries = receipt_tries + 1 WHERE id = $1::bigint`
	receiptFailedSQL = `UPDATE gifts SET receipt_tries = receipt_tries + 1 WHERE id = $1::bigint`
)

// webhookReply is the answer of the webhook route: a status word only.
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
// raw body first. The event is then claimed in the books before any effect, so
// a replay changes nothing; the effects are guarded in SQL, so a delivery that
// repeats a claim left pending runs them again safely. Trouble on our side is
// a 503 (Stripe sends the event again). A mail error is not one: cron retries.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	s, ok := loadSettings()
	if !ok {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if !s.stripeReady() {
		return webhookReply(http.StatusBadRequest, "not configured")
	}
	if !verifyStripeSignature(s.StripeHook, headerValue(r.Headers, "stripe-signature"), r.Body, now()) {
		return webhookReply(http.StatusBadRequest, "bad signature")
	}
	var ev stripeEvent
	if json.Unmarshal([]byte(r.Body), &ev) != nil || !stripeEventRe.MatchString(ev.ID) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	var rec *subPatch
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded",
		"checkout.session.async_payment_failed", "charge.refunded":
		// A subscription's delayed-payment events say nothing the invoice events do not: never the one-off path.
		if ev.Type != "charge.refunded" && ev.Data.Object.Mode == "subscription" {
			rec = &subPatch{}
		}
	case "invoice.paid", "invoice.payment_failed", "customer.subscription.updated", "customer.subscription.deleted":
		rec = &subPatch{}
	default:
		return webhookReply(http.StatusOK, "ignored")
	}
	if rec != nil { // recurring: read the object before the claim, a malformed one is a 400
		var raw struct {
			Data struct {
				Object json.RawMessage `json:"object"`
			} `json:"data"`
		}
		if json.Unmarshal([]byte(r.Body), &raw) != nil {
			return webhookReply(http.StatusBadRequest, "bad request")
		}
		p, handled, err := mapRecurring(ev.Type, ev.Created, raw.Data.Object)
		if err != nil {
			return webhookReply(http.StatusBadRequest, "bad request")
		}
		if handled {
			*rec = p // else the zero patch: recorded by the claim, ignored by applyEvent
		}
	}
	unavailable := func(step string, err error) sdk.HTTPResponse {
		logWarn("webhook " + step + " failed: " + hostCode(err))
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}

	n, err := dbExecN(claimEventSQL, ev.ID, ev.Type)
	if err != nil {
		return unavailable("claim", err)
	}
	if n == 0 {
		var st struct {
			Outcome string `json:"outcome"`
		}
		if err := dbJSON(eventStateSQL, &st, ev.ID); err != nil {
			return unavailable("claim", err)
		}
		if st.Outcome != "pending" {
			return webhookReply(http.StatusOK, "duplicate")
		}
	}

	outcome, giftID, err := applyEvent(s, ev, rec)
	if err != nil {
		return unavailable("effect", err)
	}
	if outcome == outcomeRetry {
		logWarn("webhook refund before gift, retry")
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	var gid any
	if giftID != 0 {
		gid = giftID
	}
	if err := dbExec(finishEventSQL, ev.ID, outcome, gid); err != nil {
		return unavailable("finish", err)
	}
	return webhookReply(http.StatusOK, outcome)
}

// applyEvent runs the guarded effect of one claimed event and returns its
// outcome and the gift it concerned (0 when none). rec is the patch of a
// recurring event, which never takes the one-off path below.
func applyEvent(s settings, ev stripeEvent, rec *subPatch) (string, int64, error) {
	obj := ev.Data.Object
	if rec != nil {
		if rec.SubID == "" {
			return "ignored", 0, nil
		}
		return applyRecurring(s, *rec)
	}
	if ev.Type == "charge.refunded" {
		if !piIDRe.MatchString(obj.PaymentIntent) {
			return "ignored", 0, nil
		}
		n, err := dbExecN(markRefundSQL, obj.PaymentIntent, obj.AmountRefunded, obj.Refunded)
		switch {
		case err != nil:
			return "", 0, err
		case n == 0:
			// No paid gift carries this charge yet: the refund may have outrun
			// the paid event. While the event is young the claim stays pending
			// and Stripe sends it again.
			if age := now().Sub(time.Unix(ev.Created, 0)); ev.Created > 0 && age < refundRetryWindow {
				return outcomeRetry, 0, nil
			}
			return "noop", 0, nil
		case obj.Refunded:
			return "refunded", 0, nil
		}
		return "partly_refunded", 0, nil
	}

	ref := obj.Metadata["gift_id"]
	if ref == "" {
		ref = obj.ClientReference
	}
	id, perr := strconv.ParseInt(ref, 10, 64)
	if perr != nil || id < 1 || obj.ID == "" {
		return "ignored", 0, nil
	}
	switch {
	case ev.Type == "checkout.session.async_payment_failed":
		n, err := dbExecN(markFailedSQL, id, obj.ID)
		if err != nil {
			return "", 0, err
		}
		if n == 0 {
			return "noop", id, nil
		}
		return "failed", id, nil
	case ev.Type == "checkout.session.completed" && obj.PaymentStatus != "paid":
		return "waiting", id, nil
	}

	var row struct {
		ID          int64     `json:"id"`
		FirstName   string    `json:"first_name"`
		LastName    string    `json:"last_name"`
		Email       string    `json:"email"`
		Tribute     string    `json:"tribute"`
		Label       string    `json:"label"`
		Currency    string    `json:"currency"`
		AmountMinor int64     `json:"amount_minor"`
		PaidAt      time.Time `json:"paid_at"`
	}
	pi := obj.PaymentIntent
	if !piIDRe.MatchString(pi) { // a malformed id would fail the column check and be retried for days
		pi = ""
	}
	err := dbJSON(markPaidSQL, &row, id, obj.ID, pi, obj.AmountTotal, obj.Currency)
	if err == errNoRows {
		var p struct {
			N int `json:"n"`
		}
		if err := dbJSON(pendingGiftSQL, &p, id, obj.ID); err != nil {
			return "", 0, err
		}
		if p.N > 0 { // still pending: the amount or currency differs
			logWarn("webhook mismatch")
			return "mismatch", id, nil
		}
		return "noop", id, nil
	}
	if err != nil {
		return "", 0, err
	}
	g := giftView{ID: row.ID, FirstName: row.FirstName, LastName: row.LastName, Email: row.Email,
		Tribute: row.Tribute, Label: row.Label, Currency: row.Currency, AmountMinor: row.AmountMinor, PaidAt: row.PaidAt}
	if err := sendReceipt(s, g); err != nil {
		logMailStep("receipt", err)
		_ = dbExec(receiptFailedSQL, id)
	} else {
		_ = dbExec(receiptSentSQL, id)
	}
	if err := sendNotice(s, g); err != nil {
		logMailStep("notice", err)
	}
	return "paid", id, nil
}

// logMailStep writes one warn line: the step and the host error code only.
func logMailStep(step string, err error) {
	logWarn("mail " + step + " failed: " + hostCode(err))
}
