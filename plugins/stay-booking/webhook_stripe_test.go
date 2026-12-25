package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	hookSecret = "whsec_abcdefghij12" // the secret of keysSettings
	refundsURL = "POST https://api.stripe.com/v1/refunds"
)

// stripeBody is a checkout.session event of the Screen 4 booking's session.
func stripeBody(id, typ, status string) string {
	return `{"id":"` + id + `","type":"` + typ + `","data":{"object":{"id":"cs_test_old1","client_reference_id":"sbtestpay01",` +
		`"payment_status":"` + status + `","amount_total":51600,"currency":"eur","payment_intent":"pi_test_1"}}}`
}

// signedHook is a webhook post signed with the site's secret at the clock.
func signedHook(body string) sdk.HTTPRequest {
	ts := strconv.FormatInt(now().Unix(), 10)
	return hookRequest(body, "t="+ts+",v1="+sign(hookSecret, ts, body))
}

func hookRequest(body, sig string) sdk.HTTPRequest {
	h := map[string]string{"content-type": "application/json"}
	if sig != "" {
		h["Stripe-Signature"] = sig
	}
	return sdk.HTTPRequest{Method: http.MethodPost, Pattern: routeWebhook, Path: routeWebhook, Headers: h, Body: body}
}

func postHook(t *testing.T, r sdk.HTTPRequest) (int, string) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return res.Status, res.Body
}

// hookHost is a payHost whose booking has a session in the books.
func hookHost(t *testing.T, mods ...string) *payHostT {
	h := newPayHost(t, mods...)
	h.open = oldSession
	h.answers[refundsURL] = [2]string{"200", `{"id":"re_test_1"}`}
	return h
}

func (h *payHostT) writes() int {
	n := 0
	for _, c := range h.dbCalls() {
		if c.fn == sdk.FnDBExec || strings.Contains(c.sql, "UPDATE") || strings.Contains(c.sql, "INSERT") {
			n++
		}
	}
	return n
}

func (h *payHostT) mailKinds() []string {
	var k []string
	for _, c := range h.statements("INSERT INTO stay_mail_queue") {
		k = append(k, c.args[0].(string))
	}
	return k
}

func TestStripeWebhookRejectsBadSignatures(t *testing.T) {
	body := stripeBody("evt_1", "checkout.session.completed", "paid")
	ts := strconv.FormatInt(now().Unix(), 10)
	stale := strconv.FormatInt(now().Unix()-301, 10)
	good := sign(hookSecret, ts, body)
	cases := map[string]sdk.HTTPRequest{
		"missing":      hookRequest(body, ""),
		"stale":        hookRequest(body, "t="+stale+",v1="+sign(hookSecret, stale, body)),
		"other body":   hookRequest(strings.Replace(body, "51600", "1", 1), "t="+ts+",v1="+good),
		"wrong secret": hookRequest(body, "t="+ts+",v1="+sign("whsec_otherfake01", ts, body)),
		"garbage":      hookRequest(body, "v1=zz"),
		"not json":     signedHook("not json"),
	}
	for name, r := range cases {
		h := hookHost(t)
		if status, out := postHook(t, r); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
		if n := h.writes(); n != 0 {
			t.Errorf("%s: %d writes", name, n)
		}
	}
	// A header name in any case is read; the signed event is accepted.
	h := hookHost(t)
	r := signedHook(body)
	r.Headers = map[string]string{"Content-Type": "application/json; charset=utf-8", "STRIPE-SIGNATURE": r.Headers["Stripe-Signature"]}
	if status, out := postHook(t, r); status != 200 {
		t.Errorf("upper-case header: %d %s", status, out)
	}
	// Shape rules.
	for name, r := range map[string]sdk.HTTPRequest{
		"form":      {Method: "POST", Pattern: routeWebhook, Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}, Body: body},
		"empty":     signedHook(""),
		"base64":    {Method: "POST", Pattern: routeWebhook, Headers: map[string]string{"content-type": "application/json"}, BodyB64: "AAEC"},
		"too large": signedHook(strings.Repeat("x", maxWebhookBody+1)),
	} {
		if status, _ := postHook(t, r); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	_ = h
}

