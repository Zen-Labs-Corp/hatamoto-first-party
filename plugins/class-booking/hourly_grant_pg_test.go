package main

import (
	"strings"
	"testing"
)

// roomGrantRig is a held room booking (2 h at 25.00) whose Checkout is stored,
// with Stripe answering.
type roomGrantRig struct {
	*roomRig
	bh   *bookHost
	st   *stripeFake
	cust int64
	held roomHold
}

func newRoomGrantRig(t *testing.T) *roomGrantRig {
	t.Helper()
	r := newRoomRig(t)
	hookEnv(r.e)
	g := &roomGrantRig{roomRig: r, bh: withBookHost(t), st: useStripe(t)}
	seed(t, r.e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	g.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_room1"}`}
	g.cust = addCustomer(t, r.e, true)
	g.held = r.hold(t, g.cust, r.at(10, 0), 120)
	if g.held.Reason != "ok" {
		t.Fatalf("%+v", g.held)
	}
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_room1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_room1', checkout_expires_at = now() + interval '20 minutes' WHERE id = $1`, g.held.PurchaseID)
	return g
}

func (g *roomGrantRig) pay(t *testing.T, event string) string {
	t.Helper()
	return pgDeliver(t, event, "checkout.session.completed", sessionObject("cs_room1", g.held.PurchaseID, "payment", `,"customer":"cus_pg1","payment_intent":"pi_room1"`))
}

// lapse is what the tick does when the hold ran out before the payment came.
func (g *roomGrantRig) lapse(t *testing.T) {
	t.Helper()
	seed(t, g.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE id = $1`, g.held.BookingID)
	if err := dbExec(releaseHoldsSQL); err != nil {
		t.Fatal(err)
	}
	seed(t, g.e, `UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1`, g.held.PurchaseID)
}

func (g *roomGrantRig) refundCalls() int {
	n := 0
	for _, c := range g.st.calls {
		if strings.HasSuffix(c.url, "/v1/refunds") {
			n++
		}
	}
	return n
}

func TestRoomGrantOnTime(t *testing.T) {
	g := newRoomGrantRig(t)
	if out := g.pay(t, "evt_rg0"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND source = 'card' AND hold_expires_at IS NULL`, g.held.BookingID); n != 1 {
		t.Error("the held booking is not booked")
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid' AND product_id IS NULL`, g.held.PurchaseID); n != 1 {
		t.Error("the purchase is not paid")
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked' AND ref_id = $1`, g.held.BookingID); n != 1 {
		t.Error("no booked mail queued for the room booking")
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d credit rows for a room booking", n)
	}
}

// The payment arrives after the hold ran out and the slot is still free.
func TestRoomGrantLateSlotFree(t *testing.T) {
	g := newRoomGrantRig(t)
	g.lapse(t)
	if out := g.pay(t, "evt_rg1"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND hold_expires_at IS NULL AND cancelled_at IS NULL`, g.held.BookingID); n != 1 {
		t.Error("the lapsed booking was not booked again")
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked' AND ref_id = $1`, g.held.BookingID); n != 1 {
		t.Error("no booked mail")
	}
	if n := count(t, g.e, `SELECT hold_seq FROM cb_room_hours WHERE room_id = $1`, g.room); n != 2 {
		t.Errorf("hold_seq %d, want 2 (the hold and the rebook)", n)
	}
	// A replay after a crash changes nothing.
	seed(t, g.e, `DELETE FROM cb_webhook_events`)
	if out := g.pay(t, "evt_rg1"); out != `{"status":"known"}` {
		t.Errorf("replay: %s", out)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 || g.refundCalls() != 0 {
		t.Errorf("replay changed things: %d booked mails, %d refunds", n, g.refundCalls())
	}
	// The slot is busy again for others.
	if res := g.hold(t, addCustomer(t, g.e, true), g.at(10, 30), 60); res.Reason != "taken" {
		t.Errorf("a rebooked slot is %q, want taken", res.Reason)
	}
}

// Another customer holds the slot while the payment is on its way: refund in full.
func TestRoomGrantLateSlotTaken(t *testing.T) {
	g := newRoomGrantRig(t)
	g.lapse(t)
	other := addCustomer(t, g.e, true)
	if res := g.hold(t, other, g.at(11, 0), 60); res.Reason != "ok" { // overlaps 10:00-12:00
		t.Fatalf("%+v", res)
	}
	if out := g.pay(t, "evt_rg2"); out != `{"status":"granted"}` {
		t.Fatalf("%s", out)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 5000 AND hold_expires_at IS NULL`, g.held.BookingID); n != 1 {
		t.Error("the taken slot is not refunded the whole purchase")
	}
	if g.refundCalls() != 1 {
		t.Fatalf("%d refund calls, want 1", g.refundCalls())
	}
	var form string
	for _, c := range g.st.calls {
		if strings.HasSuffix(c.url, "/v1/refunds") {
			form = c.form().Encode()
		}
	}
	if !strings.Contains(form, "amount=5000") || !strings.Contains(form, "payment_intent=pi_room1") {
		t.Errorf("refund form %s", form)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booking_failed_refunded' AND ref_id = $1`, g.held.BookingID); n != 1 {
		t.Error("no booking_failed_refunded mail")
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d credit rows, want none (no -1 refund row for a room)", n)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE room_id = $1 AND status IN ('held', 'booked')`, g.room); n != 1 {
		t.Error("the other customer's hold was touched")
	}
	seed(t, g.e, `DELETE FROM cb_webhook_events`)
	g.pay(t, "evt_rg2")
	if g.refundCalls() != 1 || count(t, g.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booking_failed_refunded'`) != 1 {
		t.Error("a replay refunded or mailed again")
	}
	// A Stripe failure leaves the refund due for the tick.
	g2 := newRoomGrantRig(t)
	g2.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"500", `{}`}
	g2.lapse(t)
	if res := g2.hold(t, addCustomer(t, g2.e, true), g2.at(10, 0), 60); res.Reason != "ok" {
		t.Fatalf("%+v", res)
	}
	g2.pay(t, "evt_rg3")
	if n := count(t, g2.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND refund_state = 'due' AND refund_cents = 5000`, g2.held.BookingID); n != 1 {
		t.Error("a failed refund call is not left due")
	}
}

// G3: the tick ends the Checkout of a lapsed room hold, never of a live one.
func TestRoomLapsedCheckoutsListed(t *testing.T) {
	g := newRoomGrantRig(t)
	list := func() []int64 {
		var rows []struct {
			ID int64 `json:"id"`
		}
		if err := dbJSON(lapsedDayCheckoutsSQL, &rows); err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return ids
	}
	if ids := list(); len(ids) != 0 {
		t.Errorf("a live room hold is listed: %v", ids)
	}
	seed(t, g.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE id = $1`, g.held.BookingID)
	if ids := list(); len(ids) != 0 {
		t.Errorf("a lapsed but not yet released hold is listed: %v", ids)
	}
	if err := dbExec(releaseHoldsSQL); err != nil {
		t.Fatal(err)
	}
	if ids := list(); len(ids) != 1 || ids[0] != g.held.PurchaseID {
		t.Errorf("lapsed room purchase not listed: %v", ids)
	}
}

// A Checkout paid after "Let go of this room" is not kept without a booking:
// the place is booked again, or refunded when it was taken meanwhile.
func TestRoomGrantAfterRelease(t *testing.T) {
	g := newRoomGrantRig(t)
	var out struct{}
	if err := dbJSON(holdReleaseSQL, &out, g.held.PurchaseID, g.cust); err != nil {
		t.Fatal(err)
	}
	if got := g.pay(t, "evt_rr0"); got != `{"status":"granted"}` {
		t.Fatalf("%s", got)
	}
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND source = 'card'`, g.held.BookingID); n != 1 {
		t.Error("the paid release was not booked again")
	}
	// Taken meanwhile: refunded in full.
	g = newRoomGrantRig(t)
	if err := dbJSON(holdReleaseSQL, &out, g.held.PurchaseID, g.cust); err != nil {
		t.Fatal(err)
	}
	if res := g.hold(t, addCustomer(t, g.e, true), g.at(10, 0), 60); res.Reason != "ok" {
		t.Fatalf("slot after release: %q", res.Reason)
	}
	g.pay(t, "evt_rr1")
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state IN ('due', 'done') AND refund_cents = 5000`, g.held.BookingID); n != 1 {
		t.Error("the paid release was neither booked nor refunded")
	}
}

// A Checkout paid after "Pay at the desk" turns the desk booking into the card one.
func TestRoomGrantAfterDeskSwitch(t *testing.T) {
	g := newRoomGrantRig(t)
	var res struct {
		Reason string `json:"reason"`
	}
	if err := dbJSON(roomDeskSQL, &res, g.held.PurchaseID, g.cust, true, 1); err != nil || res.Reason != "ok" {
		t.Fatalf("desk switch: %v %q", err, res.Reason)
	}
	g.pay(t, "evt_rd0")
	if n := count(t, g.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND source = 'card' AND purchase_id = $2`, g.held.BookingID, g.held.PurchaseID); n != 1 {
		t.Error("the charge has no card booking")
	}
}
