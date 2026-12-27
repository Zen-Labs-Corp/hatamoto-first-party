package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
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

// planPatch is what one event says about a plan. Match says how the member is
// found: "email" (a Checkout session: by client reference or address, created
// when new) or "subscription" (by Stripe's subscription id). Ours is set when
// the object carries this plugin's tier metadata; a subscription event without it
// only updates a member who already holds that subscription.
type planPatch struct {
	Match          string `json:"match"`
	Email          string `json:"email,omitempty"`
	MemberRef      string `json:"member_ref,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	CustomerID     string `json:"customer_id,omitempty"`
	SubscriptionID string `json:"subscription_id,omitempty"`
	Tier           string `json:"tier,omitempty"`
	Interval       string `json:"interval,omitempty"`
	PriceID        string `json:"price_id,omitempty"` // the subscription's current price: it decides the tier
	Status         string `json:"status,omitempty"`
	PeriodEnd      *int64 `json:"period_end,omitempty"`
	CancelAtEnd    *bool  `json:"cancel_at_period_end,omitempty"`
	ExtendOnly     bool   `json:"extend_only,omitempty"` // invoice.paid: the period end only moves forward
	PastDue        bool   `json:"past_due,omitempty"`    // invoice.payment_failed
	EventAt        int64  `json:"event_at"`
	Ours           bool   `json:"ours"`

	// Collection is "card" or "invoice" from a subscription's collection method.
	Collection string `json:"collection,omitempty"`
	// Invoice is the invoice an invoice event is about; nil when its id,
	// currency or amount is not one the invoices table accepts.
	Invoice *invoicePatch `json:"invoice,omitempty"`
	// Delivery is the member's delivery or pickup choice and address from a
	// Checkout session of a tier that asked for one.
	Delivery *deliveryPatch `json:"delivery,omitempty"`
	// CancelAt is when the subscription of a monthly plan that ends at the
	// tier's renewal date is to stop, as unix seconds (from Checkout metadata).
	CancelAt int64 `json:"cancel_at,omitempty"`
}

// invoicePatch is the part of an invoice the invoices table keeps. Amounts are
// Stripe's minor units. First is the invoice that opened the subscription.
type invoicePatch struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Currency    string `json:"currency"`
	Amount      int64  `json:"amount"`
	DueAt       *int64 `json:"due_at,omitempty"`
	PaidAt      *int64 `json:"paid_at,omitempty"`
	First       bool   `json:"first"`
	SendInvoice bool   `json:"send_invoice"`
}

var (
	invoiceIDRe       = regexp.MustCompile(`^in_[A-Za-z0-9]{1,250}$`)
	invoiceCurrencyRe = regexp.MustCompile(`^[a-z]{3}$`)
	invoiceStatuses   = map[string]bool{"draft": true, "open": true, "paid": true, "uncollectible": true, "void": true}
)

// planStatuses are the subscription states the members table accepts.
var planStatuses = map[string]bool{
	"trialing": true, "active": true, "past_due": true, "canceled": true,
	"unpaid": true, "incomplete": true, "incomplete_expired": true, "paused": true,
}

type metadata struct {
	Tier     string `json:"hm_tier"`
	Interval string `json:"hm_interval"`
	Fulfil   string `json:"hm_fulfil"`
	CancelAt string `json:"hm_cancel_at"`
}

// validInterval is a stored plan interval.
func validInterval(s string) bool { return s == "month" || s == intervalQuarter || s == "year" }

// planInterval is the stored interval of a Stripe recurring price: a month
// price billed every 3 months is a quarter. A count of 0 is an absent one. An
// interval this plugin does not sell gives "", and the stored one is kept.
func planInterval(interval string, count int) string {
	switch {
	case interval == "month" && count == 3:
		return intervalQuarter
	case (interval == "month" || interval == "year") && count <= 1:
		return interval
	}
	return ""
}

// ours is the tier slug of an object this plugin created, or "".
func (m metadata) ours() string {
	if tierSlugRe.MatchString(m.Tier) {
		return m.Tier
	}
	return ""
}

type checkoutObject struct {
	ID              string `json:"id"`
	Mode            string `json:"mode"`
	Customer        string `json:"customer"`
	Subscription    string `json:"subscription"`
	CustomerEmail   string `json:"customer_email"`
	ClientReference string `json:"client_reference_id"`
	PaymentStatus   string `json:"payment_status"`
	Details         struct {
		Email string `json:"email"`
	} `json:"customer_details"`
	Metadata metadata `json:"metadata"`

	// Stripe reports the address under shipping_details, or under
	// collected_information on newer API versions; both are read.
	ShippingDetails *shipping `json:"shipping_details"`
	Collected       struct {
		ShippingDetails *shipping `json:"shipping_details"`
	} `json:"collected_information"`
}

type subscriptionObject struct {
	ID                string   `json:"id"`
	Customer          string   `json:"customer"`
	Status            string   `json:"status"`
	CancelAtPeriodEnd *bool    `json:"cancel_at_period_end"`
	CurrentPeriodEnd  *int64   `json:"current_period_end"`
	EndedAt           *int64   `json:"ended_at"`
	Metadata          metadata `json:"metadata"`
	CollectionMethod  string   `json:"collection_method"`
	Items             struct {
		Data []struct {
			CurrentPeriodEnd *int64 `json:"current_period_end"`
			Price            struct {
				ID        string `json:"id"`
				Recurring struct {
					Interval      string `json:"interval"`
					IntervalCount int    `json:"interval_count"`
				} `json:"recurring"`
			} `json:"price"`
		} `json:"data"`
	} `json:"items"`
}

type invoiceObject struct {
	ID               string `json:"id"`
	Status           string `json:"status"`
	Currency         string `json:"currency"`
	BillingReason    string `json:"billing_reason"`
	CollectionMethod string `json:"collection_method"`
	AmountDue        int64  `json:"amount_due"`
	AmountPaid       int64  `json:"amount_paid"`
	DueDate          *int64 `json:"due_date"`
	Transitions      struct {
		PaidAt *int64 `json:"paid_at"`
	} `json:"status_transitions"`
	Subscription string `json:"subscription"`
	Parent       struct {
		Details struct {
			Subscription string `json:"subscription"`
		} `json:"subscription_details"`
	} `json:"parent"`
	Lines struct {
		Data []struct {
			Period struct {
				End int64 `json:"end"`
			} `json:"period"`
		} `json:"data"`
	} `json:"lines"`
}

// patch is the invoice as the invoices table keeps it, or nil when the id,
// status, currency or amount is not one it accepts.
func (o invoiceObject) patch() *invoicePatch {
	amount := o.AmountDue
	if o.Status == "paid" {
		amount = o.AmountPaid
	}
	if !invoiceIDRe.MatchString(o.ID) || !invoiceStatuses[o.Status] || !invoiceCurrencyRe.MatchString(o.Currency) || amount < 0 {
		return nil
	}
	return &invoicePatch{ID: o.ID, Status: o.Status, Currency: o.Currency, Amount: amount, DueAt: o.DueDate,
		PaidAt: o.Transitions.PaidAt, First: o.BillingReason == "subscription_create", SendInvoice: o.CollectionMethod == "send_invoice"}
}

// mapEvent turns a verified event into a plan patch. It does no I/O. handled
// is false for an event that is not about a plan of this plugin (another type,
// another product on the same Stripe account, an unknown status): the caller
// answers it with a plain "ignored". Stripe's payload shapes differ by API
// version, so the period end is read from the subscription or its first item,
// and an invoice's subscription from the invoice or its parent.
func mapEvent(ev stripeEvent) (p planPatch, handled bool, err error) {
	p.EventAt = ev.Created
	switch ev.Type {
	case "checkout.session.completed":
		var o checkoutObject
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return p, false, err
		}
		tier := o.Metadata.ours()
		if o.Mode != "subscription" || tier == "" {
			return p, false, nil
		}
		email := o.Details.Email
		if email == "" {
			email = o.CustomerEmail
		}
		p.Match, p.Ours = "email", true
		p.Email, p.MemberRef, p.SessionID = strings.ToLower(strings.TrimSpace(email)), o.ClientReference, o.ID
		p.CustomerID, p.SubscriptionID = o.Customer, o.Subscription
		p.Tier = tier
		if validInterval(o.Metadata.Interval) {
			p.Interval = o.Metadata.Interval
		}
		sh := o.Collected.ShippingDetails
		if sh == nil {
			sh = o.ShippingDetails
		}
		p.Delivery = toDelivery(o.Metadata.Fulfil, sh)
		if n, err := strconv.ParseInt(o.Metadata.CancelAt, 10, 64); err == nil && n > 0 {
			p.CancelAt = n
		}
		p.Status = "active"
		if o.PaymentStatus == "no_payment_required" {
			p.Status = "trialing"
		}
		return p, true, nil

	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		var o subscriptionObject
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return p, false, err
		}
		// Without our tier the object is still a plan event, but it applies only
		// to a member who already holds this subscription id (an imported one):
		// Ours stays false, so it is never matched by customer id.
		tier := o.Metadata.ours()
		if o.ID == "" || !planStatuses[o.Status] {
			return p, false, nil
		}
		p.Match, p.Ours = "subscription", tier != ""
		switch o.CollectionMethod {
		case "send_invoice":
			p.Collection = "invoice"
		case "charge_automatically":
			p.Collection = "card"
		}
		p.SubscriptionID, p.CustomerID, p.Tier, p.Status = o.ID, o.Customer, tier, o.Status
		p.CancelAtEnd = o.CancelAtPeriodEnd
		p.PeriodEnd = o.CurrentPeriodEnd
		if len(o.Items.Data) > 0 {
			if p.PeriodEnd == nil {
				p.PeriodEnd = o.Items.Data[0].CurrentPeriodEnd
			}
			rec := o.Items.Data[0].Price.Recurring
			p.Interval = planInterval(rec.Interval, rec.IntervalCount)
			p.PriceID = o.Items.Data[0].Price.ID
		}
		if ev.Type == "customer.subscription.deleted" {
			p.Status = "canceled"
			if o.EndedAt != nil && (p.PeriodEnd == nil || *o.EndedAt < *p.PeriodEnd) {
				p.PeriodEnd = o.EndedAt
			}
		}
		return p, true, nil

	case "invoice.paid", "invoice.payment_failed", "invoice.finalized", "invoice.overdue", "invoice.marked_uncollectible", "invoice.voided":
		var o invoiceObject
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return p, false, err
		}
		p.SubscriptionID = o.Subscription
		if p.SubscriptionID == "" {
			p.SubscriptionID = o.Parent.Details.Subscription
		}
		if p.SubscriptionID == "" {
			return p, false, nil
		}
		p.Match = "subscription"
		p.Invoice = o.patch()
		switch ev.Type {
		case "invoice.payment_failed", "invoice.overdue":
			// A declined attempt on an invoice that is not yet due leaves the
			// subscription active at Stripe; access then ends at the due date
			// plus grace (invoice.overdue and the invoice_due_at gate).
			p.PastDue = ev.Type == "invoice.overdue" || o.CollectionMethod != "send_invoice"
			return p, true, nil // a failed or overdue payment never moves the period end
		case "invoice.finalized", "invoice.marked_uncollectible", "invoice.voided":
			return p, true, nil // recorded only: no period end, no past due
		}
		p.ExtendOnly = true
		var end int64
		for _, l := range o.Lines.Data {
			end = max(end, l.Period.End)
		}
		if end > 0 {
			p.PeriodEnd = &end
		}
		return p, true, nil
	}
	return p, false, nil
}

// applyStripeEvent runs the effect of a mapped patch.
func applyStripeEvent(ev stripeEvent, p planPatch) error {
	switch ev.Type {
	case "checkout.session.completed":
		id, trusted, err := applyCheckoutCompleted(p)
		if err != nil {
			return err
		}
		if p.CancelAt > now().Unix() && p.SubscriptionID != "" {
			// Only a transient failure is retried. A refusal (the plan is
			// already canceled, a key without write access) never succeeds.
			if err := setCancelAt(p.SubscriptionID, p.CancelAt); errors.Is(err, errProviderRefused) {
				logWarn("members: cancel_at refused for " + p.SubscriptionID)
			} else if err != nil {
				return err
			}
		}
		if p.Delivery != nil {
			// Only here, from the signed event, is an address stored; a held
			// claim keeps it until the claim is attached.
			if trusted {
				err = saveMemberDelivery(id, *p.Delivery)
			} else {
				err = saveClaimDelivery(hashHex(p.SessionID), *p.Delivery)
			}
			if err != nil {
				return err
			}
		}
		if !trusted {
			return nil
		}
		// Last, so a refusal never blocks the steps above. A refusal is
		// logged; only a transient failure is retried.
		err = reconcileQuantity(id)
		if errors.Is(err, errProviderRefused) || errors.Is(err, errProviderBadAnswer) {
			logWarn("members: quantity reconcile refused")
			return nil
		}
		return err
	case "invoice.paid", "invoice.payment_failed", "invoice.overdue":
		if err := applyInvoice(p); err != nil {
			return err
		}
		return recordInvoice(p)
	case "invoice.finalized", "invoice.marked_uncollectible", "invoice.voided":
		return recordInvoice(p) // no member effect of its own
	}
	return applySubscription(p)
}

// setCancelAt ends a subscription at at without a final proration. The key
// makes a retried webhook a no-op at Stripe.
func setCancelAt(subscriptionID string, at int64) error {
	if !stripeIDRe.MatchString(subscriptionID) {
		logWarn("members: cancel_at skipped, the subscription id is not valid")
		return nil
	}
	s, err := loadSettings()
	if err != nil {
		return err
	}
	v := strconv.FormatInt(at, 10)
	f := url.Values{"cancel_at": {v}, "proration_behavior": {"none"}}
	return stripeCall(s, "POST", "/v1/subscriptions/"+subscriptionID, f, idemKey("cancel", subscriptionID, v), newDeadline(5*time.Second), nil)
}

// recordInvoice keeps the invoice of an invoice event under the first-access
// policy of the settings.
func recordInvoice(p planPatch) error {
	cfg, err := loadSettings()
	if err != nil {
		return err
	}
	return applyInvoiceRecord(p, cfg.firstAccess())
}
