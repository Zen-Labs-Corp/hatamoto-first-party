package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
)

// stripeEvent is the part of a Stripe event the plugin reads. It is decoded
// only after the signature is verified, and leniently: unknown keys are fine.
type stripeEvent struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Created int64  `json:"created"`
	Data    struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

// hookTypes are the events the plugin handles (CONTRACT §15). The webhook
// endpoint of the studio is set to exactly these.
var hookTypes = map[string]bool{
	"checkout.session.completed":               true,
	"checkout.session.async_payment_succeeded": true,
	"checkout.session.async_payment_failed":    true,
	"checkout.session.expired":                 true,
	"invoice.paid":                             true,
	"invoice.payment_failed":                   true,
	"customer.subscription.updated":            true,
	"customer.subscription.deleted":            true,
	"charge.refunded":                          true,
}

var errBadEvent = errors.New("bad event object")

// cbMeta is the metadata this plugin puts on what it creates.
type cbMeta struct {
	Purchase string `json:"cb_purchase"`
	Booking  string `json:"cb_booking"`
	Customer string `json:"cb_customer"`
	Site     string `json:"cb_site"`
}

// markerOf names this install in the metadata: a Stripe account can serve
// several sites, and each gets every event of the others.
func markerOf(origin string) string {
	sum := sha256.Sum256([]byte("class-booking-site:" + origin))
	return hex.EncodeToString(sum[:6])
}

// siteMarker is this install's marker, "" when the site address is unknown.
var siteMarker = func() string {
	o := siteOrigin()
	if o == "" {
		return ""
	}
	return markerOf(o)
}

// ours: the metadata carries a marker and it is this install's, or this
// install's marker is not known (the marker cannot be compared, so the event
// may be ours). Only what is ours and not stored yet is worth a retry; the
// rest is for another site.
func (m cbMeta) ours() bool {
	if m.Site == "" {
		return false
	}
	mine := siteMarker()
	return mine == "" || mine == m.Site
}

