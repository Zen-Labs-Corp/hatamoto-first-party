package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestAttendeesMigration(t *testing.T) {
	text := strings.ToLower(readFile(t, "migrations/008_attendees.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("008_attendees.sql has a Down section, function or trigger")
	}
	for _, want := range []string{
		"alter table cb_bookings add column if not exists attendee_count smallint not null default 1",
		"alter table cb_waitlist add column if not exists attendees jsonb",
		"alter table cb_class_rules add column if not exists min_age smallint null",
		"create table if not exists cb_attendees",
		"create table if not exists cb_saved_attendees",
		"create unique index if not exists cb_saved_attendees_key",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("008_attendees.sql lacks %q", want)
		}
	}
	for _, m := range regexp.MustCompile(`create (?:table|unique index|index) (\S+)`).FindAllStringSubmatch(text, -1) {
		if m[1] == "if" {
			continue
		}
		t.Errorf("008_attendees.sql: %q lacks IF NOT EXISTS", m[0])
	}
	for _, m := range regexp.MustCompile(`alter table (\S+) add constraint (\S+)`).FindAllStringSubmatch(text, -1) {
		if !strings.Contains(text, "alter table "+m[1]+" drop constraint if exists "+m[2]) {
			t.Errorf("008_attendees.sql: constraint %s is not dropped first", m[2])
		}
	}
	if strings.Count(text, "add column") != strings.Count(text, "add column if not exists") {
		t.Error("008_attendees.sql: an ADD COLUMN lacks IF NOT EXISTS")
	}
}

func TestPGAttendeesMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	for _, c := range [][2]string{{"cb_bookings", "attendee_count"}, {"cb_waitlist", "attendee_count"}, {"cb_waitlist", "attendees"}, {"cb_class_rules", "min_age"}, {"cb_class_rules", "max_age"}} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 AND column_name = $3`, e.schema, c[0], c[1]); n != 1 {
			t.Errorf("%s.%s: %d columns, want 1", c[0], c[1], n)
		}
	}
	for _, tbl := range []string{"cb_attendees", "cb_saved_attendees"} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl); n != 1 {
			t.Errorf("table %s: %d found, want 1", tbl, n)
		}
	}
}
