package main

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

// startedSession shifts the session and its bookings so the class started 30
// minutes ago and ends in 30.
func startedSession(t *testing.T, e *pgEnvT, session int64) {
	t.Helper()
	seed(t, e, `UPDATE cb_sessions SET starts_at = now() - interval '30 minutes', ends_at = now() + interval '30 minutes' WHERE id = $1`, session)
	seed(t, e, `UPDATE cb_bookings SET starts_at = now() - interval '30 minutes', ends_at = now() + interval '30 minutes' WHERE session_id = $1`, session)
}

// classToday moves the session and its bookings to a class that started a
// minute ago, so it is held today.
func classToday(t *testing.T, e *pgEnvT, session int64) {
	t.Helper()
	seed(t, e, `UPDATE cb_sessions SET starts_at = now() - interval '1 minute', ends_at = now() + interval '59 minutes' WHERE id = $1`, session)
	seed(t, e, `UPDATE cb_bookings SET starts_at = now() - interval '1 minute', ends_at = now() + interval '59 minutes' WHERE session_id = $1`, session)
}

// deskBooked books the customer onto the session through bookSeat and returns
// the booking id.
func deskBooked(t *testing.T, e *pgEnvT, session, cust int64) int64 {
	t.Helper()
	res := mustBook(t, args(session, cust))
	if res.Reason != "booked" {
		t.Fatalf("booking: %+v", res)
	}
	return res.BookingID
}

func mark(t *testing.T, route string, booking int64, user string) (int, map[string]any) {
	t.Helper()
	u := asEditor
	if user == "owner" {
		u = asOwner
	}
	return adminPost(t, route, map[string]string{"id": fmt.Sprint(booking)}, u, "{}")
}

// TestPGDeskDoubleClick (ISC-2): ten simultaneous check-ins change one booking
// and write one audit row; every other answer is 200 already.
func TestPGDeskDoubleClick(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	cust := addCustomer(t, e, true)
	booking := deskBooked(t, e, session, cust)
	classToday(t, e, session)
	var mu sync.Mutex
	fresh, already := 0, 0
	startTogether(10, func(int) {
		code, body := mark(t, "/admin/bookings/{id}/checkin", booking, "editor")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case code == http.StatusOK && body["already"] == true:
			already++
		case code == http.StatusOK:
			fresh++
		default:
			t.Errorf("%d %v", code, body)
		}
	})
	if fresh != 1 || already != 9 {
		t.Errorf("%d fresh, %d already", fresh, already)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'attended' AND attended_at IS NOT NULL`, booking); n != 1 {
		t.Error("the booking is not attended")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'checkin'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	// The same for no-show on a started class.
	s2 := bookFixture(t, e, 5)
	b2 := deskBooked(t, e, s2, addCustomer(t, e, true))
	startedSession(t, e, s2)
	startTogether(10, func(int) { mark(t, "/admin/bookings/{id}/noshow", b2, "editor") })
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'noshow'`); n != 1 {
		t.Errorf("%d no-show audit rows, want 1", n)
	}
}

func TestPGCheckinFromNoShow(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	booking := deskBooked(t, e, session, addCustomer(t, e, true))
	startedSession(t, e, session)
	if code, _ := mark(t, "/admin/bookings/{id}/noshow", booking, "editor"); code != http.StatusOK {
		t.Fatalf("no-show %d", code)
	}
	if code, body := mark(t, "/admin/bookings/{id}/checkin", booking, "editor"); code != http.StatusOK || body["already"] == true {
		t.Fatalf("check-in %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'attended'`, booking); n != 1 {
		t.Error("not attended")
	}
	// A held place, a cancelled booking and a cancelled class cannot be checked in.
	held := bookFixture(t, e, 5)
	seedBooking(t, e, held, "held", "10 minutes")
	cancelledClass := bookFixture(t, e, 5)
	cb := deskBooked(t, e, cancelledClass, addCustomer(t, e, true))
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, cancelledClass)
	for name, id := range map[string]int64{"held": count(t, e, `SELECT max(id) FROM cb_bookings WHERE status = 'held'`), "cancelled class": cb} {
		if code, _ := mark(t, "/admin/bookings/{id}/checkin", id, "editor"); code != http.StatusConflict {
			t.Errorf("%s: %d, want 409", name, code)
		}
	}
	if code, _ := mark(t, "/admin/bookings/{id}/checkin", 99999, "editor"); code != http.StatusNotFound {
		t.Errorf("unknown booking: %d, want 404", code)
	}
}

