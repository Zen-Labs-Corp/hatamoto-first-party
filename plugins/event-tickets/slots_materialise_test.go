package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

var neverOver = func() bool { return false }

// schedSQL inserts a schedule that runs every day from today (its own zone),
// with the given times and a closed date ten days ahead.
func schedSQL(entity, zone, times string) string {
	return fmt.Sprintf(`INSERT INTO schedules (entity_id, starts_on, weekdays, times, duration_minutes, capacity, time_zone, closed_dates)
VALUES ('%s', (now() AT TIME ZONE '%s')::date, '{1,2,3,4,5,6,7}', '%s', 60, 8, '%s', ARRAY[((now() AT TIME ZONE '%s')::date + 10)]);`,
		entity, zone, times, zone, zone)
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return n
}

// Real Postgres: the materialiser fills the window once, a second run adds
// nothing, a closed date and a per-time weekday are respected, and a rerun from
// scratch leaves slots that have bookings as they are.
func TestPGMaterialiseTwice(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, `{}`)
	const times = `[{"at":"09:00"},{"at":"12:30"},{"at":"10:00","weekdays":[6]}]`
	zones := map[string]string{"e-utc": "UTC", "e-lis": "Europe/Lisbon", "e-ny": "America/New_York"}
	for e, z := range zones {
		d.sql(t, schedSQL(e, z, times))
	}
	materialiseSlots(180, neverOver)
	total := atoi(t, d.sql(t, `SELECT count(*) FROM slots;`))
	if total == 0 {
		t.Fatal("the first run made no slots")
	}
	materialiseSlots(180, neverOver)
	if again := atoi(t, d.sql(t, `SELECT count(*) FROM slots;`)); again != total {
		t.Errorf("second run: %d slots, want %d", again, total)
	}
	for e, z := range zones {
		local := `(starts_at AT TIME ZONE '` + z + `')`
		if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE entity_id = '`+e+`' AND `+local+`::date = (now() AT TIME ZONE '`+z+`')::date + 10;`)); n != 0 {
			t.Errorf("%s: %d slots on the closed date", e, n)
		}
		if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE entity_id = '`+e+`' AND `+local+`::time = '10:00' AND extract(isodow FROM `+local+`) <> 6;`)); n != 0 {
			t.Errorf("%s: %d slots at 10:00 on a day that is not Saturday", e, n)
		}
		if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE entity_id = '`+e+`' AND `+local+`::time = '10:00';`)); n == 0 {
			t.Errorf("%s: no Saturday 10:00 slot", e)
		}
		if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE entity_id = '`+e+`' AND `+local+`::time NOT IN ('09:00', '12:30', '10:00');`)); n != 0 {
			t.Errorf("%s: %d slots at a time nobody asked for", e, n)
		}
	}

	// Bookings are untouched by a refill from scratch.
	d.sql(t, `UPDATE slots SET taken = 2 WHERE id IN (SELECT id FROM slots ORDER BY id LIMIT 5);
UPDATE schedules SET filled_until = NULL;`)
	before := d.sql(t, `SELECT md5(string_agg(id || ':' || starts_at || ':' || taken || ':' || capacity, ',' ORDER BY id)) FROM slots;`)
	materialiseSlots(180, neverOver)
	if after := d.sql(t, `SELECT md5(string_agg(id || ':' || starts_at || ':' || taken || ':' || capacity, ',' ORDER BY id)) FROM slots;`); after != before {
		t.Error("a refill changed existing slots")
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM schedules WHERE filled_until IS NULL;`)); n != 0 {
		t.Errorf("%d schedules still due", n)
	}
}

// Lisbon 18:00 is 18:00 UTC in winter and 17:00 UTC in summer. A window of
// 400 days always holds both whatever day the test runs.
func TestPGMaterialiseFollowsDaylightSaving(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, `{}`)
	d.sql(t, schedSQL("e-lis", "Europe/Lisbon", `[{"at":"18:00"}]`))
	materialiseSlots(400, neverOver)
	utc := `(starts_at AT TIME ZONE 'UTC')`
	winter := d.sql(t, `SELECT count(*) FROM slots WHERE `+utc+`::time = '18:00' AND extract(month FROM `+utc+`) IN (12, 1, 2);`)
	summer := d.sql(t, `SELECT count(*) FROM slots WHERE `+utc+`::time = '17:00' AND extract(month FROM `+utc+`) IN (6, 7, 8);`)
	if atoi(t, winter) == 0 || atoi(t, summer) == 0 {
		t.Errorf("winter 18:00 UTC: %s, summer 17:00 UTC: %s", winter, summer)
	}
	if bad := d.sql(t, `SELECT count(*) FROM slots WHERE (`+utc+`::time = '18:00' AND extract(month FROM `+utc+`) IN (6, 7, 8)) OR (`+utc+`::time = '17:00' AND extract(month FROM `+utc+`) IN (12, 1, 2));`); atoi(t, bad) != 0 {
		t.Errorf("%s slots in the wrong hour for their season", bad)
	}
}

func halfHours() string {
	var parts []string
	for i := 0; i < 48; i++ {
		parts = append(parts, fmt.Sprintf(`{"at":"%02d:%02d"}`, i/2, i%2*30))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// Real Postgres: 48 times a day for 180 days is made well inside the budget of
// the cron step, and many such schedules are finished over several steps.
func TestPGMaterialiseBudget(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, `{}`)
	d.sql(t, strings.Replace(schedSQL("e-one", "UTC", halfHours()), ", ARRAY[((now() AT TIME ZONE 'UTC')::date + 10)]", ", '{}'", 1))
	id, _ := strconv.ParseInt(d.sql(t, `SELECT id FROM schedules;`), 10, 64)
	// Today's times that have passed are not made. The statement's clock lies
	// between the two readings.
	past := func() int {
		n := time.Now().UTC()
		return n.Hour()*2 + n.Minute()/30 + 1
	}
	p1 := past()
	start := time.Now()
	n, err := materialiseSchedule(id, 180)
	took := time.Since(start)
	p2 := past()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("48x180: %d slots in %s", n, took)
	if lo, hi := 48*181-p2, 48*181-p1+1; n < lo || n > hi {
		t.Errorf("%d slots, want between %d and %d (181 days of 48 times, minus today's past times)", n, lo, hi)
	}
	if got := atoi(t, d.sql(t, `SELECT count(*) FROM slots;`)); got != n {
		t.Errorf("%d rows, the statement said %d", got, n)
	}
	if took >= 2*time.Second {
		t.Errorf("one schedule took %s", took)
	}

	for i := 0; i < 20; i++ {
		d.sql(t, strings.Replace(schedSQL(fmt.Sprintf("e-many-%d", i), "UTC", halfHours()), ", ARRAY[((now() AT TIME ZONE 'UTC')::date + 10)]", ", '{}'", 1))
	}
	s := loadSettings()
	steps := 0
	for ; steps < 40 && atoi(t, d.sql(t, `SELECT count(*) FROM schedules WHERE filled_until IS NULL;`)) > 0; steps++ {
		start := time.Now()
		slotsStep(s, slotBudget)
		step := time.Since(start)
		t.Logf("step %d: %s, %s slots", steps+1, step, d.sql(t, `SELECT count(*) FROM slots;`))
		if step > slotBudget+2*time.Second {
			t.Errorf("step %d took %s, over the budget of %s plus 2s", steps+1, step, slotBudget)
		}
	}
	if left := atoi(t, d.sql(t, `SELECT count(*) FROM schedules WHERE filled_until IS NULL;`)); left != 0 {
		t.Errorf("%d schedules still not filled after %d steps", left, steps)
	}
	t.Logf("20 schedules finished in %d steps", steps)
}

// Real Postgres: schedules filled to their end date leave the due set, so
// more than slotDueBatch of them never keep an open-ended schedule waiting.
func TestPGEndedSchedulesDoNotStarveOpenOnes(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, `{}`)
	d.sql(t, schedSQL("open-one", "UTC", `[{"at":"09:00"}]`))
	for i := range slotDueBatch + 10 {
		d.sql(t, fmt.Sprintf(`INSERT INTO schedules (entity_id, starts_on, ends_on, weekdays, times, duration_minutes, capacity, time_zone)
VALUES ('ended-%d', current_date, current_date + 1, '{1,2,3,4,5,6,7}', '[{"at":"09:00"}]', 60, 8, 'UTC');`, i))
	}
	materialiseSlots(30, neverOver) // the first batch: the open one and 49 ended ones
	materialiseSlots(30, neverOver) // the rest, filled to their end
	before := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE entity_id = 'open-one';`))
	materialiseSlots(180, neverOver) // the window grows: only the open one is due
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE entity_id = 'open-one';`)); n <= before {
		t.Errorf("the open-ended schedule has %d slots, had %d: ended schedules took its place", n, before)
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM schedules WHERE ends_on IS NOT NULL AND filled_until >= ends_on;`)); n != slotDueBatch+10 {
		t.Errorf("%d ended schedules filled to their end, want %d", n, slotDueBatch+10)
	}
}
