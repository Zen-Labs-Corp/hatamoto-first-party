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

// migrationParts splits 001_setup.sql into its Up and Down text.
func migrationParts(t *testing.T) (up, down string) {
	t.Helper()
	return partsOf(t, "migrations/001_setup.sql")
}

// partsOf splits one migration file into its Up and Down text.
func partsOf(t *testing.T, file string) (up, down string) {
	t.Helper()
	text := readFile(t, file)
	i := strings.Index(text, "-- +goose Down")
	if !strings.HasPrefix(text, "-- +goose Up") || i < 0 {
		t.Fatal(file + " needs a goose Up and a goose Down section")
	}
	return text[:i], text[i:]
}

var setupTables = []string{"tb_services", "tb_areas", "tb_tables", "tb_combos", "tb_combo_tables", "tb_closures"}

func TestSetupTables(t *testing.T) {
	up, down := migrationParts(t)
	for _, tbl := range setupTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") {
			t.Errorf("Up does not create %s", tbl)
		}
		if !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Down does not drop %s", tbl)
		}
	}
	// A table is dropped before the tables it references.
	for _, pair := range [][2]string{
		{"tb_closures", "tb_services"}, {"tb_combo_tables", "tb_combos"},
		{"tb_combo_tables", "tb_tables"}, {"tb_tables", "tb_areas"},
	} {
		if strings.Index(down, "DROP TABLE "+pair[0]+";") > strings.Index(down, "DROP TABLE "+pair[1]+";") {
			t.Errorf("Down drops %s after %s", pair[0], pair[1])
		}
	}
}

// TestSetupConstraintNames pins the names the Go code matches in database
// errors.
func TestSetupConstraintNames(t *testing.T) {
	up, _ := migrationParts(t)
	for _, name := range []string{
		"tb_services_name_key", "tb_areas_name_key", "tb_areas_code_key", "tb_tables_label_key",
		"tb_tables_area_fk", "tb_combo_tables_combo_fk", "tb_combo_tables_table_fk", "tb_closures_service_fk",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
	if n := strings.Count(up, "ON DELETE CASCADE"); n != 1 || !strings.Contains(up, "tb_combo_tables_combo_fk REFERENCES tb_combos (id) ON DELETE CASCADE") {
		t.Errorf("ON DELETE CASCADE appears %d times, want once on tb_combo_tables_combo_fk", n)
	}
}

func TestMigrationNoSchemaName(t *testing.T) {
	text := migrationText(t)
	if strings.Contains(text, "plugin_table_booking") || strings.Contains(text, "$$") {
		t.Error("migration names the schema or uses $$")
	}
	for _, lit := range sqlLiteral.FindAllString(sqlLineComment.ReplaceAllString(text, ""), -1) {
		if strings.Contains(lit, ";") {
			t.Errorf("literal %s holds a semicolon", lit)
		}
	}
}

var engineTables = []string{"tb_meta", "tb_guests", "tb_holds", "tb_bookings", "tb_table_claims", "tb_slot_counts", "tb_mail_queue"}

// TestEngineTables: Up creates and Down drops the engine tables and the
// reference sequence, in reverse order.
func TestEngineTables(t *testing.T) {
	up, down := partsOf(t, "migrations/002_engine.sql")
	for _, tbl := range engineTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") {
			t.Errorf("Up does not create %s", tbl)
		}
		if !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Down does not drop %s", tbl)
		}
	}
	if !strings.Contains(up, "CREATE SEQUENCE tb_booking_ref_seq START 1000;") || !strings.Contains(down, "DROP SEQUENCE tb_booking_ref_seq;") {
		t.Error("the booking reference sequence is not created and dropped")
	}
	if !strings.Contains(down, "ALTER TABLE tb_services DROP COLUMN confirm_text;") {
		t.Error("Down keeps tb_services.confirm_text")
	}
	last := -1
	for i := len(engineTables) - 1; i >= 0; i-- {
		at := strings.Index(down, "DROP TABLE "+engineTables[i]+";")
		if at < last {
			t.Errorf("Down drops %s out of reverse order", engineTables[i])
		}
		last = at
	}
}

