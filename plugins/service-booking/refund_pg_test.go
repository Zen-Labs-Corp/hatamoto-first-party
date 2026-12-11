package main

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

const refunds = "POST /v1/refunds"

// confirmedDeposit books and pays a deposit visit on Fri 15 Jan 2027, with the
// settings extra (a JSON object body without braces, or ""), and returns the
// manage token of the confirmed booking.
func confirmedDeposit(t *testing.T, extra string) (e *pgEnvT, fs *fakeStripe, tok string, id int64) {
	t.Helper()
	e, fs, hold, id := depositSalon(t)
	s := `{"contact_email":"` + ownerMail + `"`
	if extra != "" {
		s += "," + extra
	}
	e.settings = withKeys(s + "}")
	if code, _ := postPay(t, url.Values{"t": {hold}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	if _, word := deliver(t, sessionEvent("evt_dep1", "checkout.session.completed", "cs_test_fake1", refOf(t, id), "deposit", "payment", 2000, "eur", "pi_fake1")); word != "confirmed" {
		t.Fatalf("payment = %q", word)
	}
	var s2 struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &s2, id); err != nil {
		t.Fatal(err)
	}
	return e, fs, signCode(mustKey(t), kindBooking, s2.S), id
}

func cancelAt(t *testing.T, tok string) {
	t.Helper()
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
}

func TestCancelOutsideWindowRefunds(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, "")
	cancelAt(t, tok)
	calls := fs.calls(refunds)
	if len(calls) != 1 || calls[0].Form.Get("payment_intent") != "pi_fake1" || calls[0].Form.Get("amount") != "2000" ||
		calls[0].Idem != "sbk-refund-"+itoa(count(t, e, `SELECT id FROM sbk_payments WHERE booking_id = $1`, id))+"-0" {
		t.Fatalf("refund calls = %+v", calls)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 2000 AND stripe_refund_id LIKE 're_fake%'`, id); n != 1 {
		t.Error("the row is not refunded")
	}
}

func TestCancelInsideWindowKeepsDeposit(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, `"cancel_window_hours":336`)
	cancelAt(t, tok)
	if n := len(fs.calls(refunds)); n != 0 {
		t.Errorf("%d refund calls inside the window", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'paid' AND refunded_cents = 0`, id); n != 1 {
		t.Error("the deposit is not kept")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'cancelled'`, id); n != 1 {
		t.Error("the booking is not cancelled")
	}
}

func TestRefundRetriedByMaintain(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, "")
	fs.failPath(refunds, 503, `{}`)
	cancelAt(t, tok) // the cancel stands even when Stripe is down
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refund_due'`, id); n != 1 {
		t.Fatal("the deposit is not waiting to be refunded")
	}
	maintain(8 * time.Second)
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refund_due'`, id); n != 1 {
		t.Error("a failed refund left the waiting state")
	}
	fs.clearFail(refunds)
	maintain(8 * time.Second)
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 2000`, id); n != 1 {
		t.Error("the cron did not refund")
	}
	maintain(8 * time.Second)
	if n := len(fs.calls(refunds)); n != 3 {
		t.Errorf("%d refund calls, want 3 (cancel, failed run, retry) and none once done", n)
	}
}

func TestRefundRetrySameKey(t *testing.T) {
	_, fs, tok, _ := confirmedDeposit(t, "")
	fs.failPath(refunds, 503, `{}`)
	cancelAt(t, tok)
	maintain(8 * time.Second)
	calls := fs.calls(refunds)
	if len(calls) != 2 || calls[0].Idem == "" || calls[0].Idem != calls[1].Idem {
		t.Errorf("refund keys = %+v", calls)
	}
}

func TestCardBookingCancelNoRefund(t *testing.T) {
	e := holdSalon(t)
	fs := withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	fs.failPath("GET /v1/setup_intents/seti_fake1", 200, `{"status":"succeeded","customer":"cus_fake1","payment_method":"pm_fake1"}`)
	if _, word := deliver(t, sessionEvent("evt_s1", "checkout.session.completed", "cs_test_fake2", refOf(t, id), "card", "setup", 0, "", "")); word != "confirmed" {
		t.Fatalf("setup = %q", word)
	}
	var s struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &s, id); err != nil {
		t.Fatal(err)
	}
	cancelAt(t, signCode(mustKey(t), kindBooking, s.S))
	if n := len(fs.calls(refunds)); n != 0 {
		t.Errorf("%d refund calls for a card booking", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status IN ('refund_due', 'refunded')`); n != 0 {
		t.Error("a card row went to refund")
	}
}

func TestMaintainPrunesOldWebhookEvents(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_webhook_events (event_id, type, received_at) VALUES ('evt_old', 'x', now() - interval '31 days'), ('evt_new', 'x', now())`)
	if err := pruneWebhookEvents(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_webhook_events`); n != 1 {
		t.Errorf("%d events left, want the new one", n)
	}
}
