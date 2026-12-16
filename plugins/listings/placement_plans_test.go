package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// sqlCalls are the recorded database calls whose SQL holds sub.
func planSQLCalls(h *fakeHost, sub string) []call {
	var out []call
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, sub) {
			out = append(out, c)
		}
	}
	return out
}

const goodPlan = `{"plan":{"id":0,"title":"Category spot","scope_kind":"category","scope_ids":["cafes","cafes","bars"],"days":30,"price_minor":4900,"currency":"GBP","spots":3,"active":true}}`

func TestPlansOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for _, user := range []*sdk.HTTPUser{editor, nil} {
		if code, _ := enqGet(t, "/admin/plans", user, nil); code != http.StatusForbidden {
			t.Errorf("GET plans as %v = %d, want 403", user, code)
		}
		if code, _ := enqPost(t, "/admin/plans", nil, user, goodPlan); code != http.StatusForbidden {
			t.Errorf("POST plans as %v = %d, want 403", user, code)
		}
	}
	if code, _ := enqPost(t, "/admin/placements/{id}/{action}", map[string]string{"id": "1", "action": "refund"}, editor, ""); code != http.StatusForbidden {
		t.Errorf("editor placements = %d, want 403", code)
	}
	if code, _ := enqGet(t, "/admin/placements.csv", owner, nil); code != http.StatusNotFound {
		t.Errorf("unhandled placements route = %d, want 404", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
}

func TestPlanRejectsBadBodies(t *testing.T) {
	h := newFakeHost(t)
	body := func(edit func(string) string) string { return edit(goodPlan) }
	for name, b := range map[string]string{
		"unknown key": body(func(s string) string { return strings.Replace(s, `"spots":3`, `"spots":3,"x":1`, 1) }),
		"price 0":     body(func(s string) string { return strings.Replace(s, `4900`, `0`, 1) }),
		"currency":    body(func(s string) string { return strings.Replace(s, `GBP`, `gbp`, 1) }),
		"kind home":   body(func(s string) string { return strings.Replace(s, `"category"`, `"home"`, 1) }),
		"21 spots":    body(func(s string) string { return strings.Replace(s, `"spots":3`, `"spots":21`, 1) }),
		"days 0":      body(func(s string) string { return strings.Replace(s, `"days":30`, `"days":0`, 1) }),
		"bad id":      body(func(s string) string { return strings.Replace(s, `"bars"`, `"a b"`, 1) }),
		"no ids":      body(func(s string) string { return strings.Replace(s, `["cafes","cafes","bars"]`, `[]`, 1) }),
		"site ids":    body(func(s string) string { return strings.Replace(s, `"category"`, `"site"`, 1) }),
		"empty title": body(func(s string) string { return strings.Replace(s, `Category spot`, ` `, 1) }),
		"both":        `{"plan":{"title":"x"},"delete":3}`,
		"neither":     `{}`,
		"not json":    `nope`,
	} {
		if code, _ := enqPost(t, "/admin/plans", nil, owner, b); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(planSQLCalls(h, "lst_plans")) != 0 {
		t.Error("a refused body reached lst_plans")
	}
}

func TestPlanCreate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"id":9}`, nil }
	code, out := enqPost(t, "/admin/plans", nil, owner, goodPlan)
	if code != http.StatusOK || out["id"] != float64(9) {
		t.Fatalf("create = %d %v", code, out)
	}
	var c call
	for _, x := range h.dbCalls() {
		if strings.Contains(x.sql, "INSERT INTO lst_plans") {
			c = x
		}
	}
	if c.sql == "" {
		t.Fatal("no insert")
	}
	want := []string{"Category spot", "category", `["cafes","bars"]`, "30", "4900", "GBP", "3", "true"}
	for i, w := range want {
		if got := fmt.Sprint(c.args[i]); got != w {
			t.Errorf("arg %d = %v, want %v", i+1, got, w)
		}
	}
	assertGuardWords(t, planCreateSQL)
}

func TestPlanUpdateGuards(t *testing.T) {
	h := newFakeHost(t)
	state := `{"kind":"category","top_slot":3,"used":true}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "top_slot") {
			return state, nil
		}
		return `{"id":4}`, nil
	}
	upd := strings.Replace(goodPlan, `"id":0`, `"id":4`, 1)
	if code, _ := enqPost(t, "/admin/plans", nil, owner, strings.Replace(upd, `"spots":3`, `"spots":2`, 1)); code != http.StatusConflict {
		t.Errorf("spots below a live slot = %d, want 409", code)
	}
	if code, _ := enqPost(t, "/admin/plans", nil, owner, strings.Replace(upd, `"category"`, `"area"`, 1)); code != http.StatusConflict {
		t.Errorf("kind change after placements = %d, want 409", code)
	}
	if n := len(planSQLCalls(h, "UPDATE lst_plans")); n != 0 {
		t.Errorf("%d updates ran after a refusal", n)
	}
	if code, out := enqPost(t, "/admin/plans", nil, owner, upd); code != http.StatusOK || out["id"] != float64(4) {
		t.Errorf("update = %d %v", code, out)
	}
	if n := len(planSQLCalls(h, "UPDATE lst_plans")); n != 1 {
		t.Errorf("%d updates, want 1", n)
	}
	assertGuardWords(t, planUpdateSQL)
	assertGuardWords(t, planStateSQL)
}

func TestPlanDeleteIsSoft(t *testing.T) {
	h := newFakeHost(t)
	code, _ := enqPost(t, "/admin/plans", nil, owner, `{"delete":5}`)
	if code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	calls := planSQLCalls(h, "lst_plans")
	if len(calls) != 1 || !strings.Contains(calls[0].sql, "deleted_at = $2::timestamptz") || strings.Contains(calls[0].sql, "DELETE") {
		t.Errorf("delete SQL = %+v", calls)
	}
	assertGuardWords(t, planDeleteSQL)
}

func TestPlansList(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"plans":[{"id":1,"title":"A","scope_kind":"site","scope_ids":[],"days":7,"price_minor":100,"currency":"GBP","spots":1,"active":true,"live":1}]}`, nil
	}
	code, out := enqGet(t, "/admin/plans", owner, nil)
	plans, _ := out["plans"].([]any)
	if code != http.StatusOK || len(plans) != 1 || plans[0].(map[string]any)["live"] != float64(1) {
		t.Errorf("list = %d %v", code, out)
	}
	assertGuardWords(t, plansListSQL)
}
