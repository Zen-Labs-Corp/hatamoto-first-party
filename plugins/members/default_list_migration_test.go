package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDefaultListMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/005_default_list.sql")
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
	if stmts != 2 {
		t.Fatalf("%d statements, want 2", stmts)
	}
	if !strings.Contains(sql, "e.kind = 'prefs' AND e.ref = 'unsubscribe'") {
		t.Error("backfill does not skip members who unsubscribed")
	}
	if !strings.Contains(sql, "default_on") {
		t.Error("seed does not set default_on")
	}
}
