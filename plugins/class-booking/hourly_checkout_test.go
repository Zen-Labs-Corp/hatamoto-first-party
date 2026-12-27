package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
)

// roomCheckoutRig is an hourly room, a signed-in customer with accepted terms
// and Stripe answering.
type roomCheckoutRig struct {
	*roomRig
	st   *stripeFake
	cust *pgCustomer
}

func newRoomCheckoutRig(t *testing.T) *roomCheckoutRig {
	t.Helper()
	r := newRoomRig(t)
	hookEnv(r.e)
	withBookHost(t)
	st := useStripe(t)
	seed(t, r.e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_room1","url":"https://checkout.stripe.com/c/pay/cs_test_room1"}`}
	return &roomCheckoutRig{roomRig: r, st: st, cust: signedIn(t, r.e, addCustomer(t, r.e, true))}
}

// hold posts the hold form of the customer and returns the token of the hold
// ("" when it was refused) and the answer.
func (r *roomCheckoutRig) hold(c *pgCustomer, extra url.Values) (string, string) {
	res := c.post("/rooms/hold", roomForm(r.roomRig, extra))
	u, _ := url.Parse(res.Headers["Location"])
	return u.Query().Get("hold"), res.Headers["Location"]
}

func (r *roomCheckoutRig) checkout(c *pgCustomer, tok string, extra url.Values) (int, string) {
	f := url.Values{"room_hold": {tok}, "terms": {"1"}}
	for k, v := range extra {
		f[k] = v
	}
	res := c.post("/checkout", f)
	return res.Status, res.Headers["Location"]
}

// ISC-7: the Checkout amount is the price the hold stored, which is the price
// of the room's rules, whatever else the forms carry.
func TestRoomCheckoutAmountIsServerPrice(t *testing.T) {
	r := newRoomCheckoutRig(t)
	want := slots.Price(2*time.Hour, 2500, nil, nil)
	tok, loc := r.hold(r.cust, url.Values{"length": {"120"}, "price": {"1"}, "amount": {"1"}})
	if tok == "" {
		t.Fatalf("hold refused: %q", loc)
	}
	status, loc := r.checkout(r.cust, tok, url.Values{"price": {"1"}, "amount": {"1"}, "unit_amount": {"1"}, "amount_cents": {"1"}, "currency": {"usd"}})
	if status != http.StatusSeeOther || !strings.Contains(loc, "step=details") || strings.Contains(loc, "e=") {
		t.Fatalf("checkout: %d %q", status, loc)
	}
	if len(r.st.calls) != 1 {
		t.Fatalf("%d Stripe calls, want 1", len(r.st.calls))
	}
	f := r.st.calls[0].form()
	pid := count(t, r.e, `SELECT max(id) FROM cb_purchases`)
	if f.Get("line_items[0][price_data][unit_amount]") != "5000" || f.Get("line_items[0][price_data][unit_amount]") != strconv.FormatInt(want, 10) ||
		f.Get("line_items[0][price_data][currency]") != "eur" || f.Get("line_items[0][quantity]") != "1" || f.Has("line_items[1][quantity]") {
		t.Errorf("form %v", f)
	}
	day, _ := time.Parse(dayLayout, r.day.Format(dayLayout))
	if name := f.Get("line_items[0][price_data][product_data][name]"); name != "Canal Room, "+day.Format("Mon 2 Jan")+" 10:00 to 12:00" {
		t.Errorf("line name %q", name)
	}
	spid := strconv.FormatInt(pid, 10)
	if f.Get("mode") != "payment" || f.Get("metadata[cb_purchase]") != spid || f.Get("payment_intent_data[metadata][cb_hold]") != spid || f.Get("client_reference_id") != spid ||
		!strings.Contains(f.Get("success_url"), "step=booked") || !strings.Contains(f.Get("cancel_url"), "step=details") {
		t.Errorf("form %v", f)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND stripe_checkout_id = 'cs_test_room1' AND checkout_url IS NOT NULL`, pid); n != 1 {
		t.Error("the Checkout was not stored")
	}
	// An open Checkout is not made twice.
	r.checkout(r.cust, tok, nil)
	if len(r.st.calls) != 1 {
		t.Errorf("%d Stripe calls after a repeat, want 1", len(r.st.calls))
	}
}

// The owner changing the price after the hold does not change the charge.
func TestRoomCheckoutKeepsHeldPrice(t *testing.T) {
	r := newRoomCheckoutRig(t)
	tok, _ := r.hold(r.cust, nil)
	seed(t, r.e, `UPDATE cb_room_hours SET hour_price = 9900 WHERE room_id = $1`, r.room)
	r.checkout(r.cust, tok, nil)
	if got := r.st.calls[0].form().Get("line_items[0][price_data][unit_amount]"); got != "2500" {
		t.Errorf("unit_amount %q, want the held 2500", got)
	}
}

// A tampered hold form is refused or priced by the room's own rules.
func TestRoomHoldTamper(t *testing.T) {
	r := newRoomCheckoutRig(t)
	seed(t, r.e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Garden Room', 2)`)
	other := count(t, r.e, `SELECT max(id) FROM cb_rooms`)
	seed(t, r.e, `INSERT INTO cb_room_hours (room_id, enabled, open_hours, hour_price, max_minutes) SELECT $1, true, open_hours, 4000, 480 FROM cb_room_hours WHERE room_id = $2`, other, r.room)
	refused := func(name string, extra url.Values) {
		t.Helper()
		if tok, loc := r.hold(r.cust, extra); tok != "" {
			t.Errorf("%s: a hold was made (%q)", name, loc)
		}
	}
	refused("too long", url.Values{"length": {"600"}})
	refused("before opening", url.Values{"time": {"06:00"}})
	refused("off step", url.Values{"time": {"10:07"}})
	refused("past day", url.Values{"day": {time.Now().UTC().AddDate(0, 0, -1).Format(dayLayout)}})
	refused("far future", url.Values{"day": {time.Now().UTC().AddDate(0, 0, 200).Format(dayLayout)}})
	refused("no room", url.Values{"room_id": {"99999"}})
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases`) + count(t, r.e, `SELECT count(*) FROM cb_bookings`); n != 0 {
		t.Fatalf("refused holds wrote %d rows", n)
	}
	// Another room id is that room's price, never the first room's.
	tok, _ := r.hold(r.cust, url.Values{"room_id": {strconv.FormatInt(other, 10)}, "length": {"60"}})
	if tok == "" {
		t.Fatal("hold of the other room refused")
	}
	r.checkout(r.cust, tok, nil)
	if got := r.st.calls[0].form().Get("line_items[0][price_data][unit_amount]"); got != "4000" {
		t.Errorf("other room unit_amount %q, want 4000", got)
	}
}

func TestRoomCheckoutRefusals(t *testing.T) {
	r := newRoomCheckoutRig(t)
	tok, _ := r.hold(r.cust, nil)
	// Another customer's session is refused, and nothing reaches Stripe.
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if status, _ := r.checkout(other, tok, nil); status != http.StatusForbidden {
		t.Errorf("another customer: %d", status)
	}
	// No session: sent to sign in. A bad csrf value is refused.
	if res, err := serve(publicReq("POST", "/checkout", nil, url.Values{"room_hold": {tok}, "terms": {"1"}}, nil)); err != nil || res.Status != http.StatusSeeOther || !strings.HasPrefix(res.Headers["Location"], "/signin") {
		t.Errorf("no session: %+v %v", res, err)
	}
	if status, _ := r.checkout(r.cust, tok, url.Values{"csrf": {"nope"}}); status != http.StatusForbidden {
		t.Errorf("bad csrf: %d", status)
	}
	// A day-hold token is not a room hold; a forged one goes to the rooms.
	if _, loc := r.checkout(r.cust, "1.00000000000000000000000000000000", nil); loc != "/meeting-rooms" {
		t.Errorf("forged token: %q", loc)
	}
	// Terms missing and not accepted before.
	seed(t, r.e, `DELETE FROM cb_terms_acceptances WHERE customer_id = $1`, r.cust.id)
	res := r.cust.post("/checkout", url.Values{"room_hold": {tok}})
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=details") || !strings.Contains(loc, "e=terms") {
		t.Errorf("no terms: %d %q", res.Status, loc)
	}
	// A lapsed hold goes back to /book with e=again.
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE customer_id = $1`, r.cust.id)
	if _, loc := r.checkout(r.cust, tok, nil); !strings.HasPrefix(loc, "/book?") || !strings.Contains(loc, "e=again") {
		t.Errorf("lapsed hold: %q", loc)
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls for refused posts", len(r.st.calls))
	}
}

