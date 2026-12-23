package main

import (
	"testing"
	"time"
)

// retainClient seeds a client last seen at seen, with one booking at start
// carrying a name, a manage secret and Stripe ids, a note and a test record.
func retainClient(t *testing.T, e *pgEnvT, name, seen, start, status string) (client, booking int64) {
	t.Helper()
	seed(t, e, `INSERT INTO sbk_clients (name, email, last_visit_at, created_at) VALUES ($1, $1 || '@example.test', $2::timestamptz, $2::timestamptz)`, name, seen)
	client = count(t, e, `SELECT id FROM sbk_clients WHERE name = $1`, name)
	seed(t, e, `INSERT INTO sbk_bookings (ref, client_id, staff_id, status, starts_at, ends_at, source, total_cents, paid_cents, guest_name, secret,
        stripe_customer_id, stripe_payment_method_id)
      VALUES ('R' || lpad(($1::bigint)::text, 7, '0'), $1::bigint, 1, $3, $2::timestamptz, $2::timestamptz + interval '1 hour', 'phone', 4500, 4500, $4,
        md5($4), 'cus_x1', 'pm_x1')`, client, start, status, name)
	booking = count(t, e, `SELECT id FROM sbk_bookings WHERE client_id = $1`, client)
	seed(t, e, `INSERT INTO sbk_client_notes (client_id, body_sealed, by_role) VALUES ($1, 'fake-seal:aa', 'owner')`, client)
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result) VALUES ($1, 'cut', $2::date, 'pass')`, client, start[:10])
	return client, booking
}

func retain(t *testing.T) {
	t.Helper()
	if err := deskRetention(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
}

func TestRetentionDeletesClientKeepsBookings(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	client, booking := retainClient(t, e, "old", "2024-06-01T10:00:00Z", "2024-06-01T10:00:00Z", "done")
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE id = $1`, client); n != 0 {
		t.Error("the client is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_client_notes`) + count(t, e, `SELECT count(*) FROM sbk_test_records`); n != 0 {
		t.Errorf("%d notes and test records left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND client_id IS NULL AND guest_name = '' AND secret IS NULL
      AND stripe_customer_id IS NULL AND stripe_payment_method_id IS NULL AND status = 'done' AND total_cents = 4500 AND paid_cents = 4500
      AND starts_at = '2024-06-01T10:00:00Z'`, booking); n != 1 {
		t.Error("the booking is not anonymised with its times, status and money kept")
	}
}

func TestRetentionKeepsClientWithFutureBooking(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	// Last seen long ago, but booked ahead.
	client, _ := retainClient(t, e, "ahead", "2024-06-01T10:00:00Z", "2027-03-01T10:00:00Z", "confirmed")
	// Last seen long ago, with a booking inside the retention window.
	other, _ := retainClient(t, e, "window", "2024-06-01T10:00:00Z", "2025-02-01T10:00:00Z", "confirmed")
	retain(t)
	for _, c := range []int64{client, other} {
		if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE id = $1`, c); n != 1 {
			t.Errorf("client %d was deleted", c)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_client_notes`); n != 2 {
		t.Error("notes of kept clients were deleted")
	}
}

// A visit that was never marked done stays confirmed for good; it must not
// keep the client past the retention window.
func TestRetentionDeletesClientWithOldUnmarkedBooking(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	client, booking := retainClient(t, e, "unmarked", "2024-06-01T10:00:00Z", "2024-06-01T10:00:00Z", "confirmed")
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE id = $1`, client); n != 0 {
		t.Error("the client with an old confirmed booking is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND client_id IS NULL AND guest_name = '' AND secret IS NULL
      AND stripe_customer_id IS NULL AND status = 'confirmed'`, booking); n != 1 {
		t.Error("the booking is not anonymised")
	}
}

func TestRetentionKeepsRecentClient(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	retainClient(t, e, "recent", "2026-11-01T10:00:00Z", "2026-11-01T10:00:00Z", "done")
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients`); n != 1 {
		t.Error("a recent client was deleted")
	}
	// A client who never visited counts from the day they were created.
	seed(t, e, `INSERT INTO sbk_clients (name, created_at) VALUES ('never', '2024-01-01T00:00:00Z')`)
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE name = 'never'`); n != 0 {
		t.Error("a client who never came was kept past the cut")
	}
}

func TestRetentionTestsByCreatedAt(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	e.settings = `{"retention_client_months":120,"retention_test_months":12}`
	seed(t, e, `INSERT INTO sbk_clients (name) VALUES ('keeper')`)
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result, created_at) VALUES
      (1, 'cut', '2025-12-01', 'pass', '2025-12-31T00:00:00Z'), (1, 'cut', '2025-06-01', 'pass', '2026-01-02T00:00:00Z')`)
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_test_records WHERE created_at = '2026-01-02T00:00:00Z'`); n != 1 {
		t.Error("the newer record was deleted (the cut is 2026-01-01 12:00 by created_at, not tested_on)")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_test_records`); n != 1 {
		t.Errorf("%d records, want 1", n)
	}
}

