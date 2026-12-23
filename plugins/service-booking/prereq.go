package main

import (
	"encoding/json"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

const (
	testDays     = 3 // days with test times offered on the details step
	testPerDay   = 4 // test times offered per day
	maxTestTimes = testDays * testPerDay
	testReadDays = 14 // days of availability read per round
	itemKindTest = "test"
)

// testNeed is a test visit a treatment asks for (contract section 10): service
// A must be booked to end at or before Deadline, which is the treatment's
// start less the lead time.
type testNeed struct {
	ServiceID string
	LeadHours int64
	ValidDays int64
	// OnlyAfter is set for a follow-up that only books for a client with a
	// record of the prerequisite service: no test time is offered.
	OnlyAfter bool
	BStart    time.Time // the start of the treatment that asks for the test
	Deadline  time.Time
}

// Day is the local day of the treatment.
func (n testNeed) Day(loc *time.Location) time.Time {
	l := n.BStart.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

// needsTest reads the rule off the hold's service lines: the first line whose
// service has requires_service_id. The lead time and the validity are the
// service's own, else the settings'. It is nil when no line asks for a test.
func needsTest(items []holdItem, svc map[string]availService, set settings) *testNeed {
	for _, it := range items {
		s, ok := svc[it.ServiceID]
		if !ok || it.Kind == itemKindTest || s.RequiresServiceID == "" {
			continue
		}
		start, err := time.Parse(time.RFC3339, it.StartsAt)
		if err != nil {
			continue
		}
		n := &testNeed{ServiceID: s.RequiresServiceID, OnlyAfter: s.RequiresMode == requiresOnlyAfter, LeadHours: set.TestLeadHours, ValidDays: set.TestValidDays, BStart: start}
		if s.RequiresLeadHours != nil {
			n.LeadHours = *s.RequiresLeadHours
		}
		if s.RequiresValidDays != nil {
			n.ValidDays = *s.RequiresValidDays
		}
		n.Deadline = start.Add(-time.Duration(n.LeadHours) * time.Hour)
		return n
	}
	return nil
}

// hasValidTestSQL: $1 the email, $2 the test service, $3 the day of the
// treatment (local date), $4 the validity in days. A pass record counts when
// it is dated within validity days before that day.
const hasValidTestSQL = `SELECT jsonb_build_object('ok', $1::text <> '' AND EXISTS (
  SELECT 1 FROM sbk_test_records r JOIN sbk_clients c ON c.id = r.client_id
  WHERE lower(c.email) = lower($1::text) AND r.service_id = $2::text AND r.result = 'pass'
    AND r.tested_on <= $3::date AND r.tested_on >= ($3::date - $4::int)))`

// hasValidTest reports whether the client with this email has a pass record
// for the test service that is still valid on the treatment's day. The notes
// of a record are never read here.
func hasValidTest(email, serviceID string, bDay time.Time, validDays int64) (bool, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	err := dbJSON(hasValidTestSQL, &out, email, serviceID, bDay.Format(dateLayout), validDays)
	return out.OK, err
}

// hasRecordSQL is hasValidTestSQL plus the attended bookings: $1 the email,
// $2 the prerequisite service, $3 the day of the follow-up (local date), $4
// the validity in days. A pass record, or an arrived or done booking of the
// service, counts when it is dated within validity days before that day.
const hasRecordSQL = `SELECT jsonb_build_object('ok', $1::text <> '' AND (EXISTS (
  SELECT 1 FROM sbk_test_records r JOIN sbk_clients c ON c.id = r.client_id
  WHERE lower(c.email) = lower($1::text) AND r.service_id = $2::text AND r.result = 'pass'
    AND r.tested_on <= $3::date AND r.tested_on >= ($3::date - $4::int))
  OR EXISTS (
  SELECT 1 FROM sbk_bookings b JOIN sbk_clients c ON c.id = b.client_id
  JOIN sbk_booking_items i ON i.booking_id = b.id AND i.kind = 'service' AND i.service_id = $2::text
  WHERE lower(c.email) = lower($1::text) AND b.status IN ('arrived', 'done')
    AND b.starts_at::date <= $3::date AND b.starts_at::date >= ($3::date - $4::int))))`

// hasRecord reports whether the client with this email has a record of the
// prerequisite service that is still valid on the follow-up's day: a pass
// record or an attended booking. Only a follow-up that is only_after asks it.
func hasRecord(email, serviceID string, day time.Time, validDays int64) (bool, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	err := dbJSON(hasRecordSQL, &out, email, serviceID, day.Format(dateLayout), validDays)
	return out.OK, err
}

// bookingEmailSQL: $1 the booking id; the email of its client, "" when none.
const bookingEmailSQL = `SELECT jsonb_build_object('email', COALESCE((SELECT c.email FROM sbk_bookings b
  JOIN sbk_clients c ON c.id = b.client_id WHERE b.id = $1::bigint), ''))`

// recordLapsed reports whether moving the booking to start would leave one of
// its only_after services without a valid record of the prerequisite on that
// day. The email is read for the check only and never leaves this function.
func recordLapsed(bookingID int64, services []availService, set settings, start time.Time) (bool, error) {
	var email string
	for _, s := range services {
		if s.RequiresMode != requiresOnlyAfter || s.RequiresServiceID == "" {
			continue
		}
		if email == "" {
			var out struct {
				Email string `json:"email"`
			}
			if err := dbJSON(bookingEmailSQL, &out, bookingID); err != nil {
				return false, err
			}
			email = out.Email
		}
		valid := set.TestValidDays
		if s.RequiresValidDays != nil {
			valid = *s.RequiresValidDays
		}
		l := start.In(set.Loc)
		day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
		ok, err := hasRecord(email, s.RequiresServiceID, day, valid)
		if err != nil || !ok {
			return err == nil, err
		}
	}
	return false, nil
}

// testTimes lists the starts of the test service, earliest first, each taken
// by the first free person in team order (Anyone), that end by the deadline:
// up to testPerDay on each of the first testDays days that have any.
func testTimes(n testNeed, set settings) ([]slots.Slot, error) {
	today := time.Date(now().In(set.Loc).Year(), now().In(set.Loc).Month(), now().In(set.Loc).Day(), 0, 0, 0, 0, set.Loc)
	last := n.Deadline.In(set.Loc)
	var out []slots.Slot
	days := 0
	for from := today; days < testDays && !from.After(last); from = from.AddDate(0, 0, testReadDays) {
		a, err := readAvailability([]string{n.ServiceID}, 0, from, from.AddDate(0, 0, testReadDays+1), 0)
		if err != nil {
			return nil, err
		}
		if !a.complete(1) || !a.Services[0].Active {
			return nil, nil
		}
		in := a.input(set, 0, modeInPerson)
		if len(in.People) == 0 {
			return nil, nil
		}
		day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
		for _, d := range slots.Days(in, day, testReadDays) {
			if days == testDays {
				break
			}
			taken := 0
			for _, s := range d {
				if taken < testPerDay && !s.Items[len(s.Items)-1].End.After(n.Deadline) {
					out = append(out, s)
					taken++
				}
			}
			if taken > 0 {
				days++
			}
		}
	}
	return out, nil
}

// testSlotAt re-checks a test start server side: the first person in team
// order who can take exactly this start, with the test ending by the
// deadline. ok is false when there is none.
func testSlotAt(n testNeed, set settings, start time.Time) (slots.Slot, bool, error) {
	l := start.In(set.Loc)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, set.Loc)
	a, err := readAvailability([]string{n.ServiceID}, 0, day, day.AddDate(0, 0, 2), 0)
	if err != nil || !a.complete(1) || !a.Services[0].Active {
		return slots.Slot{}, false, err
	}
	for _, s := range slots.At(a.input(set, 0, modeInPerson), start) {
		if !s.Items[len(s.Items)-1].End.After(n.Deadline) {
			return s, true, nil
		}
	}
	return slots.Slot{}, false, nil
}

// testItemOf is the hold line of a test slot.
func testItemOf(s slots.Slot) holdItem {
	it := itemsOf(s)[0]
	it.Kind = itemKindTest
	return it
}

// holdAddTestSQL adds the test's cells to a live hold in ONE statement, or
// changes nothing: it appends the test line to the hold's items and adds the
// cells to both counts, and a cell another statement holds leaves the counts
// apart, which sbk_holds_all_cells refuses. $1 the hold id, $2 the ranges
// [{k,id,s,e}] of the test, $3 the test line as a one-element array. A hold
// that has lapsed or already holds a test is left alone (id is null).
const holdAddTestSQL = `WITH h AS (SELECT id, expires_at FROM sbk_holds
   WHERE id = $1::bigint AND expires_at > now() AND NOT items @> '[{"kind":"test"}]'::jsonb FOR UPDATE),
 r AS (SELECT * FROM jsonb_to_recordset($2::jsonb) AS x(k text, id bigint, s timestamptz, e timestamptz)),
 want AS (SELECT DISTINCT r.k, r.id, g AS c FROM r, h, generate_series(r.s, r.e - interval '5 minutes', interval '5 minutes') g),
 c AS (INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, hold_id, expires_at)
   SELECT want.k, want.id, want.c, h.id, h.expires_at FROM want, h ORDER BY want.k, want.id, want.c
   ON CONFLICT ON CONSTRAINT sbk_cells_owner_cell DO UPDATE SET hold_id = EXCLUDED.hold_id,
     expires_at = EXCLUDED.expires_at, booking_id = NULL, block_id = NULL, time_off_id = NULL
     WHERE ` + freeCellCond + ` RETURNING 1),
 u AS (UPDATE sbk_holds SET items = sbk_holds.items || $3::jsonb, cells_wanted = sbk_holds.cells_wanted + (SELECT count(*) FROM want),
   cells_taken = sbk_holds.cells_taken + (SELECT count(*) FROM c) FROM h WHERE sbk_holds.id = h.id RETURNING sbk_holds.id)
SELECT jsonb_build_object('id', (SELECT id FROM u))`

// addTestToHold books the test slot into the hold. added is false when the
// hold has lapsed or already has a test; a lost race is the error for which
// isLostRace is true.
func addTestToHold(holdID int64, s slots.Slot) (added bool, err error) {
	ranges, _ := json.Marshal(rangesOf(s))
	item, _ := json.Marshal([]holdItem{testItemOf(s)})
	var out struct {
		ID *int64 `json:"id"`
	}
	err = dbJSON(holdAddTestSQL, &out, holdID, string(ranges), string(item))
	return out.ID != nil, err
}
