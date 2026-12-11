package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func postCheck(t *testing.T, tok, code string) *url.URL {
	t.Helper()
	res, err := serve(formPost(routeVoucherCheck, routeVoucherCheck, url.Values{"t": {tok}, "code": {code}}))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("check route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func stepOf(u *url.URL) string {
	if u.Path != pathDetails {
		return "path:" + u.Path
	}
	return u.Query().Get("step")
}

// storedVoucher is what the booking remembers: the voucher id (0 = none) and
// the covered amount.
func storedVoucher(t *testing.T, e *pgEnvT, booking int64) (int64, int64) {
	t.Helper()
	return count(t, e, `SELECT COALESCE(voucher_id, 0) FROM sbk_bookings WHERE id = $1`, booking),
		count(t, e, `SELECT voucher_cents FROM sbk_bookings WHERE id = $1`, booking)
}

func TestPGVoucherCheckStoresWithoutSpending(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	v := seedVoucher(t, e, "GV-ABCD-2345", "EUR", 5000, "active", "2099-01-01")
	if u := postCheck(t, tok, "gv abcd2345"); stepOf(u) != stepVoucherOK || u.Query().Get("t") != tok {
		t.Fatalf("check = %s", u)
	}
	if got, cents := storedVoucher(t, e, id); got != v || cents != 2000 {
		t.Errorf("stored voucher %d covers %d, want %d and 2000 (the whole deposit)", got, cents, v)
	}
	if bal := voucherBalance(t, e, v); bal != 5000 {
		t.Errorf("balance = %d after a check, want 5000", bal)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`); n != 1 {
		t.Errorf("ledger rows = %d, a check writes none", n)
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 0 {
		t.Errorf("a good code counted as a failure: %d", n)
	}
}

func TestPGVoucherCheckAcceptsACodeWithoutThePrefix(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	e.settings = `{"voucher_prefix":"GV"}`
	v := seedVoucher(t, e, "GV-ABCD-2345", "EUR", 5000, "active", "2099-01-01")
	if u := postCheck(t, tok, "abcd-2345"); stepOf(u) != stepVoucherOK {
		t.Fatalf("check = %s", u)
	}
	if got, _ := storedVoucher(t, e, id); got != v {
		t.Errorf("stored voucher %d, want %d", got, v)
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 0 {
		t.Errorf("a code without its prefix burned %d tries", n)
	}
}

func TestPGVoucherCheckCoverIsLimitedByTheCardMinimum(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	v := seedVoucher(t, e, "GV-5P4R-0001", "EUR", 800, "active", "2099-01-01")
	if u := postCheck(t, tok, "GV-5P4R-0001"); stepOf(u) != stepVoucherOK {
		t.Fatal(u)
	}
	if _, cents := storedVoucher(t, e, id); cents != 800 {
		t.Errorf("covered = %d, want the whole balance 800", cents)
	}
	// 1980 on the voucher would leave 20 for the card, under the 50 minimum:
	// the cover drops to 1950 and the card takes 50.
	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 1980, amount_cents = 1980 WHERE id = $1`, v)
	if u := postCheck(t, tok, "GV-5P4R-0001"); stepOf(u) != stepVoucherOK {
		t.Fatal(u)
	}
	if _, cents := storedVoucher(t, e, id); cents != 1950 {
		t.Errorf("covered = %d, want 1950", cents)
	}
	// No card amount fits: refused like an unknown code, nothing replaced.
	seed(t, e, `UPDATE sbk_bookings SET deposit_cents = 40 WHERE id = $1`, id)
	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 10, amount_cents = 10 WHERE id = $1`, v)
	if u := postCheck(t, tok, "GV-5P4R-0001"); stepOf(u) != stepVoucherBad {
		t.Errorf("a cover that leaves a card amount under the minimum: %s", u)
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 0 {
		t.Errorf("an empty cover counted as a failure: %d", n)
	}
}

func TestPGVoucherCheckBlocksAfterFiveFailures(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	seedVoucher(t, e, "GV-7A3K-0001", "EUR", 5000, "active", "2099-01-01")
	for i := range 5 {
		if u := postCheck(t, tok, "GV-NOPE-000"+string(rune('1'+i))); stepOf(u) != stepVoucherBad {
			t.Fatalf("try %d = %s", i, u)
		}
	}
	if u := postCheck(t, tok, "GV-7A3K-0001"); stepOf(u) != stepVoucherBlocked {
		t.Fatalf("the 6th try = %s", u)
	}
	if got, _ := storedVoucher(t, e, id); got != 0 {
		t.Error("a blocked check stored the voucher")
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 5 {
		t.Errorf("checks = %d, a blocked answer counts nothing", n)
	}
}

func TestPGVoucherCheckSiteWideThrottle(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	seedVoucher(t, e, "GV-7A3K-0001", "EUR", 5000, "active", "2099-01-01")
	seed(t, e, `INSERT INTO sbk_voucher_fails (bucket, failures) VALUES ('2027-01-01T12:00:00Z', 30)`)
	if u := postCheck(t, tok, "GV-7A3K-0001"); stepOf(u) != stepVoucherBlocked {
		t.Fatalf("over the site limit = %s", u)
	}
	if n := count(t, e, `SELECT failures FROM sbk_voucher_fails`); n != 30 {
		t.Errorf("failures = %d: a blocked answer adds none", n)
	}
	at(t, time.Date(2027, 1, 1, 12, 15, 0, 0, time.UTC).Format(time.RFC3339))
	if u := postCheck(t, tok, "GV-7A3K-0001"); stepOf(u) != stepVoucherOK {
		t.Fatalf("the next window = %s", u)
	}
	if got, _ := storedVoucher(t, e, id); got == 0 {
		t.Error("the next window did not store the voucher")
	}
	// A wrong code adds one failure to its own window.
	if u := postCheck(t, tok, "GV-NOPE-0000"); stepOf(u) != stepVoucherBad {
		t.Fatal(u)
	}
	if n := count(t, e, `SELECT failures FROM sbk_voucher_fails WHERE bucket = '2027-01-01T12:15:00Z'`); n != 1 {
		t.Errorf("failures of the new window = %d, want 1", n)
	}
}

func TestPGVoucherCheckExpiredShowsTheLocalDate(t *testing.T) {
	e, _, tok, _ := depositSalon(t)
	e.settings = withKeys(`{"timezone":"Europe/London"}`)
	seedVoucher(t, e, "GV-5B2M-0001", "EUR", 5000, "active", "2026-12-31")
	u := postCheck(t, tok, "GV-5B2M-0001")
	if stepOf(u) != stepVoucherExpired || u.Query().Get("date") != "2026-12-31" {
		t.Fatalf("expired = %s", u)
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 1 {
		t.Errorf("an expired code counts as a failure, checks = %d", n)
	}
	b := renderPath(t, pathDetails, map[string]string{"t": tok, "step": stepVoucherExpired, "date": "2026-12-31"})
	if b.Content["problem"] != "This voucher expired on 31 Dec 2026." {
		t.Errorf("problem = %v", b.Content["problem"])
	}
	if b := renderPath(t, pathDetails, map[string]string{"t": tok, "step": stepVoucherExpired, "date": "<b>x"}); b.Content["problem"] != "This voucher has expired." {
		t.Errorf("a date that does not parse is not printed: %v", b.Content["problem"])
	}
}

func TestPGVoucherCheckUnknownVoidAndForeignCurrencyLookAlike(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	seedVoucher(t, e, "GV-6V2D-0001", "EUR", 5000, "void", "2099-01-01")
	seedVoucher(t, e, "GV-4P3D-0001", "EUR", 5000, "pending", "2099-01-01")
	seedVoucher(t, e, "GV-3S5D-0001", "USD", 5000, "active", "2099-01-01")
	for _, code := range []string{"GV-6V2D-0001", "GV-4P3D-0001", "GV-3S5D-0001", "GV-NONE-0001", "!!"} {
		if u := postCheck(t, tok, code); stepOf(u) != stepVoucherBad {
			t.Errorf("%s = %s", code, u)
		}
	}
	if got, _ := storedVoucher(t, e, id); got != 0 {
		t.Error("a refused code was stored")
	}
}

func TestPGVoucherCheckNoDeposit(t *testing.T) {
	e := holdSalon(t)
	withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	seedVoucher(t, e, "GV-2C4R-0001", "EUR", 5000, "active", "2099-01-01")
	if u := postCheck(t, tok, "GV-2C4R-0001"); stepOf(u) != stepVoucherNoDeposit {
		t.Fatalf("card mode = %s", u)
	}
	if got, _ := storedVoucher(t, e, id); got != 0 {
		t.Error("stored on a booking with no deposit")
	}
	e2, _, tok2, id2 := depositSalon(t)
	seedVoucher(t, e2, "GV-2C4R-0001", "EUR", 5000, "active", "2099-01-01")
	seed(t, e2, `UPDATE sbk_bookings SET deposit_cents = 0 WHERE id = $1`, id2)
	if u := postCheck(t, tok2, "GV-2C4R-0001"); stepOf(u) != stepVoucherNoDeposit {
		t.Fatalf("deposit 0 = %s", u)
	}
}

func TestPGVoucherCheckRefusedWhileADepositSessionIsOpen(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	seedVoucher(t, e, "GV-8P3N-0001", "EUR", 5000, "active", "2099-01-01")
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	if u := postCheck(t, tok, "GV-8P3N-0001"); stepOf(u) != stepVoucherPaying {
		t.Fatalf("open session = %s", u)
	}
	if u := postCheck(t, tok, ""); stepOf(u) != stepVoucherPaying {
		t.Fatalf("clearing with an open session = %s", u)
	}
	if got, _ := storedVoucher(t, e, id); got != 0 {
		t.Error("stored while a session was open")
	}
	seed(t, e, `UPDATE sbk_payments SET session_expires_at = now() - interval '1 minute'`)
	if u := postCheck(t, tok, "GV-8P3N-0001"); stepOf(u) != stepVoucherOK {
		t.Fatalf("after the session lapsed = %s", u)
	}
}

func TestPGVoucherCheckEmptyCodeClears(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	seedVoucher(t, e, "GV-9C1R-0001", "EUR", 5000, "active", "2099-01-01")
	postCheck(t, tok, "GV-9C1R-0001")
	if u := postCheck(t, tok, ""); stepOf(u) != stepPay {
		t.Fatalf("clear = %s", u)
	}
	if got, cents := storedVoucher(t, e, id); got != 0 || cents != 0 {
		t.Errorf("after clearing: voucher %d covers %d", got, cents)
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 0 {
		t.Errorf("clearing counts as a failure: %d", n)
	}
}

func TestPGVoucherCheckReplacesAndGoneHolds(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	a := seedVoucher(t, e, "GV-1M3E-0001", "EUR", 5000, "active", "2099-01-01")
	b := seedVoucher(t, e, "GV-2T7W-0001", "EUR", 700, "active", "2099-01-01")
	postCheck(t, tok, "GV-1M3E-0001")
	postCheck(t, tok, "GV-2T7W-0001")
	if got, cents := storedVoucher(t, e, id); got != b || cents != 700 || got == a {
		t.Errorf("replaced voucher = %d covering %d", got, cents)
	}
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE id = $1`, id)
	if u := postCheck(t, tok, "GV-1M3E-0001"); u.Path != pathSlots {
		t.Errorf("a booking that is not held: %s", u)
	}
}

