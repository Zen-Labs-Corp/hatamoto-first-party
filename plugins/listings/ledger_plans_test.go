package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const goodLedgerPlan = `{"plan":{"id":0,"title":"Five entries","price_minor":9900,"currency":"GBP","credits":5,"days":30,"featured_days":7,"active":true,"sort":2}}`

var ledgerQ = map[string][]string{"kind": {"credits"}}

func ledgerPost(t *testing.T, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return enqRun(t, sdk.HTTPRequest{Method: http.MethodPost, Path: "/admin/plans", Pattern: "/admin/plans", User: user, Query: ledgerQ, Body: body})
}

func TestLedgerPlanCheck(t *testing.T) {
	ok := func() ledgerPlan {
		return ledgerPlan{Title: "A", PriceMinor: 100, Currency: "GBP", Credits: 1, Days: 30}
	}
	cases := map[string]func(*ledgerPlan){
		"empty title":      func(p *ledgerPlan) { p.Title = " " },
		"price 0":          func(p *ledgerPlan) { p.PriceMinor = 0 },
		"price too big":    func(p *ledgerPlan) { p.PriceMinor = 100000000 },
		"currency":         func(p *ledgerPlan) { p.Currency = "gbp" },
		"credits 101":      func(p *ledgerPlan) { p.Credits = 101 },
		"credits -1":       func(p *ledgerPlan) { p.Credits = -1 },
		"days 0":           func(p *ledgerPlan) { p.Days = 0 },
		"days 366":         func(p *ledgerPlan) { p.Days = 366 },
		"featured 367":     func(p *ledgerPlan) { p.FeaturedDays = 367 },
		"grants nothing":   func(p *ledgerPlan) { p.Credits = 0 },
		"sort 1000":        func(p *ledgerPlan) { p.Sort = 1000 },
		"title 81 letters": func(p *ledgerPlan) { p.Title = strings.Repeat("a", 81) },
	}
	for name, edit := range cases {
		p := ok()
		edit(&p)
		if msg := p.check("GBP"); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	good := ok()
	good.Currency = ""
	if msg := good.check("EUR"); msg != "" || good.Currency != "EUR" {
		t.Errorf("default currency: %q %q", msg, good.Currency)
	}
	feat := ledgerPlan{Title: "Boost", PriceMinor: 100, Currency: "GBP", Days: 30, FeaturedDays: 7}
	if msg := feat.check("GBP"); msg != "" {
		t.Errorf("feature-only plan: %q", msg)
	}
}

func TestLedgerPlanOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for _, user := range []*sdk.HTTPUser{editor, nil} {
		if code, _ := enqGet(t, "/admin/plans", user, ledgerQ); code != http.StatusForbidden {
			t.Errorf("GET as %v = %d, want 403", user, code)
		}
		if code, _ := ledgerPost(t, user, goodLedgerPlan); code != http.StatusForbidden {
			t.Errorf("POST as %v = %d, want 403", user, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
}

func TestLedgerPlanSave(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":9}`, nil }
	if code, out := ledgerPost(t, owner, goodLedgerPlan); code != http.StatusOK || out["id"] != float64(9) {
		t.Fatalf("create = %d %v", code, out)
	}
	c := planSQLCalls(h, "INSERT INTO lst_credit_plans")
	if len(c) != 1 {
		t.Fatalf("%d inserts, want 1", len(c))
	}
	for i, w := range []string{"Five entries", "9900", "GBP", "5", "30", "7", "true", "2"} {
		if got := fmt.Sprint(c[0].args[i]); got != w {
			t.Errorf("arg %d = %v, want %v", i+1, got, w)
		}
	}
	upd := strings.Replace(goodLedgerPlan, `"id":0`, `"id":4`, 1)
	if code, out := ledgerPost(t, owner, upd); code != http.StatusOK || out["id"] != float64(9) {
		t.Errorf("update = %d %v", code, out)
	}
	if n := len(planSQLCalls(h, "UPDATE lst_credit_plans SET title")); n != 1 {
		t.Errorf("%d updates, want 1", n)
	}
	for _, q := range []string{ledgerPlansSQL, ledgerPlanCreateSQL, ledgerPlanUpdateSQL, ledgerPlanDeleteSQL} {
		assertGuardWords(t, q)
	}
}

func TestLedgerPlanRejectsBadBodies(t *testing.T) {
	h := newFakeHost(t)
	for name, b := range map[string]string{
		"unknown key": strings.Replace(goodLedgerPlan, `"sort":2`, `"sort":2,"x":1`, 1),
		"price field": strings.Replace(goodLedgerPlan, `"sort":2`, `"sort":2,"amount":1`, 1),
		"price 0":     strings.Replace(goodLedgerPlan, `9900`, `0`, 1),
		"both":        `{"plan":{"title":"x"},"delete":3}`,
		"neither":     `{}`,
		"not json":    `nope`,
	} {
		if code, _ := ledgerPost(t, owner, b); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(planSQLCalls(h, "lst_credit_plans")) != 0 {
		t.Error("a refused body reached lst_credit_plans")
	}
}

func TestLedgerPlanDeleteIsSoft(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := ledgerPost(t, owner, `{"delete":5}`); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	calls := planSQLCalls(h, "lst_credit_plans")
	if len(calls) != 1 || !strings.Contains(calls[0].sql, "deleted_at = $2::timestamptz") || strings.Contains(calls[0].sql, "DELETE") {
		t.Errorf("delete SQL = %+v", calls)
	}
}

func TestLedgerPlansList(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"plans":[{"id":1,"title":"A","price_minor":100,"currency":"GBP","credits":1,"days":30,"featured_days":0,"active":true,"sort":0,"sold":2}],"revenue":[],"live":3,"featured":1}`, nil
	}
	code, out := enqGet(t, "/admin/plans", owner, ledgerQ)
	plans, _ := out["plans"].([]any)
	if code != http.StatusOK || len(plans) != 1 || plans[0].(map[string]any)["sold"] != float64(2) || out["live"] != float64(3) || out["featured"] != float64(1) {
		t.Fatalf("list = %d %v", code, out)
	}
	for _, key := range []string{"payment_intent", "contributor", "email", "session"} {
		if strings.Contains(fmt.Sprint(out), key) {
			t.Errorf("the reply holds %q", key)
		}
	}
	if n := len(planSQLCalls(h, "lst_credit_plans")); n != 1 {
		t.Errorf("%d credit plan queries, want 1", n)
	}
}

// Without kind=credits the owner routes keep their placement behaviour.
func TestLedgerPlanNoKindIsPlacements(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"plans":[]}`, nil }
	enqGet(t, "/admin/plans", owner, nil)
	enqGet(t, "/admin/plans", owner, map[string][]string{"kind": {"other"}})
	if n := len(planSQLCalls(h, "lst_credit_plans")); n != 0 {
		t.Errorf("%d credit plan queries without kind=credits", n)
	}
	if n := len(planSQLCalls(h, "FROM lst_plans")); n != 2 {
		t.Errorf("%d placement plan queries, want 2", n)
	}
}

func TestPGLedgerPlansList(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	for _, q := range []string{
		"INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, created_at, updated_at) VALUES ('A', 100, 'GBP', 3, 30, now(), now())",
		"INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, created_at, updated_at, deleted_at) VALUES ('Gone', 100, 'GBP', 3, 30, now(), now(), now())",
	} {
		seed(t, e, q)
	}
	seed(t, e, "INSERT INTO lst_credits (contributor_id, plan_id, delta, reason, kind, remaining, status, paid_minor, currency, paid_at, created_at, updated_at) SELECT $1, id, 3, 'purchase', 'entry', 3, 'paid', 100, 'GBP', $2::timestamptz, now(), now() FROM lst_credit_plans WHERE title = 'A'", cid, now())
	var out struct {
		Plans []struct {
			Title string `json:"title"`
			Sold  int    `json:"sold"`
		} `json:"plans"`
		Revenue []struct {
			Currency string `json:"currency"`
			Amount   int64  `json:"amount_minor"`
		} `json:"revenue"`
	}
	at := now().UTC()
	month := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	if err := dbJSON(ledgerPlansSQL, &out, stamp(month), stamp(month.AddDate(0, 1, 0))); err != nil {
		t.Fatal(err)
	}
	if len(out.Plans) != 1 || out.Plans[0].Sold != 1 || len(out.Revenue) != 1 || out.Revenue[0].Amount != 100 {
		t.Errorf("list = %+v", out)
	}
}
