package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
)

func giftSalon(t *testing.T) (*pgEnvT, *fakeStripe) {
	t.Helper()
	e := openPG(t)
	seedSalon(t, e)
	withSiteOrigin(t)
	fs := withFakeStripe(t, e)
	return e, fs
}

// buyForm is a complete buy form with a fresh form token.
func buyForm(t *testing.T, kv ...string) url.Values {
	t.Helper()
	v := url.Values{"ft": {raceFormToken(t)}, "amount": {"50"}, "buyer_name": {"Bea"}, "buyer_email": {"bea@example.test"},
		"to_name": {"Cy"}, "to_email": {"cy@example.test"}, "message": {"Enjoy"}, "send_on": {"2027-01-05"}}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			v.Del(kv[i])
		} else {
			v.Set(kv[i], kv[i+1])
		}
	}
	return v
}

func postBuy(t *testing.T, v url.Values) *url.URL {
	t.Helper()
	res, err := serve(formPost(routeVoucherBuy, routeVoucherBuy, v))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("buy route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestPGVoucherBuyCreatesPendingVoucherAndSession(t *testing.T) {
	e, fs := giftSalon(t)
	u := postBuy(t, buyForm(t))
	if u.Path != pathGifts || u.Query().Get("step") != "" || u.Query().Get("t") == "" {
		t.Fatalf("buy = %s", u)
	}
	id := count(t, e, `SELECT id FROM sbk_vouchers`)
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'pending' AND amount_cents = 5000 AND balance_cents = 0
      AND currency = 'EUR' AND buyer_email = 'bea@example.test' AND to_email = 'cy@example.test' AND send_on = '2027-01-05'
      AND expires_on = '2032-01-01' AND sold_by = 'online' AND form_token_hash IS NOT NULL`, id); n != 1 {
		t.Error("the pending voucher is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`) + count(t, e, `SELECT count(*) FROM sbk_mail_queue`); n != 0 {
		t.Error("a pending voucher has a ledger row or a mail")
	}
	calls := fs.calls(sessions)
	if len(calls) != 1 {
		t.Fatalf("%d session calls", len(calls))
	}
	c := calls[0]
	if c.Idem != "sbk-voucher-"+itoa(id)+"-0" || c.Form.Get("metadata[sbk_kind]") != "voucher" || c.Form.Get("metadata[sbk_ref]") != itoa(id) ||
		c.Form.Get("client_reference_id") != itoa(id) || c.Form.Get("line_items[0][price_data][unit_amount]") != "5000" ||
		c.Form.Get("line_items[0][price_data][currency]") != "eur" || c.Form.Get("mode") != "payment" {
		t.Errorf("session form %v idem %q", c.Form, c.Idem)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND kind = 'voucher' AND status = 'pending' AND booking_id IS NULL
      AND amount_cents = 5000 AND currency = 'EUR' AND method = 'card' AND stripe_session_id = 'cs_test_fake1'
      AND checkout_url LIKE 'https://checkout.stripe.com/%'`, id); n != 1 {
		t.Error("the pending purchase row is not as expected")
	}
	// The page the buyer lands on is the voucher's own.
	key, _ := hmacSecret()
	secret, ok := verifyToken(key, kindVoucher, u.Query().Get("t"))
	if !ok || count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE secret = $1`, secret) != 1 {
		t.Error("the redirect token does not open the voucher")
	}
}

