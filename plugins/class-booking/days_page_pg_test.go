package main

import (
	"testing"
	"time"
)

// TestDayPickerContentReadsStrip reads the strip from the database: seeded
// days are free, the one the visitor holds is Booked, a day with no session is
// Shut, and the section carries no arrival text.
func TestDayPickerContentReadsStrip(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 3, 2)
	seed(t, e, `UPDATE cb_rooms SET arrival_text = 'Door code 1234' WHERE id = $1`, d.room)
	c := addCustomer(t, e, true)
	if res := mustHold(t, c, d.dates[:1]); res.Reason != "ok" {
		t.Fatalf("%+v", res)
	}
	s := pgSettings()
	s.DayStripDays = 5
	c0, err := dayPickerContent(map[string]string{"dates": d.dates[1]}, &customerSession{CustomerID: c, CSRF: "c5"}, s, []byte("k"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	out := renderSection(t, "day_picker", c0)
	has(t, "strip", out, []string{"Booked", "2 left", "Shut", `value="` + d.dates[1] + `" checked`, "EUR 25 a day", "1 day, EUR 25"}, "Door code")
	empty, err := dayPickerContent(nil, nil, s, []byte("k"), time.Now())
	if err != nil || empty["days"] == nil {
		t.Fatalf("%v %v", empty, err)
	}
	seed(t, e, `UPDATE cb_rules SET active = false`)
	empty, err = dayPickerContent(nil, nil, s, []byte("k"), time.Now())
	if err != nil || empty["empty"] != "No desk days are open yet." {
		t.Fatalf("%v %v", empty, err)
	}
}
