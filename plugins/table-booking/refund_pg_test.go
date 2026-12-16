package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// loadBooking reads a booking as the mail and manage code do.
func loadBooking(t *testing.T, id int64) *bookingView {
	t.Helper()
	var b *bookingView
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil || b == nil {
		t.Fatalf("booking %d: %v", id, err)
	}
	return b
}

// paidDeposit confirms a booking of 30.00 through its payment event.
func paidDeposit(t *testing.T, e *pgEnvT) (*bookingView, *fakeStripe) {
	t.Helper()
	b, f := payableDepositF(t, e)
	if code, body := post(t, depositDone(b, "evt_dep1").body()); code != http.StatusOK || body != `{"status":"confirmed"}` {
		t.Fatalf("%d %s", code, body)
	}
	return loadBooking(t, b.ID), f
}

// savedGuarantee confirms a booking whose guest saved a card for a 40.00 fee.
func savedGuarantee(t *testing.T, e *pgEnvT) (*bookingView, *fakeStripe) {
	t.Helper()
	f := withFakeStripe(t, e)
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, "guarantee", 2000)
	res, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, _ := bookingByToken(res.Secret, "manage")
	saveGuest(t, b, "secret-for-the-test")
	seed(t, e, `UPDATE tb_bookings SET fee_agreed_at = now() WHERE id = $1`, b.ID) // the guest ticked the fee on the pay step
	if err := setCustomer(b.ID, "cus_test_1"); err != nil {
		t.Fatal(err)
	}
	if err := recordSession(b.ID, "guarantee", "cs_test_card", "https://checkout.stripe.com/c/pay/cs_test_card", time.Now().Add(time.Hour), 0, "EUR"); err != nil {
		t.Fatal(err)
	}
	f.failPath("GET /v1/setup_intents/seti_test_1", 200, `{"status":"succeeded","customer":"cus_test_1","payment_method":"pm_test_1"}`)
	ev := sessionDone{Event: "evt_card1", Session: "cs_test_card", Kind: "guarantee", Mode: "setup", Booking: b.ID, Setup: "seti_test_1"}
	if _, body := post(t, ev.body()); body != `{"status":"confirmed"}` {
		t.Fatalf("%s", body)
	}
	return loadBooking(t, b.ID), f
}

// setCancelBy moves the cancel window of the booking relative to the database
// clock.
func setCancelBy(t *testing.T, e *pgEnvT, id int64, offset string) {
	t.Helper()
	seed(t, e, fmt.Sprintf(`UPDATE tb_bookings SET cancel_by = now() + interval '%s' WHERE id = $1`, offset), id)
}

// chargeable is the rule of a no-show fee (D9): the booking is a no-show, or
// was cancelled at or after its cancel_by.
func chargeable(t *testing.T, e *pgEnvT, id int64) bool {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND pay_kind = 'guarantee' AND stripe_payment_method_id IS NOT NULL
		AND (status = 'no_show' OR (status = 'cancelled' AND cancelled_at >= cancel_by))`, id) == 1
}

func cancelled(t *testing.T, b *bookingView) {
	t.Helper()
	if out, err := cancel(b); err != nil || out != "cancelled" {
		t.Fatalf("cancel = %q, %v", out, err)
	}
}

func TestCancelInsideWindowRefundsPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	setCancelBy(t, e, b.ID, "2 hours")
	cancelled(t, b)
	reqs := f.calls("POST /v1/refunds")
	row := count(t, e, `SELECT id FROM tb_payments WHERE booking_id = $1`, b.ID)
	if len(reqs) != 1 || reqs[0].Idem != fmt.Sprintf("tb-%s-refund-%d-0", mustSite(t), row) || reqs[0].Form.Get("amount") != "3000" || reqs[0].Form.Get("payment_intent") != "pi_test_dep" {
		t.Fatalf("refund requests = %+v", reqs)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'refunded' AND refunded_cents = 3000 AND stripe_refund_id IS NOT NULL`, row); n != 1 {
		t.Error("the row is not refunded when cancel returns")
	}
	countsMatch(t, e)
}

