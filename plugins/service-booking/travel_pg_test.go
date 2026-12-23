package main

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

// travelCells copies the live cells (owner and cell start) into a table so a
// later state can be compared with it.
func travelCells(t *testing.T, e *pgEnvT, name string) {
	t.Helper()
	seed(t, e, `CREATE TABLE `+name+` AS SELECT owner_kind, owner_id, cell_start FROM sbk_cells`)
}

// travelService makes "colour" (90 minutes, 15 minutes buffer) a visit at the
// customer's address; the travel setting is its default of 30 minutes.
func travelService(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `UPDATE sbk_services SET location = 'at_customer' WHERE service_id = 'colour'`)
}

// A visit at the customer's address takes the person's travel minutes before
// and after it, and the cells of the hold and of the confirmed booking are the
// same set (ISC-4). Colour: 30 + 90 + 15 + 30 minutes = 33 cells.
func TestPGTravelHoldConfirmSameCells(t *testing.T) {
	e := holdSalon(t)
	withAreas(t)
	travelService(t, e)
	hold := postHold(t, visitForm("0", "KF1 4RD", "12 Elm Road", "", raceFormToken(t))) // the earliest start of the window: 09:00
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'staff' AND hold_id IS NOT NULL`); n != 33 {
		t.Fatalf("%d person cells in the hold, want 33", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'resource'`); n != 0 {
		t.Errorf("%d room cells, want none", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE cell_start = '2027-01-15T08:30:00Z'`); n != 1 {
		t.Error("the travel before the visit is not held")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE cell_start = '2027-01-15T11:00:00Z'`); n != 1 {
		t.Error("the travel after the visit is not held")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE cells_wanted = cells_taken AND cells_wanted = 33 AND visit IS NOT NULL`); n != 1 {
		t.Error("the hold row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE items->0->>'travel' = '30'`); n != 1 {
		t.Error("the hold item does not carry the travel")
	}
	travelCells(t, e, "cells_after_hold")

	done := postDetails(t, detailsForm(hold.Query().Get("t"), nil))
	if done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items WHERE travel_minutes = 30 AND service_id = 'colour' AND resource_id IS NULL`); n != 1 {
		t.Error("the item does not carry the travel")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed' AND cells_wanted = 33 AND cells_taken = 33
      AND starts_at = '2027-01-15T09:00:00Z' AND ends_at = '2027-01-15T10:30:00Z'`); n != 1 {
		t.Error("the booking row is not as expected")
	}
	for _, q := range []string{
		`SELECT count(*) FROM (SELECT owner_kind, owner_id, cell_start FROM sbk_cells EXCEPT SELECT * FROM cells_after_hold) x`,
		`SELECT count(*) FROM (SELECT * FROM cells_after_hold EXCEPT SELECT owner_kind, owner_id, cell_start FROM sbk_cells) x`,
	} {
		if n := count(t, e, q); n != 0 {
			t.Errorf("the confirmed cells differ from the held cells (%d)", n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id IS NULL`); n != 0 {
		t.Error("a cell is left on the hold")
	}
}

// At the business nothing changes: the cells are exactly today's (A4).
func TestPGTravelAtBusinessUnchanged(t *testing.T) {
	e := holdSalon(t)
	hold := postHold(t, holdForm([]string{"colour"}, "", "2027-01-15", holdSlot, raceFormToken(t)))
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'staff'`); n != (90+15)/5 {
		t.Errorf("%d person cells in the hold, want %d", n, (90+15)/5)
	}
	if done := postDetails(t, detailsForm(hold.Query().Get("t"), nil)); done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE cells_wanted = 21 AND cells_taken = 21`); n != 1 {
		t.Error("the booking row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items WHERE travel_minutes = 0`); n != 1 {
		t.Error("the item carries travel")
	}
}

