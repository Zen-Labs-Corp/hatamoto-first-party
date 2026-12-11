package main

import (
	"strings"
	"testing"
)

const londonKeys = `{"timezone":"Europe/London"}`

// giftPages is a salon with Stripe keys and one priced treatment.
func giftPages(t *testing.T) (*pgEnvT, *fakeStripe) {
	t.Helper()
	e, fs := giftSalon(t)
	e.settings = withKeys(londonKeys)
	seed(t, e, `UPDATE sbk_services SET price_from_cents = 6800, slug = 'haircut' WHERE service_id = 'cut'`)
	return e, fs
}

func TestPGGiftsPageWithoutKeysShowsNoForm(t *testing.T) {
	e := openPG(t)
	e.settings = londonKeys
	b := renderPath(t, pathGifts, nil)
	if b.Type != "sbk_notice" || b.Content["title"] != "Gift vouchers" {
		t.Errorf("no keys: %s %s", b.Type, contentJSON(b))
	}
}

func TestPGGiftsPageForm(t *testing.T) {
	giftPages(t)
	b := renderPath(t, pathGifts, map[string]string{"service": "haircut", "step": stepAmount})
	if b.Type != "sbk_voucher_buy" || b.Content["state"] != "form" || b.Content["action"] != routePrefix+routeVoucherBuy ||
		b.Content["validity"] != "Valid for 5 years. Paid by card on Stripe's secure page." || b.Content["problem"] != voucherProblems[stepAmount] {
		t.Fatalf("form content = %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_voucher_buy", b.Content)
	for _, want := range []string{`name="amount" value="25">`, `name="amount" value="50">`, `name="amount" value="100">`,
		`name="amount" value="other"`, `name="custom"`, `name="amount" value="service" checked>`, `<option value="cut" selected>Cut, 1 h, 68 EUR</option>`, `name="ft" value="`,
		`name="website"`, `action="` + routePrefix + routeVoucherBuy + `"`, "from 10 EUR to 500 EUR", `role="alert"`} {
		if !strings.Contains(html, want) {
			t.Errorf("buy html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `name="amount" value="25" required`) || strings.Contains(html, `value="other" required`) {
		t.Error("an amount radio is required: a treatment buyer could not submit")
	}
	if strings.Contains(html, `value="colour"`) {
		t.Error("an unpriced treatment is offered")
	}
}

func TestPGGiftsPagePurchaseStates(t *testing.T) {
	e, _ := giftPages(t)
	u := postBuy(t, buyForm(t))
	tok := u.Query().Get("t")

	b := renderPath(t, pathGifts, map[string]string{"t": tok})
	if b.Type != "sbk_voucher_buy" || b.Content["state"] != "pending" || b.Content["pay_href"] != "https://checkout.stripe.com/c/pay/cs_test_fake1" {
		t.Fatalf("pending = %s", contentJSON(b))
	}
	if !strings.Contains(renderFlow(t, "sbk_voucher_buy", b.Content), `href="https://checkout.stripe.com/c/pay/cs_test_fake1"`) {
		t.Error("the Stripe link is not on the page")
	}
	if got := b.Content["summary"]; got != "Gift voucher of 50 EUR for Cy" {
		t.Errorf("summary = %v", got)
	}

	seed(t, e, `UPDATE sbk_payments SET checkout_url = 'https://evil.example.test/pay'`)
	if b := renderPath(t, pathGifts, map[string]string{"t": tok}); b.Content["pay_href"] != nil {
		t.Errorf("a foreign checkout address is linked: %v", b.Content["pay_href"])
	}
	seed(t, e, `UPDATE sbk_payments SET checkout_url = 'https://checkout.stripe.com/c/pay/cs_test_fake1'`)
	if b := renderPath(t, pathGifts, map[string]string{"t": tok, "step": stepPayFail}); b.Content["pay_href"] != nil || b.Content["problem"] != voucherProblems[stepPayFail] {
		t.Errorf("payfail = %s", contentJSON(b))
	}

	seed(t, e, `UPDATE sbk_vouchers SET status = 'active', balance_cents = amount_cents`)
	b = renderPath(t, pathGifts, map[string]string{"t": tok})
	if b.Content["state"] != "thanks" || b.Content["sent"] != "We email it to the recipient on 5 Jan 2027." ||
		b.Content["view_href"] != pathVoucher+"?t="+tok {
		t.Errorf("thanks = %s", contentJSON(b))
	}
	if code := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE code = ''`); code != 0 || strings.Contains(contentJSON(b), "GV") {
		t.Error("the buy page shows the code")
	}

	seed(t, e, `UPDATE sbk_vouchers SET status = 'void'`)
	if b := renderPath(t, pathGifts, map[string]string{"t": tok}); b.Type != "sbk_notice" || b.Content["title"] != "Voucher not found" {
		t.Errorf("void = %s", contentJSON(b))
	}
	if b := renderPath(t, pathGifts, map[string]string{"t": strings.Replace(tok, ".", "0.", 1)}); b.Type != "sbk_notice" {
		t.Errorf("tampered = %s", contentJSON(b))
	}
}

func TestPGVoucherViewStates(t *testing.T) {
	e, _ := giftPages(t)
	u := postBuy(t, buyForm(t, "send_on", ""))
	tok := u.Query().Get("t")
	key, _ := hmacSecret()
	secret, _ := verifyToken(key, kindVoucher, tok)
	var got struct{ Code string }
	if err := dbJSON(`SELECT jsonb_build_object('code', code) FROM sbk_vouchers WHERE secret = $1::text`, &got, secret); err != nil {
		t.Fatal(err)
	}
	code := got.Code

	generic := func(name string) {
		t.Helper()
		b := renderPath(t, pathVoucher, map[string]string{"t": tok})
		if b.Type != "sbk_notice" || b.Content["title"] != "Voucher not found" || strings.Contains(contentJSON(b), code) {
			t.Errorf("%s: %s", name, contentJSON(b))
		}
	}
	generic("pending") // unpaid: never a voucher
	seed(t, e, `UPDATE sbk_vouchers SET status = 'active', balance_cents = amount_cents`)

	b := renderPath(t, pathVoucher, map[string]string{"t": tok})
	if b.Type != "sbk_voucher_view" || b.Content["state"] != "ok" || b.Content["code"] != code || b.Content["amount"] != "50 EUR" ||
		b.Content["valid_until"] != "Valid until 1 Jan 2032" || b.Content["to"] != "Cy" || b.Content["from"] != "Bea" ||
		b.Content["message"] != "Enjoy" || b.Content["book_href"] != pathSlots || b.Content["left"] != nil {
		t.Fatalf("active = %s", contentJSON(b))
	}
	if strings.Contains(b.Content["book_href"].(string), code) {
		t.Error("the code is in a link")
	}
	if html := renderFlow(t, "sbk_voucher_view", b.Content); !strings.Contains(html, code) || !strings.Contains(html, "Valid until 1 Jan 2032") {
		t.Errorf("view html:\n%s", html)
	}

	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 3000`)
	if b := renderPath(t, pathVoucher, map[string]string{"t": tok}); b.Content["left"] != "30 EUR left" {
		t.Errorf("part used = %s", contentJSON(b))
	}
	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 0`)
	if b := renderPath(t, pathVoucher, map[string]string{"t": tok}); b.Content["state"] != "used" || b.Content["code"] != nil {
		t.Errorf("used = %s", contentJSON(b))
	}
	// Expiry is read on the site's calendar: the plugin clock is 2027-01-01 12:00 there.
	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 5000, expires_on = '2027-01-01'`)
	if b := renderPath(t, pathVoucher, map[string]string{"t": tok}); b.Content["state"] != "ok" {
		t.Errorf("expires today = %s", contentJSON(b))
	}
	seed(t, e, `UPDATE sbk_vouchers SET expires_on = '2026-12-31'`)
	b = renderPath(t, pathVoucher, map[string]string{"t": tok})
	if b.Content["state"] != "expired" || b.Content["text"] != "This voucher expired on 31 Dec 2026." || b.Content["code"] != nil || strings.Contains(contentJSON(b), code) {
		t.Errorf("expired = %s", contentJSON(b))
	}
	seed(t, e, `UPDATE sbk_vouchers SET expires_on = '2032-01-01', status = 'void'`)
	generic("void")
	seed(t, e, `UPDATE sbk_vouchers SET status = 'active'`)
	if b := renderPath(t, pathVoucher, map[string]string{"t": tok + "0"}); b.Type != "sbk_notice" {
		t.Errorf("tampered = %s", contentJSON(b))
	}
	if b := renderPath(t, pathVoucher, nil); b.Type != "sbk_notice" {
		t.Errorf("no token = %s", contentJSON(b))
	}
}
