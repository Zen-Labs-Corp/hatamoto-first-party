package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// This file is the pure core of the recurring-gift webhooks: it maps a verified
// Stripe event to a patch and merges a patch into the stored subscription
// state. It does no I/O and never reads the clock; only Stripe's own
// timestamps are used. Every merge rule is commutative, so the events of one
// subscription end in the same state whatever order they arrive in.

var (
	subIDRe  = regexp.MustCompile(`^sub_[A-Za-z0-9_]{1,250}$`)
	custIDRe = regexp.MustCompile(`^cus_[A-Za-z0-9_]{1,250}$`)
	invIDRe  = regexp.MustCompile(`^in_[A-Za-z0-9_]{1,250}$`)
	piIDRe   = regexp.MustCompile(`^pi_[A-Za-z0-9_]{1,250}$`)

	// statusRank orders the states of one subscription: a higher rank wins a tie in time.
	statusRank = map[string]int{"incomplete": 0, "active": 1, "past_due": 2, "cancelled": 3}
)

// subState is the stored state of one subscription. Times are Stripe unix
// seconds, 0 when unknown.
type subState struct {
	Status      string `json:"status"`
	StatusAt    int64  `json:"status_at"`
	Customer    string `json:"customer"`
	PeriodEnd   int64  `json:"period_end"`
	CancelAtEnd bool   `json:"cancel_at_end"`
	FailedAt    int64  `json:"failed_at"`
	CancelledAt int64  `json:"cancelled_at"`
	StartedAt   int64  `json:"started_at"`
}

// instalment is one paid invoice of a subscription.
type instalment struct {
	InvoiceID, PaymentIntent, Currency, Reason string
	AmountMinor, PaidAt                        int64
}

// subPatch is what one event says about a subscription. Zero values say nothing.
type subPatch struct {
	SubID, Customer, Status, GiftTag string
	GiftID, At                       int64
	PeriodEnd, CancelledAt           int64
	StartedAt                        int64
	CancelAtEnd                      *bool
	Failed                           bool
	Inv                              *instalment
}

// stripeSubStatus maps a Stripe subscription status to ours; "" claims nothing.
func stripeSubStatus(s string) string {
	switch s {
	case "active", "trialing":
		return "active"
	case "past_due", "unpaid":
		return "past_due"
	case "canceled", "incomplete_expired":
		return "cancelled"
	case "incomplete":
		return "incomplete"
	}
	return ""
}

// minSet is the smaller of two times, ignoring zero (unknown).
func minSet(a, b int64) int64 {
	if a == 0 || (b != 0 && b < a) {
		return b
	}
	return a
}

// mergeSub applies a patch to the stored state.
//   - cancelled is absorbing and its time is the earliest cancel claim;
//   - another status claim wins when (time, rank) is greater than the stored one;
//   - the period end only grows, the failed time only grows;
//   - the cancelled and started times keep the earliest known value;
//   - the customer is set once.
//
// cancel_at_period_end follows the winning status claim (an exact tie keeps
// either flag), so a stale subscription update never overrides a newer one.
func mergeSub(cur subState, p subPatch) subState {
	if p.Status != "" {
		switch {
		case p.Status == "cancelled" && cur.Status == "cancelled":
			cur.StatusAt = minSet(cur.StatusAt, p.At)
		case p.Status == "cancelled":
			cur.Status, cur.StatusAt, cur.CancelAtEnd = "cancelled", p.At, false
		case cur.Status == "cancelled":
		case p.At > cur.StatusAt || (p.At == cur.StatusAt && statusRank[p.Status] > statusRank[cur.Status]):
			cur.Status, cur.StatusAt = p.Status, p.At
			if p.CancelAtEnd != nil {
				cur.CancelAtEnd = *p.CancelAtEnd
			}
		case p.At == cur.StatusAt && p.Status == cur.Status && p.CancelAtEnd != nil:
			cur.CancelAtEnd = cur.CancelAtEnd || *p.CancelAtEnd
		}
	}
	cur.PeriodEnd = max(cur.PeriodEnd, p.PeriodEnd)
	cur.CancelledAt = minSet(cur.CancelledAt, p.CancelledAt)
	cur.StartedAt = minSet(cur.StartedAt, p.StartedAt)
	if p.Failed {
		cur.FailedAt = max(cur.FailedAt, p.At)
	}
	if cur.Customer == "" {
		cur.Customer = p.Customer
	}
	return cur
}

// recurringObject is data.object of the events below, decoded leniently:
// Stripe's shapes differ by API version.
type recurringObject struct {
	ID              string            `json:"id"`
	Customer        string            `json:"customer"`
	Status          string            `json:"status"`
	Mode            string            `json:"mode"`
	PaymentStatus   string            `json:"payment_status"`
	BillingReason   string            `json:"billing_reason"`
	Currency        string            `json:"currency"`
	Subscription    string            `json:"subscription"`
	ClientReference string            `json:"client_reference_id"`
	Metadata        map[string]string `json:"metadata"`
	PaymentIntent   json.RawMessage   `json:"payment_intent"`
	AmountPaid      int64             `json:"amount_paid"`
	Created         int64             `json:"created"`
	StartDate       int64             `json:"start_date"`

	CanceledAt        *int64 `json:"canceled_at"`
	EndedAt           *int64 `json:"ended_at"`
	CurrentPeriodEnd  *int64 `json:"current_period_end"`
	CancelAtPeriodEnd *bool  `json:"cancel_at_period_end"`

	Parent struct {
		Details struct {
			Subscription string            `json:"subscription"`
			Metadata     map[string]string `json:"metadata"`
		} `json:"subscription_details"`
	} `json:"parent"`
	SubDetails struct {
		Metadata map[string]string `json:"metadata"`
	} `json:"subscription_details"`
	Lines struct {
		Data []struct {
			Period struct {
				End int64 `json:"end"`
			} `json:"period"`
			Metadata map[string]string `json:"metadata"`
		} `json:"data"`
	} `json:"lines"`
	Items struct {
		Data []struct {
			CurrentPeriodEnd *int64 `json:"current_period_end"`
		} `json:"data"`
	} `json:"items"`
	StatusTransitions struct {
		PaidAt int64 `json:"paid_at"`
	} `json:"status_transitions"`
}

