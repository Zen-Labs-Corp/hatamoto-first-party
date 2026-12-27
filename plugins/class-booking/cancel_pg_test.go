package main

import (
	"net/url"
	"testing"
	"time"
)

// cancelRig is a customer with a credit-booked session on real Postgres.
type cancelRig struct {
	e       *pgEnvT
	session int64
	cust    *pgCustomer
	id      int64
}

func newCancelRig(t *testing.T, settings string) *cancelRig {
	t.Helper()
	e := openPG(t)
	e.settings = settings
	withBookHost(t)
	r := &cancelRig{e: e, session: bookFixture(t, e, 5)}
	r.id = addCustomer(t, e, true)
	r.cust = signedIn(t, e, r.id)
	return r
}

func (r *cancelRig) cancel(t *testing.T, session int64, late string) {
	t.Helper()
	r.cust.post("/cancel", url.Values{"session": {itoa(int(session))}, "late": {late}})
}

func (r *cancelRig) status(t *testing.T, booking int64) string {
	t.Helper()
	var s string
	switch {
	case count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled'`, booking) == 1:
		s = "cancelled"
	case count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'late_cancelled'`, booking) == 1:
		s = "late_cancelled"
	case count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, booking) == 1:
		s = "booked"
	}
	return s
}

func TestPGCancelInWindowCredit(t *testing.T) {
	r := newCancelRig(t, "")
	exp := time.Now().Add(60 * 24 * time.Hour).UTC().Format(time.RFC3339)
	lot := seedCredits(t, r.e, r.id, 1, exp, "all")
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "0")
	if got := r.status(t, b.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel' AND delta = 1 AND booking_id = $1 AND purchase_id = $2 AND expires_at = $3::timestamptz`, b.BookingID, lot, exp); n != 1 {
		t.Error("no credit came back to the same lot with the same expiry")
	}
	if got := balance(t, r.e, r.id); got != 1 {
		t.Errorf("balance %d, want 1", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'cancelled' AND ref_id = $1`, b.BookingID); n != 1 {
		t.Error("no cancelled mail row")
	}
}

func TestPGCancelLateForfeitCredit(t *testing.T) {
	r := newCancelRig(t, `{"cancel_window_hours":72}`)
	seedCredits(t, r.e, r.id, 1, "", "all")
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "1")
	if got := r.status(t, b.BookingID); got != "late_cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason <> 'purchase' AND reason <> 'booking'`); n != 0 {
		t.Errorf("%d extra ledger rows", n)
	}
	if got := balance(t, r.e, r.id); got != 0 {
		t.Errorf("balance %d, the credit is not returned", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'late_cancel' AND ref_id = $1`, b.BookingID); n != 1 {
		t.Error("no late_cancel mail row")
	}
}

func TestPGCancelLateFree(t *testing.T) {
	r := newCancelRig(t, `{"cancel_window_hours":72,"late_cancel_rule":"free"}`)
	seedCredits(t, r.e, r.id, 1, "", "all")
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "1")
	if got := r.status(t, b.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if got := balance(t, r.e, r.id); got != 1 {
		t.Errorf("balance %d, want the credit back", got)
	}
}

// TestPGCancelStaleLateChangesNothing: the screen showed a free cancel.
func TestPGCancelStaleLateChangesNothing(t *testing.T) {
	r := newCancelRig(t, `{"cancel_window_hours":72}`)
	seedCredits(t, r.e, r.id, 1, "", "all")
	b := mustBook(t, args(r.session, r.id))
	res := r.cust.post("/cancel", url.Values{"session": {itoa(int(r.session))}, "late": {"0"}})
	if res.Headers["Location"] != "/book?session="+itoa(int(r.session))+"&step=cancel" || r.status(t, b.BookingID) != "booked" {
		t.Errorf("answer %q, status %q", res.Headers["Location"], r.status(t, b.BookingID))
	}
}

func TestPGCancelLimitedMembershipCounts(t *testing.T) {
	r := newCancelRig(t, `{"cancel_window_hours":72}`)
	seedMembership(t, r.e, r.id, 1, "month", "all")
	// Two sessions at the same instant share a month.
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	other := seedSession(t, r.e, "c2", 5, start)
	b := mustBook(t, args(r.session, r.id))
	if b.Source != "membership" {
		t.Fatalf("%+v", b)
	}
	if res := mustBook(t, args(other, r.id)); res.Source != "desk" {
		t.Errorf("allowance used up: %+v", res)
	}
	seed(t, r.e, `UPDATE cb_bookings SET status = 'cancelled' WHERE session_id = $1`, other)
	r.cancel(t, r.session, "1")
	if got := r.status(t, b.BookingID); got != "late_cancelled" {
		t.Fatalf("status %q", got)
	}
	// The late cancel still counts as used.
	if res := mustBook(t, args(other, r.id)); res.Source != "desk" {
		t.Errorf("after a late cancel: %+v", res)
	}
}

func TestPGCancelFreeMembershipGivesAllowanceBack(t *testing.T) {
	r := newCancelRig(t, "")
	seedMembership(t, r.e, r.id, 1, "month", "all")
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	other := seedSession(t, r.e, "c2", 5, start)
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "0")
	if got := r.status(t, b.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if res := mustBook(t, args(other, r.id)); res.Source != "membership" {
		t.Errorf("after a free cancel: %+v", res)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d ledger rows for a membership", n)
	}
}

func TestPGCancelUnlimitedNoteOnly(t *testing.T) {
	r := newCancelRig(t, `{"cancel_window_hours":72}`)
	seedMembership(t, r.e, r.id, 0, "", "all")
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "1")
	if got := r.status(t, b.BookingID); got != "late_cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d ledger rows", n)
	}
	// Still bookable: unlimited.
	other := seedSession(t, r.e, "c2", 5, time.Now().Add(49*time.Hour))
	if res := mustBook(t, args(other, r.id)); res.Source != "membership" {
		t.Errorf("%+v", res)
	}
}

func TestPGCancelTwice(t *testing.T) {
	r := newCancelRig(t, "")
	seedCredits(t, r.e, r.id, 1, "", "all")
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "0")
	r.cancel(t, r.session, "0")
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel' AND booking_id = $1`, b.BookingID); n != 1 {
		t.Errorf("%d cancel ledger rows, want 1", n)
	}
	if got := balance(t, r.e, r.id); got != 1 {
		t.Errorf("balance %d", got)
	}
}

func TestPGCancelOtherCustomer(t *testing.T) {
	r := newCancelRig(t, "")
	seedCredits(t, r.e, r.id, 1, "", "all")
	b := mustBook(t, args(r.session, r.id))
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	res := other.post("/cancel", url.Values{"session": {itoa(int(r.session))}, "late": {"0"}})
	if res.Headers["Location"] != "/account" || r.status(t, b.BookingID) != "booked" {
		t.Errorf("answer %q, status %q", res.Headers["Location"], r.status(t, b.BookingID))
	}
}

// TestPGCancelCardBookingCreditBack: a card booking from a paid drop-in,
// cancelled in the window, gets its class back as a credit.
func TestPGCancelCardBookingCreditBack(t *testing.T) {
	r := newCancelRig(t, "")
	dropIn := seedSyncedProduct(t, r.e, "drop-in", 2200)
	res := mustStart(t, dropIn, r.id, r.session)
	cs := "cs_test_cardcancel"
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = $2 WHERE id = $1`, res.PurchaseID, cs)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	if got := balance(t, r.e, r.id); got != 0 {
		t.Fatalf("balance %d after the booking, want 0", got)
	}
	r.cancel(t, r.session, "0")
	if got := r.status(t, res.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel' AND delta = 1 AND booking_id = $1 AND purchase_id = $2`, res.BookingID, res.PurchaseID); n != 1 {
		t.Error("no credit came back to the purchase")
	}
	if got := balance(t, r.e, r.id); got != 1 {
		t.Errorf("balance %d, want 1", got)
	}
}

// TestPGCancelAfterRefundGivesNothingBack: a full refund voids the purchase,
// so cancelling its booking afterwards must not bring a usable credit back.
func TestPGCancelAfterRefundGivesNothingBack(t *testing.T) {
	r := newCancelRig(t, "")
	dropIn := seedSyncedProduct(t, r.e, "drop-in", 2200)
	res := mustStart(t, dropIn, r.id, r.session)
	cs := "cs_test_refundcancel"
	seed(t, r.e, `UPDATE cb_purchases SET stripe_checkout_id = $2 WHERE id = $1`, res.PurchaseID, cs)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, PaymentIntent: "pi_rc"})
	if out, err := applyRefund(chargeInfo{ID: "ch_rc", PaymentIntent: "pi_rc", Amount: 2200, AmountRefunded: 2200, Refunded: true}); err != nil || out != "refunded" {
		t.Fatalf("refund: %q %v", out, err)
	}
	r.cancel(t, r.session, "0")
	if got := r.status(t, res.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel'`); n != 0 {
		t.Errorf("%d cancel credit rows on a refunded purchase", n)
	}
	if got := balance(t, r.e, r.id); got != 0 {
		t.Errorf("balance %d, want 0", got)
	}
}

