package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var ruleNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func ruleProduct(id string) product {
	return product{
		ID: id, Name: "Wool Sweater", Price: 5000, Brand: "Acme",
		Terms:       []sdk.EntityTerm{{Kind: "category", Slug: "knitwear"}},
		PublishedAt: ruleNow.Add(-10 * 24 * time.Hour),
	}
}

func rulesOf(match string, rs ...collectionRule) collection {
	return collection{Slug: "x", Kind: kindRules, Match: match, Rules: rs}
}

func TestRulesMatchAll(t *testing.T) {
	p := ruleProduct("a")
	term := collectionRule{Field: ruleTerm, Kind: "category", Slug: "knitwear"}
	brand := collectionRule{Field: ruleBrand, Value: "acme"}
	other := collectionRule{Field: ruleBrand, Value: "Other"}
	cases := []struct {
		name string
		c    collection
		want bool
	}{
		{"no rules", rulesOf(matchAll), true},
		{"both", rulesOf(matchAll, term, brand), true},
		{"one fails", rulesOf(matchAll, term, other), false},
		{"wrong term kind", rulesOf(matchAll, collectionRule{Field: ruleTerm, Kind: "tag", Slug: "knitwear"}), false},
		{"in_stock alone keeps it for the live check", rulesOf(matchAll, collectionRule{Field: ruleInStock}), true},
	}
	for _, tc := range cases {
		if in, _ := matchStatic(tc.c, p, ruleNow); in != tc.want {
			t.Errorf("%s: in = %v", tc.name, in)
		}
	}
}

func TestRulesMatchAny(t *testing.T) {
	p := ruleProduct("a")
	term := collectionRule{Field: ruleTerm, Kind: "category", Slug: "knitwear"}
	other := collectionRule{Field: ruleBrand, Value: "Other"}
	stock := collectionRule{Field: ruleInStock}
	if in, m := matchStatic(rulesOf(matchAny, other, term), p, ruleNow); !in || !m {
		t.Errorf("one of two = %v %v", in, m)
	}
	if in, _ := matchStatic(rulesOf(matchAny, other), p, ruleNow); in {
		t.Error("no rule matched but the product is in")
	}
	// With an in_stock rule every product is kept, M tells the static result.
	c := rulesOf(matchAny, other, stock)
	if in, m := matchStatic(c, p, ruleNow); !in || m {
		t.Errorf("any with stock rule, nothing static = %v %v", in, m)
	}
	s := summarize(p)
	if liveMember(c, s, map[string]int{"": 0}, "") {
		t.Error("sold out and not static: must be out")
	}
	if !liveMember(c, s, map[string]int{"": 3}, "") {
		t.Error("in stock: must be in")
	}
	s.M = true
	if !liveMember(c, s, map[string]int{"": 0}, "") {
		t.Error("static match stays in when sold out")
	}
	// match all with in_stock is stock only.
	call := rulesOf(matchAll, term, stock)
	s.M = true
	if liveMember(call, s, map[string]int{"": 0}, "") || !liveMember(call, s, map[string]int{"": 1}, "") {
		t.Error("match all with in_stock follows the stock")
	}
}

func TestRuleNewestDays(t *testing.T) {
	r := collectionRule{Field: ruleNewest, Days: 30}
	p := ruleProduct("a")
	for _, tc := range []struct {
		age  time.Duration
		want bool
	}{
		{29 * 24 * time.Hour, true},
		{30 * 24 * time.Hour, true},
		{30*24*time.Hour + time.Second, false},
	} {
		p.PublishedAt = ruleNow.Add(-tc.age)
		if got, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); got != tc.want {
			t.Errorf("age %v = %v", tc.age, got)
		}
	}
	p.PublishedAt = time.Time{}
	if got, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); got {
		t.Error("a product without a published time is not new")
	}
}

func TestRulePriceLowestVariant(t *testing.T) {
	p := ruleProduct("a")
	p.Price = 9000
	p.Variants = []variant{{Key: "s", Price: 3000}, {Key: "l", Price: 9000}}
	for _, tc := range []struct {
		min, max int64
		want     bool
	}{{0, 4000, true}, {3000, 3000, true}, {3001, 0, false}, {0, 2999, false}, {2000, 0, true}} {
		r := collectionRule{Field: rulePrice, Min: tc.min, Max: tc.max}
		if got, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); got != tc.want {
			t.Errorf("min %d max %d = %v", tc.min, tc.max, got)
		}
	}
}

