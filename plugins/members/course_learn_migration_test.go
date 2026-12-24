package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestCourseLearnMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/009_course_learn.sql")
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
	if stmts != 6 {
		t.Fatalf("%d statements, want 6", stmts)
	}
	wants := []string{"REFERENCES members(id) ON DELETE CASCADE", "REFERENCES course_map(id)", "UNIQUE (member_id, lesson)"}
	for _, k := range []string{"signup", "confirmed", "signin", "signout", "prefs", "saved", "unsaved", "export", "comp", "labels", "enrol", "complete", "withdraw", "refund", "certificate"} {
		wants = append(wants, "'"+k+"'")
	}
	for _, h := range []string{"form", "admin", "import", "checkout", "enrol"} {
		wants = append(wants, "'"+h+"'")
	}
	for _, want := range wants {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
	// The CHECK unions must never drift from 008.
	prev, err := os.ReadFile("migrations/008_courses.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(prev), "\n") {
		if strings.HasPrefix(line, "ALTER TABLE") && !strings.Contains(sql, line+"\n") {
			t.Errorf("008 line missing from 009: %q", line)
		}
	}
}
