package main

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// withdrawRouteHost serves one paid order of a DE shop and records the withdraw statement.
func withdrawRouteHost(t *testing.T, mods map[string]any) *fakeHost {
	h := newFakeHost(t)
	m := map[string]any{"paid_at": "2026-12-28T10:00:00Z", "lines": []any{
		map[string]any{"pos": 1, "product_id": "p1", "name": "Tea towel", "unit_amount": 1400, "qty": 1},
		map[string]any{"pos": 2, "product_id": "p2", "name": "Gift card", "unit_amount": 750, "qty": 2, "no_withdrawal": true},
		map[string]any{"pos": 3, "product_id": "p3", "name": "Salt", "unit_amount": 300, "qty": 3},
	}}
	for k, v := range mods {
		m[k] = v
	}
	order := orderJSON(m)
	h.settings = `{"currency":"GBP","shop_country":"DE"}`
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlOrderByToken:
			return order, nil
		case sqlWithdraw:
			return `{"id":9}`, nil
		}
		return "null", nil
	}
	return h
}

// withdrawBody is a form with the token and the given pairs (a name may repeat).
func withdrawBody(kv ...string) post {
	v := url.Values{"t": {testToken}}
	for i := 0; i < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return post{pattern: "/withdraw", body: v.Encode()}
}

func sentWithdraws(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if c.sql == sqlWithdraw {
			out = append(out, c)
		}
	}
	return out
}

func noCookies(t *testing.T, res sdk.HTTPResponse) {
	t.Helper()
	if len(res.SetCookies) != 0 {
		t.Errorf("cookies = %+v", res.SetCookies)
	}
}

func TestWithdrawNoToken404NoCalls(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	for _, body := range []string{"line=1", "t=nope&line=1", "t=" + strings.Repeat("g", 32)} {
		if res := send(t, post{pattern: "/withdraw", body: body}); res.Status != 404 {
			t.Errorf("%q = %d", body, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls", len(h.calls))
	}
}

func TestWithdrawUnknownToken404(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	h.answer = func(call) (string, error) { return "null", nil }
	if res := send(t, withdrawBody("line", "1")); res.Status != 404 || len(sentWithdraws(h)) != 0 {
		t.Errorf("status %d", res.Status)
	}
}

func TestWithdrawCrossSite403(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	p := withdrawBody("line", "1")
	p.headers = map[string]string{"content-type": "application/x-www-form-urlencoded", "sec-fetch-site": "cross-site"}
	if res := send(t, p); res.Status != 403 || len(h.calls) != 0 {
		t.Errorf("status %d, %d calls", res.Status, len(h.calls))
	}
}

func TestWithdrawStoresOneTimestamp(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	res := send(t, withdrawBody("line", "1", "line", "3", "line", "3", "line", "9", "line", "x"))
	wantSee(t, res, "/order?t="+testToken+"&w=done", "")
	noCookies(t, res)
	got := sentWithdraws(h)
	if len(got) != 1 || len(got[0].args) != 3 {
		t.Fatalf("withdraw calls = %+v", got)
	}
	a := got[0].args
	if a[1] != "2027-01-01T12:00:00Z" || a[2] != `[{"pos":1,"qty":1},{"pos":3,"qty":3}]` {
		t.Errorf("args = %v", a)
	}
}

func TestWithdrawClosedRefused(t *testing.T) {
	h := withdrawRouteHost(t, map[string]any{"status": "shipped", "shipped_at": "2026-12-01T12:00:00Z"})
	res := send(t, withdrawBody("line", "1"))
	wantSee(t, res, "/order?t="+testToken+"&w=confirm", "")
	if len(sentWithdraws(h)) != 0 {
		t.Error("a closed window stored a withdrawal")
	}
}

func TestWithdrawNoWithdrawalLineRefused(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	wantSee(t, send(t, withdrawBody("line", "2")), "/order?t="+testToken+"&w=pick", "")
	wantSee(t, send(t, withdrawBody()), "/order?t="+testToken+"&w=pick", "")
	if len(sentWithdraws(h)) != 0 {
		t.Error("nothing withdrawable was chosen, yet a row was stored")
	}
}

func TestWithdrawDisabledGB(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	h.settings = `{"currency":"GBP"}`
	wantSee(t, send(t, withdrawBody("line", "1")), "/order?t="+testToken+"&w=confirm", "")
	if len(sentWithdraws(h)) != 0 {
		t.Error("a non-EU shop stored a withdrawal")
	}
}

func TestWithdrawExistingGoesToReceipt(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlWithdrawalOf {
			return withdrawRow, nil
		}
		return inner(c)
	}
	wantSee(t, send(t, withdrawBody("line", "1")), "/order?t="+testToken+"&w=done", "")
	if len(sentWithdraws(h)) != 0 {
		t.Error("a second withdrawal was stored")
	}
}

func TestWithdrawHostError(t *testing.T) {
	h := withdrawRouteHost(t, nil)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlWithdraw {
			return "", errors.New("db down")
		}
		return inner(c)
	}
	res := send(t, withdrawBody("line", "1"))
	wantSee(t, res, "/order?t="+testToken+"&w=error", "")
	noCookies(t, res)
}

func TestWithdrawStatementGuardWords(t *testing.T) {
	assertGuardWords(t, sqlWithdraw)
	for _, want := range []string{"NOT EXISTS (SELECT 1 FROM withdrawals", "ON CONFLICT (dedupe) DO NOTHING RETURNING order_id", "INSERT INTO withdrawals", mailOwnerWithdrawal + ":", mailWithdrawalReceived + ":"} {
		if !strings.Contains(sqlWithdraw, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	if strings.Contains(sqlWithdraw, ";") || strings.Contains(sqlWithdraw, "%") {
		t.Error("not a finished single statement")
	}
}
