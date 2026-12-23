package main

import (
	"sync"
	"testing"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

// prereqSalon is holdSalon with a 30 minute test service "patch" that colour
// asks for, 48 hours ahead.
func prereqSalon(t *testing.T) *pgEnvT {
	t.Helper()
	e := holdSalon(t)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes) VALUES ('patch', 'Patch test', 30)`)
	seed(t, e, `UPDATE sbk_services SET requires_service_id = 'patch' WHERE service_id = 'colour'`)
	return e
}

func TestPGHasValidTest(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_services (service_id, name) VALUES ('patch', 'Patch test')`)
	seed(t, e, `INSERT INTO sbk_clients (name, email) VALUES ('Ana', 'Ana@Example.test'), ('Bo', 'bo@example.test'), ('NoMail', '')`)
	day := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	rec := func(client int, daysBefore int, result string) {
		seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result) VALUES ($1, 'patch', $2::date - $3::int, $4)`,
			client, day.Format(dateLayout), daysBefore, result)
	}
	check := func(name, email string, want bool) {
		t.Helper()
		got, err := hasValidTest(email, "patch", day, 183)
		if err != nil || got != want {
			t.Errorf("%s: %v, %v, want %v", name, got, err, want)
		}
	}
	check("no record", "ana@example.test", false)
	rec(1, 184, "pass")
	check("a pass at 184 days", "ana@example.test", false)
	rec(1, 182, "fail")
	check("a fail at 182 days", "ana@example.test", false)
	rec(1, 182, "pass")
	check("a pass at 182 days", "ana@example.test", true)
	check("the email matches in any case", "ANA@example.test", true)
	check("another client", "bo@example.test", false)
	check("no email", "", false)
	if got, _ := hasValidTest("ana@example.test", "other", day, 183); got {
		t.Error("a record of another service counted")
	}
	if got, _ := hasValidTest("ana@example.test", "patch", day, 100); got {
		t.Error("a shorter validity still counted a record 182 days old")
	}
	if got, _ := hasValidTest("ana@example.test", "patch", day.AddDate(0, 0, -400), 183); got {
		t.Error("a record after the treatment's day counted")
	}
	rec(3, 1, "pass")
	check("an empty email never matches", "", false)
}

func TestPGTestTimes(t *testing.T) {
	e := prereqSalon(t)
	set := defaultSettings()
	n := &testNeed{ServiceID: "patch", BStart: time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC),
		Deadline: time.Date(2027, 1, 13, 10, 0, 0, 0, time.UTC)}
	got, err := testTimes(*n, set)
	if err != nil || len(got) != maxTestTimes {
		t.Fatalf("%d times, %v", len(got), err)
	}
	// now is 2027-01-01 12:00 UTC and the notice is two hours.
	if first := got[0].Start; !first.Equal(time.Date(2027, 1, 1, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("first test time = %s", first)
	}
	perDay := map[string]int{}
	for _, s := range got {
		perDay[s.Start.Format("2006-01-02")]++
	}
	if len(perDay) != testDays {
		t.Errorf("test times on %d days, want %d: %v", len(perDay), testDays, perDay)
	}
	for day, c := range perDay {
		if c != testPerDay {
			t.Errorf("%d test times on %s, want %d", c, day, testPerDay)
		}
	}
	for i := 1; i < len(got); i++ {
		if !got[i].Start.After(got[i-1].Start) {
			t.Error("test times are not earliest first")
		}
	}
	if got[0].StaffID != 2 {
		t.Errorf("the test went to %d, want the first of the team (2)", got[0].StaffID)
	}
	// Everyone busy until the deadline day leaves the time just before it.
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, block_id)
      SELECT 'staff', s, g, 1 FROM generate_series(1, 2) s, generate_series('2027-01-01T00:00:00Z'::timestamptz, '2027-01-13T09:00:00Z'::timestamptz, interval '5 minutes') g`)
	got, err = testTimes(*n, set)
	if err != nil || len(got) == 0 || len(got) > 2 {
		t.Fatalf("%d times with all busy, %v", len(got), err)
	}
	for _, s := range got {
		if s.Items[0].End.After(n.Deadline) || s.Start.Before(time.Date(2027, 1, 13, 9, 0, 0, 0, time.UTC)) {
			t.Errorf("test time %s is outside the open window", s.Start)
		}
	}
	// A deadline already past offers nothing.
	n.Deadline = time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC)
	if got, err = testTimes(*n, set); err != nil || len(got) != 0 {
		t.Errorf("%d times before the notice, %v", len(got), err)
	}
}