func TestPGPagePayShowsTheVoucherForm(t *testing.T) {
	e, _, tok, _ := depositSalon(t)
	seedVoucher(t, e, "GV-4P6E-0001", "EUR", 5000, "active", "2099-01-01")
	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	if b.Content["voucher_action"] != routePrefix+routeVoucherCheck || b.Content["voucher_line"] != nil {
		t.Fatalf("before a check: %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_pay", b.Content)
	for _, want := range []string{`<form method="post" action="` + routePrefix + routeVoucherCheck + `" class="sbk-voucher">`, `name="code" autocomplete="off"`, `<button type="submit">Apply</button>`} {
		if !strings.Contains(html, want) {
			t.Errorf("pay html lacks %q:\n%s", want, html)
		}
	}
	if strings.Count(html, "<form") != 2 || strings.Contains(html, "formaction") {
		t.Errorf("the voucher form must be its own form:\n%s", html)
	}
	postCheck(t, tok, "GV-4P6E-0001")
	b = renderPath(t, pathDetails, map[string]string{"t": tok, "step": stepVoucherOK})
	c := b.Content
	if c["voucher_line"] != "Gift voucher GV-4P6E-0001: 50 EUR on it" || c["voucher_minus"] != "-20 EUR" || c["to_pay_now"] != "0 EUR" ||
		c["voucher_left"] != "30 EUR stays on it" || c["problem"] != "Voucher applied." {
		t.Fatalf("after a check: %s", contentJSON(b))
	}
	html = renderFlow(t, "sbk_pay", c)
	for _, want := range []string{"Gift voucher GV-4P6E-0001: 50 EUR on it", "Gift voucher: <strong>-20 EUR</strong>", "30 EUR stays on it"} {
		if !strings.Contains(html, want) {
			t.Errorf("pay html lacks %q:\n%s", want, html)
		}
	}
	for step, want := range map[string]string{stepVoucherBlocked: "Too many tries. Please ask the salon.", stepVoucherBad: "That code did not work.",
		stepVoucherPaying: "Finish or wait for the open card payment before adding a voucher.", stepVoucherNoDeposit: "Bring your voucher to the salon."} {
		if g := renderPath(t, pathDetails, map[string]string{"t": tok, "step": step}); g.Content["problem"] != want {
			t.Errorf("%s: %v", step, g.Content["problem"])
		}
	}
}

func TestVoucherCheckSQLObeysTheGuard(t *testing.T) {
	assertGuardWords(t, voucherCheckSQL)
	if strings.Contains(voucherCheckSQL, ";") || strings.Contains(voucherCheckSQL, "--") {
		t.Error("the check statement holds a separator or a comment")
	}
	if strings.Contains(strings.ToLower(voucherCheckSQL), "update sbk_vouchers") || strings.Contains(voucherCheckSQL, "sbk_voucher_ledger") {
		t.Error("a check must not touch a voucher or the ledger")
	}
}

// A voucher sold before the prefix was set keeps its unprefixed code; it must
// stay usable typed either way, and a wrong code still counts a failure.
func TestPGVoucherCheckAcceptsAVoucherSoldBeforeThePrefix(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	v := seedVoucher(t, e, "ABCD-2345", "EUR", 5000, "active", "2099-01-01")
	e.settings = `{"voucher_prefix":"GV"}`
	for _, typed := range []string{"abcd2345", "abcd-2345"} {
		if u := postCheck(t, tok, typed); stepOf(u) != stepVoucherOK {
			t.Fatalf("check %q = %s", typed, u)
		}
		if got, _ := storedVoucher(t, e, id); got != v {
			t.Errorf("%q stored voucher %d, want %d", typed, got, v)
		}
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 0 {
		t.Errorf("hits burned %d tries", n)
	}
	if u := postCheck(t, tok, "ZZZZ-9999"); stepOf(u) != stepVoucherBad {
		t.Fatalf("wrong code = %s", u)
	}
	if n := count(t, e, `SELECT voucher_checks FROM sbk_holds`); n != 1 {
		t.Errorf("a wrong code counted %d failures, want 1", n)
	}
}
