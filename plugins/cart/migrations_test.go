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

func TestCatalogueTables(t *testing.T) {
	files, _ := filepath.Glob("migrations/*.sql")
	if len(files) != 17 || files[0] != "migrations/001_catalogue.sql" || files[1] != "migrations/002_checkout.sql" || files[2] != "migrations/003_one_hold_per_cart.sql" || files[3] != "migrations/004_admin.sql" || files[4] != "migrations/005_variants.sql" || files[5] != "migrations/006_collections.sql" || files[6] != "migrations/007_discounts.sql" || files[7] != "migrations/008_tax_rates.sql" || files[8] != "migrations/009_orders_v2.sql" || files[9] != "migrations/010_mail_texts.sql" || files[10] != "migrations/011_downloads.sql" || files[11] != "migrations/012_gift_cards.sql" || files[12] != "migrations/013_reminders.sql" || files[13] != "migrations/014_reports.sql" || files[14] != "migrations/015_feed_copy.sql" || files[15] != "migrations/016_events.sql" || files[16] != "migrations/017_accounts.sql" {
		t.Fatalf("migrations = %v, want 001_catalogue.sql, 002_checkout.sql, 003_one_hold_per_cart.sql, 004_admin.sql, 005_variants.sql, 006_collections.sql, 007_discounts.sql, 008_tax_rates.sql, 009_orders_v2.sql, 010_mail_texts.sql, 011_downloads.sql, 012_gift_cards.sql, 013_reminders.sql, 014_reports.sql, 015_feed_copy.sql, 016_events.sql and 017_accounts.sql", files)
	}
	text := migrationText(t)
	for _, want := range []string{
		"CREATE TABLE carts", "CREATE TABLE cart_lines", "CREATE TABLE stock",
		"CHECK (reserved >= 0 AND reserved <= on_hand)", "ON DELETE CASCADE",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}

func TestAccountsMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/017_accounts.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ADD COLUMN subject", "CREATE TABLE stripe_customers", "PRIMARY KEY (subject, live)"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("017_accounts.sql lacks %q", want)
		}
	}
}

func TestCheckoutTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/002_checkout.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"ALTER TABLE carts ADD COLUMN country",
		"CREATE TABLE orders", "CREATE TABLE order_lines", "CREATE TABLE zones",
		"CREATE TABLE pickup_locations", "CREATE TABLE withdrawals",
		"CREATE TABLE stripe_events", "CREATE TABLE mail_queue",
		"regions jsonb NOT NULL DEFAULT '[]'",
		"address_check boolean NOT NULL DEFAULT false",
		"region text NOT NULL DEFAULT ''",
		"dedupe text NOT NULL UNIQUE",
		"hold_state text NOT NULL", "hold_until timestamptz NOT NULL",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("002_checkout.sql lacks %q", want)
		}
	}
	if strings.Contains(text, "CREATE TABLE holds") {
		t.Error("a hold is its order: no holds table")
	}
}

// Only holds.go changes stock: one statement per reserve, release and sale. The product import
// (import_apply.go) is the one other writer: it sets a count once per imported variant.
func TestStockIsNeverWritten(t *testing.T) {
	write := regexp.MustCompile(`(?i)(insert\s+into|update|delete\s+from)\s+stock\b`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "holds.go" || f == "import_apply.go" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var code []string
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") {
				code = append(code, line)
			}
		}
		if write.MatchString(strings.Join(code, "\n")) {
			t.Errorf("%s writes to stock; only holds.go and import_apply.go may", f)
		}
	}
}

func TestAdminMigrationAdditive(t *testing.T) {
	raw, err := os.ReadFile("migrations/004_admin.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"ALTER TABLE stock ADD COLUMN tracked boolean NOT NULL DEFAULT true",
		"ALTER TABLE order_lines ADD COLUMN restocked integer NOT NULL DEFAULT 0",
		"CHECK (restocked >= 0 AND restocked <= qty)",
		"CREATE TABLE daily_runs", "PRIMARY KEY (job, day)",
		"CREATE INDEX withdrawals_order ON withdrawals (order_id)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("004_admin.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop", "rename", "alter column", "delete", "update", "truncate"} {
		if regexp.MustCompile(`\b` + no + `\b`).MatchString(body) {
			t.Errorf("004_admin.sql must stay additive: found %q", no)
		}
	}
}

func TestDiscountsMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/007_discounts.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE discounts", "CREATE TABLE discount_uses",
		"CREATE UNIQUE INDEX discounts_code ON discounts (lower(code)) WHERE code IS NOT NULL",
		"CREATE UNIQUE INDEX discount_uses_once ON discount_uses (discount_id, email_hash)",
		"ALTER TABLE carts ADD COLUMN discount_code", "ADD COLUMN coupon_state",
		"ALTER TABLE order_lines ADD COLUMN discount bigint",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("007_discounts.sql lacks %q", want)
		}
	}
	// holds.go stockRefused matches "stock" in a constraint error: no name may carry it.
	if strings.Contains(strings.ToLower(text), "stock") {
		t.Error("007_discounts.sql must not contain the word stock")
	}
	if strings.Contains(text, "uses <= max_uses") {
		t.Error("a late payment may exceed max_uses: no CHECK on uses")
	}
}