func TestRuleOnSale(t *testing.T) {
	r := collectionRule{Field: ruleOnSale}
	p := ruleProduct("a")
	if in, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); in {
		t.Error("no compare-at price")
	}
	p.Base.CompareAt = 6000
	if in, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); !in {
		t.Error("base compare-at above price")
	}
	p.Base.CompareAt = 5000
	if in, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); in {
		t.Error("equal compare-at is not a sale")
	}
	p.Variants = []variant{{Key: "s", Price: 100, CompareAt: 150}, {Key: "l", Price: 200}}
	if in, _ := matchStatic(rulesOf(matchAll, r), p, ruleNow); !in {
		t.Error("one variant on sale")
	}
}

func TestSummaryFromVariants(t *testing.T) {
	p := ruleProduct("a")
	p.Name = "  Wool SWEATER "
	p.Variants = []variant{
		{Key: "s-red", Price: 4000, Opts: [3]string{"S", "Red"}},
		{Key: "m-red", Price: 3500, Opts: [3]string{"M", "Red"}, Oversell: oversellContinue},
		{Key: "m-blue", Price: 3600, Opts: [3]string{"M", "Blue"}},
	}
	s := summarize(p)
	if s.Price != 3500 || s.Name != "wool sweater" || s.At != p.PublishedAt.Unix() {
		t.Fatalf("summary = %+v", s)
	}
	if len(s.Opts[0]) != 2 || len(s.Opts[1]) != 2 || len(s.Opts[2]) != 0 {
		t.Errorf("opts = %v", s.Opts)
	}
	if len(s.Keys) != 3 || len(s.Cont) != 1 || s.Cont[0] != "m-red" {
		t.Errorf("keys %v cont %v", s.Keys, s.Cont)
	}
	if got := summarize(ruleProduct("b")); len(got.Keys) != 1 || got.Keys[0] != "" {
		t.Errorf("no variants keys = %v", got.Keys)
	}
}

func TestPurchasableMatchesAvailableFor(t *testing.T) {
	plain := ruleProduct("a")
	two := ruleProduct("b")
	two.Variants = []variant{{Key: "s", Price: 1}, {Key: "l", Price: 1, Oversell: oversellContinue}}
	three := ruleProduct("c")
	three.Variants = []variant{{Key: "s", Price: 1}, {Key: "l", Price: 1}}
	cases := []struct {
		name     string
		p        product
		stock    map[string]int
		newStock string
	}{
		{"tracked 0", plain, map[string]int{"": 0}, ""},
		{"tracked 2", plain, map[string]int{"": 2}, ""},
		{"untracked", plain, map[string]int{"": -1}, ""},
		{"no row new untracked", plain, nil, "untracked"},
		{"no row new sold out", plain, nil, "sold_out"},
		{"no row empty setting", plain, map[string]int{}, ""},
		{"continue at zero", two, map[string]int{"s": 0, "l": 0}, ""},
		{"continue without rows", two, nil, "sold_out"},
		{"deny both zero", three, map[string]int{"s": 0, "l": 0}, ""},
		{"deny one unit", three, map[string]int{"s": 0, "l": 1}, ""},
		{"deny one untracked", three, map[string]int{"s": 0, "l": -1}, ""},
	}
	for _, tc := range cases {
		want := stockState(tc.p, tc.stock, tc.newStock, 5).State != stockSoldOut
		if got := purchasable(summarize(tc.p), tc.stock, tc.newStock); got != want {
			t.Errorf("%s: purchasable %v, stockState says %v", tc.name, got, want)
		}
	}
}

func TestRulesMatchAnyOnlyInStock(t *testing.T) {
	p := ruleProduct("a")
	c := rulesOf(matchAny, collectionRule{Field: ruleInStock})
	in, m := matchStatic(c, p, ruleNow)
	if !in || m {
		t.Fatalf("any with only in_stock = %v %v", in, m)
	}
	s := summarize(p)
	s.M = m
	if liveMember(c, s, map[string]int{"": 0}, "") {
		t.Error("sold-out product listed")
	}
	if !liveMember(c, s, map[string]int{"": 3}, "") {
		t.Error("in-stock product missing")
	}
}
