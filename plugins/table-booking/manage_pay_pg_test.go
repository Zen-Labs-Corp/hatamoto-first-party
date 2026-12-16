package main

import (
	"testing"
	"time"
)

// TestChangeSamePlanKeepsPaymentPG: a move under the same payment plan keeps
// the paid row as it is and recomputes cancel_by from the new start.
func TestChangeSamePlanKeepsPaymentPG(t *testing.T) {
	e := openPG(t)
	b, _ := paidDeposit(t, e)
	seed(t, e, `UPDATE tb_payments SET updated_at = '2020-01-01 00:00+00'`)
	seed(t, e, `UPDATE tb_bookings SET cancel_by = '2099-01-01 00:00+00' WHERE id = $1`, b.ID)
	svc := serviceID(t, e, "Dinner")
	out, err := change(loadBooking(t, b.ID), changeRequest{Date: "2027-01-15", Time: "20:00", Party: 2, ServiceID: svc})
	if err != nil || out != "changed" {
		t.Fatalf("change = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND to_char(starts_at AT TIME ZONE 'UTC', 'HH24:MI') = '20:00'
		AND cancel_by = starts_at - interval '24 hours' AND pay_kind = 'deposit' AND pay_cents = 3000`, b.ID); n != 1 {
		t.Error("the booking did not move with a recomputed cancel_by and its plan")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'paid' AND amount_cents = 3000 AND refunded_cents = 0
		AND updated_at = '2020-01-01 00:00+00'`, b.ID); n != 1 {
		t.Error("the payment row was touched by a same-plan move")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments`); n != 1 {
		t.Error("a move changed the number of payment rows")
	}
	countsMatch(t, e)
}

// TestChangeOtherPlanRefusedPG: a party that falls under a deposit rule the
// booking was not agreed on moves nothing.
func TestChangeOtherPlanRefusedPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	seed(t, e, `INSERT INTO tb_payment_rules (name, kind, per_guest_cents, party_min) VALUES ('Groups', 'deposit', 1500, 6)`)
	b, _ := confirmedFor(t, 2, "19:00", svc)
	if b.PayKind != "none" {
		t.Fatalf("pay kind = %q", b.PayKind)
	}
	out, err := change(b, changeRequest{Date: "2027-01-15", Time: "19:00", Party: 6, ServiceID: svc})
	if err != nil || out != "rebook" {
		t.Fatalf("change = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND party = 2 AND seq = $2`, b.ID, b.Seq); n != 1 {
		t.Error("the booking moved to another plan")
	}
	// The plan guard in the statement holds even when the caller read an older
	// plan: a booking stored with another total is not found.
	seed(t, e, `UPDATE tb_bookings SET pay_kind = 'deposit', pay_cents = 3000 WHERE id = $1`, b.ID)
	if err := runChangeStale(t, b, svc); err != errNotChanged {
		t.Errorf("stale plan: %v", err)
	}
	countsMatch(t, e)
}

// runChangeStale runs the move with the plan b was read with.
func runChangeStale(t *testing.T, b *bookingView, svc int64) error {
	t.Helper()
	s, err := readEngineSettings()
	if err != nil {
		t.Fatal(err)
	}
	day, _ := parseDate("2027-01-15")
	v, err := loadDay(day, s, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sv service
	for _, x := range v.Services {
		if x.ID == svc {
			sv = x
		}
	}
	start := b.Starts().Add(time.Hour)
	dwell := turnFor(sv, 2)
	opts := v.candidates(sv, start, 2, "")
	if len(opts) == 0 {
		t.Fatal("no table")
	}
	areaID, areaName := v.areaOf(opts[0])
	return runChange(b, sv, areaID, areaName, start, dwell, 2, opts[0], cells(start, dwell), time.Time{}, v, s)
}

// TestChangePaidAfterCancelByRefusedPG: a paid booking past its cancel_by is
// not moved, so the move cannot reset the free-cancel window.
func TestChangePaidAfterCancelByRefusedPG(t *testing.T) {
	e := openPG(t)
	b, _ := paidDeposit(t, e)
	seed(t, e, `UPDATE tb_bookings SET cancel_by = '2020-01-01 00:00+00' WHERE id = $1`, b.ID)
	svc := serviceID(t, e, "Dinner")
	out, err := change(loadBooking(t, b.ID), changeRequest{Date: "2027-01-15", Time: "20:00", Party: 2, ServiceID: svc})
	if err != nil || out != "too_late" {
		t.Fatalf("change = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND cancel_by = '2020-01-01 00:00+00' AND to_char(starts_at AT TIME ZONE 'UTC', 'HH24:MI') <> '20:00'`, b.ID); n != 1 {
		t.Error("the booking moved or got a new cancel_by")
	}
	// The statement refuses it too, for a caller that read the booking earlier.
	if err := runChangeStale(t, loadBooking(t, b.ID), svc); err != errNotChanged {
		t.Errorf("statement: %v", err)
	}
}
