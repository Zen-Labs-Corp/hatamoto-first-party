package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

var gooseDown = regexp.MustCompile(`(?s)-- \+goose Down(.*)$`)

// migrateDown runs the Down part of every migration in reverse file order,
// one statement at a time, as goose would.
func (e *pgEnvT) migrateDown(t *testing.T) {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	ctx := context.Background()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m := gooseDown.FindSubmatch(raw)
		if m == nil {
			t.Fatalf("%s: no goose Down section", f)
		}
		body := sqlLineComment.ReplaceAllString(string(m[1]), "")
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
			t.Fatal(err)
		}
		for _, stmt := range strings.Split(body, ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := tx.Exec(ctx, stmt); err != nil {
				_ = tx.Rollback(ctx)
				t.Fatalf("%s: %v: %.80q", f, err, stmt)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// tableCount counts the tb_ tables in the test schema.
func tableCount(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name LIKE 'tb\_%'`, e.schema)
}

func TestPGMigrationsApply(t *testing.T) {
	e := openPG(t)
	for _, tbl := range slices.Concat(setupTables, engineTables, paymentTables, spaceTables, giftTables, deskTables) {
		n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl)
		if n != 1 {
			t.Errorf("table %s missing in schema %s", tbl, e.schema)
		}
	}
}

func TestPGMigrationsDownUp(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus)
		VALUES ('Dinner', '{1,2,3}', '18:00', '21:00', 90, 105, 120, 150)`)
	seed(t, e, `INSERT INTO tb_areas (name, code) VALUES ('Terrace', 'terrace')`)
	seed(t, e, `INSERT INTO tb_tables (label, area_id, min_seats, max_seats) SELECT 'T1', id, 1, 4 FROM tb_areas`)
	e.migrateDown(t)
	if n := tableCount(t, e); n != 0 {
		t.Fatalf("%d tb_ tables left after Down", n)
	}
	e.migrate(t)
	want := int64(len(setupTables) + len(engineTables) + len(paymentTables) + len(spaceTables) + len(giftTables) + len(deskTables))
	if n := tableCount(t, e); n != want {
		t.Fatalf("%d tb_ tables after the second Up, want %d", n, want)
	}
	if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = 'tb_services' AND column_name = 'confirm_text'`, e.schema); n != 1 {
		t.Errorf("tb_services.confirm_text columns after Down and Up = %d, want 1", n)
	}
	for _, tbl := range slices.Concat(setupTables, engineTables, paymentTables, spaceTables, giftTables, deskTables) {
		if n := count(t, e, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Errorf("%s holds %d rows after Down and Up", tbl, n)
		}
	}
}

// tryExec runs one statement in the test schema and returns its error.
func tryExec(e *pgEnvT, sql string, args ...any) error {
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const seedBookingSQL = `INSERT INTO tb_bookings (status, service_id, service_name, starts_at, ends_at, party, slots, manage_hash, ics_hash)
	VALUES ('confirmed', 1, 'Dinner', now(), now() + interval '2 hours', 2, '{}', 'm1', 'i1')`

// TestPaymentsIDChecksPG: every Stripe column accepts only its own id shape.
func TestPaymentsIDChecksPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, seedBookingSQL)
	const ins = `INSERT INTO tb_payments (booking_id, kind, %s, currency, status) SELECT id, 'deposit', $1, 'EUR', 'pending' FROM tb_bookings`
	for col, c := range map[string]struct{ good, bad string }{
		"stripe_session_id":      {"cs_test_a1B2", "pi_test123"},
		"stripe_intent_id":       {"pi_test123", "ch_x"},
		"stripe_setup_intent_id": {"seti_test123", "pi_test123"},
		"stripe_refund_id":       {"re_test123", "py_x"},
	} {
		q := strings.Replace(ins, "%s", col, 1)
		if err := tryExec(e, q, c.bad); err == nil {
			t.Errorf("%s accepted %q", col, c.bad)
		}
		if err := tryExec(e, q, c.good); err != nil {
			t.Errorf("%s refused %q: %v", col, c.good, err)
		}
	}
	for col, bad := range map[string]string{"stripe_customer_id": "pi_x", "stripe_payment_method_id": "cus_x"} {
		if err := tryExec(e, `UPDATE tb_bookings SET `+col+` = $1`, bad); err == nil {
			t.Errorf("tb_bookings.%s accepted %q", col, bad)
		}
	}
	if err := tryExec(e, `UPDATE tb_bookings SET stripe_customer_id = 'cus_test1', stripe_payment_method_id = 'pm_test1'`); err != nil {
		t.Errorf("good customer and method refused: %v", err)
	}
	if err := tryExec(e, `INSERT INTO tb_stripe_events (event_id, type) VALUES ('ev_x', 'a')`); err == nil {
		t.Error("tb_stripe_events accepted ev_x")
	}
	if err := tryExec(e, `INSERT INTO tb_stripe_events (event_id, type) VALUES ('evt_test1', 'a')`); err != nil {
		t.Errorf("evt_test1 refused: %v", err)
	}
	if err := tryExec(e, `INSERT INTO tb_payments (booking_id, kind, checkout_url, currency, status) SELECT id, 'fee', 'https://example.com/x', 'EUR', 'pending' FROM tb_bookings`); err == nil {
		t.Error("tb_payments accepted a checkout url off the Stripe host")
	}
}

// TestStatusCheckHasNoShowPG: no_show is a booking status, pay_link a mail kind,
// and the fee row is claimed once.
func TestStatusCheckHasNoShowPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, seedBookingSQL)
	if err := tryExec(e, `UPDATE tb_bookings SET status = 'no_show'`); err != nil {
		t.Errorf("no_show refused: %v", err)
	}
	if err := tryExec(e, `UPDATE tb_bookings SET status = 'gone'`); err == nil {
		t.Error("an unknown status was accepted")
	}
	for _, k := range []string{"pay_link", "refund", "lost"} {
		if err := tryExec(e, `INSERT INTO tb_mail_queue (kind, booking_id) VALUES ($1, 1)`, k); err != nil {
			t.Errorf("mail kind %s refused: %v", k, err)
		}
	}
	const fee = `INSERT INTO tb_payments (booking_id, kind, currency, status) SELECT id, 'fee', 'EUR', 'pending' FROM tb_bookings`
	seed(t, e, fee)
	if err := tryExec(e, fee); err == nil {
		t.Error("a second live fee row was accepted")
	}
	seed(t, e, `UPDATE tb_payments SET status = 'failed'`)
	if err := tryExec(e, fee); err != nil {
		t.Errorf("a new fee row after a failed one was refused: %v", err)
	}
	// Money rows outlive the booking: no cascade.
	if err := tryExec(e, `DELETE FROM tb_bookings`); err == nil {
		t.Error("a booking with payment rows was deleted")
	}
}

// TestStatusCheckHasSeatedLeftPG: seated and left are booking statuses, the
// source list is closed and a block cannot span more than a day.
func TestStatusCheckHasSeatedLeftPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, seedBookingSQL)
	for _, st := range []string{"seated", "left"} {
		if err := tryExec(e, `UPDATE tb_bookings SET status = $1`, st); err != nil {
			t.Errorf("%s refused: %v", st, err)
		}
	}
	if err := tryExec(e, `UPDATE tb_bookings SET status = 'gone'`); err == nil {
		t.Error("an unknown status was accepted")
	}
	for _, src := range []string{"online", "phone", "walk_in"} {
		if err := tryExec(e, `UPDATE tb_bookings SET source = $1`, src); err != nil {
			t.Errorf("source %s refused: %v", src, err)
		}
	}
	if err := tryExec(e, `UPDATE tb_bookings SET source = 'fax'`); err == nil {
		t.Error("an unknown source was accepted")
	}
	if err := tryExec(e, `UPDATE tb_bookings SET staff_note = repeat('x', 301)`); err == nil {
		t.Error("a staff note over 300 characters was accepted")
	}
	seed(t, e, `INSERT INTO tb_areas (name, code) VALUES ('Terrace', 'terrace')`)
	seed(t, e, `INSERT INTO tb_tables (label, area_id, min_seats, max_seats) SELECT 'T1', id, 1, 4 FROM tb_areas`)
	const block = `INSERT INTO tb_table_blocks (table_id, starts_at, ends_at, reason) SELECT id, now(), now() + $1::interval, 'Repair' FROM tb_tables`
	if err := tryExec(e, block, "2 hours"); err != nil {
		t.Errorf("a two hour block refused: %v", err)
	}
	if err := tryExec(e, block, "25 hours"); err == nil {
		t.Error("a block over 24 hours was accepted")
	}
	if err := tryExec(e, block, "0 hours"); err == nil {
		t.Error("an empty block was accepted")
	}
}

func TestPGFakeHostReachesSchema(t *testing.T) {
	openPG(t)
	var got struct{ N int }
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM tb_areas))`, &got); err != nil || got.N != 0 {
		t.Fatalf("dbJSON through the fake host = %+v, %v", got, err)
	}
}

