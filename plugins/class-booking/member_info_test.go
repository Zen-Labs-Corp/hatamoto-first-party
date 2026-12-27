package main

import (
	"strings"
	"testing"
)

const (
	infoSentinel  = "MEMBER-INFO-SENTINEL-4K"
	eventSentinel = "EVENT-CODE-SENTINEL-4K"
)

// memberRig is the arrival rig with a plan text and an event code set, a
// customer per state of a plan and a page to read each as.
type memberRig struct {
	*arrivalRig
	active, pastDue, cancelled, ended int64
}

func newMemberRig(t *testing.T) *memberRig {
	t.Helper()
	r := &memberRig{arrivalRig: newArrivalRig(t)}
	r.e.settings = `{"timezone":"UTC","member_event_code":"` + eventSentinel + `","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	plan := func(status, period string) int64 {
		c := addCustomer(t, r.e, true)
		verify(t, r.e, c)
		ms := planOf(t, r.e, c, 4, 240, 0, status)
		seed(t, r.e, `UPDATE cb_memberships SET current_period_end = `+period+` WHERE id = $1`, ms)
		seed(t, r.e, `UPDATE cb_products SET member_info = $2 WHERE id = (SELECT product_id FROM cb_memberships WHERE id = $1)`, ms, infoSentinel+"\nWifi: studio")
		seed(t, r.e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) SELECT product_id, 'day', 6 FROM cb_memberships WHERE id = $1`, ms)
		seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
			SELECT $1, 'day', d, r, max(id), now() + interval '20 days' FROM cb_purchases, (VALUES (6, 'purchase'), (-2, 'booking')) v(d, r) WHERE membership_id = $2 GROUP BY d, r`, c, ms)
		return c
	}
	r.active = plan("active", "now() + interval '20 days'")
	r.pastDue = plan("past_due", "now() + interval '20 days'")
	r.cancelled = plan("cancelled", "now() + interval '20 days'")
	r.ended = plan("active", "now() - interval '1 day'")
	return r
}

func hasNeither(t *testing.T, what, got string) {
	t.Helper()
	for _, s := range []string{infoSentinel, eventSentinel, "Wifi: studio"} {
		if strings.Contains(got, s) {
			t.Errorf("%s carries %q", what, s)
		}
	}
}

func TestMemberInfoShownToActiveOwner(t *testing.T) {
	r := newMemberRig(t)
	seed(t, r.e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	seed(t, r.e, `UPDATE cb_customers SET stripe_customer_id = 'cus_member1', stripe_customer_mode = 'test' WHERE id = $1`, r.active)
	got := r.page(t, "/account", nil, signedIn(t, r.e, r.active).cookie)
	for _, want := range []string{infoSentinel, "Wifi: studio", eventSentinel, "Members' event code", "Member info", `class="cb-allowance"`,
		"Room hours left in", "4 of 4", "Desk days left", "4 of 6", "Change or cancel", "Receipts and invoices"} {
		if !strings.Contains(got, want) && !strings.Contains(got, strings.ReplaceAll(want, "'", "&#39;")) {
			t.Errorf("account lacks %q", want)
		}
	}
}

func TestMemberInfoAbsentWithoutAnActivePlan(t *testing.T) {
	r := newMemberRig(t)
	for name, id := range map[string]int64{"past due": r.pastDue, "cancelled": r.cancelled, "period ended": r.ended, "no plan": r.c, "another customer": r.other} {
		hasNeither(t, name+" /account", r.page(t, "/account", nil, signedIn(t, r.e, id).cookie))
		if res := getData(t, signedIn(t, r.e, id).cookie); res.Status == 200 {
			hasNeither(t, name+" /account/data", res.Body)
		}
	}
	hasNeither(t, "anonymous /account", r.page(t, "/account", nil, ""))
}

// The owner's own text is not customer data and not public: no other page, no
// export, no function, no calendar file carries it, even for the active member.
func TestMemberInfoNowhereElse(t *testing.T) {
	r := newMemberRig(t)
	for _, cookie := range []string{"", signedIn(t, r.e, r.active).cookie} {
		for _, tc := range []struct {
			path string
			q    map[string]string
		}{
			{"/pricing", nil}, {"/", nil}, {"/schedule", nil}, {"/day-pass", nil}, {"/meeting-rooms", nil},
			{"/book", map[string]string{"step": "days", "dates": r.d.dates[0]}},
			{"/book", map[string]string{"step": "details", "hold": r.hold}},
			{"/book", map[string]string{"step": "booked", "hold": r.hold}},
		} {
			hasNeither(t, tc.path+" "+tc.q["step"], r.page(t, tc.path, tc.q, cookie))
		}
	}
	if res := getData(t, signedIn(t, r.e, r.active).cookie); res.Status != 200 {
		t.Fatalf("data export %d", res.Status)
	} else {
		hasNeither(t, "/account/data of the active member", res.Body)
	}
	for _, name := range []string{"from_price", "day_pass_price", "room_from_price"} {
		out, err := guestFunc(name, `[]`)
		if err != nil {
			continue
		}
		hasNeither(t, name, out)
	}
	hasNeither(t, "ics", r.icsBody(t, r.ics).Body)
}
