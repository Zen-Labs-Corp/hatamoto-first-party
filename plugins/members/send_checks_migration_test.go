package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestSendChecksMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/007_send_checks.sql")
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
	// Core drops "--" comments, then splits on ";": a ";" in a literal would break it.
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
	if stmts != 3 {
		t.Fatalf("%d statements, want 3", stmts)
	}
	for _, want := range []string{"ADD COLUMN checks smallint NOT NULL DEFAULT 0", "ADD COLUMN check_after timestamptz"} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
}
