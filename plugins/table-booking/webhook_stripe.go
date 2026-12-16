package main

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /stripe/webhook", serveStripeWebhook) }

// maxWebhookBody is the most a webhook body may be. Stripe events pass 4 KiB.
const maxWebhookBody = 256 << 10

var (
	stripeEventRe  = regexp.MustCompile(`^evt_[A-Za-z0-9_]{1,250}$`)
	stripeIntentRe = regexp.MustCompile(`^pi_[A-Za-z0-9_]{1,250}$`)
	stripeSetupRe  = regexp.MustCompile(`^seti_[A-Za-z0-9_]{1,250}$`)
	stripePMRe     = regexp.MustCompile(`^pm_[A-Za-z0-9_]{1,250}$`)
)

// idField is a Stripe id that an event carries as a string. An expanded object
// or null reads as "".
type idField string

func (f *idField) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = idField(s)
	}
	return nil
}

// stripeEvent is the part of a Stripe event the plugin reads. It is decoded
// only after the signature is verified, and leniently: unknown keys are fine.
type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID              string  `json:"id"`
			ClientReference string  `json:"client_reference_id"`
			Mode            string  `json:"mode"`
			PaymentStatus   string  `json:"payment_status"`
			AmountSubtotal  int64   `json:"amount_subtotal"`
			AmountTotal     int64   `json:"amount_total"`
			AmountRefunded  int64   `json:"amount_refunded"`
			Currency        string  `json:"currency"`
			PaymentIntent   idField `json:"payment_intent"`
			SetupIntent     idField `json:"setup_intent"`
			Metadata        struct {
				Kind    string `json:"tb_kind"`
				Booking string `json:"tb_booking"`
				Enquiry string `json:"tb_enquiry"`
				Gift    string `json:"tb_gift"`
				Site    string `json:"tb_site"`
			} `json:"metadata"`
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