// Two visits of one person at addresses are two travels apart: the first
// holds 09:30 to 12:15 (30 + 90 + 15 + 30 minutes), and the second needs its
// own 30 minutes before it, so the first start offered is 12:45.
func TestPGTravelBlocksNeighbours(t *testing.T) {
	e := holdSalon(t)
	withAreas(t)
	travelService(t, e)
	try := func(window string) *url.URL {
		v := visitForm(window, "KF1 4RD", "12 Elm Road", "", raceFormToken(t))
		v.Set("staff", "1")
		return postHold(t, v)
	}
	hold := try("0") // Priya, 09:00: her cells run 08:30 to 11:15 with the travel
	if done := postDetails(t, detailsForm(hold.Query().Get("t"), nil)); done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	if u := try("0"); u.Path != pathDetails {
		t.Fatalf("the next visit in the window = %s, want a hold after the travel", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE staff_id = 1 AND starts_at = '2027-01-15T11:45:00Z'`); n != 1 {
		t.Error("the second visit was not placed after the travel of the first (11:45)")
	}
	if u := try("0"); u.Path != pathSlots || u.Query().Get("step") != stepTaken {
		t.Errorf("a full window = %s, want taken", u)
	}
	if n := count(t, e, `SELECT count(*) FROM (SELECT owner_id, cell_start FROM sbk_cells GROUP BY 1, 2 HAVING count(*) > 1) x`); n != 0 {
		t.Error("overlapping cells")
	}
}

// A phone booking of a visit at the customer's address takes the travel cells;
// a room is refused for it; an at-business service takes today's cells.
func TestPGTravelPhoneBooking(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `UPDATE sbk_services SET location = 'at_customer' WHERE service_id = 'colour'`)
	if code, body := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("colour", 1, 0, "10:00", "Ana", "ana@example.test")); code != http.StatusOK {
		t.Fatalf("phone booking = %d %v", code, body)
	}
	// colour is 60 minutes + 15 buffer here: 30 + 60 + 15 + 30 = 27 cells.
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = 1 AND owner_kind = 'staff'`); n != 27 {
		t.Errorf("%d cells, want 27", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = 1 AND cell_start = '2027-01-15T09:30:00Z'`); n != 1 {
		t.Error("the travel before the visit is not taken")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = 1 AND cells_wanted = 27 AND cells_taken = 27
      AND starts_at = '2027-01-15T10:00:00Z' AND ends_at = '2027-01-15T11:00:00Z'`); n != 1 {
		t.Error("the booking row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items WHERE booking_id = 1 AND travel_minutes = 30 AND starts_at = '2027-01-15T10:00:00Z'`); n != 1 {
		t.Error("the item does not carry the travel")
	}
	// Inside the travel after the visit.
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 1, 0, "11:30", "Bo", "")); code != http.StatusConflict {
		t.Errorf("a booking inside the travel = %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 1, 0, "12:00", "Bo", "")); code != http.StatusOK {
		t.Errorf("a booking after the travel = %d", code)
	}
	// A room is not used by a visit at an address.
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("colour", 2, 1, "10:00", "Cy", "")); code != http.StatusBadRequest {
		t.Errorf("a room for a visit at an address = %d, want 400", code)
	}
}

// The engine input carries the travel setting for visits at an address only,
// and the hold lines carry what the engine placed.
func TestAvailabilityInputTravel(t *testing.T) {
	a := availability{Services: []availService{
		{ID: "survey", Minutes: 60, Location: locCustomer},
		{ID: "cut", Minutes: 60, Location: locBusiness},
		{ID: "old", Minutes: 60},
	}}
	set := defaultSettings()
	set.TravelMinutes = 45
	in := a.input(set, 0, modeInPerson)
	for i, want := range []int{45, 0, 0} {
		if got := in.Services[i].TravelMin; got != want {
			t.Errorf("%s: TravelMin = %d, want %d", in.Services[i].ID, got, want)
		}
	}
	if got := itemsOf(slots.Slot{Items: []slots.Item{{ServiceID: "survey", TravelMin: 45}}}); len(got) != 1 || got[0].Travel != 45 {
		t.Errorf("hold lines = %+v", got)
	}
}
