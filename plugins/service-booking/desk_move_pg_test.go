package main

import (
	"net/http"
	"testing"
)

func moveBody(start string) string { return `{"date":"2027-01-15","start":"` + start + `"}` }

func TestDeskMoveInsideWindowAllowed(t *testing.T) {
	e := manageSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	// A client could not move a visit this close; the desk can.
	at(t, "2027-01-15T08:00:00Z")
	code, body := deskPost(t, "move", itoa(id), asEditor, moveBody("11:00"))
	if code != http.StatusOK || body["moved"] != true {
		t.Fatalf("move = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND starts_at = '2027-01-15T11:00:00Z' AND moves = 1 AND status = 'confirmed'`, id); n != 1 {
		t.Error("the booking did not move")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'changed' AND to_email = 'ana@example.test'`); n != 1 {
		t.Error("the client's changed mail was not queued")
	}
	// The same post again is a repeat: no second move, no second audit row.
	code, body = deskPost(t, "move", itoa(id), asEditor, moveBody("11:00"))
	if code != http.StatusOK || body["moved"] != false {
		t.Errorf("repeat = %d %v", code, body)
	}
	if n := auditRows(t, e, id, "move"); n != 1 {
		t.Errorf("%d move audit rows, want 1", n)
	}
}

func TestDeskMoveAudits(t *testing.T) {
	e := manageSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	if code, _ := deskPost(t, "move", itoa(id), asOwner, moveBody("13:00")); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1 AND action = 'move' AND actor_role = 'owner'
      AND client_id = (SELECT client_id FROM sbk_bookings WHERE id = $1)`, id); n != 1 {
		t.Error("no move audit row with the client")
	}
}

func TestDeskMoveTaken409(t *testing.T) {
	e := manageSalon(t)
	_, first := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	bookOnline(t, e, []string{"cut"}, "1", "2027-01-15T12:00:00Z", "bo@example.test", nil)
	code, _ := deskPost(t, "move", itoa(first), asOwner, moveBody("12:00"))
	if code != http.StatusConflict {
		t.Errorf("move onto a taken time = %d, want 409", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND starts_at = $2::timestamptz AND moves = 0`, first, holdSlot); n != 1 {
		t.Error("the booking moved")
	}
	if n := auditRows(t, e, first, "move"); n != 0 {
		t.Error("a refused move wrote an audit row")
	}
	// Outside the person's hours (hours are 09:00-17:00).
	if code, _ := deskPost(t, "move", itoa(first), asOwner, moveBody("20:00")); code != http.StatusConflict {
		t.Errorf("move after closing = %d, want 409", code)
	}
}

func TestDeskMoveRefusesOtherStatuses(t *testing.T) {
	e := manageSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	seed(t, e, `UPDATE sbk_bookings SET status = 'arrived' WHERE id = $1`, id)
	if code, _ := deskPost(t, "move", itoa(id), asOwner, moveBody("13:00")); code != http.StatusConflict {
		t.Errorf("move of an arrived visit = %d, want 409", code)
	}
	seed(t, e, `UPDATE sbk_bookings SET status = 'confirmed' WHERE id = $1`, id)
	at(t, "2027-01-15T10:30:00Z")
	if code, _ := deskPost(t, "move", itoa(id), asOwner, moveBody("13:00")); code != http.StatusConflict {
		t.Errorf("move of a started visit = %d, want 409", code)
	}
}

func TestDeskCancelAudits(t *testing.T) {
	e := manageSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	if code, body := deskPost(t, "cancel", itoa(id), asEditor, ``); code != http.StatusOK || body["cancelled"] != true {
		t.Fatalf("cancel = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'cancelled'`, id); n != 1 {
		t.Error("not cancelled")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n != 0 {
		t.Error("the cells were not freed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1 AND action = 'cancel' AND actor_role = 'editor'`, id); n != 1 {
		t.Error("no cancel audit row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'cancelled' AND to_email = 'ana@example.test'`); n != 1 {
		t.Error("the client's cancelled mail was not queued")
	}
}

func TestDeskCancelTwice200(t *testing.T) {
	e := manageSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	for i := range 2 {
		if code, _ := deskPost(t, "cancel", itoa(id), asOwner, `{}`); code != http.StatusOK {
			t.Errorf("cancel #%d = %d, want 200", i+1, code)
		}
	}
	if n := auditRows(t, e, id, "cancel"); n != 1 {
		t.Errorf("%d cancel audit rows, want 1", n)
	}
}

func TestDeskCancelRefusesStartedVisit(t *testing.T) {
	e := manageSalon(t)
	_, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	at(t, "2027-01-15T10:30:00Z")
	if code, _ := deskPost(t, "cancel", itoa(id), asOwner, ``); code != http.StatusConflict {
		t.Errorf("cancel of a started visit = %d, want 409", code)
	}
	if n := auditRows(t, e, id, "cancel"); n != 0 {
		t.Error("a refused cancel wrote an audit row")
	}
}

func TestDeskCancelInheritsRefundFlag(t *testing.T) {
	// Outside the window the paid deposit is given back (the owner's Stripe
	// keys are set, so the refund goes out at once).
	e, fs, _, id := confirmedDeposit(t, "")
	if code, body := deskPost(t, "cancel", itoa(id), asOwner, ``); code != http.StatusOK {
		t.Fatalf("cancel = %d %v", code, body)
	}
	if n := len(fs.calls(refunds)); n != 1 {
		t.Errorf("%d refund calls, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'deposit' AND status = 'refunded'`, id); n != 1 {
		t.Error("the deposit is not refunded")
	}

	// Inside the window the deposit is kept.
	e2, fs2, _, id2 := confirmedDeposit(t, `"cancel_window_hours":336`)
	if code, _ := deskPost(t, "cancel", itoa(id2), asOwner, ``); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := len(fs2.calls(refunds)); n != 0 {
		t.Errorf("%d refund calls inside the window, want 0", n)
	}
	if n := count(t, e2, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'deposit' AND status = 'paid'`, id2); n != 1 {
		t.Error("the deposit was not kept inside the window")
	}
}
