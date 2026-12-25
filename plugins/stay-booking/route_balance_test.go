package main

import (
	"net/url"
	"strings"
	"testing"
)

const balanceExpireCS = "POST https://api.stripe.com/v1/checkout/sessions/cs_test_old1/expire"

// balanceCell is a confirmed whole-home booking that owes 42350 cents.
func balanceCell(mods ...string) string {
	base := []string{`"balance_cents":0,`, `"balance_cents":42350,"balance_due":"2027-02-10","paid_cents":9250,`}
	return confirmedCell(append(base, mods...)...)
}

func balancePost(extra url.Values) url.Values {
	v := url.Values{"t": {detailToken()}}
	for k, vals := range extra {
		v[k] = vals
	}
	return v
}

func postBalance(t *testing.T, h *payHostT, v url.Values) url.Values {
	t.Helper()
	r := formReq(v.Encode(), map[string]string{"origin": siteURL})
	r.Pattern, r.Path = routePayBalance, routePayBalance
	return post(t, r)
}

func newBalanceHost(t *testing.T, mods ...string) *payHostT {
	h := newPayHost(t)
	h.booking = balanceCell(mods...)
	return h
}

func TestBalancePayChargesServerAmountOnly(t *testing.T) {
	h := newBalanceHost(t)
	loc := postBalance(t, h, balancePost(url.Values{"amount": {"1"}, "unit_amount": {"1"}}))
	if loc.Get("_path") != "/my-booking" || loc.Get("step") != stepBalancePay || loc.Get("t") != detailToken() {
		t.Fatalf("location = %v", loc)
	}
	f := h.createForm(t)
	if f.Get("line_items[0][price_data][unit_amount]") != "42350" || f.Get("metadata[kind]") != payKindBalance ||
		f.Get("client_reference_id") != "sbtestpay01" || !strings.Contains(f.Get("success_url"), "step=balance_done") {
		t.Errorf("session form = %v", f)
	}
	rec := h.statements("INSERT INTO stay_payments")
	if len(rec) != 1 || rec[0].args[3] != int64(42350) || rec[0].args[5] != payKindBalance {
		t.Errorf("recorded = %+v", rec)
	}
}

func TestBalancePayRefusals(t *testing.T) {
	cases := map[string]struct {
		mods  []string
		token string
	}{
		"bad token":    {token: "not-a-token"},
		"no balance":   {mods: []string{`"balance_due":"2027-02-10"`, `"balance_due":""`}},
		"already paid": {mods: []string{`"balance_due":"2027-02-10"`, `"balance_due":"2027-02-10","balance_paid_at":"2027-01-05T10:00:00Z"`}},
		"cancelled":    {mods: []string{`"status":"confirmed"`, `"status":"cancelled"`}},
		"nothing owed": {mods: []string{`"balance_cents":42350`, `"balance_cents":0`}},
		"held booking": {mods: []string{`"status":"confirmed"`, `"status":"held"`}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newBalanceHost(t, c.mods...)
			v := balancePost(nil)
			if c.token != "" {
				v.Set("t", c.token)
			}
			loc := postBalance(t, h, v)
			if loc.Get("_path") != "/my-booking" || loc.Get("step") != "" {
				t.Errorf("location = %v", loc)
			}
			if len(h.fetches) != 0 || len(h.statements("INSERT INTO stay_payments")) != 0 {
				t.Errorf("Stripe or the books were touched: %v", h.fetches)
			}
		})
	}
}

func TestBalancePayBadOrigin(t *testing.T) {
	h := newBalanceHost(t)
	r := formReq(balancePost(nil).Encode(), map[string]string{"origin": "https://evil.example"})
	r.Pattern, r.Path = routePayBalance, routePayBalance
	res, err := serve(r)
	if err != nil || res.Status != 403 || len(h.fetches) != 0 {
		t.Errorf("status %d err %v fetches %v", res.Status, err, h.fetches)
	}
}

func TestBalancePayReusesOpenSession(t *testing.T) {
	h := newBalanceHost(t)
	h.open = `{"id":3,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1","amount_cents":42350,"fresh":true}`
	loc := postBalance(t, h, balancePost(nil))
	if loc.Get("step") != stepBalancePay || len(h.fetches) != 0 {
		t.Errorf("location %v, fetches %v", loc, h.fetches)
	}
}

// A session older than its life is not reused even for the same amount: it
// ended at Stripe, and the guest gets a new one. The dead one is closed in the
// books without a call to Stripe.
func TestBalancePayReplacesEndedSession(t *testing.T) {
	h := newBalanceHost(t)
	h.open = `{"id":3,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1","amount_cents":42350,"fresh":false}`
	if loc := postBalance(t, h, balancePost(nil)); loc.Get("step") != stepBalancePay {
		t.Fatalf("location = %v", loc)
	}
	h.createForm(t)
	for _, f := range h.fetches {
		if f.method+" "+f.url == balanceExpireCS {
			t.Errorf("an ended session was expired at Stripe: %v", h.fetches)
		}
	}
	if len(h.statements("UPDATE stay_payments SET status = 'expired'")) != 1 {
		t.Error("the ended session was not closed in the books")
	}
}

func TestBalancePayReplacesOtherAmount(t *testing.T) {
	h := newBalanceHost(t)
	h.open = `{"id":3,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1","amount_cents":100,"fresh":true}`
	h.answers[balanceExpireCS] = [2]string{"200", `{}`}
	if loc := postBalance(t, h, balancePost(nil)); loc.Get("step") != stepBalancePay {
		t.Fatalf("location = %v", loc)
	}
	if f := h.createForm(t); f.Get("line_items[0][price_data][unit_amount]") != "42350" {
		t.Errorf("form = %v", f)
	}
	last := h.fetches[len(h.fetches)-1]
	if last.method+" "+last.url != balanceExpireCS {
		t.Errorf("the old session was not expired after the new one: %v", h.fetches)
	}
}

func TestBalancePayBadStripeURL(t *testing.T) {
	h := newBalanceHost(t)
	h.answers[stripeSess] = [2]string{"200", `{"id":"cs_test_new1","url":"https://evil.example/pay"}`}
	h.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_new1/expire"] = [2]string{"200", `{}`}
	loc := postBalance(t, h, balancePost(nil))
	if loc.Get("step") != stepBalanceFail {
		t.Fatalf("location = %v", loc)
	}
	if len(h.statements("INSERT INTO stay_payments")) != 0 {
		t.Error("a bad session was recorded")
	}
	last := h.fetches[len(h.fetches)-1]
	if !strings.HasSuffix(last.url, "/cs_test_new1/expire") {
		t.Errorf("session not expired: %v", h.fetches)
	}
}
