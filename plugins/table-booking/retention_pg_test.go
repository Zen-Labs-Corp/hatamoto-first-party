package main

import "testing"

// retentionBooking inserts a confirmed booking whose visit ended `ago` ago
// (a Postgres interval) with personal data, a diet and a staff note, and
// returns its id.
func retentionBooking(t *testing.T, e *pgEnvT, ago string, guest int64, hash string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO tb_bookings (status, service_id, service_name, starts_at, ends_at, party, slots, manage_hash, ics_hash,
		guest_id, name, email, phone, occasion, diet_sealed, staff_note, token_sealed)
		VALUES ('confirmed', 1, 'Dinner', now() - $1::interval - interval '2 hours', now() - $1::interval, 2, '{}', $2, $2 || 'i',
		NULLIF($3, 0), 'Ada', 'ada@example.com', '+351 1', 'Birthday', 'S(diet):x', 'window seat', 'S(token):y')`, ago, hash, guest)
	var id int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM tb_bookings WHERE manage_hash = $1`, &id, hash); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRetentionDietAndStaffNoteByVisitEndPG(t *testing.T) {
	e := openPG(t)
	old := retentionBooking(t, e, "31 days", 0, "m-old")
	recent := retentionBooking(t, e, "29 days", 0, "m-recent")
	future := retentionBooking(t, e, "-3 days", 0, "m-future")
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	notes := func(id int64) int64 {
		return count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND (diet_sealed IS NOT NULL OR staff_note IS NOT NULL)`, id)
	}
	if notes(old) != 0 {
		t.Error("notes kept 31 days after the visit")
	}
	if notes(recent) != 1 || notes(future) != 1 {
		t.Error("notes deleted early")
	}
}

func TestRetentionAnonymisesOldBookingsPG(t *testing.T) {
	e := openPG(t)
	old := retentionBooking(t, e, "25 months", 0, "m-old")
	kept := retentionBooking(t, e, "23 months", 0, "m-kept")
	seed(t, e, `UPDATE tb_bookings SET stripe_customer_id = 'cus_x', stripe_payment_method_id = 'pm_x'`)
	seed(t, e, `INSERT INTO tb_payments (booking_id, kind, amount_cents, currency, status) VALUES ($1, 'deposit', 3000, 'EUR', 'paid')`, old)
	seed(t, e, `INSERT INTO tb_mail_queue (booking_id, kind) VALUES ($1, 'reminder')`, old)
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND name IS NULL AND email IS NULL AND phone IS NULL
		AND occasion = '' AND diet_sealed IS NULL AND staff_note IS NULL AND token_sealed IS NULL AND guest_id IS NULL
		AND stripe_customer_id IS NULL AND stripe_payment_method_id IS NULL AND anonymised_at IS NOT NULL AND party = 2`, old); n != 1 {
		t.Error("the old booking is not anonymised")
	}
	if count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1`, old) != 1 {
		t.Error("the payment row is gone")
	}
	if count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE booking_id = $1`, old) != 0 {
		t.Error("queued mail kept")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND name = 'Ada' AND email IS NOT NULL AND anonymised_at IS NULL`, kept); n != 1 {
		t.Error("a booking inside the keeping time was anonymised")
	}
	// A second run changes nothing.
	before := count(t, e, `SELECT count(*) FROM tb_bookings WHERE anonymised_at IS NOT NULL`)
	stamp := count(t, e, `SELECT count(*) FROM tb_bookings WHERE updated_at < now() - interval '1 second' AND anonymised_at IS NOT NULL`)
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	if count(t, e, `SELECT count(*) FROM tb_bookings WHERE anonymised_at IS NOT NULL`) != before ||
		count(t, e, `SELECT count(*) FROM tb_bookings WHERE updated_at < now() - interval '1 second' AND anonymised_at IS NOT NULL`) != stamp {
		t.Error("the second run changed rows")
	}
}

func TestRetentionPurgesUnreferencedGuestsPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_guests (email, name, updated_at) VALUES ('a@example.com', 'A', now() - interval '25 months'),
		('b@example.com', 'B', now() - interval '25 months'), ('c@example.com', 'C', now() - interval '1 month')`)
	var kept int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM tb_guests WHERE email = 'b@example.com'`, &kept); err != nil {
		t.Fatal(err)
	}
	retentionBooking(t, e, "1 day", kept, "m-recent")
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	for email, want := range map[string]int64{"a@example.com": 0, "b@example.com": 1, "c@example.com": 1} {
		if n := count(t, e, `SELECT count(*) FROM tb_guests WHERE email = $1`, email); n != want {
			t.Errorf("%s: %d rows, want %d", email, n, want)
		}
	}
}

func TestRetentionGuestNoteAndAnonymisedBookingNotePG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_guests (email, name, note_sealed, updated_at) VALUES
		('old@example.com', 'O', 'S(g):a', now() - interval '40 days'),
		('recent@example.com', 'R', 'S(g):b', now() - interval '5 days'),
		('visit@example.com', 'V', 'S(g):c', now() - interval '40 days'),
		('late@example.com', 'L', 'S(g):d', now() - interval '40 days')`)
	id := func(email string) int64 {
		return count(t, e, `SELECT id FROM tb_guests WHERE email = $1`, email)
	}
	retentionBooking(t, e, "10 days", id("visit@example.com"), "m-visit")
	retentionBooking(t, e, "-3 days", id("late@example.com"), "m-late")
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	for email, want := range map[string]int64{"old@example.com": 0, "recent@example.com": 1, "visit@example.com": 1, "late@example.com": 1} {
		if n := count(t, e, `SELECT count(*) FROM tb_guests WHERE email = $1 AND note_sealed IS NOT NULL`, email); n != want {
			t.Errorf("%s: note kept = %d, want %d", email, n, want)
		}
	}
	// a note cannot be written onto an anonymised booking
	b := retentionBooking(t, e, "1 day", 0, "m-anon")
	seed(t, e, `UPDATE tb_bookings SET anonymised_at = now(), staff_note = NULL, diet_sealed = NULL WHERE id = $1`, b)
	var out struct{ Moved int64 }
	if err := dbJSON(noteBookingSQL, &out, b, true, "walk-in", false, nil); err != nil || out.Moved != 0 {
		t.Errorf("note on an anonymised booking: %+v %v", out, err)
	}
}
