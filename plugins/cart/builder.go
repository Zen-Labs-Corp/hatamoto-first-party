package main

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.BuilderData, answerProducts) }

var errProductsUnavailable = errors.New("products unavailable")

var termSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)

const maxBuilderIDs = 48

// answerProducts answers the products source and leaves other requests alone.
// It reads the catalogue by page and the stock in one statement for all the
// products of the call, never one call per product. When a host call fails
// the filter fails (without the host's message): the host renders the page
// with empty props and keeps it out of the page cache.
func answerProducts(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) {
	var queries []sdk.BuilderDataQuery
	for _, q := range r.Requests {
		if q.Source == sourceProducts {
			queries = append(queries, q)
		}
	}
	if len(queries) == 0 {
		return r, nil
	}
	s, err := readSettings()
	if err != nil {
		return r, errProductsUnavailable
	}
	found := make([][]product, len(queries))
	var ids []string
	for i, q := range queries {
		list, err := productsFor(q, s.Currency)
		if err != nil {
			return r, errProductsUnavailable
		}
		found[i] = list
		for _, p := range list {
			ids = append(ids, p.ID)
		}
	}
	stock, err := stockFor(ids)
	if err != nil {
		return r, errProductsUnavailable
	}
	for i, q := range queries {
		res := sdk.BuilderDataResult{ID: q.ID}
		for _, p := range found[i] {
			res.Items = append(res.Items, productItem(p, stockState(p, stock[p.ID], s.NewStock, s.LowStock), s.Currency))
		}
		r.Results = append(r.Results, res)
	}
	return r, nil
}

// productsFor lists the products one query asks for, at most its limit.
func productsFor(q sdk.BuilderDataQuery, cur string) ([]product, error) {
	limit := q.Limit
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		limit = sdk.MaxBuilderDataItems
	}
	lq, ok := termQuery(paramString(q.Params, paramCategory))
	if !ok {
		return nil, nil
	}
	if raw := paramString(q.Params, paramIDs); raw != "" {
		return productsByID(parseIDs(raw), lq, cur, limit)
	}
	var out []product
	err := listProducts(lq, cur, func(p product) bool {
		out = append(out, p)
		return len(out) < limit
	})
	return out, err
}

// productsByID keeps the order of ids; ids that are not published products
// (or not in the category) are skipped.
func productsByID(ids []string, lq listQuery, cur string, limit int) ([]product, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	got := map[string]product{}
	err := listProducts(lq, cur, func(p product) bool {
		if want[p.ID] {
			got[p.ID] = p
		}
		return len(got) < len(ids)
	})
	var out []product
	for _, id := range ids {
		if p, ok := got[id]; ok && len(out) < limit {
			out = append(out, p)
		}
	}
	return out, err
}

// parseIDs is the valid, distinct product ids of a comma list, at most maxBuilderIDs.
func parseIDs(raw string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, id := range strings.Split(raw, ",") {
		id = strings.TrimSpace(id)
		if validProductID(id) && !seen[id] && len(ids) < maxBuilderIDs {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// termQuery reads the category param: a term slug (kind "category") or
// "kind:slug". An empty param lists everything; a malformed one lists nothing.
func termQuery(v string) (listQuery, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return listQuery{}, true
	}
	kind, slug := "category", v
	if k, s, ok := strings.Cut(v, ":"); ok {
		kind, slug = k, s
	}
	if !termSlugRe.MatchString(kind) || !termSlugRe.MatchString(slug) {
		return listQuery{}, false
	}
	return listQuery{TermKind: kind, TermSlug: slug}, true
}

func paramString(params map[string]any, key string) string {
	s, _ := params[key].(string)
	return s
}

// productItem is one card: title, links, and the attributes id, price_text
// ("from £14" when variant prices differ), availability and compare_text.
func productItem(p product, lvl stockLevel, cur string) sdk.BuilderDataItem {
	low, high := p.priceRange()
	price := cartmath.Short(low, cur)
	if low != high {
		price = "from " + price
	}
	item := sdk.BuilderDataItem{
		Title: capString(p.Name), URL: p.URL, Image: p.Image, Excerpt: capString(p.Summary),
		Attrs: map[string]string{"id": p.ID, "price_text": capString(price), "availability": lvl.State, "compare_text": capString(compareText(p, cur))},
	}
	if item.URL == "" {
		item.URL = p.Path
	}
	for _, t := range p.Terms {
		if t.Kind == "category" && t.Name != "" {
			item.Category = capString(t.Name)
			break
		}
	}
	return item
}

// compareText is the compare-at price of the cheapest variant ("" when it has
// none): the old price the card shows struck through.
func compareText(p product, cur string) string {
	price, compareAt := p.Price, p.Base.CompareAt
	for i, v := range p.Variants {
		if i == 0 || v.Price < price {
			price, compareAt = v.Price, v.CompareAt
		}
	}
	if compareAt <= price {
		return ""
	}
	return cartmath.Short(compareAt, cur)
}

// capString shortens s to at most sdk.MaxBuilderDataString bytes on a rune
// boundary, replacing invalid UTF-8.
func capString(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= sdk.MaxBuilderDataString {
		return s
	}
	s = s[:sdk.MaxBuilderDataString]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
