package main

import (
	"fmt"
	"testing"
)

// homeFixture is a one-unit room type of kind entire_place with the given
// turnover nights.
func homeFixture(t *testing.T, e *pgEnvT, turnover int) (roomType string, planID int64) {
	t.Helper()
	roomType, planID = pgFixture(t, e, 1)
	seed(t, e, `UPDATE stay_room_types SET stay_kind = 'entire_place', turnover_nights = $2 WHERE id = $1`, roomType, turnover)
	return roomType, planID
}

func noRowsWritten(t *testing.T, e *pgEnvT) {
	t.Helper()
	if n := count(t, e, `SELECT count(*) FROM stay_nights`); n != 0 {
		t.Errorf("%d stay_nights rows written by a refused hold", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_holds`); n != 0 {
		t.Errorf("%d stay_holds rows written by a refused hold", n)
	}
}

func TestHomeRaceOneUnit(t *testing.T) {
	e := openPG(t)
	rt, plan := homeFixture(t, e, 0)
	res := raceHolds(t, repeat(stayReq(rt, plan, "2027-03-10", "2027-03-17"), 20))
	if held, _ := tally(res); held != 1 {
		t.Errorf("held %d of 20, want exactly 1", held)
	}
	noPartialNights(t, e)
}

func TestHomeRaceTurnover(t *testing.T) {
	e := openPG(t)
	rt, plan := homeFixture(t, e, 1)
	// Two back-to-back stays leave no free night between them.
	reqs := make([]holdRequest, 20)
	for i := range reqs {
		if i%2 == 0 {
			reqs[i] = stayReq(rt, plan, "2027-03-10", "2027-03-13")
		} else {
			reqs[i] = stayReq(rt, plan, "2027-03-13", "2027-03-16")
		}
	}
	res := raceHolds(t, reqs)
	if held, _ := tally(res); held != 1 {
		t.Errorf("held %d of 20, want exactly 1", held)
	}
	noPartialNights(t, e)
}

func TestHomeHoldRules(t *testing.T) {
	// 2027-03-10 is a Wednesday.
	t.Run("arrival_day", func(t *testing.T) {
		e := openPG(t)
		rt, plan := homeFixture(t, e, 0)
		seed(t, e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days) VALUES ('2027-03-01', '2027-03-31', 17)`) // Mon|Fri
		res, err := hold(stayReq(rt, plan, "2027-03-10", "2027-03-17"))
		if err != nil || res.Status != "unavailable" || res.Reason != "arrival_day" {
			t.Fatalf("%+v %v", res, err)
		}
		noRowsWritten(t, e)
		res, err = hold(stayReq(rt, plan, "2027-03-12", "2027-03-19")) // Friday in, Friday out
		if err != nil || res.Status != "held" {
			t.Fatalf("a Friday arrival: %+v %v", res, err)
		}
	})
	t.Run("departure_day", func(t *testing.T) {
		e := openPG(t)
		rt, plan := homeFixture(t, e, 0)
		seed(t, e, `INSERT INTO stay_restrictions (first_night, last_night, departure_days) VALUES ('2027-03-01', '2027-03-31', 17)`)
		res, err := hold(stayReq(rt, plan, "2027-03-12", "2027-03-18")) // out on a Thursday
		if err != nil || res.Status != "unavailable" || res.Reason != "departure_day" {
			t.Fatalf("%+v %v", res, err)
		}
		noRowsWritten(t, e)
	})
	t.Run("gap", func(t *testing.T) {
		e := openPG(t)
		rt, plan := homeFixture(t, e, 2)
		seedBookingNights(t, e, "BEFORE01", "confirmed", "101", "Ito", "2027-03-05", "2027-03-09")
		before := count(t, e, `SELECT count(*) FROM stay_nights`)
		res, err := hold(stayReq(rt, plan, "2027-03-10", "2027-03-14")) // one free night before
		if err != nil || res.Status != "unavailable" || res.Reason != "gap" {
			t.Fatalf("after a booking: %+v %v", res, err)
		}
		// An iCal night right after the stay counts like any other.
		seed(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES ($1, 'booking', 'https://admin.booking.com/x.ics', 'admin.booking.com', '.ics')`, rt)
		seed(t, e, `INSERT INTO stay_ical_events (feed_id, uid, check_in, check_out) SELECT id, 'u1', '2027-03-26', '2027-03-28' FROM stay_ical_feeds`)
		seed(t, e, `INSERT INTO stay_nights (unit_id, night, source, ical_event_id, expires_at)
			SELECT su.id, d::date, 'ical', ev.id, 'infinity' FROM stay_units su, stay_ical_events ev, generate_series('2027-03-26'::date, '2027-03-27', interval '1 day') d WHERE su.label = '101'`)
		before = count(t, e, `SELECT count(*) FROM stay_nights`)
		res, err = hold(stayReq(rt, plan, "2027-03-20", "2027-03-25")) // one free night after
		if err != nil || res.Status != "unavailable" || res.Reason != "gap" {
			t.Fatalf("before an iCal stay: %+v %v", res, err)
		}
		if after := count(t, e, `SELECT count(*) FROM stay_nights`); after != before {
			t.Errorf("nights %d -> %d: a refused hold wrote rows", before, after)
		}
		if n := count(t, e, `SELECT count(*) FROM stay_holds`); n != 0 {
			t.Errorf("%d holds written", n)
		}
		// Two free nights each side is enough.
		res, err = hold(stayReq(rt, plan, "2027-03-11", "2027-03-24"))
		if err != nil || res.Status != "held" {
			t.Fatalf("with the full turnover: %+v %v", res, err)
		}
	})
	t.Run("override", func(t *testing.T) {
		e := openPG(t)
		rt, plan := homeFixture(t, e, 2)
		seed(t, e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days) VALUES ('2027-03-01', '2027-03-31', 17)`)
		seedBookingNights(t, e, "BEFORE01", "confirmed", "101", "Ito", "2027-03-01", "2027-03-11")
		r := stayReq(rt, plan, "2027-03-11", "2027-03-14") // Thursday, right after a booking
		if res, err := hold(r); err != nil || res.Status != "unavailable" {
			t.Fatalf("without override: %+v %v", res, err)
		}
		r.Override = true
		if res, err := hold(r); err != nil || res.Status != "held" {
			t.Fatalf("with override: %+v %v", res, err)
		}
	})
	t.Run("long stay", func(t *testing.T) {
		e := openPG(t)
		rt, plan := homeFixture(t, e, 0)
		res, err := hold(stayReq(rt, plan, "2027-03-10", "2027-05-09")) // 60 nights
		if err != nil || res.Status != "held" {
			t.Fatalf("%+v %v", res, err)
		}
	})
}

