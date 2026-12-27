package main

import (
	"strings"
	"testing"
)

const payMembershipAccount = `{"membership":{"name":"Sample Plan","renews":"2027-01-01T00:00:00Z","price_cents":11900,"currency":"EUR","unlimited":true,"period":"month","classes_left":null,
 "status":%q,"cancel_at_period_end":%v,"portal":%v},"credits":0,"upcoming":[],"past":[],"waitlist":[],"receipts":%s}`

func accountRig(t *testing.T, stripe bool, status string, cancel, portal bool, receipts string) map[string]any {
	t.Helper()
	r := newPortalRig(t, true, stripe)
	r.account = strings.NewReplacer("%q", `"`+status+`"`, "%v", "false", "%s", receipts).Replace(payMembershipAccount)
	r.account = strings.Replace(r.account, `"cancel_at_period_end":false`, `"cancel_at_period_end":`+boolText(cancel), 1)
	r.account = strings.Replace(r.account, `"portal":false`, `"portal":`+boolText(portal), 1)
	c, _ := r.render(t, "/account", nil)
	return c
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func TestAccountShowsManageLink(t *testing.T) {
	c := accountRig(t, true, "active", false, true, `[]`)
	if c["manage_href"] != "/p/class-booking/portal" {
		t.Errorf("manage_href %v", c["manage_href"])
	}
	out := renderSection(t, "class_account", c)
	if !strings.Contains(out, `<a href="/p/class-booking/portal">Manage membership</a>`) {
		t.Errorf("no link:\n%s", out)
	}
	if c["membership"] != "Membership Sample Plan   Renews 1 Jan, EUR 119" {
		t.Errorf("membership %v", c["membership"])
	}
	// no Stripe customer: no link
	if c := accountRig(t, true, "active", false, false, `[]`); c["manage_href"] != nil {
		t.Error("a link without a Stripe customer")
	}
}

func TestAccountNoLinkWhenUnconfigured(t *testing.T) {
	r := newPortalRig(t, true, false)
	r.account = strings.Replace(strings.Replace(payMembershipAccount, "%q", `"active"`, 1), "%v", "true", 2)
	r.account = strings.Replace(r.account, "%s", "[]", 1)
	c, _ := r.render(t, "/account", nil)
	if c["manage_href"] != nil || len(r.logs) != 0 {
		t.Errorf("manage_href %v, logs %v", c["manage_href"], r.logs)
	}
}

func TestAccountPastDueText(t *testing.T) {
	c := accountRig(t, true, "past_due", false, true, `[]`)
	if c["membership_status"] != "Payment failed: update your card" {
		t.Errorf("status %v", c["membership_status"])
	}
	if c := accountRig(t, true, "active", false, true, `[]`); c["membership_status"] != nil {
		t.Error("a status text on an active membership")
	}
	c = accountRig(t, true, "active", true, true, `[]`)
	if c["membership"] != "Membership Sample Plan   Ends 1 Jan" {
		t.Errorf("membership %v", c["membership"])
	}
}

func TestAccountReceipts(t *testing.T) {
	c := accountRig(t, true, "active", false, false, `[{"id":9,"paid_at":"2026-12-08T10:00:00Z","name":"Sample Pack","amount_cents":10000,"currency":"EUR"},{"id":8,"paid_at":"2026-11-01T10:00:00Z","name":"Sample Drop-in","amount_cents":2250,"currency":"EUR"}]`)
	rows := c["receipts"].([]map[string]any)
	if len(rows) != 2 || rows[0]["product"] != "Sample Pack" || rows[0]["amount"] != "EUR 100.00" || rows[0]["when"] != "8 Dec 2026" || rows[1]["amount"] != "EUR 22.50" {
		t.Fatalf("receipts %v", rows)
	}
	out := renderSection(t, "class_account", c)
	for _, w := range []string{"<h3>Receipts</h3>", "Sample Pack", "EUR 100.00", "8 Dec 2026"} {
		if !strings.Contains(out, w) {
			t.Errorf("section lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "cs_") || strings.Contains(out, ">9<") {
		t.Error("an id in the section")
	}
	if out := renderSection(t, "class_account", accountRig(t, true, "active", false, false, `[]`)); strings.Contains(out, "Receipts") {
		t.Error("a Receipts heading without receipts")
	}
}

func TestAccountSQLOwnRowsOnly(t *testing.T) {
	assertGuardWords(t, accountViewSQL)
	if !strings.Contains(accountViewSQL, "pu.customer_id = $1::bigint") {
		t.Error("the receipts are not limited to the customer")
	}
}

func TestPGAccountViewPay(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	other := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, other, s)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs}) // somebody else's receipt
	plan := seedSyncedProduct(t, e, "membership", 11900)
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	res, cs = startPaid(t, e, plan, c, seedSession(t, e, "c2", 5, now().AddDate(0, 0, 4)))
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, Customer: "cus_acct1", Subscription: "sub_acct1", Invoice: "in_acct1"})
	if _, err := applyInvoiceFailed(invoiceInfo{ID: "in_f", Subscription: "sub_acct1"}); err != nil {
		t.Fatal(err)
	}
	var v accountView
	if err := dbJSON(accountViewSQL, &v, c, "UTC"); err != nil {
		t.Fatal(err)
	}
	if v.Membership == nil || v.Membership.Status != "past_due" || !v.Membership.Portal || v.Membership.CancelAtEnd {
		t.Errorf("membership %+v", v.Membership)
	}
	if len(v.Receipts) != 1 || v.Receipts[0].AmountCents != 11900 || v.Receipts[0].Name == "" {
		t.Errorf("receipts %+v", v.Receipts)
	}
}

