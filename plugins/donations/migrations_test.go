package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Core refuses a migration file when any statement is not a plain
// select/insert/update/delete/with/values or a create/alter/drop of a table,
// index, view, sequence or type (and refuses a few words anywhere). Its fake
// host does not run that check, so this test copies the rule.
var (
	sqlLineComment = regexp.MustCompile(`--[^\n]*`)
	sqlLiteral     = regexp.MustCompile(`'(?:[^']|'')*'`)
	sqlWord        = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

func TestRecurringMigration(t *testing.T) {
	text := readFile(t, "migrations/002_recurring.sql")
	if !strings.HasPrefix(text, "-- +goose Up") {
		t.Error("the migration does not start with -- +goose Up")
	}
	if strings.Contains(strings.ToLower(text), "goose down") {
		t.Error("the migration has a Down section")
	}
	upper := strings.ToUpper(text)
	for _, banned := range []string{"CREATE FUNCTION", "TRIGGER", "PG_", "PUBLIC.", "SET ROLE"} {
		if strings.Contains(upper, banned) {
			t.Errorf("the migration holds %q", banned)
		}
	}
	for _, want := range []string{"CREATE TABLE subscriptions (", "stripe_customer_id", "invoice_id", "subscription_id"} {
		if !strings.Contains(text, want) {
			t.Errorf("the migration lacks %q", want)
		}
	}
	if strings.Contains(text, "giftaid_declarations") {
		t.Error("giftaid_declarations belongs to a later migration")
	}
}

func TestOfflineMigration(t *testing.T) {
	text := readFile(t, "migrations/003_offline.sql")
	if !strings.HasPrefix(text, "-- +goose Up") {
		t.Error("the migration does not start with -- +goose Up")
	}
	if strings.Contains(strings.ToLower(text), "goose down") {
		t.Error("the migration has a Down section")
	}
	upper := strings.ToUpper(text)
	for _, banned := range []string{"CREATE FUNCTION", "TRIGGER", "PG_", "PUBLIC.", "SET ROLE"} {
		if strings.Contains(upper, banned) {
			t.Errorf("the migration holds %q", banned)
		}
	}
	for _, want := range []string{"ADD COLUMN method", "entered_by", "gifts_designation_idx"} {
		if !strings.Contains(text, want) {
			t.Errorf("the migration lacks %q", want)
		}
	}
	if strings.Contains(text, "giftaid_declarations") {
		t.Error("giftaid_declarations belongs to a later migration")
	}
}

func TestGiftAidMigration(t *testing.T) {
	text := readFile(t, "migrations/004_giftaid.sql")
	if !strings.HasPrefix(text, "-- +goose Up") {
		t.Error("the migration does not start with -- +goose Up")
	}
	if strings.Contains(strings.ToLower(text), "goose down") {
		t.Error("the migration has a Down section")
	}
	upper := strings.ToUpper(text)
	for _, banned := range []string{"CREATE FUNCTION", "TRIGGER", "PG_", "PUBLIC.", "SET ROLE"} {
		if strings.Contains(upper, banned) {
			t.Errorf("the migration holds %q", banned)
		}
	}
	for _, want := range []string{"CREATE TABLE giftaid_declarations (", "email_lc", "declaration_text", "ended_at", "end_reason", "giftaid_declarations_gift_idx"} {
		if !strings.Contains(text, want) {
			t.Errorf("the migration lacks %q", want)
		}
	}
}

func TestMigrationsPassCoreGuard(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	dml := map[string]bool{"select": true, "insert": true, "update": true, "delete": true, "with": true, "values": true}
	ddl := map[string]bool{"create": true, "alter": true, "drop": true}
	obj := map[string]bool{"table": true, "index": true, "view": true, "sequence": true, "type": true}
	banned := map[string]bool{
		"set_config": true, "current_setting": true, "copy": true, "public": true,
		"information_schema": true, "session_user": true, "function": true, "trigger": true,
	}
	bannedPrefix := []string{"pg_", "dblink"}
	for _, f := range files {
		body := sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(readFile(t, f), ""), "''")
		for _, stmt := range strings.Split(body, ";") {
			words := sqlWord.FindAllString(strings.ToLower(stmt), -1)
			if len(words) == 0 {
				continue
			}
			first := words[0]
			switch {
			case dml[first]:
			case ddl[first]:
				i := 1
				for i < len(words) && (words[i] == "unique" || words[i] == "materialized" || words[i] == "concurrently") {
					i++
				}
				if i >= len(words) || !obj[words[i]] {
					t.Errorf("%s: %.60q: only tables, indexes, views, sequences and types may be created", f, strings.TrimSpace(stmt))
				}
			default:
				t.Errorf("%s: %q statements are refused by core's migration guard", f, first)
			}
			for _, w := range words {
				refused := banned[w]
				for _, p := range bannedPrefix {
					refused = refused || strings.HasPrefix(w, p)
				}
				if refused {
					t.Errorf("%s: word %q is refused by core's migration guard", f, w)
				}
			}
		}
	}
}

func TestGiftsMigration(t *testing.T) {
	text := readFile(t, "migrations/001_gifts.sql")
	if !strings.HasPrefix(text, "-- +goose Up") {
		t.Error("the migration does not start with -- +goose Up")
	}
	if strings.Contains(strings.ToLower(text), "goose down") {
		t.Error("the migration has a Down section")
	}
	upper := strings.ToUpper(text)
	for _, banned := range []string{"CREATE FUNCTION", "TRIGGER", "PG_", "PUBLIC.", "SET ROLE"} {
		if strings.Contains(upper, banned) {
			t.Errorf("the migration holds %q", banned)
		}
	}
	for _, tbl := range []string{"donors", "gifts", "stripe_events"} {
		if !strings.Contains(text, "CREATE TABLE "+tbl+" (") {
			t.Errorf("no CREATE TABLE %s", tbl)
		}
	}
	for _, later := range []string{"giftaid_declarations", "subscriptions"} {
		if strings.Contains(text, later) {
			t.Errorf("%s belongs to a later migration", later)
		}
	}
	events := text[strings.Index(text, "CREATE TABLE stripe_events"):]
	if !strings.Contains(events, "event_id text PRIMARY KEY") {
		t.Error("stripe_events has no PRIMARY KEY on event_id")
	}
	status := regexp.MustCompile(`status IN \(([^)]*)\)`).FindStringSubmatch(text)
	if status == nil {
		t.Fatal("gifts has no status CHECK")
	}
	for _, s := range []string{"pending", "paid", "failed", "expired", "refunded"} {
		if !strings.Contains(status[1], "'"+s+"'") {
			t.Errorf("status CHECK lacks %q", s)
		}
	}
	// No card data is stored (no column named card, cvc or pan).
	cardCol := regexp.MustCompile(`(?m)^\s+((?:[a-z]+_)*(?:card|cvc|pan)(?:_[a-z]+)*)\s`)
	if m := cardCol.FindStringSubmatch(text); m != nil {
		t.Errorf("column %q looks like card data", m[1])
	}
}
