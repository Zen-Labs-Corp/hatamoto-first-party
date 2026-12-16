package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func giftAidCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "giftaid_declarations") && c.sql != dropUnpaidDeclsSQL && c.sql != dropUnpaidDonorsSQL {
			out = append(out, c)
		}
	}
	return out
}

func TestGiftAidStepOrderAndArgs(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	upkeep(upkeepBudget)
	got := giftAidCalls(h)
	wantSQL := []string{giftAidEndCancelledSQL, giftAidEndSingleSQL, giftAidLapseSQL, giftAidDropUnpaidSQL, giftAidDeleteSQL}
	if len(got) != len(wantSQL) {
		t.Fatalf("%d statements, want %d", len(got), len(wantSQL))
	}
	for i, c := range got {
		if c.sql != wantSQL[i] {
			t.Errorf("statement %d is %.40q", i+1, c.sql)
		}
		assertGuardWords(t, c.sql)
	}
	if len(got[0].args) != 0 || len(got[1].args) != 0 {
		t.Error("the end statements take no arguments")
	}
	if a := got[2].args; len(a) != 1 || a[0] != "2020-01-15T12:00:00Z" {
		t.Errorf("lapse args = %v", a)
	}
	if a := got[3].args; len(a) != 1 || a[0] != 200 {
		t.Errorf("drop unpaid args = %v", a)
	}
	if a := got[4].args; len(a) != 2 || a[0] != "2021-01-15T12:00:00Z" || a[1] != 200 {
		t.Errorf("delete args = %v", a)
	}
}

func TestGiftAidStepErrorKeepsLaterSteps(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == giftAidLapseSQL {
			return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "ann@example.org"}
		}
		return inner(c)
	}
	upkeep(upkeepBudget)
	if sqlHas(h, "DELETE FROM stripe_events") != 1 || len(giftAidCalls(h)) != 3 {
		t.Errorf("later steps: %d giftaid statements", len(giftAidCalls(h)))
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "upkeep giftaid failed: timeout") || strings.Contains(h.logs[0], "example.org") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestGiftAidStepStopsWhenOver(t *testing.T) {
	h := newFakeHost(t)
	if err := giftAidStep(defaultSettings(), func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	for _, c := range h.dbCalls() {
		if strings.HasPrefix(c.sql, "DELETE") {
			t.Errorf("deleted after the budget: %.40q", c.sql)
		}
	}
	if len(h.dbCalls()) != 3 {
		t.Errorf("%d calls", len(h.dbCalls()))
	}
}

func TestGiftAidSQLRules(t *testing.T) {
	for sql, parts := range map[string][]string{
		giftAidEndCancelledSQL: {"end_reason = 'cancelled'", "s.cancelled_at", "x.ended_at IS NULL"},
		giftAidEndSingleSQL:    {"scope = 'this_gift'", "end_reason = 'single_gift'", "o.frequency = 'one_off'"},
		giftAidLapseSQL:        {"last_gift_at >= $1", "status <> 'cancelled'", "end_reason = 'lapsed'", "x.ended_at IS NULL"},
		giftAidDropUnpaidSQL:   {"'expired', 'failed'", "o.created_at < now() - interval '30 days'"},
		giftAidDeleteSQL:       {"ended_at < $1"},
	} {
		for _, p := range parts {
			if !strings.Contains(sql, p) {
				t.Errorf("%.30q lacks %q", sql, p)
			}
		}
		if strings.Contains(sql, "paid_at >= $1") || strings.Contains(sql, "amount_minor") {
			t.Errorf("%.30q breaks a rule", sql)
		}
	}
}