// serveStripeWebhook is POST /stripe/webhook. The signature is checked over the
// raw body before anything is decoded or stored, and without both Stripe keys
// nothing is accepted or written. Bad input is a 400, trouble on our side or
// at Stripe a 503 (Stripe sends the event again), the rest a 200. The event is
// recorded after its effect; every effect is guarded, so a crash in between
// repeats it at most as a no-op. No mail is sent here: the effects queue it and
// the mail cron sends it.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if !verifyStripeSignature(keys.Hook, headerValue(r.Headers, "stripe-signature"), r.Body, now()) {
		return webhookReply(http.StatusBadRequest, "bad signature")
	}
	var ev stripeEvent
	if json.Unmarshal([]byte(r.Body), &ev) != nil || !stripeEventRe.MatchString(ev.ID) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.expired",
		"payment_intent.succeeded", "payment_intent.payment_failed", "charge.refunded":
	default:
		return webhookReply(http.StatusOK, "ignored")
	}
	unavailable := func(step string, err error) sdk.HTTPResponse {
		logStep("webhook "+step, err)
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if ev.Type != "charge.refunded" { // a charge's own metadata is not ours to read: its intent is matched to a row
		site, err := installID()
		if err != nil {
			return unavailable("install", err)
		}
		if ev.Data.Object.Metadata.Site != site {
			return webhookReply(http.StatusOK, "ignored") // another site on the same Stripe account
		}
	}
	seen, err := eventSeen(ev.ID)
	if err != nil {
		return unavailable("seen", err)
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	var bookingID int64
	outcome := "ignored"
	obj := ev.Data.Object
	if enquirySessionEvent(ev) { // an enquiry deposit: no booking, its own row
		outcome, err = enquiryEvent(ev)
	} else if giftSessionEvent(ev) { // a gift card purchase: no booking, its own row
		outcome, err = giftEvent(ev)
	} else {
		switch ev.Type {
		case "checkout.session.completed":
			bookingID, outcome, err = sessionCompleted(keys, ev)
		case "checkout.session.expired":
			bookingID, outcome, err = sessionExpired(ev)
		case "payment_intent.succeeded", "payment_intent.payment_failed":
			bookingID, outcome, err = intentEnded(ev)
		default: // charge.refunded
			if pi := string(obj.PaymentIntent); stripeIntentRe.MatchString(pi) && obj.AmountRefunded > 0 {
				var n int64
				if n, err = markRefundedAmount(pi, obj.AmountRefunded); n > 0 {
					outcome = "reconciled"
				}
			}
		}
	}
	if err != nil {
		return unavailable("effect", err)
	}
	if err := recordEvent(ev.ID, ev.Type, bookingID, outcome); err != nil {
		return unavailable("record", err)
	}
	return webhookReply(http.StatusOK, outcome)
}

// sessionBooking is the booking a session names: the client reference and the
// metadata must agree. 0 when they do not.
func sessionBooking(ev stripeEvent) int64 {
	obj := ev.Data.Object
	id, err := strconv.ParseInt(obj.ClientReference, 10, 64)
	if err != nil || id < 1 || obj.Metadata.Booking != obj.ClientReference {
		return 0
	}
	return id
}

// sessionCompleted handles a finished Checkout session. The session, its kind
// and the booking must all match a row of ours.
func sessionCompleted(keys stripeKeys, ev stripeEvent) (int64, string, error) {
	obj := ev.Data.Object
	kind := obj.Metadata.Kind
	booking := sessionBooking(ev)
	if booking == 0 {
		return 0, "ignored", nil
	}
	row, err := payRowBySession(obj.ID, kind, booking)
	if err != nil || row == nil {
		return 0, "ignored", err
	}
	intent := string(obj.PaymentIntent)
	if !stripeIntentRe.MatchString(intent) {
		intent = ""
	}
	paid := obj.Mode == "payment" && obj.PaymentStatus == "paid"
	switch {
	case (kind == "deposit" || kind == "prepaid") && paid:
		out, err := depositPaid(row, ev, intent)
		return row.BookingID, out, err
	case kind == "guarantee" && obj.Mode == "setup":
		out, err := cardSaved(keys, row, string(obj.SetupIntent))
		return row.BookingID, out, err
	case kind == "fee" && paid:
		if row.Status == "paid" || obj.AmountTotal != row.Amount || !strings.EqualFold(obj.Currency, row.Currency) {
			return row.BookingID, "ignored", nil
		}
		return row.BookingID, "fee_paid", markFeePaid(row.ID, intent)
	}
	return row.BookingID, "ignored", nil
}

// depositPaid confirms the booking of a paid deposit or prepaid session. Money
// that cannot be turned into a booking (another amount than stored, the time
// taken, the booking gone) is given back in full. The amount checked is the
// session's subtotal, before a promotion code; what Stripe took (the total) is
// what is stored and refunded.
func depositPaid(row *payRow, ev stripeEvent, intent string) (string, error) {
	obj := ev.Data.Object
	if row.Status != "pending" && row.Status != "paid" {
		return "ignored", nil // expired, or already being given back
	}
	if row.Status == "paid" && row.Booking != "held" && row.Booking != "expired" && row.Booking != "confirmed" {
		return "ignored", nil // a resent event for a payment that is settled: the booking has moved on and the payment stands
	}
	if obj.AmountSubtotal != row.Amount || !strings.EqualFold(obj.Currency, row.Currency) {
		if len(obj.Currency) != 3 || obj.AmountTotal < 1 {
			return "ignored", nil
		}
		if err := markRefundDue(row.ID, obj.AmountTotal, strings.ToUpper(obj.Currency), intent); err != nil {
			return "", err
		}
		return "refund_due", refundNow(row.BookingID)
	}
	if row.Status == "pending" {
		dup, err := dbExecN(markDuplicateDepositSQL, row.ID, intent, obj.AmountTotal)
		if err != nil {
			return "", err
		}
		if dup > 0 {
			return "refund_due", refundNow(row.BookingID)
		}
		if err := markDepositPaid(row.ID, intent, obj.AmountTotal); err != nil {
			return "", err
		}
	}
	out, err := confirmStored(row.BookingID)
	if err != nil {
		return "", err
	}
	switch out {
	case "confirmed", "confirmed_no_note", "duplicate":
		return "confirmed", nil
	}
	if err := markBookingLost(row.BookingID, row.ID); err != nil {
		return "", err
	}
	return "refund_due", refundNow(row.BookingID)
}

// cardSaved confirms the booking of a card saved through a setup session, after
// reading the setup intent from Stripe: it must have succeeded for the
// booking's own customer.
func cardSaved(keys stripeKeys, row *payRow, setupIntent string) (string, error) {
	if row.Status != "pending" && row.Status != "saved" {
		return "ignored", nil
	}
	if row.Status == "saved" && row.Booking != "held" {
		return "ignored", nil // a resent event must not revive a booking that has ended
	}
	if row.Status == "pending" {
		if !stripeSetupRe.MatchString(setupIntent) {
			return "ignored", nil
		}
		pm, customer, status, err := stripeGetSetupIntent(keys, setupIntent, newDeadline(6*time.Second))
		if err != nil {
			return "", err
		}
		if status != "succeeded" || !stripePMRe.MatchString(pm) || row.Customer == nil || customer != *row.Customer {
			return "ignored", nil
		}
		if err := markCardSaved(row.ID, pm, setupIntent); err != nil {
			return "", err
		}
	}
	out, err := confirmStored(row.BookingID)
	if err != nil {
		return "", err
	}
	switch out {
	case "confirmed", "confirmed_no_note", "duplicate":
		return "confirmed", nil
	}
	return "lost", markBookingLost(row.BookingID, 0) // nothing was charged: the booking just ends
}

// sessionExpired closes the row of an expired session. The hold lapses by
// itself; its claims are not freed here.
func sessionExpired(ev stripeEvent) (int64, string, error) {
	obj := ev.Data.Object
	booking := sessionBooking(ev)
	if booking == 0 {
		return 0, "ignored", nil
	}
	row, err := payRowBySession(obj.ID, obj.Metadata.Kind, booking)
	if err != nil || row == nil {
		return 0, "ignored", err
	}
	closed, err := markSessionExpired(row.ID)
	if err != nil {
		return 0, "", err
	}
	if closed {
		return row.BookingID, "expired", nil
	}
	return row.BookingID, "ignored", nil
}

var errFeeInFlight = errors.New("fee charge still in flight")

// intentEnded settles a no-show fee charge by its payment intent, or by the
// booking the charge names when the intent was never stored (a success only: a
// late failure could belong to an older attempt, and the unsettled row's retry
// replays its own answer).
func intentEnded(ev stripeEvent) (int64, string, error) {
	pi := ev.Data.Object.ID
	if !stripeIntentRe.MatchString(pi) {
		return 0, "ignored", nil
	}
	row, err := payRowByIntent(pi, "fee")
	if err == nil && row == nil && ev.Type == "payment_intent.succeeded" && ev.Data.Object.Metadata.Kind == "fee" {
		if id, perr := strconv.ParseInt(ev.Data.Object.Metadata.Booking, 10, 64); perr == nil && id > 0 {
			row, err = payRowByFeeRef(id) // the charge call timed out before it stored the intent
			if err == nil && row == nil {
				// The charge call may still be running: answer 503 so Stripe sends
				// the event again once the row is a candidate. Recording it as
				// ignored would lose the only notice of a charge that went through.
				var busy bool
				if busy, err = feeInFlightFor(id); busy {
					err = errFeeInFlight
				}
			}
		}
	}
	if err != nil || row == nil {
		return 0, "ignored", err
	}
	if ev.Type == "payment_intent.succeeded" {
		return row.BookingID, "fee_paid", markFeePaid(row.ID, pi)
	}
	return row.BookingID, "fee_failed", markFeeFailed(row.ID)
}
