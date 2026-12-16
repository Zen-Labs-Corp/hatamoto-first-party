package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Core refuses a migration file when any statement is not a plain
// select/insert/update/delete/with/values or a create/alter/drop of a table,
// index, view, sequence or type (and refuses a few words anywhere). Its fake
// host does not run that check, so this test copies the rule. Keep the lists
// in sync with the guard in core (backend/internal/pluginhost/sqlguard.go:
// bannedWord, bannedPrefix, ddlObject and the INTO rule).
var (
	sqlLineComment = regexp.MustCompile(`--[^\n]*`)
	sqlLiteral     = regexp.MustCompile(`'(?:[^']|'')*'`)
	sqlWord        = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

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
		"information_schema": true, "session_user": true,
		"lo_import": true, "lo_export": true, "lo_get": true, "lo_put": true, "lo_open": true,
		"lo_create": true, "lo_creat": true, "lo_unlink": true, "lo_from_bytea": true,
		"loread": true, "lowrite": true,
		"ts_stat": true, "ts_rewrite": true,
	}
	bannedPrefix := []string{"pg_", "dblink", "query_to_xml", "cursor_to_xml", "table_to_xml", "schema_to_xml", "database_to_xml"}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		body := sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(string(raw), ""), "''")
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
					t.Errorf("%s: %q: only tables, indexes, views, sequences and types may be created, altered or dropped", f, stmt)
				}
			default:
				t.Errorf("%s: %q statements are refused by core's migration guard: %.60q", f, first, strings.TrimSpace(stmt))
			}
			for i, w := range words {
				refused := banned[w]
				for _, p := range bannedPrefix {
					refused = refused || strings.HasPrefix(w, p)
				}
				if refused {
					t.Errorf("%s: word %q is refused by core's migration guard", f, w)
				}
				if w == "into" && (i == 0 || words[i-1] != "insert") { // INTO is only INSERT INTO
					t.Errorf("%s: SELECT INTO is refused by core's migration guard: %.60q", f, strings.TrimSpace(stmt))
				}
			}
		}
	}
}

// migrationText returns the concatenated text of all migration files.
func migrationText(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	var b strings.Builder
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
	}
	return b.String()
}

