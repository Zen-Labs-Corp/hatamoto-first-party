package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// expiredEvent is the signed checkout.session.expired of the Checkout stored on
// purchase pid.
func expiredEvent(t *testing.T, id, cs string, pid int64) {
	t.Helper()
	obj := `{"id":"` + cs + `","mode":"payment","payment_status":"unpaid","metadata":{"cb_purchase":"` + strconv.FormatInt(pid, 10) + `","cb_site":"` + testSite + `"}}`
	pgDeliver(t, id, "checkout.session.expired", obj)
}

// hourReturns is the number of give-back rows of the booking and their sum.
func hourReturns(t *testing.T, e *pgEnvT, booking int64) (int64, int64) {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM cb_credits WHERE kind = 'hour' AND reason = 'cancel' AND booking_id = $1`, booking),
		count(t, e, `SELECT COALESCE(sum(delta), 0) FROM cb_credits WHERE kind = 'hour' AND reason = 'cancel' AND booking_id = $1`, booking)
}

// A3: 1 h left, 2 h booked. The booking spends the hour, the Checkout asks the
// card for the other hour at the member price, and when the Checkout expires
// the hour is back once, whoever tells it first.
func TestMixedPaymentExpiredCheckoutReturnsTheHour(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 60, 20, "active") // 2 h at the member price are 4000
	tok, loc := r.hold(r.cust, url.Values{"length": {"120"}})
	if tok == "" {
		t.Fatalf("hold refused: %q", loc)
	}
	booking := count(t, r.e, `SELECT max(id) FROM cb_bookings`)
	pid := count(t, r.e, `SELECT max(id) FROM cb_purchases WHERE product_id IS NULL`)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND allowance_used = 60`, booking); n != 1 {
		t.Fatal("the booking did not spend the hour")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 2000`, pid); n != 1 {
		t.Fatal("the purchase is not one hour at the member price")
	}
	r.checkout(r.cust, tok, nil)
	if len(r.st.calls) != 1 || r.st.calls[0].form().Get("line_items[0][price_data][unit_amount]") != "2000" {
		t.Fatalf("Checkout form %v", r.st.calls)
	}
	expiredEvent(t, "evt_mx1", "cs_test_room1", pid)
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'expired'`, pid); n != 1 {
		t.Error("purchase not expired")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled'`, booking); n != 1 {
		t.Error("booking not cancelled")
	}
	spend := count(t, r.e, `SELECT purchase_id FROM cb_credits WHERE booking_id = $1 AND reason = 'booking'`, booking)
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'hour' AND reason = 'cancel' AND booking_id = $1 AND delta = 60 AND purchase_id = $2
		AND expires_at = (SELECT expires_at FROM cb_credits WHERE booking_id = $1 AND reason = 'booking')`, booking, spend); n != 1 {
		t.Error("no +60 give-back on the lot the hour came from")
	}
	if left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); left != 60 {
		t.Errorf("%d minutes left, want 60", left)
	}
	if res := r.roomRig.hold(t, addCustomer(t, r.e, true), r.at(10, 0), 120); res.Reason != "ok" {
		t.Errorf("the slot after the expiry: %q", res.Reason)
	}
	// The same event again, the tick and the release button give nothing more.
	seed(t, r.e, `DELETE FROM cb_webhook_events`)
	expiredEvent(t, "evt_mx1", "cs_test_room1", pid)
	tick(time.Minute)
	r.cust.post("/holds/release", url.Values{"hold": {tok}})
	if n, sum := hourReturns(t, r.e, booking); n != 1 || sum != 60 {
		t.Errorf("%d give-back rows summing %d, want one of 60", n, sum)
	}
}

// The tick alone gives back the hours of a hold that ran out, and heals a
// cancel whose give-back never ran.
func TestMixedPaymentTickReturnsLapsedHold(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	res := r.roomRig.hold(t, r.cust.id, r.at(10, 0), 120)
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE id = $1`, res.BookingID)
	tick(time.Minute)
	tick(time.Minute)
	if n, sum := hourReturns(t, r.e, res.BookingID); n != 1 || sum != 120 {
		t.Errorf("%d give-back rows summing %d, want one of 120", n, sum)
	}
	if left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); left != 240 {
		t.Errorf("%d minutes left, want 240", left)
	}
}

// coveredRoomBooking books 2 h of a 4 h allowance and returns the booking.
func coveredRoomBooking(t *testing.T, r *roomCheckoutRig) int64 {
	t.Helper()
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	tok, _ := r.hold(r.cust, url.Values{"length": {"120"}})
	if status, loc := r.checkout(r.cust, tok, nil); status != http.StatusSeeOther || !strings.Contains(loc, "step=booked") {
		t.Fatalf("confirm: %d %q", status, loc)
	}
	return count(t, r.e, `SELECT max(id) FROM cb_bookings`)
}

func cancelRoom(r *roomCheckoutRig, booking int64, extra url.Values) {
	f := url.Values{"room_booking": {strconv.FormatInt(booking, 10)}}
	for k, v := range extra {
		f[k] = v
	}
	r.cust.post("/cancel", f)
}

