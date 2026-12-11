package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// hookBody is a minimal event of the given type.
func hookBody(id, typ string, object map[string]any) string {
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": map[string]any{"object": object}})
	return string(b)
}

// hookReq is a webhook post signed with the fake secret at the plugin clock.
func hookReq(body string) sdk.HTTPRequest {
	ts := strconv.FormatInt(now().Unix(), 10)
	return sdk.HTTPRequest{Method: http.MethodPost, Path: routeWebhook, Pattern: routeWebhook, Body: body,
		Headers: map[string]string{"content-type": "application/json", "stripe-signature": "t=" + ts + ",v1=" + sign(fakeHook, ts, body)}}
}

func hookStatus(t *testing.T, r sdk.HTTPRequest) (int, string) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
		t.Fatalf("body %q: %v", res.Body, err)
	}
	if len(got) != 1 {
		t.Errorf("the answer has more than a status word: %q", res.Body)
	}
	return res.Status, got["status"]
}

// An event that fails a check answers 400 and reads or writes nothing.
func TestWebhookRefusesBadRequests(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + fakeKey + `","stripe_webhook_secret":"` + fakeHook + `"}`
	body := hookBody("evt_1", "checkout.session.completed", map[string]any{"id": "cs_test_1"})
	ts := strconv.FormatInt(now().Unix(), 10)
	stale := strconv.FormatInt(now().Unix()-400, 10)
	req := func(mod func(*sdk.HTTPRequest)) sdk.HTTPRequest {
		r := hookReq(body)
		mod(&r)
		return r
	}
	cases := map[string]sdk.HTTPRequest{
		"no signature": req(func(r *sdk.HTTPRequest) { delete(r.Headers, "stripe-signature") }),
		"stale": req(func(r *sdk.HTTPRequest) {
			r.Headers["stripe-signature"] = "t=" + stale + ",v1=" + sign(fakeHook, stale, body)
		}),
		"other body": req(func(r *sdk.HTTPRequest) { r.Body = body + " " }),
		"wrong secret": req(func(r *sdk.HTTPRequest) {
			r.Headers["stripe-signature"] = "t=" + ts + ",v1=" + sign("whsec_otherfake01", ts, body)
		}),
		"garbage v1":      req(func(r *sdk.HTTPRequest) { r.Headers["stripe-signature"] = "t=" + ts + ",v1=zz" }),
		"not json":        hookReq("not json"),
		"b64 body":        req(func(r *sdk.HTTPRequest) { r.BodyB64 = "e30=" }),
		"wrong type":      req(func(r *sdk.HTTPRequest) { r.Headers["content-type"] = "text/plain" }),
		"empty body":      hookReq(""),
		"bad event id":    hookReq(hookBody("evt 1", "checkout.session.completed", nil)),
		"too large":       hookReq(strings.Repeat("a", maxWebhookBody+1)),
		"no content type": req(func(r *sdk.HTTPRequest) { delete(r.Headers, "content-type") }),
	}
	for name, r := range cases {
		if code, _ := hookStatus(t, r); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d database calls for refused requests", n)
	}
}

func TestWebhookNeedsBothKeys(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + fakeKey + `"}`
	if code, word := hookStatus(t, hookReq(hookBody("evt_1", "charge.refunded", nil))); code != http.StatusBadRequest || word != "not configured" {
		t.Errorf("one key = %d %q", code, word)
	}
	h.settings = `{}`
	if code, _ := hookStatus(t, hookReq(hookBody("evt_1", "charge.refunded", nil))); code != http.StatusBadRequest {
		t.Errorf("no keys = %d", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("the database was used without keys")
	}
}

func TestWebhookUnknownTypeIgnored(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + fakeKey + `","stripe_webhook_secret":"` + fakeHook + `"}`
	for _, typ := range []string{"customer.created", "checkout.session.async_payment_succeeded", "invoice.paid"} {
		if code, word := hookStatus(t, hookReq(hookBody("evt_1", typ, nil))); code != http.StatusOK || word != "ignored" {
			t.Errorf("%s = %d %q", typ, code, word)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("an ignored type touched the database")
	}
}

// Every statement of the pay part passes core's SQL guard words.
func TestPaySQLAvoidsGuardWords(t *testing.T) {
	for _, sql := range []string{startPaySQL, recordSessionSQL, payRowSelect, markDepositPaidSQL, markCardSavedSQL, refundDueSQL,
		markBookingLostSQL, markFeePaidSQL, markFeeFailedSQL, releaseSessionSQL, markRefundedAmountSQL, refundRowsSQL, markRefundedSQL, cancelSQL, payViewSQL} {
		assertGuardWords(t, sql)
	}
}
