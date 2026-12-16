package main

import "testing"

// A guest paid and the table was gone (the booking expired): the cron gives the
// money back and queues one lost mail, and a second run does nothing more.
func TestOrphanPaidRefundedPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	seed(t, e, `UPDATE tb_bookings SET status = 'expired' WHERE id = $1`, b.ID)
	paymentsUpkeep(newDeadline(maintainBudget))
	if reqs := f.calls("POST /v1/refunds"); len(reqs) != 1 || reqs[0].Form.Get("amount") != "3000" || reqs[0].Form.Get("payment_intent") != "pi_test_dep" {
		t.Fatalf("refund requests = %+v", reqs)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 3000`, b.ID); n != 1 {
		t.Error("the row is not refunded")
	}
	paymentsUpkeep(newDeadline(maintainBudget))
	if n := len(f.calls("POST /v1/refunds")); n != 1 {
		t.Errorf("%d refund calls after a rerun", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'lost' AND booking_id = $1`, b.ID); n != 1 {
		t.Errorf("%d lost mails", n)
	}
}

// A confirmed booking's payment is never touched by the sweep.
func TestOrphanSweepLeavesConfirmedPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	paymentsUpkeep(newDeadline(maintainBudget))
	if f.total() != 0 || count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'paid'`, b.ID) != 1 {
		t.Error("the sweep touched a confirmed booking")
	}
}

// The engine's delete step leaves an expired booking that has a payment row
// (the row has no cascade) and deletes one that has none.
func TestExpiredBookingWithPaymentKeptPG(t *testing.T) {
	e := openPG(t)
	b, _ := paidDeposit(t, e)
	seed(t, e, `UPDATE tb_bookings SET status = 'expired', updated_at = now() - interval '2 days' WHERE id = $1`, b.ID)
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1`, b.ID); n != 1 {
		t.Fatal("an expired booking with a payment row was deleted")
	}
	seed(t, e, `DELETE FROM tb_payments WHERE booking_id = $1`, b.ID)
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1`, b.ID); n != 0 {
		t.Error("an expired booking with no payment was kept")
	}
}

func TestPruneStripeEventsPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_stripe_events (event_id, type, received_at) VALUES
		('evt_old1', 'x', now() - interval '31 days'), ('evt_old2', 'x', now() - interval '90 days'),
		('evt_new1', 'x', now() - interval '29 days'), ('evt_new2', 'x', now())`)
	paymentsUpkeep(newDeadline(maintainBudget))
	if n := count(t, e, `SELECT count(*) FROM tb_stripe_events WHERE event_id LIKE 'evt_new%'`); n != 2 {
		t.Errorf("%d recent events left, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_stripe_events WHERE event_id LIKE 'evt_old%'`); n != 0 {
		t.Errorf("%d old events left", n)
	}
}

// A fee link that lapsed unpaid is closed by the cron, so it no longer blocks a
// new charge.
func TestLapsedFeeLinkClosedPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 402, scaBody)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	seed(t, e, `UPDATE tb_payments SET session_expires_at = now() - interval '1 minute' WHERE booking_id = $1`, b.ID)
	paymentsUpkeep(newDeadline(maintainBudget))
	if feeRows(t, e, b.ID, "expired") != 1 {
		t.Error("the lapsed link row is not expired")
	}
}
