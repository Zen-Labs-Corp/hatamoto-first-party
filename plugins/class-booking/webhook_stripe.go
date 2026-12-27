package main

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"regexp"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /stripe/webhook", serveStripeWebhook) }

// maxWebhookBody is the most a webhook body may be.
const maxWebhookBody = 256 << 10

var stripeEventRe = regexp.MustCompile(`^evt_[A-Za-z0-9]{1,250}$`)

const (
	eventSeenSQL   = `SELECT to_jsonb(EXISTS (SELECT 1 FROM cb_webhook_events WHERE id = $1::text))`
	recordEventSQL = `INSERT INTO cb_webhook_events (id, type) VALUES ($1::text, $2::text) ON CONFLICT (id) DO NOTHING`
)

// webhookReply is the answer: a status word only, never anything Stripe sent.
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

// serveStripeWebhook is POST /stripe/webhook, a server-to-server post
// authenticated by its signature (Stripe sends no Origin). The signature is
// checked over the raw body before anything is decoded or stored, and without
// the webhook secret nothing is accepted or written. Bad input is a 400,
// trouble on our side (or an event that is ours but not stored yet) a 503, so
// Stripe sends it again, the rest a 200: "not ours" is never a 4xx. The event
// is recorded after its effect, which is itself idempotent.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	cfg, err := loadStripeConfig()
	if err != nil {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if cfg.WebhookSecret == "" {
		return webhookReply(http.StatusBadRequest, "not configured")
	}
	if !verifyStripeSignature(cfg.WebhookSecret, headerValue(r.Headers, "stripe-signature"), r.Body, now()) {
		return webhookReply(http.StatusBadRequest, "bad signature")
	}
	var ev stripeEvent
	if json.Unmarshal([]byte(r.Body), &ev) != nil || !stripeEventRe.MatchString(ev.ID) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	if !hookTypes[ev.Type] {
		return webhookReply(http.StatusOK, "ignored")
	}
	retry := func(step string, err error) sdk.HTTPResponse {
		logStep("webhook "+step, err)
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	var seen bool
	if err := dbJSON(eventSeenSQL, &seen, ev.ID); err != nil {
		return retry("seen", err)
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	outcome, err := dispatchEvent(ev)
	switch {
	case errors.Is(err, errBadEvent):
		return webhookReply(http.StatusBadRequest, "bad request")
	case err != nil:
		return retry("effect", err)
	}
	if err := dbExec(recordEventSQL, ev.ID, ev.Type); err != nil {
		return retry("record", err)
	}
	return webhookReply(http.StatusOK, outcome)
}

// dispatchEvent runs the effect of a verified event of a handled type and
// answers a status word. errRetry and database errors are for a 503, a
// decode error is errBadEvent.
func dispatchEvent(ev stripeEvent) (string, error) {
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		cs, err := decodeCheckout(ev.Data.Object)
		if err != nil {
			return "", err
		}
		return paidCheckout(cs)
	case "checkout.session.async_payment_failed", "checkout.session.expired":
		cs, err := decodeCheckout(ev.Data.Object)
		if err != nil {
			return "", err
		}
		pid := purchaseOf(cs)
		if pid == 0 {
			return "ignored", nil
		}
		released, err := releaseCheckout(cs.ID, pid)
		if err != nil {
			return "", err
		}
		if released {
			return "released", nil
		}
		return "ignored", nil
	case "invoice.paid", "invoice.payment_failed":
		in, err := decodeInvoice(ev.Data.Object)
		if err != nil {
			return "", err
		}
		if ev.Type == "invoice.paid" {
			return applyInvoicePaid(in, ev.Created)
		}
		return applyInvoiceFailed(in)
	case "customer.subscription.updated", "customer.subscription.deleted":
		sub, err := decodeSubscription(ev.Data.Object)
		if err != nil {
			return "", err
		}
		return applySubscription(sub, ev.Created, ev.Type == "customer.subscription.deleted")
	case "charge.refunded":
		c, err := decodeCharge(ev.Data.Object)
		if err != nil {
			return "", err
		}
		return applyRefund(c)
	}
	return "ignored", nil
}

// purchaseOf is the purchase a session was made for: the metadata, else the
// client reference. 0 means the session is not ours.
func purchaseOf(cs checkoutSession) int64 {
	if id := cs.Metadata.purchaseID(); id != 0 {
		return id
	}
	return decimalID(cs.ClientReferenceID)
}

// paidCheckout grants a Checkout session whose payment is made. A session
// whose payment is still on its way (a delayed method) waits for the async
// event; the grant itself is the caller's decision on payment_status, never
// the amount or currency of the event. A session of ours that is not stored
// yet is for a retry.
func paidCheckout(cs checkoutSession) (string, error) {
	if cs.Mode != "payment" && cs.Mode != "subscription" {
		return "ignored", nil
	}
	pid := purchaseOf(cs)
	if pid == 0 {
		return "ignored", nil
	}
	switch cs.PaymentStatus {
	case "unpaid":
		return "waiting", nil
	case "paid":
	case "no_payment_required":
		// A code took the whole price off: nothing was charged, but the
		// purchase is granted all the same, and nothing is ever refunded.
		zero := int64(0)
		cs.AmountTotal = &zero
	default:
		return "ignored", nil
	}
	out, err := grantPurchase(grantIn{PurchaseID: pid, SessionID: cs.ID, PaymentIntent: cs.PaymentIntent,
		Customer: cs.Customer, Subscription: cs.Subscription, Invoice: cs.Invoice, Charged: cs.AmountTotal})
	switch {
	case err != nil:
		return "", err
	case out.Granted:
		guestSigninLink(pid)
		return "granted", nil
	case out.Known || out.LapsedBooking > 0:
		return "known", nil
	}
	if !cs.Metadata.ours() {
		return "ignored", nil // a session of another site on this Stripe account
	}
	return "", errRetry
}
