package main

import (
	"net/url"
	"strings"
	"testing"
)

// dayCancelRig is a customer with two booked desk days on real Postgres, Stripe
// answering. settings is the extra settings JSON (after the Stripe keys).
type dayCancelRig struct {
	e    *pgEnvT
	st   *stripeFake
	d    deskDays
	id   int64
	cust *pgCustomer
	pid  int64
}

func newDayCancelRig(t *testing.T, extra string) *dayCancelRig {
	t.Helper()
	e := openPG(t)
	e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"` + extra + `}`
	withBookHost(t)
	r := &dayCancelRig{e: e, st: useStripe(t)}
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_day1"}`}
	r.d = seedDeskDays(t, e, 2, 3)
	seed(t, e, `UPDATE cb_sessions SET rule_id = (SELECT id FROM cb_rules WHERE kind = 'day' LIMIT 1)`)
	r.id = addCustomer(t, e, true)
	verify(t, e, r.id)
	r.cust = signedIn(t, e, r.id)
	hold := mustHold(t, r.id, r.d.dates)
	if hold.Reason != "ok" {
		t.Fatalf("%+v", hold)
	}
	r.pid = hold.PurchaseID
	return r
}

// payByCard grants the hold the way the webhook does.
func (r *dayCancelRig) payByCard(t *testing.T) {
	t.Helper()
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_day1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_day1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, r.pid)
	if out := pgDeliver(t, "evt_dc1", "checkout.session.completed", sessionObject("cs_day1", r.pid, "payment", `,"customer":"cus_pg1"`)); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
}

// payByPack pays the hold with two credits of a day pack.
func (r *dayCancelRig) payByPack(t *testing.T) {
	t.Helper()
	seed(t, r.e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to, credits) VALUES ('Day pack', 'pack', 20000, 'EUR', 'kind:day', 2)`)
	seed(t, r.e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, credits, paid_at)
		SELECT $1, max(id), 20000, 'EUR', 'stripe', 'paid', 2, now() FROM cb_products`, r.id)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) SELECT $1, 2, 'purchase', max(id) FROM cb_purchases`, r.id)
	seed(t, r.e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1) ON CONFLICT DO NOTHING`, r.id)
	if res, err := convertHold(r.pid, r.id, "credit", pgSettings()); err != nil || res.Reason != "ok" {
		t.Fatalf("%+v %v", res, err)
	}
}

// startsIn moves both days (and their bookings) to start in the given interval.
func (r *dayCancelRig) startsIn(t *testing.T, interval string) {
	t.Helper()
	seed(t, r.e, `UPDATE cb_sessions SET starts_at = now() + $1::interval, ends_at = now() + $1::interval + interval '11 hours' WHERE kind = 'day'`, interval)
	seed(t, r.e, `UPDATE cb_bookings SET starts_at = now() + $1::interval, ends_at = now() + $1::interval + interval '11 hours'`, interval)
}

func (r *dayCancelRig) cancel(session int64, late string) {
	r.cust.post("/cancel", url.Values{"session": {itoa(int(session))}, "late": {late}})
}

func (r *dayCancelRig) refunds() []fetched {
	var out []fetched
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/refunds") {
			out = append(out, c)
		}
	}
	return out
}

func (r *dayCancelRig) booking(t *testing.T, session int64) int64 {
	t.Helper()
	return count(t, r.e, `SELECT id FROM cb_bookings WHERE session_id = $1 AND customer_id = $2`, session, r.id)
}

func TestDayCancelInWindowCredit(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByPack(t)
	r.startsIn(t, "48 hours")
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state IS NULL`, b); n != 1 {
		t.Error("booking is not cancelled without a refund")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel' AND delta = 1`, b); n != 1 {
		t.Error("the day credit did not come back")
	}
	if len(r.refunds()) != 0 {
		t.Error("a pack date was refunded to the card")
	}
}

