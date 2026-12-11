package main

import (
	"net/http"
	"net/url"
	"sync"
	"testing"
)

const paymentIntents = "POST /v1/payment_intents"

// noShowSalon books a card service (fee 30 EUR) through the pay step and the
// signed setup event, then marks the booking no_show, as the desk does.
func noShowSalon(t *testing.T) (e *pgEnvT, fs *fakeStripe, id int64) {
	t.Helper()
	e = holdSalon(t)
	fs = withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	fs.failPath("GET /v1/setup_intents/seti_fake1", 200, `{"status":"succeeded","customer":"cus_fake1","payment_method":"pm_fake1"}`)
	if _, word := deliver(t, sessionEvent("evt_card1", "checkout.session.completed", "cs_test_fake2", refOf(t, id), "card", "setup", 0, "", "")); word != "confirmed" {
		t.Fatalf("setup = %q", word)
	}
	seed(t, e, `UPDATE sbk_bookings SET status = 'no_show' WHERE id = $1`, id)
	return e, fs, id
}

func feeRows(t *testing.T, e *pgEnvT, id int64, status string) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee' AND status = $2`, id, status)
}

func TestNoShowCharged(t *testing.T) {
	e, fs, id := noShowSalon(t)
	res, err := chargeNoShow(id, "owner")
	if err != nil || res != (noShowResult{Outcome: feeCharged, Amount: 3000, Currency: "EUR"}) {
		t.Fatalf("result = %+v %v", res, err)
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 1 || calls[0].Idem != "sbk-fee-"+itoa(id)+"-0" {
		t.Fatalf("calls = %+v", calls)
	}
	f := calls[0].Form
	if f.Get("amount") != "3000" || f.Get("customer") != "cus_fake1" || f.Get("payment_method") != "pm_fake1" || f.Get("off_session") != "true" {
		t.Errorf("form = %v", f)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'paid' AND amount_cents = 3000 AND stripe_intent_id LIKE 'pi_fake%'`, id); n != 1 {
		t.Error("the fee row is not paid")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'no_show_fee' AND ref LIKE $1 || ':%'`, itoa(id)); n != 1 {
		t.Error("no no_show_fee mail")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1 AND action = 'no_show_fee' AND actor_role = 'owner'`, id); n != 1 {
		t.Error("no audit row")
	}
}

func TestNoShowTwiceChargesOnce(t *testing.T) {
	_, fs, id := noShowSalon(t)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Fatalf("first = %+v", res)
	}
	if res, err := chargeNoShow(id, "editor"); err != nil || res.Outcome != feeAlready {
		t.Fatalf("second = %+v %v", res, err)
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charges", n)
	}
}

func TestNoShowRefundedFeeNotChargedAgain(t *testing.T) {
	e, fs, id := noShowSalon(t)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Fatalf("first = %+v", res)
	}
	for _, st := range []string{"refund_due", "refund_failed", "refunded"} {
		seed(t, e, `UPDATE sbk_payments SET status = $2 WHERE booking_id = $1 AND kind = 'fee'`, id, st)
		if res, err := chargeNoShow(id, "editor"); err != nil || res.Outcome != feeAlready {
			t.Fatalf("%s: repeat = %+v %v", st, res, err)
		}
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charges", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee'`, id); n != 1 {
		t.Errorf("%d fee rows", n)
	}
}

func TestNoShowConcurrentOneWins(t *testing.T) {
	e, fs, id := noShowSalon(t)
	var wg sync.WaitGroup
	got := make([]noShowResult, 2)
	start := make(chan struct{})
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i], _ = chargeNoShow(id, "owner")
		}()
	}
	close(start)
	wg.Wait()
	charged, already := 0, 0
	for _, r := range got {
		switch r.Outcome {
		case feeCharged:
			charged++
		case feeAlready:
			already++
		}
	}
	if charged != 1 || already != 1 || len(fs.calls(paymentIntents)) != 1 || feeRows(t, e, id, "paid") != 1 {
		t.Errorf("results = %+v, %d charges", got, len(fs.calls(paymentIntents)))
	}
}

const scaBody = `{"error":{"code":"authentication_required","message":"x","payment_intent":{"id":"pi_sca1"}}}`

