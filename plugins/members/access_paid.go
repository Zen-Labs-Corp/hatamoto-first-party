package main

import (
	"slices"
	"time"

	"hatamoto.dev/sdk"
)

// holdsPaid reports whether the plan grants paid access at now, and the tier
// slugs it grants. Access never depends on a call to Stripe: it is decided
// from the plan columns the webhook keeps.
//
//   - trialing and active subscriptions grant their tier;
//   - past due keeps access for graceDays after the plan entered past due (the period
//     end is no help: Stripe has already moved it to the end of the unpaid period);
//   - canceled keeps access until the period end;
//   - a subscription with an unpaid invoice (InvoiceDueAt) grants nothing once
//     the due date plus graceDays has passed, whatever its status says;
//   - a comp grants its tier until its end date, or without end when it has
//     none; a comp with no tier grants paid but no tier slug.
func holdsPaid(p planState, at time.Time, graceDays int) (paid bool, tiers []string) {
	grant := func(slug string) {
		paid = true
		if slug != "" && !slices.Contains(tiers, slug) {
			tiers = append(tiers, slug)
		}
	}
	if p.InvoiceDueAt == nil || at.Before(p.InvoiceDueAt.UTC().AddDate(0, 0, graceDays)) {
		switch p.Status {
		case "trialing", "active":
			grant(p.Tier)
		case "past_due":
			if p.PastDueSince != nil && at.Before(p.PastDueSince.AddDate(0, 0, graceDays)) {
				grant(p.Tier)
			}
		case "canceled":
			if p.PeriodEnd != nil && at.Before(*p.PeriodEnd) {
				grant(p.Tier)
			}
		}
	}
	if (p.CompUntil != nil && at.Before(*p.CompUntil)) || (p.CompTier != "" && p.CompUntil == nil) {
		grant(p.CompTier)
	}
	return paid, tiers
}

// grantedTiers is the tier slugs the member holds at now.
func grantedTiers(p planState, at time.Time, graceDays int) []string {
	_, tiers := holdsPaid(p, at, graceDays)
	return tiers
}

// paidGrant answers a paid or tiers requirement from the plan; any other level
// is not decided here.
func paidGrant(p planState, level string, want []string, at time.Time, graceDays int) bool {
	paid, tiers := holdsPaid(p, at, graceDays)
	switch level {
	case sdk.AccessPaid:
		return paid
	case sdk.AccessTiers:
		for _, slug := range tiers {
			if slices.Contains(want, slug) {
				return true
			}
		}
	}
	return false
}
