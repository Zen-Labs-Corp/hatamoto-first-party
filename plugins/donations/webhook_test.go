package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// hookEnv is a fake host for the webhook. Statements are recorded by the fake;
// execN scripts rows_affected by statement prefix (default 1), rows answers the
// single-cell queries by statement prefix.
type hookEnv struct {
	*fakeHost
	execN   map[string]int64
	rows    map[string]string
	failOn  string // a statement prefix whose call fails
	outcome string // the stored outcome of an already claimed event
}

func newHookEnv(t *testing.T) *hookEnv {
	h := &hookEnv{fakeHost: newFakeHost(t), execN: map[string]int64{}, rows: map[string]string{}, outcome: "paid"}
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret +
		`","receipt_sender_name":"Example Trust","notify_mode":"each","notify_email":"owner@example.org"}`
	h.rows["WITH g AS (UPDATE gifts SET status = 'paid'"] = `{"id":7,"first_name":"Ada","last_name":"L","email":"donor@example.org","tribute":"","label":"Roof fund","currency":"GBP","amount_minor":2500,"paid_at":"2027-01-02T15:04:05Z"}`
	h.rows["SELECT jsonb_build_object('n'"] = `{"n":1}`
	h.answer = func(c call) (string, error) {
		if h.failOn != "" && strings.HasPrefix(c.sql, h.failOn) {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		if strings.Contains(c.sql, "'outcome', outcome") {
			return `{"outcome":"` + h.outcome + `"}`, nil
		}
		for p, cell := range h.rows {
			if strings.HasPrefix(c.sql, p) {
				return cell, nil
			}
		}
		return "null", nil
	}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnDBExec || out == nil {
			return inner(fn, args, out)
		}
		if err := inner(fn, args, nil); err != nil {
			return err
		}
		if h.failOn != "" && strings.HasPrefix(args.(map[string]any)["sql"].(string), h.failOn) {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		n := int64(1)
		for p, v := range h.execN {
			if strings.HasPrefix(args.(map[string]any)["sql"].(string), p) {
				n = v
			}
		}
		return jsonInto(`{"rows_affected":`+strconv.FormatInt(n, 10)+`}`, out)
	}
	return h
}

// stmts returns the recorded db calls whose SQL starts with prefix.
func (h *hookEnv) stmts(prefix string) []call {
	var r []call
	for _, c := range h.dbCalls() {
		if strings.HasPrefix(c.sql, prefix) {
			r = append(r, c)
		}
	}
	return r
}

func eventBody(id, typ, obj string) string {
	return `{"id":"` + id + `","type":"` + typ + `","data":{"object":` + obj + `}}`
}

func sessionObj(status string, amount int64, cur string) string {
	return `{"id":"cs_test_a1","payment_status":"` + status + `","amount_total":` + strconv.FormatInt(amount, 10) +
		`,"currency":"` + cur + `","payment_intent":"pi_test_1","metadata":{"gift_id":"7"}}`
}

func hookReq(body, sig string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: "/stripe/webhook", Body: body,
		Headers: map[string]string{"Content-Type": "application/json", "Stripe-Signature": sig}}
}

func signedReq(body string) sdk.HTTPRequest { return hookReq(body, signedHook(body, now())) }

func hook(t *testing.T, body string) (int, string) {
	t.Helper()
	res, err := serve(signedReq(body))
	if err != nil {
		t.Fatal(err)
	}
	return res.Status, res.Body
}

const (
	paidEvent = "checkout.session.completed"
	asyncOK   = "checkout.session.async_payment_succeeded"
	asyncFail = "checkout.session.async_payment_failed"
)

