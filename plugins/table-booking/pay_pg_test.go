package main

import (
	"testing"
	"time"
)

// heldPayable holds a table for two under a deposit rule of 15.00 per guest and
// returns the booking.
func heldPayable(t *testing.T, e *pgEnvT) *bookingView {
	t.Helper()
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, "deposit", 1500)
	res, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, ok := bookingByToken(res.Secret, "manage")
	if !ok || !b.Pays() || b.PayCents != 3000 || b.DetailsSaved {
		t.Fatalf("booking = %+v, %v", b, ok)
	}
	return b
}

func saveGuest(t *testing.T, b *bookingView, secret string) {
	t.Helper()
	tok, diet, kept := sealDetails(b.ID, secret, confirmGuest.Notes)
	if !kept {
		t.Fatal("note not kept")
	}
	saved, err := saveDetails(b.ID, confirmGuest, false, tok, diet)
	if err != nil || !saved {
		t.Fatalf("saveDetails = %v, %v", saved, err)
	}
}

// TestStartPayExtendsHoldPG: starting the payment keeps the hold and its claims
// for the life of the Checkout session, and only once the details are saved.
func TestStartPayExtendsHoldPG(t *testing.T) {
	e := openPG(t)
	b := heldPayable(t, e)
	until := time.Now().Add(40 * time.Minute)
	if out, err := startPay(b.ID, "deposit", until, payPlan{}); err != nil || out.Found {
		t.Fatalf("before details: %+v, %v", out, err)
	}
	saveGuest(t, b, "secret-for-the-test")
	// Another kind than the booking's is refused.
	if out, _ := startPay(b.ID, "guarantee", until, payPlan{}); out.Found {
		t.Error("a guarantee must not start on a deposit booking")
	}
	out, err := startPay(b.ID, "deposit", until, payPlan{})
	if err != nil || !out.Found || out.Open || out.Cents != 3000 || out.Currency != "EUR" || out.Attempt != 0 || out.Customer != nil {
		t.Fatalf("startPay = %+v, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_holds WHERE expires_at >= $1::timestamptz - interval '1 second'`, until); n != 1 {
		t.Error("the hold was not extended")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id IS NULL AND expires_at < $1::timestamptz - interval '1 second'`, until); n != 0 {
		t.Errorf("%d claims not extended", n)
	}
	// An open session: nothing is extended again, the caller reuses it.
	if err := recordSession(b.ID, "deposit", "cs_test_a1", "https://checkout.stripe.com/c/pay/cs_test_a1", until, 3000, "EUR"); err != nil {
		t.Fatal(err)
	}
	if out, _ := startPay(b.ID, "deposit", until.Add(time.Hour), payPlan{}); !out.Found || !out.Open || out.Attempt != 1 {
		t.Errorf("open session: %+v", out)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_holds WHERE expires_at >= $1::timestamptz + interval '30 minutes'`, until); n != 0 {
		t.Error("an open session must not extend the hold again")
	}
	// Paid: nothing starts.
	seed(t, e, `UPDATE tb_payments SET status = 'paid'`)
	if out, _ := startPay(b.ID, "deposit", until, payPlan{}); out.Found {
		t.Error("a paid booking must not start another payment")
	}
}

// TestPayMaxSessionsPG: after three sessions without a payment no fourth opens.
func TestPayMaxSessionsPG(t *testing.T) {
	e := openPG(t)
	b := heldPayable(t, e)
	saveGuest(t, b, "secret-for-the-test")
	until := time.Now().Add(40 * time.Minute)
	for i, id := range []string{"cs_test_b1", "cs_test_b2", "cs_test_b3"} {
		out, err := startPay(b.ID, "deposit", until, payPlan{})
		if err != nil || !out.Found || out.Attempt != i {
			t.Fatalf("attempt %d: %+v, %v", i, out, err)
		}
		if err := recordSession(b.ID, "deposit", id, "https://checkout.stripe.com/c/pay/"+id, until, 3000, "EUR"); err != nil {
			t.Fatal(err)
		}
		seed(t, e, `UPDATE tb_payments SET status = 'expired'`)
	}
	if out, _ := startPay(b.ID, "deposit", until, payPlan{}); out.Found {
		t.Error("a fourth session must not open")
	}
}

// TestDetailsStoredNotConfirmedPG: saving the details of a payable booking
// confirms nothing and queues no mail; the stored details confirm it later.
func TestDetailsStoredNotConfirmedPG(t *testing.T) {
	e := openPG(t)
	b := heldPayable(t, e)
	saveGuest(t, b, "secret-for-the-test")
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'held' AND ref IS NULL AND email = 'ana@example.com'
		AND name = 'Ana Reis' AND details_saved_at IS NOT NULL AND token_sealed IS NOT NULL AND diet_sealed IS NOT NULL`, b.ID); n != 1 {
		t.Error("the details are not stored on the held booking")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue`); n != 0 {
		t.Errorf("%d mails queued before the payment", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_guests`); n != 0 {
		t.Errorf("%d guests created before the payment", n)
	}
	out, err := confirmStored(b.ID)
	if err != nil || out != "confirmed" {
		t.Fatalf("confirmStored = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND ref IS NOT NULL AND name = 'Ana Reis'
		AND guest_id IS NOT NULL AND token_sealed IS NOT NULL`, b.ID); n != 1 {
		t.Error("the booking is not confirmed with its stored details")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm'`); n != 1 {
		t.Error("no confirm mail queued")
	}
	if out, _ := confirmStored(b.ID); out != "duplicate" {
		t.Errorf("second confirmStored = %q, want duplicate", out)
	}
	countsMatch(t, e)
}

// TestConfirmStoredWithoutDetailsIsLapsedPG: a booking whose details were never
// saved cannot be confirmed from the payment.
func TestConfirmStoredWithoutDetailsIsLapsedPG(t *testing.T) {
	e := openPG(t)
	b := heldPayable(t, e)
	if out, err := confirmStored(b.ID); err != nil || out != "lapsed" {
		t.Errorf("confirmStored = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 0 {
		t.Error("confirmed without details")
	}
}