// TestPGCheckinOtherDay: check-in only works on the class's day. A class two
// days ahead and one that ran two days ago answer 409, change nothing and
// write no audit row; the same class moved to today can be checked in.
func TestPGCheckinOtherDay(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	booking := deskBooked(t, e, session, addCustomer(t, e, true))
	for name, shift := range map[string]string{"future": "2 days", "past": "-2 days"} {
		seed(t, e, `UPDATE cb_sessions SET starts_at = now() + $2::interval, ends_at = now() + $2::interval + interval '1 hour' WHERE id = $1`, session, shift)
		if code, _ := mark(t, "/admin/bookings/{id}/checkin", booking, "editor"); code != http.StatusConflict {
			t.Errorf("%s class: %d, want 409", name, code)
		}
		if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND attended_at IS NULL`, booking); n != 1 {
			t.Errorf("%s class: the booking changed", name)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit`); n != 0 {
		t.Errorf("%d audit rows for refused check-ins", n)
	}
	classToday(t, e, session)
	if code, _ := mark(t, "/admin/bookings/{id}/checkin", booking, "editor"); code != http.StatusOK {
		t.Errorf("today's class: %d, want 200", code)
	}
}

func TestPGNoShowBeforeStart(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	booking := deskBooked(t, e, session, addCustomer(t, e, true))
	if code, _ := mark(t, "/admin/bookings/{id}/noshow", booking, "editor"); code != http.StatusConflict {
		t.Errorf("%d, want 409 before the class starts", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit`); n != 0 {
		t.Errorf("%d audit rows for a refused mark", n)
	}
}

// TestPGNoShowRule (ISC-14): a no-show never writes a ledger row.
func TestPGNoShowRule(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	e.settings = `{"late_cancel_rule":"free"}` // the free rule governs cancels only

	// A pack credit stays spent.
	s1 := bookFixture(t, e, 5)
	packer := addCustomer(t, e, true)
	seedCredits(t, e, packer, 3, "", "all")
	b1 := deskBooked(t, e, s1, packer)
	startedSession(t, e, s1)
	rows := count(t, e, `SELECT count(*) FROM cb_credits`)
	if code, _ := mark(t, "/admin/bookings/{id}/noshow", b1, "editor"); code != http.StatusOK {
		t.Fatalf("pack no-show %d", code)
	}
	if n := balance(t, e, packer); n != 2 {
		t.Errorf("pack balance %d, want 2 (spent stays spent)", n)
	}

	// An unlimited membership only records the status.
	s2 := bookFixture(t, e, 5)
	member := addCustomer(t, e, true)
	seedMembership(t, e, member, 0, "", "all")
	b2 := deskBooked(t, e, s2, member)
	startedSession(t, e, s2)
	if code, _ := mark(t, "/admin/bookings/{id}/noshow", b2, "editor"); code != http.StatusOK {
		t.Fatalf("membership no-show %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'no_show' AND source = 'membership'`, b2); n != 1 {
		t.Error("the membership booking is not no_show")
	}

	// A limited membership counts the no-show in its allowance.
	limited := addCustomer(t, e, true)
	seedMembership(t, e, limited, 1, "month", "all")
	s3 := bookFixture(t, e, 5)
	b3 := deskBooked(t, e, s3, limited)
	startedSession(t, e, s3)
	if code, _ := mark(t, "/admin/bookings/{id}/noshow", b3, "editor"); code != http.StatusOK {
		t.Fatalf("limited no-show %d", code)
	}
	s4 := seedSession(t, e, "c4", 5, time.Now().Add(2*time.Hour).Truncate(time.Minute))
	if time.Now().UTC().Month() == time.Now().Add(2*time.Hour).UTC().Month() {
		if res := mustBook(t, args(s4, limited)); res.Source == "membership" {
			t.Errorf("the no-show did not count: %+v", res)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != rows {
		t.Errorf("%d ledger rows, want the %d from before the no-shows", n, rows)
	}
}

// TestPGDeskAudit (ISC-3): who, what, which booking; no detail.
func TestPGDeskAudit(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	booking := deskBooked(t, e, session, addCustomer(t, e, true))
	classToday(t, e, session)
	if code, _ := mark(t, "/admin/bookings/{id}/checkin", booking, "owner"); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'owner' AND actor_id = 'u-owner' AND action = 'checkin' AND ref_kind = 'booking' AND ref_id = $1 AND detail = ''`, booking); n != 1 {
		t.Error("the audit row is not as expected")
	}
}