func TestRoomCheckoutStripeErrorReleases(t *testing.T) {
	r := newRoomCheckoutRig(t)
	tok, _ := r.hold(r.cust, nil)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"500", `{}`}
	_, loc := r.checkout(r.cust, tok, nil)
	if !strings.HasPrefix(loc, "/meeting-rooms") || !strings.Contains(loc, "e=busy") {
		t.Errorf("%q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'cancelled'`, r.cust.id); n != 1 {
		t.Errorf("%d bookings released, want 1", n)
	}
	// The slot is free again.
	if res := r.roomRig.hold(t, addCustomer(t, r.e, true), r.at(10, 0), 60); res.Reason != "ok" {
		t.Errorf("slot after release: %+v", res)
	}
}

// use=desk books at once, owed at the desk: no Stripe call, the price kept.
func TestRoomCheckoutDesk(t *testing.T) {
	r := newRoomCheckoutRig(t)
	tok, _ := r.hold(r.cust, nil)
	status, loc := r.checkout(r.cust, tok, url.Values{"use": {"desk"}})
	if status != http.StatusSeeOther || !strings.Contains(loc, "step=booked") {
		t.Fatalf("desk: %d %q", status, loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked' AND source = 'desk' AND price_cents = 2500 AND hold_expires_at IS NULL AND purchase_id IS NULL`, r.cust.id); n != 1 {
		t.Error("not a booked desk booking at the held price")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'expired' AND product_id IS NULL`); n != 1 {
		t.Error("the hold purchase did not expire")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails queued, want 1", n)
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls for the desk", len(r.st.calls))
	}
	// The same post again changes nothing (the hold is gone).
	if _, loc := r.checkout(r.cust, tok, url.Values{"use": {"desk"}}); !strings.Contains(loc, "e=again") {
		t.Errorf("repeat: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("repeat queued mail: %d", n)
	}
	// With the desk off it is refused and the hold stays.
	tok2, _ := r.hold(r.cust, url.Values{"time": {"14:00"}})
	r.e.settings = strings.Replace(r.e.settings, "{", `{"pay_at_desk":false,`, 1)
	if _, loc := r.checkout(r.cust, tok2, url.Values{"use": {"desk"}}); !strings.Contains(loc, "e=pay") {
		t.Errorf("desk off: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'held'`, r.cust.id); n != 1 {
		t.Error("the hold did not stay")
	}
}

// One live room hold per customer, and a cap on unpaid desk bookings.
func TestRoomHoldOnePerCustomer(t *testing.T) {
	r := newRoomCheckoutRig(t)
	if tok, loc := r.hold(r.cust, nil); tok == "" {
		t.Fatalf("first hold refused: %q", loc)
	}
	tok, loc := r.hold(r.cust, url.Values{"time": {"14:00"}})
	if tok != "" || loc != "/account" {
		t.Errorf("second live hold: token %q, location %q", tok, loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND room_id IS NOT NULL`, r.cust.id); n != 1 {
		t.Errorf("%d room bookings, want 1", n)
	}
	// Another customer is not held up by it.
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if tok, _ := r.hold(other, url.Values{"time": {"14:00"}}); tok == "" {
		t.Error("another customer was refused")
	}
}

func TestRoomDeskBookingCap(t *testing.T) {
	r := newRoomCheckoutRig(t)
	for i := range 6 {
		tok, loc := r.hold(r.cust, url.Values{"time": {fmt.Sprintf("%02d:00", 8+2*i)}})
		if tok == "" {
			t.Fatalf("hold %d refused: %q", i, loc)
		}
		_, loc = r.checkout(r.cust, tok, url.Values{"use": {"desk"}})
		if limited := strings.Contains(loc, "e=limit"); limited != (i == 5) {
			t.Fatalf("desk %d: %q", i, loc)
		}
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND source = 'desk' AND status = 'booked'`, r.cust.id); n != 5 {
		t.Errorf("%d desk bookings, want 5", n)
	}
}
