package main

import "testing"

// checkinStepHTML renders every check-in section with the contents the page
// tests use, for the guards that scan every section (guard_test.go).
func checkinStepHTML(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	add := func(name, section string, content map[string]any) {
		out["checkin "+name+" ("+section+")"] = renderSection(t, section, content)
	}
	v := &checkinView{Token: "tok", Code: "CA-4K7Q", GuestName: "Marta Lindqvist", CheckIn: "2027-06-12", CheckOut: "2027-06-15", Adults: 2}
	on := checkinSettings{Preset: "es"}
	off := checkinSettings{Preset: "off"}
	add("arrival", "stay_checkin_arrival", arrivalContent(v, on, ""))
	add("arrival review", "stay_checkin_arrival", arrivalContent(v, off, ""))
	add("arrival bad", "stay_checkin_arrival", arrivalContent(v, on, "arrival_bad"))
	return out
}
