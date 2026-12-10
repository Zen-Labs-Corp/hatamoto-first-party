package main

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

func hookEnv(e *pgEnvT) {
	e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
}

func pgDeliver(t *testing.T, id, typ, object string) string {
	t.Helper()
	status, out := postHook(t, signedHookReq(eventBody(id, typ, object)))
	if status != http.StatusOK {
		t.Fatalf("%s: %d %s", id, status, out)
	}
	return out
}

func sessionObject(cs string, purchase int64, mode, extra string) string {
	p := strconv.FormatInt(purchase, 10)
	return `{"id":"` + cs + `","mode":"` + mode + `","payment_status":"paid","customer":"cus_pg1","payment_intent":"pi_pg1"` + extra +
		`,"metadata":{"cb_purchase":"` + p + `","cb_site":"` + testSite + `"}}`
}

func TestPGWebhookReplayThrice(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	obj := sessionObject(cs, res.PurchaseID, "payment", "")
	want := []string{`{"status":"granted"}`, `{"status":"duplicate"}`, `{"status":"duplicate"}`}
	for i, w := range want {
		if out := pgDeliver(t, "evt_pg1", "checkout.session.completed", obj); out != w {
			t.Errorf("delivery %d: %s", i+1, out)
		}
	}
	check := func(when string) {
		if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'purchase'`); n != 1 {
			t.Errorf("%s: %d purchase rows", when, n)
		}
		if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking'`); n != 1 {
			t.Errorf("%s: %d booking rows", when, n)
		}
		if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked'`); n != 1 {
			t.Errorf("%s: %d booked", when, n)
		}
	}
	check("replay")
	// a crash after the effect, before the event was recorded
	seed(t, e, `DELETE FROM cb_webhook_events`)
	if out := pgDeliver(t, "evt_pg1", "checkout.session.completed", obj); out != `{"status":"known"}` {
		t.Errorf("after the simulated crash: %s", out)
	}
	check("after crash")
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue`); n != 2 {
		t.Errorf("%d mails", n)
	}
}

func TestPGWebhookBeforeCheckoutStored(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res := mustStart(t, pack, c, s) // the session id is not stored yet
	obj := sessionObject("cs_early", res.PurchaseID, "payment", "")
	if status, _ := postHook(t, signedHookReq(eventBody("evt_pg2", "checkout.session.completed", obj))); status != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", status)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_webhook_events`); n != 0 {
		t.Error("recorded")
	}
	seed(t, e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_early' WHERE id = $1`, res.PurchaseID)
	if out := pgDeliver(t, "evt_pg2", "checkout.session.completed", obj); out != `{"status":"granted"}` {
		t.Errorf("retry: %s", out)
	}
}

func TestPGWebhookSubscriptionFlow(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	plan := seedSyncedProduct(t, e, "membership", 11900)
	res, cs := startPaid(t, e, plan, c, s)
	end1, end2 := time.Now().Add(30*24*time.Hour).Unix(), time.Now().Add(60*24*time.Hour).Unix()
	pgDeliver(t, "evt_s1", "checkout.session.completed", sessionObject(cs, res.PurchaseID, "subscription", `,"subscription":"sub_pgw","invoice":"in_w1"`))
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE stripe_subscription_id = 'sub_pgw' AND status = 'active'`); n != 1 {
		t.Fatal("no membership")
	}
	invoice := func(id string, end int64) string {
		return `{"id":"` + id + `","customer":"cus_pg1","subscription":"sub_pgw","currency":"eur","amount_paid":11900,"lines":{"data":[{"period":{"end":` + strconv.FormatInt(end, 10) + `}}]}}`
	}
	before := count(t, e, `SELECT count(*) FROM cb_purchases`)
	pgDeliver(t, "evt_s2", "invoice.paid", invoice("in_w1", end1))
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != before {
		t.Errorf("the first invoice made a purchase: %d, want %d", n, before)
	}
	if out := pgDeliver(t, "evt_s3", "invoice.paid", invoice("in_w2", end2)); out != `{"status":"renewed"}` {
		t.Errorf("renewal: %s", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != before+1 {
		t.Errorf("%d purchases after the renewal, want %d", n, before+1)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE current_period_end = to_timestamp($1)`, end2); n != 1 {
		t.Error("period end not renewed")
	}
	pgDeliver(t, "evt_s4", "invoice.payment_failed", `{"id":"in_w3","subscription":"sub_pgw"}`)
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'past_due'`); n != 1 {
		t.Error("not past due")
	}
	pgDeliver(t, "evt_s5", "customer.subscription.deleted", `{"id":"sub_pgw","status":"canceled","current_period_end":`+strconv.FormatInt(end2, 10)+`,"ended_at":`+strconv.FormatInt(end1, 10)+`}`)
	if n := count(t, e, `SELECT count(*) FROM cb_memberships WHERE status = 'cancelled' AND current_period_end = to_timestamp($1)`, end1); n != 1 {
		t.Error("not cancelled")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_webhook_events`); n != 5 {
		t.Errorf("%d events recorded, want 5", n)
	}
}

func TestPGWebhookExpiredReleases(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	obj := `{"id":"` + cs + `","mode":"payment","payment_status":"unpaid","metadata":{"cb_purchase":"` + strconv.FormatInt(res.PurchaseID, 10) + `"}}`
	if out := pgDeliver(t, "evt_e1", "checkout.session.expired", obj); out != `{"status":"released"}` {
		t.Errorf("%s", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'expired'`, res.PurchaseID); n != 1 {
		t.Error("purchase not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled'`, res.BookingID); n != 1 {
		t.Error("hold not released")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Error("an expired session granted credits")
	}
}

func TestPGWebhookRefundVoids(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	c := addCustomer(t, e, true)
	paidPack(t, e, c, "pi_wr1")
	obj := `{"id":"ch_wr1","payment_intent":"pi_wr1","amount":10000,"amount_refunded":10000,"refunded":true,"metadata":{}}`
	if out := pgDeliver(t, "evt_r1", "charge.refunded", obj); out != `{"status":"voided"}` {
		t.Errorf("%s", out)
	}
	if got := balance(t, e, c); got != 0 {
		t.Errorf("balance %d", got)
	}
}