// TestPGPublicCancelNoAudit: a customer's own cancel writes no audit row.
func TestPGPublicCancelNoAudit(t *testing.T) {
	r := newCancelRig(t, "")
	seedCredits(t, r.e, r.id, 1, "", "all")
	b := mustBook(t, args(r.session, r.id))
	r.cancel(t, r.session, "0")
	if got := r.status(t, b.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_audit`); n != 0 {
		t.Errorf("%d audit rows for the customer's own cancel", n)
	}
}

func TestPGCancelAttendeesGiveBackWhatTheyCost(t *testing.T) {
	r := newCancelRig(t, "")
	lot := seedCredits(t, r.e, r.id, 4, "", "all")
	a := args(r.session, r.id)
	a.Attendees = attendeesN(3)
	b := mustBook(t, a)
	if got := balance(t, r.e, r.id); got != 1 {
		t.Fatalf("balance %d after booking, want 1", got)
	}
	r.cancel(t, r.session, "0")
	if got := r.status(t, b.BookingID); got != "cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel' AND delta = 3 AND booking_id = $1 AND purchase_id = $2`, b.BookingID, lot); n != 1 {
		t.Error("no +3 row came back to the same lot")
	}
	if got := balance(t, r.e, r.id); got != 4 {
		t.Errorf("balance %d, want 4", got)
	}
}

func TestPGCancelAttendeesLateForfeitGivesNothing(t *testing.T) {
	r := newCancelRig(t, `{"cancel_window_hours":72}`)
	seedCredits(t, r.e, r.id, 4, "", "all")
	a := args(r.session, r.id)
	a.Attendees = attendeesN(3)
	b := mustBook(t, a)
	r.cancel(t, r.session, "1")
	if got := r.status(t, b.BookingID); got != "late_cancelled" {
		t.Fatalf("status %q", got)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel'`); n != 0 {
		t.Errorf("%d cancel rows after a forfeited cancel", n)
	}
	if got := balance(t, r.e, r.id); got != 1 {
		t.Errorf("balance %d, want 1", got)
	}
}
