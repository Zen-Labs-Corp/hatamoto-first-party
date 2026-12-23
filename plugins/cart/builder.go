package main

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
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
// collection and related_to win over ids and category; sort orders the rest.
func productsFor(q sdk.BuilderDataQuery, cur string) ([]product, error) {
	limit := q.Limit
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		limit = sdk.MaxBuilderDataItems
	}
	sortKey := builderSort(paramString(q.Params, paramSort))
	if slug := strings.TrimSpace(paramString(q.Params, paramCollection)); slug != "" {
		return collectionProducts(slug, sortKey, limit, cur)
	}
	if id := strings.TrimSpace(paramString(q.Params, paramRelatedTo)); id != "" {
		return relatedProducts(id, min(limit, maxRelated), cur)
	}
	lq, ok := termQuery(paramString(q.Params, paramCategory))
	if !ok {
		return nil, nil
	}
	if raw := paramString(q.Params, paramIDs); raw != "" {
		ids := parseIDs(raw)
		if sortKey == "" || sortKey == sortManual {
			return productsByID(ids, lq, cur, limit)
		}
		all, err := productsByID(ids, lq, cur, len(ids))
		return firstN(sortProducts(all, sortKey), limit), err
	}
	switch sortKey {
	case sortPriceAsc, sortPriceDesc, sortTitle:
		if lq.TermSlug == "" {
			// The whole catalogue: sort the cached summaries, not a walk.
			return collectionProducts(slugAll, sortKey, limit, cur)
		}
		var all []product
		err := listProducts(lq, cur, func(p product) bool { all = append(all, p); return true })
		if err != nil {
			return nil, err
		}
		return firstN(sortProducts(all, sortKey), limit), nil
	}
	var out []product
	err := listProducts(lq, cur, func(p product) bool {
		out = append(out, p)
		return len(out) < limit
	})
	return out, err
}

// maxRelated is the most products related_to returns.
const maxRelated = 12

// maxRelatedTerms is how many category terms of the entry related_to walks,
// and maxRelatedWalk how many products it reads of each.
const (
	maxRelatedTerms = 2
	maxRelatedWalk  = 48
)

// builderSort is the sort param when it is one of the five, else "".
func builderSort(v string) string {
	switch v {
	case sortNew, sortPriceAsc, sortPriceDesc, sortTitle, sortManual:
		return v
	}
	return ""
}

func firstN(ps []product, n int) []product {
	if len(ps) > n {
		return ps[:n]
	}
	return ps
}

// sortProducts orders products like the cache orders members.
func sortProducts(ps []product, key string) []product {
	sums := make([]memberSummary, len(ps))
	byID := make(map[string]product, len(ps))
	for i, p := range ps {
		sums[i] = summarize(p)
		byID[p.ID] = p
	}
	sortMembers(sums, key)
	out := make([]product, len(sums))
	for i, s := range sums {
		out[i] = byID[s.ID]
	}
	return out
}

// collectionProducts lists the first limit members of a published collection,
// from its cache: a stale row is served as is and a missing row gives none.
// Only the products it returns are read.
func collectionProducts(slug, sortKey string, limit int, cur string) ([]product, error) {
	c, ok, err := collectionBySlug(slug)
	if err != nil || !ok || !c.Published {
		return nil, err
	}
	// The host stops builder.data after 450 ms, so the builder never walks the
	// catalogue: without a usable row this one grid is empty until maintain
	// builds it, and the other grids of the page are not affected.
	members, err := cachedMembers(c)
	if errors.Is(err, errCollectionPending) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if hasStockRule(c) {
		s, err := readSettings()
		if err != nil {
			return nil, err
		}
		stock, err := stockFor(memberIDs(members))
		if err != nil {
			return nil, err
		}
		members = slices.DeleteFunc(slices.Clone(members), func(m memberSummary) bool {
			return !liveMember(c, m, stock[m.ID], s.NewStock)
		})
	}
	if sortKey == "" || sortKey == sortManual && c.Kind != kindManual {
		sortKey = defaultCollectionSort(c)
	}
	members = slices.Clone(members)
	sortMembers(members, sortKey)
	return shownProducts(memberIDs(members[:min(limit, len(members))]), cur)
}

// relatedProducts ranks the products that share a published collection with
// the entry (most shared first, newest first among equals), then the products
// that share a category term (most shared first, newest first). The entry
// itself is never returned.
func relatedProducts(id string, limit int, cur string) ([]product, error) {
	if !validProductID(id) {
		return nil, nil
	}
	var e entry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	shared, err := sharedCollectionMembers(id)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	var tier []memberSummary
	for _, members := range shared {
		for _, m := range members {
			if m.ID == id {
				continue
			}
			if counts[m.ID] == 0 {
				tier = append(tier, m)
			}
			counts[m.ID]++
		}
	}
	slices.SortStableFunc(tier, func(a, b memberSummary) int {
		return cmp.Or(cmp.Compare(counts[b.ID], counts[a.ID]), cmp.Compare(b.At, a.At))
	})
	out, err := shownProducts(memberIDs(tier[:min(limit, len(tier))]), cur)
	if err != nil || len(out) >= limit {
		return out, err
	}

	have := map[string]bool{id: true}
	for _, p := range out {
		have[p.ID] = true
	}
	for _, m := range tier {
		have[m.ID] = true // read or not, a collection match is not repeated
	}
	termCount := map[string]int{}
	byID := map[string]product{}
	var order []string
	walked := 0
	for _, t := range e.Terms {
		if t.Kind != "category" || walked == maxRelatedTerms || !termSlugRe.MatchString(t.Slug) {
			continue
		}
		walked++
		taken := 0
		err := listProducts(listQuery{TermKind: t.Kind, TermSlug: t.Slug}, cur, func(p product) bool {
			if have[p.ID] {
				return true
			}
			if _, seen := byID[p.ID]; !seen {
				byID[p.ID] = p
				order = append(order, p.ID)
			}
			termCount[p.ID]++
			taken++
			return taken < maxRelatedWalk
		})
		if err != nil {
			return out, err
		}
	}
	slices.SortStableFunc(order, func(a, b string) int {
		return cmp.Or(cmp.Compare(termCount[b], termCount[a]), byID[b].PublishedAt.Compare(byID[a].PublishedAt))
	})
	for _, pid := range order {
		if len(out) >= limit {
			break
		}
		out = append(out, byID[pid])
	}
	return out, nil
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