func TestStripeWebhookConfirmsOnce(t *testing.T) {
	h := hookHost(t)
	status, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid")))
	if status != 200 || out != `{"status":"confirmed"}` {
		t.Fatalf("%d %s", status, out)
	}
	conf := h.statements("WITH b AS (SELECT id, hold_id")
	if len(conf) != 1 || conf[0].args[0] != int64(4) || conf[0].args[1] != int64(51600) || conf[0].args[2] != "EUR" {
		t.Errorf("confirm = %+v", conf)
	}
	if paid := h.statements("SET status = 'paid'"); len(paid) != 1 || paid[0].args[1] != "cs_test_old1" || paid[0].args[2] != "pi_test_1" {
		t.Errorf("payment = %+v", paid)
	}
	if k := h.mailKinds(); len(k) != 2 || k[0] != mailConfirm || k[1] != mailOwnerNew {
		t.Errorf("mails = %v", k)
	}
	rec := h.statements("INSERT INTO stay_webhook_events")
	if len(rec) != 1 || rec[0].args[0] != "evt_1" || rec[0].args[1] != int64(4) || rec[0].args[2] != "confirmed" {
		t.Errorf("event record = %+v", rec)
	}
	// The record comes after the effect.
	if idx := func() (i, j int) {
		for n, c := range h.dbCalls() {
			if strings.Contains(c.sql, "WITH b AS (SELECT id, hold_id") {
				i = n
			}
			if strings.Contains(c.sql, "INSERT INTO stay_webhook_events") {
				j = n
			}
		}
		return
	}; true {
		if i, j := idx(); i >= j {
			t.Errorf("event recorded before its effect (%d, %d)", i, j)
		}
	}
	// A second event of the same session finds it confirmed: nothing more.
	h.outcomes = []string{"duplicate"}
	if status, out := postHook(t, signedHook(stripeBody("evt_2", "checkout.session.async_payment_succeeded", "paid"))); status != 200 || out != `{"status":"duplicate"}` {
		t.Errorf("%d %s", status, out)
	}
	if k := h.mailKinds(); len(k) != 2 {
		t.Errorf("mails after the second event = %v", k)
	}
	if len(h.logs) != 0 || len(h.fetches) != 0 {
		t.Errorf("logs %v fetches %v", h.logs, h.order)
	}
}

func TestStripeWebhookDuplicateEventNoop(t *testing.T) {
	h := hookHost(t)
	h.seen = `true`
	status, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid")))
	if status != 200 || out != `{"status":"duplicate"}` {
		t.Fatalf("%d %s", status, out)
	}
	if n := h.writes(); n != 0 || len(h.statements("FROM stay_bookings")) != 0 {
		t.Errorf("a replayed event touched %d writes", n)
	}
}

func TestStripeWebhookEventLookupErrorIs503(t *testing.T) {
	h := hookHost(t)
	h.dbErr = errors.New("down")
	if status, _ := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid"))); status != 503 {
		t.Errorf("status %d", status)
	}
	if h.writes() != 0 {
		t.Error("wrote after a failed lookup")
	}
}

func TestWebhookExpiredReleasesEarly(t *testing.T) {
	h := hookHost(t)
	h.open = `null` // no other session is open
	status, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.expired", "unpaid")))
	if status != 200 || out != `{"status":"expired"}` {
		t.Fatalf("%d %s", status, out)
	}
	if f := h.statements("UPDATE stay_bookings SET status = $2::text"); len(f) != 1 || f[0].args[1] != "expired" {
		t.Errorf("booking not expired: %+v", f)
	}
	if rel := h.statements("DELETE FROM stay_nights WHERE hold_id"); len(rel) != 1 || rel[0].args[0] != int64(7) {
		t.Errorf("hold not released: %+v", rel)
	}
	if len(h.statements("SET status = 'expired'")) != 1 {
		t.Error("session not closed in the books")
	}
	// A restart's new session is open: the old one's event ends nothing.
	h2 := hookHost(t)
	h2.openAfter = `{"id":6,"session_id":"cs_test_new1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_new1"}`
	status, out = postHook(t, signedHook(stripeBody("evt_2", "checkout.session.expired", "unpaid")))
	if status != 200 || out != `{"status":"ignored"}` || len(h2.statements("UPDATE stay_bookings SET status = $2::text")) != 0 {
		t.Errorf("%d %s", status, out)
	}
	// A delayed payment that failed ends it the same way.
	h3 := hookHost(t)
	h3.open = `null`
	if _, out := postHook(t, signedHook(stripeBody("evt_3", "checkout.session.async_payment_failed", "unpaid"))); out != `{"status":"expired"}` {
		t.Errorf("%s", out)
	}
	_ = h3
}