// TestEngineConstraintNames pins the names the Go code matches in database
// errors and the ones the tests rely on.
func TestEngineConstraintNames(t *testing.T) {
	up, _ := partsOf(t, "migrations/002_engine.sql")
	for _, name := range []string{
		"tb_holds_taken_chk", "tb_bookings_taken_chk", "tb_table_claims_pkey", "tb_slot_counts_pkey",
		"tb_bookings_manage_key", "tb_bookings_ics_key", "tb_guests_email_key", "tb_mail_queue_kind_chk",
		"tb_services_confirm_chk", "tb_slot_counts_nonneg_chk", "tb_bookings_ref_key",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
}

// TestEngineMigrationWords: the engine tables are shared with other kits, so
// no word of one business type may appear, comments included.
func TestEngineMigrationWords(t *testing.T) {
	raw := readFile(t, "migrations/002_engine.sql")
	if m := regexp.MustCompile(`(?i)restaurants?|diners?|dish(es)?|reservation_tables?`).FindString(raw); m != "" {
		t.Errorf("002_engine.sql holds the word %q", m)
	}
}

var paymentTables = []string{"tb_payment_rules", "tb_experiences", "tb_payments", "tb_stripe_events"}

// TestPaymentsConstraintNames pins the names the Go code matches in database
// errors and the ones the tests rely on.
func TestPaymentsConstraintNames(t *testing.T) {
	up, down := partsOf(t, "migrations/003_payments.sql")
	for _, tbl := range paymentTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") || !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("%s is not created in Up and dropped in Down", tbl)
		}
	}
	for _, name := range []string{
		"tb_payment_rules_name_chk", "tb_payment_rules_priority_chk", "tb_payment_rules_service_fk",
		"tb_payment_rules_kind_chk", "tb_payment_rules_amount_chk", "tb_payment_rules_cancel_chk",
		"tb_payment_rules_party_chk", "tb_payment_rules_days_chk",
		"tb_experiences_code_key", "tb_experiences_code_chk", "tb_experiences_service_fk",
		"tb_experiences_area_fk", "tb_experiences_times_chk",
		"tb_payments_booking_fk", "tb_payments_kind_chk", "tb_payments_status_chk", "tb_payments_session_key",
		"tb_payments_booking_idx", "tb_payments_intent_idx", "tb_payments_status_idx", "tb_payments_fee_once",
		"tb_stripe_events_id_chk", "tb_stripe_events_received_idx",
		"tb_bookings_pay_kind_chk", "tb_bookings_customer_chk", "tb_bookings_pm_chk",
		"tb_bookings_status_chk", "tb_mail_queue_kind_chk",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks %s", name)
		}
	}
	if strings.Contains(up, "ON DELETE") {
		t.Error("payment rows must not cascade from bookings")
	}
	for _, kind := range []string{"'pay_link'", "'refund'", "'lost'", "'no_show'"} {
		if !strings.Contains(up, kind) {
			t.Errorf("Up lacks %s", kind)
		}
	}
	// Down puts the engine lists back.
	if !strings.Contains(down, "('held', 'confirmed', 'cancelled', 'expired')") ||
		!strings.Contains(down, "('confirm', 'change', 'cancel', 'reminder', 'owner')") {
		t.Error("Down does not restore the engine CHECK lists")
	}
	// The engine already holds these booking columns: never add them again.
	for _, col := range []string{"name", "email", "phone", "occasion", "diet_sealed", "token_sealed", "confirm_ticked", "guest_id", "cancelled_at", "confirmed_at"} {
		if strings.Contains(up, "ADD COLUMN "+col+" ") {
			t.Errorf("Up adds the engine column %s", col)
		}
	}
}

var (
	stripeColumn = regexp.MustCompile(`(?m)^\s+(stripe_[a-z_]+) text`)
	cardWord     = regexp.MustCompile(`(?i)card|number|cvc|exp_|last4|brand`)
)

