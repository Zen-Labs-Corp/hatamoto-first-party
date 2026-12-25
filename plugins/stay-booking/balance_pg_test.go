package main

import "testing"

// balanceBooking creates a held booking on the fixture's room type with the
// plan's own payment mode (read back from the database) and confirms it
// through confirmBooking. It returns the booking id and the confirm outcome.
func balanceBooking(t *testing.T, rt string, planID int64, in, out string) (int64, string) {
	t.Helper()
	plans, err := ratePlans()
	if err != nil {
		t.Fatal(err)
	}
	var plan ratePlan
	for _, p := range plans {
		if p.ID == planID {
			plan = p
		}
	}
	q := stayQuery{CheckIn: in, CheckOut: out, Adults: 2}
	quote, err := quoteStay(q, rt, plan.ID)
	if err != nil || !quote.OK {
		t.Fatalf("quote: %+v %v", quote, err)
	}
	r, err := holdRoom(q, rt, plan.ID)
	if err != nil || r.Status != "held" {
		t.Fatalf("hold: %+v %v", r, err)
	}
	pay := planPayment(quote, plan, false)
	id, _, _, _, err := createBooking(bookingIn{Source: "direct", Q: q, RoomTypeID: rt, Plan: plan,
		HoldID: r.HoldID, UnitID: r.UnitID, Quote: quote, Pay: pay})
	if err != nil {
		t.Fatal(err)
	}
	got, err := confirmBooking(id, pay.PayNow, quote.Currency)
	if err != nil {
		t.Fatal(err)
	}
	return id, got
}

// balanceState reads balance_due as text and the number of balance_due mail
// rows of a booking.
func balanceState(t *testing.T, e *pgEnvT, id int64) (due string, mails int64) {
	t.Helper()
	b, err := bookingByID(id)
	if err != nil || b == nil {
		t.Fatalf("booking %d: %v", id, err)
	}
	return b.BalanceDue, count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'balance_due' AND ref_id = $1`, id)
}

func TestBalanceDueConfirmPG(t *testing.T) {
	e := openPG(t)
	rt, plan := homeFixture(t, e, 0)
	seed(t, e, `UPDATE stay_rate_plans SET payment_mode = 'deposit', deposit_percent = 30, balance_days_before = 30 WHERE id = $1`, plan)

	id, out := balanceBooking(t, rt, plan, "2027-06-01", "2027-06-04")
	if out != outConfirmed {
		t.Fatalf("outcome %q", out)
	}
	if due, n := balanceState(t, e, id); due != "2027-05-02" || n != 1 {
		t.Errorf("home deposit: balance_due %q, %d mails", due, n)
	}
	if again, err := confirmBooking(id, 9000, "EUR"); err != nil || again != outDuplicate {
		t.Fatalf("second confirm = %q %v", again, err)
	}
	if _, n := balanceState(t, e, id); n != 1 {
		t.Errorf("%d balance_due rows after a retry, want 1", n)
	}

	// Editing the plan later never moves a stored date.
	seed(t, e, `UPDATE stay_rate_plans SET balance_days_before = 10 WHERE id = $1`, plan)
	if due, _ := balanceState(t, e, id); due != "2027-05-02" {
		t.Errorf("balance_due moved to %q after a plan edit", due)
	}

	// A home sold in full has no balance step.
	seed(t, e, `UPDATE stay_rate_plans SET payment_mode = 'full' WHERE id = $1`, plan)
	id2, out := balanceBooking(t, rt, plan, "2027-07-01", "2027-07-04")
	if due, n := balanceState(t, e, id2); out != outConfirmed || due != "" || n != 0 {
		t.Errorf("home full: %q balance_due %q, %d mails", out, due, n)
	}

	// A hotel deposit keeps its rest for the hotel.
	seed(t, e, `UPDATE stay_rate_plans SET payment_mode = 'deposit' WHERE id = $1`, plan)
	seed(t, e, `UPDATE stay_room_types SET stay_kind = 'room' WHERE id = $1`, rt)
	id3, out := balanceBooking(t, rt, plan, "2027-08-01", "2027-08-04")
	if due, n := balanceState(t, e, id3); out != outConfirmed || due != "" || n != 0 {
		t.Errorf("hotel deposit: %q balance_due %q, %d mails", out, due, n)
	}
}

// An open balance session is fresh only within the life of a Checkout session.
func TestOpenBalancePaymentFreshPG(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 2)
	id, _ := webhookBalanceBooking(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_fresh1")
	p, err := openBalancePayment(id)
	if err != nil || p == nil || !p.Fresh {
		t.Fatalf("new session = %+v %v", p, err)
	}
	seed(t, s.pgEnvT, `UPDATE stay_payments SET created_at = now() - interval '1 hour' WHERE session_id = 'cs_fresh1'`)
	if p, err = openBalancePayment(id); err != nil || p == nil || p.Fresh {
		t.Errorf("old session = %+v %v", p, err)
	}
}
