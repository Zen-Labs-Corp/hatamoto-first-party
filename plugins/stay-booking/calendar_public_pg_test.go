package main

import "testing"

// TestGuestCalendarPG loads two months of a whole home with every kind of gone
// night and compares each day with the expected state and with availability().
func TestGuestCalendarPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `UPDATE stay_room_types SET stay_kind = 'entire_place', turnover_nights = 1 WHERE id = $1`, p.rt)
	night := func(from, to string, hold, booking any, expires string) {
		t.Helper()
		seed(t, p.e, `INSERT INTO stay_nights (unit_id, night, hold_id, booking_id, expires_at)
SELECT (SELECT id FROM stay_units LIMIT 1), d::date, $3::bigint, $4::bigint, `+expires+`
FROM generate_series($1::date, $2::date, '1 day') d`, from, to, hold, booking)
	}
	night("2027-03-05", "2027-03-06", nil, 1, "NULL")                      // confirmed booking
	night("2027-03-12", "2027-03-13", 1, nil, "now() + interval '1 hour'") // hold that has not lapsed
	night("2027-03-17", "2027-03-17", 2, nil, "now() - interval '1 hour'") // hold that lapsed: free
	p.body = calendar("a 20270324 20270326")                               // imported event: nights 24 and 25
	p.sync(t)
	seed(t, p.e, `INSERT INTO stay_closed_dates (room_type_id, first_night, last_night) VALUES ($1, '2027-04-02', '2027-04-04')`, p.rt)
	seed(t, p.e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days) VALUES ('2027-04-12', '2027-04-30', 32)`) // Saturday
	seed(t, p.e, `INSERT INTO stay_restrictions (first_night, last_night, min_stay) VALUES ('2027-03-17', '2027-03-21', 3)`)

	const today, from, to = "2027-03-01", "2027-03-01", "2027-04-30"
	c, ok, err := loadGuestCal(p.rt, from, to)
	if err != nil || !ok {
		t.Fatalf("load: ok=%v %v", ok, err)
	}
	c.MaxNights = 30
	taken := []string{"2027-03-05", "2027-03-06", "2027-03-12", "2027-03-13", "2027-03-24", "2027-03-25", "2027-04-02", "2027-04-03", "2027-04-04"}
	noarrive := []string{"2027-03-04", "2027-03-07", "2027-03-11", "2027-03-14", "2027-03-21", "2027-03-23", "2027-03-26"}
	for d := "2027-04-12"; d <= to; d = addDays(d, 1) {
		if weekdayBit(d) != 32 {
			noarrive = append(noarrive, d)
		}
	}
	want := map[string]string{}
	for _, d := range taken {
		want[d] = dayTaken
	}
	for _, d := range noarrive {
		want[d] = dayNoArrive
	}
	days := guestDays(c, today, from, to)
	if len(days) != 61 {
		t.Fatalf("%d days, want 61", len(days))
	}
	for _, d := range days {
		w := want[d.Date]
		if w == "" {
			w = dayFree
		}
		if d.State != w {
			t.Errorf("%s: %s, want %s", d.Date, d.State, w)
		}
		minStay := 1
		if d.Date >= "2027-03-17" && d.Date <= "2027-03-21" {
			minStay = 3
		}
		co := addDays(d.Date, minStay)
		offers, err := availability(availQuery{CheckIn: d.Date, CheckOut: co, Adults: 1, RoomTypeID: p.rt})
		if err != nil {
			t.Fatal(err)
		}
		avail := false
		for _, o := range offers {
			avail = avail || o.Available
		}
		if avail != (d.State == dayFree) {
			t.Errorf("%s is %s but availability(%s..%s) = %v", d.Date, d.State, d.Date, co, avail)
		}
	}
	// A free arrival offers exactly the check-outs availability() sells.
	got := departures(c, "2027-03-18", today)
	if !got["2027-03-21"] || got["2027-03-20"] || got["2027-03-25"] {
		t.Errorf("departures from 2027-03-18: %v", got)
	}
}

// TestGuestCalendarUnknownTypePG: an unknown room type is not found.
func TestGuestCalendarUnknownTypePG(t *testing.T) {
	p := newICalPG(t, 1)
	if _, ok, err := loadGuestCal("nope", "2027-03-01", "2027-03-31"); ok || err != nil {
		t.Errorf("unknown type: ok=%v err=%v", ok, err)
	}
	seed(t, p.e, `UPDATE stay_room_types SET active = false`)
	if _, ok, err := loadGuestCal(p.rt, "2027-03-01", "2027-03-31"); ok || err != nil {
		t.Errorf("inactive type: ok=%v err=%v", ok, err)
	}
}

// A day whose every legal stay reaches a taken night beyond the shown months is
// not free. The data is loaded as the page loads it.
func TestGuestCalendarWindowEndPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `UPDATE stay_room_types SET stay_kind = 'entire_place' WHERE id = $1`, p.rt)
	seed(t, p.e, `INSERT INTO stay_restrictions (first_night, last_night, min_stay) VALUES ('2027-04-20', '2027-04-30', 7)`)
	seed(t, p.e, `INSERT INTO stay_nights (unit_id, night, booking_id)
SELECT (SELECT id FROM stay_units LIMIT 1), d::date, 1 FROM generate_series('2027-05-04'::date, '2027-05-06'::date, '1 day') d`)

	const today, from, end = "2027-03-01", "2027-03-01", "2027-04-30"
	c, ok, err := loadGuestCal(p.rt, from, calLoadTo(end))
	if err != nil || !ok {
		t.Fatalf("load: ok=%v %v", ok, err)
	}
	c.MaxNights = 30
	state := map[string]string{}
	for _, d := range guestDays(c, today, from, end) {
		state[d.Date] = d.State
	}
	// 28 April: seven nights end on 4 May, a taken night. 20 April: seven nights are all free.
	if state["2027-04-28"] == dayFree || state["2027-04-20"] != dayFree {
		t.Errorf("28 April %q, 20 April %q", state["2027-04-28"], state["2027-04-20"])
	}
}
