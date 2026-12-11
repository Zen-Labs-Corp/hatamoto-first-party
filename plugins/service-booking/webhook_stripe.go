package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// maxWebhookBody is the most a webhook body may be. Stripe events pass 4 KiB.
const maxWebhookBody = 256 << 10

var (
	stripeEventRe  = regexp.MustCompile(`^evt_[A-Za-z0-9_]{1,250}$`)
	stripeIntentRe = regexp.MustCompile(`^pi_[A-Za-z0-9_]{1,250}$`)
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
			AmountTotal     int64   `json:"amount_total"`
			AmountRefunded  int64   `json:"amount_refunded"`
			Currency        string  `json:"currency"`
			PaymentIntent   idField `json:"payment_intent"`
			SetupIntent     idField `json:"setup_intent"`
			Metadata        struct {
				Kind string `json:"sbk_kind"`
				Ref  string `json:"sbk_ref"`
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
// repeats it at most as a no-op.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return webhookReply(http.StatusBadRequest, "not configured")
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
	unavailable := func() sdk.HTTPResponse { return webhookReply(http.StatusServiceUnavailable, "unavailable") }
	seen, err := eventSeen(ev.ID)
	if err != nil {
		return unavailable()
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	set, err := loadSettingsStrict()
	if err != nil {
		return unavailable()
	}
	var bookingID int64
	var outcome string
	obj := ev.Data.Object
	switch {
	case voucherSessionEvent(ev): // a voucher purchase has no booking: bookingID stays 0
		outcome, err = voucherEvent(ev, set)
	case ev.Type == "checkout.session.completed":
		bookingID, outcome, err = sessionCompleted(keys, set.ContactEmail, ev)
	case ev.Type == "checkout.session.expired":
		bookingID, outcome, err = sessionExpired(ev)
	case ev.Type == "payment_intent.succeeded", ev.Type == "payment_intent.payment_failed":
		bookingID, outcome, err = intentEnded(ev)
	default: // charge.refunded
		outcome = "ignored"
		var n int64
		if pi := string(obj.PaymentIntent); stripeIntentRe.MatchString(pi) && obj.AmountRefunded > 0 {
			if n, err = markRefundedAmount(pi, obj.AmountRefunded); n > 0 {
				outcome = "reconciled"
				var voided int64
				if voided, err = voidRefundedVoucher(pi); voided > 0 {
					outcome = "voucher_void"
				}
			}
		}
	}
	if err != nil {
		return unavailable()
	}
	if recordEvent(ev.ID, ev.Type, bookingID, outcome) != nil {
		return unavailable()
	}
	return webhookReply(http.StatusOK, outcome)
}

// sessionCompleted handles a finished Checkout session. The session, its kind
// and the booking ref must all match a row of ours.
func sessionCompleted(keys stripeKeys, contact string, ev stripeEvent) (int64, string, error) {
	obj := ev.Data.Object
	kind := obj.Metadata.Kind
	row, err := payRowBySession(obj.ID, kind, obj.ClientReference)
	if err != nil || row == nil {
		return 0, "ignored", err
	}
	intent := string(obj.PaymentIntent)
	if !stripeIntentRe.MatchString(intent) {
		intent = ""
	}
	switch {
	case kind == "deposit" && obj.Mode == "payment" && obj.PaymentStatus == "paid":
		out, err := depositPaid(contact, row, obj.AmountTotal, obj.Currency, intent)
		return row.BookingID, out, err
	case kind == "card" && obj.Mode == "setup":
		out, err := cardSaved(keys, contact, row, string(obj.SetupIntent))
		return row.BookingID, out, err
	case kind == "fee" && obj.Mode == "payment" && obj.PaymentStatus == "paid":
		if row.Status == "paid" || obj.AmountTotal != row.Amount || !strings.EqualFold(obj.Currency, row.Currency) {
			return row.BookingID, "ignored", nil
		}
		return row.BookingID, "fee_paid", markFeePaid(row.ID, intent)
	}
	return row.BookingID, "ignored", nil
}

// depositPaid confirms the booking of a paid deposit session. Money that
// cannot be turned into a booking (another amount than stored, the time taken,
// the booking cancelled) is given back in full.
func depositPaid(contact string, row *payRow, amount int64, currency, intent string) (string, error) {
	if row.Status != "pending" && row.Status != "paid" {
		return "ignored", nil // expired, or already being given back
	}
	if row.Status == "paid" && row.Booking != "held" && row.Booking != "expired" && row.Booking != "confirmed" {
		return "ignored", nil // a resent event for a deposit that is settled: the booking has moved on and the deposit stands
	}
	if amount != row.Amount || !strings.EqualFold(currency, row.Currency) {
		if len(currency) != 3 || amount < 1 {
			return "ignored", nil
		}
		if err := markRefundDue(row.ID, amount, strings.ToUpper(currency), intent, contact); err != nil {
			return "", err
		}
		return "refund_due", refundNow(row.BookingID)
	}
	if row.Status == "pending" {
		dup, err := dbExecN(markDuplicateDepositSQL, row.ID, intent)
		if err != nil {
			return "", err
		}
		if dup > 0 {
			return "refund_due", refundNow(row.BookingID)
		}
	}
	if err := markDepositPaid(row.ID, intent); err != nil {
		return "", err
	}
	out, err := confirmPaid(row.BookingID, contact)
	switch {
	case err == nil && (out == outConfirmed || out == outDuplicate):
		return "confirmed", nil
	case err != nil && !isLostRace(err):
		return "", err
	}
	if err := markRefundDue(row.ID, 0, "", "", contact); err != nil {
		return "", err
	}
	return "refund_due", refundNow(row.BookingID)
}

// refundNow asks Stripe for the refunds of a booking after the rows are marked.
// The state is committed, so a failure here is not the event's failure: the
// rows wait as refund_due and the hourly job retries them.
func refundNow(bookingID int64) error {
	logRefund(runRefunds(newDeadline(6*time.Second), bookingID))
	return nil
}

// cardSaved confirms the booking of a card saved through a setup session, after
// reading the setup intent from Stripe: it must have succeeded for the
// booking's own customer.
func cardSaved(keys stripeKeys, contact string, row *payRow, setupIntent string) (string, error) {
	if row.Status != "pending" && row.Status != "saved" {
		return "ignored", nil
	}
	if row.Status == "saved" && row.Booking != "held" {
		return "ignored", nil // a resent event must not revive a booking that has ended
	}
	if row.Status == "pending" {
		pm, customer, status, err := stripeGetSetupIntent(keys, setupIntent, newDeadline(6*time.Second))
		if err != nil {
			return "", err
		}
		if status != "succeeded" || !stripePMRe.MatchString(pm) || row.Customer == nil || customer != *row.Customer {
			return "ignored", nil
		}
		if err := markCardSaved(row.ID, pm); err != nil {
			return "", err
		}
	}
	out, err := confirmPaid(row.BookingID, contact)
	switch {
	case err == nil && (out == outConfirmed || out == outDuplicate):
		return "confirmed", nil
	case err != nil && !isLostRace(err):
		return "", err
	}
	return "lost", markBookingLost(row.BookingID) // nothing was charged: the booking just ends
}

// sessionExpired closes an expired session and, when nothing else of the
// booking is open, frees its time.
func sessionExpired(ev stripeEvent) (int64, string, error) {
	obj := ev.Data.Object
	row, err := payRowBySession(obj.ID, obj.Metadata.Kind, obj.ClientReference)
	if err != nil || row == nil {
		return 0, "ignored", err
	}
	closed, expired, err := releaseSession(obj.ID, obj.Metadata.Kind, obj.ClientReference)
	switch {
	case err != nil:
		return 0, "", err
	case expired:
		return row.BookingID, "expired", nil
	case closed:
		return row.BookingID, "closed", nil
	}
	return row.BookingID, "ignored", nil
}

// intentEnded settles a no-show fee charge by its payment intent, or by the
// booking ref the charge carries when the intent was never stored (a success
// only: a late failure could belong to an older attempt, and the unsettled row's
// retry replays its own answer).
func intentEnded(ev stripeEvent) (int64, string, error) {
	pi := ev.Data.Object.ID
	if !stripeIntentRe.MatchString(pi) {
		return 0, "ignored", nil
	}
	row, err := payRowByIntent(pi, "fee")
	if err == nil && row == nil && ev.Type == "payment_intent.succeeded" && ev.Data.Object.Metadata.Kind == "fee" {
		row, err = payRowByFeeRef(ev.Data.Object.Metadata.Ref) // the charge call timed out before it stored the intent
	}
	if err != nil || row == nil {
		return 0, "ignored", err
	}
	if ev.Type == "payment_intent.succeeded" {
		return row.BookingID, "fee_paid", markFeePaid(row.ID, pi)
	}
	return row.BookingID, "fee_failed", markFeeFailed(row.ID)
}
