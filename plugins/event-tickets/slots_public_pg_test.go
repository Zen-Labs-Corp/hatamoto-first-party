package main

import (
	"testing"
	"time"
)

// ISC-4 (A5): a month of one entry with 48 times a day over 180 days answers
// the days statement in under 200 ms, and one day lists its times.
func TestPGSlotsMonthTiming(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, `{}`)
	// 180 local days of 48 half-hour times, built from local midnights of the
	// schedule's zone; test setup only.
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e-tour', 'Walk');
INSERT INTO schedules (entity_id, starts_on, weekdays, times, duration_minutes, capacity, time_zone)
 VALUES ('e-tour', current_date, ARRAY[1,2,3,4,5,6,7]::smallint[], '[{"at":"00:00"}]', 30, 20, 'Europe/Lisbon');
INSERT INTO slots (entity_id, schedule_id, starts_at, ends_at, capacity)
 SELECT 'e-tour', (SELECT min(id) FROM schedules), t AT TIME ZONE 'Europe/Lisbon', (t AT TIME ZONE 'Europe/Lisbon') + interval '30 minutes', 20
 FROM generate_series((date_trunc('day', now() AT TIME ZONE 'Europe/Lisbon') + interval '1 day')::timestamp,
  (date_trunc('day', now() AT TIME ZONE 'Europe/Lisbon') + interval '181 days' - interval '30 minutes')::timestamp, interval '30 minutes') t
 ON CONFLICT DO NOTHING;`)
	if n := d.sql(t, `SELECT count(*) FROM slots;`); len(n) < 4 || n < "8600" {
		t.Fatalf("seeded %s slots", n)
	}

	loc, _ := time.LoadLocation("Europe/Lisbon")
	local := time.Now().In(loc)
	from := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	to := from.AddDate(0, 0, 31)
	if _, err := slotDays("e-tour", loc, from, to, 180); err != nil { // warm up: plan cache, connection
		t.Fatal(err)
	}
	start := time.Now()
	days, err := slotDays("e-tour", loc, from, to, 180)
	took := time.Since(start)
	if err != nil || len(days) < 29 {
		t.Fatalf("days = %d, %v", len(days), err)
	}
	if took > 200*time.Millisecond {
		t.Errorf("month query took %v, want under 200ms", took)
	}
	tomorrow := from.AddDate(0, 0, 1).Format(dateLayout)
	times, err := slotTimes("e-tour", loc, tomorrow, 180)
	if err != nil || len(times) < 46 || len(times) > 48 { // 46 to 48: a clock change shortens or merges a local day
		t.Fatalf("times = %d, %v", len(times), err)
	}
	t.Logf("month query: %v for %d days", took, len(days))
}
