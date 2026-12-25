package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"regexp"

	"hatamoto.dev/sdk"
)

// maxWebhookBody is the most a webhook body may be. Stripe events pass 4 KiB.
const maxWebhookBody = 256 << 10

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
		} `json:"object"`
	} `json:"data"`
}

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

// eventSeen reports whether a Stripe event was handled before.
func eventSeen(eventID string) (bool, error) {
	var seen bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM stay_webhook_events WHERE provider = 'stripe' AND event_id = $1))`, &seen, eventID)
	return seen, err
}

// recordEvent remembers a handled event, so a replay does nothing. The primary
// key makes a second insert a no-op.
func recordEvent(eventID string, bookingID int64, outcome string) error {
	return dbExec(`INSERT INTO stay_webhook_events (provider, event_id, booking_id, outcome) VALUES ('stripe', $1, $2, $3)
ON CONFLICT (provider, event_id) DO NOTHING`, eventID, nullID(bookingID), outcome)
}

// serveStripeWebhook is POST /stripe/webhook. The signature is checked over the
// raw body before anything is decoded or stored, and without both Stripe keys
// nothing is accepted or written. Bad input is a 400, trouble on our side or
// at Stripe a 503 (Stripe sends the event again), the rest a 200. The event is
// recorded after its effect, which is itself guarded, so a crash in between
// repeats the effect at most as a no-op.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	s, ok := readFlowSettings()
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
	obj := ev.Data.Object
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded",
		"checkout.session.async_payment_failed", "checkout.session.expired":
	default:
		return webhookReply(http.StatusOK, "ignored")
	}
	unavailable := func() sdk.HTTPResponse { return webhookReply(http.StatusServiceUnavailable, "unavailable") }
	seen, err := eventSeen(ev.ID)
	if err != nil {
		return unavailable()
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	b, err := bookingByPayRef(obj.ID, obj.ClientReference)
	if err != nil {
		return unavailable()
	}
	if b == nil { // not a booking of ours: the account may serve other checkouts
		return webhookReply(http.StatusOK, "ignored")
	}

	kind, err := paymentKind(b.ID, obj.ID)
	if err != nil {
		return unavailable()
	}
	if kind == payKindBalance { // never the deposit paths: they confirm, refund surplus or fail the booking
		return balanceEvent(ev, b, unavailable)
	}

	outcome := "ignored"
	switch {
	case ev.Type == "checkout.session.expired" || ev.Type == "checkout.session.async_payment_failed":
		if outcome, err = sessionEnded(b, obj.ID); err != nil {
			return unavailable()
		}
	case obj.PaymentStatus == "paid":
		if outcome, err = completeStripe(b, obj.ID, obj.PaymentIntent, obj.AmountTotal, obj.Currency); err != nil {
			return unavailable()
		}
	}
	if recordEvent(ev.ID, b.ID, outcome) != nil {
		return unavailable()
	}
	return webhookReply(http.StatusOK, outcome)
}

// sessionEnded handles a session that expired or whose delayed payment failed.
// The session is closed in the books. The booking is expired, and its room
// released at once, only when no other session of it is open: a restart opens
// the new session before the old one is closed, so the old one's event never
// ends a booking that is being paid again. A booking that is not held (paid in
// the meantime) is left alone.
func sessionEnded(b *bookingView, sessionID string) (string, error) {
	if err := markSessionExpired(b.ID, sessionID); err != nil {
		return "", err
	}
	open, err := openPayment(b.ID)
	if err != nil {
		return "", err
	}
	if open != nil {
		return "ignored", nil
	}
	done, err := failBooking(b.ID, "expired")
	if err != nil {
		return "", err
	}
	if !done {
		return "ignored", nil
	}
	return "expired", nil
}

// balanceEvent handles an event of a balance session: it closes the session
// when it ended unpaid, books the balance when it was paid, and records the
// event after its effect. It never touches the booking's deposit state.
func balanceEvent(ev stripeEvent, b *bookingView, unavailable func() sdk.HTTPResponse) sdk.HTTPResponse {
	obj := ev.Data.Object
	outcome := "ignored"
	var err error
	switch {
	case ev.Type == "checkout.session.expired" || ev.Type == "checkout.session.async_payment_failed":
		if err = markSessionExpired(b.ID, obj.ID); err == nil {
			outcome = "expired"
		}
	case obj.PaymentStatus == "paid":
		outcome, err = completeBalance(b, obj.ID, obj.PaymentIntent, obj.AmountTotal, obj.Currency)
	}
	if err != nil || recordEvent(ev.ID, b.ID, outcome) != nil {
		return unavailable()
	}
	return webhookReply(http.StatusOK, outcome)
}