// TestPaymentsOnlyStripeIDs: every Stripe column is checked against an id
// shape and no column is named like card data.
func TestPaymentsOnlyStripeIDs(t *testing.T) {
	up, _ := partsOf(t, "migrations/003_payments.sql")
	idShape := regexp.MustCompile(`~ '\^(cs|pi|seti|re|cus|pm|evt)_`)
	cols := 0
	for _, line := range strings.Split(up, "\n") {
		if m := stripeColumn.FindStringSubmatch(line); m != nil {
			cols++
			if !idShape.MatchString(line) {
				t.Errorf("%s has no Stripe id CHECK", m[1])
			}
		}
	}
	for _, line := range strings.Split(up, "\n") {
		if strings.Contains(line, "ADD COLUMN stripe_") {
			cols++
			if !idShape.MatchString(line) {
				t.Errorf("no Stripe id CHECK: %s", line)
			}
		}
	}
	if cols != 6 {
		t.Errorf("found %d Stripe id columns, want 6", cols)
	}
	body := sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(up, ""), "''")
	colName := regexp.MustCompile(`(?m)^\s+([a-z_0-9]+) (?:text|bigint|integer|boolean|smallint|date|timestamptz|bigserial)|ADD COLUMN ([a-z_0-9]+) `)
	for _, m := range colName.FindAllStringSubmatch(body, -1) {
		if n := m[1] + m[2]; cardWord.MatchString(n) {
			t.Errorf("column %s is named like card data", n)
		}
	}
}

// TestPaymentsMigrationWords: no word of one business type, comments included.
func TestPaymentsMigrationWords(t *testing.T) {
	raw := readFile(t, "migrations/003_payments.sql")
	if m := regexp.MustCompile(`(?i)restaurants?|diners?|dish(es)?|reservation_tables?`).FindString(raw); m != "" {
		t.Errorf("003_payments.sql holds the word %q", m)
	}
	if strings.Contains(raw, "$$") || strings.Contains(raw, "plugin_table_booking") {
		t.Error("003_payments.sql names the schema or uses $$")
	}
}

var spaceTables = []string{"tb_enquiries", "tb_area_holds"}

// TestSpacesConstraintNames pins the names the Go code matches in database
// errors and the ones the tests rely on.
func TestSpacesConstraintNames(t *testing.T) {
	up, down := partsOf(t, "migrations/004_spaces.sql")
	for _, name := range []string{
		"tb_enquiries_status_chk", "tb_enquiries_time_chk", "tb_enquiries_party_chk", "tb_enquiries_replies_chk",
		"tb_enquiries_deposit_chk", "tb_enquiries_currency_chk", "tb_enquiries_space_slug_chk",
		"tb_enquiries_space_name_chk", "tb_enquiries_area_code_chk", "tb_enquiries_occasion_chk",
		"tb_enquiries_budget_chk", "tb_enquiries_name_chk", "tb_enquiries_email_chk", "tb_enquiries_phone_chk",
		"tb_enquiries_notes_chk", "tb_enquiries_status_idx", "tb_enquiries_email_idx", "tb_enquiries_created_idx",
		"tb_area_holds_enquiry_fk", "tb_area_holds_area_fk", "tb_area_holds_scope_chk", "tb_area_holds_enquiry_key",
		"tb_area_holds_day_idx", "tb_payments_enquiry_fk", "tb_payments_owner_chk", "tb_payments_enquiry_kind_chk",
		"tb_payments_kind_chk", "tb_payments_enquiry_idx",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
	for _, tbl := range spaceTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") || !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Up or Down does not create or drop %s", tbl)
		}
	}
	if strings.Index(down, "DROP TABLE tb_area_holds;") > strings.Index(down, "DROP TABLE tb_enquiries;") {
		t.Error("Down drops tb_enquiries before tb_area_holds")
	}
	if !strings.Contains(up, "'fee', 'enquiry'))") || !strings.Contains(down, "kind IN ('deposit', 'prepaid', 'guarantee', 'fee'))") {
		t.Error("the payments kind list is not extended in Up and restored in Down")
	}
	if strings.Contains(up, "tb_payments_enquiry_fk REFERENCES tb_enquiries (id) ON DELETE") {
		t.Error("tb_payments.enquiry_id must not cascade: money rows outlive retention")
	}
}