func TestNoShowSCAQueuesPaymentLink(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 402, scaBody)
	res, err := chargeNoShow(id, "owner")
	if err != nil || res.Outcome != feeLinkSent || res.Amount != 3000 {
		t.Fatalf("result = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'requires_action' AND stripe_intent_id = 'pi_sca1'
      AND checkout_url LIKE 'https://checkout.stripe.com/%' AND session_expires_at = '2027-01-02 11:00:00+00'`, id); n != 1 {
		t.Error("the fee row does not carry the link")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'payment_link' AND ref LIKE $1 || ':%' AND to_email <> ''`, itoa(id)); n != 1 {
		t.Error("no payment_link mail")
	}
	calls := fs.calls(sessions)
	last := calls[len(calls)-1]
	if last.Form.Get("mode") != "payment" || last.Form.Get("customer") != "cus_fake1" || last.Form.Get("line_items[0][price_data][unit_amount]") != "3000" ||
		last.Form.Get("metadata[sbk_kind]") != "fee" || last.Idem != "sbk-feelink-"+itoa(id)+"-0" {
		t.Errorf("link session form = %v", last)
	}
	if again, _ := chargeNoShow(id, "owner"); again.Outcome != feeAlready {
		t.Errorf("a second call while the link is open = %+v", again)
	}
}

func TestNoShowSCAAsRequiresAction200(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 200, `{"id":"pi_sca2","status":"requires_action"}`)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	if feeRows(t, e, id, "requires_action") != 1 {
		t.Error("the row does not wait for the client")
	}
}

