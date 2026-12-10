package main

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
)

func deskCancel(t *testing.T, booking int64, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/bookings/{id}/cancel", map[string]string{"id": fmt.Sprint(booking)}, asEditor, body)
}

// creditBooked books the customer onto the session with one credit of a pack.
func creditBooked(t *testing.T, e *pgEnvT, session int64) (cust, booking int64) {
	t.Helper()
	cust = addCustomer(t, e, true)
	seedCredits(t, e, cust, 1, "", "all")
	res := mustBook(t, args(session, cust))
	if res.Source != "credit" {
		t.Fatalf("%+v", res)
	}
	return cust, res.BookingID
}

func TestPGDeskCancelFree(t *testing.T) {
	e := openPG(t)
	e.settings = `{"cancel_window_hours":12}`
	withBookHost(t)
	cust, booking := creditBooked(t, e, bookFixture(t, e, 5))
	code, body := deskCancel(t, booking, `{}`)
	if code != http.StatusOK || body["status"] != "cancelled" || body["credit_back"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if n := balance(t, e, cust); n != 1 {
		t.Errorf("balance %d, want the credit back", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'editor' AND actor_id = 'u-editor' AND action = 'booking_cancel' AND ref_kind = 'booking' AND ref_id = $1 AND detail = ''`, booking); n != 1 {
		t.Error("no audit row")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'cancelled' AND ref_id = $1`, booking); n != 1 {
		t.Error("no cancelled mail")
	}
}

func TestPGDeskCancelLateForfeit(t *testing.T) {
	e := openPG(t)
	e.settings = `{"cancel_window_hours":72}`
	withBookHost(t)
	cust, booking := creditBooked(t, e, bookFixture(t, e, 5))
	code, body := deskCancel(t, booking, `{"waive":false}`)
	if code != http.StatusOK || body["status"] != "late_cancelled" || body["credit_back"] != false {
		t.Fatalf("%d %v", code, body)
	}
	if n := balance(t, e, cust); n != 0 {
		t.Errorf("balance %d, the credit is not returned", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'booking_cancel' AND detail = ''`); n != 1 {
		t.Error("no audit row")
	}
}

func TestPGDeskCancelWaive(t *testing.T) {
	e := openPG(t)
	e.settings = `{"cancel_window_hours":72}`
	withBookHost(t)
	cust, booking := creditBooked(t, e, bookFixture(t, e, 5))
	code, body := deskCancel(t, booking, `{"waive":true}`)
	if code != http.StatusOK || body["status"] != "cancelled" || body["credit_back"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if n := balance(t, e, cust); n != 1 {
		t.Errorf("balance %d, want the credit back", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'booking_cancel' AND detail = 'waived' AND ref_id = $1`, booking); n != 1 {
		t.Error("the audit row does not say waived")
	}
}

// TestPGDeskCancelPaidDesk: a desk booking marked paid is cancelled in time and
// gets its class back (pay's rule: a booking ledger row exists).
func TestPGDeskCancelPaidDesk(t *testing.T) {
	e := openPG(t)
	e.settings = `{"cancel_window_hours":12}`
	session, cust, booking := deskBookingFixture(t, e)
	if code, body := paid(t, booking, "cash"); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	code, body := deskCancel(t, booking, `{}`)
	if code != http.StatusOK || body["credit_back"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1 AND reason = 'cancel' AND delta = 1`, cust); n != 1 {
		t.Errorf("%d cancel credits, want 1", n)
	}
	// An unpaid desk booking is cancelled without any ledger row.
	other := addCustomer(t, e, true)
	unpaid := mustBook(t, args(session, other)).BookingID
	if code, body := deskCancel(t, unpaid, `{}`); code != http.StatusOK || body["credit_back"] != false {
		t.Errorf("unpaid: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1`, other); n != 0 {
		t.Errorf("%d ledger rows for the unpaid booking", n)
	}
}

// TestPGDeskCancelTwice (ISC-2): ten clicks make one cancel and one audit row.
func TestPGDeskCancelTwice(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	_, booking := creditBooked(t, e, bookFixture(t, e, 5))
	var mu sync.Mutex
	fresh, already := 0, 0
	startTogether(10, func(int) {
		code, body := deskCancel(t, booking, `{}`)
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
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'booking_cancel'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'cancel'`); n != 1 {
		t.Errorf("%d credits back, want 1", n)
	}
}

func TestPGDeskCancelRefusals(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	_, booking := creditBooked(t, e, session)
	if code, _ := deskCancel(t, 99999, `{}`); code != http.StatusNotFound {
		t.Errorf("unknown booking: %d, want 404", code)
	}
	seed(t, e, `UPDATE cb_bookings SET status = 'attended' WHERE id = $1`, booking)
	if code, _ := deskCancel(t, booking, `{}`); code != http.StatusConflict {
		t.Errorf("attended booking: %d, want 409", code)
	}
	started := bookFixture(t, e, 5)
	_, sb := creditBooked(t, e, started)
	startedSession(t, e, started)
	if code, _ := deskCancel(t, sb, `{}`); code != http.StatusConflict {
		t.Errorf("started class: %d, want 409", code)
	}
}
