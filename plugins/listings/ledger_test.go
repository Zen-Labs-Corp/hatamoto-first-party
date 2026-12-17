package main

import (
	"errors"
	"strings"
	"testing"
)

func TestLedgerSpendRetriesOnceOnNull(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "null", nil }
	if _, err := ledgerSpend(1, "entry", "", nil, now()); !errors.Is(err, errNoLedgerCredit) {
		t.Fatalf("err = %v, want errNoLedgerCredit", err)
	}
	if n := len(planSQLCalls(h, "UPDATE lst_credits")); n != 2 {
		t.Errorf("%d spend tries, want 2", n)
	}

	h2 := newFakeHost(t)
	tries := 0
	h2.answer = func(call) (string, error) {
		tries++
		if tries == 1 {
			return "null", nil
		}
		return `{"id":7,"grant_id":3,"days":30,"featured_days":0}`, nil
	}
	got, err := ledgerSpend(1, "renew", "e1", nil, now())
	if err != nil || got.ID != 7 || got.GrantID != 3 || got.Days != 30 {
		t.Errorf("spend = %+v, %v", got, err)
	}
}

func TestLedgerSpendArgs(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":1,"grant_id":2,"days":0,"featured_days":0}`, nil }
	p := int64(44)
	if _, err := ledgerSpend(5, "feature", "e9", &p, now()); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()[0]
	if c.args[0] != int64(5) || c.args[1] != "feature" || c.args[2] != "feature" || c.args[3] != "e9" || c.args[4] != int64(44) {
		t.Errorf("args = %v", c.args)
	}
}

func TestLedgerSpendRejectsReasonBeforeSQL(t *testing.T) {
	h := newFakeHost(t)
	for _, reason := range []string{"", "purchase", "returned", "removed", "free", "x"} {
		if _, err := ledgerSpend(1, reason, "", nil, now()); err == nil {
			t.Errorf("reason %q accepted", reason)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("%d database calls for a bad reason", len(h.dbCalls()))
	}
}

func TestLedgerSQLAvoidsGuardWordsAndSQLClock(t *testing.T) {
	for name, q := range map[string]string{
		"grant": ledgerGrantSQL, "spend": ledgerSpendSQL, "return": ledgerReturnSQL,
		"remove": ledgerRemoveSQL, "free": ledgerFreeSQL, "balance": ledgerBalanceSQL,
	} {
		assertGuardWords(t, q)
		if strings.Contains(strings.ToLower(q), "now()") {
			t.Errorf("%s reads the SQL clock", name)
		}
	}
}
