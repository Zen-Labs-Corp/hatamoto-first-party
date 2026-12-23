package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// bookVisit books a visit at the customer's address for Priya in the window
// and returns the booking token and id.
func bookVisit(t *testing.T, e *pgEnvT, window string) (string, int64) {
	t.Helper()
	v := visitForm(window, "KF1 4RD", "12 Elm Road", "Side gate", raceFormToken(t))
	v.Set("staff", "1")
	hold := postHold(t, v)
	done := postDetails(t, detailsForm(hold.Query().Get("t"), nil))
	if done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	return done.Query().Get("t"), count(t, e, `SELECT max(id) FROM sbk_bookings`)
}

func windowMoveForm(tok, window, date string) url.Values {
	return url.Values{"t": {tok}, "window": {window}, "date": {date}}
}

// A client moves a visit at the address to another window: the same person,
// the travel cells still kept clear of her other visit, the window updated.
func TestPGVisitMoveToWindow(t *testing.T) {
	e := visitSalon(t)
	tokA, idA := bookVisit(t, e, "0") // Priya 09:00, cells 08:30 to 11:15
	_, idB := bookVisit(t, e, "1")    // Priya 12:00, cells 11:30 to 14:15

	// The manage page offers windows, never start times.
	page := renderPath(t, pathManage, map[string]string{"t": tokA, "step": stepMove, "date": "2027-01-15"})
	ws, _ := page.Content["windows"].([]map[string]any)
	if len(ws) != 2 || page.Content["times"] != nil {
		t.Fatalf("move page = %s", contentJSON(page))
	}
	html := renderFlow(t, "sbk_manage", page.Content)
	if !strings.Contains(html, `name="window" value="1" required`) || strings.Contains(html, `name="start"`) {
		t.Errorf("move html:\n%s", html)
	}

	if u := postManage(t, routeMove, windowMoveForm(tokA, "1", "2027-01-15")); u.Query().Get("step") != stepMoved {
		t.Fatalf("move = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND staff_id = 1 AND moves = 1 AND status = 'confirmed'
      AND starts_at = '2027-01-15T14:45:00Z' AND window_starts_at = '2027-01-15T12:00:00Z' AND window_ends_at = '2027-01-15T16:00:00Z'
      AND cells_wanted = 33 AND cells_taken = 33`, idA); n != 1 {
		t.Error("the booking is not at 14:45 of the afternoon window with 33 cells (after B and its travel)")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, idA); n != 33 {
		t.Errorf("%d cells for the moved visit, want 33", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1 AND cell_start < '2027-01-15T14:15:00Z'`, idA); n != 0 {
		t.Error("the moved visit and its travel overlap the other visit's")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, idB); n != 33 {
		t.Errorf("the other visit has %d cells", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE cell_start = '2027-01-15T08:30:00Z'`); n != 0 {
		t.Error("the old travel cells were not freed")
	}
	// The same post again is a repeat, not a second move.
	if u := postManage(t, routeMove, windowMoveForm(tokA, "1", "2027-01-15")); u.Query().Get("step") != stepMoved {
		t.Errorf("repeat = %s", u)
	}
	if n := count(t, e, `SELECT moves FROM sbk_bookings WHERE id = $1`, idA); n != 1 {
		t.Errorf("%d moves after a repeat", n)
	}
	// A made-up window, a start and a missing date are refused.
	for name, form := range map[string]url.Values{
		"window out of range": windowMoveForm(tokA, "7", "2027-01-15"),
		"start for a visit":   {"t": {tokA}, "start": {"2027-01-15T10:00:00Z"}, "date": {"2027-01-15"}},
		"no date":             {"t": {tokA}, "window": {"0"}},
	} {
		if u := postManage(t, routeMove, form); u.Query().Get("step") == stepMoved {
			t.Errorf("%s: moved (%s)", name, u)
		}
	}
	if n := count(t, e, `SELECT moves FROM sbk_bookings WHERE id = $1`, idA); n != 1 {
		t.Errorf("a refused post moved the booking (%d)", n)
	}
}

// The desk moves to an exact start: the window holding it is kept, none when
// the time is outside every window.
func TestPGVisitDeskMoveSetsWindow(t *testing.T) {
	e := visitSalon(t)
	seed(t, e, `UPDATE sbk_services SET arrival_windows = '[{"label":"8am to 10am","start":"08:00","end":"10:00"}]' WHERE service_id = 'colour'`)
	_, id := bookVisit(t, e, "0")
	code, body := deskPost(t, "move", itoa(id), asOwner, moveBody("12:00"))
	if code != http.StatusOK || body["moved"] != true {
		t.Fatalf("desk move = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND starts_at = '2027-01-15T12:00:00Z'
      AND window_starts_at IS NULL AND window_ends_at IS NULL AND location = 'at_customer'`, id); n != 1 {
		t.Error("a start outside every window keeps a window")
	}
	code, body = deskPost(t, "move", itoa(id), asOwner, moveBody("09:30"))
	if code != http.StatusOK || body["moved"] != true {
		t.Fatalf("desk move back = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND starts_at = '2027-01-15T09:30:00Z'
      AND window_starts_at = '2027-01-15T08:00:00Z' AND window_ends_at = '2027-01-15T10:00:00Z'`, id); n != 1 {
		t.Error("a start inside a window does not get it")
	}
}

// A visit at the business moves as before: by start, no window.
func TestPGVisitMoveAtBusinessUnchanged(t *testing.T) {
	e := visitSalon(t)
	token, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	if u := postManage(t, routeMove, moveForm(token, "2027-01-15T10:15:00Z")); u.Query().Get("step") != stepMoved {
		t.Fatalf("move = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND starts_at = '2027-01-15T10:15:00Z' AND location = 'at_business'
      AND window_starts_at IS NULL AND window_ends_at IS NULL`, id); n != 1 {
		t.Error("an at-business move changed more than the time")
	}
	if u := postManage(t, routeMove, windowMoveForm(token, "0", "2027-01-15")); u.Query().Get("step") == stepMoved {
		t.Error("a window moved a visit at the business")
	}
}