func TestWebhookBadSignature(t *testing.T) {
	body := eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp"))
	ts := strconv.FormatInt(now().Unix(), 10)
	stale := strconv.FormatInt(now().Add(-time.Hour).Unix(), 10)
	for name, r := range map[string]sdk.HTTPRequest{
		"missing":    hookReq(body, ""),
		"stale":      hookReq(body, signedHook(body, now().Add(-time.Hour))),
		"other body": hookReq(strings.Replace(body, "2500", "1", 1), signedHook(body, now())),
		"garbage":    hookReq(body, "t="+ts+",v1=zz"),
		"old ts":     hookReq(body, "t="+stale+",v1=zz"),
	} {
		h := newHookEnv(t)
		res, _ := serve(r)
		if res.Status != 400 || !strings.Contains(res.Body, "bad signature") {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
		if len(h.dbCalls()) != 0 {
			t.Errorf("%s: db calls", name)
		}
	}
	h := newHookEnv(t)
	for name, r := range map[string]sdk.HTTPRequest{
		"form":   {Method: "POST", Pattern: "/stripe/webhook", Headers: map[string]string{"content-type": "text/plain"}, Body: body},
		"empty":  hookReq("", ""),
		"base64": {Method: "POST", Pattern: "/stripe/webhook", Headers: map[string]string{"content-type": "application/json"}, BodyB64: "AAEC"},
	} {
		if res, _ := serve(r); res.Status != 400 {
			t.Errorf("%s: %d", name, res.Status)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("db calls")
	}
}

func TestWebhookNotConfigured(t *testing.T) {
	h := newHookEnv(t)
	h.settings = `{}`
	body := eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp"))
	status, out := hook(t, body)
	if status != 400 || !strings.Contains(out, "not configured") || len(h.dbCalls()) != 0 {
		t.Errorf("%d %s, %d db calls", status, out, len(h.dbCalls()))
	}
}

func TestWebhookClaimsBeforeEffect(t *testing.T) {
	h := newHookEnv(t)
	if status, out := hook(t, eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp"))); status != 200 || out != `{"status":"paid"}` {
		t.Fatalf("%d %s", status, out)
	}
	var claim, effect, finish = -1, -1, -1
	for i, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		switch {
		case strings.HasPrefix(c.sql, "INSERT INTO stripe_events"):
			claim = i
		case strings.HasPrefix(c.sql, "WITH g AS (UPDATE gifts SET status = 'paid'") && effect < 0:
			effect = i
		case strings.HasPrefix(c.sql, "UPDATE stripe_events"):
			finish = i
		}
	}
	if claim < 0 || effect < 0 || finish < 0 || !(claim < effect && effect < finish) {
		t.Errorf("order claim %d effect %d finish %d", claim, effect, finish)
	}
	if f := h.stmts("UPDATE stripe_events"); f[0].args[1] != "paid" || f[0].args[2] != int64(7) {
		t.Errorf("finish args %v", f[0].args)
	}
}

func TestWebhookPaidOnce(t *testing.T) {
	h := newHookEnv(t)
	body := eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp"))
	if status, out := hook(t, body); status != 200 || out != `{"status":"paid"}` {
		t.Fatalf("%d %s", status, out)
	}
	up := h.stmts("WITH g AS (UPDATE gifts SET status = 'paid'")
	if len(up) != 1 || up[0].args[0] != int64(7) || up[0].args[1] != "cs_test_a1" || up[0].args[2] != "pi_test_1" ||
		up[0].args[3] != int64(2500) || up[0].args[4] != "gbp" {
		t.Errorf("update %+v", up)
	}
	if len(h.mails) != 2 || len(h.stmts("UPDATE gifts SET receipt_sent_at")) != 1 {
		t.Errorf("%d mails", len(h.mails))
	}
	// The replay: the claim conflicts and the stored outcome is paid.
	h.execN["INSERT INTO stripe_events"] = 0
	h.calls = nil
	if status, out := hook(t, body); status != 200 || out != `{"status":"duplicate"}` {
		t.Errorf("%d %s", status, out)
	}
	if len(h.stmts("UPDATE gifts")) != 0 || len(h.mails) != 2 {
		t.Error("the replay had an effect")
	}
}

// A success event that arrives after cron expired the gift (24h) still pays it.
func TestWebhookPaysExpiredGift(t *testing.T) {
	newHookEnv(t)
	if !strings.Contains(markPaidSQL, "status IN ('pending', 'expired')") {
		t.Fatalf("markPaidSQL must accept an expired gift: %s", markPaidSQL)
	}
}

func TestWebhookPendingClaimReruns(t *testing.T) {
	h := newHookEnv(t)
	h.execN["INSERT INTO stripe_events"] = 0
	h.outcome = "pending"
	h.rows["WITH g AS (UPDATE gifts SET status = 'paid'"] = "" // no row
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "'outcome', outcome"):
			return `{"outcome":"pending"}`, nil
		case strings.HasPrefix(c.sql, "WITH g AS (UPDATE gifts SET status = 'paid'"):
			return "", errNoRows
		case strings.HasPrefix(c.sql, "SELECT jsonb_build_object('n'"):
			return `{"n":0}`, nil
		}
		return "null", nil
	}
	status, out := hook(t, eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp")))
	if status != 200 || out != `{"status":"noop"}` {
		t.Fatalf("%d %s", status, out)
	}
	if len(h.stmts("WITH g AS (UPDATE gifts SET status = 'paid'")) != 1 || len(h.mails) != 0 {
		t.Error("rerun")
	}
}

func TestWebhookMismatchSendsNoMail(t *testing.T) {
	h := newHookEnv(t)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH g AS (UPDATE gifts SET status = 'paid'") {
			return "", errNoRows
		}
		return inner(c)
	}
	status, out := hook(t, eventBody("evt_1", paidEvent, sessionObj("paid", 1, "gbp")))
	if status != 200 || out != `{"status":"mismatch"}` || len(h.mails) != 0 {
		t.Errorf("%d %s %d mails", status, out, len(h.mails))
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log %q", l)
		}
	}
}

