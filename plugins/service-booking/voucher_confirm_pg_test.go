package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func postConfirm(t *testing.T, tok string, agree bool) *url.URL {
	t.Helper()
	v := url.Values{"t": {tok}}
	if agree {
		v.Set("agree", "1")
	}
	res, err := serve(formPost(routeConfirm, routeConfirm, v))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("confirm route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// assertLedgerAddsUp checks the ledger invariant: the sum equals the balance.
func assertLedgerAddsUp(t *testing.T, e *pgEnvT, id int64) {
	t.Helper()
	if sum, bal := count(t, e, `SELECT COALESCE(sum(delta_cents), 0) FROM sbk_voucher_ledger WHERE voucher_id = $1`, id), voucherBalance(t, e, id); sum != bal {
		t.Errorf("ledger sums to %d, balance is %d", sum, bal)
	}
}

func redeemRows(t *testing.T, e *pgEnvT, booking int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE booking_id = $1 AND reason = 'redeem'`, booking)
}

// A voucher that covers the whole deposit confirms the booking with no
// Stripe session: one redeem row with the booking id, the balance reduced, the
// policy tick recorded (A2, ISC-4).
func TestPGVoucherFullCoverConfirms(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	v := seedVoucher(t, e, "GV-F4K8-0001", "EUR", 5000, "active", "2099-01-01")
	if u := postCheck(t, tok, "GV-F4K8-0001"); stepOf(u) != stepVoucherOK {
		t.Fatal(u)
	}
	b := renderPath(t, pathDetails, map[string]string{"t": tok, "step": stepVoucherOK})
	if b.Content["voucher_confirm_action"] != routePrefix+routeConfirm || b.Content["voucher_button"] != "Book with your voucher" {
		t.Fatalf("pay step: %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_pay", b.Content)
	if !strings.Contains(html, `action="`+routePrefix+routeConfirm+`"`) || !strings.Contains(html, "Book with your voucher") ||
		strings.Contains(html, `action="`+routePrefix+routePay+`"`) || strings.Count(html, `name="agree" value="1" required`) != 1 {
		t.Errorf("a fully covered pay step books with the voucher only:\n%s", html)
	}
	if code, u := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther || u.Path != pathDetails || u.Query().Get("step") != "" {
		t.Fatalf("pay with full cover = %d %v", code, u)
	}
	if len(fs.calls(sessions)) != 0 {
		t.Fatal("a fully covered booking opened a Stripe session")
	}
	if u := postConfirm(t, tok, false); stepOf(u) != "agree" {
		t.Fatalf("no tick = %s", u)
	}
	if n := redeemRows(t, e, id) + (5000 - voucherBalance(t, e, v)); n != 0 {
		t.Fatalf("nothing is spent without the tick (%d)", n)
	}
	if u := postConfirm(t, tok, true); u.Path != pathConfirmed {
		t.Fatalf("confirm = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND policy_accepted_at IS NOT NULL AND cells_taken = cells_wanted AND cells_taken > 0 AND voucher_id = $2 AND voucher_cents = 2000`, id, v); n != 1 {
		t.Error("the booking is not confirmed with its policy tick")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE booking_id = $1 AND voucher_id = $2 AND reason = 'redeem' AND delta_cents = -2000 AND by_role = 'client'`, id, v); n != 1 {
		t.Error("no single redeem row for the booking")
	}
	if bal := voucherBalance(t, e, v); bal != 3000 {
		t.Errorf("balance = %d, want 3000", bal)
	}
	assertLedgerAddsUp(t, e, v)
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'confirmation'`); n != 1 {
		t.Errorf("%d confirmation mails", n)
	}
	// A repeated post confirms nothing again and spends nothing again.
	if u := postConfirm(t, tok, true); u.Path != pathConfirmed {
		t.Fatalf("repeat = %s", u)
	}
	if bal := voucherBalance(t, e, v); bal != 3000 || redeemRows(t, e, id) != 1 {
		t.Errorf("a repeat spent again: balance %d", bal)
	}
}

// The voucher was drained at the desk after the check: the booking is not
// confirmed, the voucher leaves the booking and the balance is what the desk
// left (ISC-A-3).
func TestPGVoucherDrainedBeforeConfirm(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	v := seedVoucher(t, e, "GV-DRAN-0001", "EUR", 5000, "active", "2099-01-01")
	postCheck(t, tok, "GV-DRAN-0001")
	out, err := redeemVoucher(redeemIn{VoucherID: v, Cents: 4900, Role: "owner"})
	if err != nil || !out.Spent {
		t.Fatalf("desk redeem: %+v %v", out, err)
	}
	u := postConfirm(t, tok, true)
	if u.Path != pathDetails || stepOf(u) != stepVoucherChanged {
		t.Fatalf("confirm = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held' AND voucher_id IS NULL AND voucher_cents = 0 AND cells_taken = 0`, id); n != 1 {
		t.Error("the booking is not still held with the voucher taken off")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n != 0 {
		t.Error("a refused confirm took the cells")
	}
	if bal := voucherBalance(t, e, v); bal != 100 || redeemRows(t, e, id) != 0 {
		t.Errorf("balance = %d, want the desk's 100 and no redeem row for the booking", bal)
	}
	assertLedgerAddsUp(t, e, v)
	if got := renderPath(t, pathDetails, map[string]string{"t": tok, "step": stepVoucherChanged}); got.Content["problem"] != "Your voucher changed. Please check it again." || got.Content["voucher_line"] != nil {
		t.Errorf("pay step after the change: %s", contentJSON(got))
	}
}

func TestPGVoucherExpiredBeforeConfirm(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	v := seedVoucher(t, e, "GV-7A7E-0001", "EUR", 5000, "active", "2027-01-01")
	if u := postCheck(t, tok, "GV-7A7E-0001"); stepOf(u) != stepVoucherOK {
		t.Fatal(u)
	}
	at(t, "2027-01-02T10:00:00Z")
	if u := postConfirm(t, tok, true); stepOf(u) != stepVoucherChanged {
		t.Fatalf("confirm on the next day = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held'`, id); n != 1 || voucherBalance(t, e, v) != 5000 {
		t.Error("an expired voucher confirmed or lost balance")
	}
}

// A time taken meanwhile fails the confirm statement as a whole: the voucher
// keeps its balance and no ledger row is left behind.
func TestPGVoucherConfirmRefusedLeavesTheBalance(t *testing.T) {
	e := holdSalon(t)
	first := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	lapse(t, e)
	seed(t, e, `UPDATE sbk_bookings SET status = 'expired'`)
	second := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 2)
	lapse(t, e)
	if out, err := confirmBooking(second, ownerMail); err != nil || out != outConfirmed {
		t.Fatalf("second client = %q, %v", out, err)
	}
	v := seedVoucher(t, e, "GV-9S7T-0001", "EUR", 5000, "active", "2099-01-01")
	seed(t, e, `UPDATE sbk_bookings SET payment_mode = 'deposit', deposit_cents = 2000, voucher_id = $2, voucher_cents = 2000 WHERE id = $1`, first, v)
	if _, err := confirmWith(first, ownerMail, true, true); !isLostRace(err) {
		t.Fatalf("confirm on a taken time: %v, want a lost race", err)
	}
	if bal := voucherBalance(t, e, v); bal != 5000 || redeemRows(t, e, first) != 0 {
		t.Errorf("balance = %d after a refused confirm, want 5000 and no redeem row", bal)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired'`, first); n != 1 {
		t.Error("the loser changed state")
	}
	assertLedgerAddsUp(t, e, v)
}

// A voucher that covers part of the deposit: the card pays the rest and the
// paid event spends exactly the voucher part in the statement that confirms.
func TestPGVoucherPartialCoverSpendsOnTheWebhook(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	e.settings = withKeys(`{"contact_email":"` + ownerMail + `"}`)
	v := seedVoucher(t, e, "GV-PART-0002", "EUR", 800, "active", "2099-01-01")
	postCheck(t, tok, "GV-PART-0002")
	if u := postConfirm(t, tok, true); stepOf(u) != "" || u.Path != pathDetails {
		t.Errorf("a partly covered booking is not confirmed by the confirm route: %s", u)
	}
	if bal := voucherBalance(t, e, v); bal != 800 {
		t.Fatalf("the confirm route spent: %d", bal)
	}
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	calls := fs.calls(sessions)
	if len(calls) != 1 || calls[0].Form.Get("line_items[0][price_data][unit_amount]") != "1200" {
		t.Fatalf("session calls = %+v, want one for deposit - voucher = 1200", calls)
	}
	ref := refOf(t, id)
	if code, word := deliver(t, sessionEvent("evt_vp1", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 1200, "eur", "pi_vp1")); code != http.StatusOK || word != "confirmed" {
		t.Fatalf("event = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND paid_cents = 1200 AND voucher_cents = 800`, id); n != 1 {
		t.Error("the booking is not confirmed with the card part paid")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE booking_id = $1 AND reason = 'redeem' AND delta_cents = -800`, id); n != 1 || voucherBalance(t, e, v) != 0 {
		t.Errorf("the voucher part is not spent exactly once (balance %d)", voucherBalance(t, e, v))
	}
	assertLedgerAddsUp(t, e, v)
	if code, word := deliver(t, sessionEvent("evt_vp1", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 1200, "eur", "pi_vp1")); code != http.StatusOK || word == "confirmed" {
		t.Errorf("replay = %d %q", code, word)
	}
	if redeemRows(t, e, id) != 1 {
		t.Error("a replayed event spent again")
	}
}

// The voucher was drained between the card session and its payment: the
// booking is not confirmed and the card part is given back.
func TestPGVoucherPartialCoverDrainedRefundsTheCard(t *testing.T) {
	e, fs, tok, id := depositSalon(t)
	e.settings = withKeys(`{"contact_email":"` + ownerMail + `"}`)
	v := seedVoucher(t, e, "GV-PART-0003", "EUR", 800, "active", "2099-01-01")
	postCheck(t, tok, "GV-PART-0003")
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	if out, err := redeemVoucher(redeemIn{VoucherID: v, Cents: 700, Role: "editor"}); err != nil || !out.Spent {
		t.Fatalf("desk redeem: %+v %v", out, err)
	}
	if code, word := deliver(t, sessionEvent("evt_vp2", "checkout.session.completed", "cs_test_fake1", refOf(t, id), "deposit", "payment", 1200, "eur", "pi_vp2")); code != http.StatusOK || word != "refund_due" {
		t.Fatalf("event = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status <> 'confirmed'`, id); n != 1 {
		t.Error("the booking was confirmed without its voucher part")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND stripe_intent_id = 'pi_vp2'`, id); n != 1 || len(fs.calls(refunds)) != 1 {
		t.Error("the card part was not given back")
	}
	if bal := voucherBalance(t, e, v); bal != 100 || redeemRows(t, e, id) != 0 {
		t.Errorf("balance = %d, want the desk's 100 left and no redeem row for the booking", bal)
	}
	assertLedgerAddsUp(t, e, v)
}

// D25: a full-deposit session opened before a voucher reached the booking
// (the check refuses while one is open, so the row is written directly) is
// paid in full: the booking confirms and the voucher spends nothing.
func TestPGVoucherStaleFullSessionSpendsNothing(t *testing.T) {
	e, _, _, id, _ := paidDeposit(t)
	v := seedVoucher(t, e, "GV-5T4A-0001", "EUR", 5000, "active", "2099-01-01")
	seed(t, e, `UPDATE sbk_bookings SET voucher_id = $2, voucher_cents = 2000 WHERE id = $1`, id, v)
	if code, word := deliver(t, sessionEvent("evt_st1", "checkout.session.completed", "cs_test_fake1", refOf(t, id), "deposit", "payment", 2000, "eur", "pi_st1")); code != http.StatusOK || word != "confirmed" {
		t.Fatalf("event = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND paid_cents = 2000`, id); n != 1 {
		t.Error("the booking is not confirmed")
	}
	if bal := voucherBalance(t, e, v); bal != 5000 || redeemRows(t, e, id) != 0 {
		t.Errorf("balance = %d: a deposit paid in full leaves nothing for the voucher to spend", bal)
	}
}

// A booking that never had a voucher confirms exactly as before.
func TestPGConfirmWithoutVoucherUnchanged(t *testing.T) {
	e, _, _, _, ref := paidDeposit(t)
	if code, word := deliver(t, sessionEvent("evt_nv1", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_nv1")); code != http.StatusOK || word != "confirmed" {
		t.Fatalf("event = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`); n != 0 {
		t.Error("a ledger row without a voucher")
	}
}

func TestConfirmSQLObeysTheGuard(t *testing.T) {
	assertGuardWords(t, confirmSQL)
	if strings.Contains(confirmSQL, ";") || strings.Contains(confirmSQL, "--") {
		t.Error("confirmSQL holds a separator or a comment")
	}
}
