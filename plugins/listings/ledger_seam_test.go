package main

import (
	"fmt"
	"strings"
	"testing"
)

// seamHost answers the required query with required and a spend with spend
// (empty = null).
func seamHost(t *testing.T, required bool, spend string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "EXISTS (SELECT 1 FROM lst_credit_plans"):
			if required {
				return "true", nil
			}
			return "false", nil
		case strings.Contains(c.sql, "INSERT INTO lst_credits") && strings.Contains(c.sql, "'free'"):
			return `{"ok":true}`, nil
		case strings.Contains(c.sql, "UPDATE lst_credits SET remaining"):
			if spend == "" {
				return "null", nil
			}
			return spend, nil
		}
		return "null", nil
	}
	return h
}

func seamCalls(h *fakeHost, sub string) int { return len(planSQLCalls(h, sub)) }

func TestLedgerSeamEditAndUnknownKind(t *testing.T) {
	h := seamHost(t, true, "")
	if id, ok := ledgerAllowance(1, "edit", "e", 5, now()); id != 0 || !ok {
		t.Errorf("edit = %d, %v; want 0, true", id, ok)
	}
	if _, ok := ledgerAllowance(1, "close", "e", 0, now()); ok {
		t.Error("an unknown kind was allowed")
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("%d host calls, want none", len(h.dbCalls()))
	}
}

func TestLedgerSeamNotRequired(t *testing.T) {
	h := seamHost(t, false, `{"id":1,"grant_id":1,"days":30,"featured_days":0}`)
	for _, kind := range []string{"post", "renew"} {
		if id, ok := ledgerAllowance(1, kind, "e", 5, now()); id != 0 || !ok {
			t.Errorf("%s = %d, %v; want 0, true", kind, id, ok)
		}
	}
	if len(h.dbCalls()) != 2 || seamCalls(h, "lst_credits") != 0 {
		t.Errorf("calls = %+v, want only the two EXISTS queries", h.dbCalls())
	}
}

func TestLedgerSeamRequiredNoCredit(t *testing.T) {
	h := seamHost(t, true, "")
	if id, ok := ledgerAllowance(1, "post", "", 5, now()); id != 0 || ok {
		t.Errorf("post without a credit = %d, %v; want 0, false", id, ok)
	}
	if seamCalls(h, "UPDATE lst_pending") != 0 {
		t.Error("days were set without a spend")
	}
}

func TestLedgerSeamDatabaseErrorBlocks(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errNoRows }
	if _, ok := ledgerAllowance(1, "post", "", 5, now()); ok {
		t.Error("a post went ahead on a database error")
	}
	h2 := seamHost(t, true, "")
	h2.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "EXISTS (SELECT 1 FROM lst_credit_plans") {
			return "true", nil
		}
		return "", errNoRows
	}
	if _, ok := ledgerAllowance(1, "renew", "e", 0, now()); ok {
		t.Error("a renew went ahead on a spend error")
	}
}

func TestLedgerSeamPostSetsPlanDays(t *testing.T) {
	h := seamHost(t, true, `{"id":8,"grant_id":2,"days":45,"featured_days":0}`)
	id, ok := ledgerAllowance(3, "post", "", 12, now())
	if id != 8 || !ok {
		t.Fatalf("post = %d, %v", id, ok)
	}
	c := planSQLCalls(h, "UPDATE lst_pending")
	if len(c) != 1 || fmt.Sprint(c[0].args[0]) != "45" || c[0].args[1] != int64(12) || c[0].args[2] != int64(3) {
		t.Errorf("days update = %+v", c)
	}
	sp := planSQLCalls(h, "UPDATE lst_credits SET remaining")
	if len(sp) != 1 || sp[0].args[2] != "entry" || sp[0].args[4] != int64(12) {
		t.Errorf("spend args = %+v", sp)
	}
}

func TestLedgerSeamRenewKeepsItsDays(t *testing.T) {
	h := seamHost(t, true, `{"id":9,"grant_id":2,"days":45,"featured_days":0}`)
	if id, ok := ledgerAllowance(3, "renew", "e1", 0, now()); id != 9 || !ok {
		t.Fatalf("renew = %d, %v", id, ok)
	}
	if seamCalls(h, "UPDATE lst_pending") != 0 {
		t.Error("a renew set the days of a draft")
	}
	if sp := planSQLCalls(h, "UPDATE lst_credits SET remaining"); len(sp) != 1 || sp[0].args[2] != "renew" || sp[0].args[3] != "e1" || sp[0].args[4] != nil {
		t.Errorf("spend args = %+v", sp)
	}
}

func TestLedgerSeamFeatureSkipsRequiredCheck(t *testing.T) {
	h := seamHost(t, false, `{"id":4,"grant_id":2,"days":0,"featured_days":7}`)
	if id, ok := ledgerAllowance(3, "feature", "e1", 0, now()); id != 4 || !ok {
		t.Fatalf("feature = %d, %v", id, ok)
	}
	if seamCalls(h, "EXISTS (SELECT 1 FROM lst_credit_plans") != 0 {
		t.Error("a feature spend asked whether entry credits are sold")
	}
	if sp := planSQLCalls(h, "UPDATE lst_credits SET remaining"); len(sp) != 1 || sp[0].args[1] != "feature" {
		t.Errorf("spend args = %+v", sp)
	}
}

func TestLedgerSeamFreeFirstEntry(t *testing.T) {
	spend := `{"id":5,"grant_id":2,"days":0,"featured_days":0}`
	h := seamHost(t, true, spend)
	h.settings = `{"free_first_entry":true}`
	if _, ok := ledgerAllowance(3, "post", "", 12, now()); !ok {
		t.Fatal("post refused")
	}
	calls := h.dbCalls()
	freeAt, spendAt := -1, -1
	for i, c := range calls {
		switch {
		case strings.Contains(c.sql, "'free'"):
			freeAt = i
		case strings.Contains(c.sql, "UPDATE lst_credits SET remaining"):
			spendAt = i
		}
	}
	if freeAt < 0 || spendAt < 0 || freeAt > spendAt {
		t.Errorf("free grant at %d, spend at %d; want the grant first", freeAt, spendAt)
	}
	if seamCalls(h, "UPDATE lst_pending") != 0 {
		t.Error("a credit with days 0 changed the draft's days")
	}

	off := seamHost(t, true, spend)
	if _, ok := ledgerAllowance(3, "post", "", 12, now()); !ok {
		t.Fatal("post refused")
	}
	if seamCalls(off, "'free'") != 0 {
		t.Error("the free grant ran with the setting off")
	}
}
