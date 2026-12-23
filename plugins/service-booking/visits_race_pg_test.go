package main

import (
	"net/http"
	"net/url"
	"sync"
	"testing"
)

const windowRacers = 20

// raceForWindow posts windowRacers holds for window 0 of the day at once (each
// with its own form token, released together by a barrier) and returns what
// each answered. Every post goes through the hold route, the code a customer
// reaches.
func raceForWindow(t *testing.T) []*url.URL {
	t.Helper()
	fts := make([]string, windowRacers)
	for i := range fts {
		fts[i] = raceFormToken(t)
	}
	locs := make([]*url.URL, windowRacers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range windowRacers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := serve(formPost(routeHold, routeHold, visitForm("0", "KF1 4RD", "12 Elm Road", "", fts[i])))
			if err != nil || res.Status != http.StatusSeeOther {
				t.Errorf("guest %d: %d %q %v", i, res.Status, res.Body, err)
				return
			}
			locs[i], _ = url.Parse(res.Headers["Location"])
		}()
	}
	close(start)
	wg.Wait()
	return locs
}

// sortOut splits the answers into the hold tokens of the winners and the
// number of refusals that are a lost race (step taken).
func sortOut(t *testing.T, locs []*url.URL) (winners []string, taken int) {
	t.Helper()
	for _, u := range locs {
		switch {
		case u == nil:
		case u.Path == pathDetails:
			winners = append(winners, u.Query().Get("t"))
		case u.Path == pathSlots && u.Query().Get("step") == stepTaken:
			taken++
		default:
			t.Errorf("unexpected location %s", u)
		}
	}
	return winners, taken
}

// raceSetup is a service of 180 minutes at the customer's address with 30
// minutes of travel before and after and no buffer; people work 09:00 to
// 17:00. In the window 8am to 12pm one person can take exactly one visit: a
// second would start after 12:30.
func raceSetup(t *testing.T, onePerson bool) *pgEnvT {
	t.Helper()
	e := visitSalon(t)
	seed(t, e, `UPDATE sbk_services SET duration_minutes = 180, buffer_after_minutes = 0 WHERE service_id = 'colour'`)
	if onePerson {
		seed(t, e, `DELETE FROM sbk_hours WHERE staff_id = 2`)
	}
	return e
}

// A1: N parallel holds on the last place of a window give exactly one hold,
// one booking and no overlap; every other guest is told the time was taken.
func TestPGWindowLastPlaceRace(t *testing.T) {
	e := raceSetup(t, true)
	winners, taken := sortOut(t, raceForWindow(t))
	t.Logf("%d winner, %d taken among %d guests", len(winners), taken, windowRacers)
	if len(winners) != 1 || taken != windowRacers-1 {
		t.Fatalf("%d winners and %d taken among %d guests", len(winners), taken, windowRacers)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 1 {
		t.Errorf("%d holds, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE cells_wanted <> cells_taken`); n != 0 {
		t.Errorf("%d holds with missing cells", n)
	}
	if done := postDetails(t, detailsForm(winners[0], nil)); done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed' AND window_starts_at = '2027-01-15T08:00:00Z'
      AND window_ends_at = '2027-01-15T12:00:00Z'`); n != 1 {
		t.Errorf("%d confirmed bookings in the window, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 1 {
		t.Errorf("%d bookings, want 1", n)
	}
	// 180 minutes of visit and 2 x 30 of travel, in 5-minute cells.
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'staff'`); n != (180+2*30)/5 {
		t.Errorf("%d person cells, want %d", n, (180+2*30)/5)
	}
	if n := count(t, e, `SELECT count(*) FROM (SELECT owner_kind, owner_id, cell_start FROM sbk_cells GROUP BY 1, 2, 3 HAVING count(*) > 1) x`); n != 0 {
		t.Error("overlapping cells")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id IS NULL`); n != 0 {
		t.Errorf("%d cells left on a hold", n)
	}
}

// Two people, two places in the window: exactly two holds, one per person,
// and both confirm.
func TestPGWindowTwoPeopleTwoPlaces(t *testing.T) {
	e := raceSetup(t, false)
	winners, taken := sortOut(t, raceForWindow(t))
	t.Logf("%d winners, %d taken among %d guests", len(winners), taken, windowRacers)
	if len(winners) != 2 || taken != windowRacers-2 {
		t.Fatalf("%d winners and %d taken among %d guests", len(winners), taken, windowRacers)
	}
	for _, tok := range winners {
		if done := postDetails(t, detailsForm(tok, url.Values{"email": {tok + "@example.test"}})); done.Path != pathConfirmed {
			t.Fatalf("details = %s", done)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed'`); n != 2 {
		t.Errorf("%d confirmed bookings, want 2", n)
	}
	if n := count(t, e, `SELECT count(DISTINCT staff_id) FROM sbk_bookings`); n != 2 {
		t.Errorf("%d people booked, want one booking each of two", n)
	}
	if n := count(t, e, `SELECT count(*) FROM (SELECT owner_kind, owner_id, cell_start FROM sbk_cells GROUP BY 1, 2, 3 HAVING count(*) > 1) x`); n != 0 {
		t.Error("overlapping cells")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 0 {
		t.Errorf("%d holds left after both confirmed", n)
	}
}
