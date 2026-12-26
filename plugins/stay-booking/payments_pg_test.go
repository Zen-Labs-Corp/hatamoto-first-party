package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pgShop is the real database with a settings answer that has the Stripe keys
// and a contact, a Stripe that refunds, and a mail.send that records.
type pgShop struct {
	*pgEnvT
	fetches []string
	keys    map[string]bool // idempotency keys of the refunds, when set
	mails   []outMail
	bodies  []string // request bodies of the Stripe calls
	failing bool     // Stripe refuses every call
}

func openShop(t *testing.T) *pgShop {
	e := openPG(t)
	s := &pgShop{pgEnvT: e}
	base := callHost
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(`{"hold_minutes":30,"contact_email":"desk@hotel.example","stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"`+hookSecret+`"}`, out)
		case sdk.FnHTTPFetch:
			a := args.(map[string]any)
			s.fetches = append(s.fetches, a["method"].(string)+" "+a["url"].(string))
			if s.keys != nil {
				s.keys[a["headers"].(map[string]string)["Idempotency-Key"]] = true
			}
			if b, ok := a["body"].(string); ok {
				s.bodies = append(s.bodies, b)
			}
			if s.failing {
				return jsonInto(`{"status":400,"body":"{}"}`, out)
			}
			return jsonInto(`{"status":200,"body":"{\"id\":\"re_test_1\"}"}`, out)
		case sdk.FnMailSend:
			a := args.(map[string]any)
			s.mails = append(s.mails, outMail{To: a["to"].([]string)[0], Subject: a["subject"].(string), Text: a["text"].(string)})
			return nil
		}
		return base(fn, args, out)
	}
	return s
}

func (s *pgShop) view(t *testing.T, id int64) *bookingView {
	t.Helper()
	b, err := bookingByID(id)
	if err != nil || b == nil {
		t.Fatalf("booking %d: %v", id, err)
	}
	return b
}

func (s *pgShop) lapse(t *testing.T, id int64) {
	t.Helper()
	seed(t, s.pgEnvT, `UPDATE stay_holds SET expires_at = now() - interval '1 minute' WHERE id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, id)
	seed(t, s.pgEnvT, `UPDATE stay_nights SET expires_at = now() - interval '1 minute' WHERE hold_id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, id)
}

