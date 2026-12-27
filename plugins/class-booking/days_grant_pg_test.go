package main

import (
	"strings"
	"testing"
	"time"
)

// dayGrantRig is a hold of three one-desk days whose Checkout is stored, with
// Stripe answering.
type dayGrantRig struct {
	e    *pgEnvT
	bh   *bookHost
	st   *stripeFake
	d    deskDays
	cust int64
	pid  int64
}

func newDayGrantRig(t *testing.T, signedIn bool) *dayGrantRig {
	t.Helper()
	e := openPG(t)
	hookEnv(e)
	r := &dayGrantRig{e: e, bh: withBookHost(t), st: useStripe(t)}
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_day1"}`}
	r.d = seedDeskDays(t, e, 3, 1)
	r.cust = addCustomer(t, e, true)
	if signedIn {
		seed(t, e, `UPDATE cb_customers SET signed_in_at = now() WHERE id = $1`, r.cust)
	}
	hold := mustHold(t, r.cust, r.d.dates)
	if hold.Reason != "ok" {
		t.Fatalf("%+v", hold)
	}
	r.pid = hold.PurchaseID
	seed(t, e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_day1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_day1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, r.pid)
	return r
}

func (r *dayGrantRig) pay(t *testing.T, event string) string {
	t.Helper()
	return pgDeliver(t, event, "checkout.session.completed", sessionObject("cs_day1", r.pid, "payment", `,"customer":"cus_pg1"`))
}

func (r *dayGrantRig) refundCalls() []fetched {
	var out []fetched
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/refunds") {
			out = append(out, c)
		}
	}
	return out
}

func TestDayGrantBooksEveryDate(t *testing.T) {
	r := newDayGrantRig(t, true)
	if out := r.pay(t, "evt_dg1"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	e := r.e
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'booked' AND source = 'card'`, r.pid); n != 3 {
		t.Errorf("%d booked, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE purchase_id = $1 AND reason = 'booking' AND delta = -1`, r.pid); n != 3 {
		t.Errorf("%d booking spends, want 3", n)
	}
	if n := count(t, e, `SELECT sum(delta) FROM cb_credits WHERE purchase_id = $1 AND reason = 'purchase'`, r.pid); n != 3 {
		t.Errorf("purchase credits %d, want 3", n)
	}
	if n := balance(t, e, r.cust); n != 0 {
		t.Errorf("balance %d, want 0", n)
	}
	first := count(t, e, `SELECT min(id) FROM cb_bookings WHERE purchase_id = $1`, r.pid)
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 || count(t, e, `SELECT ref_id FROM cb_mail_queue WHERE kind = 'booked'`) != first {
		t.Errorf("%d booked mails, want one for the first booking", n)
	}
	// A replay after a crash changes nothing.
	seed(t, e, `DELETE FROM cb_webhook_events`)
	if out := r.pay(t, "evt_dg1"); out != `{"status":"known"}` {
		t.Errorf("replay: %s", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 4 || len(r.refundCalls()) != 0 {
		t.Errorf("replay changed the ledger (%d rows) or refunded", n)
	}
	if len(r.bh.sent()) != 0 {
		t.Errorf("a signed-in customer got %d mails from the webhook", len(r.bh.sent()))
	}
}

func TestDayGrantLapsedHoldRefundsTakenDate(t *testing.T) {
	r := newDayGrantRig(t, true)
	e := r.e
	// The tick released the hold; meanwhile someone took the third date.
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), hold_expires_at = now() - interval '1 minute' WHERE purchase_id = $1`, r.pid)
	seed(t, e, `UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1`, r.pid)
	seedBooking(t, e, r.d.sessions[2], "booked", "")
	if out := r.pay(t, "evt_dg2"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'booked'`, r.pid); n != 2 {
		t.Errorf("%d rebooked, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND session_id = $2 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 2500 AND hold_expires_at IS NULL`, r.pid, r.d.sessions[2]); n != 1 {
		t.Error("the taken date is not refunded its share")
	}
	calls := r.refundCalls()
	if len(calls) != 1 {
		t.Fatalf("%d refund calls, want 1", len(calls))
	}
	f := calls[0].form()
	bk := count(t, e, `SELECT id FROM cb_bookings WHERE purchase_id = $1 AND session_id = $2`, r.pid, r.d.sessions[2])
	if f.Get("amount") != "2500" || f.Get("payment_intent") != "pi_pg1" || f.Get("metadata[cb_booking]") != itoa(int(bk)) {
		t.Errorf("refund form %v", f)
	}
	if k := calls[0].headers["Idempotency-Key"]; !strings.Contains(k, "cbrf") || !strings.Contains(k, itoa(int(bk))) {
		t.Errorf("idempotency key %q", k)
	}
	if n := balance(t, e, r.cust); n != 0 {
		t.Errorf("lot left %d, want 0 (the refunded date's credit is voided)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booking_failed_refunded' AND ref_id = $1`, bk); n != 1 {
		t.Error("no booking_failed_refunded mail queued")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails, want 1", n)
	}
	// Replays never refund twice.
	seed(t, e, `DELETE FROM cb_webhook_events`)
	if out := r.pay(t, "evt_dg2"); out != `{"status":"known"}` {
		t.Errorf("replay: %s", out)
	}
	if len(r.refundCalls()) != 1 {
		t.Error("a replay refunded again")
	}
	mailCron(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue`); n != 0 {
		t.Errorf("%d mails left after the cron", n)
	}
}

func TestDayGrantRefundErrorStaysDue(t *testing.T) {
	r := newDayGrantRig(t, true)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), hold_expires_at = now() - interval '1 minute' WHERE purchase_id = $1`, r.pid)
	seed(t, r.e, `UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1`, r.pid)
	seedBooking(t, r.e, r.d.sessions[0], "booked", "")
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"500", `{}`}
	if out := r.pay(t, "evt_dg3"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND refund_state = 'due' AND refund_cents = 2500`, r.pid); n != 1 {
		t.Error("the failed refund is not left due")
	}
	// The retry (the tick's call) settles it.
	id := count(t, r.e, `SELECT id FROM cb_bookings WHERE purchase_id = $1 AND refund_state = 'due'`, r.pid)
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_day2"}`}
	if err := refundBooking(testStripeConfig(), id, newDeadline(rebookBudget)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND refund_state = 'done'`, id); n != 1 {
		t.Error("the retried refund is not done")
	}
	before := len(r.refundCalls())
	if err := refundBooking(testStripeConfig(), id, newDeadline(rebookBudget)); err != nil || len(r.refundCalls()) != before {
		t.Errorf("a done refund was called again: %v", err)
	}
}

func TestDayGrantGuestGetsOneSigninLink(t *testing.T) {
	r := newDayGrantRig(t, false)
	r.pay(t, "evt_dg4")
	var links int
	for _, m := range r.bh.sent() {
		if strings.Contains(m.Text, "/p/class-booking/s/") {
			links++
		}
	}
	if links != 1 {
		t.Fatalf("%d sign-in mails, want 1", links)
	}
	seed(t, r.e, `DELETE FROM cb_webhook_events`)
	r.pay(t, "evt_dg4")
	if got := len(r.bh.sent()); got != 1 {
		t.Errorf("%d mails after a replay, want 1", got)
	}
}