// A plan with grants prints what is left; a studio membership without grants
// prints as it did, with its one manage link.
func TestAccountBalanceLines(t *testing.T) {
	plan := func(allowance, info string) string {
		return `{"membership":{"name":"Flex","renews":"2027-01-02T00:00:00Z","price_cents":12000,"currency":"EUR","unlimited":true,"period":"month","classes_left":null,
 "status":"active","cancel_at_period_end":false,"portal":true,"active":true,"allowance":` + allowance + `,"member_info":` + info + `},"credits":0,"upcoming":[],"past":[],"waitlist":[],"receipts":[]}`
	}
	r := newPortalRig(t, true, true)
	r.account = plan(`[{"kind":"day","unlimited":false,"units_left":4,"units_of":6,"expires_at":"2027-01-02T00:00:00Z"},{"kind":"hour","unlimited":false,"units_left":60,"units_of":240,"expires_at":"2027-01-02T00:00:00Z"}]`, `"Door code 1234"`)
	c, _ := r.render(t, "/account", nil)
	out := renderSection(t, "class_account", c)
	for _, want := range []string{`class="cb-allowance"`, "Room hours left in December", "1 of 4", "Desk days left", "4 of 6", "Door code 1234", "Change or cancel", "Receipts and invoices"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Index(out, "Room hours left") > strings.Index(out, "Desk days left") {
		t.Error("room hours come after desk days")
	}
	if strings.Contains(out, "Manage membership") {
		t.Error("the plan block and the old link both offer the portal")
	}
	r = newPortalRig(t, true, true)
	r.account = plan(`[{"kind":"day","unlimited":true,"units_left":0,"units_of":0,"expires_at":null}]`, `null`)
	c, _ = r.render(t, "/account", nil)
	if out := renderSection(t, "class_account", c); !strings.Contains(out, "Unlimited desk days") {
		t.Errorf("no unlimited line in\n%s", out)
	}
	r = newPortalRig(t, true, true)
	r.account = plan(`[]`, `null`)
	c, _ = r.render(t, "/account", nil)
	out = renderSection(t, "class_account", c)
	if strings.Contains(out, "cb-allowance") || !strings.Contains(out, `<a href="/p/class-booking/portal">Manage membership</a>`) {
		t.Errorf("a membership without grants changed:\n%s", out)
	}
}