// TestSpacesMigrationWords: no word of one business type, comments included.
func TestSpacesMigrationWords(t *testing.T) {
	raw := readFile(t, "migrations/004_spaces.sql")
	if m := regexp.MustCompile(`(?i)restaurants?|diners?|dish(es)?|dining|reservation_tables?`).FindString(raw); m != "" {
		t.Errorf("004_spaces.sql holds the word %q", m)
	}
	if strings.Contains(raw, "$$") || strings.Contains(raw, "plugin_table_booking") {
		t.Error("004_spaces.sql names the schema or uses $$")
	}
}

var giftTables = []string{"tb_gift_cards", "tb_gift_ledger"}

// TestGiftTables: Up creates and Down drops both tables and the two booking
// columns, the ledger before the cards.
func TestGiftTables(t *testing.T) {
	up, down := partsOf(t, "migrations/005_giftcards.sql")
	for _, tbl := range giftTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") || !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Up or Down does not create or drop %s", tbl)
		}
	}
	if strings.Index(down, "DROP TABLE tb_gift_ledger;") > strings.Index(down, "DROP TABLE tb_gift_cards;") {
		t.Error("Down drops tb_gift_cards before tb_gift_ledger")
	}
	for _, col := range []string{"gift_card_id", "gift_cents"} {
		if !strings.Contains(up, "ALTER TABLE tb_bookings ADD COLUMN "+col+" ") || !strings.Contains(down, "ALTER TABLE tb_bookings DROP COLUMN "+col+";") {
			t.Errorf("Up or Down does not add or drop tb_bookings.%s", col)
		}
	}
	for _, name := range []string{"tb_mail_queue_kind_chk", "tb_bookings_status_chk"} {
		if strings.Contains(up, name) {
			t.Errorf("005 touches %s", name)
		}
	}
}

