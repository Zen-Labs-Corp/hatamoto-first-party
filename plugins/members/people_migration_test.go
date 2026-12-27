package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPeopleMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/018_people.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(create\s+(or\s+replace\s+)?(function|trigger|extension|policy|schema)|grant|public)\b|pg_|\$\$`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	for _, m := range regexp.MustCompile(`REFERENCES members\(id\)(.{0,20})`).FindAllStringSubmatch(sql, -1) {
		if !strings.HasPrefix(m[1], " ON DELETE CASCADE") {
			t.Errorf("a members reference is not ON DELETE CASCADE: %q", m[0])
		}
	}
	lines := strings.Split(sql, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "CREATE INDEX") || strings.HasPrefix(l, "CREATE UNIQUE INDEX") {
			if !strings.HasPrefix(lines[i-1], "--") {
				t.Errorf("no comment above %q", l)
			}
		}
	}
	for _, want := range []string{
		"CREATE TABLE people (", "CREATE TABLE person_answers (", "CREATE TABLE consents_people (", "CREATE TABLE seal_opens (",
		"ADD COLUMN pricing text NOT NULL DEFAULT 'single'", "ADD COLUMN max_adults integer", "ADD COLUMN min_age integer", "ADD COLUMN max_age integer",
		"CHECK ((value IS NULL) <> (sealed IS NULL))",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}

// Deleting a member removes its people, answers and consents; the audit rows stay.
func TestPeopleMigrationCascade(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO members (id, email, status) OVERRIDING SYSTEM VALUE VALUES (900, 'payer@example.com', 'active')`)
	seed(t, e, `INSERT INTO people (id, member_id, name, is_payer) OVERRIDING SYSTEM VALUE VALUES (901, 900, 'A', true), (902, 900, 'B', false)`)
	seed(t, e, `INSERT INTO person_answers (member_id, person_id, field_key, value) VALUES (900, 901, 'shirt', 'M'), (900, NULL, 'phone', '1')`)
	seed(t, e, `INSERT INTO consents_people (person_id, kind, granted, given_at) VALUES (901, 'photo', true, now())`)
	seed(t, e, `INSERT INTO seal_opens (user_id, person_id, field, action, at) VALUES ('u1', 901, 'medical', 'open', now())`)
	if n := count(t, e, `SELECT count(*) FROM people WHERE is_payer AND member_id = 900`); n != 1 {
		t.Fatalf("payer rows = %d", n)
	}
	seed(t, e, `DELETE FROM members WHERE id = 900`)
	for _, table := range []string{"people", "person_answers", "consents_people"} {
		if n := count(t, e, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s keeps %d rows", table, n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM seal_opens`); n != 1 {
		t.Errorf("seal_opens rows = %d, want 1", n)
	}
}
