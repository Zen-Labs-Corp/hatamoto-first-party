package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestCoursePaidMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/010_course_paid.sql")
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
	body := regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(sql, "")
	inLiteral := false
	for _, c := range body {
		switch {
		case c == '\'':
			inLiteral = !inLiteral
		case c == ';' && inLiteral:
			t.Fatal("semicolon inside a literal")
		}
	}
	for _, line := range strings.Split(sql, "\n") {
		if i := strings.Index(line, "--"); i >= 0 && strings.Contains(line[i:], ";") {
			t.Fatalf("semicolon inside a comment: %q", line)
		}
	}
	var stmts int
	for _, s := range strings.Split(body, ";") {
		if strings.TrimSpace(s) != "" {
			stmts++
		}
	}
	if stmts != 9 {
		t.Fatalf("%d statements, want 9", stmts)
	}
	for _, want := range []string{"CREATE TABLE course_offers (", "CREATE TABLE course_orders (", "ON DELETE SET NULL", "REFERENCES course_offers(id)", "REFERENCES course_orders(id)", "UNIQUE"} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, m := range regexp.MustCompile(`CREATE TABLE (\w+)`).FindAllStringSubmatch(sql, -1) {
		if !strings.HasPrefix(m[1], "course_") {
			t.Errorf("table %s does not start with course_", m[1])
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if f := strings.Fields(line); len(f) > 1 && strings.Contains(strings.ToLower(f[0]), "card") && !strings.HasPrefix(f[0], "CHECK") {
			t.Errorf("card column %q", f[0])
		}
	}
	// The CHECK unions must never drift from 008.
	prev, err := os.ReadFile("migrations/008_courses.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(prev), "\n") {
		if (strings.HasPrefix(line, "ALTER TABLE events") || strings.HasPrefix(line, "ALTER TABLE consents")) && !strings.Contains(sql, line+"\n") {
			t.Errorf("008 line missing from 010: %q", line)
		}
	}
}