func TestTaxRatesMigrationAdditive(t *testing.T) {
	raw, err := os.ReadFile("migrations/008_tax_rates.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"CREATE TABLE tax_rates", "rate_bp", "shipping_taxed", "PRIMARY KEY (country, region, class)"} {
		if !strings.Contains(text, want) {
			t.Errorf("008_tax_rates.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop", "rename", "alter", "delete", "update", "truncate", "references", "variants"} {
		if regexp.MustCompile(`\b` + no + `\b`).MatchString(body) {
			t.Errorf("008_tax_rates.sql must only create tax_rates: found %q", no)
		}
	}
}

func TestVariantsMigrationAdditive(t *testing.T) {
	raw, err := os.ReadFile("migrations/005_variants.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE product_options", "CREATE TABLE variants", "CREATE TABLE stock_moves",
		"ALTER TABLE order_lines ADD COLUMN backordered boolean NOT NULL DEFAULT false",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("005_variants.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop", "rename", "alter column", "delete", "update", "truncate"} {
		if regexp.MustCompile(`\b` + no + `\b`).MatchString(body) {
			t.Errorf("005_variants.sql must stay additive: found %q", no)
		}
	}
}

func TestOrdersV2Tables(t *testing.T) {
	raw, err := os.ReadFile("migrations/009_orders_v2.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE fulfilments", "CREATE TABLE order_events", "CREATE TABLE refunds",
		"stripe_refund_id text UNIQUE", "ADD COLUMN tags jsonb", "jsonb_array_length(tags) <= 10",
		"orders_status_check", "partly_shipped",
		"CREATE INDEX orders_email_lower ON orders (lower(email) text_pattern_ops)",
		"CREATE INDEX orders_created ON orders (created_at)",
		"CREATE INDEX orders_intent ON orders (payment_intent) WHERE payment_intent IS NOT NULL AND payment_intent <> ''",
		"INSERT INTO refunds",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("009_orders_v2.sql lacks %q", want)
		}
	}
}

func TestMailTextsTable(t *testing.T) {
	raw, err := os.ReadFile("migrations/010_mail_texts.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE mail_texts", "name text PRIMARY KEY", "updated_at timestamptz",
		"CREATE TABLE mail_limits", "PRIMARY KEY (scope, hour)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("010_mail_texts.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop", "rename", "alter", "delete", "update", "truncate"} {
		if regexp.MustCompile(`\b` + no + `\b`).MatchString(body) {
			t.Errorf("010_mail_texts.sql must stay additive: found %q", no)
		}
	}
	if strings.Contains(body, "email") {
		t.Error("010_mail_texts.sql must not hold an address column")
	}
}

func TestDownloadsMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/011_downloads.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE downloads", "token_hash text NOT NULL UNIQUE", "counted_at timestamptz",
		"digital_consent_at", "'digital'", "cart_lines ADD COLUMN pwyw",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("011_downloads.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop table", "drop column", "token text", "create function", "create trigger", "create extension"} {
		if strings.Contains(body, no) {
			t.Errorf("011_downloads.sql must not contain %q", no)
		}
	}
}

func TestGiftCardsMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/012_gift_cards.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE gift_cards", "code_hash text UNIQUE", "CHECK (balance >= 0 AND balance <= initial)",
		"CREATE TABLE gift_card_moves", "CREATE TABLE gift_card_fails",
		"orders ADD COLUMN giftcard_total", "orders ADD COLUMN giftcard_id", "carts ADD COLUMN giftcard_id",
		"cart_lines ADD COLUMN gc_email", "cart_lines ADD COLUMN gc_message", "cart_lines ADD COLUMN gc_send_on",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("012_gift_cards.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop table", "drop column", "code text", "create function", "create trigger", "create extension"} {
		if strings.Contains(body, no) {
			t.Errorf("012_gift_cards.sql must not contain %q", no)
		}
	}
	if strings.Contains(body, "orders (id) on delete cascade") {
		t.Error("a gift card must outlive its order")
	}
}

func TestRemindersMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/013_reminders.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"CREATE TABLE reminders", "cart_id text NOT NULL UNIQUE REFERENCES carts (id) ON DELETE CASCADE",
		"CREATE TABLE stock_alerts", "UNIQUE (email_hash, product_id, variant_key)",
		"orders ADD COLUMN remind_consent_at timestamptz",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("013_reminders.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop table", "drop column", "token text", "create function", "create trigger", "create extension"} {
		if strings.Contains(body, no) {
			t.Errorf("013_reminders.sql must not contain %q", no)
		}
	}
}

func TestCollectionsMigrationAdditive(t *testing.T) {
	raw, err := os.ReadFile("migrations/006_collections.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"CREATE TABLE collections", "CREATE TABLE collection_members"} {
		if !strings.Contains(text, want) {
			t.Errorf("006_collections.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"drop", "rename", "alter column", "delete", "update", "truncate", "insert"} {
		if regexp.MustCompile(`\b` + no + `\b`).MatchString(body) {
			t.Errorf("006_collections.sql must stay additive: found %q", no)
		}
	}
}

func TestFeedCopyMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/015_feed_copy.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"CREATE TABLE feed_state", "CREATE TABLE feed_parts"} {
		if !strings.Contains(text, want) {
			t.Errorf("015_feed_copy.sql lacks %q", want)
		}
	}
	body := strings.ToLower(sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(text, ""), "''"))
	for _, no := range []string{"function", "trigger", "extension", "grant", "drop", "rename", "alter"} {
		if regexp.MustCompile(`\b` + no + `\b`).MatchString(body) {
			t.Errorf("015_feed_copy.sql must stay plain tables: found %q", no)
		}
	}
}
