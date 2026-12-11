package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// sessionEvent is a checkout.session.completed or .expired event for the
// session of a booking.
func sessionEvent(id, typ, session, ref, kind, mode string, amount int64, cur, intent string) string {
	obj := map[string]any{"id": session, "client_reference_id": ref, "mode": mode, "payment_status": "paid",
		"amount_total": amount, "currency": cur, "metadata": map[string]any{"sbk_kind": kind, "sbk_ref": ref}}
	if intent != "" {
		obj["payment_intent"] = intent
	}
	if mode == "setup" {
		obj["payment_status"] = "no_payment_required"
		obj["setup_intent"] = "seti_fake1"
	}
	return hookBody(id, typ, obj)
}

func refOf(t *testing.T, id int64) string {
	t.Helper()
	var r struct{ R string }
	if err := dbJSON(`SELECT jsonb_build_object('r', ref) FROM sbk_bookings WHERE id = $1`, &r, id); err != nil {
		t.Fatal(err)
	}
	return r.R
}

func deliver(t *testing.T, body string) (int, string) {
	t.Helper()
	return hookStatus(t, hookReq(body))
}

// paidDeposit starts the payment of a deposit booking and returns what an
// event for its session needs.
func paidDeposit(t *testing.T) (e *pgEnvT, fs *fakeStripe, tok string, id int64, ref string) {
	t.Helper()
	e, fs, tok, id = depositSalon(t)
	e.settings = withKeys(`{"contact_email":"` + ownerMail + `"}`)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	return e, fs, tok, id, refOf(t, id)
}

