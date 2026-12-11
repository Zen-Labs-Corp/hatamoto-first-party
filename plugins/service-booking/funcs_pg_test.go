package main

import "testing"

func TestFuncsPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_staff (name, role, sort) VALUES ('Priya', 'Stylist', 1), ('Mia', 'Senior stylist', 2)`)
	seed(t, e, `INSERT INTO sbk_staff (name, role, sort, active) VALUES ('Ola', 'Barber', 3, false)`)
	seed(t, e, `INSERT INTO sbk_staff (name, role, sort, bookable) VALUES ('Zed', 'Trainee', 4, false)`)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes, price_from_cents) VALUES
		('cut', 'Cut', 60, 5200), ('colour', 'Colour', 90, 6800)`)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes, bookable_online) VALUES ('consult', 'Consultation', 15, false)`)
	seed(t, e, `INSERT INTO sbk_staff_services (staff_id, service_id, price_cents) VALUES
		(1, 'cut', NULL), (2, 'cut', 6400), (3, 'cut', NULL), (4, 'cut', NULL), (1, 'colour', NULL)`)

	for _, c := range []struct{ fn, arg, want string }{
		{funcStaffLine, `["cut"]`, "Stylist or Senior stylist"},
		{funcStaffLine, `["colour"]`, "Stylist"},
		{funcStaffLine, `["consult"]`, ""},
		{funcStaffLine, `["nope"]`, ""},
		{funcBookable, `["cut"]`, "1"},
		{funcBookable, `["consult"]`, ""},
		{funcBookable, `["nope"]`, ""},
		{funcPriceLine, `["cut"]`, "from 52"},
		{funcPriceLine, `["colour"]`, "68"},
		{funcPriceLine, `["colour",90]`, "68 to 90"},
	} {
		if got := callFunc(t, c.fn, c.arg); got != c.want {
			t.Errorf("%s%s = %q, want %q", c.fn, c.arg, got, c.want)
		}
	}
}
