package main

import (
	"slices"
	"testing"
)

// seedAvailTypes inserts a hotel type with two units and a home with two active
// units (turnover 1 night). Ids come back by label.
func seedAvailTypes(t *testing.T, e *pgEnvT) map[string]int64 {
	t.Helper()
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name) VALUES ('ht', 'ht', 'Hotel')`)
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name, stay_kind, turnover_nights) VALUES ('hm', 'hm', 'Home', 'entire_place', 1)`)
	for _, u := range [][2]string{{"ht", "ht-a"}, {"ht", "ht-b"}, {"hm", "hm-a"}, {"hm", "hm-b"}} {
		seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ($1, $2)`, u[0], u[1])
	}
	ids := map[string]int64{}
	for _, l := range []string{"ht-a", "ht-b", "hm-a", "hm-b"} {
		ids[l] = count(t, e, `SELECT id FROM stay_units WHERE label = $1`, l)
	}
	return ids
}

func availType(t *testing.T, d availData, id string) roomType {
	t.Helper()
	for _, rt := range d.RoomTypes {
		if rt.ID == id {
			return rt
		}
	}
	t.Fatalf("room type %s missing in %+v", id, d.RoomTypes)
	return roomType{}
}

func loadAvail(t *testing.T, in, out string) availData {
	t.Helper()
	d, err := loadAvailability(availQuery{CheckIn: in, CheckOut: out})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPGAvailabilityHotelUnits(t *testing.T) {
	e := openPG(t)
	ids := seedAvailTypes(t, e)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) VALUES ($1, '2031-06-11', 1)`, ids["ht-a"])
	rt := availType(t, loadAvail(t, "2031-06-10", "2031-06-13"), "ht")
	if want := []int64{ids["ht-b"]}; !slices.Equal(rt.FreeUnits, want) {
		t.Errorf("hotel free units = %v, want %v", rt.FreeUnits, want)
	}
	// A night outside the range does not block.
	rt = availType(t, loadAvail(t, "2031-06-12", "2031-06-14"), "ht")
	if len(rt.FreeUnits) != 2 {
		t.Errorf("hotel free units outside the booked night = %v, want both", rt.FreeUnits)
	}
}

func TestPGAvailabilityHomeWithTwoUnits(t *testing.T) {
	e := openPG(t)
	ids := seedAvailTypes(t, e)
	// A night on the second unit blocks the whole home.
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) VALUES ($1, '2031-06-11', 1)`, ids["hm-b"])
	rt := availType(t, loadAvail(t, "2031-06-10", "2031-06-13"), "hm")
	if len(rt.FreeUnits) != 0 {
		t.Errorf("home free units = %v, want none", rt.FreeUnits)
	}
}

func TestPGAvailabilityHomeGapAndExpiredHold(t *testing.T) {
	e := openPG(t)
	ids := seedAvailTypes(t, e)
	// A stay that ends the day before check-in sits inside the turnover window.
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) VALUES ($1, '2031-06-09', 1)`, ids["hm-b"])
	rt := availType(t, loadAvail(t, "2031-06-10", "2031-06-13"), "hm")
	if len(rt.FreeUnits) != 0 {
		t.Errorf("home free units = %v, want none inside the window", rt.FreeUnits)
	}
	if rt.Gap == nil || rt.Gap.Before != "2031-06-09" || rt.Gap.After != "" {
		t.Errorf("gap = %+v, want before 2031-06-09", rt.Gap)
	}
	// A lapsed hold on the same night blocks nothing.
	seed(t, e, `DELETE FROM stay_nights`)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, hold_id, expires_at) VALUES ($1, '2031-06-11', 1, now() - interval '1 minute')`, ids["hm-b"])
	rt = availType(t, loadAvail(t, "2031-06-10", "2031-06-13"), "hm")
	if len(rt.FreeUnits) != 2 {
		t.Errorf("home free units with a lapsed hold = %v, want both", rt.FreeUnits)
	}
	// A live hold does.
	seed(t, e, `UPDATE stay_nights SET expires_at = now() + interval '10 minutes'`)
	rt = availType(t, loadAvail(t, "2031-06-10", "2031-06-13"), "hm")
	if len(rt.FreeUnits) != 0 {
		t.Errorf("home free units with a live hold = %v, want none", rt.FreeUnits)
	}
}
