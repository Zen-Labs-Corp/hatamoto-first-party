package main

import "testing"

func TestPaymentKindsPG(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_dep", "https://checkout.stripe.com/c/pay/cs_test_dep", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if err := markPaymentPaid(id, "cs_test_dep", "pi_test_dep"); err != nil {
		t.Fatal(err)
	}
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET status = 'confirmed', paid_cents = 20000 WHERE id = $1`, id)
	if err := recordPayment(id, "cs_test_bal", "https://checkout.stripe.com/c/pay/cs_test_bal", 10000, "EUR", payKindBalance); err != nil {
		t.Fatal(err)
	}

	if p, err := openPayment(id); err != nil || p != nil {
		t.Errorf("openPayment sees a balance session: %+v %v", p, err)
	}
	if ps, err := openPayments(id); err != nil || len(ps) != 0 {
		t.Errorf("openPayments sees a balance session: %+v %v", ps, err)
	}
	if p, err := openBalancePayment(id); err != nil || p == nil || p.SessionID != "cs_test_bal" {
		t.Errorf("openBalancePayment = %+v %v", p, err)
	}
	for session, want := range map[string]string{"cs_test_dep": payKindDeposit, "cs_test_bal": payKindBalance, "cs_test_none": ""} {
		if got, err := paymentKind(id, session); err != nil || got != want {
			t.Errorf("paymentKind(%s) = %q %v, want %q", session, got, err, want)
		}
	}

	if err := markPaymentPaid(id, "cs_test_bal", "pi_test_bal"); err != nil {
		t.Fatal(err)
	}
	if who, err := payingSession(id, "cs_test_dep"); err != nil || who != payOwn {
		t.Errorf("deposit replay after a paid balance = %q %v, want own", who, err)
	}
	if p, err := openBalancePayment(id); err != nil || p != nil {
		t.Errorf("paid balance still open: %+v %v", p, err)
	}
}
