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
	for _, tbl := range slices.Concat(setupTables, engineTables, paymentTables) {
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
	want := int64(len(setupTables) + len(engineTables) + len(paymentTables))
	if n := tableCount(t, e); n != want {
		t.Fatalf("%d tb_ tables after the second Up, want %d", n, want)
	}
	if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = 'tb_services' AND column_name = 'confirm_text'`, e.schema); n != 1 {
		t.Errorf("tb_services.confirm_text columns after Down and Up = %d, want 1", n)
	}
	for _, tbl := range slices.Concat(setupTables, engineTables, paymentTables) {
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

func TestPGFakeHostReachesSchema(t *testing.T) {
	openPG(t)
	var got struct{ N int }
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM tb_areas))`, &got); err != nil || got.N != 0 {
		t.Fatalf("dbJSON through the fake host = %+v, %v", got, err)
	}
}
