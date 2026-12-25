package main

import (
	"testing"
	"time"
)

// TestBalanceRemindersPG walks a home booking due 2027-02-10 through the
// reminder window and the owner alert on real Postgres. Paid, hotel and
// pay-in-full bookings get nothing.
func TestBalanceRemindersPG(t *testing.T) {
	e := openPG(t)
	old := now
	t.Cleanup(func() { now = old })
	day := func(d string) {
		at, err := time.Parse(dateLayout, d)
		if err != nil {
			t.Fatal(err)
		}
		now = func() time.Time { return at.Add(10 * time.Hour) }
	}

	const insert = `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, balance_cents, balance_due, balance_paid_at)
VALUES ($1, $2, $3, $4, $5, 'home', '2027-03-10', '2027-03-14', 2, $6, $7::date, $8::timestamptz)`
	seed(t, e, insert, 1, "HOM-0001", "00000000000000000000000000000001", "paycode-hom-0001", "confirmed", 30000, "2027-02-10", nil)
	seed(t, e, insert, 2, "PAI-0002", "00000000000000000000000000000002", "paycode-pai-0002", "confirmed", 30000, "2027-02-10", "2027-02-01T10:00:00Z")
	seed(t, e, insert, 3, "FUL-0003", "00000000000000000000000000000003", "paycode-ful-0003", "confirmed", 0, nil, nil)

	queued := func(kind string) int64 {
		return count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = $1`, kind)
	}
	remind := func(d string, wantTotal int64) {
		t.Helper()
		day(d)
		if err := queueBalanceReminders(); err != nil {
			t.Fatal(err)
		}
		if got := queued("balance_reminder"); got != wantTotal {
			t.Fatalf("%s: %d reminders queued, want %d", d, got, wantTotal)
		}
	}
	remind("2027-02-02", 0)
	remind("2027-02-03", 1)
	if count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'balance_reminder' AND ref_id = 1 AND payload = '7'`) != 1 {
		t.Error("the first reminder does not say 7 days")
	}
	remind("2027-02-03", 1) // the same day again
	remind("2027-02-08", 1)
	remind("2027-02-09", 2)
	if count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'balance_reminder' AND ref_id = 1 AND payload = '1'`) != 1 {
		t.Error("the second reminder does not say 1 day")
	}
	remind("2027-02-10", 2)
	remind("2027-02-11", 2) // after the due date nothing more

	alert := func(d string, want int64) {
		t.Helper()
		day(d)
		if err := alertUnpaidBalances(); err != nil {
			t.Fatal(err)
		}
		if got := queued("owner_balance_unpaid"); got != want {
			t.Fatalf("%s: %d owner alerts, want %d", d, got, want)
		}
	}
	alert("2027-02-10", 0) // due today is not late yet
	alert("2027-02-11", 1)
	alert("2027-02-12", 1)
	if count(t, e, `SELECT count(*) FROM stay_meta WHERE key = 'bu:1'`) != 1 {
		t.Fatal("no once-marker")
	}
	seed(t, e, `UPDATE stay_bookings SET balance_paid_at = now() WHERE id = 1`)
	alert("2027-02-13", 1)
	if count(t, e, `SELECT count(*) FROM stay_meta WHERE key LIKE 'bu:%'`) != 0 {
		t.Error("the marker of a paid booking is not pruned")
	}
	if count(t, e, `SELECT count(*) FROM stay_bookings WHERE status <> 'confirmed'`) != 0 {
		t.Error("a booking changed status")
	}
}