func TestNoShowDeclined(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 402, `{"error":{"code":"card_declined","payment_intent":{"id":"pi_dec1"}}}`)
	res, err := chargeNoShow(id, "owner")
	if err != nil || res.Outcome != feeDeclined {
		t.Fatalf("result = %+v %v", res, err)
	}
	if feeRows(t, e, id, "failed") != 1 || count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind IN ('payment_link', 'no_show_fee')`) != 0 {
		t.Error("a declined fee left a live row or a mail")
	}
	// A failed row does not block the next try, which takes a new key.
	fs.clearFail(paymentIntents)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Errorf("retry = %+v", res)
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 2 || calls[0].Idem == calls[1].Idem {
		t.Errorf("keys = %+v", calls)
	}
}

func TestNoShowProviderDownThenStaleRetry(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	fs.clearFail(paymentIntents)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeAlready {
		t.Fatalf("a fresh pending row = %+v", res)
	}
	seed(t, e, `UPDATE sbk_payments SET updated_at = now() - interval '11 minutes' WHERE booking_id = $1`, id)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Fatalf("after the row went stale = %+v", res)
	}
	if feeRows(t, e, id, "unsettled") != 1 || feeRows(t, e, id, "paid") != 1 {
		t.Error("the stale row is not closed")
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 2 || calls[0].Idem != calls[1].Idem {
		t.Errorf("the retry of an unknown outcome must reuse the idempotency key: %+v", calls)
	}
}

// A charge whose answer was lost may have gone through: its late event, which
// names no stored intent, settles the row by the booking ref, and the next
// charge is not made.
func TestNoShowLostAnswerSettledByMetadata(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	seed(t, e, `UPDATE sbk_payments SET updated_at = now() - interval '11 minutes' WHERE booking_id = $1`, id)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("second result = %+v", res)
	}
	seed(t, e, `UPDATE sbk_payments SET updated_at = now() - interval '11 minutes' WHERE booking_id = $1 AND status = 'pending'`, id)
	ev := hookBody("evt_late1", "payment_intent.succeeded", map[string]any{"id": "pi_lost1", "metadata": map[string]any{"sbk_kind": "fee", "sbk_ref": refOf(t, id)}})
	if _, word := deliver(t, ev); word != "fee_paid" {
		t.Fatalf("late event = %q", word)
	}
	if feeRows(t, e, id, "paid") != 1 {
		t.Error("the row is not paid")
	}
	fs.clearFail(paymentIntents)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeAlready {
		t.Fatalf("after the late payment = %+v", res)
	}
	if n := len(fs.calls(paymentIntents)); n != 2 {
		t.Errorf("charge calls = %d", n)
	}
}

func TestNoShowRefusedWhen(t *testing.T) {
	for _, c := range []struct{ name, sql, role string }{
		{"confirmed", `UPDATE sbk_bookings SET status = 'confirmed'`, "owner"},
		{"no card", `UPDATE sbk_bookings SET stripe_payment_method_id = NULL`, "owner"},
		{"no customer", `UPDATE sbk_bookings SET stripe_customer_id = NULL`, "owner"},
		{"fee not agreed", `UPDATE sbk_bookings SET fee_agreed_at = NULL`, "owner"},
		{"fee 0", `UPDATE sbk_bookings SET noshow_fee_cents = 0`, "owner"},
		{"deposit booking", `UPDATE sbk_bookings SET payment_mode = 'deposit'`, "owner"},
		{"viewer", `UPDATE sbk_bookings SET status = 'no_show'`, "viewer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, fs, id := noShowSalon(t)
			seed(t, e, c.sql+` WHERE id = `+itoa(id))
			res, err := chargeNoShow(id, c.role)
			if err != nil || res.Outcome != feeNotAllowed {
				t.Fatalf("result = %+v %v", res, err)
			}
			if len(fs.calls(paymentIntents)) != 0 || count(t, e, `SELECT count(*) FROM sbk_payments WHERE kind = 'fee'`) != 0 {
				t.Error("something was charged or recorded")
			}
		})
	}
}

func TestNoShowUsesTheBookingsFee(t *testing.T) {
	e, fs, id := noShowSalon(t)
	seed(t, e, `UPDATE sbk_services SET noshow_fee_cents = 9900`)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged || res.Amount != 3000 {
		t.Fatalf("result = %+v", res)
	}
	if got := fs.calls(paymentIntents)[0].Form.Get("amount"); got != "3000" {
		t.Errorf("charged %s", got)
	}
}

func TestNoShowNoKeys(t *testing.T) {
	e, fs, id := noShowSalon(t)
	e.settings = `{}`
	res, err := chargeNoShow(id, "owner")
	if err != nil || res.Outcome != feeNotConfigured || len(fs.calls(paymentIntents)) != 0 {
		t.Fatalf("result = %+v %v", res, err)
	}
}

func TestNoShowFeeLinkPaidByWebhook(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 402, scaBody)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	var s struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', stripe_session_id) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee'`, &s, id); err != nil {
		t.Fatal(err)
	}
	// A wrong amount changes nothing; the right one pays the row.
	if _, word := deliver(t, sessionEvent("evt_fee0", "checkout.session.completed", s.S, refOf(t, id), "fee", "payment", 100, "eur", "pi_link1")); word != "ignored" {
		t.Fatalf("wrong amount = %q", word)
	}
	if _, word := deliver(t, sessionEvent("evt_fee1", "checkout.session.completed", s.S, refOf(t, id), "fee", "payment", 3000, "eur", "pi_link1")); word != "fee_paid" {
		t.Fatalf("paid = %q", word)
	}
	if feeRows(t, e, id, "paid") != 1 || count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee' AND stripe_intent_id = 'pi_link1'`, id) != 1 {
		t.Error("the fee row is not paid with the link's intent")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'no_show_fee'`); n != 1 {
		t.Error("no no_show_fee mail")
	}
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeAlready {
		t.Errorf("after payment = %+v", res)
	}
}

// A failed-payment event leaves a row that waits for its link open (Stripe sends
// it for the authentication wait too); once the link has lapsed the next
// charge closes the row and goes ahead.
func TestNoShowStaleRequiresActionDoesNotBlock(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 402, scaBody)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	if _, word := deliver(t, hookBody("evt_pf1", "payment_intent.payment_failed", map[string]any{"id": "pi_sca1"})); word != "fee_failed" {
		t.Fatalf("payment_failed = %q", word)
	}
	if feeRows(t, e, id, "requires_action") != 1 {
		t.Fatal("the failed-payment event closed a row that waits for its link")
	}
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeAlready {
		t.Fatalf("while the link is open = %+v", res)
	}
	seed(t, e, `UPDATE sbk_payments SET session_expires_at = now() - interval '1 minute' WHERE booking_id = $1`, id)
	fs.clearFail(paymentIntents)
	if res, err := chargeNoShow(id, "owner"); err != nil || res.Outcome != feeCharged {
		t.Fatalf("after the link lapsed = %+v %v", res, err)
	}
	if feeRows(t, e, id, "expired") != 1 || feeRows(t, e, id, "paid") != 1 {
		t.Error("the lapsed row is not expired next to the paid one")
	}
}

// The ref fallback settles a fee row only from a success event, and only a row
// whose charge call is over. A charge still in flight, a late failure and the
// fee link's own intent never touch a row.
func TestNoShowRefFallbackIsNarrow(t *testing.T) {
	e, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	meta := func(kind string) map[string]any {
		return map[string]any{"id": "pi_late", "metadata": map[string]any{"sbk_kind": kind, "sbk_ref": refOf(t, id)}}
	}
	// In flight (fresh pending): a success event may not pick it.
	if _, word := deliver(t, hookBody("evt_r1", "payment_intent.succeeded", meta("fee"))); word != "ignored" || feeRows(t, e, id, "pending") != 1 {
		t.Fatalf("in-flight row: %q", word)
	}
	// Past the charge call's time (a timed-out charge whose success arrives
	// seconds later): the success event settles the pending row.
	seed(t, e, `UPDATE sbk_payments SET updated_at = now() - interval '1 minute' WHERE booking_id = $1`, id)
	if _, word := deliver(t, hookBody("evt_r0", "payment_intent.succeeded", meta("fee"))); word != "fee_paid" || feeRows(t, e, id, "paid") != 1 {
		t.Fatalf("late success on pending row: %q", word)
	}
	seed(t, e, `UPDATE sbk_payments SET status = 'unsettled', stripe_intent_id = NULL WHERE booking_id = $1`, id)
	// Unsettled: a failure event names no row, a link intent is another kind.
	seed(t, e, `UPDATE sbk_payments SET status = 'unsettled' WHERE booking_id = $1`, id)
	if _, word := deliver(t, hookBody("evt_r2", "payment_intent.payment_failed", meta("fee"))); word != "ignored" || feeRows(t, e, id, "unsettled") != 1 {
		t.Fatalf("late failure: %q", word)
	}
	if _, word := deliver(t, hookBody("evt_r3", "payment_intent.succeeded", meta("fee_link"))); word != "ignored" || feeRows(t, e, id, "unsettled") != 1 {
		t.Fatalf("link intent: %q", word)
	}
	if _, word := deliver(t, hookBody("evt_r4", "payment_intent.succeeded", meta("fee"))); word != "fee_paid" {
		t.Fatalf("late success = %q", word)
	}
}

// The Checkout session of the fee link marks its intent as a link's, not as an
// off-session fee charge.
func TestNoShowFeeLinkIntentMarker(t *testing.T) {
	_, fs, id := noShowSalon(t)
	fs.failPath(paymentIntents, 402, scaBody)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	var link *stripeReq
	for _, c := range fs.calls(sessions) {
		if c.Form.Get("mode") == "payment" {
			link = &c
		}
	}
	if link == nil || link.Form.Get("payment_intent_data[metadata][sbk_kind]") != "fee_link" || link.Form.Get("metadata[sbk_kind]") != "fee" {
		t.Errorf("link session = %+v", link)
	}
}

// After a Stripe timeout the desk offers the charge again once the pending row
// is stale, and the retry reuses the idempotency key: one effective charge.
func TestNoShowDeskOffersRetryAfterTimeout(t *testing.T) {
	e, fs, id := noShowSalon(t)
	chargeable := func() any { return deskRows(t, "2027-01-15")[0]["fee_chargeable"] }
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	fs.clearFail(paymentIntents)
	if got := deskRows(t, "2027-01-15")[0]["fee_state"]; got != "pending" || chargeable() != false {
		t.Fatalf("fresh row: fee_state = %v, fee_chargeable = %v", got, chargeable())
	}
	seed(t, e, `UPDATE sbk_payments SET updated_at = now() - interval '11 minutes' WHERE booking_id = $1`, id)
	if chargeable() != true {
		t.Fatal("a stale pending row must be chargeable on the desk")
	}
	if res, _ := chargeNoShow(id, "owner"); res.Outcome != feeCharged {
		t.Fatalf("retry = %+v", res)
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 2 || calls[0].Idem != calls[1].Idem {
		t.Errorf("the retry must reuse the idempotency key: %+v", calls)
	}
	if feeRows(t, e, id, "paid") != 1 || chargeable() != false {
		t.Errorf("one paid fee expected, desk chargeable = %v", chargeable())
	}
}