func TestHoldSQLGuardWords(t *testing.T) {
	assertGuardWords(t, holdUnitSQL)
}

// The read-only copies of the predicate agree with the hold statement.
func TestHomeOfferAgreesWithHold(t *testing.T) {
	e := openPG(t)
	rt, plan := homeFixture(t, e, 2)
	seedBookingNights(t, e, "BEFORE01", "confirmed", "101", "Ito", "2027-03-05", "2027-03-09")
	seed(t, e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days) VALUES ('2027-03-01', '2027-03-31', 127)`)

	q := availQuery{CheckIn: "2027-03-10", CheckOut: "2027-03-14", Adults: 2, RoomTypeID: rt, RatePlanID: plan}
	offers, err := availability(q)
	if err != nil || len(offers) != 1 || offers[0].Reason != "gap" || offers[0].Rule == nil || offers[0].Rule.GapBefore != "2027-03-08" || offers[0].Rule.GapAfter != "" {
		t.Fatalf("offer: %+v %v", offers, err)
	}
	if units, err := freeUnits(rt, q.CheckIn, q.CheckOut, false); err != nil || len(units) != 0 {
		t.Errorf("phone list: %v %v", units, err)
	}
	if res, err := hold(stayReq(rt, plan, q.CheckIn, q.CheckOut)); err != nil || res.Reason != "gap" {
		t.Errorf("hold: %+v %v", res, err)
	}
	q.IgnoreChangeover = true
	offers, err = availability(q)
	if err != nil || !offers[0].Available {
		t.Errorf("override offer: %+v %v", offers, err)
	}
	var ignoring []meUnit
	if err := dbJSON(freeUnitsSQL, &ignoring, rt, q.CheckIn, q.CheckOut, true); err != nil || len(ignoring) != 1 {
		t.Errorf("override phone list: %v %v", ignoring, err)
	}

	// Far enough away: offer, list and hold all say free.
	q = availQuery{CheckIn: "2027-03-12", CheckOut: "2027-03-14", Adults: 2, RoomTypeID: rt, RatePlanID: plan}
	offers, err = availability(q)
	if err != nil || !offers[0].Available {
		t.Fatalf("free offer: %+v %v", offers, err)
	}
	if units, err := freeUnits(rt, q.CheckIn, q.CheckOut, false); err != nil || len(units) != 1 {
		t.Errorf("free phone list: %v %v", units, err)
	}
}

// A whole home is one unit of capacity: a second active unit must not sell the
// same nights again, in the hold, the offer or the phone list, and the Rooms
// admin refuses to add or reactivate one.
func TestPGHomeSecondUnitIsNotSecondCapacity(t *testing.T) {
	e := openPG(t)
	rt, plan := homeFixture(t, e, 0)
	seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ($1, '102')`, rt)
	reqs := repeat(stayReq(rt, plan, "2027-03-10", "2027-03-17"), 10)
	if held, _ := tally(raceHolds(t, reqs)); held != 1 {
		t.Errorf("held %d of 10 on a home with two active units, want 1", held)
	}
	if res, err := hold(stayReq(rt, plan, "2027-03-12", "2027-03-14")); err != nil || res.Status == "held" {
		t.Errorf("overlapping hold: %+v %v", res, err)
	}
	q := availQuery{CheckIn: "2027-03-12", CheckOut: "2027-03-14", Adults: 2, RoomTypeID: rt, RatePlanID: plan}
	if offers, err := availability(q); err != nil || len(offers) != 1 || offers[0].Available {
		t.Errorf("offer: %+v %v", offers, err)
	}
	if units, err := freeUnits(rt, q.CheckIn, q.CheckOut, false); err != nil || len(units) != 0 {
		t.Errorf("phone list: %v %v", units, err)
	}
	// Free dates are still sold, once.
	if res, err := hold(stayReq(rt, plan, "2027-04-10", "2027-04-12")); err != nil || res.Status != "held" {
		t.Errorf("free dates: %+v %v", res, err)
	}
}

