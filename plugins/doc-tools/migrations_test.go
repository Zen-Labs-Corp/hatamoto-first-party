package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestNoVisitorColumns(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) != 1 {
		t.Fatalf("migrations %v %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	m := regexp.MustCompile(`(?s)CREATE TABLE feedback \((.*?)\n\);`).FindStringSubmatch(sql)
	if m == nil {
		t.Fatal("no CREATE TABLE feedback")
	}
	var cols []string
	for _, line := range strings.Split(m[1], "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			cols = append(cols, f[0])
		}
	}
	if want := []string{"id", "page_path", "vote", "comment", "created_at"}; !slices.Equal(cols, want) {
		t.Fatalf("columns %v, want %v", cols, want)
	}
	if strings.Contains(sql, "-- +goose Down") || regexp.MustCompile(`(?i)CREATE (OR REPLACE )?(FUNCTION|TRIGGER|EXTENSION)`).MatchString(sql) {
		t.Fatal("only a plain Up migration is allowed")
	}
	if !strings.Contains(sql, "-- +goose Up") {
		t.Fatal("missing goose Up marker")
	}
}