func TestWebhookLatePaymentRetakesOrFlags(t *testing.T) {
	t.Run("a unit is free: held again and confirmed", func(t *testing.T) {
		for _, status := range []string{"held", "expired"} {
			h := hookHost(t, `"status":"held"`, `"status":"`+status+`"`)
			h.outcomes = []string{"lapsed", "confirmed"}
			code, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid")))
			if code != 200 || out != `{"status":"confirmed_late"}` {
				t.Fatalf("%s: %d %s", status, code, out)
			}
			rev := h.statements("UPDATE stay_bookings SET status = 'held'")
			if len(rev) != 1 || rev[0].args[1] != int64(8) || rev[0].args[2] != int64(12) {
				t.Errorf("%s: revive = %+v", status, rev)
			}
			if n := len(h.statements("WITH b AS (SELECT id, hold_id")); n != 2 {
				t.Errorf("%s: %d confirmations", status, n)
			}
			if k := h.mailKinds(); len(k) != 2 || k[0] != mailConfirm {
				t.Errorf("%s: mails = %v", status, k)
			}
			if len(h.fetches) != 0 {
				t.Errorf("%s: refunded a booking that was taken again", status)
			}
		}
	})
	t.Run("none free: attention and a full refund", func(t *testing.T) {
		h := hookHost(t, `"status":"held"`, `"status":"expired"`, `"hold_id":7`, `"hold_id":7,"guest_email":"ana@example.com"`)
		h.outcomes = []string{"lapsed"}
		h.held = `{"held":false}`
		code, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid")))
		if code != 200 || out != `{"status":"refunded"}` {
			t.Fatalf("%d %s", code, out)
		}
		if f := h.statements("UPDATE stay_bookings SET status = 'attention', problem = $2"); len(f) != 1 || f[0].args[1] != problemLatePayment {
			t.Errorf("flag = %+v", f)
		}
		if len(h.fetches) != 1 || h.order[len(h.order)-1] != refundsURL {
			t.Fatalf("order = %v", h.order)
		}
		f := h.fetches[0]
		if f.headers["Idempotency-Key"] != "sb-sbtestpay01-refund-late-cs_test_old1" || !strings.Contains(f.body, "payment_intent=pi_test_1") || !strings.Contains(f.body, "amount=51600") {
			t.Errorf("refund = %+v", f)
		}
		if p := h.statements("SET status = 'refunded'"); len(p) != 1 || p[0].args[2] != "re_test_1" || p[0].args[3] != int64(51600) {
			t.Errorf("payment = %+v", p)
		}
		if k := h.mailKinds(); len(k) != 2 || k[0] != mailOwnerAlert || k[1] != mailLateRefund {
			t.Errorf("mails = %v", k)
		}
		if n := len(h.statements("UPDATE stay_bookings SET status = 'held'")) + len(h.statements("WITH b AS (SELECT id, hold_id")) - 1; n != 0 {
			t.Errorf("the booking was touched after the refund decision (%d)", n)
		}
	})
	t.Run("the refund fails: 503 and the event is not recorded", func(t *testing.T) {
		h := hookHost(t, `"status":"held"`, `"status":"expired"`)
		h.outcomes = []string{"lapsed"}
		h.held = `{"held":false}`
		h.answers[refundsURL] = [2]string{"500", `{}`}
		if code, _ := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid"))); code != 503 {
			t.Errorf("status %d", code)
		}
		if n := len(h.statements("INSERT INTO stay_webhook_events")); n != 0 {
			t.Errorf("%d events recorded", n)
		}
		// Stripe sends it again: the booking is in attention, the refund is tried again.
		h2 := hookHost(t, `"status":"held"`, `"status":"attention"`, `"hold_id":7`, `"hold_id":7,"problem":"late_payment"`)
		h2.outcomes = []string{"lapsed"}
		if code, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid"))); code != 200 || out != `{"status":"refunded"}` {
			t.Errorf("retry: %d %s", code, out)
		}
		if len(h2.statements("UPDATE stay_bookings SET status = 'attention', problem = $2")) != 0 {
			t.Error("flagged twice")
		}
	})
	t.Run("a cancelled booking is refunded, not revived", func(t *testing.T) {
		h := hookHost(t, `"status":"held"`, `"status":"cancelled"`)
		h.outcomes = []string{"lapsed"}
		if code, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid"))); code != 200 || out != `{"status":"refunded"}` {
			t.Fatalf("%d %s", code, out)
		}
		if len(h.statements("UPDATE stay_bookings SET status = 'held'"))+len(h.statements("UPDATE stay_bookings SET status = 'attention', problem = $2")) != 0 {
			t.Error("a cancelled booking changed status")
		}
	})
	t.Run("a booking in attention for another reason is left alone", func(t *testing.T) {
		h := hookHost(t, `"status":"held"`, `"status":"attention"`)
		h.outcomes = []string{"lapsed"}
		if _, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid"))); out != `{"status":"lapsed"}` || len(h.fetches) != 0 {
			t.Errorf("%s %v", out, h.order)
		}
	})
}

