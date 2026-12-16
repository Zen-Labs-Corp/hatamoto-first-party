package main

import (
	"testing"
	"time"
)

// seedHoldVenue seeds a tables-mode dinner service, a covers-mode lunch service,
// two online areas with two tables each, and one enquiry for 2027-01-15 whose
// id is returned. area is the code the hold scope resolves to ("" none).
func seedHoldVenue(t *testing.T, e *pgEnvT, area string, all bool) int64 {
	t.Helper()
	seedVenue(t, e, 2)
	seedCoversService(t, e, 20)
	seed(t, e, `INSERT INTO tb_tables (label, area_id, min_seats, max_seats)
		SELECT 'R' || g, (SELECT id FROM tb_areas WHERE code = 'terrace'), 2, 4 FROM generate_series(1, 2) g`)
	seed(t, e, `INSERT INTO tb_enquiries (day, party, name, email, hold_area_id, hold_all)
		VALUES ('2027-01-15', 12, 'Ada', 'ada@example.com', (SELECT id FROM tb_areas WHERE code = NULLIF($1, '')), $2)`, area, all)
	var id int64
	if err := dbJSON(`SELECT to_jsonb(min(id)) FROM tb_enquiries`, &id); err != nil {
		t.Fatal(err)
	}
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	return id
}

func areaCodes(v dayView) map[string]bool {
	m := map[string]bool{}
	for _, a := range v.Areas {
		m[a.Code] = true
	}
	return m
}

func serviceModes(v dayView) map[string]bool {
	m := map[string]bool{}
	for _, s := range v.Services {
		m[s.Mode] = true
	}
	return m
}

func TestAreaHoldClosesAreaPG(t *testing.T) {
	e := openPG(t)
	id := seedHoldVenue(t, e, "terrace", false)
	s := engSettings()
	day, next := civilDate{2027, 1, 15}, civilDate{2027, 1, 16}
	before, err := loadDay(day, s, 0)
	if err != nil || len(before.Areas) != 2 || len(before.Tables) != 4 {
		t.Fatalf("before the hold: %v, %d areas, %d tables", err, len(before.Areas), len(before.Tables))
	}
	if ok, err := placeHold(id); err != nil || !ok {
		t.Fatalf("placeHold = %v, %v", ok, err)
	}
	if ok, err := placeHold(id); err != nil || ok {
		t.Fatalf("a second placeHold = %v, %v, want no row", ok, err)
	}
	v, err := loadDay(day, s, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := areaCodes(v); got["terrace"] || !got["inside"] || len(v.Tables) != 2 {
		t.Errorf("areas %v, %d tables; want only inside with its 2 tables", got, len(v.Tables))
	}
	for _, tb := range v.Tables {
		if tb.Label[0] == 'R' {
			t.Errorf("held table %s offered", tb.Label)
		}
	}
	for _, st := range listTimes(v, 2, "terrace", s) {
		if len(st.Times) != 0 && st.Service.Mode != "covers" {
			t.Errorf("times offered in the held area: %+v", st)
		}
	}
	if len(listTimes(v, 2, "inside", s)) == 0 {
		t.Error("the other area lost its times")
	}
	if !serviceModes(v)["covers"] {
		t.Error("a single-area hold removed the covers service")
	}
	other, err := loadDay(next, s, 0)
	if err != nil || len(other.Areas) != 2 || len(other.Tables) != 4 {
		t.Errorf("next day: %v, %d areas, %d tables; want unchanged", err, len(other.Areas), len(other.Tables))
	}
}

func TestExclusiveHoldClosesAllPG(t *testing.T) {
	e := openPG(t)
	id := seedHoldVenue(t, e, "", true)
	if ok, err := placeHold(id); err != nil || !ok {
		t.Fatalf("placeHold = %v, %v", ok, err)
	}
	s := engSettings()
	v, err := loadDay(civilDate{2027, 1, 15}, s, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Areas) != 0 || len(v.Tables) != 0 || len(v.Services) != 1 || serviceModes(v)["covers"] {
		t.Errorf("%d areas, %d tables, services %v; want no area, no table, no covers service", len(v.Areas), len(v.Tables), serviceModes(v))
	}
	if ok, err := releaseHold(id); err != nil || !ok {
		t.Fatalf("releaseHold = %v, %v", ok, err)
	}
	v, _ = loadDay(civilDate{2027, 1, 15}, s, 0)
	if len(v.Areas) != 2 || len(v.Services) != 2 {
		t.Errorf("after release: %d areas, %d services", len(v.Areas), len(v.Services))
	}
}

func TestHoldRefusesHeldAreaPG(t *testing.T) {
	e := openPG(t)
	id := seedHoldVenue(t, e, "terrace", false)
	if ok, err := placeHold(id); err != nil || !ok {
		t.Fatalf("placeHold = %v, %v", ok, err)
	}
	req := holdRequest{Date: "2027-01-15", Time: "19:00", Party: 2, Area: "terrace", ServiceID: serviceID(t, e, "Dinner")}
	res, err := hold(req)
	if err != nil || res.Status != "unavailable" {
		t.Fatalf("hold in the held area = %+v, %v; want unavailable", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 0 {
		t.Errorf("%d claims for a refused hold", n)
	}
	if ok, err := releaseHold(id); err != nil || !ok {
		t.Fatalf("releaseHold = %v, %v", ok, err)
	}
	if res, err := hold(req); err != nil || res.Status != "held" {
		t.Errorf("hold after release = %+v, %v; want held", res, err)
	}
}
