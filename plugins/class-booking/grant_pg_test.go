package main

import (
	"fmt"
	"testing"
	"time"
)

// startPaid starts a checkout and stores the Stripe session on its purchase,
// as POST /checkout does.
func startPaid(t *testing.T, e *pgEnvT, product, cust, session int64) (checkoutStart, string) {
	t.Helper()
	res := mustStart(t, product, cust, session)
	if res.Reason != "ok" {
		t.Fatalf("start: %+v", res)
	}
	cs := fmt.Sprintf("cs_test_%d", res.PurchaseID)
	seed(t, e, `UPDATE cb_purchases SET stripe_checkout_id = $2, checkout_url = 'https://checkout.stripe.com/c/pay/x', checkout_expires_at = now() + interval '30 minutes' WHERE id = $1`, res.PurchaseID, cs)
	return res, cs
}

// lapse releases a hold the way the tick does.
func lapse(t *testing.T, e *pgEnvT, booking int64) {
	t.Helper()
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), hold_expires_at = now() - interval '1 minute' WHERE id = $1`, booking)
}

func mustGrant(t *testing.T, in grantIn) grantOut {
	t.Helper()
	out, err := grantPurchase(in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPGGrantHeldBooks(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET credits = 5, validity_days = 90 WHERE id = $1`, pack)
	res, cs := startPaid(t, e, pack, c, s)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, PaymentIntent: "pi_1", Customer: "cus_1"})
	if !out.Granted || !out.Booked || out.LapsedBooking != 0 {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid' AND paid_at IS NOT NULL AND checkout_url IS NULL AND stripe_payment_intent_id = 'pi_1'`, res.PurchaseID); n != 1 {
		t.Error("purchase not paid")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE purchase_id = $1 AND reason = 'purchase' AND delta = 5 AND expires_at > now() + interval '89 days' AND expires_at < now() + interval '91 days'`, res.PurchaseID); n != 1 {
		t.Error("no +5 purchase row of 90 days")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits k JOIN cb_credits p ON p.purchase_id = k.purchase_id AND p.reason = 'purchase'
		WHERE k.purchase_id = $1 AND k.reason = 'booking' AND k.delta = -1 AND k.booking_id = $2 AND k.expires_at = p.expires_at`, res.PurchaseID, res.BookingID); n != 1 {
		t.Error("no -1 booking row on the same purchase and expiry")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND source = 'card' AND hold_expires_at IS NULL`, res.BookingID); n != 1 {
		t.Error("booking not booked")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE (kind = 'purchase_receipt' AND ref_id = $1) OR (kind = 'booked' AND ref_id = $2)`, res.PurchaseID, res.BookingID); n != 2 {
		t.Errorf("%d mails, want purchase_receipt and booked", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND stripe_customer_id = 'cus_1'`, c); n != 1 {
		t.Error("Stripe customer not stored")
	}
	if got := balance(t, e, c); got != 4 {
		t.Errorf("balance %d, want 4", got)
	}
}

func TestPGGrantTwiceOneRow(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	in := grantIn{PurchaseID: res.PurchaseID, SessionID: cs, PaymentIntent: "pi_1"}
	if out := mustGrant(t, in); !out.Granted {
		t.Fatal("first grant")
	}
	if out := mustGrant(t, in); out.Granted || out.Booked || out.LapsedBooking != 0 {
		t.Errorf("replay: %+v", out)
	}
	if out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: "cs_other"}); out.Granted {
		t.Error("a grant with another session id")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 2 {
		t.Errorf("%d ledger rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue`); n != 2 {
		t.Errorf("%d mails, want 2", n)
	}
}

func TestPGGrantLapsedSpaceFree(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	lapse(t, e, res.BookingID)
	before := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, s)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	if !out.Granted || !out.Booked || out.Rebook != "booked" || out.LapsedBooking != res.BookingID {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND hold_expires_at IS NULL AND cancelled_at IS NULL`, res.BookingID); n != 1 {
		t.Error("not rebooked")
	}
	if got := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, s); got != before+1 {
		t.Errorf("claim_seq %d, want %d", got, before+1)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'booking' AND delta = -1`, res.BookingID); n != 1 {
		t.Error("no -1 booking row")
	}
	if n := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, c); n != 1 {
		t.Errorf("spend_seq %d, want 1", n)
	}
	// a replay never books or spends twice
	if out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs}); out.Granted || out.LapsedBooking != 0 {
		t.Errorf("replay %+v", out)
	}
	if got := balance(t, e, c); got != 2 {
		t.Errorf("balance %d, want 2", got)
	}
}

func TestPGGrantLapsedFull(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 1)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	lapse(t, e, res.BookingID)
	seedBooking(t, e, s, "booked", "") // someone else took the place
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	if !out.Granted || out.Booked || out.Rebook != "full" {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking'`); n != 0 {
		t.Errorf("%d booking rows for a full class", n)
	}
	if got := balance(t, e, c); got != 3 {
		t.Errorf("balance %d, want the full grant 3", got)
	}
	// the customer can use the credits on another class
	s2 := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	if r := mustBook(t, args(s2, c)); r.Reason != "booked" || r.Source != "credit" {
		t.Errorf("booking with the granted credits: %+v", r)
	}
}