func TestWebhookUnpaidWaits(t *testing.T) {
	h := newHookEnv(t)
	status, out := hook(t, eventBody("evt_1", paidEvent, sessionObj("unpaid", 2500, "gbp")))
	if status != 200 || out != `{"status":"waiting"}` || len(h.stmts("UPDATE gifts")) != 0 {
		t.Errorf("%d %s", status, out)
	}
}

func TestWebhookAsync(t *testing.T) {
	h := newHookEnv(t)
	if status, out := hook(t, eventBody("evt_1", asyncOK, sessionObj("paid", 2500, "gbp"))); status != 200 || out != `{"status":"paid"}` {
		t.Fatalf("%d %s", status, out)
	}
	h.calls = nil
	if status, out := hook(t, eventBody("evt_2", asyncFail, sessionObj("unpaid", 2500, "gbp"))); status != 200 || out != `{"status":"failed"}` {
		t.Fatalf("%d %s", status, out)
	}
	if u := h.stmts("UPDATE gifts SET status = 'failed'"); len(u) != 1 || !strings.Contains(u[0].sql, "status = 'pending'") {
		t.Errorf("failed update %+v", u)
	}
	h.execN["UPDATE gifts SET status = 'failed'"] = 0
	if _, out := hook(t, eventBody("evt_3", asyncFail, sessionObj("unpaid", 2500, "gbp"))); out != `{"status":"noop"}` {
		t.Errorf("%s", out)
	}
}

func TestWebhookRefunds(t *testing.T) {
	h := newHookEnv(t)
	full := `{"payment_intent":"pi_test_1","amount_refunded":2500,"refunded":true}`
	part := `{"payment_intent":"pi_test_1","amount_refunded":1000,"refunded":false}`
	if _, out := hook(t, eventBody("evt_1", "charge.refunded", full)); out != `{"status":"refunded"}` {
		t.Errorf("full %s", out)
	}
	if _, out := hook(t, eventBody("evt_2", "charge.refunded", part)); out != `{"status":"partly_refunded"}` {
		t.Errorf("part %s", out)
	}
	u := h.stmts("UPDATE gifts SET refunded_minor")
	if len(u) != 2 || u[1].args[1] != int64(1000) || u[1].args[2] != false || u[0].args[2] != true {
		t.Errorf("updates %+v", u)
	}
}

// A refund that matches no paid gift (it outran the paid event) is not
// finalised: 503 so Stripe sends it again, and the claim stays pending.
func TestWebhookRefundBeforePaidIsRetried(t *testing.T) {
	h := newHookEnv(t)
	h.execN["UPDATE gifts SET refunded_minor"] = 0
	full := `{"payment_intent":"pi_test_1","amount_refunded":2500,"refunded":true}`
	young := strconv.FormatInt(now().Add(-time.Minute).Unix(), 10)
	status, out := hook(t, strings.Replace(eventBody("evt_1", "charge.refunded", full), `"type"`, `"created":`+young+`,"type"`, 1))
	if status != 503 || out != `{"status":"unavailable"}` {
		t.Errorf("%d %s", status, out)
	}
	if len(h.stmts("UPDATE stripe_events")) != 0 {
		t.Error("the claim was finalised")
	}
}

// After ten minutes a refund that still matches no gift is finished as a no-op
// (200), so an unrelated charge does not fail for days.
func TestWebhookOldRefundWithoutGiftIsNoop(t *testing.T) {
	h := newHookEnv(t)
	h.execN["UPDATE gifts SET refunded_minor"] = 0
	full := `{"payment_intent":"pi_nobody","amount_refunded":2500,"refunded":true}`
	old := strconv.FormatInt(now().Add(-11*time.Minute).Unix(), 10)
	status, out := hook(t, strings.Replace(eventBody("evt_1", "charge.refunded", full), `"type"`, `"created":`+old+`,"type"`, 1))
	if status != 200 || out != `{"status":"noop"}` {
		t.Errorf("%d %s", status, out)
	}
	if len(h.stmts("UPDATE stripe_events")) != 1 {
		t.Error("the claim was not finalised")
	}
}

// refunded_minor only grows: a late, smaller partial refund cannot lower it.
func TestMarkRefundKeepsLargestAmount(t *testing.T) {
	if !strings.Contains(markRefundSQL, "GREATEST(refunded_minor, $2::bigint)") {
		t.Errorf("markRefundSQL: %s", markRefundSQL)
	}
}

