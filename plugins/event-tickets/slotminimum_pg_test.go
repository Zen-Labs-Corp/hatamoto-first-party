package main

import (
	"fmt"
	"testing"
)

// ISC-17: a time below its minimum at decide_hours gives one mail and is
// judged once; a time at or above it, or an empty alert address, only marks it.
func TestPGMinimumJudgedOnce(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, `{}`)
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e-min', 'Walk');
INSERT INTO schedules (entity_id, starts_on, weekdays, times, duration_minutes, capacity, time_zone, min_guests, decide_hours)
VALUES ('e-min', current_date, '{1}', '[{"at":"18:00"}]', 90, 8, 'UTC', 4, 24);`)
	slot := func(hours, taken int) int64 {
		return d.id(t, fmt.Sprintf(`INSERT INTO slots (entity_id, schedule_id, starts_at, ends_at, capacity, taken)
VALUES ('e-min', (SELECT min(id) FROM schedules), now() + interval '%d hours', now() + interval '%d hours 90 minutes', 8, %d) RETURNING id;`, hours, hours, taken))
	}
	low, enough, early := slot(10, 2), slot(11, 5), slot(48, 0)
	rows := func() string {
		return d.sql(t, `SELECT coalesce(string_agg(ref_id::text, ',' ORDER BY ref_id), '') FROM email_sends WHERE kind = 'min_guests';`)
	}
	alerted := func(id int64) bool {
		return d.sql(t, fmt.Sprintf(`SELECT alerted_at IS NOT NULL FROM slots WHERE id = %d;`, id)) == "t"
	}

	judgeMinimum("owner@example.org", neverOver)
	if got := rows(); got != fmt.Sprint(low) {
		t.Errorf("mails for slots %q, want %d", got, low)
	}
	if !alerted(low) || !alerted(enough) || alerted(early) {
		t.Errorf("alerted: low %v, enough %v, early %v", alerted(low), alerted(enough), alerted(early))
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM email_sends WHERE order_id = 0 AND event_id = 'e-min';`)); n != 1 {
		t.Errorf("%d sends with order_id 0", n)
	}
	judgeMinimum("owner@example.org", neverOver)
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM email_sends;`)); n != 1 {
		t.Errorf("second run: %d rows, want 1", n)
	}

	// No alert address: the time is judged, nothing is written.
	silent := slot(9, 1)
	judgeMinimum("", neverOver)
	if !alerted(silent) || atoi(t, d.sql(t, `SELECT count(*) FROM email_sends;`)) != 1 {
		t.Error("an empty alert address must mark the time and write no mail")
	}
	if got := d.sql(t, fmt.Sprintf(`SELECT status FROM slots WHERE id = %d;`, low)); got != "open" {
		t.Errorf("the time is %s: it is never cancelled by itself", got)
	}
}
