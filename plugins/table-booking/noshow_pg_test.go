package main

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"testing"
)

const paymentIntents = "POST /v1/payment_intents"

const scaBody = `{"error":{"code":"authentication_required","message":"x","payment_intent":{"id":"pi_sca1"}}}`

// noShowBooking is a booking of two with a saved card and a 40.00 fee (2 x
// 20.00), marked no_show as the desk does.
func noShowBooking(t *testing.T) (e *pgEnvT, fs *fakeStripe, b *bookingView) {
	t.Helper()
	e = openPG(t)
	b, fs = savedGuarantee(t, e)
	seed(t, e, `UPDATE tb_bookings SET status = 'no_show', no_show_at = now() WHERE id = $1`, b.ID)
	return e, fs, b
}

func feeRows(t *testing.T, e *pgEnvT, id int64, status string) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee' AND status = $2`, id, status)
}

func TestNoShowChargedOncePG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	res, err := chargeNoShow(b.ID, "owner")
	if err != nil || res != (noShowResult{Outcome: feeCharged, Amount: 4000, Currency: "EUR"}) {
		t.Fatalf("result = %+v %v", res, err)
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 1 || calls[0].Idem != fmt.Sprintf("tb-%s-fee-%d-0", mustSite(t), b.ID) {
		t.Fatalf("calls = %+v", calls)
	}
	f := calls[0].Form
	if f.Get("amount") != "4000" || f.Get("customer") != "cus_test_1" || f.Get("payment_method") != "pm_test_1" ||
		f.Get("off_session") != "true" || f.Get("confirm") != "true" {
		t.Errorf("form = %v", f)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'paid' AND amount_cents = 4000 AND stripe_intent_id LIKE 'pi_fake%'`, b.ID); n != 1 {
		t.Error("the fee row is not paid")
	}
	if res, err := chargeNoShow(b.ID, "editor"); err != nil || res.Outcome != feeAlready {
		t.Fatalf("second = %+v %v", res, err)
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charges", n)
	}
}

func TestNoShowRefundedFeeNotChargedAgainPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeCharged {
		t.Fatalf("first = %+v", res)
	}
	for _, st := range []string{"refund_due", "refund_failed", "refunded"} {
		seed(t, e, `UPDATE tb_payments SET status = $2 WHERE booking_id = $1 AND kind = 'fee'`, b.ID, st)
		if res, err := chargeNoShow(b.ID, "editor"); err != nil || res.Outcome != feeAlready {
			t.Fatalf("%s: repeat = %+v %v", st, res, err)
		}
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charges", n)
	}
}

func TestNoShowConcurrentPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	var wg sync.WaitGroup
	got := make([]noShowResult, 2)
	start := make(chan struct{})
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i], _ = chargeNoShow(b.ID, "owner")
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
	if charged != 1 || already != 1 || len(fs.calls(paymentIntents)) != 1 || feeRows(t, e, b.ID, "paid") != 1 {
		t.Errorf("results = %+v, %d charges", got, len(fs.calls(paymentIntents)))
	}
}

func TestNoShowSCASendsLinkPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 402, scaBody)
	res, err := chargeNoShow(b.ID, "owner")
	if err != nil || res.Outcome != feeLinkSent || res.Amount != 4000 {
		t.Fatalf("result = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'requires_action' AND stripe_intent_id = 'pi_sca1'
      AND checkout_url LIKE 'https://checkout.stripe.com/%' AND session_expires_at > now()`, b.ID); n != 1 {
		t.Error("the fee row does not carry the link")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'pay_link' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("no pay_link mail")
	}
	calls := fs.calls("POST /v1/checkout/sessions")
	last := calls[len(calls)-1]
	if last.Form.Get("mode") != "payment" || last.Form.Get("customer") != "cus_test_1" || last.Form.Get("line_items[0][price_data][unit_amount]") != "4000" ||
		last.Form.Get("metadata[tb_kind]") != "fee" || last.Idem != fmt.Sprintf("tb-%s-feelink-%d-0", mustSite(t), b.ID) {
		t.Errorf("link session form = %v", last)
	}
	if again, _ := chargeNoShow(b.ID, "owner"); again.Outcome != feeAlready {
		t.Errorf("a second call while the link is open = %+v", again)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'pay_link' AND booking_id = $1`, b.ID); n != 1 {
		t.Errorf("%d pay_link mails after a repeat", n)
	}
}

func TestNoShowRequiresActionSendsLinkPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 200, `{"id":"pi_sca2","status":"requires_action"}`)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	if feeRows(t, e, b.ID, "requires_action") != 1 {
		t.Error("the row does not wait for the guest")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'pay_link' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("no pay_link mail")
	}
}

func TestNoShowDeclinedPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 402, `{"error":{"code":"card_declined","payment_intent":{"id":"pi_dec1"}}}`)
	res, err := chargeNoShow(b.ID, "owner")
	if err != nil || res.Outcome != feeDeclined {
		t.Fatalf("result = %+v %v", res, err)
	}
	if feeRows(t, e, b.ID, "failed") != 1 || count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'pay_link'`) != 0 {
		t.Error("a declined fee left a live row or a mail")
	}
	// A failed row does not block the next try, which takes a new key.
	fs.clearFail(paymentIntents)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeCharged {
		t.Errorf("retry = %+v", res)
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 2 || calls[0].Idem == calls[1].Idem {
		t.Errorf("keys = %+v", calls)
	}
}

func TestNoShowNoKeysPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	e.settings = `{}`
	before := fs.fetches()
	res, err := chargeNoShow(b.ID, "owner")
	if err != nil || res.Outcome != feeNotConfigured || fs.fetches() != before {
		t.Fatalf("result = %+v %v", res, err)
	}
}