func TestPGTestSlotAt(t *testing.T) {
	prereqSalon(t)
	set := defaultSettings()
	n := testNeed{ServiceID: "patch", Deadline: time.Date(2027, 1, 13, 10, 0, 0, 0, time.UTC)}
	if s, ok, err := testSlotAt(n, set, time.Date(2027, 1, 13, 9, 30, 0, 0, time.UTC)); err != nil || !ok || s.StaffID != 2 {
		t.Errorf("09:30 = %+v, %v, %v", s, ok, err)
	}
	if _, ok, err := testSlotAt(n, set, time.Date(2027, 1, 13, 9, 45, 0, 0, time.UTC)); err != nil || ok {
		t.Errorf("a test ending after the deadline was accepted (%v, %v)", ok, err)
	}
	if _, ok, _ := testSlotAt(n, set, time.Date(2027, 1, 13, 9, 7, 0, 0, time.UTC)); ok {
		t.Error("an off-grid start was accepted")
	}
	if _, ok, _ := testSlotAt(n, set, time.Date(2027, 1, 13, 20, 0, 0, 0, time.UTC)); ok {
		t.Error("a start outside the hours was accepted")
	}
}

// holdFor makes a live hold for a colour visit and returns its id.
func holdFor(t *testing.T, e *pgEnvT, start string) int64 {
	t.Helper()
	u := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", start, raceFormToken(t)))
	if u.Path != pathDetails {
		t.Fatalf("hold = %s", u)
	}
	return count(t, e, `SELECT max(id) FROM sbk_holds`)
}

func testSlot(t *testing.T, staff int64, start time.Time) slots.Slot {
	t.Helper()
	n := testNeed{ServiceID: "patch", Deadline: time.Date(2027, 1, 13, 10, 0, 0, 0, time.UTC)}
	set := defaultSettings()
	a, err := readAvailability([]string{n.ServiceID}, staff, start.Add(-time.Hour), start.Add(24*time.Hour), 0)
	if err != nil {
		t.Fatal(err)
	}
	s := slots.At(a.input(set, staff, modeInPerson), start)
	if len(s) == 0 {
		t.Fatalf("no test slot at %s", start)
	}
	return s[0]
}

