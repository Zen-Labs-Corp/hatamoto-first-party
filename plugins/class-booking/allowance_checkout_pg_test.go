package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A room hold the plan covers in full is booked at once: no Stripe call, no
// paid 0.00 receipt, one booked mail.
func TestCoveredRoomHoldBooksWithoutStripe(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	tok, loc := r.hold(r.cust, url.Values{"length": {"120"}})
	if tok == "" {
		t.Fatalf("hold refused: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'pending' AND amount_cents = 0 AND product_id IS NULL`); n != 1 {
		t.Fatal("the hold is not a purchase of 0")
	}
	status, loc := r.checkout(r.cust, tok, url.Values{"use": {"desk"}})
	if status != http.StatusSeeOther || !strings.Contains(loc, "step=booked") {
		t.Fatalf("confirm: %d %q", status, loc)
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls for a covered booking", len(r.st.calls))
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked' AND source = 'membership' AND allowance_used = 120 AND purchase_id IS NULL AND hold_id IS NOT NULL AND hold_expires_at IS NULL`); n != 1 {
		t.Error("the booking is not booked")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails, want 1", n)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'expired' AND amount_cents = 0`); n != 1 {
		t.Error("the purchase did not expire")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'paid' AND amount_cents = 0 AND customer_id = $1`, r.cust.id); n != 0 {
		t.Errorf("%d paid purchases: /account would list a 0.00 receipt", n)
	}
	// A repeat finds nothing to book and sends no second mail.
	if _, loc := r.checkout(r.cust, tok, nil); !strings.Contains(loc, "e=again") {
		t.Errorf("repeat: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails after a repeat", n)
	}
}

func TestCoveredRoomHoldRefusals(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	tok, _ := r.hold(r.cust, url.Values{"length": {"60"}})
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if status, _ := r.checkout(other, tok, nil); status != http.StatusForbidden {
		t.Errorf("another customer: %d", status)
	}
	seed(t, r.e, `DELETE FROM cb_terms_acceptances WHERE customer_id = $1`, r.cust.id)
	res := r.cust.post("/checkout", url.Values{"room_hold": {tok}})
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=details") || !strings.Contains(loc, "e=terms") {
		t.Errorf("no terms: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`); n != 1 {
		t.Error("a refused confirm changed the hold")
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls", len(r.st.calls))
	}
}

// A mixed room hold pays its card part only, on a line that says so.
func TestMixedRoomCheckoutLine(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 60, 20, "active") // 1 h left, 2 h cost 4000 at the member price
	tok, _ := r.hold(r.cust, url.Values{"length": {"120"}})
	r.checkout(r.cust, tok, nil)
	if len(r.st.calls) != 1 {
		t.Fatalf("%d Stripe calls", len(r.st.calls))
	}
	f := r.st.calls[0].form()
	if f.Get("line_items[0][price_data][unit_amount]") != "2000" || !strings.HasPrefix(f.Get("line_items[0][price_data][product_data][name]"), "2 h at member rate, Canal Room, ") {
		t.Errorf("form %v", f)
	}
}

// dayHoldRig is three desk days, a member with one plan day left and Stripe
// answering.
func dayHoldRig(t *testing.T, left int) (*dayCheckoutRig, string) {
	t.Helper()
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	r := &dayCheckoutRig{e: e, st: useStripe(t)}
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	r.st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_day1","url":"https://checkout.stripe.com/c/pay/cs_test_day1"}`}
	r.d = seedDeskDays(t, e, 3, 4)
	id := addCustomer(t, e, true)
	r.cust = signedIn(t, e, id)
	dayPlanOf(t, e, id, 6, left, 20, "active") // a day costs 2000 at the member price
	r.hold = mustHold(t, id, r.d.dates)
	if r.hold.Reason != "ok" {
		t.Fatalf("%+v", r.hold)
	}
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	r.holdTk = signID(key, "hold", r.hold.PurchaseID)
	return r, r.holdTk
}

func TestMixedDayCheckoutLines(t *testing.T) {
	r, _ := dayHoldRig(t, 1)
	if r.hold.Use != 1 {
		t.Fatalf("use %d, want 1", r.hold.Use)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 4000`, r.hold.PurchaseID); n != 1 {
		t.Error("the purchase is not the two card days at the member price")
	}
	res := r.cust.post("/checkout", r.form(nil))
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=details") || strings.Contains(loc, "e=") {
		t.Fatalf("checkout: %d %q", res.Status, loc)
	}
	if len(r.st.calls) != 1 {
		t.Fatalf("%d Stripe calls", len(r.st.calls))
	}
	f := r.st.calls[0].form()
	for i := range 2 {
		p := "line_items[" + itoa(i) + "][price_data][unit_amount]"
		if f.Get(p) != "2000" {
			t.Errorf("%s = %q, want 2000", p, f.Get(p))
		}
	}
	if f.Has("line_items[2][quantity]") {
		t.Error("a line for the covered day")
	}
	for k, v := range f {
		if strings.HasSuffix(k, "[unit_amount]") && v[0] == "0" {
			t.Errorf("%s is 0", k)
		}
	}
	// The covered day is the first date; the lines are the other two.
	first := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE source = 'membership' AND allowance_used = 1 AND starts_at = (SELECT min(starts_at) FROM cb_bookings)`)
	if first != 1 {
		t.Error("the plan does not cover the first date")
	}
}

// Paying the card days by desk books the covered day with them and keeps it
// out of the day credits.
func TestMixedDayHoldLeftToTheDesk(t *testing.T) {
	r, _ := dayHoldRig(t, 1)
	res := r.cust.post("/checkout", r.form(url.Values{"use": {"desk"}}))
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=booked") {
		t.Fatalf("desk: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked' AND source = 'membership' AND allowance_used = 1 AND purchase_id IS NULL`); n != 1 {
		t.Error("the covered day is not booked")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked' AND source = 'desk'`); n != 2 {
		t.Error("the card days are not left to the desk")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE kind = 'session'`); n != 0 {
		t.Errorf("%d session credit rows", n)
	}
}

func TestCoveredDaysBookWithoutStripe(t *testing.T) {
	r, _ := dayHoldRig(t, 3)
	res := r.cust.post("/checkout", r.form(nil))
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=booked") {
		t.Fatalf("confirm: %d %q", res.Status, loc)
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls", len(r.st.calls))
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked' AND source = 'membership' AND allowance_used = 1`); n != 3 {
		t.Error("the three days are not booked")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails, want 1", n)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'paid' AND amount_cents = 0`); n != 0 {
		t.Error("a paid purchase of 0")
	}
}

func TestCoveredDaysRefusals(t *testing.T) {
	r, _ := dayHoldRig(t, 3)
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if res := other.post("/checkout", r.form(nil)); res.Status != http.StatusForbidden {
		t.Errorf("another customer: %d", res.Status)
	}
	seed(t, r.e, `DELETE FROM cb_terms_acceptances WHERE customer_id = $1`, r.cust.id)
	res := r.cust.post("/checkout", url.Values{"hold": {r.holdTk}})
	if loc := res.Headers["Location"]; !strings.Contains(loc, "step=details") || !strings.Contains(loc, "e=terms") {
		t.Errorf("no terms: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`); n != 3 {
		t.Error("a refused confirm changed the hold")
	}
	if len(r.st.calls) != 0 {
		t.Errorf("%d Stripe calls", len(r.st.calls))
	}
}