func TestWebhookAmountMismatchNoMail(t *testing.T) {
	h := hookHost(t)
	h.outcomes = []string{"mismatch"}
	code, out := postHook(t, signedHook(strings.Replace(stripeBody("evt_1", "checkout.session.completed", "paid"), "51600", "100", 1)))
	if code != 200 || out != `{"status":"mismatch"}` {
		t.Fatalf("%d %s", code, out)
	}
	if conf := h.statements("WITH b AS (SELECT id, hold_id"); len(conf) != 1 || conf[0].args[1] != int64(100) {
		t.Errorf("confirm = %+v", conf)
	}
	if k := h.mailKinds(); len(k) != 1 || k[0] != mailOwnerAlert {
		t.Errorf("mails = %v (no guest mail for a mismatch)", k)
	}
	if len(h.fetches) != 0 || len(h.statements("SET status = 'paid'")) != 0 {
		t.Error("a mismatch was refunded or marked paid")
	}
}

func TestWebhookUnknownTypeIgnored(t *testing.T) {
	h := hookHost(t)
	for _, typ := range []string{"payment_intent.succeeded", "charge.refunded", "checkout.session.created", ""} {
		code, out := postHook(t, signedHook(stripeBody("evt_1", typ, "paid")))
		if code != 200 || out != `{"status":"ignored"}` {
			t.Errorf("%q: %d %s", typ, code, out)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("%d db calls for events that are not ours", len(h.dbCalls()))
	}
	// A session of another system: no booking, nothing recorded.
	h2 := hookHost(t)
	h2.booking = `null`
	if code, out := postHook(t, signedHook(stripeBody("evt_9", "checkout.session.completed", "paid"))); code != 200 || out != `{"status":"ignored"}` || h2.writes() != 0 {
		t.Errorf("%d %s", code, out)
	}
	// A delayed payment that is not paid yet changes nothing.
	h3 := hookHost(t)
	if _, out := postHook(t, signedHook(stripeBody("evt_8", "checkout.session.completed", "unpaid"))); out != `{"status":"ignored"}` || len(h3.statements("WITH b AS (SELECT id, hold_id")) != 0 {
		t.Errorf("%s", out)
	}
	// A bad event id is refused.
	if code, _ := postHook(t, signedHook(stripeBody("nope", "checkout.session.completed", "paid"))); code != 400 {
		t.Errorf("bad id: %d", code)
	}
}

// ISC-10: without both keys the webhook accepts and writes nothing.
func TestWebhookRefusedWithoutKeys(t *testing.T) {
	for name, settings := range map[string]string{"none": `{}`, "secret only": `{"stripe_secret_key":"sk_test_abcdefghij12"}`,
		"hook only": `{"stripe_webhook_secret":"whsec_abcdefghij12"}`} {
		h := hookHost(t)
		h.settings = settings
		code, out := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid")))
		if code != 400 || out != `{"status":"not configured"}` {
			t.Errorf("%s: %d %s", name, code, out)
		}
		if len(h.dbCalls()) != 0 || len(h.fetches) != 0 {
			t.Errorf("%s: touched the database or Stripe", name)
		}
	}
}

func TestManifestHasWebhookRoute(t *testing.T) {
	m := loadManifest(t)
	found := false
	for _, r := range m.Routes {
		if r.Method == "POST" && r.Path == "/stripe/webhook" && r.Public {
			found = true
		}
	}
	if !found {
		t.Error("manifest lacks the public POST /stripe/webhook")
	}
}

// A crash between the confirmation and the queuing of its mail must not lose
// the guest's mail: the repeated delivery sees "duplicate" and queues it.
func TestDuplicateQueuesLostConfirmationMail(t *testing.T) {
	h := hookHost(t, `"status":"held"`, `"status":"confirmed"`, `"hold_id":7`, `"hold_id":7,"guest_email":"ana@example.com"`)
	h.outcome = `{"outcome":"duplicate"}`
	if status, _ := postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid"))); status != 200 {
		t.Fatalf("status %d", status)
	}
	if k := h.mailKinds(); len(k) != 1 || k[0] != mailConfirm {
		t.Errorf("mails = %v, want the confirmation", k)
	}
}

