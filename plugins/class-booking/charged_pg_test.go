package main

import "testing"

// A promotion code lowers what Stripe charges below the stored list price.
// Refunds are made from the charged amount, never from the list price.

func TestRoomCancelRefundsWhatWasCharged(t *testing.T) {
	r := newRoomCancelRig(t) // list price 50.00
	seed(t, r.e, `UPDATE cb_purchases SET charged_cents = 2500 WHERE id = $1`, r.pur)
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 2500`, r.booking); n != 1 {
		t.Error("the refund is not the charged 25.00")
	}
}

func TestRoomCancelNothingChargedRefundsNothing(t *testing.T) {
	r := newRoomCancelRig(t)
	seed(t, r.e, `UPDATE cb_purchases SET charged_cents = 0 WHERE id = $1`, r.pur)
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state IS NULL`, r.booking); n != 1 {
		t.Error("a free room booking has a refund")
	}
	if r.refunds() != 0 {
		t.Error("a refund was asked of Stripe")
	}
}

func TestDayCancelRefundsShareOfWhatWasCharged(t *testing.T) {
	r := newDayCancelRig(t, "") // 2 days, list price 50.00
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_day1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_day1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, r.pid)
	if out := pgDeliver(t, "evt_ch1", "checkout.session.completed", sessionObject("cs_day1", r.pid, "payment", `,"amount_total":2500`)); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND charged_cents = 2500`, r.pid); n != 1 {
		t.Fatal("amount_total is not stored on the purchase")
	}
	r.startsIn(t, "48 hours")
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0")
	calls := r.refunds()
	if len(calls) != 1 || calls[0].form().Get("amount") != "1250" {
		t.Fatalf("refund calls %d, want one of 1250", len(calls))
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND refund_state = 'done' AND refund_cents = 1250`, b); n != 1 {
		t.Error("the day did not get half of the charged 25.00")
	}
}

func TestWebhookNoPaymentRequiredGrantsAndRefundsNothing(t *testing.T) {
	r := newDayCancelRig(t, "")
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_day1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_day1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, r.pid)
	obj := `{"id":"cs_day1","mode":"payment","payment_status":"no_payment_required","customer":"cus_pg1","amount_total":0,"metadata":{"cb_purchase":"` + itoa(int(r.pid)) + `","cb_site":"` + testSite + `"}}`
	if out := pgDeliver(t, "evt_np1", "checkout.session.completed", obj); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid' AND charged_cents = 0`, r.pid); n != 1 {
		t.Error("the free purchase is not paid with 0 charged")
	}
	r.startsIn(t, "48 hours")
	b := r.booking(t, r.d.sessions[0])
	r.cancel(r.d.sessions[0], "0")
	if len(r.refunds()) != 0 {
		t.Error("a free day was refunded")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state IS NULL`, b); n != 1 {
		t.Error("the free day has a refund state")
	}
}

func TestRoomStaffCancelRefundsWhatWasCharged(t *testing.T) {
	r := newRoomCancelRig(t) // list price 50.00
	seed(t, r.e, `UPDATE cb_purchases SET charged_cents = 2500 WHERE id = $1`, r.pur)
	if code, _ := adminPost(t, "/admin/room-bookings/{id}/cancel", roomPV(r.booking), asEditor, `{}`); code != 200 {
		t.Fatalf("staff cancel: %d", code)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 2500`, r.booking); n != 1 {
		t.Error("the staff refund is not the charged 25.00")
	}
}

func TestRoomStaffCancelNothingChargedRefundsNothing(t *testing.T) {
	r := newRoomCancelRig(t)
	seed(t, r.e, `UPDATE cb_purchases SET charged_cents = 0 WHERE id = $1`, r.pur)
	if code, _ := adminPost(t, "/admin/room-bookings/{id}/cancel", roomPV(r.booking), asEditor, `{}`); code != 200 {
		t.Fatalf("staff cancel: %d", code)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state IS NULL`, r.booking); n != 1 {
		t.Error("a free room booking has a refund")
	}
	if r.refunds() != 0 {
		t.Error("a refund was asked of Stripe")
	}
}
