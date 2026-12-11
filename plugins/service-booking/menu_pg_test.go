package main

import "testing"

func TestPriceFactsPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_staff (name, sort) VALUES ('Priya', 1), ('Mia', 2)`)
	seed(t, e, `INSERT INTO sbk_staff (name, sort, active) VALUES ('Ola', 3, false)`)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes, price_from_cents) VALUES
		('cut', 'Cut', 60, 5200), ('colour', 'Colour', 90, 6800)`)
	seed(t, e, `INSERT INTO sbk_staff_services (staff_id, service_id, price_cents) VALUES
		(1, 'cut', NULL), (2, 'cut', 6400), (3, 'cut', 1000), (1, 'colour', NULL)`)

	f, ok, err := loadPriceFacts("cut")
	if err != nil || !ok || *f.Lo != 5200 || *f.Hi != 6400 {
		t.Fatalf("cut = %+v, %v, %v", f, ok, err)
	}
	if got := priceText(f, 0, false, "EUR"); got != "from 52" {
		t.Errorf("cut text = %q", got)
	}
	f, ok, err = loadPriceFacts("colour")
	if err != nil || !ok || *f.Lo != 6800 || *f.Hi != 6800 {
		t.Fatalf("colour = %+v, %v, %v", f, ok, err)
	}
	if got := priceText(f, 0, false, "EUR"); got != "68" {
		t.Errorf("colour text = %q", got)
	}
	if _, ok, _ := loadPriceFacts("nope"); ok {
		t.Error("unknown id is ok")
	}
}
