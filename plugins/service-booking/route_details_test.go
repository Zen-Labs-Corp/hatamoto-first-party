package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestGuestFrom(t *testing.T) {
	ok := func() url.Values {
		return url.Values{"name": {" Ana Lopez "}, "email": {"ana@example.test"}, "phone": {"+44 7700 900000"}, "policy": {"1"}, "optin": {"1"}}
	}
	g, good := guestFrom(ok(), true)
	if !good || g.Name != "Ana Lopez" || g.Email != "ana@example.test" || !g.OptIn {
		t.Fatalf("valid form = %+v, %v", g, good)
	}
	for name, edit := range map[string]func(url.Values){
		"no name":      func(v url.Values) { v.Set("name", "") },
		"control name": func(v url.Values) { v.Set("name", "A\x00b") },
		"long name":    func(v url.Values) { v.Set("name", strings.Repeat("a", 101)) },
		"no email":     func(v url.Values) { v.Set("email", "") },
		"bad email":    func(v url.Values) { v.Set("email", "ana@") },
		"long phone":   func(v url.Values) { v.Set("phone", strings.Repeat("1", 41)) },
		"no policy":    func(v url.Values) { v.Del("policy") },
		"policy off":   func(v url.Values) { v.Set("policy", "0") },
	} {
		v := ok()
		edit(v)
		if _, good := guestFrom(v, true); good {
			t.Errorf("%s passed", name)
		}
	}
	v := ok()
	v.Del("optin")
	if g, _ := guestFrom(v, true); g.OptIn {
		t.Error("opt-in is on without the box")
	}
}

func TestGuestFromPaidNeedsNoPolicy(t *testing.T) {
	v := url.Values{"name": {"Ana Lopez"}, "email": {"ana@example.test"}}
	if _, good := guestFrom(v, false); !good {
		t.Error("a paid visit needs no policy tick on the details form")
	}
	if _, good := guestFrom(v, true); good {
		t.Error("an unpaid visit passed without the policy tick")
	}
}

// paidSalon is holdSalon with a deposit on "colour" (25% of 80.00) and the
// Stripe keys set.
func paidSalon(t *testing.T) *pgEnvT {
	t.Helper()
	e := holdSalon(t)
	seed(t, e, `UPDATE sbk_services SET payment_mode = 'deposit', price_from_cents = 8000 WHERE service_id = 'colour'`)
	e.settings = withStripeKeys(`{}`)
	return e
}

// A paid visit saves the server's plan and waits for the pay step: tampered
// payment fields change nothing, /book/confirm does not confirm it, and the
// details form needs no policy tick.
func TestPGDetailsPaidPlanFromServer(t *testing.T) {
	e := paidSalon(t)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	form := detailsForm(tok, url.Values{"amount": {"1"}, "service": {"x"}, "ref": {"y"}, "payment_mode": {"none"},
		"deposit_cents": {"1"}, "noshow_fee_cents": {"1"}})
	form.Del("policy")
	u := postDetails(t, form)
	if u.Path != pathDetails || u.Query().Get("t") != tok || u.Query().Get("step") != "" {
		t.Fatalf("paid details = %s, want the pay step at the details page", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'held' AND payment_mode = 'deposit' AND deposit_cents = 2000
      AND noshow_fee_cents = 0 AND policy_accepted_at IS NULL AND paid_cents = 0`); n != 1 {
		t.Error("the held booking does not carry the server's plan")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed'`); n != 0 {
		t.Error("a paid booking was confirmed by the details post")
	}
	// A repeated post reads the booking written first.
	if again := postDetails(t, form); again.Path != pathDetails || again.Query().Get("step") != "" {
		t.Errorf("repeated paid post = %s", again)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 1 {
		t.Errorf("%d bookings, want 1", n)
	}
	// /book/confirm never confirms an unpaid paid booking.
	res, err := serve(formPost(routeConfirm, routeConfirm, url.Values{"t": {tok}}))
	if err != nil || res.Status != 303 {
		t.Fatalf("confirm route: %d %v", res.Status, err)
	}
	if loc := res.Headers["Location"]; !strings.HasPrefix(loc, pathDetails+"?t=") {
		t.Errorf("confirm answered %s, want the details page", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed'`) + count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id IS NOT NULL`); n != 0 {
		t.Error("/book/confirm confirmed a paid booking")
	}
}

func TestPGDetailsPaidWithoutKeysCallsToBook(t *testing.T) {
	e := paidSalon(t)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	e.settings = ""
	if u := postDetails(t, detailsForm(tok, nil)); u.Path != pathSlots || u.Query().Get("step") != stepCall {
		t.Errorf("no keys = %s, want step=call", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 0 {
		t.Error("a booking was written without keys")
	}
}

func TestPGDetailsCardPlanAndUnpaidUnchanged(t *testing.T) {
	e := paidSalon(t)
	seed(t, e, `UPDATE sbk_services SET payment_mode = 'card', noshow_fee_cents = 2500, price_from_cents = 8000 WHERE service_id = 'colour'`)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	if u := postDetails(t, detailsForm(tok, nil)); u.Path != pathDetails {
		t.Fatalf("card details = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE payment_mode = 'card' AND deposit_cents = 0 AND noshow_fee_cents = 2500 AND fee_agreed_at IS NULL`); n != 1 {
		t.Error("the card plan was not stored")
	}
	// An unpaid service still confirms on the details post and takes the tick.
	tok2 := postHold(t, holdForm([]string{"cut"}, "2", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	noTick := detailsForm(tok2, nil)
	noTick.Del("policy")
	if u := postDetails(t, noTick); u.Path != pathDetails || u.Query().Get("step") != stepFix {
		t.Errorf("unpaid without the tick = %s", u)
	}
	if u := postDetails(t, detailsForm(tok2, nil)); u.Path != pathConfirmed {
		t.Errorf("unpaid details = %s, want confirmed", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed' AND payment_mode = 'none' AND policy_accepted_at IS NOT NULL`); n != 1 {
		t.Error("the unpaid booking lost its policy time")
	}
}

// The details page of a paid visit has no policy tick (the pay step carries
// it) and a Continue button; the unpaid page keeps both.
func TestPGPageDetailsPaidHasNoPolicy(t *testing.T) {
	paidSalon(t)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	if b.Type != "sbk_details" || b.Content["policy"] != nil || b.Content["submit"] != "Continue" {
		t.Fatalf("paid content = %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_details", b.Content)
	if strings.Contains(html, `name="policy"`) || strings.Contains(html, `class="sbk-policy"`) || !strings.Contains(html, `<button type="submit">Continue</button>`) {
		t.Errorf("paid details html:\n%s", html)
	}
	if got := renderPath(t, pathDetails, map[string]string{"t": tok, "step": stepFix}); got.Content["problem"] != "Please check your name and a valid email address." {
		t.Errorf("paid fix message = %v", got.Content["problem"])
	}
}
