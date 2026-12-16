package main

import (
	"net/http"
	"strings"
	"testing"
)

const recurringRows = `[
{"id":9,"status":"past_due","frequency":"monthly","amount_minor":1000,"currency":"GBP","label":"Roof","first_name":"Ada","last_name":"L","started_at":"2026-12-01T10:00:00Z","current_period_end":"2027-01-01T10:00:00Z","failed_at":"2027-01-02T08:00:00Z","cancelled_at":null},
{"id":8,"status":"active","frequency":"yearly","amount_minor":5000,"currency":"GBP","label":"Fund","first_name":"","last_name":"","started_at":"2026-11-01T10:00:00Z","current_period_end":null,"failed_at":null,"cancelled_at":null}]`

func recurringHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == recurringCountsSQL {
			return `{"monthly_donors":186,"new_month":14,"failed":3,"cancelled_month":2}`, nil
		}
		return recurringRows, nil
	}
	return h
}

func TestRecurringAdminFigures(t *testing.T) {
	h := recurringHost(t)
	res := adminGet(t, adminReq("/admin/recurring", "editor", nil))
	if res.Status != 200 {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	for _, w := range []string{`"monthly_donors":186`, `"new_month":14`, `"failed":3`, `"cancelled_month":2`,
		`"donor":"Anonymous"`, `"donor":"Ada L"`, `"failed_at":"2027-01-02"`, `"amount":"£10"`, `"since":"2026-12-01"`} {
		if !strings.Contains(res.Body, w) {
			t.Errorf("body lacks %s: %s", w, res.Body)
		}
	}
	if strings.Index(res.Body, `"id":9`) > strings.Index(res.Body, `"id":8`) {
		t.Error("the past due row must come first")
	}
	if c := h.dbCalls()[0]; c.args[0] != "2027-01-01T00:00:00Z" {
		t.Errorf("month start %v", c.args[0])
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		for _, bad := range []string{"email", "stripe_"} {
			if strings.Contains(strings.ToLower(c.sql), bad) {
				t.Errorf("SQL selects %s", bad)
			}
		}
	}
	for _, bad := range []string{"sub_", "cus_", "@"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("body has %q", bad)
		}
	}
}

func TestRecurringAdminStatusFilter(t *testing.T) {
	h := recurringHost(t)
	adminGet(t, adminReq("/admin/recurring", "owner", map[string][]string{"status": {"past_due"}}))
	if c := h.dbCalls()[1]; c.args[0] != "past_due" {
		t.Errorf("status arg %v", c.args[0])
	}
	h = recurringHost(t)
	res := adminGet(t, adminReq("/admin/recurring", "owner", map[string][]string{"status": {"bogus"}}))
	if res.Status != http.StatusBadRequest || len(h.dbCalls()) != 0 {
		t.Errorf("%d, %d db calls", res.Status, len(h.dbCalls()))
	}
}

func TestRecurringAdminUnavailable(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errNoRows }
	res := adminGet(t, adminReq("/admin/recurring", "owner", nil))
	if res.Status != http.StatusServiceUnavailable || !strings.Contains(res.Body, "unavailable") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}
