package main

import (
	"encoding/json"
	"strings"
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
}

// planStatuses are the subscription states the members table accepts.
var planStatuses = map[string]bool{
	"trialing": true, "active": true, "past_due": true, "canceled": true,
	"unpaid": true, "incomplete": true, "incomplete_expired": true, "paused": true,
}

type metadata struct {
	Tier     string `json:"hm_tier"`
	Interval string `json:"hm_interval"`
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
}

type subscriptionObject struct {
	ID                string   `json:"id"`
	Customer          string   `json:"customer"`
	Status            string   `json:"status"`
	CancelAtPeriodEnd *bool    `json:"cancel_at_period_end"`
	CurrentPeriodEnd  *int64   `json:"current_period_end"`
	EndedAt           *int64   `json:"ended_at"`
	Metadata          metadata `json:"metadata"`
	Items             struct {
		Data []struct {
			CurrentPeriodEnd *int64 `json:"current_period_end"`
			Price            struct {
				ID        string `json:"id"`
				Recurring struct {
					Interval string `json:"interval"`
				} `json:"recurring"`
			} `json:"price"`
		} `json:"data"`
	} `json:"items"`
}

type invoiceObject struct {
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
		p.Tier, p.Interval = tier, o.Metadata.Interval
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
		p.SubscriptionID, p.CustomerID, p.Tier, p.Status = o.ID, o.Customer, tier, o.Status
		p.CancelAtEnd = o.CancelAtPeriodEnd
		p.PeriodEnd = o.CurrentPeriodEnd
		if len(o.Items.Data) > 0 {
			if p.PeriodEnd == nil {
				p.PeriodEnd = o.Items.Data[0].CurrentPeriodEnd
			}
			p.Interval = o.Items.Data[0].Price.Recurring.Interval
			p.PriceID = o.Items.Data[0].Price.ID
		}
		if ev.Type == "customer.subscription.deleted" {
			p.Status = "canceled"
			if o.EndedAt != nil && (p.PeriodEnd == nil || *o.EndedAt < *p.PeriodEnd) {
				p.PeriodEnd = o.EndedAt
			}
		}
		return p, true, nil

	case "invoice.paid", "invoice.payment_failed":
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
		if ev.Type == "invoice.payment_failed" {
			p.PastDue = true // a failed payment never moves the period end
			return p, true, nil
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
		_, _, err := applyCheckoutCompleted(p)
		return err
	case "invoice.paid", "invoice.payment_failed":
		return applyInvoice(p)
	}
	return applySubscription(p)
}
