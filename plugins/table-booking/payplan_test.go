package main

import (
	"strings"
	"testing"
	"time"
)

func ip(n int) *int       { return &n }
func i64p(n int64) *int64 { return &n }
func dp(y int, m time.Month, d int) *civilDate {
	return &civilDate{y, m, d}
}

func planSettings(t *testing.T) engineSettings {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatal(err)
	}
	return engineSettings{Loc: loc, Currency: "EUR", CancelHours: 24, PartyMax: 8}
}

// 2027-01-15 is a Friday (weekday 5).
var friday = time.Date(2027, 1, 15, 20, 0, 0, 0, time.UTC)

func TestPlanRuleMatching(t *testing.T) {
	s := planSettings(t)
	rule := func(id int64, prio int, kind string) payRule {
		return payRule{ID: id, Priority: prio, PartyMin: 1, Kind: kind, PerGuest: 1000}
	}
	cases := []struct {
		name  string
		rules []payRule
		svc   int64
		party int
		start time.Time
		want  string
		id    int64
	}{
		{"no rules", nil, 1, 2, friday, "none", 0},
		{"party below min", []payRule{{ID: 1, PartyMin: 4, Kind: "deposit", PerGuest: 1}}, 1, 3, friday, "none", 0},
		{"party at min", []payRule{{ID: 1, PartyMin: 4, Kind: "deposit", PerGuest: 1}}, 1, 4, friday, "deposit", 1},
		{"party above max", []payRule{{ID: 1, PartyMin: 1, PartyMax: ip(4), Kind: "deposit", PerGuest: 1}}, 1, 5, friday, "none", 0},
		{"party at max", []payRule{{ID: 1, PartyMin: 1, PartyMax: ip(4), Kind: "deposit", PerGuest: 1}}, 1, 4, friday, "deposit", 1},
		{"service nil matches all", []payRule{rule(1, 1, "deposit")}, 99, 2, friday, "deposit", 1},
		{"service other", []payRule{{ID: 1, PartyMin: 1, ServiceID: i64p(2), Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "none", 0},
		{"service same", []payRule{{ID: 1, PartyMin: 1, ServiceID: i64p(2), Kind: "deposit", PerGuest: 1}}, 2, 2, friday, "deposit", 1},
		{"weekdays empty is all", []payRule{rule(1, 1, "deposit")}, 1, 2, friday, "deposit", 1},
		{"weekday listed", []payRule{{ID: 1, PartyMin: 1, Weekdays: []int{5, 6}, Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "deposit", 1},
		{"weekday not listed", []payRule{{ID: 1, PartyMin: 1, Weekdays: []int{6, 7}, Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "none", 0},
		{"first day inclusive", []payRule{{ID: 1, PartyMin: 1, FirstDay: dp(2027, 1, 15), Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "deposit", 1},
		{"before first day", []payRule{{ID: 1, PartyMin: 1, FirstDay: dp(2027, 1, 16), Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "none", 0},
		{"last day inclusive", []payRule{{ID: 1, PartyMin: 1, LastDay: dp(2027, 1, 15), Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "deposit", 1},
		{"after last day", []payRule{{ID: 1, PartyMin: 1, LastDay: dp(2027, 1, 14), Kind: "deposit", PerGuest: 1}}, 1, 2, friday, "none", 0},
		{"priority first", []payRule{rule(2, 1, "guarantee"), rule(1, 5, "deposit")}, 1, 2, friday, "guarantee", 2},
		{"id breaks a tie", []payRule{rule(3, 5, "deposit"), rule(4, 5, "guarantee")}, 1, 2, friday, "deposit", 3},
		// 23:30 UTC on Jan 15 is still Jan 15 in Lisbon (UTC+0); use a zone ahead of UTC.
	}
	for _, c := range cases {
		p := planFor(c.rules, c.svc, c.start, c.party, s)
		var id int64
		if p.RuleID != nil {
			id = *p.RuleID
		}
		if p.Kind != c.want || id != c.id {
			t.Errorf("%s: kind %q rule %d, want %q rule %d", c.name, p.Kind, id, c.want, c.id)
		}
	}
	// The local day decides: 23:30 UTC is already Saturday in Tokyo.
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	s.Loc = tokyo
	late := time.Date(2027, 1, 15, 23, 30, 0, 0, time.UTC)
	r := []payRule{{ID: 1, PartyMin: 1, Weekdays: []int{6}, LastDay: dp(2027, 1, 16), Kind: "deposit", PerGuest: 1}}
	if p := planFor(r, 1, late, 2, s); p.Kind != "deposit" {
		t.Errorf("local Saturday must match, got %q", p.Kind)
	}
}

func TestPlanAmounts(t *testing.T) {
	s := planSettings(t)
	dep := planFor([]payRule{{ID: 1, PartyMin: 1, Kind: "deposit", PerGuest: 2000}}, 1, friday, 2, s)
	if dep.PayCents != 4000 || dep.NoShowFee != 0 || dep.PerGuest != 2000 || dep.Currency != "EUR" {
		t.Errorf("deposit plan %+v", dep)
	}
	gua := planFor([]payRule{{ID: 1, PartyMin: 1, Kind: "guarantee", PerGuest: 2000}}, 1, friday, 3, s)
	if gua.NoShowFee != 6000 || gua.PayCents != 0 {
		t.Errorf("guarantee plan %+v", gua)
	}
	if p := planFor([]payRule{{ID: 1, PartyMin: 1, Kind: "deposit", PerGuest: 99999999}}, 1, friday, 2, s); p.Kind != "none" {
		t.Errorf("a total above the cap must not make a plan, got %q", p.Kind)
	}
}

func TestCancelByFromRuleOrSetting(t *testing.T) {
	s := planSettings(t)
	r := payRule{ID: 1, PartyMin: 1, Kind: "deposit", PerGuest: 100}
	if p := planFor([]payRule{r}, 1, friday, 2, s); !p.CancelBy.Equal(friday.Add(-24 * time.Hour)) {
		t.Errorf("setting window: %v", p.CancelBy)
	}
	r.CancelHours = ip(48)
	if p := planFor([]payRule{r}, 1, friday, 2, s); !p.CancelBy.Equal(friday.Add(-48 * time.Hour)) {
		t.Errorf("rule window: %v", p.CancelBy)
	}
	r.CancelHours = ip(0)
	if p := planFor([]payRule{r}, 1, friday, 2, s); !p.CancelBy.Equal(friday) {
		t.Errorf("rule window 0: %v", p.CancelBy)
	}
}

func TestExperiencePlan(t *testing.T) {
	s := planSettings(t)
	x := &expView{ID: 4, Name: "Tasting", PerPerson: 8500, Options: []priceOption{{"Wine pairing", 12000}}}
	p, ok := expPlan(x, "", friday, 2, s)
	if !ok || p.Kind != "prepaid" || p.PayCents != 17000 || p.PerGuest != 8500 || *p.ExpID != 4 || p.ExpName != "Tasting" || p.Option != "" {
		t.Errorf("plain plan %+v ok %v", p, ok)
	}
	if !p.CancelBy.Equal(friday.Add(-24 * time.Hour)) {
		t.Errorf("cancel by %v", p.CancelBy)
	}
	p, ok = expPlan(x, "Wine pairing", friday, 2, s)
	if !ok || p.PayCents != 24000 || p.Option != "Wine pairing" {
		t.Errorf("option plan %+v", p)
	}
	if _, ok := expPlan(x, "Free drinks", friday, 2, s); ok {
		t.Error("an unknown label must be refused")
	}
	if _, ok := expPlan(&expView{PerPerson: 50_000_000}, "", friday, 3, s); ok {
		t.Error("a total above the cap must be refused")
	}
	if p, ok := expPlan(&expView{PerPerson: 0}, "", friday, 2, s); !ok || p.Kind != "none" {
		t.Errorf("free experience %+v", p)
	}
	s.Currency = "JPY"
	p, ok = expPlan(&expView{PerPerson: 8500}, "", friday, 2, s)
	if !ok || p.PayCents != 17000 || p.Currency != "JPY" {
		t.Errorf("JPY plan %+v", p)
	}
}

// planFor and expPlan take the server's rows only: there is no parameter a
// request could fill, so a form value cannot change an amount.
func TestPlanFromServerOnly(t *testing.T) {
	s := planSettings(t)
	rules := []payRule{{ID: 1, PartyMin: 1, Kind: "deposit", PerGuest: 1500}}
	a := planFor(rules, 1, friday, 4, s)
	b := planFor(rules, 1, friday, 4, s)
	if a.PayCents != 6000 || a.PayCents != b.PayCents {
		t.Errorf("plan not deterministic: %+v %+v", a, b)
	}
}

const expEntries = `{"items":[
{"slug":"draft","name":"D","status":"draft","attributes":{"code":"tasting","price_per_person":"1"}},
{"slug":"t","name":"Tasting","status":"published","attributes":{"code":"tasting","price_per_person":"85.00","guests_min":2,"guests_max":6,"duration_minutes":150,
"price_options":[{"label":"Wine pairing","price":"120"}],"confirm_text":"Please arrive on time"}}],"next_cursor":null}`

func expHost(t *testing.T, row, entries string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			if row == "" {
				return "null", nil
			}
			return row, nil
		}
		return "null", nil
	}
	h.entities = func(string, map[string]any) (string, error) { return entries, nil }
	return h
}

const expRow = `{"id":4,"code":"tasting","name":"Tasting","service_id":1,"area_id":7,"weekdays":[5,6],"times":["19:30"],"online":true}`

func TestLoadExperienceNeedsPublishedEntry(t *testing.T) {
	s := planSettings(t)
	h := expHost(t, expRow, expEntries)
	x, ok := loadExperience("tasting", s)
	if !ok || x.PerPerson != 8500 || x.GuestsMin != 2 || x.GuestsMax != 6 || x.Minutes != 150 || x.ServiceID != 1 ||
		x.Times[0] != "19:30" || len(x.Options) != 1 || x.Options[0].Cents != 12000 || x.ConfirmText == "" {
		t.Fatalf("experience %+v ok %v", x, ok)
	}
	// Only a draft entry: nothing to sell.
	expHost(t, expRow, `{"items":[{"slug":"d","status":"draft","attributes":{"code":"tasting","price_per_person":"1"}}],"next_cursor":null}`)
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("a draft entry must not be sold")
	}
	// Another code, a bad price, an unreadable option, a host failure.
	expHost(t, expRow, strings.Replace(expEntries, `"code":"tasting","price_per_person":"85.00"`, `"code":"other","price_per_person":"85.00"`, 1))
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("an entry with another code must not match")
	}
	expHost(t, expRow, strings.Replace(expEntries, `"85.00"`, `"85,5"`, 1))
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("a bad price must refuse")
	}
	expHost(t, expRow, strings.Replace(expEntries, `"price":"120"`, `"price":"x"`, 1))
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("a bad option price must refuse")
	}
	expHost(t, "", expEntries)
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("no row, no experience")
	}
	h = expHost(t, expRow, expEntries)
	h.entities = nil
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("a host failure must refuse")
	}
}

func TestLoadExperienceOptionsOnly(t *testing.T) {
	s := planSettings(t)
	entry := func(attrs string) string {
		return `{"items":[{"slug":"w","name":"W","status":"published","attributes":{"code":"tasting",` + attrs + `}}],"next_cursor":null}`
	}
	opts := `"price_options":[{"label":"Adult","price":"25.00"},{"label":"Child","price":"10.00"}]`
	expHost(t, expRow, entry(opts))
	x, ok := loadExperience("tasting", s)
	if !ok || x.PerPerson != 2500 || x.HasBase || len(x.Options) != 2 {
		t.Fatalf("experience %+v ok %v", x, ok)
	}
	rows := qtyRows(x)
	if len(rows) != 2 || rows[0].Key == "qty_s" || rows[1].Key == "qty_s" {
		t.Errorf("rows = %+v, want one per option and no standard row", rows)
	}
	expHost(t, expRow, entry(`"price_per_person":"x",`+opts))
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("a present but invalid base price must refuse")
	}
	expHost(t, expRow, entry(`"price_options":[]`))
	if _, ok := loadExperience("tasting", s); ok {
		t.Error("no price at all must refuse")
	}
}

func TestPlanSQLGuardWords(t *testing.T) {
	assertGuardWords(t, rulesSQL)
	assertGuardWords(t, experienceSQL)
}

func TestLoadRulesDecodes(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":2,"priority":1,"party_min":2,"party_max":null,"service_id":3,"weekdays":[5],"first_day":"2027-01-01","last_day":null,"kind":"guarantee","per_guest_cents":2000,"cancel_hours":12}]`, nil
	}
	rs, err := loadRules()
	if err != nil || len(rs) != 1 || rs[0].Kind != "guarantee" || rs[0].FirstDay.key() != 20270101 || rs[0].LastDay != nil || *rs[0].CancelHours != 12 {
		t.Fatalf("rules %+v err %v", rs, err)
	}
}

func TestExpPricesOptionsOnlySkipsFreeBase(t *testing.T) {
	a := map[string]any{"price_options": []any{
		map[string]any{"label": "Child", "price": "0"},
		map[string]any{"label": "Adult", "price": "25"},
	}}
	base, hasBase, opts, ok := expPrices(a, "EUR")
	if !ok || hasBase || len(opts) != 2 || base != 2500 {
		t.Fatalf("base=%d hasBase=%v opts=%d ok=%v, want 2500 false 2 true", base, hasBase, len(opts), ok)
	}
}
