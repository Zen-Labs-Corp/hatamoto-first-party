package main

import (
	"reflect"
	"testing"
)

func TestCatalogPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_staff (name, role, sort, entry_id) VALUES ('Priya', 'Stylist', 1, 'e-priya'), ('Mia', 'Senior stylist', 2, 'e-mia')`)
	seed(t, e, `INSERT INTO sbk_staff (name, role, sort, active, entry_id) VALUES ('Ola', 'Barber', 3, false, 'e-ola')`)
	seed(t, e, `INSERT INTO sbk_staff (name, sort, bookable, entry_id) VALUES ('Zed', 4, false, 'e-zed')`)
	seed(t, e, `INSERT INTO sbk_staff (name, sort) VALUES ('Walk-in', 5)`)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes, price_from_cents) VALUES
		('cut', 'Cut', 60, 5200), ('colour', 'Colour', 90, 6800)`)
	seed(t, e, `INSERT INTO sbk_staff_services (staff_id, service_id, price_cents) VALUES
		(1, 'cut', NULL), (2, 'cut', 6400), (3, 'cut', 1000), (1, 'colour', NULL)`)

	facts := map[string]priceFacts{}
	if err := dbJSON(allPriceFactsSQL, &facts); err != nil {
		t.Fatal(err)
	}
	if c, k := facts["cut"], facts["colour"]; *c.Lo != 5200 || *c.Hi != 6400 || *k.Lo != 6800 || *k.Hi != 6800 || !c.Active || !c.Bookable {
		t.Errorf("facts = %+v", facts)
	}
	staff := map[string][]staffRef{}
	if err := dbJSON(allStaffLinesSQL, &staff); err != nil {
		t.Fatal(err)
	}
	want := map[string][]staffRef{
		"cut":    {{Name: "Priya", Role: "Stylist"}, {Name: "Mia", Role: "Senior stylist"}},
		"colour": {{Name: "Priya", Role: "Stylist"}},
	}
	if !reflect.DeepEqual(staff, want) {
		t.Errorf("staff lines = %+v", staff)
	}
	var ids []string
	if err := dbJSON(bookableStaffSQL, &ids); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []string{"e-mia", "e-priya"}) {
		t.Errorf("bookable entries = %v", ids)
	}
}
