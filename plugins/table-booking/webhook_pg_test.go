package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// sessionDone is a checkout.session.completed event body: the session of one
// of our rows, paid (payment mode) or set up, with the amounts Stripe reports.
type sessionDone struct {
	Event, Session, Kind, Mode string
	Booking                    int64
	Subtotal, Total            int64
	Currency, Intent, Setup    string
}

func (s sessionDone) body() string {
	if s.Currency == "" {
		s.Currency = "eur"
	}
	status := "paid"
	if s.Mode == "setup" {
		status = "no_payment_required"
	}
	return fmt.Sprintf(`{"id":%q,"type":"checkout.session.completed","data":{"object":{"id":%q,"client_reference_id":"%d","mode":%q,"payment_status":%q,
 "amount_subtotal":%d,"amount_total":%d,"currency":%q,"payment_intent":%q,"setup_intent":%q,"metadata":{"tb_kind":%q,"tb_booking":"%d"}}}}`,
		s.Event, s.Session, s.Booking, s.Mode, status, s.Subtotal, s.Total, s.Currency, s.Intent, s.Setup, s.Kind, s.Booking)
}

func post(t *testing.T, body string) (int, string) {
	t.Helper()
	res := serveStripeWebhook(webhookReq(body))
	return res.Status, res.Body
}

// payableDeposit holds and saves a booking under a 15.00 per guest deposit rule
// and records its open Checkout session cs_test_dep.
func payableDeposit(t *testing.T, e *pgEnvT) *bookingView {
	t.Helper()
	b, _ := payableDepositF(t, e)
	return b
}

// payableDepositF is payableDeposit that also returns the fake Stripe.
func payableDepositF(t *testing.T, e *pgEnvT) (*bookingView, *fakeStripe) {
	t.Helper()
	f := withFakeStripe(t, e)
	b := heldPayable(t, e)
	saveGuest(t, b, "secret-for-the-test")
	if err := recordSession(b.ID, "deposit", "cs_test_dep", "https://checkout.stripe.com/c/pay/cs_test_dep", time.Now().Add(time.Hour), 3000, "EUR"); err != nil {
		t.Fatal(err)
	}
	return b, f
}

func depositDone(b *bookingView, event string) sessionDone {
	return sessionDone{Event: event, Session: "cs_test_dep", Kind: "deposit", Mode: "payment", Booking: b.ID, Subtotal: 3000, Total: 3000, Intent: "pi_test_dep"}
}

func TestWebhookDepositConfirmsPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	if code, body := post(t, depositDone(b, "evt_dep1").body()); code != http.StatusOK || body != `{"status":"confirmed"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND ref IS NOT NULL`, b.ID); n != 1 {
		t.Error("the booking is not confirmed")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'paid' AND stripe_intent_id = 'pi_test_dep' AND amount_cents = 3000`, b.ID); n != 1 {
		t.Error("the row is not paid with its intent")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("the confirm mail is not queued once")
	}
	if len(e.mails) != 0 {
		t.Error("the webhook sent mail inline")
	}
	countsMatch(t, e)
}

func TestWebhookReplayIdempotentPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	body := depositDone(b, "evt_dep1").body()
	for i, want := range []string{`{"status":"confirmed"}`, `{"status":"duplicate"}`} {
		if code, got := post(t, body); code != http.StatusOK || got != want {
			t.Fatalf("delivery %d: %d %s", i, code, got)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm'`); n != 1 {
		t.Errorf("confirm mails queued = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_stripe_events WHERE event_id = 'evt_dep1' AND booking_id = $1`, b.ID); n != 1 {
		t.Errorf("event rows = %d", n)
	}
	// A new event for the same session (the crash window: effect done, event not
	// recorded) changes nothing either.
	if code, _ := post(t, depositDone(b, "evt_dep2").body()); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm'`); n != 1 {
		t.Errorf("confirm mails after a second event = %d", n)
	}
	countsMatch(t, e)
}

func TestWebhookCardSavedConfirmsPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, "guarantee", 2000)
	res, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, _ := bookingByToken(res.Secret, "manage")
	saveGuest(t, b, "secret-for-the-test")
	if err := setCustomer(b.ID, "cus_test_1"); err != nil {
		t.Fatal(err)
	}
	if err := recordSession(b.ID, "guarantee", "cs_test_card", "https://checkout.stripe.com/c/pay/cs_test_card", time.Now().Add(time.Hour), 0, "EUR"); err != nil {
		t.Fatal(err)
	}
	f.failPath("GET /v1/setup_intents/seti_test_1", 200, `{"status":"succeeded","customer":"cus_test_1","payment_method":"pm_test_1"}`)
	ev := sessionDone{Event: "evt_card1", Session: "cs_test_card", Kind: "guarantee", Mode: "setup", Booking: b.ID, Setup: "seti_test_1"}
	if code, body := post(t, ev.body()); code != http.StatusOK || body != `{"status":"confirmed"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND stripe_payment_method_id = 'pm_test_1'`, b.ID); n != 1 {
		t.Error("the booking is not confirmed with its card")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'saved' AND stripe_setup_intent_id = 'seti_test_1'`, b.ID); n != 1 {
		t.Error("the row is not saved")
	}
	if n := len(f.calls("POST /v1/refunds")); n != 0 {
		t.Errorf("%d refund calls for a saved card", n)
	}
	// Another customer's card is not trusted.
	seed(t, e, `UPDATE tb_payments SET status = 'pending'`)
	seed(t, e, `UPDATE tb_bookings SET status = 'held', stripe_payment_method_id = NULL WHERE id = $1`, b.ID)
	f.failPath("GET /v1/setup_intents/seti_test_2", 200, `{"status":"succeeded","customer":"cus_other","payment_method":"pm_test_2"}`)
	ev.Event, ev.Setup = "evt_card2", "seti_test_2"
	if _, body := post(t, ev.body()); body != `{"status":"ignored"}` {
		t.Errorf("a card of another customer: %s", body)
	}
}

func TestWebhookAmountMismatchRefundsPG(t *testing.T) {
	e := openPG(t)
	b, f := payableDepositF(t, e)
	ev := depositDone(b, "evt_dep1")
	ev.Subtotal, ev.Total = 2500, 2500
	if code, body := post(t, ev.body()); code != http.StatusOK || body != `{"status":"refund_due"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'refunded' AND amount_cents = 2500 AND refunded_cents = 2500 AND stripe_intent_id = 'pi_test_dep'`, b.ID); n != 1 {
		t.Error("what Stripe took is not refunded in full")
	}
	if reqs := f.calls("POST /v1/refunds"); len(reqs) != 1 || reqs[0].Form.Get("amount") != "2500" {
		t.Errorf("refund requests = %+v", reqs)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 0 {
		t.Error("a wrong amount confirmed the booking")
	}
	// Another currency is a mismatch too.
	seed(t, e, `UPDATE tb_payments SET status = 'pending', amount_cents = 3000`)
	ev = depositDone(b, "evt_dep2")
	ev.Currency = "usd"
	if _, body := post(t, ev.body()); body != `{"status":"refund_due"}` {
		t.Errorf("another currency: %s", body)
	}
}

// TestWebhookPromoSubtotalPG: a promotion code lowers the total, not the
// subtotal; the booking confirms and the row keeps what was taken.
func TestWebhookPromoSubtotalPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	ev := depositDone(b, "evt_dep1")
	ev.Total = 2400
	if _, body := post(t, ev.body()); body != `{"status":"confirmed"}` {
		t.Fatalf("%s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'paid' AND amount_cents = 2400`, b.ID); n != 1 {
		t.Error("the paid amount is not the total")
	}
}