func TestPGHomeAdminRefusesSecondUnit(t *testing.T) {
	e := openPG(t)
	rt, _ := homeFixture(t, e, 0)
	run := func(s saveSQL) (id string, refused bool) {
		t.Helper()
		var out struct {
			ID      any  `json:"id"`
			Refused bool `json:"refused"`
		}
		if err := dbJSON(s.sql, &out, s.args...); err != nil {
			t.Fatal(err)
		}
		if out.ID != nil {
			id = "set"
		}
		return id, out.Refused
	}
	row := func(js string) saveSQL { return unitSave([]byte(js)) }
	if id, refused := run(row(`{"room_type_id":"` + rt + `","label":"102","active":true}`)); id != "" || !refused {
		t.Errorf("active insert: id %q refused %v", id, refused)
	}
	if id, refused := run(row(`{"room_type_id":"` + rt + `","label":"102","active":false}`)); id == "" || refused {
		t.Errorf("inactive insert: id %q refused %v", id, refused)
	}
	u2 := count(t, e, `SELECT id FROM stay_units WHERE label = '102'`)
	reactivate := `{"id":` + fmt.Sprint(u2) + `,"room_type_id":"` + rt + `","label":"102","active":true}`
	if id, refused := run(row(reactivate)); id != "" || !refused {
		t.Errorf("reactivation: id %q refused %v", id, refused)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE active`); n != 1 {
		t.Errorf("%d active units, want 1", n)
	}
	// A hotel type is not limited.
	seed(t, e, `UPDATE stay_room_types SET stay_kind = 'room'`)
	if id, refused := run(row(reactivate)); id == "" || refused {
		t.Errorf("hotel reactivation: id %q refused %v", id, refused)
	}
}

// A hotel type takes no unit lock: holds for disjoint dates on its one unit
// all succeed, as they did before turnover existed.
func TestPGHotelDisjointHoldsAllSucceed(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	var reqs []holdRequest
	for i := range 12 {
		in := fmt.Sprintf("2027-05-%02d", 1+i*2)
		out := fmt.Sprintf("2027-05-%02d", 2+i*2)
		reqs = append(reqs, stayReq(rt, plan, in, out))
	}
	if held, _ := tally(raceHolds(t, reqs)); held != len(reqs) {
		t.Errorf("held %d of %d disjoint holds", held, len(reqs))
	}
	if n := count(t, e, `SELECT hold_seq FROM stay_units`); n != 0 {
		t.Errorf("hold_seq %d: a hotel hold took the unit lock", n)
	}
}
