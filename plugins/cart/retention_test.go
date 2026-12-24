package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func retainCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if c.sql == sqlRetainOrders {
			out = append(out, c)
		}
	}
	return out
}

func TestRetainCutoff(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"retention_years":6}`
	answerWith(h, `{"count":0}`)
	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	got := retainCalls(h)
	if len(got) != 1 || got[0].args[0] != "2021-01-01T12:00:00Z" || got[0].args[1] != stamp(now()) {
		t.Fatalf("calls = %+v", got)
	}
	h.calls = nil
	h.settings = `{}` // default 6
	_ = retainOrders(never)
	if got := retainCalls(h); len(got) != 1 || got[0].args[0] != "2021-01-01T12:00:00Z" {
		t.Errorf("default cut-off = %+v", got)
	}
	h.calls = nil
	h.settings = `{"retention_years":1}`
	_ = retainOrders(never)
	if got := retainCalls(h); got[0].args[0] != "2026-01-01T12:00:00Z" {
		t.Errorf("1 year cut-off = %+v", got)
	}
}

func TestRetainBatches(t *testing.T) {
	h := newFakeHost(t)
	counts := []string{`{"count":200}`, `{"count":200}`, `{"count":7}`}
	h.answer = func(c call) (string, error) {
		if c.sql != sqlRetainOrders {
			return `{"count":0}`, nil
		}
		n := counts[0]
		counts = counts[1:]
		return n, nil
	}
	if err := retainOrders(never); err != nil || len(retainCalls(h)) != 3 {
		t.Errorf("200,200,7: %d calls, err %v", len(retainCalls(h)), err)
	}
	h = newFakeHost(t)
	answerWith(h, `{"count":200}`)
	if err := retainOrders(never); err != nil || len(retainCalls(h)) != 5 {
		t.Errorf("full batches: %d calls, err %v; want at most 5 a run", len(retainCalls(h)), err)
	}
}

func TestRetainStopsWhenOver(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"count":200}`)
	checks := 0
	if err := retainOrders(func() bool { checks++; return checks > 2 }); err != nil || len(retainCalls(h)) != 2 {
		t.Errorf("%d calls, err %v; want 2", len(retainCalls(h)), err)
	}
}

func TestRetainSettingsFailure(t *testing.T) {
	h := newFakeHost(t)
	callHostOrig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
		}
		return callHostOrig(fn, args, out)
	}
	t.Cleanup(func() { callHost = callHostOrig })
	maintain(maintainBudget)
	if len(retainCalls(h)) != 0 {
		t.Error("retention ran without its settings")
	}
	var logged bool
	for _, l := range h.logs {
		if strings.Contains(l, "retain failed: "+sdk.ErrUnavailable) {
			logged = true
		}
		if strings.Contains(l, "secret") {
			t.Errorf("log leaks the message: %q", l)
		}
	}
	if !logged {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestRetainStatementGuardWords(t *testing.T) {
	assertGuardWords(t, sqlRetainOrders)
	for _, want := range []string{"anonymised_at IS NULL", "FOR UPDATE SKIP LOCKED", "LIMIT 200", "created_at < $1"} {
		if !strings.Contains(sqlRetainOrders, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	for _, want := range []string{"checkout_email = ''", "UPDATE orders SET subject = ''", "UPDATE discount_uses SET email_hash = NULL", "UPDATE gift_cards SET recipient_email = '', message = ''"} {
		if !strings.Contains(sqlRetainOrders, want) || !strings.Contains(sqlEraseOrders, want) {
			t.Errorf("a statement lacks %q", want)
		}
	}
	if strings.Count(sqlRetainOrders, "DELETE") != 4 || !strings.Contains(sqlRetainOrders, "DELETE FROM stripe_customers s WHERE s.subject IN") || !strings.Contains(sqlRetainOrders, "DELETE FROM reminders WHERE cart_id") ||
		!strings.Contains(sqlRetainOrders, "DELETE FROM review_requests WHERE order_id") || !strings.Contains(sqlRetainOrders, "DELETE FROM review_tokens WHERE order_id") {
		t.Error("a use row must stay: it keeps counting; only the cart's reminder and the order's review rows are deleted")
	}
	if strings.Contains(sqlRetainOrders, ";") || strings.Contains(sqlRetainOrders, "%") {
		t.Error("not a finished single statement")
	}
	for _, kept := range []string{"ship_country", "country =", "items_total", "payment_intent", "confirms", "created_at ="} {
		if strings.Contains(sqlRetainOrders, kept) {
			t.Errorf("statement touches %q, which stays for the books", kept)
		}
	}
}

func TestRetainClearsStaffCardsOnce(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"retention_years":6}`
	answerWith(h, `{"count":0}`)
	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	var cards []call
	for _, c := range h.calls {
		if c.sql == sqlRetainStaffCards {
			cards = append(cards, c)
		}
	}
	if len(cards) != 1 || cards[0].args[0] != "2021-01-01T12:00:00Z" {
		t.Errorf("staff card calls = %+v", cards)
	}
	assertGuardWords(t, sqlRetainStaffCards)
	assertGuardWords(t, sqlEraseCards)
}
