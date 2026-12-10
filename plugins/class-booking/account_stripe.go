package main

import (
	"errors"
	"time"
)

// A deleted account must stop billing: its Stripe subscriptions are cancelled
// and its memberships end. When Stripe cannot be reached the membership stays
// as it is and maintain tries again (orphanMembershipsSQL).
const (
	// activeMembershipsSQL lists the memberships still billing for a customer
	// ($1) and orphanMembershipsSQL lists up to five of customers already
	// anonymised. Both list only memberships made in the mode recorded in
	// cb_stripe_state: a key of the other mode gets a 404 for them, which is
	// not "gone", so they wait until the mode matches.
	activeMembershipsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', m.id, 'sub', m.stripe_subscription_id) ORDER BY m.id), '[]'::jsonb)
 FROM cb_memberships m WHERE m.customer_id = $1::bigint AND m.status IN ('active', 'past_due')
   AND (m.stripe_mode IS NULL OR m.stripe_mode = (SELECT mode FROM cb_stripe_state))`
	orphanMembershipsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'sub', x.stripe_subscription_id) ORDER BY x.id), '[]'::jsonb) FROM
 (SELECT m.id, m.stripe_subscription_id FROM cb_memberships m JOIN cb_customers c ON c.id = m.customer_id
   WHERE c.anonymised_at IS NOT NULL AND m.status IN ('active', 'past_due')
     AND (m.stripe_mode IS NULL OR m.stripe_mode = (SELECT mode FROM cb_stripe_state)) ORDER BY m.id LIMIT 5) x`
	endMembershipSQL = `UPDATE cb_memberships SET status = 'cancelled', cancel_at_period_end = false, updated_at = now() WHERE id = $1::bigint AND status <> 'cancelled'`
)

type membershipRef struct {
	ID  int64  `json:"id"`
	Sub string `json:"sub"`
}

// stripeCancelSubscription ends a subscription at once. Stripe refuses one
// that is already gone (a 404), which counts as ended. Any other refusal (a
// revoked key, a restricted key without Subscriptions write) is not.
func stripeCancelSubscription(c stripeConfig, id string, dl deadline) error {
	if !stripeIDRe.MatchString(id) {
		return errProviderRefused
	}
	return stripeCall(c, "DELETE", "/v1/subscriptions/"+id, nil, "", dl, nil)
}

// endMemberships cancels the subscriptions of the listed memberships and marks
// them ended. A provider that is down or out of time leaves the membership for
// the next try; every failure is logged and none is returned.
func endMemberships(c stripeConfig, list []membershipRef, over func() bool, until time.Time) {
	for _, m := range list {
		dl := deadline(until)
		if over() || dl.left() < minCallLeftMS {
			return
		}
		if err := stripeCancelSubscription(c, m.Sub, dl); err != nil {
			logStep("end subscription", err)
			if !errors.Is(err, errProviderMissing) {
				continue
			}
		}
		if err := dbExec(endMembershipSQL, m.ID); err != nil {
			logStep("end membership", err)
		}
	}
}

// endAccountMemberships is the delete flow's part: it fails open.
func endAccountMemberships(customerID int64) {
	c, err := loadStripeConfig()
	if err != nil {
		logStep("delete stripe", err)
		return
	}
	var list []membershipRef
	if err := dbJSON(activeMembershipsSQL, &list, customerID); err != nil {
		logStep("delete memberships", err)
		return
	}
	if len(list) == 0 {
		return
	}
	until := now().Add(6 * time.Second)
	if !c.ready() {
		logStep("end subscription", errProviderRefused)
		return
	}
	endMemberships(c, list, func() bool { return !now().Before(until) }, until)
}

// endOrphanMemberships is the maintain step that retries what the delete flow
// could not finish.
func endOrphanMemberships(over func() bool, until time.Time) {
	var list []membershipRef
	if err := dbJSON(orphanMembershipsSQL, &list); err != nil {
		logStep("orphan memberships", err)
		return
	}
	if len(list) == 0 {
		return
	}
	c, err := loadStripeConfig()
	if err != nil || !c.ready() {
		return
	}
	endMemberships(c, list, over, until)
}
