package main

import (
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// memberSummary is what the collection cache keeps of one product: enough to
// filter, sort and page without reading the products. Stock is never part of
// it (only the stock keys), so a stock change never invalidates a cache.
type memberSummary struct {
	ID    string      `json:"id"`
	At    int64       `json:"at"`    // published, unix seconds, 0 when unknown
	Price int64       `json:"price"` // lowest live price, minor units
	Name  string      `json:"name"`  // case folded
	Opts  [3][]string `json:"opts"`  // option values by position
	Sale  bool        `json:"sale"`  // a price is below its compare-at price
	Keys  []string    `json:"keys"`  // stock keys
	Cont  []string    `json:"cont"`  // stock keys that sell past zero
	M     bool        `json:"m"`     // a rule other than in_stock matched (match any)
}

// summarize reads the facts of a product the cache keeps.
func summarize(p product) memberSummary {
	low, _ := p.priceRange()
	s := memberSummary{
		ID: p.ID, Price: low, Name: strings.ToLower(strings.TrimSpace(p.Name)), Keys: variantKeys(p), Cont: []string{},
	}
	if !p.PublishedAt.IsZero() {
		s.At = p.PublishedAt.Unix()
	}
	for _, k := range s.Keys {
		if oversellOf(p, k) == oversellContinue {
			s.Cont = append(s.Cont, k)
		}
	}
	if len(p.Variants) == 0 {
		s.Sale = p.Base.CompareAt > p.Price
	}
	for _, v := range p.Variants {
		if v.CompareAt > v.Price {
			s.Sale = true
		}
		for i, o := range v.Opts {
			if o != "" && !slices.Contains(s.Opts[i], o) {
				s.Opts[i] = append(s.Opts[i], o)
			}
		}
	}
	return s
}

// hasStockRule reports an in_stock rule: it is applied live, from the stock.
func hasStockRule(c collection) bool {
	return slices.ContainsFunc(c.Rules, func(r collectionRule) bool { return r.Field == ruleInStock })
}

func ruleMatches(r collectionRule, p product, now time.Time) bool {
	switch r.Field {
	case ruleTerm:
		return slices.ContainsFunc(p.Terms, func(t sdk.EntityTerm) bool { return t.Kind == r.Kind && t.Slug == r.Slug })
	case ruleBrand:
		return p.Brand != "" && strings.EqualFold(p.Brand, strings.TrimSpace(r.Value))
	case rulePrice:
		low, _ := p.priceRange()
		return low >= r.Min && (r.Max == 0 || low <= r.Max)
	case ruleOnSale:
		return summarize(p).Sale
	case ruleNewest:
		return !p.PublishedAt.IsZero() && now.Sub(p.PublishedAt) <= time.Duration(r.Days)*24*time.Hour
	}
	return false
}

// matchStatic evaluates every rule but in_stock. in is whether the product
// belongs in the cache; m whether a static rule matched. A collection without
// rules holds every product. With match all, in_stock is applied later and in
// is the static result. With match any and an in_stock rule every product is
// kept and m tells the static result, so liveMember can add the stock.
func matchStatic(c collection, p product, now time.Time) (in bool, m bool) {
	var static []collectionRule
	for _, r := range c.Rules {
		if r.Field != ruleInStock {
			static = append(static, r)
		}
	}
	if c.Match == matchAny && len(static) == 0 && hasStockRule(c) {
		// in_stock is the only rule: stock alone decides, so no product is a static match.
		return true, false
	}
	if c.Match == matchAny && len(static) > 0 {
		for _, r := range static {
			if ruleMatches(r, p, now) {
				return true, true
			}
		}
		return hasStockRule(c), false
	}
	for _, r := range static {
		if !ruleMatches(r, p, now) {
			return false, false
		}
	}
	return true, true
}

// purchasable mirrors availableFor and stockState: the product sells when
// some stock key is untracked, continues past zero, or has units.
func purchasable(s memberSummary, stock map[string]int, newStock string) bool {
	for _, k := range s.Keys {
		n, tracked := available(stock, k, newStock)
		if slices.Contains(s.Cont, k) {
			tracked = false
		}
		if !tracked || n > 0 {
			return true
		}
	}
	return false
}

// liveMember applies the in_stock rule of c to a cached member.
func liveMember(c collection, s memberSummary, stock map[string]int, newStock string) bool {
	if !hasStockRule(c) {
		return true
	}
	if c.Match == matchAny && s.M {
		return true
	}
	return purchasable(s, stock, newStock)
}