func TestRetentionAudit(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_audit (actor_role, action, created_at) VALUES ('owner', 'arrived', '2024-12-31T00:00:00Z'), ('owner', 'done', '2025-01-02T00:00:00Z')`)
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = 'done'`); n != 1 {
		t.Error("the recent audit row was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

func TestRetentionIdempotent(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	retainClient(t, e, "old", "2024-06-01T10:00:00Z", "2024-06-01T10:00:00Z", "done")
	retainClient(t, e, "recent", "2026-11-01T10:00:00Z", "2026-11-01T10:00:00Z", "done")
	retain(t)
	snapshot := func() int64 {
		return count(t, e, `SELECT (SELECT count(*) FROM sbk_clients) * 1000000 + (SELECT count(*) FROM sbk_bookings WHERE client_id IS NULL) * 10000
          + (SELECT count(*) FROM sbk_client_notes) * 100 + (SELECT count(*) FROM sbk_test_records)`)
	}
	first := snapshot()
	retain(t)
	if snapshot() != first {
		t.Error("a second run changed rows")
	}
	var out struct {
		N int64 `json:"n"`
	}
	if err := dbJSON(retainClientsSQL, &out, "2025-01-01T12:00:00Z", 200); err != nil || out.N != 0 {
		t.Errorf("second client pass = %d, %v, want 0", out.N, err)
	}
}

func TestRetentionBatchesOverManyClients(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_clients (name, created_at) SELECT 'c' || g, '2024-01-01T00:00:00Z' FROM generate_series(1, 450) g`)
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients`); n != 0 {
		t.Errorf("%d clients left after three batches", n)
	}
}

func TestMaintainRunsDeskRetention(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	client, booking := retainClient(t, e, "old", "2024-06-01T10:00:00Z", "2024-06-01T10:00:00Z", "done")
	seed(t, e, `INSERT INTO sbk_audit (actor_role, action, created_at) VALUES ('owner', 'arrived', '2024-12-31T00:00:00Z')`)
	maintain(time.Minute)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE id = $1`, client); n != 0 {
		t.Error("maintain did not run the client retention")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND client_id IS NULL`, booking); n != 1 {
		t.Error("the booking was not kept anonymised")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit`); n != 0 {
		t.Error("maintain did not prune the audit rows")
	}
}

// Retention clears the address, the postcode and the access notes of a visit
// with the client's name, and keeps the row with its times and window. A lapsed
// hold takes its visit data with it.
func TestRetentionClearsVisitAddress(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	_, booking := retainClient(t, e, "visit", "2024-06-01T10:00:00Z", "2024-06-01T10:00:00Z", "done")
	seed(t, e, `UPDATE sbk_bookings SET location = 'at_customer', address = '12 Elm Road, Kelford', postcode = 'KF1 4RD', access_notes = 'Side gate',
      window_starts_at = '2024-06-01T08:00:00Z', window_ends_at = '2024-06-01T12:00:00Z' WHERE id = $1`, booking)
	seed(t, e, `INSERT INTO sbk_holds (token_hash, starts_at, expires_at, visit)
      VALUES ('lapsed', '2024-06-01T10:00:00Z', now() - interval '1 hour', '{"postcode":"KF1 4RD","address":"12 Elm Road"}')`)
	retain(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND client_id IS NULL AND address = '' AND postcode = '' AND access_notes = ''
      AND location = 'at_customer' AND window_starts_at = '2024-06-01T08:00:00Z' AND window_ends_at = '2024-06-01T12:00:00Z'`, booking); n != 1 {
		t.Error("the visit address is not cleared with its window kept")
	}
	if _, err := releaseLapsed(100); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE visit IS NOT NULL`); n != 0 {
		t.Error("a lapsed hold kept its visit data")
	}
}