const seedEnquirySQL = `INSERT INTO tb_enquiries (day, party, name, email) VALUES (current_date + 30, 12, 'Ada', 'ada@example.com')`

// TestEnquiryChecksPG: the status list, the time shape and the replies cap.
func TestEnquiryChecksPG(t *testing.T) {
	e := openPG(t)
	if err := tryExec(e, seedEnquirySQL); err != nil {
		t.Fatalf("good enquiry refused: %v", err)
	}
	for name, q := range map[string]string{
		"status open":    `UPDATE tb_enquiries SET status = 'open'`,
		"time 24:00":     `UPDATE tb_enquiries SET at_time = '24:00'`,
		"party 0":        `UPDATE tb_enquiries SET party = 0`,
		"replies cap":    `UPDATE tb_enquiries SET replies = (SELECT jsonb_agg(i) FROM generate_series(1, 21) i)`,
		"replies object": `UPDATE tb_enquiries SET replies = '{}'`,
		"deposit 49":     `UPDATE tb_enquiries SET deposit_cents = 49`,
	} {
		if err := tryExec(e, q); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for name, q := range map[string]string{
		"time 19:30":  `UPDATE tb_enquiries SET at_time = '19:30'`,
		"replies 20":  `UPDATE tb_enquiries SET replies = (SELECT jsonb_agg(i) FROM generate_series(1, 20) i)`,
		"deposit 50":  `UPDATE tb_enquiries SET deposit_cents = 50`,
		"status lost": `UPDATE tb_enquiries SET status = 'lost'`,
	} {
		if err := tryExec(e, q); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
}

// TestAreaHoldScopePG: a hold names an area or every area, once per enquiry.
func TestAreaHoldScopePG(t *testing.T) {
	e := openPG(t)
	seed(t, e, seedEnquirySQL)
	seed(t, e, `INSERT INTO tb_areas (name, code) VALUES ('Cellar', 'cellar')`)
	if err := tryExec(e, `INSERT INTO tb_area_holds (enquiry_id, day) SELECT id, day FROM tb_enquiries`); err == nil {
		t.Error("a hold without area and without all_areas was accepted")
	}
	seed(t, e, `INSERT INTO tb_area_holds (enquiry_id, day, area_id) SELECT e.id, e.day, a.id FROM tb_enquiries e, tb_areas a`)
	if err := tryExec(e, `INSERT INTO tb_area_holds (enquiry_id, day, all_areas) SELECT id, day, true FROM tb_enquiries`); err == nil {
		t.Error("a second hold for the same enquiry was accepted")
	}
	seed(t, e, `DELETE FROM tb_areas`)
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds`); n != 0 {
		t.Errorf("%d holds left after the area was deleted", n)
	}
}

// TestPaymentsOwnerPG: a payment row belongs to one booking or one enquiry,
// and kind enquiry goes with an enquiry id.
func TestPaymentsOwnerPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, seedBookingSQL)
	seed(t, e, seedEnquirySQL)
	const base = `INSERT INTO tb_payments (booking_id, enquiry_id, kind, currency, status) SELECT %s, 'EUR', 'pending' FROM tb_bookings, tb_enquiries`
	for name, c := range map[string]struct {
		cols string
		ok   bool
	}{
		"both owners":             {"tb_bookings.id, tb_enquiries.id, 'deposit'", false},
		"no owner":                {"NULL, NULL, 'deposit'", false},
		"enquiry kind no enquiry": {"tb_bookings.id, NULL, 'enquiry'", false},
		"deposit with enquiry":    {"NULL, tb_enquiries.id, 'deposit'", false},
		"enquiry row":             {"NULL, tb_enquiries.id, 'enquiry'", true},
		"booking row":             {"tb_bookings.id, NULL, 'deposit'", true},
	} {
		err := tryExec(e, strings.Replace(base, "%s", c.cols, 1))
		if c.ok && err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// seedGiftCard inserts an active card valid for a year and returns its id: a
// money card holding cents, or an experience card for two sold at cents.
// The hashes are made up, tests that need a real code build their own row.
func seedGiftCard(t *testing.T, e *pgEnvT, kind string, cents int64) int64 {
	t.Helper()
	code, party, uses, balance := "NULL", 0, 0, cents
	if kind == "experience" {
		code, party, uses, balance = "'tasting'", 2, 1, 0
	}
	seed(t, e, `INSERT INTO tb_gift_cards (kind, state, currency, amount_cents, balance_cents, uses_left, experience_code, party, prefix, code_tail, code_hash, token_hash, send_at, valid_until)
		VALUES ($1, 'active', 'EUR', $2, $3, $4, `+code+`, $5, 'GC', 'ABCD', md5(random()::text), md5(random()::text), now(), now() + interval '1 year')`, kind, cents, balance, uses, party)
	var id int64
	if err := dbJSON(`SELECT to_jsonb(max(id)) FROM tb_gift_cards`, &id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestGiftBalanceCheckPG: a balance below zero is refused by the named
// constraint, the backstop behind the guarded UPDATEs.
func TestGiftBalanceCheckPG(t *testing.T) {
	e := openPG(t)
	seedGiftCard(t, e, "money", 5000)
	err := tryExec(e, `UPDATE tb_gift_cards SET balance_cents = -1`)
	if err == nil || !strings.Contains(err.Error(), "tb_gift_cards_balance_chk") {
		t.Fatalf("balance -1: err = %v, want tb_gift_cards_balance_chk", err)
	}
}

// TestGiftLedgerCascadePG: deleting a card deletes its ledger lines.
func TestGiftLedgerCascadePG(t *testing.T) {
	e := openPG(t)
	id := seedGiftCard(t, e, "money", 5000)
	seed(t, e, `INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, balance_after, by_role) VALUES ($1, 'issue', 5000, 5000, 'system')`, id)
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger`); n != 1 {
		t.Fatalf("ledger lines = %d, want 1", n)
	}
	seed(t, e, `DELETE FROM tb_gift_cards WHERE id = $1`, id)
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger`); n != 0 {
		t.Errorf("ledger lines after the card is deleted = %d, want 0", n)
	}
}

// TestGiftBookingOncePG: one debit and one restore per booking and card kind.
func TestGiftBookingOncePG(t *testing.T) {
	e := openPG(t)
	id := seedGiftCard(t, e, "money", 5000)
	line := `INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, balance_after, booking_id, by_role) VALUES ($1, $2, -100, 4900, 7, 'guest')`
	seed(t, e, line, id, "redeem")
	if err := tryExec(e, line, id, "redeem"); err == nil || !strings.Contains(err.Error(), "tb_gift_ledger_booking_once") {
		t.Errorf("second redeem line for one booking: err = %v", err)
	}
	seed(t, e, line, id, "restore")
}