func TestCancelInsideWindowReleasesGuaranteePG(t *testing.T) {
	e := openPG(t)
	b, f := savedGuarantee(t, e)
	setCancelBy(t, e, b.ID, "2 hours")
	before := f.fetches()
	cancelled(t, b)
	if n := f.fetches() - before; n != 0 {
		t.Errorf("%d Stripe calls for a guarantee cancel", n)
	}
	if chargeable(t, e, b.ID) {
		t.Error("a guarantee cancelled inside the window is still chargeable")
	}
}

func TestCancelOutsideWindowKeepsPG(t *testing.T) {
	t.Run("deposit", func(t *testing.T) {
		e := openPG(t)
		b, f := paidDeposit(t, e)
		setCancelBy(t, e, b.ID, "-2 hours")
		before := f.fetches()
		cancelled(t, b)
		if n := f.fetches() - before; n != 0 {
			t.Errorf("%d Stripe calls for a late cancel", n)
		}
		if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'paid' AND refunded_cents = 0`, b.ID); n != 1 {
			t.Error("a late cancel did not keep the deposit")
		}
	})
	t.Run("guarantee", func(t *testing.T) {
		e := openPG(t)
		b, _ := savedGuarantee(t, e)
		setCancelBy(t, e, b.ID, "-2 hours")
		cancelled(t, b)
		if !chargeable(t, e, b.ID) {
			t.Error("a guarantee cancelled after the window is not chargeable")
		}
	})
}

func TestCancelTwiceRefundsOncePG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	setCancelBy(t, e, b.ID, "2 hours")
	cancelled(t, b)
	if out, err := cancel(b); err != nil || out != "already" {
		t.Errorf("second cancel = %q, %v", out, err)
	}
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := len(f.calls("POST /v1/refunds")); n != 1 {
		t.Errorf("refund calls = %d, want 1", n)
	}
	// An owner refund racing the cancel marks the same row: the second claim finds
	// it already settled and the same key would answer the same refund anyway.
	if n, err := dbExecN(markRefundDueSQL, count(t, e, `SELECT id FROM tb_payments`), 0, "", ""); err != nil || n != 0 {
		t.Errorf("refund claimed twice: %d, %v", n, err)
	}
}

func TestRefundRefusedBacksOffPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	f.failPath("POST /v1/refunds", http.StatusBadRequest, `{"error":{"code":"charge_already_refunded"}}`)
	setCancelBy(t, e, b.ID, "2 hours")
	cancelled(t, b)
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'refund_due' AND refund_attempts = 1 AND refund_error = 'provider_refused'
		AND refund_next_at > now() + interval '30 minutes'`); n != 1 {
		t.Fatal("a refused refund is not backed off")
	}
	// Not due yet: a run does not call Stripe again.
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := len(f.calls("POST /v1/refunds")); n != 1 {
		t.Errorf("calls before the backoff ended = %d", n)
	}
	for i := 0; i < refundMaxAttempts; i++ {
		seed(t, e, `UPDATE tb_payments SET refund_next_at = now() - interval '1 minute' WHERE status = 'refund_due'`)
		if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'refund_failed' AND refund_attempts = $1`, refundMaxAttempts); n != 1 {
		t.Error("the row does not end as refund_failed at the cap")
	}
}

func TestRefundProviderDownLeavesDuePG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	f.failPath("POST /v1/refunds", http.StatusServiceUnavailable, `{}`)
	setCancelBy(t, e, b.ID, "2 hours")
	cancelled(t, b) // the cancel succeeds, the refund waits
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'refund_due' AND refund_attempts = 0`); n != 1 {
		t.Fatal("the row is not left due")
	}
	f.clearFail("POST /v1/refunds")
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'refunded'`); n != 1 {
		t.Error("the cron run did not refund the row")
	}
}

func TestRefundKeysRejectedStopsPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	f.failPath("POST /v1/refunds", http.StatusUnauthorized, `{}`)
	setCancelBy(t, e, b.ID, "2 hours")
	cancelled(t, b)
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key = 'stripe_auth_failed_at'`); n != 1 {
		t.Error("a key rejection is not recorded")
	}
	f.clearFail("POST /v1/refunds")
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key = 'stripe_auth_failed_at'`); n != 0 {
		t.Error("the warning stays after Stripe answered")
	}
}