func TestPGPaymentStatements(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if p, err := openPayment(id); err != nil || p != nil {
		t.Fatalf("no session yet: %+v %v", p, err)
	}
	if err := recordPayment(id, "cs_test_a1", "https://checkout.stripe.com/c/pay/cs_test_a1", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if err := recordPayment(id, "cs_test_a2", "https://checkout.stripe.com/c/pay/cs_test_a2", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if p, err := openPayment(id); err != nil || p == nil || p.SessionID != "cs_test_a2" || !strings.HasPrefix(p.CheckoutURL, "https://checkout.stripe.com/") {
		t.Fatalf("newest open session: %+v %v", p, err)
	}
	if err := markPaymentExpired(newestOpen(t, id).ID); err != nil {
		t.Fatal(err)
	}
	if got := newestOpen(t, id); got.SessionID != "cs_test_a1" {
		t.Errorf("after closing the newest: %+v", got)
	}
	if err := markPaymentPaid(id, "cs_test_a1", "pi_test_9"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_test_a1' AND status = 'paid' AND payment_intent = 'pi_test_9'`); n != 1 {
		t.Error("session not paid with its payment intent")
	}
	// A paid session is never closed or refunded by the other helpers' guards.
	if err := markSessionExpired(id, "cs_test_a1"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE status = 'paid'`); n != 1 {
		t.Error("a paid session was closed")
	}
	if err := markPaymentPaid(id, "cs_test_a2", "not-an-intent"); err != nil { // a bad id is stored as none
		t.Fatal(err)
	}
	// The pay plan of a held booking, and only of a held one.
	if ok, err := setPayPlan(id, payPlan{Mode: "pay_at_hotel", Balance: 20000}); !ok || err != nil {
		t.Fatalf("setPayPlan = %v %v", ok, err)
	}
	if b := s.view(t, id); b.PayMode != "pay_at_hotel" || b.PayNowCents != 0 || b.BalanceCents != 20000 {
		t.Errorf("booking = %+v", b)
	}
	if got, err := confirmBooking(id, 0, "EUR"); err != nil || got != outConfirmed {
		t.Fatalf("confirm = %q %v", got, err)
	}
	if ok, _ := setPayPlan(id, payPlan{Mode: "full", PayNow: 1}); ok {
		t.Error("a confirmed booking's plan changed")
	}
	if ok, _ := flagAttention(id, "x"); ok {
		t.Error("a confirmed booking was flagged")
	}
	if ok, _ := reviveBooking(id, 1, 1); ok {
		t.Error("a confirmed booking was revived")
	}
}

func newestOpen(t *testing.T, id int64) *paymentView {
	t.Helper()
	got, err := openPayment(id)
	if err != nil || got == nil {
		t.Fatalf("open payment: %+v %v", got, err)
	}
	return got
}

// A payment that arrives after the hold lapsed takes the room again when it is
// free, on real Postgres: the new hold is the inventory's, the nights are the
// booking's, nothing is booked twice.
func TestPGLatePaymentRetakes(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_late1", "https://checkout.stripe.com/c/pay/cs_test_late1", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	s.lapse(t, id)
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET status = 'expired' WHERE id = $1`, id) // the expiry job came first

	out, err := completeStripe(s.view(t, id), "cs_test_late1", "pi_test_late1", 20000, "eur")
	if err != nil || out != outConfirmedLate {
		t.Fatalf("outcome %q %v", out, err)
	}
	b := s.view(t, id)
	if b.Status != "confirmed" || b.PaidCents != 20000 {
		t.Errorf("booking = %+v", b)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, id); n != 2 {
		t.Errorf("%d nights of the booking, want 2", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights`) + count(t, s.pgEnvT, `SELECT count(*) FROM stay_holds`); n != 2 {
		t.Errorf("%d nights and holds in all, want the 2 booked nights", n)
	}
	// The same payment again is a duplicate and changes nothing.
	if out, err := completeStripe(s.view(t, id), "cs_test_late1", "pi_test_late1", 20000, "eur"); err != nil || out != outDuplicate {
		t.Errorf("second delivery = %q %v", out, err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'confirm'`); n != 1 {
		t.Errorf("%d confirmation mails queued", n)
	}
	if len(s.fetches) != 0 {
		t.Errorf("refunded a booking that was confirmed: %v", s.fetches)
	}
}

func TestPGLatePaymentRefundsWhenTaken(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_late2", "https://checkout.stripe.com/c/pay/cs_test_late2", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if _, err := saveGuest(id, guestIn{Name: "Ana Lopez", Email: "ana@example.com"}); err != nil {
		t.Fatal(err)
	}
	s.lapse(t, id)
	other, err := hold(stayReq(rt, plan, "2027-06-01", "2027-06-03")) // another guest takes the room
	if err != nil || other.Status != "held" {
		t.Fatalf("other guest: %+v %v", other, err)
	}
	out, err := completeStripe(s.view(t, id), "cs_test_late2", "pi_test_late2", 20000, "eur")
	if err != nil || out != outRefunded {
		t.Fatalf("outcome %q %v", out, err)
	}
	b := s.view(t, id)
	if b.Status != "attention" || b.Problem != problemLatePayment {
		t.Errorf("booking = %+v", b)
	}
	if len(s.fetches) != 1 || s.fetches[0] != "POST https://api.stripe.com/v1/refunds" {
		t.Errorf("fetches = %v", s.fetches)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id IS NOT NULL`); n != 0 {
		t.Errorf("%d nights booked for a refunded booking", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_holds WHERE id = $1`, other.HoldID); n != 1 {
		t.Error("the other guest's hold was touched")
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_test_late2' AND status = 'refunded' AND refund_id = 're_test_1' AND refunded_cents = 20000`); n != 1 {
		t.Error("refund not recorded")
	}
	var kinds []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(kind ORDER BY id), '[]'::jsonb) FROM stay_mail_queue`, &kinds); err != nil || strings.Join(kinds, ",") != "owner_alert,late_refund" {
		t.Errorf("mails = %v %v", kinds, err)
	}
	// A repeated delivery tries the refund again under the same key and records nothing twice.
	if out, err := completeStripe(s.view(t, id), "cs_test_late2", "pi_test_late2", 20000, "eur"); err != nil || out != outRefunded {
		t.Errorf("retry = %q %v", out, err)
	}
}

// The webhook route on real Postgres: signature, idempotence, confirmation.
func TestPGWebhookConfirmsOnce(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	payCode := s.view(t, id).PayCode
	if err := recordPayment(id, "cs_test_hook1", "https://checkout.stripe.com/c/pay/cs_test_hook1", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	body := func(evt string) string {
		return `{"id":"` + evt + `","type":"checkout.session.completed","data":{"object":{"id":"cs_test_hook1","client_reference_id":"` + payCode +
			`","payment_status":"paid","amount_total":20000,"currency":"eur","payment_intent":"pi_test_hook1"}}}`
	}
	if code, out := postHook(t, signedHook(body("evt_x"))); code != 200 || out != `{"status":"confirmed"}` {
		t.Fatalf("first delivery: %d %s", code, out)
	}
	if code, out := postHook(t, signedHook(body("evt_x"))); code != 200 || out != `{"status":"duplicate"}` {
		t.Errorf("replay: %d %s", code, out)
	}
	if code, out := postHook(t, signedHook(body("evt_y"))); code != 200 || out != `{"status":"duplicate"}` {
		t.Errorf("a second event of the paid session: %d %s", code, out)
	}
	if b := s.view(t, id); b.Status != "confirmed" || b.PaidCents != 20000 {
		t.Errorf("booking = %+v", b)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_webhook_events`); n != 2 {
		t.Errorf("%d events recorded, want 2", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue`); n != 2 { // confirm and owner_new, once
		t.Errorf("%d mails queued, want 2", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE status = 'paid' AND payment_intent = 'pi_test_hook1'`); n != 1 {
		t.Error("payment not marked paid")
	}
	// A wrong amount flags the booking and mails nobody.
	id2, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-07-01", "2027-07-03", nil)
	pc2 := s.view(t, id2).PayCode
	if err := recordPayment(id2, "cs_test_hook2", "https://checkout.stripe.com/c/pay/cs_test_hook2", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	bad := strings.NewReplacer("cs_test_hook1", "cs_test_hook2", payCode, pc2, "20000", "100").Replace(body("evt_z"))
	if code, out := postHook(t, signedHook(bad)); code != 200 || out != `{"status":"mismatch"}` {
		t.Errorf("mismatch: %d %s", code, out)
	}
	if b := s.view(t, id2); b.Status != "attention" || b.Problem != "amount_mismatch" {
		t.Errorf("booking = %+v", b)
	}
}

// The mail queue on real Postgres: claim, send once, mark, delete.
func TestPGMailDrain(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if _, err := saveGuest(id, guestIn{Name: "Ana Lopez", Email: "ana@example.com"}); err != nil {
		t.Fatal(err)
	}
	// Queued before the confirmation: nothing may go out.
	if err := enqueueMail(mailConfirm, id, ""); err != nil {
		t.Fatal(err)
	}
	if err := drainMail(func() bool { return false }, 10); err != nil || len(s.mails) != 0 {
		t.Fatalf("mail before the confirmation: %v %v", err, s.mails)
	}
	if got, err := confirmBooking(id, 20000, "EUR"); err != nil || got != outConfirmed {
		t.Fatalf("confirm = %q %v", got, err)
	}
	for _, kind := range []string{mailConfirm, mailOwnerNew} {
		if err := enqueueMail(kind, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	if q, err := claimMail(); err != nil || q == nil || q.Kind != mailConfirm {
		t.Fatalf("claim = %+v %v", q, err)
	}
	if q, _ := claimMail(); q == nil || q.Kind != mailOwnerNew { // the first is leased
		t.Errorf("a leased entry was claimed again: %+v", q)
	}
	seed(t, s.pgEnvT, `UPDATE stay_mail_queue SET next_at = now()`)
	if err := drainMail(func() bool { return false }, 10); err != nil {
		t.Fatal(err)
	}
	if len(s.mails) != 2 || s.mails[0].To != "ana@example.com" || s.mails[1].To != "desk@hotel.example" {
		t.Fatalf("mails = %+v", s.mails)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue`); n != 0 {
		t.Errorf("%d queue rows left", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND mailed_at IS NOT NULL`, id); n != 1 {
		t.Error("the confirmation is not marked sent")
	}
	if !strings.HasPrefix(s.mails[0].Subject, "Booking confirmed ") || !strings.Contains(s.mails[0].Text, "Booking: "+s.view(t, id).Code) {
		t.Errorf("mail = %+v", s.mails[0])
	}
}

// The crash between the confirmation and the queuing of its mail, on real
// Postgres: the repeated delivery queues the guest's mail once, however often
// it comes, and not at all once it was sent.
func TestPGConfirmationMailAfterCrash(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_crash1", "https://checkout.stripe.com/c/pay/cs_test_crash1", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if _, err := saveGuest(id, guestIn{Name: "Ana Lopez", Email: "ana@example.com"}); err != nil {
		t.Fatal(err)
	}
	// The first delivery confirmed the booking and died before queuing any mail.
	if out, err := confirmBooking(id, 20000, "EUR"); err != nil || out != outConfirmed {
		t.Fatalf("confirm = %q %v", out, err)
	}
	for i := 0; i < 3; i++ {
		out, err := completeStripe(s.view(t, id), "cs_test_crash1", "pi_test_crash1", 20000, "eur")
		if err != nil || out != outDuplicate {
			t.Fatalf("delivery %d = %q %v", i+1, out, err)
		}
		if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'confirm' AND ref_id = $1`, id); n != 1 {
			t.Fatalf("delivery %d: %d confirmation mails queued, want 1", i+1, n)
		}
	}
	if err := drainMail(func() bool { return false }, 10); err != nil {
		t.Fatal(err)
	}
	if len(s.mails) != 1 || s.mails[0].To != "ana@example.com" || !strings.Contains(s.mails[0].Subject, "Booking confirmed") {
		t.Fatalf("mails sent = %+v", s.mails)
	}
	// Sent: another delivery queues nothing.
	if _, err := completeStripe(s.view(t, id), "cs_test_crash1", "pi_test_crash1", 20000, "eur"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'confirm'`); n != 0 {
		t.Errorf("%d confirmation mails queued after it was sent", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND mailed_at IS NOT NULL`, id); n != 1 {
		t.Error("mailed_at not set")
	}
}

// A session the books closed but Stripe did not (its expire call failed) and
// that is paid later keeps its payment intent, so a cancel can refund it.
func TestPGPaidAfterLocalExpiryKeepsIntent(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_exp1", "https://checkout.stripe.com/c/pay/cs_test_exp1", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if err := markSessionExpired(id, "cs_test_exp1"); err != nil {
		t.Fatal(err)
	}
	if err := markPaymentPaid(id, "cs_test_exp1", "pi_test_exp1"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_test_exp1' AND status = 'paid' AND payment_intent = 'pi_test_exp1'`); n != 1 {
		t.Fatal("a session closed in the books was not stored as paid with its intent")
	}
	if p, err := paidPayments(id); err != nil || len(p) != 1 || p[0].PaymentIntent != "pi_test_exp1" {
		t.Errorf("paidPayments = %+v %v", p, err)
	}
}

// The expiry job closes a session in the books only when Stripe closed it.
func TestPGExpiryKeepsSessionOpenWhenStripeRefuses(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_exp2", "https://checkout.stripe.com/c/pay/cs_test_exp2", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	s.lapse(t, id)
	shop := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnHTTPFetch {
			return jsonInto(`{"status":400,"body":"{}"}`, out) // Stripe: the session is complete
		}
		return shop(fn, args, out)
	}
	if err := expireHeldBookings(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_test_exp2' AND status = 'open'`); n != 1 {
		t.Error("a session Stripe did not close was closed in the books")
	}
}

// A card session paid on a booking confirmed another way (pay at hotel after a
// session was opened, or a second session of a restart) is recorded and paid
// back in full under a key of its own session; the owner is told; the booking
// keeps its state. A repeated delivery refunds nothing again.
func TestPGSecondPaidSessionIsRefunded(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	for _, cs := range []string{"cs_test_sa", "cs_test_sb"} {
		if err := recordPayment(id, cs, "https://checkout.stripe.com/c/pay/"+cs, 20000, "EUR", payKindDeposit); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := setPayPlan(id, payPlan{Mode: "pay_at_hotel", Balance: 20000}); !ok || err != nil {
		t.Fatalf("setPayPlan = %v %v", ok, err)
	}
	if out, err := confirmBooking(id, 0, "EUR"); err != nil || out != outConfirmed {
		t.Fatalf("confirm = %q %v", out, err)
	}
	keys := map[string]bool{}
	s.keys = keys
	for _, cs := range []string{"cs_test_sa", "cs_test_sb"} {
		out, err := completeStripe(s.view(t, id), cs, "pi_"+cs, 20000, "eur")
		if err != nil || out != outRefunded {
			t.Fatalf("%s: outcome %q %v", cs, out, err)
		}
		if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = $1 AND status = 'refunded' AND refunded_cents = 20000 AND payment_intent = $2`, cs, "pi_"+cs); n != 1 {
			t.Errorf("%s: refund not recorded", cs)
		}
	}
	if len(keys) != 2 {
		t.Errorf("refund keys = %v, want one per session", keys)
	}
	if b := s.view(t, id); b.Status != "confirmed" || b.PaidCents != 0 {
		t.Errorf("booking = %+v", b)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'owner_alert'`); n != 1 { // one alert per booking is queued
		t.Errorf("%d owner alerts", n)
	}
	calls := len(s.fetches)
	if out, err := completeStripe(s.view(t, id), "cs_test_sa", "pi_cs_test_sa", 20000, "eur"); err != nil || out != outRefunded || len(s.fetches) != calls {
		t.Errorf("repeat = %q %v, %d new calls", out, err, len(s.fetches)-calls)
	}
}

// The session that confirmed a booking is a duplicate when it is delivered
// again, never a refund.
func TestPGOwnSessionRepeatIsNotRefunded(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", nil)
	if err := recordPayment(id, "cs_test_own", "https://checkout.stripe.com/c/pay/cs_test_own", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if out, err := completeStripe(s.view(t, id), "cs_test_own", "pi_test_own", 20000, "eur"); err != nil || out != outConfirmed {
		t.Fatalf("first = %q %v", out, err)
	}
	if out, err := completeStripe(s.view(t, id), "cs_test_own", "pi_test_own", 20000, "eur"); err != nil || out != outDuplicate {
		t.Errorf("repeat = %q %v", out, err)
	}
	if len(s.fetches) != 0 {
		t.Errorf("refunded the paying session: %v", s.fetches)
	}
}

// While a booking is expired its extras are not counted, so another guest can
// take the last one. A late payment for the first booking must not bring its
// extra back over the cap: nothing is confirmed, the payment is refunded in
// full and the owner is told.
func TestPGLatePaymentRefundsWhenExtraTaken(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 2)
	parking := pgExtra(t, s.pgEnvT, "parking", 1)
	id, _, full := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", []extra{parking})
	if full {
		t.Fatal("first booking refused")
	}
	b := s.view(t, id)
	if err := recordPayment(id, "cs_test_x1", "https://checkout.stripe.com/c/pay/cs_test_x1", b.PayNowCents, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	s.lapse(t, id)
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET status = 'expired', guest_email = 'guest@example.test' WHERE id = $1`, id)
	if _, _, full := pgBooking(t, s.pgEnvT, rt, plan, "2027-06-01", "2027-06-03", []extra{parking}); full {
		t.Fatal("the last parking space of an expired booking was not free")
	}
	out, err := completeStripe(s.view(t, id), "cs_test_x1", "pi_test_x1", b.PayNowCents, "eur")
	if err != nil || out != outRefunded {
		t.Fatalf("outcome %q %v", out, err)
	}
	if got := s.view(t, id); got.Status != "attention" || got.Problem != problemLatePayment {
		t.Errorf("booking = %+v", got)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, id); n != 0 {
		t.Errorf("%d nights booked for a refunded booking", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE expires_at > now() OR booking_id IS NOT NULL`); n != 2 { // the other guest's two nights only
		t.Errorf("%d live nights, want the other booking's 2", n)
	}
	if len(s.fetches) != 1 || s.fetches[0] != "POST https://api.stripe.com/v1/refunds" {
		t.Errorf("fetches = %v", s.fetches)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'owner_alert' AND ref_id = $1`, id); n != 1 {
		t.Error("the owner was not told")
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = $2 AND ref_id = $1`, id, mailExtrasRefund); n != 1 {
		t.Error("the guest got no mail of their own for the extra")
	}
}

// A second paid session whose refund fails must not become the booking's paying
// payment: a cancel before the retry refunds the session that paid, and the
// retried refund then goes through for the surplus one.
func TestPGSurplusSessionIsNotThePayingOne(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1)
	id := confirmedPG(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_test_pa")
	if err := recordPayment(id, "cs_test_pb", "https://checkout.stripe.com/c/pay/cs_test_pb", 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	s.failing = true
	if _, err := completeStripe(s.view(t, id), "cs_test_pb", "pi_test_pb", 20000, "eur"); err == nil {
		t.Fatal("the failed refund was not reported")
	}
	s.failing, s.bodies = false, nil
	if res, err := cancelBooking(id, "guest"); err != nil || res.Outcome != cancelDone {
		t.Fatalf("cancel = %+v %v", res, err)
	}
	if len(s.bodies) != 1 || !strings.Contains(s.bodies[0], "pi_test_pa") {
		t.Fatalf("the cancel refunded %v, want the paying session's pi_test_pa", s.bodies)
	}
	s.bodies = nil
	if out, err := completeStripe(s.view(t, id), "cs_test_pb", "pi_test_pb", 20000, "eur"); err != nil || out != outRefunded {
		t.Fatalf("retry = %q %v", out, err)
	}
	if len(s.bodies) != 1 || !strings.Contains(s.bodies[0], "pi_test_pb") {
		t.Errorf("the retry refunded %v, want pi_test_pb", s.bodies)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 20000`, id); n != 2 {
		t.Errorf("%d refunded payments, want both", n)
	}
}

// The single-use form token, the cap of live unpaid holds and the pay at hotel
// count, against real Postgres.
func TestPGHoldAbuseLimits(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 1) // one active unit: automatic cap 3
	if first, err := consumeFormToken("1800000000000.aa"); err != nil || !first {
		t.Fatalf("first use = %v %v", first, err)
	}
	if first, err := consumeFormToken("1800000000000.aa"); err != nil || first {
		t.Errorf("second use = %v %v", first, err)
	}
	if first, _ := consumeFormToken("1800000000001.bb"); !first {
		t.Error("another token was refused")
	}
	// A token past its expiry is dropped by the next use.
	seed(t, s.pgEnvT, `INSERT INTO stay_meta (key, value) VALUES ('ft:old', '1')`)
	if _, err := consumeFormToken("1800000000002.cc"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_meta WHERE key = 'ft:old'`); n != 0 {
		t.Error("an expired used-token row stayed")
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_meta WHERE key LIKE 'ft:%'`); n != 3 {
		t.Errorf("%d used tokens kept, want 3", n)
	}

	base := defaultSettings()
	for i := range 3 {
		if full, err := holdCapReached(base, rt); err != nil || full {
			t.Fatalf("cap reached with %d held: %v %v", i, full, err)
		}
		in := "2027-0" + string(rune('6'+i)) + "-01"
		out := "2027-0" + string(rune('6'+i)) + "-03"
		pgBooking(t, s.pgEnvT, rt, plan, in, out, nil)
	}
	if full, err := holdCapReached(base, rt); err != nil || !full {
		t.Errorf("3 live holds on 1 unit: full = %v %v", full, err)
	}
	// Automatic: the holds of one room type never lock another.
	seed(t, s.pgEnvT, `INSERT INTO stay_room_types (id, slug, name, max_adults) VALUES ('rt-2', 'second', 'Second', 2)`)
	seed(t, s.pgEnvT, `INSERT INTO stay_units (room_type_id, label) VALUES ('rt-2', '201')`)
	if full, err := holdCapReached(base, "rt-2"); err != nil || full {
		t.Errorf("another room type locked by the first: full = %v %v", full, err)
	}
	base.MaxUnpaidHolds = 10
	if full, _ := holdCapReached(base, rt); full {
		t.Error("the setting did not raise the cap")
	}
	base.MaxUnpaidHolds = 3 // a setting counts the whole site
	if full, _ := holdCapReached(base, "rt-2"); !full {
		t.Error("the setting is not site-wide")
	}

	id := count(t, s.pgEnvT, `SELECT id FROM stay_bookings ORDER BY id LIMIT 1`)
	if n, err := hotelPayCount("Ana@Example.com"); err != nil || n != 0 {
		t.Fatalf("count = %d %v", n, err)
	}
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET guest_email = 'ana@example.com', pay_mode = 'pay_at_hotel', status = 'cancelled', confirmed_at = now() WHERE id = $1`, id)
	if n, _ := hotelPayCount("Ana@Example.com"); n != 1 {
		t.Errorf("count = %d, want 1 (case ignored, cancelled counted)", n)
	}
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET confirmed_at = now() - interval '2 days' WHERE id = $1`, id)
	if n, _ := hotelPayCount("ana@example.com"); n != 0 {
		t.Errorf("count = %d, want 0 after a day", n)
	}
}
