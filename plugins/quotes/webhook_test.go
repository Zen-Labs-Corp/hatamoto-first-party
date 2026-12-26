package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var webhookAt = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

const completedBody = `{"id":"evt_1","type":"checkout.session.completed","data":{"object":{"id":"cs_test_1",` +
	`"payment_status":"paid","amount_total":171360,"currency":"gbp","payment_intent":"pi_123",` +
	`"metadata":{"hm_plugin":"quotes","quote_id":"7"}}}}`

// webhookHost is a fake host with Stripe keys and a fixed clock.
func webhookHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `","notify_email":"owner@example.com"}`
	fixedNow(t, webhookAt)
	return h
}

func webhookReq(body, sig string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/stripe/webhook", Body: body,
		Headers: map[string]string{"content-type": "application/json"}}
	if sig != "" {
		r.Headers["stripe-signature"] = sig
	}
	return r
}

func signed(body string) sdk.HTTPRequest {
	return webhookReq(body, stripeSig(testWebhookSecret, body, webhookAt))
}

func TestWebhookRefusesBeforeTheDatabase(t *testing.T) {
	foreign := strings.Replace(completedBody, `"hm_plugin":"quotes"`, `"hm_plugin":"stay-booking"`, 1)
	for name, c := range map[string]struct {
		req  sdk.HTTPRequest
		code int
		word string
	}{
		"no signature":    {webhookReq(completedBody, ""), 400, "bad signature"},
		"wrong signature": {webhookReq(completedBody, stripeSig("whsec_otherother1234", completedBody, webhookAt)), 400, "bad signature"},
		"foreign plugin":  {signed(foreign), 200, "ignored"},
		"other type":      {signed(strings.Replace(completedBody, "session.completed", "charge.refunded", 1)), 200, "ignored"},
		"not paid yet":    {signed(strings.Replace(completedBody, `"paid"`, `"unpaid"`, 1)), 200, "ignored"},
		"bad session id":  {signed(strings.Replace(completedBody, "cs_test_1", "xx_1", 1)), 400, "bad request"},
		"bad event id":    {signed(strings.Replace(completedBody, "evt_1", "x", 1)), 400, "bad request"},
		"not JSON":        {sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/stripe/webhook", Body: completedBody, Headers: map[string]string{"content-type": "text/plain"}}, 400, "bad request"},
	} {
		h := webhookHost(t)
		resp, _ := serve(c.req)
		if resp.Status != c.code || !strings.Contains(resp.Body, `"`+c.word+`"`) {
			t.Errorf("%s: %d %q, want %d %q", name, resp.Status, resp.Body, c.code, c.word)
		}
		if n := len(h.dbCalls()); n != 0 {
			t.Errorf("%s: %d db calls", name, n)
		}
		if len(h.mails) != 0 {
			t.Errorf("%s: mails sent", name)
		}
	}
}

func TestWebhookNotConfigured(t *testing.T) {
	h := webhookHost(t)
	h.settings = `{}`
	if resp, _ := serve(signed(completedBody)); resp.Status != 400 || !strings.Contains(resp.Body, "not configured") {
		t.Errorf("answer = %d %q", resp.Status, resp.Body)
	}
	h.settings = ""
	if resp, _ := serve(signed(completedBody)); resp.Status != 503 {
		t.Errorf("settings error answered %d, want 503", resp.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a db call ran")
	}
}

func TestWebhookDuplicateAndPaid(t *testing.T) {
	h := webhookHost(t)
	h.affected = func(call) int64 { return 0 }
	h.answer = func(c call) (string, error) {
		if c.sql == webhookOutcomeSQL {
			return `"paid"`, nil
		}
		return "null", nil
	}
	resp, _ := serve(signed(completedBody))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"duplicate"`) || len(h.mails) != 0 {
		t.Fatalf("duplicate: %d %q, %d mails", resp.Status, resp.Body, len(h.mails))
	}

	h = webhookHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case webhookOutcomeSQL:
			return `"paid"`, nil
		case paidInfoSQL:
			return `{"ref":"Q-1042","version":2,"customer_name":"Priya Shah","customer_email":"priya@example.com","amount_minor":171360,"currency":"GBP"}`, nil
		}
		return "null", nil
	}
	resp, _ = serve(signed(completedBody))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"paid"`) || len(h.mails) != 1 {
		t.Fatalf("paid: %d %q, %d mails", resp.Status, resp.Body, len(h.mails))
	}
	if subj, _ := h.mails[0]["subject"].(string); subj != "Deposit paid for quote Q-1042" {
		t.Errorf("subject = %q", subj)
	}
	first := h.dbCalls()[0]
	want := []any{"evt_1", "cs_test_1", "checkout.session.completed", "pi_123", webhookAt, int64(171360), "gbp", "", 0, false}
	if first.sql != webhookPaidSQL || len(first.args) != len(want) {
		t.Fatalf("first call = %+v", first)
	}
	for i := range want {
		if first.args[i] != want[i] {
			t.Errorf("arg %d = %#v, want %#v", i+1, first.args[i], want[i])
		}
	}
	if strings.Contains(strings.Join(h.logs, " "), "evt_1") {
		t.Error("the event was logged")
	}

	// An ignored outcome sends nothing.
	h = webhookHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == webhookOutcomeSQL {
			return `"ignored"`, nil
		}
		return "null", nil
	}
	resp, _ = serve(signed(completedBody))
	if !strings.Contains(resp.Body, `"ignored"`) || len(h.mails) != 0 {
		t.Errorf("ignored: %q, %d mails", resp.Body, len(h.mails))
	}
}

