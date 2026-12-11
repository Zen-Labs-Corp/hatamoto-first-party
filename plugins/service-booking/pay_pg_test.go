package main

import (
	"net/http"
	"net/url"
	"testing"
)

const sessions = "POST /v1/checkout/sessions"

// payBooking holds the slot and saves the details of a service with the given
// rule, and returns the hold token and the booking id. The booking is held
// with its plan stored, as the details step leaves it.
func payBooking(t *testing.T, e *pgEnvT, setSQL string) (token string, id int64) {
	t.Helper()
	seed(t, e, `UPDATE sbk_services SET price_from_cents = 8000, `+setSQL+` WHERE service_id = 'cut'`)
	hold := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t)))
	token = hold.Query().Get("t")
	if u := postDetails(t, detailsForm(token, url.Values{"policy": {""}})); u.Path != pathDetails || u.Query().Get("step") != "" {
		t.Fatalf("details = %s", u)
	}
	id = count(t, e, `SELECT id FROM sbk_bookings WHERE status = 'held' AND parent_booking_id IS NULL`)
	if id == 0 {
		t.Fatal("no held booking")
	}
	return token, id
}

func postPay(t *testing.T, v url.Values) (int, *url.URL) {
	t.Helper()
	res, err := serve(formPost(routePay, routePay, v))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusSeeOther {
		return res.Status, nil
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return res.Status, u
}

func depositSalon(t *testing.T) (*pgEnvT, *fakeStripe, string, int64) {
	t.Helper()
	e := holdSalon(t)
	fs := withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'deposit', deposit_percent = 25`)
	return e, fs, tok, id
}

func TestPayDepositCreatesSession(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	code, u := postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	if code != http.StatusSeeOther || u.Path != pathDetails || u.Query().Get("t") != tok || u.Query().Get("step") != "" {
		t.Fatalf("pay = %d %v", code, u)
	}
	calls := fs.calls(sessions)
	if len(calls) != 1 {
		t.Fatalf("%d session calls", len(calls))
	}
	c := calls[0]
	if c.Form.Get("mode") != "payment" || c.Form.Get("line_items[0][price_data][unit_amount]") != "2000" ||
		c.Form.Get("line_items[0][price_data][currency]") != "eur" || c.Idem != "sbk-deposit-"+itoa(id)+"-0" {
		t.Errorf("session form %v idem %q", c.Form, c.Idem)
	}
	if c.Form.Get("metadata[sbk_kind]") != "deposit" || c.Form.Get("client_reference_id") == "" {
		t.Errorf("metadata %v", c.Form)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'deposit' AND status = 'pending'
      AND amount_cents = 2000 AND currency = 'EUR' AND stripe_session_id = 'cs_test_fake1' AND checkout_url LIKE 'https://checkout.stripe.com/%'`, id); n != 1 {
		t.Error("the pending row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held' AND policy_accepted_at IS NOT NULL AND fee_agreed_at IS NULL`, id); n != 1 {
		t.Error("the booking is not held with the policy accepted")
	}
}

func TestPayExtendsHoldAndCells(t *testing.T) {
	e, _, tok, _ := depositSalon(t)
	before := count(t, e, `SELECT count(*) FROM sbk_holds WHERE expires_at < now() + interval '15 minutes'`)
	if before != 1 {
		t.Fatalf("the hold is not short before the pay step: %d", before)
	}
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	// The plugin clock is 2027-01-01 12:00: the session lives 31 minutes, the hold 2 more.
	const want = `'2027-01-01 12:33:00+00'`
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE expires_at = `+want); n != 1 {
		t.Error("the hold was not extended to the session end plus two minutes")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE hold_id IS NOT NULL AND booking_id IS NULL AND expires_at <> `+want); n != 0 {
		t.Errorf("%d cells of the hold were not extended", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE hold_id IS NOT NULL AND expires_at = `+want); n == 0 {
		t.Error("no cell was extended")
	}
}

func TestPayTamperedFieldsIgnored(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	v := url.Values{"t": {tok}, "agree": {"1"}, "amount": {"1"}, "service": {"colour"}, "ref": {"X"}, "kind": {"card"}, "payment_mode": {"none"}, "currency": {"USD"}}
	if code, _ := postPay(t, v); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	f := fs.calls(sessions)[0].Form
	if f.Get("line_items[0][price_data][unit_amount]") != "2000" || f.Get("line_items[0][price_data][currency]") != "eur" ||
		f.Get("metadata[sbk_kind]") != "deposit" || f.Get("mode") != "payment" {
		t.Errorf("a tampered field reached Stripe: %v", f)
	}
	ref := f.Get("client_reference_id")
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND ref = $2`, id, ref); n != 1 {
		t.Errorf("ref %q is not the booking's", ref)
	}
}

func TestPayReusesOpenSession(t *testing.T) {
	e, fs, tok, _ := depositSalon(t)
	for range 2 {
		if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
			t.Fatal(code)
		}
	}
	if n := len(fs.calls(sessions)); n != 1 {
		t.Errorf("%d session calls, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments`); n != 1 {
		t.Errorf("%d payment rows, want 1", n)
	}
}

func TestPayRestartAfterExpiryNewKey(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	seed(t, e, `UPDATE sbk_payments SET status = 'expired', session_expires_at = now() - interval '1 minute'`)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	calls := fs.calls(sessions)
	if len(calls) != 2 || calls[0].Idem != "sbk-deposit-"+itoa(id)+"-0" || calls[1].Idem != "sbk-deposit-"+itoa(id)+"-1" {
		t.Errorf("session calls %+v", calls)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status = 'pending'`); n != 1 {
		t.Errorf("%d pending rows, want 1", n)
	}
}

func TestPayCardCreatesCustomerOnce(t *testing.T) {
	e := holdSalon(t)
	fs := withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	seed(t, e, `UPDATE sbk_payments SET status = 'expired', session_expires_at = now() - interval '1 minute'`)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	if n := len(fs.calls("POST /v1/customers")); n != 1 {
		t.Errorf("%d customers created, want 1", n)
	}
	calls := fs.calls(sessions)
	if len(calls) != 2 {
		t.Fatalf("%d sessions", len(calls))
	}
	f := calls[0].Form
	if f.Get("mode") != "setup" || f.Get("customer") != "cus_fake1" || f.Get("payment_method_types[0]") != "card" ||
		f.Get("custom_text[submit][message]") != "If you miss the visit without cancelling, a 30 EUR no-show fee is charged." ||
		calls[0].Idem != "sbk-card-"+itoa(id)+"-0" {
		t.Errorf("setup form %v idem %q", f, calls[0].Idem)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND stripe_customer_id = 'cus_fake1' AND fee_agreed_at IS NOT NULL AND policy_accepted_at IS NOT NULL`, id); n != 1 {
		t.Error("the customer and the agreement are not stored")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE kind = 'card' AND amount_cents = 0`); n != 2 {
		t.Error("card rows are not recorded with no amount")
	}
}

func TestPayNeedsAgree(t *testing.T) {
	e, fs, tok, _ := depositSalon(t)
	for _, v := range []url.Values{{"t": {tok}}, {"t": {tok}, "agree": {"0"}}, {"t": {tok}, "agree": {"on"}}} {
		code, u := postPay(t, v)
		if code != http.StatusSeeOther || u.Path != pathDetails || u.Query().Get("step") != "agree" {
			t.Errorf("no agree = %d %v", code, u)
		}
	}
	if fs.total() != 0 || count(t, e, `SELECT count(*) FROM sbk_payments`) != 0 {
		t.Error("a post without the tick reached Stripe or the books")
	}
}

func TestPayWithoutKeysCalls(t *testing.T) {
	e, fs, tok, _ := depositSalon(t)
	e.settings = `{}`
	code, u := postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	if code != http.StatusSeeOther || u.Path != pathSlots || u.Query().Get("step") != stepCall {
		t.Errorf("no keys = %d %v", code, u)
	}
	if fs.total() != 0 {
		t.Error("Stripe was called without keys")
	}
}

func TestPayStripeDownKeepsHeld(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	fs.failPath(sessions, 503, `{"error":{"message":"`+fakeKey+`"}}`)
	res, err := serve(formPost(routePay, routePay, url.Values{"t": {tok}, "agree": {"1"}}))
	if err != nil || res.Status != http.StatusServiceUnavailable {
		t.Fatalf("stripe down = %d %v", res.Status, err)
	}
	if res.Body != "Service Unavailable" {
		t.Errorf("body %q", res.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments`); n != 0 {
		t.Error("a row was written")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings b JOIN sbk_holds h ON h.id = b.hold_id WHERE b.id = $1 AND b.status = 'held' AND h.expires_at > now()`, id); n != 1 {
		t.Error("the hold is not live")
	}
	fs.clearFail(sessions)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther || len(fs.calls(sessions)) != 2 {
		t.Error("a retry after the outage does not start the payment")
	}
}

// Starting payment again and again must not keep a slot blocked or open
// Stripe sessions without end: three sessions per booking, and none once the
// hold is older than an hour.
func TestPayCapsSessionsPerBooking(t *testing.T) {
	e, fs, tok, _ := depositSalon(t)
	for i := 0; i < 3; i++ {
		if code, u := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther || u.Query().Get("step") == stepGone {
			t.Fatalf("session %d: %d %v", i+1, code, u)
		}
		seed(t, e, `UPDATE sbk_payments SET status = 'expired', session_expires_at = now() - interval '1 minute'`)
	}
	if _, u := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); u == nil || u.Query().Get("step") != stepGone {
		t.Errorf("a 4th session was not refused: %v", u)
	}
	if n := len(fs.calls(sessions)); n != 3 {
		t.Errorf("%d session calls, want 3", n)
	}
}

func TestPayCapsHoldAge(t *testing.T) {
	e, fs, tok, _ := depositSalon(t)
	seed(t, e, `UPDATE sbk_holds SET created_at = now() - interval '61 minutes'`)
	if _, u := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); u == nil || u.Query().Get("step") != stepGone {
		t.Errorf("an old hold opened a session: %v", u)
	}
	if n := len(fs.calls(sessions)); n != 0 {
		t.Errorf("%d session calls", n)
	}
}
