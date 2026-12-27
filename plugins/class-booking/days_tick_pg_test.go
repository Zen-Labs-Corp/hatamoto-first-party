package main

import (
	"strings"
	"testing"
	"time"
)

func (r *dayCancelRig) expireCalls() int {
	n := 0
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/expire") {
			n++
		}
	}
	return n
}

func (r *dayCancelRig) storeCheckout(t *testing.T) {
	t.Helper()
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_day1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_day1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, r.pid)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_day1/expire"] = [2]string{"200", `{"id":"cs_day1","status":"expired"}`}
}

func TestTickExpiresLapsedDayCheckout(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.storeCheckout(t)
	tick(time.Minute)
	if r.expireCalls() != 0 {
		t.Fatal("a live hold's Checkout was expired")
	}
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE purchase_id = $1`, r.pid)
	tick(time.Minute)
	if n := r.expireCalls(); n != 1 {
		t.Fatalf("%d expire calls, want 1", n)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE purchase_id = $1 AND status = 'cancelled'`, r.pid); n != 2 {
		t.Errorf("%d released bookings, want 2", n)
	}
	tick(time.Minute)
	if n := r.expireCalls(); n != 1 {
		t.Errorf("%d expire calls after a second tick, want still 1", n)
	}
}

func TestTickRetriesExpireAfterError(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.storeCheckout(t)
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE purchase_id = $1`, r.pid)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_day1/expire"] = [2]string{"500", `{"error":{"message":"down"}}`}
	tick(time.Minute)
	tick(time.Minute)
	if n := r.expireCalls(); n != 2 {
		t.Errorf("%d expire calls, want a retry (2)", n)
	}
}

func TestTickRefundsDueBooking(t *testing.T) {
	r := newDayCancelRig(t, "")
	r.payByCard(t)
	r.startsIn(t, "48 hours")
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"500", `{"error":{"message":"down"}}`}
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND refund_state = 'due'`, b); n != 1 {
		t.Fatal("the refund is not due")
	}
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_day1"}`}
	tick(time.Minute)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND refund_state = 'done'`, b); n != 1 {
		t.Error("the tick did not finish the refund")
	}
	calls := len(r.refunds())
	tick(time.Minute)
	if len(r.refunds()) != calls {
		t.Error("a done refund was sent again")
	}
}

func TestTickLeavesClassHoldCheckoutAlone(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	st := useStripe(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Class pass', 'drop-in', 2200, 'EUR', 'all')`)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, stripe_checkout_id, checkout_expires_at)
		SELECT $1, max(id), 2200, 'EUR', 'stripe', 'pending', 'cs_class1', now() + interval '20 minutes' FROM cb_products`, c)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source, purchase_id, hold_expires_at)
		SELECT id, $2, starts_at, ends_at, 'held', 'card', (SELECT max(id) FROM cb_purchases), now() - interval '1 minute' FROM cb_sessions WHERE id = $1`, s, c)
	tick(time.Minute)
	for _, call := range st.calls {
		if strings.Contains(call.url, "/expire") {
			t.Errorf("a class hold's Checkout was expired: %s", call.url)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'cancelled'`); n != 1 {
		t.Error("the class hold was not released as before")
	}
}