func TestMixedPaymentCancelInTimeReturnsHours(t *testing.T) {
	r := newRoomCheckoutRig(t)
	b := coveredRoomBooking(t, r)
	if left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); left != 120 {
		t.Fatalf("%d minutes left after the booking, want 120", left)
	}
	cancelRoom(r, b, nil)
	if n, sum := hourReturns(t, r.e, b); n != 1 || sum != 120 {
		t.Errorf("%d give-back rows summing %d, want one of 120", n, sum)
	}
	cancelRoom(r, b, nil)
	tick(time.Minute)
	if n, _ := hourReturns(t, r.e, b); n != 1 {
		t.Errorf("%d give-back rows after a replay", n)
	}
	if left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); left != 240 {
		t.Errorf("%d minutes left, want 240", left)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'session'`); n != 0 {
		t.Errorf("%d session credit rows", n)
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls: a covered booking has nothing to refund", len(r.st.calls))
	}
}

func TestMixedPaymentLateCancelReturnsNothing(t *testing.T) {
	r := newRoomCheckoutRig(t)
	b := coveredRoomBooking(t, r)
	seed(t, r.e, `UPDATE cb_bookings SET starts_at = now() + interval '2 hours', ends_at = now() + interval '4 hours' WHERE id = $1`, b)
	seed(t, r.e, `UPDATE cb_room_hours SET cancel_window_hours = 24 WHERE room_id = $1`, r.room)
	cancelRoom(r, b, url.Values{"late": {"1"}})
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'late_cancelled'`, b); n != 1 {
		t.Fatal("not a late cancel")
	}
	tick(time.Minute)
	if n, _ := hourReturns(t, r.e, b); n != 0 {
		t.Errorf("%d give-back rows for a late cancel", n)
	}
}

func TestMixedPaymentLotEndedReturnsNothing(t *testing.T) {
	r := newRoomCheckoutRig(t)
	b := coveredRoomBooking(t, r)
	seed(t, r.e, `UPDATE cb_credits SET expires_at = now() - interval '1 hour' WHERE kind = 'hour'`)
	cancelRoom(r, b, nil)
	tick(time.Minute)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled'`, b); n != 1 {
		t.Fatal("not cancelled")
	}
	if n, _ := hourReturns(t, r.e, b); n != 0 {
		t.Errorf("%d give-back rows after the lot ended", n)
	}
}

// A covered day cancelled by the studio goes back to the plan, not to the
// session credits.
func TestMixedPaymentStudioCancelReturnsTheDay(t *testing.T) {
	r, _ := dayHoldRig(t, 3)
	if res := r.cust.post("/checkout", r.form(nil)); !strings.Contains(res.Headers["Location"], "step=booked") {
		t.Fatalf("confirm: %q", res.Headers["Location"])
	}
	studioCancel(t, r.d.sessions[0])
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'day' AND reason = 'cancel' AND delta = 1`); n != 1 {
		t.Errorf("%d day give-backs, want 1", n)
	}
	if left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'day'`); left != 1 {
		t.Errorf("%d days left, want 1 (3 granted, 3 spent, 1 back)", left)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'session'`); n != 0 {
		t.Errorf("%d session credit rows", n)
	}
	studioCancel(t, r.d.sessions[0])
	tick(time.Minute)
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'day' AND reason = 'cancel'`); n != 1 {
		t.Errorf("%d day give-backs after a replay", n)
	}
}

// A payment that arrives after the hold lapsed and its hour went back is
// refunded (the card part), the booking is not made again.
func TestMixedPaymentLatePaymentIsRefunded(t *testing.T) {
	r := newRoomRig(t)
	hookEnv(r.e)
	g := &roomGrantRig{roomRig: r, bh: withBookHost(t), st: useStripe(t)}
	seed(t, r.e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	g.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_room1"}`}
	g.cust = addCustomer(t, r.e, true)
	planOf(t, r.e, g.cust, 4, 60, 20, "active")
	g.held = r.hold(t, g.cust, r.at(10, 0), 120)
	if g.held.Reason != "ok" || g.held.Use != 60 || g.held.Card != 2000 {
		t.Fatalf("%+v", g.held)
	}
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_room1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_room1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, g.held.PurchaseID)
	g.lapse(t)
	tick(time.Minute)
	if n, sum := hourReturns(t, r.e, g.held.BookingID); n != 1 || sum != 60 {
		t.Fatalf("%d give-back rows summing %d before the payment, want one of 60", n, sum)
	}
	if out := g.pay(t, "evt_mx9"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 2000 AND hold_expires_at IS NULL`, g.held.BookingID); n != 1 {
		t.Error("the card part is not refunded on a cancelled booking")
	}
	if g.refundCalls() != 1 {
		t.Errorf("%d refund calls, want 1", g.refundCalls())
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booking_failed_refunded' AND ref_id = $1`, g.held.BookingID); n != 1 {
		t.Error("no booking_failed_refunded mail")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked'`); n != 0 {
		t.Error("the booking was made again")
	}
	if n, _ := hourReturns(t, r.e, g.held.BookingID); n != 1 {
		t.Errorf("%d give-back rows, want 1", n)
	}
	if left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`); left != 60 {
		t.Errorf("%d minutes left, want 60", left)
	}
}
