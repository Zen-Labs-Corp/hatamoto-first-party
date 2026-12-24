package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestCourseFinishMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/011_course_finish.sql")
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
	if strings.Contains(sql, "events_kind_check") {
		t.Error("events already allows certificate, 011 must not touch it")
	}
	body := regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(sql, "")
	var stmts int
	for _, s := range strings.Split(body, ";") {
		if strings.TrimSpace(s) != "" {
			stmts++
		}
	}
	if stmts != 3 {
		t.Fatalf("%d statements, want 3", stmts)
	}
	for _, want := range []string{
		"CREATE TABLE course_certificates (",
		"REFERENCES members(id) ON DELETE CASCADE",
		"REFERENCES course_map(id)",
		"UNIQUE (member_id, course_id)",
		"code text NOT NULL UNIQUE",
		"CREATE INDEX course_certificates_course_idx",
		// Same columns erase.go blanks, for the orders of members deleted earlier.
		// Open guest orders (no member yet) and recent orders keep their address.
		"UPDATE course_orders SET email = '', name = '' WHERE member_id IS NULL AND status <> 'open' AND created_at < now() - interval '30 days' AND (email <> '' OR name <> '');",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
	// The code check must accept exactly the code alphabet (no 0, 1, I, O).
	m := regexp.MustCompile(`code ~ '(\^[^']+\$)'`).FindStringSubmatch(sql)
	if m == nil {
		t.Fatal("no code check")
	}
	re := regexp.MustCompile(m[1])
	for _, c := range "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" {
		if !re.MatchString(strings.Repeat(string(c), 8)) {
			t.Errorf("alphabet char %q rejected", c)
		}
	}
	for _, c := range "01IOa-" {
		if re.MatchString(strings.Repeat(string(c), 8)) {
			t.Errorf("char %q accepted", c)
		}
	}
	if re.MatchString("2345678") || re.MatchString("234567892") {
		t.Error("wrong length accepted")
	}
}
