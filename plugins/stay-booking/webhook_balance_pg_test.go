package main

import (
	"strconv"
	"testing"
)

// webhookBalanceBooking is a held booking turned into a confirmed home booking with a
// paid deposit of 20000 and a balance of 30000 due on 2027-05-01, plus one open
// balance session of that amount. It returns the booking id and its pay code.
func webhookBalanceBooking(t *testing.T, s *pgShop, rt string, plan int64, in, out, session string) (int64, string) {
	t.Helper()
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, in, out, nil)
	if err := recordPayment(id, "cs_dep_"+session, "https://checkout.stripe.com/c/pay/cs_dep_"+session, 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if err := markPaymentPaid(id, "cs_dep_"+session, "pi_test_dep"+session); err != nil {
		t.Fatal(err)
	}
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET status = 'confirmed', paid_cents = 20000, balance_cents = 30000, balance_due = '2027-05-01' WHERE id = $1`, id)
	if err := recordPayment(id, session, "https://checkout.stripe.com/c/pay/"+session, 30000, "EUR", payKindBalance); err != nil {
		t.Fatal(err)
	}
	return id, s.view(t, id).PayCode
}

// balanceEventBody is a checkout.session event of a balance session.
func balanceEventBody(evt, typ, session, payCode string, amount int64) string {
	return `{"id":"` + evt + `","type":"` + typ + `","data":{"object":{"id":"` + session + `","client_reference_id":"` + payCode +
		`","payment_status":"paid","amount_total":` + strconv.FormatInt(amount, 10) + `,"currency":"eur","payment_intent":"pi_test_` + session + `"}}}`
}

func hookOutcome(t *testing.T, body string) string {
	t.Helper()
	code, out := postHook(t, signedHook(body))
	if code != 200 {
		t.Fatalf("status %d %s", code, out)
	}
	return out
}

// A signed balance event books the balance once, on real Postgres.
func TestBalanceWebhookPG(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 4)
	const done = "checkout.session.completed"

	// Paid once: the balance is booked, one mail, the event recorded.
	id, pc := webhookBalanceBooking(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_bal1")
	if out := hookOutcome(t, balanceEventBody("evt_b1", done, "cs_bal1", pc, 30000)); out != `{"status":"balance_paid"}` {
		t.Fatalf("first delivery: %s", out)
	}
	b := s.view(t, id)
	if b.BalancePaidAt == "" || b.PaidCents != 50000 || b.BalanceCents != 0 || b.Status != "confirmed" {
		t.Errorf("booking = %+v", b)
	}
	mails := func(kind string, ref int64) int64 {
		return count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = $1 AND ref_id = $2`, kind, ref)
	}
	if mails("balance_paid", id) != 1 || count(t, s.pgEnvT, `SELECT count(*) FROM stay_webhook_events WHERE event_id = 'evt_b1'`) != 1 {
		t.Error("mail or event not recorded once")
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'balance_paid' AND ref_id = $1 AND payload = '30000'`, id); n != 1 {
		t.Error("the balance_paid mail does not carry the amount paid")
	}
	// The same event, and a new event of the same session: duplicates, nothing changes.
	for _, evt := range []string{"evt_b1", "evt_b2"} {
		if out := hookOutcome(t, balanceEventBody(evt, done, "cs_bal1", pc, 30000)); out != `{"status":"duplicate"}` {
			t.Errorf("%s: %s", evt, out)
		}
	}
	if b := s.view(t, id); b.PaidCents != 50000 || mails("balance_paid", id) != 1 {
		t.Errorf("a replay changed the booking: %+v", b)
	}
	// The original deposit event replayed after the balance is paid: the deposit's own, no refund.
	dep := `{"id":"evt_d1","type":"` + done + `","data":{"object":{"id":"cs_dep_cs_bal1","client_reference_id":"` + pc +
		`","payment_status":"paid","amount_total":20000,"currency":"eur","payment_intent":"pi_test_depcs_bal1"}}}`
	if out := hookOutcome(t, dep); out != `{"status":"duplicate"}` {
		t.Errorf("deposit replay: %s", out)
	}
	if len(s.fetches) != 0 || s.view(t, id).PaidCents != 50000 {
		t.Errorf("deposit replay refunded or changed money: %v", s.fetches)
	}

	// A wrong amount is never booked; the owner is told.
	id2, pc2 := webhookBalanceBooking(t, s, rt, plan, "2027-07-01", "2027-07-03", "cs_bal2")
	if out := hookOutcome(t, balanceEventBody("evt_b3", done, "cs_bal2", pc2, 100)); out != `{"status":"mismatch"}` {
		t.Errorf("mismatch: %s", out)
	}
	if b := s.view(t, id2); b.BalancePaidAt != "" || b.PaidCents != 20000 || b.BalanceCents != 30000 || mails("owner_alert", id2) != 1 {
		t.Errorf("mismatch booked: %+v", b)
	}

	// Paid on a cancelled booking: refunded, the row says so.
	id3, pc3 := webhookBalanceBooking(t, s, rt, plan, "2027-08-01", "2027-08-03", "cs_bal3")
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET status = 'cancelled' WHERE id = $1`, id3)
	if out := hookOutcome(t, balanceEventBody("evt_b4", done, "cs_bal3", pc3, 30000)); out != `{"status":"late"}` {
		t.Errorf("late: %s", out)
	}
	if len(s.fetches) != 1 || s.fetches[0] != "POST https://api.stripe.com/v1/refunds" {
		t.Errorf("fetches = %v", s.fetches)
	}
	if count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_bal3' AND status = 'refunded' AND refunded_cents = 30000`) != 1 ||
		s.view(t, id3).BalancePaidAt != "" || mails("owner_alert", id3) != 1 {
		t.Error("the late balance was not refunded and flagged")
	}

	// An expired balance session closes its row and leaves the booking alone.
	id4, pc4 := webhookBalanceBooking(t, s, rt, plan, "2027-09-01", "2027-09-03", "cs_bal4")
	if out := hookOutcome(t, balanceEventBody("evt_b5", "checkout.session.expired", "cs_bal4", pc4, 0)); out != `{"status":"expired"}` {
		t.Errorf("expired: %s", out)
	}
	if count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_bal4' AND status = 'expired'`) != 1 ||
		s.view(t, id4).Status != "confirmed" || s.view(t, id4).BalanceCents != 30000 {
		t.Error("expiry changed more than the session row")
	}
}
