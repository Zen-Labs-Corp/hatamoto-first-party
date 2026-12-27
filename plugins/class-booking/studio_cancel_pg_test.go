package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func studioCancel(t *testing.T, session int64) map[string]any {
	t.Helper()
	code, out := adminPost(t, "/admin/sessions/{id}/cancel", map[string]string{"id": fmt.Sprint(session)}, asEditor, "")
	if code != http.StatusOK {
		t.Fatalf("cancel: %d %v", code, out)
	}
	return out
}

// cancelFixture books a session five ways: a card booking (paid pack), a pack
// credit, the desk, a membership and a held card booking, and adds a waitlist
// row. It returns the session and the booking ids by name.
func cancelFixture(t *testing.T, e *pgEnvT) (int64, map[string]int64, map[string]int64) {
	t.Helper()
	s := bookFixture(t, e, 10)
	ids, purchases := map[string]int64{}, map[string]int64{}
	pack := seedSyncedProduct(t, e, "pack", 10000)

	card := addCustomer(t, e, true)
	res, cs := startPaid(t, e, pack, card, s)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	ids["card"], purchases["card"] = res.BookingID, res.PurchaseID

	credit := addCustomer(t, e, true)
	purchases["credit"] = seedCredits(t, e, credit, 2, time.Now().Add(60*24*time.Hour).UTC().Format(time.RFC3339), "all")
	ids["credit"] = mustBook(t, args(s, credit)).BookingID

	ids["desk"] = mustBook(t, args(s, addCustomer(t, e, true))).BookingID

	mem := addCustomer(t, e, true)
	seedMembership(t, e, mem, 0, "", "all")
	ids["membership"] = mustBook(t, args(s, mem)).BookingID

	held := addCustomer(t, e, true)
	res2 := mustStart(t, pack, held, s)
	ids["held"], purchases["held"] = res2.BookingID, res2.PurchaseID

	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2)`, s, addCustomer(t, e, true))
	return s, ids, purchases
}

func TestPGStudioCancel(t *testing.T) {
	e := pgStudio(t)
	s, ids, purchases := cancelFixture(t, e)
	out := studioCancel(t, s)
	if out["cancelled"] != true || out["bookings"] != float64(5) || out["credits"] != float64(2) || out["mails"] != float64(4) {
		t.Fatalf("answer %v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND status = 'cancelled_by_studio'`, s); n != 5 {
		t.Errorf("%d bookings cancelled_by_studio, want 5", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND status = 'cancelled' AND cancelled_at IS NOT NULL`, s); n != 1 {
		t.Error("session not cancelled")
	}
	for _, who := range []string{"card", "credit"} {
		if n := count(t, e, `SELECT count(*) FROM cb_credits k JOIN cb_credits d ON d.booking_id = k.booking_id AND d.reason = 'booking'
			WHERE k.booking_id = $1 AND k.reason = 'session_cancelled' AND k.delta = 1 AND k.purchase_id = $2 AND k.expires_at IS NOT DISTINCT FROM d.expires_at`, ids[who], purchases[who]); n != 1 {
			t.Errorf("%s: no +1 session_cancelled row on the original purchase and expiry", who)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'session_cancelled'`); n != 2 {
		t.Errorf("%d session_cancelled rows, want 2 (card and credit only)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'session_cancelled'`); n != 4 {
		t.Errorf("%d mails, want 4", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'session_cancelled' AND ref_id = $1`, ids["held"]); n != 0 {
		t.Error("a held booking was mailed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_waitlist WHERE session_id = $1`, s); n != 0 {
		t.Error("waitlist not emptied")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'session_cancel' AND ref_id = $1 AND actor_role = 'editor'`, s); n != 1 {
		t.Error("no audit row")
	}
}

func TestPGStudioCancelTwice(t *testing.T) {
	e := pgStudio(t)
	s, _, _ := cancelFixture(t, e)
	studioCancel(t, s)
	credits, mails, audit := count(t, e, `SELECT count(*) FROM cb_credits`), count(t, e, `SELECT count(*) FROM cb_mail_queue`), count(t, e, `SELECT count(*) FROM cb_audit`)
	out := studioCancel(t, s)
	if out["cancelled"] != false || out["already"] != true {
		t.Errorf("answer %v", out)
	}
	if count(t, e, `SELECT count(*) FROM cb_credits`) != credits || count(t, e, `SELECT count(*) FROM cb_mail_queue`) != mails || count(t, e, `SELECT count(*) FROM cb_audit`) != audit {
		t.Error("a second cancel wrote rows")
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cancel", map[string]string{"id": "99999"}, asEditor, ""); code != http.StatusNotFound {
		t.Errorf("unknown session: %d", code)
	}
}

func TestPGStudioCancelRefundedNoCredit(t *testing.T) {
	e := pgStudio(t)
	s, ids, purchases := cancelFixture(t, e)
	seed(t, e, `UPDATE cb_purchases SET status = 'refunded' WHERE id = $1`, purchases["card"])
	out := studioCancel(t, s)
	if out["credits"] != float64(1) {
		t.Errorf("credits %v, want 1 (the pack credit only)", out["credits"])
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND reason = 'session_cancelled'`, ids["card"]); n != 0 {
		t.Error("a refunded purchase got a credit back")
	}
}

func TestPGStudioCancelMembershipNotCounted(t *testing.T) {
	e := pgStudio(t)
	bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedMembership(t, e, c, 1, "week", "all")
	week := time.Now().UTC().Add(14 * 24 * time.Hour)
	start := time.Date(week.Year(), week.Month(), week.Day()-int(week.Weekday()+6)%7, 12, 0, 0, 0, time.UTC)
	first, second := seedSession(t, e, "c1", 5, start), seedSession(t, e, "c1", 5, start.AddDate(0, 0, 1))
	if res := mustBook(t, args(first, c)); res.Source != "membership" {
		t.Fatalf("%+v", res)
	}
	a := args(second, c)
	a.AllowDesk = false
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Fatalf("at the limit: %+v", res)
	}
	studioCancel(t, first)
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Error("a membership booking got a credit")
	}
	if res := mustBook(t, a); res.Reason != "booked" || res.Source != "membership" {
		t.Errorf("after the studio cancelled: %+v", res)
	}
}

func TestPGStudioCancelThenLateGrant(t *testing.T) {
	e := pgStudio(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	studioCancel(t, s)
	out := mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs})
	if !out.Granted || out.Booked || out.LapsedBooking != 0 {
		t.Fatalf("%+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled_by_studio'`, res.BookingID); n != 1 {
		t.Error("the booking changed")
	}
	if got := balance(t, e, c); got != 3 {
		t.Errorf("balance %d, want the full grant 3", got)
	}
}

func TestPGStudioCancelAttendeesGiveBackWhatTheyCost(t *testing.T) {
	e := pgStudio(t)
	s := bookFixture(t, e, 10)
	c := addCustomer(t, e, true)
	lot := seedCredits(t, e, c, 4, "", "all")
	a := args(s, c)
	a.Attendees = attendeesN(3)
	b := mustBook(t, a)
	if got := balance(t, e, c); got != 1 {
		t.Fatalf("balance %d after booking, want 1", got)
	}
	studioCancel(t, s)
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'session_cancelled' AND delta = 3 AND booking_id = $1 AND purchase_id = $2`, b.BookingID, lot); n != 1 {
		t.Error("no +3 session_cancelled row on the original purchase")
	}
	if got := balance(t, e, c); got != 4 {
		t.Errorf("balance %d, want 4", got)
	}
}
