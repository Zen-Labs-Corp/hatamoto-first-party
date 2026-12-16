package main

import (
	"testing"
	"time"
)

// confirmedFor books and confirms a table at 19:00 on the race day.
func confirmedFor(t *testing.T, party int, clock string, svc int64) (*bookingView, string) {
	t.Helper()
	res, err := hold(dinnerReq(clock, party, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	if out := confirmHeld(t, res.Secret); out != "confirmed" {
		t.Fatalf("confirm = %s", out)
	}
	b, ok := bookingByToken(res.Secret, "manage")
	if !ok {
		t.Fatal("booking not found")
	}
	return b, res.Secret
}

func TestCancelGivesTheTableBackPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	b, _ := confirmedFor(t, 2, "19:00", svc)
	out, err := cancel(b)
	if err != nil || out != "cancelled" {
		t.Fatalf("cancel = %s, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 0 {
		t.Errorf("claims left = %d", n)
	}
	if n := count(t, e, `SELECT COALESCE(sum(covers), 0) FROM tb_slot_counts`); n != 0 {
		t.Errorf("covers left = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'cancel'`); n != 1 {
		t.Errorf("cancel mails = %d, want 1", n)
	}
	countsMatch(t, e)
	// A second cancel changes nothing and queues nothing.
	if out, err := cancel(b); err != nil || out != "already" {
		t.Errorf("repeat cancel = %s, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'cancel'`); n != 1 {
		t.Errorf("cancel mails after a repeat = %d", n)
	}
	// The table can be held again.
	if res, err := hold(dinnerReq("19:00", 2, svc)); err != nil || res.Status != "held" {
		t.Errorf("hold after cancel = %+v, %v", res, err)
	}
}

func TestCancelPastCutoffPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	_, secret := confirmedFor(t, 2, "19:00", svc)
	s, _ := readEngineSettings()
	// Inside the cut-off, now() in the statement decides: move the booking close.
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() + make_interval(mins => $1::int) - interval '1 minute'`, s.CutoffMin)
	b, _ := bookingByToken(secret, "manage")
	out, err := cancel(b)
	if err != nil || out != "too_late" {
		t.Fatalf("cancel = %s, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 1 {
		t.Error("a late cancel changed the booking")
	}
}

func TestChangeMovesTheBookingPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	b, secret := confirmedFor(t, 2, "19:00", svc)
	out, err := change(b, changeRequest{Date: "2027-01-15", Time: "20:00", Party: 2, ServiceID: svc})
	if err != nil || out != "changed" {
		t.Fatalf("change = %s, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed' AND to_char(starts_at AT TIME ZONE 'UTC', 'HH24:MI') <> '19:00'`); n != 1 {
		t.Error("the booking did not move")
	}
	countsMatch(t, e)
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id IS NOT NULL`); n != 6 {
		t.Errorf("claims = %d, want 6", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'change'`); n != 1 {
		t.Errorf("change mails = %d", n)
	}
	// Moving to the same time says so and queues nothing more.
	nb, _ := bookingByToken(secret, "manage")
	if out, err := change(nb, changeRequest{Date: "2027-01-15", Time: "20:00", Party: 2, ServiceID: svc}); err != nil || out != "same" {
		t.Errorf("same = %s, %v", out, err)
	}
	// A bigger party in the same place on the one table: still fits.
	if out, err := change(nb, changeRequest{Date: "2027-01-15", Time: "20:00", Party: 3, ServiceID: svc}); err != nil || out != "changed" {
		t.Errorf("party change = %s, %v", out, err)
	}
	countsMatch(t, e)
	if out, _ := change(nb, changeRequest{Date: "nope", Time: "20:00", Party: 2, ServiceID: svc}); out != "invalid" {
		t.Errorf("bad date = %s", out)
	}
}

func TestChangeToATakenTimeKeepsTheBookingPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	mine, secret := confirmedFor(t, 2, "19:00", svc)
	confirmedFor(t, 2, "20:30", svc)
	before := count(t, e, `SELECT count(*) FROM tb_table_claims`)
	out, err := change(mine, changeRequest{Date: "2027-01-15", Time: "20:30", Party: 2, ServiceID: svc})
	if err != nil || out != "unavailable" {
		t.Fatalf("change = %s, %v", out, err)
	}
	b, _ := bookingByToken(secret, "manage")
	if b.Status != "confirmed" || !b.Starts().Equal(mine.Starts()) {
		t.Errorf("the booking moved on a failed change: %+v", b)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != before {
		t.Errorf("claims %d, want %d", n, before)
	}
	countsMatch(t, e)
}

func TestChangeAndCancelRacePG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	_, secret := confirmedFor(t, 2, "19:00", svc)
	done := make(chan string, 2)
	gate := make(chan struct{})
	go func() {
		<-gate
		out, _, _ := changeByToken(secret, changeRequest{Date: "2027-01-15", Time: "20:00", Party: 2, ServiceID: svc})
		done <- out
	}()
	go func() {
		<-gate
		out, _, _ := cancelByToken(secret)
		done <- out
	}()
	close(gate)
	<-done
	<-done
	countsMatch(t, e)
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'cancelled'`); n == 0 {
		// The change won the lock and the cancel ran after it, or the other way: both end cancelled
		// unless the change ran last on a cancelled row, which it must not do.
		t.Error("the booking is not cancelled after both ran")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 0 {
		t.Errorf("claims left on a cancelled booking = %d", n)
	}
}

func TestChangePastCutoffPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	b, _ := confirmedFor(t, 2, "19:00", svc)
	setNow(t, b.Starts().Add(-10*time.Minute))
	if out, err := change(b, changeRequest{Date: "2027-01-15", Time: "20:00", Party: 2, ServiceID: svc}); err != nil || out != "too_late" {
		t.Errorf("change = %s, %v", out, err)
	}
}
