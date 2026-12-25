package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// cusRe is a Stripe customer id as the import accepts it, before it is put in a URL path.
var cusRe = regexp.MustCompile(`^cus_[A-Za-z0-9]{1,250}$`)

// stagedRow is the part of a staged paid row the reconcile reads.
type stagedRow struct {
	Chunk          int    `json:"chunk"`
	Line           int    `json:"line"`
	Email          string `json:"email"`
	StripeCustomer string `json:"stripe_customer"`
	Outcome        string `json:"outcome"` // existing_paid for the paid row of an existing member, else empty
}

// priceTier is one current Stripe price of a tier.
type priceTier struct{ Slug, PriceID, Interval string }

// priceTiers lists the current price ids of the tiers, archived ones included:
// a reprice forgets the old id, so only the current ones can match (D21).
func priceTiers(tiers []tier) []priceTier {
	var out []priceTier
	for _, t := range tiers {
		if t.MonthlyPriceID != "" {
			out = append(out, priceTier{t.Slug, t.MonthlyPriceID, "month"})
		}
		if t.QuarterlyPriceID != "" {
			out = append(out, priceTier{t.Slug, t.QuarterlyPriceID, intervalQuarter})
		}
		if t.AnnualPriceID != "" {
			out = append(out, priceTier{t.Slug, t.AnnualPriceID, "year"})
		}
	}
	return out
}

// hasTier reports whether a tier has the slug; an archived one counts (D21).
func hasTier(tiers []tier, slug string) bool {
	for _, t := range tiers {
		if t.Slug == slug {
			return true
		}
	}
	return false
}

// listedSub is a subscription of the list answer.
type listedSub struct {
	subscriptionObject
	Created int64 `json:"created"`
}

// stripeResult is what the dry run stores for a paid row.
type stripeResult struct {
	Outcome, Reason                          string // paid_found or paid_missing
	Tier, PriceID, SubID, CustomerID, Status string
	Interval                                 string
	CancelAtEnd                              bool
	PeriodEnd                                *time.Time
	CheckedAt                                time.Time
}

type customerAnswer struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Deleted bool   `json:"deleted"`
}

type customerList struct {
	Data []customerAnswer `json:"data"`
}

type subscriptionList struct {
	Data []listedSub `json:"data"`
}

// searchQuote escapes an address for a Stripe search string in single quotes.
func searchQuote(email string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(email)
}

func missing(reason string) stripeResult {
	return stripeResult{Outcome: "paid_missing", Reason: reason}
}

// reconcileRow looks one paid row up in Stripe with GET calls only: its
// customer id, else the address (search, then list), then the customer's
// subscriptions. An error means the provider could not answer in time or at
// all; the caller stops its batch and the row stays unchecked.
func reconcileRow(s settings, rec stagedRow, prices []priceTier, defTier string, dl deadline) (stripeResult, error) {
	var customers []string
	if cusRe.MatchString(rec.StripeCustomer) {
		var c customerAnswer
		st, err := stripeGet(s, "/v1/customers/"+rec.StripeCustomer, nil, dl, &c)
		if err != nil {
			return stripeResult{}, err
		}
		// An id from the file is only trusted for the address it belongs to: a shifted column or an
		// id from another account must not hand its subscription to this row.
		if mail, ok := normEmail(c.Email); st == http.StatusOK && !c.Deleted && c.ID == rec.StripeCustomer && ok && mail == rec.Email {
			customers = append(customers, c.ID)
		}
	}
	if len(customers) == 0 {
		found, err := findByEmail(s, rec.Email, dl)
		if err != nil {
			return stripeResult{}, err
		}
		customers = found
	}
	if len(customers) == 0 {
		return missing("not found in Stripe"), nil
	}
	for _, id := range customers {
		sub, ok, err := pickSubscription(s, id, dl)
		if err != nil {
			return stripeResult{}, err
		}
		if ok {
			return resultOf(id, sub, prices, defTier), nil
		}
	}
	return missing("no subscription"), nil
}

// findByEmail returns up to three customer ids for an address: the search
// first, the list as the fallback for customers the search has not indexed yet.
func findByEmail(s settings, email string, dl deadline) ([]string, error) {
	var list customerList
	q := url.Values{"query": {"email:'" + searchQuote(email) + "'"}, "limit": {"3"}}
	if _, err := stripeGet(s, "/v1/customers/search", q, dl, &list); err != nil {
		return nil, err
	}
	if len(list.Data) == 0 {
		q = url.Values{"email": {email}, "limit": {"3"}}
		if _, err := stripeGet(s, "/v1/customers", q, dl, &list); err != nil {
			return nil, err
		}
	}
	var ids []string
	for _, c := range list.Data {
		if cusRe.MatchString(c.ID) && !c.Deleted {
			ids = append(ids, c.ID)
		}
	}
	return ids, nil
}

// pickSubscription reads a customer's subscriptions and picks one: a live one
// (active, trialing, past due) if there is any, else the newest.
func pickSubscription(s settings, customer string, dl deadline) (listedSub, bool, error) {
	var list subscriptionList
	q := url.Values{"customer": {customer}, "status": {"all"}, "limit": {"10"}}
	if _, err := stripeGet(s, "/v1/subscriptions", q, dl, &list); err != nil {
		return listedSub{}, false, err
	}
	var best *listedSub
	for i := range list.Data {
		c := &list.Data[i]
		if c.ID == "" || !stripeIDRe.MatchString(c.ID) {
			continue
		}
		if best == nil || liveStatus(c.Status) && !liveStatus(best.Status) ||
			liveStatus(c.Status) == liveStatus(best.Status) && c.Created > best.Created {
			best = c
		}
	}
	if best == nil {
		return listedSub{}, false, nil
	}
	return *best, true, nil
}

func liveStatus(s string) bool { return s == "active" || s == "trialing" || s == "past_due" }

// resultOf turns a subscription into the stored result. The time is read now:
// commit writes it as plan_event_at, so any later Stripe event applies.
func resultOf(customer string, sub listedSub, prices []priceTier, defTier string) stripeResult {
	checked := now()
	if !planStatuses[sub.Status] {
		return missing("subscription state not understood")
	}
	r := stripeResult{Outcome: "paid_found", CustomerID: customer, SubID: sub.ID, Status: sub.Status, CheckedAt: checked}
	if sub.CancelAtPeriodEnd != nil {
		r.CancelAtEnd = *sub.CancelAtPeriodEnd
	}
	end := sub.CurrentPeriodEnd
	if len(sub.Items.Data) > 0 {
		item := sub.Items.Data[0]
		if end == nil {
			end = item.CurrentPeriodEnd
		}
		r.PriceID = item.Price.ID
		r.Interval = planInterval(item.Price.Recurring.Interval, item.Price.Recurring.IntervalCount)
	}
	if end != nil {
		t := time.Unix(*end, 0).UTC()
		r.PeriodEnd = &t
	}
	for _, p := range prices {
		if p.PriceID == r.PriceID && r.PriceID != "" {
			r.Tier = p.Slug
			if r.Interval == "" || p.Interval == intervalQuarter {
				r.Interval = p.Interval
			}
			break
		}
	}
	if r.Tier == "" {
		if defTier == "" {
			return missing("price not mapped")
		}
		r.Tier, r.Reason = defTier, "price not mapped: default tier"
	}
	switch sub.Status {
	case "canceled", "past_due", "unpaid", "incomplete", "incomplete_expired":
		r.Reason = joinReason(r.Reason, "stripe state "+sub.Status)
	}
	return r
}