func TestPGGrantLapsedAccountDeleted(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	lapse(t, e, res.BookingID)
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = $1`, c)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	if !out.Granted || out.Booked || out.Rebook != "closed" {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled'`, res.BookingID); n != 1 {
		t.Error("an anonymised customer was rebooked")
	}
}

func TestPGGrantSessionCancelled(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled_by_studio' WHERE id = $1`, res.BookingID)
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, s)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	if !out.Granted || out.Booked || out.LapsedBooking != 0 {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled_by_studio'`, res.BookingID); n != 1 {
		t.Error("booking changed")
	}
	if got := balance(t, e, c); got != 3 {
		t.Errorf("balance %d, want 3", got)
	}
}

func TestPGGrantMembership(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	plan := seedSyncedProduct(t, e, "membership", 11900)
	res, cs := startPaid(t, e, plan, c, s)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, Subscription: "sub_1", Invoice: "in_1", Customer: "cus_1"})
	if !out.Granted || !out.Booked {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND stripe_subscription_id = 'sub_1' AND status = 'active'`, c); n != 1 {
		t.Error("no active membership")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings b JOIN cb_memberships m ON m.id = b.membership_id WHERE b.id = $1 AND b.source = 'membership' AND b.status = 'booked'`, res.BookingID); n != 1 {
		t.Error("booking not on the membership")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases p JOIN cb_memberships m ON m.id = p.membership_id WHERE p.id = $1 AND p.stripe_invoice_id = 'in_1' AND p.status = 'paid'`, res.PurchaseID); n != 1 {
		t.Error("purchase lacks the membership or invoice id")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d ledger rows for a membership", n)
	}
	if again := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, Subscription: "sub_1", Invoice: "in_1"}); again.Granted {
		t.Error("a replay granted")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships`); n != 1 {
		t.Errorf("%d memberships", n)
	}
}

func TestPGGrantMembershipLapsed(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	plan := seedSyncedProduct(t, e, "membership", 11900)
	res, cs := startPaid(t, e, plan, c, s)
	lapse(t, e, res.BookingID)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, Subscription: "sub_1", Invoice: "in_1"})
	if !out.Granted || !out.Booked || out.Rebook != "booked" {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings b WHERE b.id = $1 AND b.source = 'membership' AND b.membership_id IS NOT NULL AND b.status = 'booked'`, res.BookingID); n != 1 {
		t.Error("lapsed membership booking not rebooked on the membership")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d ledger rows", n)
	}
}

func TestPGRelease(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	if ok, err := releaseCheckout("cs_wrong", res.PurchaseID); err != nil || ok {
		t.Errorf("a release with another session id: %v %v", ok, err)
	}
	if ok, err := releaseCheckout(cs, res.PurchaseID); err != nil || !ok {
		t.Fatalf("release %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'expired' AND checkout_url IS NULL`, res.PurchaseID); n != 1 {
		t.Error("purchase not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND hold_expires_at IS NOT NULL`, res.BookingID); n != 1 {
		t.Error("hold not cancelled")
	}
	if ok, _ := releaseCheckout(cs, res.PurchaseID); ok {
		t.Error("a second release did something")
	}
	// a paid purchase is untouched
	c2 := addCustomer(t, e, true)
	s2 := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	paid, cs2 := startPaid(t, e, pack, c2, s2)
	mustGrant(t, grantIn{PurchaseID: paid.PurchaseID, SessionID: cs2})
	if ok, _ := releaseCheckout(cs2, paid.PurchaseID); ok {
		t.Error("a paid purchase was released")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, paid.BookingID); n != 1 {
		t.Error("a paid booking changed")
	}
}

func TestPGReleaseThenLateSuccess(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	if ok, err := releaseCheckout(cs, res.PurchaseID); err != nil || !ok {
		t.Fatalf("release %v %v", ok, err)
	}
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, PaymentIntent: "pi_late"})
	if !out.Granted || !out.Booked || out.Rebook != "booked" {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid'`, res.PurchaseID); n != 1 {
		t.Error("an expired purchase did not become paid")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, res.BookingID); n != 1 {
		t.Error("not rebooked")
	}
}

// A payment that lands after the account was deleted must not write the
// Stripe customer id back onto the anonymised row.
func TestPGGrantLateDoesNotRestoreCustomerID(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, 0)
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = $1`, c)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, Customer: "cus_late"})
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND stripe_customer_id IS NULL`, c); n != 1 {
		t.Error("an anonymised customer got a Stripe customer id back")
	}
}

// An event of another site with the same purchase number but another Checkout
// id must not rebook a lapsed booking of this site.
func TestPGGrantForeignSessionDoesNotRebook(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	lapse(t, e, res.BookingID)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: "cs_foreign"})
	if out.LapsedBooking != 0 || out.Known {
		t.Errorf("foreign session: %+v", out)
	}
}
