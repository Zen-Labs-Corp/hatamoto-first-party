package main

import (
	"testing"
	"time"
)

// TestPGGenerateIdempotent: the first run inserts the horizon, the second
// inserts nothing (ISC-12).
func TestPGGenerateIdempotent(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 12)`)
	seed(t, e, `INSERT INTO cb_rules (class_id, class_name, room_id, weekday, start_local, duration_minutes, valid_from)
		VALUES ('c1', 'Vinyasa', 1, 1, '07:00', 60, current_date - 30), ('c1', 'Vinyasa', 1, 4, '18:30', 60, current_date - 30)`)

	s, _ := loadSettings()
	today := now().In(s.Loc)
	to := today.AddDate(0, 0, s.horizonDays())
	want := 0
	for _, r := range []rule{{ID: 1, Weekday: 1, Start: "07:00", Minutes: 60, ValidFrom: "2000-01-01"}, {ID: 2, Weekday: 4, Start: "18:30", Minutes: 60, ValidFrom: "2000-01-01"}} {
		for _, o := range expandRule(r, today, to, s.Loc) {
			if o.StartsAt.After(time.Now()) {
				want++
			}
		}
	}
	if want == 0 {
		t.Fatal("test bug: no expected sessions")
	}
	n, err := generateSessions(0, nil)
	if err != nil || n != want {
		t.Fatalf("first run inserted %d, %v; want %d", n, err, want)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions`); int(got) != want {
		t.Errorf("%d sessions, want %d", got, want)
	}
	n, err = generateSessions(0, nil)
	if err != nil || n != 0 {
		t.Errorf("second run inserted %d, %v; want 0", n, err)
	}
	// Capacity comes from the room, the names from the rule.
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE capacity = 12 AND class_name = 'Vinyasa' AND starts_at > now()`); int(got) != want {
		t.Errorf("%d sessions carry room capacity and names, want %d", got, want)
	}
	// A single rule can be generated alone and stays idempotent.
	if n, err := generateSessions(2, nil); err != nil || n != 0 {
		t.Errorf("rule 2: %d, %v", n, err)
	}
}
