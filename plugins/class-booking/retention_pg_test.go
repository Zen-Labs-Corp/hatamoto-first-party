package main

import (
	"testing"
	"time"
)

// ageCustomer makes the customer's sign-up and last visit months old.
func ageCustomer(t *testing.T, e *pgEnvT, id int64, months int) {
	t.Helper()
	seed(t, e, `UPDATE cb_customers SET created_at = now() - make_interval(months => $2), last_seen_at = now() - make_interval(months => $2) WHERE id = $1`, id, months)
}

func anonymisedCount(t *testing.T, e *pgEnvT, id int64) int64 {
	return count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND anonymised_at IS NOT NULL AND name = '' AND email = 'deleted-' || id || '@invalid' AND phone IS NULL`, id)
}

func neverOver() bool { return false }

// TestPGRetention: only the old customer who keeps nothing alive is anonymised.
func TestPGRetention(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	named := func(id int64, name string) {
		seed(t, e, `UPDATE cb_customers SET name = $2, phone = '+49 30 1234' WHERE id = $1`, id, name)
		ageCustomer(t, e, id, 40)
	}
	// 1: old and inactive, with a paid purchase and ledger rows of its own.
	old := addCustomer(t, e, true)
	named(old, "Old Inactive")
	pu := seedCredits(t, e, old, 3, "", "all")
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) VALUES ($1, -3, 'booking', $2)`, old, pu)
	seed(t, e, `UPDATE cb_purchases SET paid_at = now() - interval '39 months' WHERE id = $1`, pu)
	// 2, 3: old members.
	active := addCustomer(t, e, true)
	named(active, "Active Member")
	seedMembership(t, e, active, 0, "", "all")
	pastDue := addCustomer(t, e, true)
	named(pastDue, "Past Due Member")
	seed(t, e, `UPDATE cb_memberships SET status = 'past_due' WHERE id = $1`, seedMembership(t, e, pastDue, 0, "", "all"))
	// 4: old with unused credits.
	credits := addCustomer(t, e, true)
	named(credits, "Has Credits")
	cpu := seedCredits(t, e, credits, 2, "", "all")
	seed(t, e, `UPDATE cb_purchases SET paid_at = now() - interval '39 months' WHERE id = $1`, cpu)
	// 5: old with a coming booking.
	future := addCustomer(t, e, true)
	named(future, "Has Booking")
	if res := mustBook(t, args(bookFixture(t, e, 5), future)); res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	ageCustomer(t, e, future, 40)
	// 6: recent.
	recent := addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET name = 'Recent' WHERE id = $1`, recent)
	// 7: old but visited a class last month.
	visitor := addCustomer(t, e, true)
	named(visitor, "Visitor")
	past := seedSession(t, e, "c9", 5, time.Now().Add(-30*24*time.Hour))
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'attended', 'desk' FROM cb_sessions WHERE id = $1`, past, visitor)
	// 8: already anonymised.
	gone := addCustomer(t, e, true)
	named(gone, "Gone")
	if _, err := anonymiseCustomer(gone, "owner", "1"); err != nil {
		t.Fatal(err)
	}

	st := defaultSettings()
	if err := retention(st, neverOver); err != nil {
		t.Fatal(err)
	}
	if anonymisedCount(t, e, old) != 1 {
		t.Error("the old inactive customer was not anonymised")
	}
	for name, id := range map[string]int64{"active member": active, "past due member": pastDue, "credits": credits, "future booking": future, "recent": recent, "recent visit": visitor} {
		if count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND anonymised_at IS NULL AND name <> ''`, id) != 1 {
			t.Errorf("%s: customer was anonymised", name)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 1000 AND currency = 'EUR' AND customer_id = $2`, pu, old); n != 1 {
		t.Error("the anonymised customer's purchase changed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1`, old); n != 2 {
		t.Errorf("%d ledger rows left, want 2", n)
	}
	if n := balance(t, e, old); n != 0 {
		t.Errorf("ledger balance %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'system' AND actor_id = '' AND action = 'customer_anonymised' AND ref_id = $1`, old); n != 1 {
		t.Errorf("%d system audit rows for the old customer, want 1", n)
	}
	// already anonymised: only its own owner row, no system row
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE ref_id = $1`, gone); n != 1 {
		t.Errorf("%d audit rows for the already anonymised customer, want 1", n)
	}
}

func TestPGRetentionIdempotent(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	id := addCustomer(t, e, true)
	ageCustomer(t, e, id, 40)
	st := defaultSettings()
	for range 3 {
		if err := retention(st, neverOver); err != nil {
			t.Fatal(err)
		}
	}
	if anonymisedCount(t, e, id) != 1 {
		t.Error("not anonymised")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit`); n != 1 {
		t.Errorf("%d audit rows after three runs, want 1", n)
	}
}

// TestPGRetentionBatches: 450 old customers take three statements.
func TestPGRetentionBatches(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_customers (email, name, created_at, last_seen_at)
		SELECT 'old' || g || '@example.test', 'Old ' || g, now() - interval '40 months', now() - interval '40 months' FROM generate_series(1, 450) g`)
	statements := 0
	over := func() bool { statements++; return false }
	if err := retention(defaultSettings(), over); err != nil {
		t.Fatal(err)
	}
	if statements != 3 {
		t.Errorf("%d statements, want 3", statements)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE anonymised_at IS NOT NULL`); n != 450 {
		t.Errorf("%d anonymised, want 450", n)
	}
	// the budget cap: 1100 old customers need six batches, five run
	seed(t, e, `INSERT INTO cb_customers (email, name, created_at, last_seen_at)
		SELECT 'older' || g || '@example.test', 'Older ' || g, now() - interval '50 months', now() - interval '50 months' FROM generate_series(1, 1100) g`)
	if err := retention(defaultSettings(), neverOver); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE anonymised_at IS NULL`); n != 100 {
		t.Errorf("%d left after one run, want 100", n)
	}
}

// TestPGRetentionPurgesWalkins: a walk-in name of a session older than the
// retention months goes, a recent one and the marks of bookings stay.
func TestPGRetentionPurgesWalkins(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	old := seedSession(t, e, "c1", 5, time.Now().AddDate(0, -30, 0))
	recent := seedSession(t, e, "c2", 5, time.Now().Add(-7*24*time.Hour))
	seed(t, e, `INSERT INTO cb_register (session_id, walkin_name, mark) VALUES ($1, 'Old W.', 'present'), ($2, 'New W.', 'late')`, old, recent)
	if err := retention(defaultSettings(), neverOver); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_register WHERE walkin_name = 'Old W.'`); n != 0 {
		t.Error("an old walk-in name stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_register WHERE walkin_name = 'New W.'`); n != 1 {
		t.Error("a recent walk-in name was deleted")
	}
}