func TestPGAddTestToHold(t *testing.T) {
	e := prereqSalon(t)
	h := holdFor(t, e, holdSlot)
	before := count(t, e, `SELECT count(*) FROM sbk_cells`)
	s := testSlot(t, 0, time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC))
	added, err := addTestToHold(h, s)
	if err != nil || !added {
		t.Fatalf("add = %v, %v", added, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != before+6 {
		t.Errorf("%d cells, want %d", n, before+6)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE id = $1 AND cells_wanted = cells_taken AND jsonb_array_length(items) = 2
      AND items -> 1 ->> 'kind' = 'test' AND items -> 1 ->> 'service_id' = 'patch'`, h); n != 1 {
		t.Error("the hold's items or counts are not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells c JOIN sbk_holds x ON x.id = c.hold_id WHERE c.expires_at = x.expires_at`); n != before+6 {
		t.Error("a cell's expiry differs from the hold's")
	}
	// A second test is refused quietly; the cells stay as they are.
	if added, err = addTestToHold(h, testSlot(t, 0, time.Date(2027, 1, 12, 11, 0, 0, 0, time.UTC))); err != nil || added {
		t.Errorf("second add = %v, %v", added, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != before+6 {
		t.Errorf("%d cells after the refused add", n)
	}
	// A lapsed hold takes nothing.
	seed(t, e, `UPDATE sbk_holds SET expires_at = now() - interval '1 minute', items = items - 1`)
	if added, err = addTestToHold(h, testSlot(t, 0, time.Date(2027, 1, 12, 13, 0, 0, 0, time.UTC))); err != nil || added {
		t.Errorf("add to a lapsed hold = %v, %v", added, err)
	}
}

func TestPGAddTestRace(t *testing.T) {
	e := prereqSalon(t)
	const holds = 2
	ids := make([]int64, holds)
	ids[0] = holdFor(t, e, holdSlot)
	ids[1] = holdFor(t, e, "2027-01-15T14:00:00Z")
	s := testSlot(t, 2, time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC))
	results := make([]error, holds)
	added := make([]bool, holds)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			added[i], results[i] = addTestToHold(ids[i], s)
		}()
	}
	close(start)
	wg.Wait()
	wins, lost := 0, 0
	for i := range ids {
		switch {
		case results[i] == nil && added[i]:
			wins++
		case isLostRace(results[i]):
			lost++
		default:
			t.Errorf("hold %d: added=%v err=%v", i, added[i], results[i])
		}
	}
	if wins != 1 || lost != 1 {
		t.Fatalf("%d winners and %d lost races, want 1 and 1", wins, lost)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'staff' AND owner_id = 2 AND cell_start = '2027-01-12T09:00:00Z'`); n != 1 {
		t.Error("the test cell is not taken once")
	}
	// Colour takes 21 cells of the person; the winner's hold also has the 6 of the test.
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE cells_wanted = cells_taken AND
      ((jsonb_array_length(items) = 2 AND cells_wanted = 27) OR (jsonb_array_length(items) = 1 AND cells_wanted = 21))`); n != 2 {
		t.Error("the loser's hold changed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE jsonb_array_length(items) = 2`); n != 1 {
		t.Error("the test is not on exactly one hold")
	}
}

// followUpSalon is prereqSalon with colour as a follow-up of the patch
// service under the given rule (offer or only_after).
func followUpSalon(t *testing.T, rule string) *pgEnvT {
	t.Helper()
	e := prereqSalon(t)
	seed(t, e, `UPDATE sbk_services SET requires_mode = $1 WHERE service_id = 'colour'`, rule)
	return e
}

// attended seeds an attended booking of the patch service for Ana, days before
// the follow-up day (2027-01-15).
func attended(t *testing.T, e *pgEnvT, status string, daysBefore int) {
	t.Helper()
	seed(t, e, `INSERT INTO sbk_clients (name, email) VALUES ('Ana', 'ana@example.test')`)
	seed(t, e, `INSERT INTO sbk_bookings (id, ref, client_id, staff_id, status, starts_at, ends_at, source)
  VALUES (900, 'SB-ATTEND1', (SELECT max(id) FROM sbk_clients), 1, $1,
    '2027-01-15T10:00:00Z'::timestamptz - make_interval(days => $2::int), '2027-01-15T10:30:00Z'::timestamptz - make_interval(days => $2::int), 'desk')`, status, daysBefore)
	seed(t, e, `INSERT INTO sbk_booking_items (booking_id, position, kind, service_id, staff_id, starts_at, ends_at, duration_minutes)
  SELECT id, 1, 'service', 'patch', 1, starts_at, ends_at, 30 FROM sbk_bookings WHERE id = 900`)
}

func TestPGOnlyAfterNeedsRecord(t *testing.T) {
	e := followUpSalon(t, requiresOnlyAfter)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	u := postDetails(t, detailsForm(tok, nil))
	if u.Path != pathSlots || u.Query().Get("step") != stepFirst || u.Query().Get("service") != "patch" {
		t.Fatalf("no record = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 0 {
		t.Error("a refused follow-up wrote a booking")
	}
	attended(t, e, "arrived", 30)
	if u = postDetails(t, detailsForm(tok, nil)); u.Path != pathConfirmed {
		t.Fatalf("with an arrived booking 30 days before = %s", u)
	}
}

func TestPGOnlyAfterRecordAge(t *testing.T) {
	e := followUpSalon(t, requiresOnlyAfter)
	attended(t, e, "done", 400)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	if u := postDetails(t, detailsForm(tok, nil)); u.Query().Get("step") != stepFirst {
		t.Fatalf("a 400 day old record (valid 183) = %s", u)
	}
	seed(t, e, `UPDATE sbk_services SET requires_valid_days = 500 WHERE service_id = 'colour'`)
	if u := postDetails(t, detailsForm(tok, nil)); u.Path != pathConfirmed {
		t.Fatalf("valid 500 days = %s", u)
	}
}

func TestPGOfferIgnoresAttendedBookings(t *testing.T) {
	e := followUpSalon(t, requiresOffer)
	attended(t, e, "arrived", 30)
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	if u := postDetails(t, detailsForm(tok, nil)); u.Path != pathDetails || u.Query().Get("step") != stepTest {
		t.Fatalf("an offer service counted an attended booking: %s", u)
	}
}