func TestDuplicateQueuesNothingWhenMailed(t *testing.T) {
	for name, mods := range map[string][]string{
		"already sent":  {`"status":"held"`, `"status":"confirmed","mailed_at":"2027-01-01T11:00:00Z","guest_email":"ana@example.com"`},
		"not confirmed": {`"status":"held"`, `"status":"attention","guest_email":"ana@example.com"`},
		"no address":    {`"status":"held"`, `"status":"confirmed"`},
	} {
		h := hookHost(t, mods...)
		h.outcome = `{"outcome":"duplicate"}`
		postHook(t, signedHook(stripeBody("evt_1", "checkout.session.completed", "paid")))
		if k := h.mailKinds(); len(k) != 0 {
			t.Errorf("%s: mails = %v", name, k)
		}
	}
}

func TestStripeWebhookBalanceForgedSignature(t *testing.T) {
	h := hookHost(t)
	h.kind = `"balance"`
	body := stripeBody("evt_1", "checkout.session.completed", "paid")
	ts := strconv.FormatInt(now().Unix(), 10)
	if status, _ := postHook(t, hookRequest(body, "t="+ts+",v1="+sign("whsec_other0000000", ts, body))); status != 400 {
		t.Errorf("status %d, want 400", status)
	}
	if h.writes() != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("a forged event reached the database: %d calls", len(h.dbCalls()))
	}
}

func TestStripeWebhookBalanceNeverTakesDepositPath(t *testing.T) {
	h := hookHost(t)
	h.kind = `"balance"`
	h.answers[refundsURL] = [2]string{"500", `{}`}
	h.answer = wrapAnswer(h.answer, func(c call) (string, bool) {
		if c.sql == balancePaidSQL {
			return `{"outcome":"balance_paid"}`, true
		}
		return "", false
	})
	for i, typ := range []string{"checkout.session.completed", "checkout.session.expired"} {
		if status, out := postHook(t, signedHook(stripeBody("evt_"+strconv.Itoa(i), typ, "paid"))); status != 200 || out == "" {
			t.Fatalf("%s: %d %s", typ, status, out)
		}
	}
	for _, sub := range []string{"WITH b AS (SELECT id, hold_id, status, pay_now_cents", "UPDATE stay_bookings SET status = $2::text"} {
		if len(h.statements(sub)) != 0 {
			t.Errorf("a balance event ran the deposit statement %q", sub)
		}
	}
	if len(h.fetches) != 0 {
		t.Errorf("Stripe was called: %v", h.fetches)
	}
}

// wrapAnswer tries first and falls back to the host's own answer.
func wrapAnswer(inner func(call) (string, error), first func(call) (string, bool)) func(call) (string, error) {
	return func(c call) (string, error) {
		if s, ok := first(c); ok {
			return s, nil
		}
		return inner(c)
	}
}