func TestWebhookDepositConfirmsOnce(t *testing.T) {
	e, _, _, id, ref := paidDeposit(t)
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held'`, id); n != 1 {
		t.Fatal("the booking is not held before the payment")
	}
	code, word := deliver(t, sessionEvent("evt_dep1", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_fake1"))
	if code != http.StatusOK || word != "confirmed" {
		t.Fatalf("event = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND paid_cents = 2000 AND cells_taken = cells_wanted AND cells_taken > 0`, id); n != 1 {
		t.Error("the booking is not confirmed and paid")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'deposit' AND status = 'paid' AND stripe_session_id = 'cs_test_fake1'
      AND stripe_intent_id = 'pi_fake1' AND amount_cents = 2000 AND currency = 'EUR' AND checkout_url IS NOT NULL`, id); n != 1 {
		t.Error("the payment row is not as expected")
	}
	// Only Stripe ids are kept: no email, name or card text anywhere in the row.
	if n := count(t, e, `SELECT count(*) FROM sbk_payments p WHERE p::text ~* '(@|ana lopez|example)'`); n != 0 {
		t.Error("the payment row keeps personal data")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'confirmation' OR (kind = 'owner_notice' AND ref = $1 || ':new')`, itoa(id)); n != 2 {
		t.Errorf("%d mails, want the confirmation and the owner notice", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_webhook_events WHERE event_id = 'evt_dep1' AND outcome = 'confirmed' AND booking_id = $1`, id); n != 1 {
		t.Error("the event is not recorded")
	}
}

func TestWebhookReplayNoop(t *testing.T) {
	e, _, _, id, ref := paidDeposit(t)
	ev := sessionEvent("evt_dep1", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_fake1")
	deliver(t, ev)
	rows := count(t, e, `SELECT count(*) FROM sbk_payments`)
	mails := count(t, e, `SELECT count(*) FROM sbk_mail_queue`)
	if code, word := deliver(t, ev); code != http.StatusOK || word != "duplicate" {
		t.Errorf("replay = %d %q", code, word)
	}
	if count(t, e, `SELECT count(*) FROM sbk_payments`) != rows || count(t, e, `SELECT count(*) FROM sbk_mail_queue`) != mails ||
		count(t, e, `SELECT count(*) FROM sbk_webhook_events`) != 1 {
		t.Error("a replay changed the books")
	}
	// A second event id for the same session confirms nothing again either.
	if _, word := deliver(t, sessionEvent("evt_dep2", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_fake1")); word != "confirmed" {
		t.Errorf("a new event of a paid session = %q", word)
	}
	if count(t, e, `SELECT count(*) FROM sbk_mail_queue`) != mails {
		t.Error("a second event queued mail again")
	}
	_ = id
}

func TestWebhookForeignSessionIgnored(t *testing.T) {
	e, _, _, id, ref := paidDeposit(t)
	for name, ev := range map[string]string{
		"other session": sessionEvent("evt_a", "checkout.session.completed", "cs_test_other", ref, "deposit", "payment", 2000, "eur", "pi_x1"),
		"other kind":    sessionEvent("evt_b", "checkout.session.completed", "cs_test_fake1", ref, "fee", "payment", 2000, "eur", "pi_x2"),
		"no metadata":   hookBody("evt_c", "checkout.session.completed", map[string]any{"id": "cs_test_fake1", "client_reference_id": ref, "payment_status": "paid", "mode": "payment"}),
		"setup mode":    sessionEvent("evt_d", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "setup", 0, "eur", ""),
	} {
		if code, word := deliver(t, ev); code != http.StatusOK || word != "ignored" {
			t.Errorf("%s = %d %q", name, code, word)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held' AND paid_cents = 0`, id); n != 1 {
		t.Error("a foreign event changed the booking")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status = 'pending'`); n != 1 {
		t.Error("a foreign event changed the payment row")
	}
}

func TestWebhookRefMismatchIgnored(t *testing.T) {
	e, _, _, id, _ := paidDeposit(t)
	if code, word := deliver(t, sessionEvent("evt_a", "checkout.session.completed", "cs_test_fake1", "SB-NOTOURS1", "deposit", "payment", 2000, "eur", "pi_x1")); code != http.StatusOK || word != "ignored" {
		t.Errorf("ref mismatch = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held'`, id); n != 1 {
		t.Error("a ref mismatch confirmed the booking")
	}
}

func TestWebhookAmountMismatchRefunds(t *testing.T) {
	for name, c := range map[string]struct {
		amount int64
		cur    string
	}{"amount": {1500, "eur"}, "currency": {2000, "usd"}} {
		t.Run(name, func(t *testing.T) {
			e, fs, _, id, ref := paidDeposit(t)
			if code, word := deliver(t, sessionEvent("evt_m", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", c.amount, c.cur, "pi_m1")); code != http.StatusOK || word != "refund_due" {
				t.Fatalf("mismatch = %d %q", code, word)
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired' AND paid_cents = 0`, id); n != 1 {
				t.Error("a mismatch confirmed or kept the booking")
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status = 'refunded' AND stripe_intent_id = 'pi_m1' AND amount_cents = $1 AND currency = upper($2)`, c.amount, c.cur); n != 1 {
				t.Error("the row does not carry what was charged")
			}
			if calls := fs.calls(refunds); len(calls) != 1 || calls[0].Form.Get("amount") != itoa(c.amount) || calls[0].Form.Get("payment_intent") != "pi_m1" {
				t.Errorf("refund calls = %+v, want all that was charged", calls)
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'owner_notice' AND ref = $1 || ':refunded' AND to_email = $2`, itoa(id), ownerMail); n != 1 {
				t.Error("no owner notice")
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n != 0 {
				t.Error("cells were taken")
			}
		})
	}
}

func TestWebhookSetupSavesCard(t *testing.T) {
	e := holdSalon(t)
	fs := withFakeStripe(t, e)
	e.settings = withKeys(`{"contact_email":"` + ownerMail + `"}`)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	ref := refOf(t, id)
	fs.failPath("GET /v1/setup_intents/seti_fake1", 200, `{"status":"succeeded","customer":"cus_fake1","payment_method":"pm_fake1"}`)
	if code, word := deliver(t, sessionEvent("evt_s1", "checkout.session.completed", "cs_test_fake2", ref, "card", "setup", 0, "", "")); code != http.StatusOK || word != "confirmed" {
		t.Fatalf("setup = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND stripe_customer_id = 'cus_fake1'
      AND stripe_payment_method_id = 'pm_fake1' AND fee_agreed_at IS NOT NULL AND noshow_fee_cents = 3000 AND paid_cents = 0`, id); n != 1 {
		t.Error("the booking does not hold the card and the fee")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'card' AND status = 'saved' AND amount_cents = 0`, id); n != 1 {
		t.Error("the card row is not saved")
	}
}

func TestWebhookSetupOfAnotherCustomerIgnored(t *testing.T) {
	e := holdSalon(t)
	fs := withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	fs.failPath("GET /v1/setup_intents/seti_fake1", 200, `{"status":"succeeded","customer":"cus_other","payment_method":"pm_fake1"}`)
	if _, word := deliver(t, sessionEvent("evt_s1", "checkout.session.completed", "cs_test_fake2", refOf(t, id), "card", "setup", 0, "", "")); word != "ignored" {
		t.Errorf("word = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held' AND stripe_payment_method_id IS NULL`, id); n != 1 {
		t.Error("a card of another customer was kept")
	}
	// Stripe being down is a 503, so Stripe sends the event again.
	fs.failPath("GET /v1/setup_intents/seti_fake1", 503, `{}`)
	if code, _ := deliver(t, sessionEvent("evt_s2", "checkout.session.completed", "cs_test_fake2", refOf(t, id), "card", "setup", 0, "", "")); code != http.StatusServiceUnavailable {
		t.Errorf("stripe down = %d, want 503", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_webhook_events`); n != 1 {
		t.Error("a failed event was recorded")
	}
}

func TestWebhookExpiredFreesSlot(t *testing.T) {
	e, _, _, id, ref := paidDeposit(t)
	// Another client cannot take the slot while the session is open.
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathSlots {
		t.Fatalf("the slot was free while paying: %s", u)
	}
	if code, word := deliver(t, sessionEvent("evt_x", "checkout.session.expired", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "")); code != http.StatusOK || word != "expired" {
		t.Fatalf("expired = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired'`, id); n != 1 {
		t.Error("the booking is not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status = 'expired'`); n != 1 {
		t.Error("the row is not expired")
	}
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathDetails {
		t.Errorf("the slot is not free after the session expired: %s", u)
	}
}

func TestWebhookExpiredOldSessionKeepsRestartedBooking(t *testing.T) {
	e, _, tok, id, ref := paidDeposit(t)
	seed(t, e, `UPDATE sbk_payments SET session_expires_at = now() + interval '1 minute'`)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}}) // the old session is near its end: a restart
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status = 'pending'`); n != 2 {
		t.Fatalf("%d pending rows after the restart", n)
	}
	if _, word := deliver(t, sessionEvent("evt_x", "checkout.session.expired", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "")); word != "closed" {
		t.Errorf("old session expired = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'held'`, id); n != 1 {
		t.Error("the old session's event ended a booking that is being paid again")
	}
}

func TestWebhookLateAfterCronRevives(t *testing.T) {
	e, _, _, id, ref := paidDeposit(t)
	lapse(t, e)
	if err := expireHeld(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired'`, id); n != 1 {
		t.Fatal("the cron did not expire the booking")
	}
	if code, word := deliver(t, sessionEvent("evt_l", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_late1")); code != http.StatusOK || word != "confirmed" {
		t.Fatalf("late = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND paid_cents = 2000`, id); n != 1 {
		t.Error("the paid booking was not revived")
	}
}

func TestWebhookLateSlotTakenRefunds(t *testing.T) {
	e, fs, _, id, ref := paidDeposit(t)
	lapse(t, e)
	if err := expireHeld(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	other := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 9) // takes the free time
	if _, err := confirmBooking(other, ""); err != nil {
		t.Fatal(err)
	}
	if code, word := deliver(t, sessionEvent("evt_l", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_late1")); code != http.StatusOK || word != "refund_due" {
		t.Fatalf("late, slot taken = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired'`, id); n != 1 {
		t.Error("the booking is not left expired")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND stripe_intent_id = 'pi_late1' AND refunded_cents = 2000`, id); n != 1 {
		t.Error("the money is not given back in full")
	}
	if calls := fs.calls(refunds); len(calls) != 1 || calls[0].Form.Get("amount") != "2000" {
		t.Errorf("refund calls = %+v", calls)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'owner_notice' AND ref = $1 || ':refunded'`, itoa(id)); n != 1 {
		t.Error("no owner notice")
	}
	env, err := loadMailEnv()
	if err != nil {
		t.Fatal(err)
	}
	m, ok, err := compose(mailOwner, itoa(id)+":refunded", ownerMail, env)
	if err != nil || !ok || !strings.HasPrefix(m.Subject, "Payment refunded: ") || !strings.Contains(m.Text, "refunded in full") {
		t.Errorf("owner notice = %+v %v %v", m, ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed'`, other); n != 1 {
		t.Error("the other client lost the slot")
	}
}

func TestChargeRefundedReconciles(t *testing.T) {
	e, _, _, id, ref := paidDeposit(t)
	deliver(t, sessionEvent("evt_dep1", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 2000, "eur", "pi_fake1"))
	refund := func(evt string, amount int64) string {
		_, word := deliver(t, hookBody(evt, "charge.refunded", map[string]any{"id": "ch_1", "payment_intent": "pi_fake1", "amount_refunded": amount}))
		return word
	}
	if w := refund("evt_r1", 500); w != "reconciled" {
		t.Errorf("partial = %q", w)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'paid' AND refunded_cents = 500`, id); n != 1 {
		t.Error("the partial refund is not recorded")
	}
	refund("evt_r2", 2000)
	refund("evt_r3", 500) // an older event arriving late lowers nothing
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 2000`, id); n != 1 {
		t.Error("the full refund is not recorded")
	}
	if w := refund("evt_r4", 100); w != "reconciled" {
		t.Logf("unknown-state refund = %q", w)
	}
	if _, word := deliver(t, hookBody("evt_r5", "charge.refunded", map[string]any{"id": "ch_2", "payment_intent": "pi_unknown", "amount_refunded": 5})); word != "ignored" {
		t.Errorf("a charge that is not ours = %q", word)
	}
}

func TestWebhookFeeEvents(t *testing.T) {
	e, _, _, id, _ := paidDeposit(t)
	seed(t, e, `UPDATE sbk_bookings SET status = 'no_show' WHERE id = $1`, id)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, method, stripe_intent_id, amount_cents, currency, status)
      VALUES ($1, 'fee', 'card', 'pi_fee1', 3000, 'EUR', 'pending')`, id)
	if _, word := deliver(t, hookBody("evt_f1", "payment_intent.succeeded", map[string]any{"id": "pi_fee1"})); word != "fee_paid" {
		t.Errorf("succeeded = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE stripe_intent_id = 'pi_fee1' AND status = 'paid'`); n != 1 {
		t.Error("the fee is not paid")
	}
	seed(t, e, `UPDATE sbk_payments SET status = 'refunded' WHERE stripe_intent_id = 'pi_fee1'`)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, method, stripe_intent_id, amount_cents, currency, status)
      VALUES ($1, 'fee', 'card', 'pi_fee2', 3000, 'EUR', 'pending')`, id)
	if _, word := deliver(t, hookBody("evt_f2", "payment_intent.payment_failed", map[string]any{"id": "pi_fee2"})); word != "fee_failed" {
		t.Errorf("failed = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE stripe_intent_id = 'pi_fee2' AND status = 'failed'`); n != 1 {
		t.Error("the fee is not failed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'no_show_fee'`); n != 1 {
		t.Error("the fee mail is not queued once")
	}
	// A deposit's intent is never touched by the fee events.
	if _, word := deliver(t, hookBody("evt_f3", "payment_intent.succeeded", map[string]any{"id": "pi_unknown"})); word != "ignored" {
		t.Errorf("unknown intent = %q", word)
	}
}

// With Stripe down the money waits as refund_due and the event still counts
// as handled: the hourly job gives it back.
func TestWebhookRefundWaitsWhenStripeIsDown(t *testing.T) {
	e, fs, _, id, ref := paidDeposit(t)
	fs.failPath(refunds, 503, `{}`)
	if code, word := deliver(t, sessionEvent("evt_m", "checkout.session.completed", "cs_test_fake1", ref, "deposit", "payment", 1500, "eur", "pi_m1")); code != http.StatusOK || word != "refund_due" {
		t.Fatalf("mismatch = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refund_due'`, id); n != 1 {
		t.Error("the row is not waiting")
	}
	fs.clearFail(refunds)
	maintain(8 * time.Second)
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 1500`, id); n != 1 {
		t.Error("the hourly job did not give the money back")
	}
}
