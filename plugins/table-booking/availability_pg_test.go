package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// seedVenue seeds one dinner service (every weekday), an inside and an online
// terrace area, and n tables of two to four seats in the inside area.
func seedVenue(t *testing.T, e *pgEnvT, n int) {
	t.Helper()
	seed(t, e, `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus, pacing_covers)
		VALUES ('Dinner', '{1,2,3,4,5,6,7}', '19:00', '21:00', 90, 90, 120, 150, 0)`)
	seed(t, e, `INSERT INTO tb_areas (name, code) VALUES ('Inside', 'inside'), ('Terrace', 'terrace')`)
	seed(t, e, `INSERT INTO tb_tables (label, area_id, min_seats, max_seats)
		SELECT 'T' || g, (SELECT id FROM tb_areas WHERE code = 'inside'), 2, 4 FROM generate_series(1, $1::int) g`, n)
}

func TestAvailabilityReadPG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 3)
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	s := engSettings()
	day := civilDate{2027, 1, 15}
	v, err := loadDay(day, s, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Services) != 1 || len(v.Tables) != 3 || len(v.Areas) != 2 {
		t.Fatalf("view = %d services, %d tables, %d areas", len(v.Services), len(v.Tables), len(v.Areas))
	}
	first := listTimes(v, 2, "", s)
	if len(first) != 1 || len(first[0].Times) != 9 {
		t.Fatalf("times = %+v", first)
	}
	start := at(19, 0)
	if got := v.candidates(v.Services[0], start, 2, ""); len(got) != 3 {
		t.Fatalf("candidates = %v", got)
	}
	// One table is claimed for 19:00..20:30: it is not offered, the others are.
	var tid int64
	if err := dbJSON(`SELECT to_jsonb(min(id)) FROM tb_tables`, &tid); err != nil {
		t.Fatal(err)
	}
	for _, c := range cells(start, 90*time.Minute) {
		seed(t, e, `INSERT INTO tb_table_claims (table_id, slot_at, booking_id, expires_at) VALUES ($1, $2, 1, now())`, tid, c.Format(time.RFC3339))
	}
	// A lapsed hold's claim does not count; a live one does.
	seed(t, e, `INSERT INTO tb_table_claims (table_id, slot_at, hold_id, expires_at) VALUES ($1, $2, 5, now() - interval '1 minute')`, tid+1, start.Format(time.RFC3339))
	v, err = loadDay(day, s, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.candidates(v.Services[0], start, 2, "") {
		if c[0] == tid {
			t.Errorf("claimed table %d offered: %v", tid, c)
		}
	}
	if got := v.candidates(v.Services[0], start, 2, ""); len(got) != 2 {
		t.Errorf("candidates with one claimed = %v", got)
	}
	// Leaving out booking 1's claims (a change) frees the table again. The
	// booking must exist and be confirmed for the "self" part; claims alone
	// are excluded by booking id.
	v, err = loadDay(day, s, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.candidates(v.Services[0], start, 2, ""); len(got) != 3 {
		t.Errorf("candidates leaving booking 1 out = %v", got)
	}
}

func TestClosureHidesServicePG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 2)
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	s := engSettings()
	count := func(day civilDate) int {
		v, err := loadDay(day, s, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(v.Services)
	}
	if count(civilDate{2027, 1, 15}) != 1 {
		t.Fatal("the service is missing on an open day")
	}
	seed(t, e, `INSERT INTO tb_closures (first_day, last_day, reason) VALUES ('2027-01-15', '2027-01-16', 'Private event')`)
	if count(civilDate{2027, 1, 15}) != 0 || count(civilDate{2027, 1, 16}) != 0 || count(civilDate{2027, 1, 17}) != 1 || count(civilDate{2027, 1, 14}) != 1 {
		t.Error("a whole-day closure does not hide exactly its days")
	}
	seed(t, e, `INSERT INTO tb_closures (first_day, last_day, service_id) SELECT '2027-01-18', '2027-01-18', id FROM tb_services`)
	if count(civilDate{2027, 1, 18}) != 0 {
		t.Error("a service closure does not hide the service")
	}
	seed(t, e, `UPDATE tb_services SET weekdays = '{1}'`) // Monday only
	if count(civilDate{2027, 1, 19}) != 0 || count(civilDate{2027, 1, 25}) != 1 {
		t.Error("weekdays are not applied")
	}
}

// TestAvailabilityJSONSizePG: a busy day of a large floor stays far below the
// 1 MiB the page content may take.
func TestAvailabilityJSONSizePG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 30)
	seed(t, e, `INSERT INTO tb_table_claims (table_id, slot_at, booking_id, expires_at)
		SELECT t.id, timestamptz '2027-01-15 00:00+00' + (g * interval '15 minutes'), 1, now()
		FROM tb_tables t, generate_series(0, 95) g`)
	seed(t, e, `INSERT INTO tb_slot_counts (service_id, slot_at, covers, arrivals)
		SELECT s.id, timestamptz '2027-01-15 00:00+00' + (g * interval '15 minutes'), 20, 4 FROM tb_services s, generate_series(0, 95) g`)
	var raw json.RawMessage
	if err := dbJSON(availabilitySQL, &raw, "2027-01-15", 5, "2027-01-15T00:00:00Z", "2027-01-16T08:00:00Z", 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if len(raw) > 1<<20 || len(raw) < 1000 {
		t.Errorf("availability document is %d bytes", len(raw))
	}
	t.Log(fmt.Sprintf("30 tables, one full day: %d bytes", len(raw)))
}