func TestWebhookLostSlotRefundsPG(t *testing.T) {
	e := openPG(t)
	b, f := payableDepositF(t, e)
	seed(t, e, `UPDATE tb_holds SET expires_at = now() - interval '1 minute'`)
	if n, err := releaseLapsed(10); err != nil || n != 1 {
		t.Fatalf("release = %d, %v", n, err)
	}
	if code, body := post(t, depositDone(b, "evt_dep1").body()); code != http.StatusOK || body != `{"status":"refund_due"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'refunded' AND amount_cents = 3000 AND refunded_cents = 3000`, b.ID); n != 1 {
		t.Error("the payment of a lost table is not refunded")
	}
	if n := len(f.calls("POST /v1/refunds")); n != 1 {
		t.Errorf("refund calls = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'expired'`, b.ID); n != 1 {
		t.Error("the lost booking is not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'lost' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("the lost mail is not queued once")
	}
	if code, _ := post(t, depositDone(b, "evt_dep1").body()); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'lost'`); n != 1 {
		t.Errorf("lost mails after a replay = %d", n)
	}
	if n := len(f.calls("POST /v1/refunds")); n != 1 {
		t.Errorf("refund calls after a replay = %d", n)
	}
	countsMatch(t, e)
}

// TestWebhookLostCardQueuesMailOnlyPG: a saved card whose table is gone moves
// no money.
func TestWebhookLostCardQueuesMailOnlyPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, "guarantee", 2000)
	res, _ := hold(dinnerReq("19:00", 2, svc))
	b, _ := bookingByToken(res.Secret, "manage")
	saveGuest(t, b, "secret-for-the-test")
	_ = setCustomer(b.ID, "cus_test_1")
	_ = recordSession(b.ID, "guarantee", "cs_test_card", "https://checkout.stripe.com/c/pay/cs_test_card", time.Now().Add(time.Hour), 0, "EUR")
	f.failPath("GET /v1/setup_intents/seti_test_1", 200, `{"status":"succeeded","customer":"cus_test_1","payment_method":"pm_test_1"}`)
	seed(t, e, `UPDATE tb_holds SET expires_at = now() - interval '1 minute'`)
	if n, err := releaseLapsed(10); err != nil || n != 1 {
		t.Fatalf("release = %d, %v", n, err)
	}
	ev := sessionDone{Event: "evt_card1", Session: "cs_test_card", Kind: "guarantee", Mode: "setup", Booking: b.ID, Setup: "seti_test_1"}
	if _, body := post(t, ev.body()); body != `{"status":"lost"}` {
		t.Fatalf("%s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'lost' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("the lost mail is not queued")
	}
	if n := len(f.calls("POST /v1/refunds")); n != 0 {
		t.Errorf("%d refund calls: no money moved", n)
	}
}

func TestWebhookForeignSessionIgnoredPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	foreign := depositDone(b, "evt_f1")
	foreign.Session = "cs_test_unknown"
	wrongBooking := depositDone(b, "evt_f2")
	wrongBooking.Booking = b.ID + 100
	wrongKind := depositDone(b, "evt_f3")
	wrongKind.Kind = "prepaid"
	for name, body := range map[string]string{"unknown session": foreign.body(), "other booking": wrongBooking.body(), "other kind": wrongKind.body()} {
		if code, got := post(t, body); code != http.StatusOK || got != `{"status":"ignored"}` {
			t.Errorf("%s: %d %s", name, code, got)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'pending'`); n != 1 {
		t.Error("a foreign event changed the row")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 0 {
		t.Error("a foreign event confirmed a booking")
	}
}

func TestWebhookSessionExpiredKeepsHoldPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	body := fmt.Sprintf(`{"id":"evt_exp1","type":"checkout.session.expired","data":{"object":{"id":"cs_test_dep","client_reference_id":"%d","metadata":{"tb_kind":"deposit","tb_booking":"%d"}}}}`, b.ID, b.ID)
	if _, got := post(t, body); got != `{"status":"expired"}` {
		t.Fatalf("%s", got)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'expired'`); n != 1 {
		t.Error("the row is not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_holds`) + count(t, e, `SELECT count(*) FROM tb_table_claims`); n == 0 {
		t.Error("the expired event freed the hold")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'held'`, b.ID); n != 1 {
		t.Error("the booking is not held any more")
	}
}

func TestWebhookChargeRefundedNeverLowersPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	if _, body := post(t, depositDone(b, "evt_dep1").body()); body != `{"status":"confirmed"}` {
		t.Fatal(body)
	}
	refunded := func(id string, cents int64) string {
		return fmt.Sprintf(`{"id":%q,"type":"charge.refunded","data":{"object":{"id":"ch_test_1","payment_intent":"pi_test_dep","amount_refunded":%d}}}`, id, cents)
	}
	post(t, refunded("evt_r1", 1000))
	post(t, refunded("evt_r2", 400))
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE refunded_cents = 1000 AND status = 'paid'`); n != 1 {
		t.Error("a partial refund changed the row wrongly or lowered")
	}
	post(t, refunded("evt_r3", 3000))
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE refunded_cents = 3000 AND status = 'refunded'`); n != 1 {
		t.Error("a full refund did not close the row")
	}
}
