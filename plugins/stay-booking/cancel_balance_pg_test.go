package main

import "testing"

// A cancellation refunds the deposit and a paid balance, each to its own
// payment, and closes an open balance session, on real Postgres.
func TestCancelWithBalancePG(t *testing.T) {
	s := openShop(t)
	s.keys = map[string]bool{}
	rt, plan := pgFixture(t, s.pgEnvT, 2)
	id := confirmedPG(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_test_pgb1")
	if err := recordPayment(id, "cs_test_pgb2", "https://checkout.stripe.com/c/pay/cs_test_pgb2", 30000, "EUR", payKindBalance); err != nil {
		t.Fatal(err)
	}
	if err := markPaymentPaid(id, "cs_test_pgb2", "pi_test_pgb2"); err != nil {
		t.Fatal(err)
	}
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET paid_cents = 50000, balance_cents = 0, balance_due = '2027-05-01', balance_paid_at = now() WHERE id = $1`, id)
	// A second booking with an open balance session and nothing else to refund.
	open := confirmedPG(t, s, rt, plan, "2027-07-01", "2027-07-03", "cs_test_pgb3")
	if err := recordPayment(open, "cs_test_pgb4", "https://checkout.stripe.com/c/pay/cs_test_pgb4", 30000, "EUR", payKindBalance); err != nil {
		t.Fatal(err)
	}

	res, err := cancelBooking(id, "guest")
	if err != nil || res.Outcome != cancelDone || res.Refunded != 50000 {
		t.Fatalf("cancel = %+v %v", res, err)
	}
	if len(s.fetches) != 2 || s.fetches[0] != refundsURL || s.fetches[1] != refundsURL {
		t.Fatalf("fetches = %v", s.fetches)
	}
	pc := s.view(t, id).PayCode
	if !s.keys[idemKey(pc, "refund")] || !s.keys[idemKey(pc, "refund-balance")] || len(s.keys) != 2 {
		t.Errorf("idempotency keys = %v", s.keys)
	}
	if b := s.view(t, id); b.Status != "cancelled" || b.RefundedCents != b.PaidCents || b.PaidCents != 50000 {
		t.Errorf("booking = %+v", b)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE booking_id = $1 AND status = 'refunded' AND refund_id = 're_test_1'
  AND refunded_cents = amount_cents`, id); n != 2 {
		t.Errorf("%d payments refunded in full, want 2", n)
	}
	if res, err := cancelBooking(id, "guest"); err != nil || res.Outcome != cancelRefused || len(s.fetches) != 2 {
		t.Errorf("second cancel = %+v %v, fetches %v", res, err, s.fetches)
	}

	s.fetches = nil
	if res, err := cancelBooking(open, "guest"); err != nil || res.Outcome != cancelDone {
		t.Fatalf("cancel with an open balance session = %+v %v", res, err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_test_pgb4' AND status = 'expired'`); n != 1 {
		t.Error("the open balance session was not closed in the books")
	}
	wantExpire := "POST https://api.stripe.com/v1/checkout/sessions/cs_test_pgb4/expire"
	found := false
	for _, f := range s.fetches {
		if f == wantExpire {
			found = true
		}
		if f == refundsURL && count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_test_pgb4' AND status = 'refunded'`) != 0 {
			t.Error("an open session was refunded")
		}
	}
	if !found {
		t.Errorf("the session was not expired at Stripe: %v", s.fetches)
	}
}
