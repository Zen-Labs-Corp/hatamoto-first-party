package main

import (
	"testing"
	"time"
)

// payMembership makes a paid membership purchase the way a Checkout grant
// does and returns the purchase, the membership and the subscription id.
func payMembership(t *testing.T, e *pgEnvT, session, cust int64) (int64, string) {
	t.Helper()
	plan := seedSyncedProduct(t, e, "membership", 11900)
	res, cs := startPaid(t, e, plan, cust, session)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, Subscription: "sub_pg1", Invoice: "in_first"})
	return res.PurchaseID, "sub_pg1"
}

func mustInvoicePaid(t *testing.T, id, sub string, end int64) string {
	t.Helper()
	out, err := applyInvoicePaid(invoiceInfo{ID: id, Subscription: sub, AmountPaid: 11900, Currency: "eur", PeriodEnd: end}, 1800000000)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPGInvoicePaidRenews(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	if out := mustInvoicePaid(t, "in_second", "sub_pg1", end); out != "renewed" {
		t.Fatalf("%q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE stripe_subscription_id = 'sub_pg1' AND status = 'active' AND current_period_end = to_timestamp($1)`, end); n != 1 {
		t.Error("period end not the invoice's")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE stripe_invoice_id = 'in_second' AND status = 'paid' AND amount_cents = 11900 AND currency = 'EUR' AND membership_id IS NOT NULL AND method = 'stripe'`); n != 1 {
		t.Error("no purchase for the invoice")
	}
	// an older invoice never moves the end back
	mustInvoicePaid(t, "in_old", "sub_pg1", end-86400)
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE current_period_end = to_timestamp($1)`, end); n != 1 {
		t.Error("the period end moved back")
	}
}

func TestPGInvoicePaidFirstInvoiceNoDouble(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	before := count(t, e, `SELECT count(*) FROM cb_purchases`)
	if out := mustInvoicePaid(t, "in_first", "sub_pg1", time.Now().Add(30*24*time.Hour).Unix()); out != "known" {
		t.Errorf("%q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != before {
		t.Errorf("%d purchases, want %d", n, before)
	}
}

func TestPGInvoicePaidTwice(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	mustInvoicePaid(t, "in_second", "sub_pg1", end)
	if out := mustInvoicePaid(t, "in_second", "sub_pg1", end); out != "known" {
		t.Errorf("%q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE stripe_invoice_id = 'in_second'`); n != 1 {
		t.Errorf("%d rows", n)
	}
}

func TestPGInvoiceFailedPastDue(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	for i, want := range []string{"past_due", "known"} {
		if out, err := applyInvoiceFailed(invoiceInfo{ID: "in_f", Subscription: "sub_pg1"}); err != nil || out != want {
			t.Errorf("failure %d: %q %v", i, out, err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'past_due'`); n != 1 {
		t.Error("not past due")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'membership_failed'`); n != 1 {
		t.Errorf("%d membership_failed rows, want 1", n)
	}
}

func TestPGPaidClearsPastDue(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	if _, err := applyInvoiceFailed(invoiceInfo{ID: "in_f", Subscription: "sub_pg1"}); err != nil {
		t.Fatal(err)
	}
	mustInvoicePaid(t, "in_second", "sub_pg1", time.Now().Add(30*24*time.Hour).Unix())
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'active'`); n != 1 {
		t.Error("a paid invoice did not clear past_due")
	}
	// a cancelled membership stays cancelled
	seed(t, e, `UPDATE cb_memberships SET status = 'cancelled'`)
	mustInvoicePaid(t, "in_third", "sub_pg1", time.Now().Add(60*24*time.Hour).Unix())
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'cancelled'`); n != 1 {
		t.Error("a paid invoice revived a cancelled membership")
	}
}

func TestPGSubscriptionUpdatedOrder(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	newer := subscriptionInfo{ID: "sub_pg1", Status: "past_due", PeriodEnd: end, CancelAtPeriodEnd: true}
	if out, err := applySubscription(newer, 2000, false); err != nil || out != "applied" {
		t.Fatalf("newer: %q %v", out, err)
	}
	older := subscriptionInfo{ID: "sub_pg1", Status: "active", PeriodEnd: end + 999999}
	if out, err := applySubscription(older, 1000, false); err != nil || out != "stale" {
		t.Fatalf("older: %q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'past_due' AND cancel_at_period_end AND current_period_end = to_timestamp($1)`, end); n != 1 {
		t.Error("the older event changed the membership")
	}
}

func TestPGSubscriptionDeleted(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	ended := time.Now().Add(-time.Hour).Unix()
	in := subscriptionInfo{ID: "sub_pg1", Status: "canceled", PeriodEnd: end, EndedAt: ended}
	if out, err := applySubscription(in, 3000, true); err != nil || out != "applied" {
		t.Fatalf("%q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'cancelled' AND current_period_end = to_timestamp($1)`, ended); n != 1 {
		t.Error("not cancelled at ended_at")
	}
}

func TestPGMembershipLimitAtBooking(t *testing.T) {
	e := openPG(t)
	bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedMembership(t, e, c, 2, "week", "all")
	seedCredits(t, e, c, 1, "", "all")
	// four days of one UTC week, two to three weeks ahead, and the Monday after
	week := time.Now().UTC().Add(14 * 24 * time.Hour)
	week = time.Date(week.Year(), week.Month(), week.Day()-int(week.Weekday()+6)%7, 12, 0, 0, 0, time.UTC)
	day := func(n int) int64 { return seedSession(t, e, "c1", 5, week.AddDate(0, 0, n)) }
	s1, s2, s3, s4, s5, next := day(0), day(1), day(2), day(3), day(4), day(7)
	want := []struct {
		session int64
		desk    bool
		reason  string
		source  string
	}{{s1, true, "booked", "membership"}, {s2, true, "booked", "membership"}, {s3, true, "booked", "credit"},
		{s4, true, "booked", "desk"}, {s5, false, "no_payment", ""}, {next, false, "booked", "membership"}}
	for i, w := range want {
		a := args(w.session, c)
		a.AllowDesk = w.desk
		if res := mustBook(t, a); res.Reason != w.reason || res.Source != w.source {
			t.Errorf("booking %d: %+v, want %s %s", i+1, res, w.reason, w.source)
		}
	}
}

func TestPGPastDueNotUsable(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedMembership(t, e, c, 0, "", "all")
	seed(t, e, `UPDATE cb_memberships SET status = 'past_due'`)
	a := args(s, c)
	a.AllowDesk = false
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Errorf("%+v", res)
	}
	seedCredits(t, e, c, 1, "", "all")
	if res := mustBook(t, a); res.Reason != "booked" || res.Source != "credit" {
		t.Errorf("%+v", res)
	}
}

func TestPGStudioCancelledNotCounted(t *testing.T) {
	e := openPG(t)
	bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	m := seedMembership(t, e, c, 1, "week", "all")
	week := time.Now().UTC().Add(14 * 24 * time.Hour)
	start := time.Date(week.Year(), week.Month(), week.Day()-int(week.Weekday()+6)%7, 12, 0, 0, 0, time.UTC)
	first, second := seedSession(t, e, "c1", 5, start), seedSession(t, e, "c1", 5, start.AddDate(0, 0, 1))
	if res := mustBook(t, args(first, c)); res.Reason != "booked" || res.Source != "membership" {
		t.Fatalf("%+v", res)
	}
	a := args(second, c)
	a.AllowDesk = false
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Fatalf("the limit of 1 was not reached: %+v", res)
	}
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled_by_studio' WHERE membership_id = $1`, m)
	if res := mustBook(t, a); res.Reason != "booked" || res.Source != "membership" {
		t.Errorf("a class the studio cancelled still counts: %+v", res)
	}
}

// A payment_failed delivered after its invoice was paid must not lock the
// member out.
func TestPGInvoiceFailedAfterPaidIgnored(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	payMembership(t, e, s, c)
	mustInvoicePaid(t, "in_retry", "sub_pg1", time.Now().Add(30*24*time.Hour).Unix())
	if out, err := applyInvoiceFailed(invoiceInfo{ID: "in_retry", Subscription: "sub_pg1"}); err != nil || out != "known" {
		t.Errorf("late failure: %q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'active'`); n != 1 {
		t.Error("a late failure of a paid invoice made the membership past due")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'membership_failed'`); n != 0 {
		t.Error("a failed-payment mail went out")
	}
	if out, err := applyInvoiceFailed(invoiceInfo{ID: "in_next", Subscription: "sub_pg1"}); err != nil || out != "past_due" {
		t.Errorf("a failure of another invoice: %q %v", out, err)
	}
}