func TestNoShowRefusedWhenPG(t *testing.T) {
	for _, c := range []struct{ name, sql, role string }{
		{"confirmed", `UPDATE tb_bookings SET status = 'confirmed'`, "owner"},
		{"no card", `UPDATE tb_bookings SET stripe_payment_method_id = NULL`, "owner"},
		{"no customer", `UPDATE tb_bookings SET stripe_customer_id = NULL`, "owner"},
		{"fee not agreed", `UPDATE tb_bookings SET fee_agreed_at = NULL`, "owner"},
		{"fee 0", `UPDATE tb_bookings SET noshow_fee_cents = 0`, "owner"},
		{"deposit booking", `UPDATE tb_bookings SET pay_kind = 'deposit'`, "owner"},
		{"viewer", `UPDATE tb_bookings SET status = 'no_show'`, "viewer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, fs, b := noShowBooking(t)
			seed(t, e, c.sql+` WHERE id = `+strconv.FormatInt(b.ID, 10))
			res, err := chargeNoShow(b.ID, c.role)
			if err != nil || res.Outcome != feeNotAllowed {
				t.Fatalf("result = %+v %v", res, err)
			}
			if len(fs.calls(paymentIntents)) != 0 || count(t, e, `SELECT count(*) FROM tb_payments WHERE kind = 'fee'`) != 0 {
				t.Error("something was charged or recorded")
			}
		})
	}
}

// The route marks a confirmed booking whose time has come; before its start the
// route does not mark it and nothing is charged.
func TestNoShowNotBeforeStartPG(t *testing.T) {
	e := openPG(t)
	b, fs := savedGuarantee(t, e)
	id := map[string]string{"id": strconv.FormatInt(b.ID, 10)}
	const pat = "/admin/bookings/{id}/no-show"
	if code, body := adminPost(t, pat, id, asEditor, `{"charge":true}`); code != http.StatusOK || body["status"] != feeNotAllowed {
		t.Fatalf("before the start: %d %v", code, body)
	}
	if code, body := adminPost(t, pat, id, asEditor, `{"charge":false}`); code != http.StatusOK || body["status"] != feeNotAllowed {
		t.Fatalf("mark before the start: %d %v", code, body)
	}
	if len(fs.calls(paymentIntents)) != 0 || count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed'`, b.ID) != 1 {
		t.Error("a booking before its start was marked or charged")
	}
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() - interval '1 hour' WHERE id = $1`, b.ID)
	if code, body := adminPost(t, pat, id, asEditor, `{"charge":false}`); code != http.StatusOK || body["status"] != feeMarked {
		t.Fatalf("mark: %d %v", code, body)
	}
	if code, body := adminPost(t, pat, id, asEditor, `{"charge":true}`); code != http.StatusOK || body["status"] != feeCharged {
		t.Fatalf("charge: %d %v", code, body)
	}
	if code, body := adminPost(t, pat, id, asOwner, `{"charge":true}`); code != http.StatusOK || body["status"] != feeAlready {
		t.Fatalf("charge again: %d %v", code, body)
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charges", n)
	}
	countsMatch(t, e)
}

func TestLateCancelChargeablePG(t *testing.T) {
	e := openPG(t)
	b, fs := savedGuarantee(t, e)
	setCancelBy(t, e, b.ID, "-2 hours")
	cancelled(t, b)
	if !chargeable(t, e, b.ID) {
		t.Fatal("a guarantee cancelled after its cancel_by is not chargeable")
	}
	if res, err := chargeNoShow(b.ID, "owner"); err != nil || res.Outcome != feeCharged || res.Amount != 4000 {
		t.Fatalf("result = %+v %v", res, err)
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charges", n)
	}
}

func TestInWindowCancelNotChargeablePG(t *testing.T) {
	e := openPG(t)
	b, fs := savedGuarantee(t, e)
	setCancelBy(t, e, b.ID, "2 hours")
	cancelled(t, b)
	if res, err := chargeNoShow(b.ID, "owner"); err != nil || res.Outcome != feeNotAllowed {
		t.Fatalf("result = %+v %v", res, err)
	}
	if n := len(fs.calls(paymentIntents)); n != 0 {
		t.Errorf("%d charges", n)
	}
}

func TestFeeLinkPaidByWebhookPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 402, scaBody)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeLinkSent {
		t.Fatalf("result = %+v", res)
	}
	var s struct {
		S string `json:"s"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('s', stripe_session_id) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee'`, &s, b.ID); err != nil {
		t.Fatal(err)
	}
	ev := sessionDone{Event: "evt_fee0", Session: s.S, Kind: "fee", Mode: "payment", Booking: b.ID, Subtotal: 100, Total: 100, Intent: "pi_link1"}
	if _, body := post(t, ev.body()); body != `{"status":"ignored"}` {
		t.Fatalf("wrong amount = %s", body)
	}
	ev.Event, ev.Subtotal, ev.Total = "evt_fee1", 4000, 4000
	if _, body := post(t, ev.body()); body != `{"status":"fee_paid"}` {
		t.Fatalf("paid = %s", body)
	}
	if feeRows(t, e, b.ID, "paid") != 1 || count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee' AND stripe_intent_id = 'pi_link1'`, b.ID) != 1 {
		t.Error("the fee row is not paid with the link's intent")
	}
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeAlready {
		t.Errorf("after payment = %+v", res)
	}
}