// decimalID reads a decimal id: digits only, 1..maxID. 0 means none or bad.
func decimalID(s string) int64 {
	if s == "" || len(s) > 16 {
		return 0
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 || n > maxID {
		return 0
	}
	return n
}

func (m cbMeta) purchaseID() int64 { return decimalID(m.Purchase) }
func (m cbMeta) bookingID() int64  { return decimalID(m.Booking) }

// idsOK checks that every Stripe id that may reach SQL or a URL is well formed
// (empty is allowed: the field was absent).
func idsOK(ids ...string) bool {
	for _, id := range ids {
		if id != "" && !stripeIDRe.MatchString(id) {
			return false
		}
	}
	return true
}

type checkoutSession struct {
	ID                string `json:"id"`
	Mode              string `json:"mode"`
	Status            string `json:"status"`
	PaymentStatus     string `json:"payment_status"`
	ClientReferenceID string `json:"client_reference_id"`
	Customer          string `json:"customer"`
	PaymentIntent     string `json:"payment_intent"`
	Subscription      string `json:"subscription"`
	Invoice           string `json:"invoice"`
	AmountTotal       *int64 `json:"amount_total"`
	Metadata          cbMeta `json:"metadata"`
}

// decodeCheckout reads a Checkout session. Expandable fields that arrive as
// objects instead of ids are refused with the rest of the bad ids.
func decodeCheckout(raw json.RawMessage) (checkoutSession, error) {
	var o checkoutSession
	if err := json.Unmarshal(raw, &o); err != nil || o.ID == "" || !idsOK(o.ID, o.Customer, o.PaymentIntent, o.Subscription, o.Invoice) {
		return checkoutSession{}, errBadEvent
	}
	return o, nil
}

type invoiceInfo struct {
	ID           string
	Subscription string
	Customer     string
	Currency     string
	AmountPaid   int64
	PeriodStart  int64 // the earliest start of the lines' periods, 0 = unknown
	PeriodEnd    int64 // the latest end of the lines' periods
	Meta         cbMeta
}

// decodeInvoice reads an invoice in either API shape: the subscription (and
// its metadata) at the root / in subscription_details, or under
// parent.subscription_details.
func decodeInvoice(raw json.RawMessage) (invoiceInfo, error) {
	var o struct {
		ID           string `json:"id"`
		Customer     string `json:"customer"`
		Currency     string `json:"currency"`
		AmountPaid   int64  `json:"amount_paid"`
		Subscription string `json:"subscription"`
		Details      struct {
			Subscription string `json:"subscription"`
			Metadata     cbMeta `json:"metadata"`
		} `json:"subscription_details"`
		Parent struct {
			Details struct {
				Subscription string `json:"subscription"`
				Metadata     cbMeta `json:"metadata"`
			} `json:"subscription_details"`
		} `json:"parent"`
		Lines struct {
			Data []struct {
				Period struct {
					Start int64 `json:"start"`
					End   int64 `json:"end"`
				} `json:"period"`
			} `json:"data"`
		} `json:"lines"`
	}
	if err := json.Unmarshal(raw, &o); err != nil || o.ID == "" {
		return invoiceInfo{}, errBadEvent
	}
	in := invoiceInfo{ID: o.ID, Customer: o.Customer, Currency: o.Currency, AmountPaid: o.AmountPaid}
	for _, c := range []struct {
		sub  string
		meta cbMeta
	}{{o.Subscription, o.Details.Metadata}, {o.Details.Subscription, o.Details.Metadata}, {o.Parent.Details.Subscription, o.Parent.Details.Metadata}} {
		if in.Subscription == "" {
			in.Subscription = c.sub
		}
		if in.Meta.Purchase == "" {
			in.Meta = c.meta
		}
	}
	for _, l := range o.Lines.Data {
		in.PeriodEnd = max(in.PeriodEnd, l.Period.End)
		if l.Period.Start > 0 && (in.PeriodStart == 0 || l.Period.Start < in.PeriodStart) {
			in.PeriodStart = l.Period.Start
		}
	}
	if !idsOK(in.ID, in.Subscription, in.Customer) {
		return invoiceInfo{}, errBadEvent
	}
	return in, nil
}

type subscriptionInfo struct {
	ID                string
	Status            string
	Customer          string
	CancelAtPeriodEnd bool  // cancel_at_period_end, or a cancel_at date set (a portal cancel at a date)
	PeriodEnd         int64 // the subscription's, else its first item's
	EndedAt           int64
	Meta              cbMeta
}

func decodeSubscription(raw json.RawMessage) (subscriptionInfo, error) {
	var o struct {
		ID                string `json:"id"`
		Status            string `json:"status"`
		Customer          string `json:"customer"`
		CancelAtPeriodEnd bool   `json:"cancel_at_period_end"`
		CancelAt          int64  `json:"cancel_at"`
		CurrentPeriodEnd  int64  `json:"current_period_end"`
		EndedAt           int64  `json:"ended_at"`
		Metadata          cbMeta `json:"metadata"`
		Items             struct {
			Data []struct {
				CurrentPeriodEnd int64 `json:"current_period_end"`
			} `json:"data"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &o); err != nil || o.ID == "" || !idsOK(o.ID, o.Customer) {
		return subscriptionInfo{}, errBadEvent
	}
	end := o.CurrentPeriodEnd
	if end == 0 && len(o.Items.Data) > 0 {
		end = o.Items.Data[0].CurrentPeriodEnd
	}
	if end == 0 && o.CancelAt > 0 {
		end = o.CancelAt
	}
	return subscriptionInfo{ID: o.ID, Status: o.Status, Customer: o.Customer, CancelAtPeriodEnd: o.CancelAtPeriodEnd || o.CancelAt > 0,
		PeriodEnd: end, EndedAt: o.EndedAt, Meta: o.Metadata}, nil
}

type chargeInfo struct {
	ID             string `json:"id"`
	PaymentIntent  string `json:"payment_intent"`
	Amount         int64  `json:"amount"`
	AmountRefunded int64  `json:"amount_refunded"`
	Refunded       bool   `json:"refunded"`
	Meta           cbMeta `json:"metadata"`
}

func decodeCharge(raw json.RawMessage) (chargeInfo, error) {
	var o chargeInfo
	if err := json.Unmarshal(raw, &o); err != nil || o.ID == "" || !idsOK(o.ID, o.PaymentIntent) {
		return chargeInfo{}, errBadEvent
	}
	return o, nil
}

// membershipStatus maps a Stripe subscription status to the membership's.
// apply is false for a state the plugin leaves alone.
func membershipStatus(stripeStatus string) (status string, apply bool) {
	switch stripeStatus {
	case "active", "trialing":
		return "active", true
	case "past_due", "unpaid":
		return "past_due", true
	case "canceled", "incomplete_expired":
		return "cancelled", true
	}
	return "", false
}