// TestEntriesColumns pins the lst_entries columns of contract section 11 and
// the plugin-private extras the inventory needs.
func TestEntriesColumns(t *testing.T) {
	sql := migrationText(t)
	for _, col := range []string{
		"entity_id", "schema_slug", "status", "market", "price_minor", "currency", "featured",
		"area_id", "contact_id", "latitude", "longitude", "location_precision", "published",
		"facets", "updated_at",
		"name", "previous_price_minor", "price_changed_at", "listed_at", "version",
	} {
		if !regexp.MustCompile(`(?m)^\s+` + col + ` `).MatchString(sql) {
			t.Errorf("lst_entries lacks column %q", col)
		}
	}
	for _, old := range []string{"listings_index", "seen_pass", "geo_precision", "geo_exact"} {
		if strings.Contains(sql, old) {
			t.Errorf("migration holds the pre-contract name %q", old)
		}
	}
	if strings.Contains(strings.ToLower(sql), "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestGeocodeTables pins the tables of the map phase.
func TestGeocodeTables(t *testing.T) {
	sql := readFile(t, "migrations/006_geocode.sql")
	for table, cols := range map[string][]string{
		"lst_geocode":       {"address_hash text PRIMARY KEY", "latitude double precision,", "longitude double precision,", "provider text", "fetched_at timestamptz"},
		"lst_geocode_queue": {"subject text PRIMARY KEY", "address_hash text NOT NULL", "address text NOT NULL", "ua_host text", "attempts integer", "next_at timestamptz", "queued_at timestamptz"},
		"lst_map_pages":     {"entity_id text PRIMARY KEY", "seen_at timestamptz"},
	} {
		body := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \((.*?)\);`).FindStringSubmatch(sql)
		if body == nil {
			t.Errorf("006_geocode.sql does not create %s", table)
			continue
		}
		for _, c := range cols {
			if !strings.Contains(body[1], c) {
				t.Errorf("%s lacks %q", table, c)
			}
		}
	}
	for _, want := range []string{
		"ALTER TABLE lst_entries ADD COLUMN address_hash text NOT NULL DEFAULT ''",
		"CREATE INDEX lst_geocode_queue_next_idx ON lst_geocode_queue (next_at)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("006_geocode.sql lacks %q", want)
		}
	}
	if strings.Contains(strings.ToLower(sql), "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestEnquiriesNoPersonalColumns keeps lst_enquiries ids and status only: no
// column may hold what the enquirer typed.
func TestEnquiriesNoPersonalColumns(t *testing.T) {
	sql := readFile(t, "migrations/003_enquiries.sql")
	for _, want := range []string{"submission_id text NOT NULL UNIQUE", "status ", "confirmed_at "} {
		if !strings.Contains(sql, want) {
			t.Errorf("003_enquiries.sql lacks %q", want)
		}
	}
	personal := regexp.MustCompile(`(?i)\b\w*(name|email|phone|message|fields|data)\w*\b`)
	body := sqlLineComment.ReplaceAllString(sql, "")
	for _, w := range personal.FindAllString(body, -1) {
		if w != "form_slug" {
			t.Errorf("003_enquiries.sql holds the personal-looking identifier %q", w)
		}
	}
	for _, bad := range []string{"public", "copy", "pg_"} {
		if strings.Contains(strings.ToLower(sql), bad) {
			t.Errorf("003_enquiries.sql holds %q", bad)
		}
	}
	assertGuardWords(t, sql)
}

// TestAlertsMigrationShape pins the alert tables and keeps network
// identifiers out of them: only keyed hashes of the sign-up keys are stored.
func TestAlertsMigrationShape(t *testing.T) {
	sql := readFile(t, "migrations/004_alerts.sql")
	for _, want := range []string{
		"CREATE TABLE lst_alerts", "CREATE TABLE lst_alert_sends", "CREATE TABLE lst_alert_limits",
		"token text NOT NULL UNIQUE", "view_token_hash text UNIQUE", "key_hash text NOT NULL",
		"previous_status text", "status_changed_at timestamptz",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("004_alerts.sql lacks %q", want)
		}
	}
	body := sqlLineComment.ReplaceAllString(sql, "")
	if regexp.MustCompile(`(?i)\b(ip|ip_addr\w*|addr_key|net_key)\b`).MatchString(body) {
		t.Error("004_alerts.sql holds an address column")
	}
	if strings.Contains(strings.ToLower(sql), "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestEnquiryKindsMigration pins migration 007: kinds become data, checked by
// format, and no column is added.
func TestEnquiryKindsMigration(t *testing.T) {
	sql := readFile(t, "migrations/007_enquiry_kinds.sql")
	for _, want := range []string{
		"ALTER TABLE lst_enquiries DROP CONSTRAINT lst_enquiries_kind_check;",
		"ADD CONSTRAINT lst_enquiries_kind_format CHECK (kind ~ '^[a-z0-9_]{0,32}$');",
		"CREATE INDEX lst_enquiries_kind_idx ON lst_enquiries (kind);",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("007_enquiry_kinds.sql lacks %q", want)
		}
	}
	personal := regexp.MustCompile(`(?i)\b\w*(name|email|phone|message|fields|data)\w*\b`)
	body := sqlLineComment.ReplaceAllString(sql, "")
	for _, w := range personal.FindAllString(body, -1) {
		t.Errorf("007_enquiry_kinds.sql holds the personal-looking identifier %q", w)
	}
	if strings.Contains(strings.ToUpper(sql), "ADD COLUMN") {
		t.Error("007_enquiry_kinds.sql adds a column")
	}
	assertGuardWords(t, sql)
}

// TestContributorsMigrationShape pins migration 102: the six tables, the two
// partial unique indexes, hashed secrets only, and the widened routed check.
func TestContributorsMigrationShape(t *testing.T) {
	sql := readFile(t, "migrations/102_contributors.sql")
	for _, want := range []string{
		"CREATE TABLE lst_contributors", "CREATE TABLE lst_signin_tokens", "CREATE TABLE lst_sessions",
		"CREATE TABLE lst_claims", "CREATE TABLE lst_claim_codes", "CREATE TABLE lst_claim_notes",
		"CREATE UNIQUE INDEX lst_claims_active_idx", "CREATE UNIQUE INDEX lst_claims_slot_idx",
		"token_hash text PRIMARY KEY", "sid_hash text PRIMARY KEY", "code_hash text NOT NULL",
		"DROP CONSTRAINT lst_enquiries_routed_check", "'none', 'contributors'",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("102_contributors.sql lacks %q", want)
		}
	}
	body := sqlLineComment.ReplaceAllString(sql, "")
	if regexp.MustCompile(`(?m)^\s+(token|sid|code)\s`).MatchString(body) {
		t.Error("102_contributors.sql stores a raw token, session id or code")
	}
	lower := strings.ToLower(body)
	for _, bad := range []string{"pg_", "public", "copy"} {
		if strings.Contains(lower, bad) {
			t.Errorf("102_contributors.sql holds %q", bad)
		}
	}
	if strings.Contains(strings.ToLower(sql), "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestSuggestionsMigrationShape pins migration 103: both tables, the partial
// unique index that keeps one open suggestion per entry, the widened claim
// method check, and no stored decline note.
func TestSuggestionsMigrationShape(t *testing.T) {
	sql := readFile(t, "migrations/103_suggestions.sql")
	for _, want := range []string{
		"CREATE TABLE lst_suggestions", "CREATE TABLE lst_submissions",
		"CREATE UNIQUE INDEX lst_suggestions_open_idx ON lst_suggestions (entity_id) WHERE status IN ('open', 'sent')",
		"DROP CONSTRAINT lst_claims_method_check", "'manual', 'submission'",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("103_suggestions.sql lacks %q", want)
		}
	}
	if n := strings.Count(sql, "REFERENCES lst_contributors (id) ON DELETE CASCADE"); n != 2 {
		t.Errorf("103_suggestions.sql cascades from lst_contributors %d times, want 2", n)
	}
	body := sqlLineComment.ReplaceAllString(sql, "")
	if regexp.MustCompile(`(?mi)^\s+note\s`).MatchString(body) {
		t.Error("103_suggestions.sql stores a note")
	}
	lower := strings.ToLower(body)
	for _, bad := range []string{"pg_", "public", "copy"} {
		if strings.Contains(lower, bad) {
			t.Errorf("103_suggestions.sql holds %q", bad)
		}
	}
	if strings.Contains(lower, "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestEntryExpiryMigrationShape pins migration 106: the post queue, the expiry
// table without any contributor column (ownership stays in claims), the one
// open change per entry index, and the contributor activity column.
func TestEntryExpiryMigrationShape(t *testing.T) {
	sql := readFile(t, "migrations/106_entry_expiry.sql")
	for _, want := range []string{
		"CREATE TABLE lst_pending", "CREATE TABLE lst_entry_expiry",
		"ALTER TABLE lst_contributors ADD COLUMN last_active_at timestamptz",
		"CREATE UNIQUE INDEX lst_pending_open_idx ON lst_pending (entity_id) WHERE entity_id IS NOT NULL AND state IN ('waiting_review', 'queued', 'ready', 'staged')",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("106_entry_expiry.sql lacks %q", want)
		}
	}
	if n := strings.Count(sql, "REFERENCES lst_contributors (id) ON DELETE CASCADE"); n != 1 {
		t.Errorf("106_entry_expiry.sql cascades from lst_contributors %d times, want 1", n)
	}
	body := sqlLineComment.ReplaceAllString(sql, "")
	start := strings.Index(body, "CREATE TABLE lst_entry_expiry (")
	if start < 0 {
		t.Fatal("no lst_entry_expiry table")
	}
	block := body[start:]
	if end := strings.Index(block, ");"); end >= 0 {
		block = block[:end]
	}
	if strings.Contains(strings.ToLower(block), "contributor") {
		t.Error("lst_entry_expiry holds a contributor column")
	}
	lower := strings.ToLower(body)
	for _, bad := range []string{"pg_", "public", "copy", "display_name", "lst_entry_owners"} {
		if strings.Contains(lower, bad) {
			t.Errorf("106_entry_expiry.sql holds %q", bad)
		}
	}
	if strings.Contains(lower, "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestPlacementsMigrationShape pins migration 105: the three tables, both
// partial unique indexes that make a slot and an entry single-use while live,
// accounting rows that outlive accounts, and no card data columns.
func TestPlacementsMigrationShape(t *testing.T) {
	sql := readFile(t, "migrations/105_placements.sql")
	for _, want := range []string{
		"CREATE TABLE lst_plans", "CREATE TABLE lst_placements", "CREATE TABLE lst_stripe_events",
		"CREATE UNIQUE INDEX lst_placements_slot_idx ON lst_placements (plan_id, scope_id, slot) WHERE status IN ('held', 'active')",
		"CREATE UNIQUE INDEX lst_placements_entry_idx ON lst_placements (plan_id, scope_id, entity_id) WHERE status IN ('held', 'active')",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("105_placements.sql lacks %q", want)
		}
	}
	if n := strings.Count(sql, "ON DELETE SET NULL"); n != 1 {
		t.Errorf("105_placements.sql has %d ON DELETE SET NULL, want 1", n)
	}
	if strings.Contains(sql, "ON DELETE CASCADE") {
		t.Error("105_placements.sql cascades; accounting rows must outlive accounts")
	}
	body := sqlLineComment.ReplaceAllString(sql, "")
	if regexp.MustCompile(`(?mi)^\s+(\w*(card|cvc|pan|expiry)\w*)\s`).MatchString(body) {
		t.Error("105_placements.sql has a card data column")
	}
	if strings.Contains(strings.ToLower(body), "-- +goose down") || strings.Contains(strings.ToLower(sql), "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}

// TestReviewsMigrationShape pins migration 104: the four tables, the one live
// review per entry and address index, hashed secrets only, and no foreign key
// to the entry index (reviews survive an unpublished entry).
func TestReviewsMigrationShape(t *testing.T) {
	sql := readFile(t, "migrations/104_reviews.sql")
	for _, want := range []string{
		"CREATE TABLE lst_reviews", "CREATE TABLE lst_review_replies",
		"CREATE TABLE lst_review_reports", "CREATE TABLE lst_review_limits",
		"confirm_hash", "manage_hash",
		"(entity_id, lower(email)) WHERE status <> 'removed'",
		"CHECK (stars BETWEEN 1 AND 5)", "CHECK (declared)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("104_reviews.sql lacks %q", want)
		}
	}
	body := sqlLineComment.ReplaceAllString(sql, "")
	if regexp.MustCompile(`(?m)^\s+(confirm_token|manage_token|token)\s`).MatchString(body) {
		t.Error("104_reviews.sql stores a raw token")
	}
	if strings.Contains(strings.ToUpper(body), "REFERENCES LST_ENTRIES") {
		t.Error("104_reviews.sql references lst_entries")
	}
	if strings.Contains(strings.ToLower(sql), "-- +goose down") {
		t.Error("migrations are Up only")
	}
	assertGuardWords(t, sql)
}