func TestDayCancelInWindowCardRefund(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByCard(t)
	r.startsIn(t, "48 hours")
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0")
	calls := r.refunds()
	if len(calls) != 1 {
		t.Fatalf("%d refund calls, want 1", len(calls))
	}
	f := calls[0].form()
	if f.Get("amount") != "2500" || f.Get("payment_intent") != "pi_pg1" || f.Get("metadata[cb_booking]") != itoa(int(b)) {
		t.Errorf("refund form %v", f)
	}
	if k := calls[0].headers["Idempotency-Key"]; !strings.Contains(k, "cbrf") || !strings.Contains(k, itoa(int(b))) {
		t.Errorf("idempotency key %q", k)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 2500`, b); n != 1 {
		t.Error("booking is not cancelled with the refund done")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel'`, b); n != 0 {
		t.Error("a card day returned a credit as well as the refund")
	}
	// the other date stays booked; cancelling the first again refunds nothing more
	r.cancel(r.d.sessions[0], "0")
	if len(r.refunds()) != 1 || count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND status = 'booked'`, r.d.sessions[1]) != 1 {
		t.Error("a repeat cancel refunded again or touched the other date")
	}
}

func TestDayCancelRefundErrorLeavesDue(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByCard(t)
	r.startsIn(t, "48 hours")
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"500", `{"error":{"message":"down"}}`}
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'due' AND refund_cents = 2500`, b); n != 1 {
		t.Error("the cancel is not done with the refund due")
	}
}

func TestDayCancelLateForfeit(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByCard(t)
	r.startsIn(t, "5 hours")
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "1")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'late_cancelled' AND refund_state IS NULL`, b); n != 1 {
		t.Error("booking is not late_cancelled without a refund")
	}
	if len(r.refunds()) != 0 || count(t, r.e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'cancel'`, b) != 0 {
		t.Error("a forfeited day was refunded or returned")
	}
}

func TestDayCancelLateFree(t *testing.T) {
	r := newDayCancelRig(t, `,"late_cancel_rule":"free"`)
	r.payByCard(t)
	r.startsIn(t, "5 hours")
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "1")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done'`, b); n != 1 || len(r.refunds()) != 1 {
		t.Errorf("late free cancel: %d cancelled and refunded, %d calls", n, len(r.refunds()))
	}
}

func TestDayCancelRuleWindow(t *testing.T) {
	r := newDayCancelRig(t, `,"cancel_window_hours":12`)
	r.payByCard(t)
	r.startsIn(t, "13 hours") // inside the rule's 14 hours, outside the global 12
	s, day, err := windowFor(r.d.sessions[0], settings{CancelWindowHours: 12})
	if err != nil || !day || s.CancelWindowHours != 14 {
		t.Fatalf("window %d day %v err %v", s.CancelWindowHours, day, err)
	}
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0") // the form says "free", the rule says late
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, b); n != 1 {
		t.Error("a cancel with a stale lateness went through")
	}
	r.cancel(r.d.sessions[0], "1")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'late_cancelled'`, b); n != 1 {
		t.Error("13 h before a 14 h rule is not a late cancel")
	}
	// a class session keeps the global window
	class := bookFixture(t, r.e, 5)
	if s, day, err := windowFor(class, settings{CancelWindowHours: 12}); err != nil || day || s.CancelWindowHours != 12 {
		t.Errorf("class window %d day %v err %v", s.CancelWindowHours, day, err)
	}
}

func TestDayCancelScreenShowsRuleAndRefund(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByCard(t)
	r.startsIn(t, "48 hours")
	c, err := bookContent(map[string]string{"session": itoa(int(r.d.sessions[0])), "step": "cancel"}, &customerSession{CustomerID: r.id, CSRF: "c5"}, pgSettings(), []byte("k"))
	if err != nil {
		t.Fatal(err)
	}
	rule, _ := c["rule"].(string)
	if c["screen"] != "cancel" || !strings.Contains(rule, "You get EUR 25 back on your card.") || !strings.Contains(rule, "free of charge") {
		t.Errorf("cancel screen %v", c)
	}
	r.startsIn(t, "5 hours")
	c, _ = bookContent(map[string]string{"session": itoa(int(r.d.sessions[0])), "step": "cancel"}, &customerSession{CustomerID: r.id, CSRF: "c5"}, pgSettings(), []byte("k"))
	if rule, _ := c["rule"].(string); strings.Contains(rule, "back on your card") || c["late"] != "1" {
		t.Errorf("late cancel screen %v", c)
	}
}