func TestPGVoucherBuyForATreatment(t *testing.T) {
	e, fs := giftSalon(t)
	seed(t, e, `UPDATE sbk_services SET price_from_cents = 6800 WHERE service_id = 'cut'`)
	u := postBuy(t, buyForm(t, "amount", "", "service", "cut"))
	if u.Query().Get("step") != "" {
		t.Fatalf("buy = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE amount_cents = 6800 AND service_id = 'cut' AND service_name = 'Cut'`); n != 1 {
		t.Error("the voucher does not carry the treatment and its price")
	}
	if got := fs.calls(sessions)[0].Form.Get("line_items[0][price_data][unit_amount]"); got != "6800" {
		t.Errorf("session amount = %s", got)
	}
	// The treatment radio takes the treatment; it needs one.
	if u := postBuy(t, buyForm(t, "amount", "service")); u.Query().Get("step") != stepAmount {
		t.Errorf("treatment radio without a treatment: %s", u)
	}
	if u := postBuy(t, buyForm(t, "amount", "service", "service", "cut")); u.Query().Get("step") != "" {
		t.Errorf("treatment radio: %s", u)
	}
	// An amount ticked and then a treatment picked: the amount wins, the treatment is ignored.
	if u := postBuy(t, buyForm(t, "service", "cut")); u.Query().Get("step") != "" {
		t.Errorf("amount and treatment: %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE amount_cents = 5000 AND service_id IS NULL`); n != 1 {
		t.Errorf("an amount with a treatment picked made %d plain 50 vouchers, want 1", n)
	}
	// An unpriced or unknown service is refused.
	for _, svc := range []string{"colour", "nope"} {
		if u := postBuy(t, buyForm(t, "amount", "", "service", svc)); u.Query().Get("step") != stepFix {
			t.Errorf("service %s: %s", svc, u)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`); n != 3 {
		t.Errorf("%d vouchers", n)
	}
}

func TestPGVoucherBuyAmountRules(t *testing.T) {
	e, fs := giftSalon(t)
	for _, c := range []struct {
		name string
		kv   []string
	}{
		{"not listed", []string{"amount", "33"}},
		{"below the minimum", []string{"amount", "other", "custom", "5"}},
		{"above the maximum", []string{"amount", "other", "custom", "501"}},
		{"too many decimals", []string{"amount", "other", "custom", "12.345"}},
		{"words", []string{"amount", "other", "custom", "lots"}},
		{"none", []string{"amount", ""}},
	} {
		if u := postBuy(t, buyForm(t, c.kv...)); u.Path != pathGifts || u.Query().Get("step") != stepAmount {
			t.Errorf("%s: %s", c.name, u)
		}
	}
	if u := postBuy(t, buyForm(t, "amount", "other", "custom", "12.50")); u.Query().Get("step") != "" {
		t.Errorf("custom 12.50: %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE amount_cents = 1250`); n != 1 {
		t.Error("the custom amount is not stored in minor units")
	}
	if fs.total() != 1 {
		t.Errorf("%d Stripe calls, want 1", fs.total())
	}
}

func TestPGVoucherBuyRefusals(t *testing.T) {
	e, fs := giftSalon(t)
	for _, c := range []struct {
		name, step string
		kv         []string
	}{
		{"honeypot", stepFix, []string{"website", "x"}},
		{"stale form token", stepExpired, []string{"ft", "1.abc"}},
		{"no buyer address", stepFix, []string{"buyer_email", ""}},
		{"bad recipient address", stepFix, []string{"to_email", "not an address"}},
		{"no buyer name", stepFix, []string{"buyer_name", ""}},
		{"send date in the past", stepFix, []string{"send_on", "2026-12-31"}},
		{"send date past a year", stepFix, []string{"send_on", "2028-01-02"}},
		{"long message", stepFix, []string{"message", string(make([]byte, 0)) + longText(301)}},
	} {
		if u := postBuy(t, buyForm(t, c.kv...)); u.Path != pathGifts || u.Query().Get("step") != c.step {
			t.Errorf("%s: %s", c.name, u)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`); n != 0 || fs.total() != 0 {
		t.Errorf("%d vouchers, %d Stripe calls after refusals", n, fs.total())
	}
}

func longText(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

func TestPGVoucherBuyWithoutKeys(t *testing.T) {
	e := openPG(t)
	withSiteOrigin(t)
	if u := postBuy(t, buyForm(t)); u.Path != pathGifts || u.Query().Get("step") != stepCall {
		t.Errorf("no keys: %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`) + count(t, e, `SELECT count(*) FROM sbk_payments`); n != 0 {
		t.Error("a row was written without Stripe keys")
	}
}

func TestPGVoucherBuyFormTokenSingleUse(t *testing.T) {
	e, fs := giftSalon(t)
	v := buyForm(t)
	first := postBuy(t, v)
	again := postBuy(t, v)
	if again.Path != pathGifts || again.Query().Get("t") != first.Query().Get("t") || again.Query().Get("step") != "" {
		t.Errorf("replay = %s, want the first voucher's page %s", again, first)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`); n != 1 || len(fs.calls(sessions)) != 1 {
		t.Errorf("%d vouchers, %d sessions after a replay", n, len(fs.calls(sessions)))
	}
}

// Paid and desk-sold vouchers do not use the site cap: only unpaid online ones do.
func TestPGVoucherBuySiteCapCountsOnlyPendingOnline(t *testing.T) {
	e, _ := giftSalon(t)
	for i := 0; i < maxPendingVouchers; i++ {
		seed(t, e, `INSERT INTO sbk_vouchers (code, secret, status, currency, amount_cents, balance_cents, send_on, expires_on, sold_by, created_at)
			VALUES ($1, md5($1), $2, 'EUR', 5000, 5000, '2027-01-01', '2032-01-01', $3, '2027-01-01T11:30:00Z')`,
			fmt.Sprintf("GV-CAP0-%04d", i), []string{"active", "void"}[i%2], []string{"online", "desk"}[(i/2)%2])
	}
	if u := postBuy(t, buyForm(t)); u.Query().Get("step") != "" {
		t.Fatalf("paid, void and desk vouchers filled the site cap: %s", u)
	}
}

func TestPGVoucherBuyCaps(t *testing.T) {
	e, _ := giftSalon(t)
	// 3 to one address on one local day, the 4th refused.
	for i := 0; i < maxGiftsPerRecipient; i++ {
		if u := postBuy(t, buyForm(t, "to_email", "Cy@Example.test")); u.Query().Get("step") != "" {
			t.Fatalf("gift %d: %s", i+1, u)
		}
	}
	if u := postBuy(t, buyForm(t)); u.Query().Get("step") != stepRecipient {
		t.Errorf("4th to one address: %s", u)
	}
	// Another address and no address are fine until 20 are pending in the hour.
	for i := 4; i <= maxPendingVouchers; i++ {
		if u := postBuy(t, buyForm(t, "to_email", "")); u.Query().Get("step") != "" {
			t.Fatalf("voucher %d: %s", i, u)
		}
	}
	if u := postBuy(t, buyForm(t, "to_email", "")); u.Query().Get("step") != stepBusy {
		t.Errorf("21st in an hour: %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`); n != maxPendingVouchers {
		t.Errorf("%d vouchers, want %d", n, maxPendingVouchers)
	}
}

func TestPGVoucherBuyStripeFailureLeavesPending(t *testing.T) {
	e, fs := giftSalon(t)
	fs.failPath(sessions, http.StatusServiceUnavailable, `{}`)
	u := postBuy(t, buyForm(t))
	if u.Path != pathGifts || u.Query().Get("step") != stepPayFail || u.Query().Get("t") == "" {
		t.Fatalf("buy = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE status = 'pending'`); n != 1 {
		t.Error("the voucher is not left pending")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments`); n != 0 {
		t.Error("a payment row was written for a failed session")
	}
}

func TestPGStartVoucherPayReusesOpenSession(t *testing.T) {
	e, fs := giftSalon(t)
	u := postBuy(t, buyForm(t))
	id := count(t, e, `SELECT id FROM sbk_vouchers`)
	url1 := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND status = 'pending'`, id)
	page, ok := startVoucherPay(loadStripeKeys(), testOrigin, id, u.Query().Get("t"))
	if !ok || url1 != 1 || len(fs.calls(sessions)) != 1 || page != "https://checkout.stripe.com/c/pay/cs_test_fake1" {
		t.Errorf("second start = %q, %v; %d sessions", page, ok, len(fs.calls(sessions)))
	}
	// Once the voucher is not pending nothing starts.
	seed(t, e, `UPDATE sbk_vouchers SET status = 'void' WHERE id = `+strconv.FormatInt(id, 10))
	if _, ok := startVoucherPay(loadStripeKeys(), testOrigin, id, u.Query().Get("t")); ok {
		t.Error("a void voucher started a payment")
	}
}
