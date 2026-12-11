package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// voucherBooking confirms a deposit visit (20 EUR, on Fri 15 Jan 2027) paid
// with a gift voucher of the given amount: in full when it covers the
// deposit, else the card pays the rest through the webhook. It returns the
// voucher id, the booking id and the manage token.
func voucherBooking(t *testing.T, voucherCents int64, extra string) (e *pgEnvT, fs *fakeStripe, v, id int64, manage string) {
	t.Helper()
	e, fs, hold, id := depositSalon(t)
	s := `{"contact_email":"` + ownerMail + `"`
	if extra != "" {
		s += "," + extra
	}
	e.settings = withKeys(s + "}")
	v = seedVoucher(t, e, "GV-CN2C-0001", "EUR", voucherCents, "active", "2099-01-01")
	if u := postCheck(t, hold, "GV-CN2C-0001"); stepOf(u) != stepVoucherOK {
		t.Fatal(u)
	}
	if voucherCents >= 2000 {
		if u := postConfirm(t, hold, true); u.Path != pathConfirmed {
			t.Fatalf("confirm = %s", u)
		}
	} else {
		if code, _ := postPay(t, url.Values{"t": {hold}, "agree": {"1"}}); code != http.StatusSeeOther {
			t.Fatal(code)
		}
		if _, word := deliver(t, sessionEvent("evt_c1", "checkout.session.completed", "cs_test_fake1", refOf(t, id), "deposit", "payment", 2000-voucherCents, "eur", "pi_c1")); word != "confirmed" {
			t.Fatalf("payment = %q", word)
		}
	}
	var sec struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &sec, id); err != nil {
		t.Fatal(err)
	}
	return e, fs, v, id, signCode(mustKey(t), kindBooking, sec.S)
}

func refundRows(t *testing.T, e *pgEnvT, v int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'refund'`, v)
}

func cancelledLine(t *testing.T, id int64) string {
	t.Helper()
	var b flowBooking
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil {
		t.Fatal(err)
	}
	return b.depositAfterCancel()
}

// Cancelling outside the window puts the redeemed value back on the voucher,
// once, and the manage page and the cancelled mail say so.
func TestPGCancelOutsideWindowCreditsTheVoucher(t *testing.T) {
	e, fs, v, id, tok := voucherBooking(t, 5000, "")
	if bal := voucherBalance(t, e, v); bal != 3000 {
		t.Fatalf("balance after the visit was booked = %d", bal)
	}
	ask := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if ask.Content["deposit_note"] != "20 EUR will go back on your gift voucher." {
		t.Errorf("cancel question = %v", ask.Content["deposit_note"])
	}
	cancelAt(t, tok)
	if bal := voucherBalance(t, e, v); bal != 5000 {
		t.Errorf("balance = %d after the cancel, want 5000", bal)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND booking_id = $2 AND reason = 'refund' AND delta_cents = 2000 AND by_role = 'client'`, v, id); n != 1 {
		t.Error("no single refund row for the booking")
	}
	assertLedgerAddsUp(t, e, v)
	if len(fs.calls(refunds)) != 0 {
		t.Error("a voucher-only deposit asked Stripe for a refund")
	}
	if done := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancelled}); done.Content["deposit_note"] != "20 EUR is back on your gift voucher." {
		t.Errorf("after the cancel = %v", done.Content["deposit_note"])
	}
	if line := cancelledLine(t, id); line != "20 EUR is back on your gift voucher." {
		t.Errorf("mail line = %q", line)
	}
	// A retry cancels nothing and credits nothing.
	if ok, err := cancelBooking(id, ownerMail, true); err != nil || ok {
		t.Fatalf("second cancel = %v, %v", ok, err)
	}
	if refundRows(t, e, v) != 1 || voucherBalance(t, e, v) != 5000 {
		t.Error("a retry credited again")
	}
}

// Inside the window the value stays spent, and the words say so.
func TestPGCancelInsideWindowKeepsTheVoucherSpent(t *testing.T) {
	e, _, v, id, tok := voucherBooking(t, 5000, `"cancel_window_hours":336`)
	ask := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if ask.Content["deposit_note"] != "The 20 EUR paid with your gift voucher is kept." {
		t.Errorf("cancel question = %v", ask.Content["deposit_note"])
	}
	cancelAt(t, tok)
	if bal := voucherBalance(t, e, v); bal != 3000 || refundRows(t, e, v) != 0 {
		t.Errorf("balance = %d, refunds %d: nothing goes back inside the window", bal, refundRows(t, e, v))
	}
	assertLedgerAddsUp(t, e, v)
	want := "As agreed, the 20 EUR paid with your gift voucher is kept."
	if done := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancelled}); done.Content["deposit_note"] != want {
		t.Errorf("after the cancel = %v", done.Content["deposit_note"])
	}
	if line := cancelledLine(t, id); line != want {
		t.Errorf("mail line = %q", line)
	}
}

// A partly covered deposit: the card part is refunded through the payment row
// and the voucher part goes back to the voucher.
func TestPGCancelPartialCoverSplitsTheDeposit(t *testing.T) {
	e, fs, v, id, tok := voucherBooking(t, 800, "")
	ask := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if ask.Content["deposit_note"] != "Your deposit of 12 EUR will be refunded to your card. 8 EUR will go back on your gift voucher." {
		t.Errorf("cancel question = %v", ask.Content["deposit_note"])
	}
	cancelAt(t, tok)
	calls := fs.calls(refunds)
	if len(calls) != 1 || calls[0].Form.Get("amount") != "1200" || calls[0].Form.Get("payment_intent") != "pi_c1" {
		t.Errorf("refund calls = %+v, want the net card part 1200", calls)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'deposit' AND status IN ('refund_due', 'refunded') AND amount_cents = 1200`, id); n != 1 {
		t.Error("the card row is not on its way back")
	}
	if bal := voucherBalance(t, e, v); bal != 800 || refundRows(t, e, v) != 1 {
		t.Errorf("balance = %d, want the 800 back", bal)
	}
	assertLedgerAddsUp(t, e, v)
	want := "Your deposit of 12 EUR is refunded to your card. 8 EUR is back on your gift voucher."
	if line := cancelledLine(t, id); line != want {
		t.Errorf("mail line = %q", line)
	}
	if done := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancelled}); done.Content["deposit_note"] != want {
		t.Errorf("after the cancel = %v", done.Content["deposit_note"])
	}
}

// A cancel with no voucher on the booking reads and writes no voucher row.
func TestPGCancelWithoutVoucherUnchanged(t *testing.T) {
	e, _, tok, id := confirmedDeposit(t, "")
	cancelAt(t, tok)
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`); n != 0 {
		t.Error("a ledger row without a voucher")
	}
	if line := cancelledLine(t, id); line != "Your deposit of 20 EUR is refunded to your card." {
		t.Errorf("mail line = %q", line)
	}
}

func TestCancelSQLObeysTheGuard(t *testing.T) {
	assertGuardWords(t, cancelSQL)
	if strings.Contains(cancelSQL, ";") || strings.Contains(cancelSQL, "--") {
		t.Error("cancelSQL holds a separator or a comment")
	}
}
