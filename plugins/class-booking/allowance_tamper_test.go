package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A4: amounts, units and percent are the server's. Fields a client adds to the
// hold or checkout forms change nothing that is stored or sent to Stripe.
func TestRoomHoldIgnoresPlanFieldsFromTheForm(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 60, 20, "active") // 1 h left, 2 h cost 4000 at the member price
	tok, loc := r.hold(r.cust, url.Values{"length": {"120"}, "price_cents": {"1"}, "amount": {"1"}, "allowance_used": {"999"},
		"card_amount": {"0"}, "percent": {"100"}, "use": {"999"}})
	if tok == "" {
		t.Fatalf("hold refused: %q", loc)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE room_id IS NOT NULL AND allowance_used = 60 AND card_amount = 2000 AND price_cents = 2000`); n != 1 {
		t.Error("the stored booking is not the server's computation")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'pending' AND amount_cents = 2000`); n != 1 {
		t.Error("the purchase is not the card part the server computed")
	}
	if n := count(t, r.e, `SELECT -sum(delta) FROM cb_credits WHERE kind = 'hour' AND delta < 0`); n != 60 {
		t.Errorf("%d minutes spent", n)
	}
	status, loc := r.checkout(r.cust, tok, url.Values{"amount": {"1"}, "unit_amount": {"1"}})
	if status != http.StatusSeeOther || strings.Contains(loc, "e=") {
		t.Fatalf("checkout: %d %q", status, loc)
	}
	if f := r.st.calls[0].form(); f.Get("line_items[0][price_data][unit_amount]") != "2000" {
		t.Errorf("Stripe amount %q", f.Get("line_items[0][price_data][unit_amount]"))
	}
}

func TestDayHoldIgnoresPlanFieldsFromTheForm(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	st := useStripe(t)
	seed(t, e, `INSERT INTO cb_stripe_state (id, mode) VALUES (1, 'test') ON CONFLICT DO NOTHING`)
	st.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_day1","url":"https://checkout.stripe.com/c/pay/cs_test_day1"}`}
	d := seedDeskDays(t, e, 3, 4)
	id := addCustomer(t, e, true)
	cust := signedIn(t, e, id)
	dayPlanOf(t, e, id, 6, 1, 20, "active") // one plan day left, a day costs 2000 at the member price
	form := daysForm(url.Values{"dates": {strings.Join(d.dates, ",")}, "price_cents": {"1"}, "amount": {"1"}, "allowance_used": {"999"},
		"card_amount": {"0"}, "percent": {"100"}, "use": {"999"}})
	res := cust.post("/days/hold", form)
	u, _ := url.Parse(res.Headers["Location"])
	tok := u.Query().Get("hold")
	if tok == "" {
		t.Fatalf("hold refused: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE allowance_used = 1`); n != 1 {
		t.Error("not exactly one covered day")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE allowance_used = 0 AND card_amount = 2000 AND price_cents = 2000`); n != 2 {
		t.Error("the other days are not card days at the server's member price")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE status = 'pending' AND amount_cents = 4000`); n != 1 {
		t.Error("the purchase is not the card part")
	}
	cust.post("/checkout", url.Values{"hold": {tok}, "terms": {"1"}, "amount": {"1"}, "unit_amount": {"1"}})
	f := st.calls[0].form()
	if f.Get("line_items[0][price_data][unit_amount]") != "2000" || f.Get("line_items[1][price_data][unit_amount]") != "2000" || f.Has("line_items[2][quantity]") {
		t.Errorf("Stripe form %v", f)
	}
}

// A plan that is past due, or whose period is over, spends nothing and pays the
// public price, on the page and in the hold.
func TestUnspendablePlanPaysThePublicPrice(t *testing.T) {
	for name, tc := range map[string]struct{ status, period string }{
		"past due":     {"past_due", "now() + interval '20 days'"},
		"period ended": {"active", "now() - interval '1 day'"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRoomCheckoutRig(t)
			ms := planOf(t, r.e, r.cust.id, 4, 240, 20, tc.status)
			seed(t, r.e, `UPDATE cb_memberships SET current_period_end = `+tc.period+` WHERE id = $1`, ms)
			key, _ := signingKey()
			sess := &customerSession{CustomerID: r.cust.id, CSRF: "c5"}
			c, err := roomBookContent(roomQuery(r.roomRig, nil), sess, r.s, key)
			if err != nil {
				t.Fatal(err)
			}
			if c["allowance"] != nil || c["total"] != "EUR 50" {
				t.Errorf("summary = %v", c)
			}
			tok, _ := r.hold(r.cust, url.Values{"length": {"120"}})
			if tok == "" {
				t.Fatal("hold refused")
			}
			if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE room_id IS NOT NULL AND allowance_used = 0 AND card_amount = 5000`); n != 1 {
				t.Error("the booking spent plan hours or took a discount")
			}
			if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE delta < 0`); n != 0 {
				t.Error("a spend row was written")
			}
		})
	}
}

func TestHoldTokenOfAnotherCustomerIsRefused(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	tok, _ := r.hold(r.cust, url.Values{"length": {"60"}})
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	if status, _ := r.checkout(other, tok, nil); status != http.StatusForbidden {
		t.Errorf("checkout by another customer: %d", status)
	}
	key, _ := signingKey()
	pid, _ := verifyID(key, "rhold", tok)
	c, err := roomBookContent(map[string]string{"step": "details", "hold": tok}, &customerSession{CustomerID: other.id, CSRF: "x"}, r.s, key)
	if err != nil {
		t.Fatal(err)
	}
	if c["screen"] != "closed" || c["allowance"] != nil || pid == 0 {
		t.Errorf("another customer sees %v", c)
	}
}

func TestRoomHoldLengthMustBeAStep(t *testing.T) {
	r := newRoomCheckoutRig(t)
	planOf(t, r.e, r.cust.id, 4, 240, 0, "active")
	for _, l := range []string{"7", "125", "0", "-60"} {
		if tok, _ := r.hold(r.cust, url.Values{"length": {l}}); tok != "" {
			t.Errorf("length %s was held", l)
		}
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE delta < 0`); n != 0 {
		t.Error("a refused length spent hours")
	}
}
