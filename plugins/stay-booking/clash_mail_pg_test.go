package main

import "testing"

// TestClashMailSQLNamesUnpaidAndConfirmedPG: the codes of the clash email come
// from an unpaid booking through its live hold and from a confirmed one by its
// nights.
func TestClashMailSQLNamesUnpaidAndConfirmedPG(t *testing.T) {
	p := newICalPG(t, 2)
	unpaid, _, _ := pgBooking(t, p.e, p.rt, p.plan, "2027-03-15", "2027-03-16", nil)
	confirmed, _, _ := pgBooking(t, p.e, p.rt, p.plan, "2027-03-16", "2027-03-17", nil)
	seed(t, p.e, `UPDATE stay_nights SET booking_id = $1, hold_id = NULL WHERE hold_id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, confirmed)
	p.body = calendar("a 20270314 20270318")
	seed(t, p.e, `UPDATE stay_units SET active = false WHERE label = '102'`)
	p.sync(t)
	var info *clashMailInfo
	if err := dbJSON(clashMailSQL, &info, count(t, p.e, `SELECT id FROM stay_ical_events`)); err != nil {
		t.Fatal(err)
	}
	if info == nil || len(info.Codes) != 2 || info.First != "2027-03-15" || info.End != "2027-03-17" {
		t.Fatalf("info = %+v for bookings %d and %d", info, unpaid, confirmed)
	}
}