func TestWebhookLostDateSendsOneMail(t *testing.T) {
	h := webhookHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case webhookOutcomeSQL:
			return `"lost_date"`, nil
		case lostInfoSQL:
			return `{"ref":"Q-1042","customer_name":"Priya Shah","customer_email":"priya@example.com","amount_minor":171360,"currency":"GBP","resource_name":"Studio","date":"2027-02-01"}`, nil
		}
		return "null", nil
	}
	resp, _ := serve(signed(completedBody))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"lost_date"`) || len(h.mails) != 1 {
		t.Fatalf("lost date: %d %q, %d mails", resp.Status, resp.Body, len(h.mails))
	}
	if subj, _ := h.mails[0]["subject"].(string); !strings.Contains(subj, "A deposit was paid for a date that is no longer free") {
		t.Errorf("subject = %q", subj)
	}
}

func TestWebhookExpiredAndDatabaseError(t *testing.T) {
	h := webhookHost(t)
	h.answer = func(c call) (string, error) { return `"expired"`, nil }
	body := strings.NewReplacer("session.completed", "session.expired").Replace(completedBody)
	resp, _ := serve(signed(body))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"expired"`) || h.dbCalls()[0].sql != webhookExpiredSQL || len(h.mails) != 0 {
		t.Errorf("expired: %d %q", resp.Status, resp.Body)
	}

	h = webhookHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	if resp, _ := serve(signed(completedBody)); resp.Status != 503 {
		t.Errorf("database error answered %d, want 503", resp.Status)
	}
}

func TestWebhookSQLGuardWords(t *testing.T) {
	for _, q := range []string{webhookPaidSQL, webhookExpiredSQL, webhookOutcomeSQL, paidInfoSQL} {
		assertGuardWords(t, q)
	}
}

func TestWebhookDelayedPaymentEvents(t *testing.T) {
	asyncBody := func(typ, status string) string {
		return strings.NewReplacer("session.completed", typ, `"paid"`, `"`+status+`"`).Replace(completedBody)
	}
	// completed with an unpaid delayed method: nothing is read or stored.
	h := webhookHost(t)
	resp, _ := serve(signed(asyncBody("session.completed", "unpaid")))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"ignored"`) || len(h.dbCalls()) != 0 {
		t.Errorf("unpaid completed: %d %q, %d db calls", resp.Status, resp.Body, len(h.dbCalls()))
	}
	// async_payment_succeeded marks paid like a paid completed.
	h = webhookHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == webhookOutcomeSQL {
			return `"paid"`, nil
		}
		return "null", nil
	}
	resp, _ = serve(signed(asyncBody("session.async_payment_succeeded", "paid")))
	if !strings.Contains(resp.Body, `"paid"`) || h.dbCalls()[0].sql != webhookPaidSQL ||
		h.dbCalls()[0].args[2] != "checkout.session.async_payment_succeeded" {
		t.Errorf("async succeeded: %q %+v", resp.Body, h.dbCalls())
	}
	// async_payment_failed never marks paid, even with a paid-looking body.
	h = webhookHost(t)
	h.answer = func(call) (string, error) { return `"expired"`, nil }
	resp, _ = serve(signed(asyncBody("session.async_payment_failed", "paid")))
	if !strings.Contains(resp.Body, `"expired"`) || h.dbCalls()[0].sql != webhookExpiredSQL || len(h.mails) != 0 {
		t.Errorf("async failed: %q %+v", resp.Body, h.dbCalls())
	}
}

func TestWebhookUnmatchedPaidEventIsLoggedAndMailed(t *testing.T) {
	h := webhookHost(t)
	h.affected = func(call) int64 { return 0 }
	h.answer = func(c call) (string, error) { return "null", nil } // not recorded, no quote known
	resp, _ := serve(signed(completedBody))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"unmatched"`) {
		t.Fatalf("unmatched: %d %q", resp.Status, resp.Body)
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "A Stripe payment needs your attention" {
		t.Fatalf("mails = %v", h.mails)
	}
	if !strings.Contains(strings.Join(h.logs, " "), "matched no deposit (session cs_test_1)") || strings.Contains(strings.Join(h.logs, " "), "evt_1") {
		t.Errorf("logs = %v", h.logs)
	}
}
