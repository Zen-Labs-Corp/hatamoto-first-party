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

	es := checkinSettings{Preset: "es", RetentionDays: 30, DEForeignOnly: true}
	v.Guests = []guestRow{{No: 1, FirstName: "Marta", Surname: "Lindqvist", Nationality: "Sweden", BirthDate: "1988-03-04",
		Masked: map[string]string{"document_no": "•••••4821"}, HasSealed: true, Complete: true}}
	for _, step := range []string{"guest", "guest_missing", "guest_retype", "guest_later"} {
		add("guest es "+step, "stay_checkin_guest", guestContent(v, es, 1, step))
	}
	add("guest es 2", "stay_checkin_guest", guestContent(v, es, 2, "guest"))
	add("guest basic", "stay_checkin_guest", guestContent(v, checkinSettings{Preset: "basic", RetentionDays: 7}, 2, "guest"))
	add("guest de", "stay_checkin_guest", guestContent(v, checkinSettings{Preset: "de", RetentionDays: 30, DEForeignOnly: true}, 1, "guest"))

	tax := checkinSettings{Preset: "es", Flow: flowSettings{Base: settings{CityTaxCollect: "hotel"}}}
	v.Balance, v.CityTax, v.Currency, v.Room = 600, 600, "EUR", "Courtyard Double"
	add("card tax", "stay_checkin_card", cardContent(v, tax, "card"))
	add("card missing", "stay_checkin_card", cardContent(v, off, "card_missing"))
	v.Balance, v.CityTax = 0, 0
	add("card plain", "stay_checkin_card", cardContent(v, on, "card"))

	hotel := checkinSettings{Flow: flowSettings{Base: settings{HotelName: "Casa Albero", CheckinFrom: "15:00"}, Address: "Calle Rosario 14, Cadiz", Phone: "+34 956 000 000"},
		ArrivalNotes: "Garage: Calle Sopranis, 3 min\nLate arrival: call us"}
	add("done notes", "stay_checkin_done", doneContent(v, hotel))
	add("done plain", "stay_checkin_done", doneContent(v, checkinSettings{}))
	return out
}
