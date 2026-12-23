package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestMaintainPrunes(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRetainOrders {
			return `{"count":0}`, nil
		}
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		if c.sql == sqlCollectionsAll {
			return `[]`, nil
		}
		if c.sql != sqlPruneCarts {
			return `{"count":0,"sessions":[]}`, nil
		}
		if n++; n > 12 {
			return `{"rows_affected":3}`, nil
		}
		return `{"rows_affected":200}`, nil
	}
	maintain(maintainBudget)
	if len(h.calls) != 18 {
		t.Fatalf("%d calls, want 13 prune batches, 1 expiry, 1 retention, 1 limits prune and 2 collections statements: full batches go on past any fixed count", len(h.calls))
	}
	for _, c := range h.calls[:13] {
		if c.sql != sqlPruneCarts || len(c.args) != 1 || c.args[0] != stamp(now().Add(-720*time.Hour)) {
			t.Errorf("call = %+v", c)
		}
	}
	if h.calls[0].args[0] != "2026-12-02T12:00:00Z" {
		t.Errorf("cutoff = %v", h.calls[0].args[0])
	}
}

func TestMaintainStopsOnShortBatch(t *testing.T) {
	h := newFakeHost(t)
	rows := []string{`{"rows_affected":200}`, `{"rows_affected":7}`}
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRetainOrders {
			return `{"count":0}`, nil
		}
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		if c.sql == sqlCollectionsAll {
			return `[]`, nil
		}
		if c.sql != sqlPruneCarts {
			return `{"count":0,"sessions":[]}`, nil
		}
		r := rows[0]
		rows = rows[1:]
		return r, nil
	}
	maintain(maintainBudget)
	if len(h.calls) != 7 { // two prune batches, one expiry, one retention, one limits prune, two collections statements
		t.Errorf("%d calls, want 7", len(h.calls))
	}
}

func TestPruneStopsWhenOver(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"rows_affected":200}`, nil }
	checks := 0
	err := pruneCarts(func() bool { checks++; return checks > 2 })
	if err != nil || len(h.calls) != 2 {
		t.Errorf("%d batches, err %v; want 2 batches", len(h.calls), err)
	}
}

func TestMaintainFailOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	maintain(maintainBudget) // must not panic or fail
	if len(h.calls) != 5 {
		t.Errorf("%d calls after an error, want prune, expiry, retention, limits, collections", len(h.calls))
	}
	if len(h.logs) != 5 || !strings.Contains(h.logs[0], sdk.ErrUnavailable) || strings.Contains(h.logs[0], "secret") {
		t.Errorf("logs = %v", h.logs)
	}
	h.answer = func(c call) (string, error) { return "", errors.New("plain") }
	h.logs = nil
	maintain(maintainBudget)
	if len(h.logs) != 5 || !strings.HasSuffix(h.logs[0], ": error") {
		t.Errorf("logs = %v", h.logs)
	}
}

// expiryHost answers prune with a short batch and expiry with the batches in
// order; a Stripe call answers 200 or, for the ids in refuse, 402.
func expiryHost(t *testing.T, batches []string, refuse map[string]bool) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testHookKey + `"}`
	h.answer = func(c call) (string, error) {
		if c.sql == sqlPruneCarts {
			return `{"rows_affected":0}`, nil
		}
		if c.sql == sqlRetainOrders {
			return `{"count":0}`, nil
		}
		if c.sql == sqlPruneLimits {
			return `{"rows_affected":0}`, nil
		}
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		if c.sql == sqlCollectionsAll {
			return `[]`, nil
		}
		b := batches[0]
		batches = batches[1:]
		return b, nil
	}
	h.fetch = func(a map[string]any) (string, error) {
		u, _ := a["url"].(string)
		for id := range refuse {
			if strings.Contains(u, id) {
				return `{"status":402,"body":"{}"}`, nil
			}
		}
		return `{"status":200,"body":"{}"}`, nil
	}
	return h
}

func expireCalls(h *fakeHost) (n int) {
	for _, c := range h.calls {
		if c.sql == expireStmt {
			n++
		}
	}
	return
}

func TestMaintainExpiresWithNow(t *testing.T) {
	h := expiryHost(t, []string{`{"count":1,"sessions":["cs_test_a"]}`}, nil)
	maintain(maintainBudget)
	var got *call
	for i := range h.calls {
		if h.calls[i].sql == expireStmt {
			got = &h.calls[i]
		}
	}
	if got == nil || len(got.args) != 2 || got.args[0] != stamp(now()) || got.args[1] != float64(50) && got.args[1] != 50 {
		t.Fatalf("expire call = %+v", got)
	}
	if len(h.fetches) != 1 || !strings.HasSuffix(h.fetches[0]["url"].(string), "/v1/checkout/sessions/cs_test_a/expire") {
		t.Errorf("fetches = %v", h.fetches)
	}
}

func TestMaintainExpiryStopsOnShortBatch(t *testing.T) {
	full := `{"count":50,"sessions":[]}`
	h := expiryHost(t, []string{full, full, `{"count":2,"sessions":["cs_test_a","cs_test_b"]}`}, nil)
	maintain(maintainBudget)
	if n := expireCalls(h); n != 3 {
		t.Errorf("%d expiry batches, want 3", n)
	}
	if len(h.fetches) != 2 {
		t.Errorf("%d sessions closed, want 2", len(h.fetches))
	}
}

func TestExpiryStopsWhenOver(t *testing.T) {
	full := `{"count":50,"sessions":[]}`
	h := expiryHost(t, []string{full, full, full, full}, nil)
	checks := 0
	if err := expireLapsed(func() bool { checks++; return checks > 2 }); err != nil {
		t.Fatal(err)
	}
	if n := expireCalls(h); n != 2 {
		t.Errorf("%d batches, want 2", n)
	}
}

func TestMaintainStripeFailureKeepsGoing(t *testing.T) {
	h := expiryHost(t, []string{`{"count":50,"sessions":["cs_test_a","cs_test_b"]}`, `{"count":0,"sessions":[]}`}, map[string]bool{"cs_test_a": true})
	maintain(maintainBudget)
	if len(h.fetches) != 2 || expireCalls(h) != 2 {
		t.Errorf("%d fetches, %d batches; a refused session must not stop the run", len(h.fetches), expireCalls(h))
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "cs_test") || strings.Contains(h.logs[0], testStripeKey) {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestMaintainPruneRunsWhenExpiryFails(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == expireStmt {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return `{"rows_affected":0}`, nil
	}
	maintain(maintainBudget)
	if len(h.calls) < 2 || h.calls[0].sql != sqlPruneCarts {
		t.Errorf("calls = %+v", h.calls)
	}
}
