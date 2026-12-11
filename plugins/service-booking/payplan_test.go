package main

import (
	"reflect"
	"strings"
	"testing"
)

func ip(v int64) *int64 { return &v }

func TestPlanPayment(t *testing.T) {
	line := func(id string, price int64) holdItem {
		return holdItem{Kind: "service", ServiceID: id, PriceCents: price}
	}
	dep := payRule{Mode: "deposit"}
	cases := []struct {
		name  string
		lines []holdItem
		rules map[string]payRule
		def   int64
		want  payPlan
	}{
		{"nothing", []holdItem{line("a", 5000)}, map[string]payRule{"a": {Mode: "none"}}, 25, payPlan{Mode: "none"}},
		{"unknown service", []holdItem{line("a", 5000)}, map[string]payRule{}, 25, payPlan{Mode: "none"}},
		{"no lines", nil, nil, 25, payPlan{Mode: "none"}},
		{"default percent", []holdItem{line("a", 8000)}, map[string]payRule{"a": dep}, 25, payPlan{Mode: "deposit", DepositCents: 2000, Percent: 25}},
		{"own percent wins", []holdItem{line("a", 8000)}, map[string]payRule{"a": {Mode: "deposit", DepositPct: ip(50)}}, 25, payPlan{Mode: "deposit", DepositCents: 4000, Percent: 50}},
		{"fixed wins over percent", []holdItem{line("a", 8000)}, map[string]payRule{"a": {Mode: "deposit", DepositPct: ip(50), DepositCents: ip(1500)}}, 25, payPlan{Mode: "deposit", DepositCents: 1500}},
		{"fixed capped at price", []holdItem{line("a", 1000)}, map[string]payRule{"a": {Mode: "deposit", DepositCents: ip(3000)}}, 25, payPlan{Mode: "deposit", DepositCents: 1000}},
		{"three lines summed", []holdItem{line("a", 4000), line("a", 4000), line("a", 2000)}, map[string]payRule{"a": dep}, 25, payPlan{Mode: "deposit", DepositCents: 1000 + 1000 + 500, Percent: 25}},
		{"two percents", []holdItem{line("a", 4000), line("b", 4000)}, map[string]payRule{"a": dep, "b": {Mode: "deposit", DepositPct: ip(50)}}, 25, payPlan{Mode: "deposit", DepositCents: 1000 + 2000}},
		{"mixed deposit and card is deposit only", []holdItem{line("a", 4000), line("c", 9000)}, map[string]payRule{"a": dep, "c": {Mode: "card", FeeCents: ip(2000)}}, 25, payPlan{Mode: "deposit", DepositCents: 1000, Percent: 25}},
		{"card", []holdItem{line("c", 9000)}, map[string]payRule{"c": {Mode: "card", FeeCents: ip(2000)}}, 25, payPlan{Mode: "card", FeeCents: 2000}},
		{"card fee zero is none", []holdItem{line("c", 9000)}, map[string]payRule{"c": {Mode: "card", FeeCents: ip(0)}}, 25, payPlan{Mode: "none"}},
		{"card fee null is none", []holdItem{line("c", 9000)}, map[string]payRule{"c": {Mode: "card"}}, 25, payPlan{Mode: "none"}},
		{"deposit zero is none", []holdItem{line("a", 9000)}, map[string]payRule{"a": {Mode: "deposit", DepositPct: ip(0)}}, 25, payPlan{Mode: "none"}},
		{"test line ignored", []holdItem{{Kind: "test", ServiceID: "a", PriceCents: 9000}}, map[string]payRule{"a": dep}, 25, payPlan{Mode: "none"}},
		{"half-up", []holdItem{line("a", 2550)}, map[string]payRule{"a": dep}, 25, payPlan{Mode: "deposit", DepositCents: 638, Percent: 25}},
		{"half-up below", []holdItem{line("a", 2549)}, map[string]payRule{"a": dep}, 25, payPlan{Mode: "deposit", DepositCents: 637, Percent: 25}},
		{"zero-decimal amounts unchanged", []holdItem{line("a", 5000)}, map[string]payRule{"a": {Mode: "deposit", DepositCents: ip(1000)}}, 25, payPlan{Mode: "deposit", DepositCents: 1000}},
	}
	for _, c := range cases {
		got := planPayment(c.lines, c.rules, c.def)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		if got.paid() != (c.want.Mode != "none") {
			t.Errorf("%s: paid() = %v", c.name, got.paid())
		}
	}
}

func TestLoadPayRules(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if !strings.Contains(c.sql, "FROM sbk_services") {
			t.Errorf("unexpected statement %q", c.sql)
		}
		return `{"a":{"mode":"deposit","deposit_percent":null,"deposit_cents":1500,"fee_cents":null},"c":{"mode":"card","deposit_percent":null,"deposit_cents":null,"fee_cents":2000}}`, nil
	}
	rules, err := loadPayRules([]string{"a", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || h.calls[0].args[0] != `{"a","c"}` {
		t.Errorf("bound ids = %v", h.calls)
	}
	if lit, err := textArray([]string{"null", "NULL", "Nu-ll"}); err != nil || lit != `{"null","NULL","Nu-ll"}` {
		t.Errorf("textArray = %q, %v", lit, err)
	}
	if rules["a"].Mode != "deposit" || *rules["a"].DepositCents != 1500 || *rules["c"].FeeCents != 2000 || rules["c"].DepositCents != nil {
		t.Errorf("rules %+v", rules)
	}
	assertGuardWords(t, payRulesSQL)
}