// giftTag proves a gift id in Stripe metadata came from this site: an HMAC
// keyed with the webhook secret, which differs per endpoint. Two sites on one
// Stripe account see each other's events but cannot claim each other's gifts.
func giftTag(secret string, id int64) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("gift:" + strconv.FormatInt(id, 10)))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// giftTagOK is true when tag is the tag of gift id.
func giftTagOK(secret string, id int64, tag string) bool {
	return hmac.Equal([]byte(tag), []byte(giftTag(secret, id)))
}

// giftID reads the gift id and its tag that our checkout put in the first metadata that has an id.
func giftID(maps ...map[string]string) (int64, string) {
	for _, m := range maps {
		if n, err := strconv.ParseInt(m["gift_id"], 10, 64); err == nil && n > 0 {
			return n, m["gift_tag"]
		}
	}
	return 0, ""
}

// mapRecurring turns a verified event into a patch. handled is false when the
// event is no recurring event of ours: another type, a one-off session, or no
// valid subscription id. The error is a malformed object.
func mapRecurring(evType string, created int64, raw json.RawMessage) (p subPatch, handled bool, err error) {
	var o recurringObject
	if err := json.Unmarshal(raw, &o); err != nil {
		return p, false, err
	}
	p.At = created
	if custIDRe.MatchString(o.Customer) {
		p.Customer = o.Customer
	}
	switch evType {
	case "checkout.session.completed":
		if o.Mode != "subscription" {
			return p, false, nil
		}
		p.SubID = o.Subscription
		p.GiftID, p.GiftTag = giftID(o.Metadata)
		if p.GiftID == 0 {
			p.GiftID, _ = strconv.ParseInt(o.ClientReference, 10, 64)
			p.GiftTag = o.Metadata["gift_tag"]
		}
		if o.PaymentStatus == "paid" {
			p.Status = "active"
		}
		p.StartedAt = created
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		p.SubID = o.ID
		p.GiftID, p.GiftTag = giftID(o.Metadata)
		p.Status = stripeSubStatus(o.Status)
		if evType == "customer.subscription.deleted" {
			p.Status = "cancelled"
		}
		p.CancelAtEnd = o.CancelAtPeriodEnd
		p.StartedAt = o.StartDate
		if o.CurrentPeriodEnd != nil {
			p.PeriodEnd = *o.CurrentPeriodEnd
		}
		for _, it := range o.Items.Data {
			if p.PeriodEnd == 0 && it.CurrentPeriodEnd != nil {
				p.PeriodEnd = *it.CurrentPeriodEnd
			}
		}
		if p.Status == "cancelled" { // canceled_at is also set by a scheduled cancel, so only read it here
			if o.CanceledAt != nil {
				p.CancelledAt = *o.CanceledAt
			}
			if o.EndedAt != nil {
				p.CancelledAt = minSet(p.CancelledAt, *o.EndedAt)
			}
			if p.CancelledAt == 0 {
				p.CancelledAt = created
			}
		}
	case "invoice.paid", "invoice.payment_failed":
		p.SubID = o.Subscription
		if p.SubID == "" {
			p.SubID = o.Parent.Details.Subscription
		}
		maps := []map[string]string{o.Parent.Details.Metadata, o.SubDetails.Metadata}
		for _, l := range o.Lines.Data {
			p.PeriodEnd = max(p.PeriodEnd, l.Period.End)
			maps = append(maps, l.Metadata)
		}
		p.GiftID, p.GiftTag = giftID(maps...)
		if evType == "invoice.payment_failed" {
			p.Status, p.Failed = "past_due", true
			p.PeriodEnd = 0 // a failed payment never moves the period end
			break
		}
		p.Status = "active"
		if o.AmountPaid > 0 && invIDRe.MatchString(o.ID) {
			in := &instalment{InvoiceID: o.ID, Currency: strings.ToUpper(o.Currency), Reason: o.BillingReason,
				AmountMinor: o.AmountPaid, PaidAt: o.StatusTransitions.PaidAt}
			if in.PaidAt == 0 {
				in.PaidAt = created
			}
			var pi string
			if json.Unmarshal(o.PaymentIntent, &pi) == nil && piIDRe.MatchString(pi) {
				in.PaymentIntent = pi
			}
			p.Inv = in
		}
	default:
		return p, false, nil
	}
	if !subIDRe.MatchString(p.SubID) {
		return subPatch{}, false, nil
	}
	return p, true, nil
}
