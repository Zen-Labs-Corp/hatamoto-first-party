package main

import (
	"strconv"
	"strings"
	"testing"
)

func okCollection() collection {
	return collection{
		Slug: "knitwear", Title: "Knitwear", Kind: kindRules, Match: matchAll, Sort: sortNew,
		Rules: []collectionRule{
			{Field: ruleTerm, Kind: "category", Slug: "knitwear"},
			{Field: ruleBrand, Value: "Acme"},
			{Field: rulePrice, Min: 0, Max: 8000},
			{Field: ruleOnSale}, {Field: ruleInStock}, {Field: ruleNewest, Days: 30},
		},
	}
}

func TestValidateCollectionOK(t *testing.T) {
	if msg := validateCollection(okCollection()); msg != "" {
		t.Fatalf("valid collection refused: %s", msg)
	}
	m := collection{Slug: "picks", Title: "Picks", Kind: kindManual, Match: matchAll, Sort: sortManual, EntryIDs: []string{"a1", "b2"}}
	if msg := validateCollection(m); msg != "" {
		t.Fatalf("valid manual collection refused: %s", msg)
	}
}

func TestValidateCollectionLimits(t *testing.T) {
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "p" + strconv.Itoa(i)
		}
		return out
	}
	cases := []struct {
		name string
		mut  func(*collection)
	}{
		{"13 rules", func(c *collection) {
			c.Rules = nil
			for i := 0; i < 13; i++ {
				c.Rules = append(c.Rules, collectionRule{Field: ruleOnSale})
			}
		}},
		{"501 ids", func(c *collection) { c.Kind, c.Sort, c.EntryIDs = kindManual, sortManual, ids(501) }},
		{"duplicate id", func(c *collection) { c.Kind, c.Sort, c.EntryIDs = kindManual, sortNew, []string{"a", "a"} }},
		{"bad id", func(c *collection) { c.Kind, c.Sort, c.EntryIDs = kindManual, sortNew, []string{"a b"} }},
		{"bad slug", func(c *collection) { c.Slug = "Bad Slug" }},
		{"long slug", func(c *collection) { c.Slug = strings.Repeat("a", 81) }},
		{"slug all", func(c *collection) { c.Slug = "all" }},
		{"empty title", func(c *collection) { c.Title = " " }},
		{"kind", func(c *collection) { c.Kind = "x" }},
		{"match", func(c *collection) { c.Match = "x" }},
		{"sort", func(c *collection) { c.Sort = "x" }},
		{"manual sort on rules", func(c *collection) { c.Sort = sortManual }},
		{"term without slug", func(c *collection) { c.Rules = []collectionRule{{Field: ruleTerm, Kind: "category"}} }},
		{"brand empty", func(c *collection) { c.Rules = []collectionRule{{Field: ruleBrand}} }},
		{"price max below min", func(c *collection) { c.Rules = []collectionRule{{Field: rulePrice, Min: 500, Max: 100}} }},
		{"price negative", func(c *collection) { c.Rules = []collectionRule{{Field: rulePrice, Min: -1}} }},
		{"days 0", func(c *collection) { c.Rules = []collectionRule{{Field: ruleNewest}} }},
		{"days 366", func(c *collection) { c.Rules = []collectionRule{{Field: ruleNewest, Days: 366}} }},
		{"unknown field", func(c *collection) { c.Rules = []collectionRule{{Field: "colour"}} }},
	}
	for _, tc := range cases {
		c := okCollection()
		tc.mut(&c)
		if validateCollection(c) == "" {
			t.Errorf("%s: accepted", tc.name)
		}
	}
	c := okCollection()
	c.Rules = nil
	for i := 0; i < 12; i++ {
		c.Rules = append(c.Rules, collectionRule{Field: ruleOnSale})
	}
	if msg := validateCollection(c); msg != "" {
		t.Errorf("12 rules refused: %s", msg)
	}
}

func TestBuiltinAll(t *testing.T) {
	a := builtinAll()
	if a.Slug != "all" || a.Kind != kindRules || !a.Published || len(a.Rules) != 0 || a.Title == "" {
		t.Fatalf("builtin all = %+v", a)
	}
	if validateCollection(a) == "" {
		t.Fatal("the built-in slug must not pass validation as a saved collection")
	}
}
