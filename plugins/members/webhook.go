package main

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// maxWebhookBody is the most a webhook body may be.
const maxWebhookBody = 1 << 20

var stripeEventRe = regexp.MustCompile(`^evt_[A-Za-z0-9]{1,250}$`)

// hookTypes are the events the plugin acts on; any other signed event is
// acknowledged and ignored.
var hookTypes = map[string]bool{
	"checkout.session.completed":    true,
	"customer.subscription.created": true,
	"customer.subscription.updated": true,
	"customer.subscription.deleted": true,
	"invoice.paid":                  true,
	"invoice.payment_failed":        true,
	"invoice.finalized":             true,
	"invoice.overdue":               true,
	"invoice.marked_uncollectible":  true,
	"invoice.voided":                true,
}

// webhookReply is the answer of the webhook route: a status word only, never a
// header, a secret or anything Stripe sent.
func webhookReply(code int, status string) sdk.HTTPResponse {
	return jsonReply(code, map[string]string{"status": status})
}

// headerValue looks a request header up whatever the case of its name. The
// manifest must list every header the plugin reads (request_headers).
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

const (
	sqlEventSeen   = `SELECT to_jsonb(EXISTS (SELECT 1 FROM stripe_events WHERE event_id = $1))`
	sqlRecordEvent = `INSERT INTO stripe_events (event_id, type) VALUES ($1, $2) ON CONFLICT (event_id) DO NOTHING`
)

// stripeEventSeen reports whether a Stripe event was handled before.
func stripeEventSeen(eventID string) (bool, error) {
	var seen bool
	err := dbJSON(sqlEventSeen, &seen, eventID)
	return seen, err
}

// recordStripeEvent remembers a handled event, so a replay does nothing.
func recordStripeEvent(eventID, typ string) error { return dbExec(sqlRecordEvent, eventID, typ) }

// serveStripeWebhook is POST /hooks/stripe. The signature is checked over the
// raw body before anything is decoded or stored, and without a webhook secret
// nothing is accepted or written. Bad input is a 400, trouble on our side a 503
// (Stripe sends the event again), the rest a 200. The event is recorded after
// its effect, which is itself idempotent, so a crash in between repeats the
// effect at most as a no-op.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	s, err := loadSettings()
	if err != nil {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if !s.hookReady() {
		return webhookReply(http.StatusBadRequest, "not configured")
	}
	if !verifyStripeSignature(s.hookSecret(), headerValue(r.Headers, "stripe-signature"), r.Body, now()) {
		return webhookReply(http.StatusBadRequest, "bad signature")
	}
	var ev stripeEvent
	if json.Unmarshal([]byte(r.Body), &ev) != nil || !stripeEventRe.MatchString(ev.ID) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	if res, ok := courseWebhook(ev); ok {
		return res
	}
	if !hookTypes[ev.Type] {
		return webhookReply(http.StatusOK, "ignored")
	}
	retry := func(step string, err error) sdk.HTTPResponse {
		logWarn("webhook: " + step + " " + hostCode(err))
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	seen, err := stripeEventSeen(ev.ID)
	if err != nil {
		return retry("seen", err)
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	patch, handled, err := mapEvent(ev)
	if err != nil {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	if !handled {
		return webhookReply(http.StatusOK, "ignored")
	}
	if patch.Tier != "" {
		ok, err := tierAllowed(patch.Tier)
		if err != nil {
			return retry("tier", err)
		}
		switch {
		case ok:
		case ev.Type == "checkout.session.completed":
			return webhookReply(http.StatusOK, "ignored") // a tier that does not exist is never granted
		default:
			// A status change (cancel, delete, past due) still reaches whoever holds
			// the subscription; only the grant of the unknown tier is dropped.
			patch.Tier, patch.Ours = "", false
		}
	}
	switch err := applyStripeEvent(ev, patch); {
	case errors.Is(err, errNoEmail), errors.Is(err, errNotOurs):
		return webhookReply(http.StatusOK, "ignored") // can never be applied: retrying would not help
	case err != nil:
		return retry("effect", err)
	}
	if err := recordStripeEvent(ev.ID, ev.Type); err != nil {
		return retry("record", err)
	}
	return webhookReply(http.StatusOK, "ok")
}
