package main

import (
	"errors"
	"net/url"
	"strconv"
	"time"
)

// A live per-person subscription bills the people on the membership: adding
// or removing a person moves the Stripe quantity to the count the plugin
// holds (the plugin is the source of the count; changes made in the billing
// portal are not read back).

// errLastPerson: a live per-person plan cannot go down to nobody.
var errLastPerson = errors.New("a per-person plan keeps at least one person")

// sqlSubscriptionOf is the Stripe subscription id a member holds, or "".
// Argument: 1 member.
const sqlSubscriptionOf = `SELECT coalesce((SELECT jsonb_build_object('id', coalesce(stripe_subscription_id, '')) FROM members WHERE id = $1::bigint), '{}'::jsonb)`

// reconcileQuantity moves a household plan that has just become live to the
// people now on the membership: Checkout billed the count of the moment it was
// created, and people may have been added or removed since.
func reconcileQuantity(memberID int64) error {
	s, err := loadSettings()
	if err != nil {
		return err
	}
	people, err := peopleOf(memberID)
	if err != nil || len(people) == 0 {
		return err
	}
	return syncQuantity(memberID, s, len(people), 0)
}

// syncQuantity sets the Stripe quantity of the member's live per-person
// subscription to n people. Nothing happens for a plan that is not live, a
// family or single tier, or a plan without a subscription of its own. Adding
// is keyed by the person, so a retry is a no-op at Stripe.
func syncQuantity(memberID int64, s settings, n int, personID int64) error {
	plan, err := planOf(memberID)
	if err != nil {
		return err
	}
	if plan.Tier == "" || !liveSubscription(plan, now(), s.graceDays()) {
		return nil
	}
	t, err := tierBySlug(plan.Tier)
	if err != nil {
		return err
	}
	if t == nil || t.Pricing != pricingPerson {
		return nil
	}
	if n < 1 {
		return errLastPerson
	}
	var sub struct {
		ID string `json:"id"`
	}
	if err := dbJSON(sqlSubscriptionOf, &sub, memberID); err != nil {
		return err
	}
	if !stripeIDRe.MatchString(sub.ID) {
		return nil
	}
	dl := newDeadline(5 * time.Second)
	var cur struct {
		Items struct {
			Data []struct {
				ID       string `json:"id"`
				Quantity int    `json:"quantity"`
			} `json:"data"`
		} `json:"items"`
	}
	if err := stripeCall(s, "GET", "/v1/subscriptions/"+sub.ID, nil, "", dl, &cur); err != nil {
		return err
	}
	if len(cur.Items.Data) == 0 || !stripeIDRe.MatchString(cur.Items.Data[0].ID) {
		return errProviderBadAnswer
	}
	if cur.Items.Data[0].Quantity == n {
		return nil
	}
	f := url.Values{
		"items[0][id]":       {cur.Items.Data[0].ID},
		"items[0][quantity]": {strconv.Itoa(n)},
		"proration_behavior": {"create_prorations"},
	}
	return stripeCall(s, "POST", "/v1/subscriptions/"+sub.ID, f, idemKey("qty", sub.ID, strconv.Itoa(n), strconv.FormatInt(personID, 10)), dl, nil)
}
