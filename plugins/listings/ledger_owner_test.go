package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func contributorAction(t *testing.T, id, action string) (int, map[string]any) {
	t.Helper()
	return enqPost(t, "/admin/contributors/{id}/{action}", map[string]string{"id": id, "action": action}, owner, "")
}

func TestLedgerOwnerRemoveCredits(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == ledgerRemoveSQL {
			return "3", nil
		}
		return "null", nil
	}
	code, out := contributorAction(t, "4", "remove_credits")
	if code != http.StatusOK || out["ok"] != true || out["removed"] != float64(3) {
		t.Fatalf("remove = %d %v", code, out)
	}
	c := planSQLCalls(h, "'removed'")
	if len(c) != 1 || fmt.Sprint(c[0].args[0]) != "4" || c[0].args[1] != stamp(now()) {
		t.Errorf("remove SQL args = %+v", c)
	}
	if len(planSQLCalls(h, "lst_contributors")) != 0 {
		t.Error("remove_credits touched the contributor row")
	}
}

func TestLedgerOwnerActionOwnerOnlyAndStrict(t *testing.T) {
	h := newFakeHost(t)
	pv := map[string]string{"id": "4", "action": "remove_credits"}
	for _, u := range []*sdk.HTTPUser{editor, nil} {
		if code, _ := enqPost(t, "/admin/contributors/{id}/{action}", pv, u, ""); code != http.StatusForbidden {
			t.Errorf("remove_credits as %v = %d, want 403", u, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
	for _, p := range []map[string]string{{"id": "4", "action": "refund"}, {"id": "x", "action": "remove_credits"}, {"id": "0", "action": "remove_credits"}} {
		if code, _ := enqPost(t, "/admin/contributors/{id}/{action}", p, owner, ""); code != http.StatusNotFound {
			t.Errorf("%v = %d, want 404", p, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a bad action reached the database: %d calls", len(h.dbCalls()))
	}
}

func TestLedgerOwnerDeleteUnchanged(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := contributorAction(t, "4", "delete"); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	if len(planSQLCalls(h, "lst_credits")) != 0 {
		t.Error("delete ran credit SQL")
	}
	if len(h.dbCalls()) == 0 {
		t.Error("delete wrote nothing")
	}
}

func TestLedgerOwnerListCarriesCredits(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"rows":[{"id":4,"email":"jo@example.com","claims":0,"credits":6}],"total":1}`, nil
	}
	code, body := enqGet(t, "/admin/contributors", owner, nil)
	rows, _ := body["rows"].([]any)
	row, _ := rows[0].(map[string]any)
	if code != http.StatusOK || row["credits"] != float64(6) || strings.Contains(jsonText(body), "jo@example.com") {
		t.Errorf("list = %d %v", code, body)
	}
	if c := h.dbCalls()[0]; len(c.args) != 2 || c.args[1] != stamp(now()) {
		t.Errorf("list args = %v, want offset and the clock", c.args)
	}
	assertGuardWords(t, ledgerRemoveSQL)
}

func TestPGLedgerOwnerListAndRemove(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 3, "cs_owner")
	rows := func() float64 {
		code, body := enqGet(t, "/admin/contributors", owner, nil)
		list, _ := body["rows"].([]any)
		if code != http.StatusOK || len(list) != 1 {
			t.Fatalf("list = %d %v", code, body)
		}
		return list[0].(map[string]any)["credits"].(float64)
	}
	if got := rows(); got != 3 {
		t.Errorf("credits in the list = %v, want 3", got)
	}
	code, out := contributorAction(t, fmt.Sprint(cid), "remove_credits")
	if code != http.StatusOK || out["removed"] != float64(3) {
		t.Fatalf("remove = %d %v", code, out)
	}
	if got := rows(); got != 0 {
		t.Errorf("credits after removal = %v, want 0", got)
	}
}