func TestFinishEventOnlyFromPending(t *testing.T) {
	if !strings.Contains(finishEventSQL, "outcome = 'pending'") || !strings.Contains(finishEventSQL, "outcome IN ('noop', 'duplicate') AND $2::text NOT IN ('noop', 'duplicate')") {
		t.Errorf("finishEventSQL: %s", finishEventSQL)
	}
}

// A malformed payment_intent is not sent to the column check: the gift is paid without one.
func TestWebhookMalformedPaymentIntent(t *testing.T) {
	h := newHookEnv(t)
	obj := strings.Replace(sessionObj("paid", 2500, "gbp"), `"payment_intent":"pi_test_1"`, `"payment_intent":"pi_x'; drop"`, 1)
	if !strings.Contains(obj, "drop") {
		t.Skip("fixture has another payment_intent shape")
	}
	if status, out := hook(t, eventBody("evt_1", paidEvent, obj)); status != 200 || out != `{"status":"paid"}` {
		t.Fatalf("%d %s", status, out)
	}
	if u := h.stmts("WITH g AS (UPDATE gifts SET status = 'paid'"); len(u) != 1 || u[0].args[2] != "" {
		t.Errorf("paid update %+v", u)
	}
	badRefund := `{"payment_intent":"pi_x'; drop","amount_refunded":1,"refunded":true}`
	if _, out := hook(t, eventBody("evt_2", "charge.refunded", badRefund)); out != `{"status":"ignored"}` {
		t.Errorf("refund %s", out)
	}
}

func TestWebhookIgnoresOtherTypes(t *testing.T) {
	h := newHookEnv(t)
	for i, typ := range []string{"invoice.created", "customer.subscription.created", "payment_intent.created"} {
		status, out := hook(t, eventBody("evt_"+strconv.Itoa(i), typ, `{}`))
		if status != 200 || out != `{"status":"ignored"}` {
			t.Errorf("%s: %d %s", typ, status, out)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("db calls for ignored types")
	}
}

func TestWebhookSubscriptionSessionNeverMarksPaid(t *testing.T) {
	h := newHookEnv(t)
	obj := `{"id":"cs_test_a1","mode":"subscription","payment_status":"paid","subscription":"sub_1","customer":"cus_1","metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}`
	status, out := hook(t, eventBody("evt_1", paidEvent, obj))
	if status != 200 || out == `{"status":"ignored"}` {
		t.Fatalf("%d %s", status, out)
	}
	if len(h.stmts("WITH g AS (UPDATE gifts SET status = 'paid'")) != 0 {
		t.Error("a subscription session ran markPaidSQL")
	}
	if len(h.mails) != 0 {
		t.Error("a subscription session sent mail")
	}
}

func TestWebhookMailErrorStillOK(t *testing.T) {
	h := newHookEnv(t)
	h.mailErr = errors.New("down")
	status, out := hook(t, eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp")))
	if status != 200 || out != `{"status":"paid"}` {
		t.Fatalf("%d %s", status, out)
	}
	if len(h.stmts("UPDATE gifts SET receipt_tries")) != 1 || len(h.stmts("UPDATE gifts SET receipt_sent_at")) != 0 {
		t.Error("receipt_tries was not bumped alone")
	}
}

func TestWebhookEffectErrorIs503(t *testing.T) {
	h := newHookEnv(t)
	h.failOn = "WITH g AS (UPDATE gifts SET status = 'paid'"
	status, out := hook(t, eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp")))
	if status != 503 || len(h.stmts("UPDATE stripe_events")) != 0 {
		t.Errorf("%d %s", status, out)
	}
	h = newHookEnv(t)
	h.failOn = "INSERT INTO stripe_events"
	if status, _ := hook(t, eventBody("evt_1", paidEvent, sessionObj("paid", 2500, "gbp"))); status != 503 || len(h.stmts("UPDATE gifts")) != 0 {
		t.Errorf("claim error: %d", status)
	}
}

func TestWebhookBodyHasNoSecretOrEmail(t *testing.T) {
	newHookEnv(t)
	for _, typ := range []string{paidEvent, "invoice.paid"} {
		_, out := hook(t, eventBody("evt_1", typ, sessionObj("paid", 2500, "gbp")))
		if strings.Contains(out, testStripeSecret) || strings.Contains(out, testStripeKey) || strings.Contains(out, "@") {
			t.Errorf("body %s", out)
		}
	}
}

// A paid gift applies its stored consent to the donor in the same statement.
func TestWebhookAppliesConsentOnPayment(t *testing.T) {
	if !strings.Contains(markPaidSQL, "marketing_consent = donors.marketing_consent OR g.marketing_consent") || !strings.Contains(markPaidSQL, "g.marketing_consent") {
		t.Errorf("markPaidSQL must apply the gift's consent: %s", markPaidSQL)
	}
}