// TestGiftConstraintNames pins the names the Go code matches in database
// errors and the ones the tests rely on.
func TestGiftConstraintNames(t *testing.T) {
	up, _ := partsOf(t, "migrations/005_giftcards.sql")
	for _, name := range []string{
		"tb_gift_cards_kind_chk", "tb_gift_cards_state_chk", "tb_gift_cards_source_chk", "tb_gift_cards_currency_chk",
		"tb_gift_cards_amount_chk", "tb_gift_cards_balance_chk", "tb_gift_cards_uses_chk", "tb_gift_cards_experience_chk",
		"tb_gift_cards_party_chk", "tb_gift_cards_prefix_chk", "tb_gift_cards_tail_chk", "tb_gift_cards_code_key",
		"tb_gift_cards_token_key", "tb_gift_cards_session_key", "tb_gift_cards_session_chk", "tb_gift_cards_intent_chk",
		"tb_gift_cards_checkout_chk", "tb_gift_cards_shape_chk", "tb_gift_cards_send_idx", "tb_gift_cards_state_idx",
		"tb_gift_ledger_card_fk", "tb_gift_ledger_kind_chk", "tb_gift_ledger_role_chk", "tb_gift_ledger_card_idx",
		"tb_gift_ledger_booking_once", "tb_bookings_gift_chk",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
	if !strings.Contains(up, "ON DELETE CASCADE") {
		t.Error("the ledger does not cascade with its card")
	}
	if strings.Contains(up, "gift_card_id bigint NULL REFERENCES") {
		t.Error("tb_bookings.gift_card_id must not be a foreign key")
	}
}

// TestGiftMigrationWords: no word of one business type, comments included.
func TestGiftMigrationWords(t *testing.T) {
	raw := readFile(t, "migrations/005_giftcards.sql")
	if m := regexp.MustCompile(`(?i)restaurants?|diners?|dish(es)?|dining|reservation_tables?`).FindString(raw); m != "" {
		t.Errorf("005_giftcards.sql holds the word %q", m)
	}
	if strings.Contains(raw, "$$") || strings.Contains(raw, "plugin_table_booking") {
		t.Error("005_giftcards.sql names the schema or uses $$")
	}
}

// TestGiftNoPlainSecrets: the only code and token columns are hashes, the
// plain tail and the sealed pair.
func TestGiftNoPlainSecrets(t *testing.T) {
	up, _ := partsOf(t, "migrations/005_giftcards.sql")
	col := regexp.MustCompile(`(?m)^\s+([a-z_]+) (?:text|bigint|smallint|boolean|timestamptz)\b`)
	for _, m := range col.FindAllStringSubmatch(up, -1) {
		name := m[1]
		if !strings.Contains(name, "code") && !strings.Contains(name, "token") && !strings.Contains(name, "secret") {
			continue
		}
		switch name {
		case "code_hash", "token_hash", "code_tail", "secret_sealed", "experience_code":
		default:
			t.Errorf("column %s may hold a plain secret", name)
		}
	}
}

var deskTables = []string{"tb_table_blocks"}

// TestDeskConstraintNames pins the names the Go code matches in database
// errors and the ones the tests rely on.
func TestDeskConstraintNames(t *testing.T) {
	up, down := partsOf(t, "migrations/006_desk.sql")
	for _, name := range []string{
		"tb_bookings_source_chk", "tb_bookings_staff_note_chk", "tb_bookings_status_chk", "tb_bookings_ends_idx",
		"tb_table_blocks_table_fk", "tb_table_blocks_reason_chk", "tb_table_blocks_span_chk", "tb_table_blocks_at_idx",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
	for _, tbl := range deskTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") || !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Up or Down does not create or drop %s", tbl)
		}
	}
	for _, col := range []string{"source", "seated_at", "left_at", "staff_note", "anonymised_at"} {
		if !strings.Contains(up, "ADD COLUMN "+col+" ") || !strings.Contains(down, "DROP COLUMN "+col+";") {
			t.Errorf("tb_bookings.%s is not added in Up and dropped in Down", col)
		}
	}
	if !strings.Contains(up, "'no_show', 'seated', 'left'))") || !strings.Contains(down, "'expired', 'no_show'))") {
		t.Error("the status list is not extended in Up and restored in Down")
	}
	for _, kept := range []string{"tb_enquiries", "tb_area_holds", "tb_gift_", "gift_card_id", "gift_cents"} {
		if strings.Contains(up, kept) || strings.Contains(down, kept) {
			t.Errorf("006 touches %s", kept)
		}
	}
}

// TestDeskMigrationWords: no word of one business type, comments included.
func TestDeskMigrationWords(t *testing.T) {
	raw := readFile(t, "migrations/006_desk.sql")
	if m := regexp.MustCompile(`(?i)restaurants?|diners?|dish(es)?|dining|reservation_tables?`).FindString(raw); m != "" {
		t.Errorf("006_desk.sql holds the word %q", m)
	}
	if strings.Contains(raw, "$$") || strings.Contains(raw, "plugin_table_booking") {
		t.Error("006_desk.sql names the schema or uses $$")
	}
}

// TestPartyOptionsMigration pins the column of the guests per price option.
func TestPartyOptionsMigration(t *testing.T) {
	up, down := partsOf(t, "migrations/007_party_options.sql")
	if !strings.Contains(up, "ADD COLUMN party_options ") || !strings.Contains(up, "tb_bookings_party_options_chk") {
		t.Error("Up does not add party_options with its named check")
	}
	if !strings.Contains(down, "DROP COLUMN party_options;") {
		t.Error("Down does not drop party_options")
	}
	for _, kept := range []string{"tb_gift_", "tb_payments", "price_option"} {
		if strings.Contains(up, kept) || strings.Contains(down, kept) {
			t.Errorf("007 touches %s", kept)
		}
	}
	raw := readFile(t, "migrations/007_party_options.sql")
	if strings.Contains(raw, "$$") || strings.Contains(raw, "plugin_table_booking") {
		t.Error("007_party_options.sql names the schema or uses $$")
	}
}