// After a Stripe timeout the pending row is stale in ten minutes; the retry
// closes it as unsettled, reuses the idempotency key and charges once.
func TestNoShowStaleRetryReusesKeyPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	fs.clearFail(paymentIntents)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeAlready {
		t.Fatalf("a fresh pending row = %+v", res)
	}
	seed(t, e, `UPDATE tb_payments SET updated_at = now() - interval '11 minutes' WHERE booking_id = $1`, b.ID)
	if res, err := chargeNoShow(b.ID, "owner"); err != nil || res.Outcome != feeCharged {
		t.Fatalf("after the row went stale = %+v %v", res, err)
	}
	if feeRows(t, e, b.ID, "unsettled") != 1 || feeRows(t, e, b.ID, "paid") != 1 {
		t.Error("the stale row is not closed next to the paid one")
	}
	calls := fs.calls(paymentIntents)
	if len(calls) != 2 || calls[0].Idem != calls[1].Idem {
		t.Errorf("the retry of an unknown outcome must reuse the idempotency key: %+v", calls)
	}
}

// The fee call timed out, the charge went through and its payment_intent
// event arrives while the row is still in flight: the webhook answers 503 and
// does not record the event, so Stripe sends it again; once the row is past
// the in-flight window the same event settles it.
func TestFeeIntentEventWhileInFlightRetriedPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	ev := fmt.Sprintf(`{"id":"evt_late1","type":"payment_intent.succeeded","data":{"object":{"id":"pi_late1","metadata":{"tb_kind":"fee","tb_booking":"%d","tb_site":"%s"}}}}`, b.ID, mustSite(t))
	if st, body := post(t, ev); st != http.StatusServiceUnavailable {
		t.Fatalf("in flight = %d %s", st, body)
	}
	if count(t, e, `SELECT count(*) FROM tb_stripe_events WHERE event_id = 'evt_late1'`) != 0 || feeRows(t, e, b.ID, "pending") != 1 {
		t.Fatal("the event was recorded or the row moved while the charge was in flight")
	}
	seed(t, e, `UPDATE tb_payments SET updated_at = now() - interval '1 minute' WHERE booking_id = $1`, b.ID)
	if st, body := post(t, ev); st != http.StatusOK || body != `{"status":"fee_paid"}` {
		t.Fatalf("redelivery = %d %s", st, body)
	}
	if feeRows(t, e, b.ID, "paid") != 1 {
		t.Error("the fee row is not paid")
	}
}

// An unsettled fee older than Stripe keeps its idempotency key is not charged
// again: the first call may have succeeded unseen, and a new call would take a
// new charge.
func TestNoShowOldUnsettledNotRetriedPG(t *testing.T) {
	e, fs, b := noShowBooking(t)
	fs.failPath(paymentIntents, 503, `{}`)
	if res, _ := chargeNoShow(b.ID, "owner"); res.Outcome != feeUnavailable {
		t.Fatalf("result = %+v", res)
	}
	fs.clearFail(paymentIntents)
	seed(t, e, `UPDATE tb_payments SET updated_at = now() - interval '11 minutes', created_at = now() - interval '25 hours' WHERE booking_id = $1`, b.ID)
	if res, err := chargeNoShow(b.ID, "owner"); err != nil || res.Outcome != feeUnavailable {
		t.Fatalf("retry after the key lapsed = %+v %v", res, err)
	}
	if n := len(fs.calls(paymentIntents)); n != 1 {
		t.Errorf("%d charge calls, want the first only", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee'`, b.ID); n != 1 {
		t.Errorf("%d fee rows", n)
	}
}
