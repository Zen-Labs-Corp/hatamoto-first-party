package main

import (
	"strings"
	"testing"
	"time"
)

// A deposit paid on a quote version that a newer sent version replaced must
// not accept the job at the old price.
func TestPGWebhookStaleVersionIsUnmatched(t *testing.T) {
	e := openPG(t)
	id := pgPendingPayment(t, e, 240) // v1 accepted pending, session cs_test_1 open
	pgSendV2(t, e, id)                // the owner sends v2 while the v1 session is open

	resp := pgEvent("evt_stale", "checkout.session.completed", "cs_test_1", 240)
	if resp.Status != 200 || !strings.Contains(resp.Body, `"unmatched"`) {
		t.Fatalf("stale v1 paid: %d %q", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE status = 'pending'`); n != 1 {
		t.Errorf("pending payments = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM acceptances WHERE state = 'pending'`); n != 1 {
		t.Errorf("pending acceptances = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'quoted'`); n != 1 {
		t.Errorf("the request moved on a stale payment")
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE actor = 'webhook'`); n != 0 {
		t.Errorf("webhook request events = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM webhook_events`); n != 0 {
		t.Errorf("webhook events = %d, want 0", n)
	}
	if len(e.mails) != 1 || e.mails[0]["subject"] != "A Stripe payment needs your attention" {
		t.Fatalf("mails = %v", e.mails)
	}
	text, _ := e.mails[0]["text"].(string)
	for _, want := range []string{"version 1", "version 2", "Refund"} {
		if !strings.Contains(text, want) {
			t.Errorf("mail lacks %q: %q", want, text)
		}
	}
}

func TestPGWebhookLatestVersionStillPaid(t *testing.T) {
	e := openPG(t)
	id := pgPendingPayment(t, e, 240)
	pgSendV2(t, e, id)
	in := pgAcceptIn(t, id, "pending", 240)
	in.Version, in.VersionHash = 2, versionHashOf(t, id, 2)
	if ok, err := recordAcceptance(in); err != nil || !ok {
		t.Fatalf("accept v2 = %v, %v", ok, err)
	}
	accID := count(t, e, `SELECT id FROM acceptances WHERE version = 2`)
	pay := paymentIn{AcceptanceID: accID, SessionID: "cs_test_2", CheckoutURL: "https://checkout.stripe.com/c/pay/cs_test_2",
		AmountMinor: 240, Currency: "GBP", ExpiresAt: in.At.Add(time.Hour), At: in.At}
	if ok, err := recordPayment(pay); err != nil || !ok {
		t.Fatalf("payment v2 = %v, %v", ok, err)
	}

	resp := pgEvent("evt_latest", "checkout.session.completed", "cs_test_2", 240)
	if resp.Status != 200 || !strings.Contains(resp.Body, `"paid"`) {
		t.Fatalf("latest v2 paid: %d %q", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'accepted'`); n != 1 {
		t.Errorf("accepted requests = %d, want 1", n)
	}
	if len(e.mails) != 1 || !strings.Contains(e.mails[0]["text"].(string), "version 2 of quote") {
		t.Errorf("mails = %v", e.mails)
	}
}
