package main

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// Content builders of the cart_collection section: the list of collections
// and one collection with its filter, sort and pager. Pure code: every link
// is built here, the template only prints it.

// collectionCard is one entry of the list of collections.
type collectionCard struct {
	Title, Description, Slug string
	Count                    int
	HasCount                 bool // false when no cache row is known
}

// productCard is one product shown on a collection page.
type productCard struct {
	Title, URL, Price, Compare, Stock string
}

// optGroup is one option position of the filter with its values.
type optGroup struct {
	Pos    int
	Label  string
	Values []string
}

func productsText(n int) string {
	if n == 1 {
		return "1 product"
	}
	return strconv.Itoa(n) + " products"
}

func collectionListContent(cs []collectionCard) map[string]any {
	rows := make([]map[string]any, 0, len(cs))
	for _, c := range cs {
		row := map[string]any{"title": c.Title, "href": pathCollections + "?" + qC + "=" + url.QueryEscape(c.Slug), "description": c.Description, "count_text": ""}
		if c.HasCount {
			row["count_text"] = productsText(c.Count)
		}
		rows = append(rows, row)
	}
	return map[string]any{"title": "Collections", "collections": rows}
}

// defaultCollectionSort is the sort of a view without a sort key: the sort
// the owner saved, else the default of the kind (manual order for a hand-picked
// collection, newest first otherwise). Manual is only for a manual collection.
func defaultCollectionSort(c collection) string {
	switch c.Sort {
	case sortNew, sortPriceAsc, sortPriceDesc, sortTitle:
		return c.Sort
	case sortManual:
		if c.Kind == kindManual {
			return sortManual
		}
	}
	if c.Kind == kindManual {
		return sortManual
	}
	return sortNew
}

// collectionHref is the address of c with the view v: the keys in the order
// of section 26, defaults left out.
func collectionHref(c collection, v collectionView, cur string) string {
	parts := []string{qC + "=" + url.QueryEscape(c.Slug)}
	if v.Min > 0 {
		parts = append(parts, qMin+"="+strconv.FormatInt(wholeOf(v.Min, cur), 10))
	}
	if v.Max > 0 {
		parts = append(parts, qMax+"="+strconv.FormatInt(wholeOf(v.Max, cur), 10))
	}
	if v.Avail {
		parts = append(parts, qAvail+"=1")
	}
	if len(v.Opts) > 0 {
		parts = append(parts, qOpt+"="+url.QueryEscape(joinOpts(v.Opts)))
	}
	if v.Sort != defaultCollectionSort(c) {
		parts = append(parts, qSort+"="+v.Sort)
	}
	if v.Page > 1 {
		parts = append(parts, qPage+"="+strconv.Itoa(v.Page))
	}
	return pathCollections + "?" + strings.Join(parts, "&")
}

// joinOpts is the opt value: each value percent-encoded, pairs joined by ",".
func joinOpts(opts []optPair) string {
	pairs := make([]string, len(opts))
	for i, o := range opts {
		pairs[i] = strconv.Itoa(o.Pos) + ":" + url.PathEscape(o.Value)
	}
	return strings.Join(pairs, ",")
}

// wholeOf turns minor units back into the whole units of min and max.
func wholeOf(minor int64, cur string) int64 {
	for range cartmath.Exp(cur) {
		minor /= 10
	}
	return minor
}

var collectionSortLabels = []struct{ value, label string }{
	{sortNew, "Newest"}, {sortPriceAsc, "Price, low to high"}, {sortPriceDesc, "Price, high to low"},
	{sortTitle, "Title"}, {sortManual, "Collection order"},
}

// collectionContent is one collection: its filter form, option links, the
// shown products and the pager. v.Page must be the page shown (clamped).
func collectionContent(c collection, v collectionView, groups []optGroup, items []productCard, total, pages int, cur string) map[string]any {
	out := map[string]any{
		"title": c.Title, "description": c.Description, "slug": c.Slug, "count_text": productsText(total),
		"avail": v.Avail, "min": "", "max": "",
	}
	if v.Min > 0 {
		out["min"] = strconv.FormatInt(wholeOf(v.Min, cur), 10)
	}
	if v.Max > 0 {
		out["max"] = strconv.FormatInt(wholeOf(v.Max, cur), 10)
	}
	if len(v.Opts) > 0 {
		out["opt"] = joinOpts(v.Opts)
	}
	var sorts []map[string]any
	for _, s := range collectionSortLabels {
		if s.value == sortManual && c.Kind != kindManual {
			continue
		}
		sorts = append(sorts, map[string]any{"value": s.value, "label": s.label, "selected": s.value == v.Sort})
	}
	out["sorts"] = sorts

	var gs []map[string]any
	for _, g := range groups {
		var vals []map[string]any
		for _, val := range g.Values {
			pair := optPair{g.Pos, val}
			next := v
			next.Page = 1
			selected := false
			next.Opts = nil
			for _, o := range v.Opts {
				if o == pair {
					selected = true
				} else {
					next.Opts = append(next.Opts, o)
				}
			}
			if !selected && len(next.Opts) < maxOptPairs {
				next.Opts = append(next.Opts, pair)
			}
			vals = append(vals, map[string]any{"label": val, "href": collectionHref(c, next, cur), "selected": selected})
		}
		gs = append(gs, map[string]any{"label": g.Label, "values": vals})
	}
	out["groups"] = gs
	if v.Filtered {
		out["clear_href"] = collectionHref(c, collectionView{Sort: v.Sort, Page: 1}, cur)
	}

	cards := make([]map[string]any, 0, len(items))
	for _, it := range items {
		cards = append(cards, map[string]any{"title": it.Title, "url": it.URL, "price_text": it.Price, "compare_text": it.Compare, "stock_text": it.Stock})
	}
	out["items"] = cards

	if pages > 1 {
		at := func(n int) string { next := v; next.Page = n; return collectionHref(c, next, cur) }
		var nums []map[string]any
		for n := 1; n <= pages; n++ {
			if n == 1 || n == pages || n >= v.Page-2 && n <= v.Page+2 {
				nums = append(nums, map[string]any{"n": n, "href": at(n), "current": n == v.Page})
			}
		}
		pager := map[string]any{"pages": nums}
		if v.Page > 1 {
			pager["prev"] = at(v.Page - 1)
		}
		if v.Page < pages {
			pager["next"] = at(v.Page + 1)
		}
		out["pager"] = pager
	}
	return out
}

// maxOptValues bounds the values one option position lists in the filter.
const maxOptValues = 20

// collectionsPage is /collections: the list of published collections, or the
// collection named by c. An unknown or draft c shows the list. A host error
// leaves the page as it was.
func collectionsPage(p sdk.PageContext) sdk.PageContext {
	if slug := p.Query[qC]; slug != "" {
		c, ok, err := collectionBySlug(slug)
		if err != nil {
			return p
		}
		if ok && c.Published {
			return collectionBlock(p, c)
		}
	}
	return collectionListPage(p)
}

// collectionPrefixPage is /collections/<slug>: the block of that collection,
// and nothing for a slug without a published collection.
func collectionPrefixPage(p sdk.PageContext) sdk.PageContext {
	slug := strings.TrimPrefix(p.Path, prefixCollections)
	if !collectionSlugRe.MatchString(slug) {
		return p
	}
	c, ok, err := collectionBySlug(slug)
	if err != nil || !ok || !c.Published {
		return p
	}
	return collectionBlock(p, c)
}

// collectionListPage lists the published collections with their cached sizes;
// it never recomputes a cache.
func collectionListPage(p sdk.PageContext) sdk.PageContext {
	cs, err := readCollections(true)
	if err != nil {
		return p
	}
	counts, err := memberCounts()
	if err != nil {
		return p
	}
	cards := make([]collectionCard, len(cs))
	for i, c := range cs {
		n, has := counts[c.Slug]
		// The cache holds members before the live stock rule: no honest count.
		has = has && !hasStockRule(c)
		cards[i] = collectionCard{Title: c.Title, Description: c.Description, Slug: c.Slug, Count: n, HasCount: has}
	}
	return placeBlock(p, secCollection, collectionListContent(cards))
}

// collectionBlock places one collection. The filtered, sorted id list of the
// view is cached per instance (see view_cache.go): a repeated view reads no
// member row and runs no filter or sort, and stock is read for the shown page
// only. The members come from the cache row, served stale; a collection with
// no row shows the notice until the refresh cron builds it, a request never
// walks the catalogue. A host error places the notice, never nothing.
func collectionBlock(p sdk.PageContext, c collection) sdk.PageContext {
	s, err := readSettings()
	if err != nil {
		return collectionUnavailable(p, c)
	}
	v := parseCollectionQuery(p.Query, c, s.Currency)
	e, err := viewOf(c, v, s)
	if err != nil {
		return collectionUnavailable(p, c)
	}
	ids, total, pages := pageOf(e.IDs, v.Page)
	v.Page = min(max(v.Page, 1), pages)
	shown, err := shownProducts(ids, s.Currency)
	if err != nil {
		return collectionUnavailable(p, c)
	}
	stock, err := stockFor(ids)
	if err != nil {
		return collectionUnavailable(p, c)
	}
	cards := make([]productCard, len(shown))
	for i, pr := range shown {
		cards[i] = cardFor(pr, stockState(pr, stock[pr.ID], s.NewStock, s.LowStock), s.Currency)
	}
	groups := optGroupsFrom(e.Values, shown)
	return placeBlock(p, secCollection, collectionContent(c, v, groups, cards, total, pages, s.Currency))
}

// viewOf returns the filtered, sorted ids of the view v of c: from the view
// cache when the member row, the stock (for a stock view), the settings and
// the collection are as they were, else computed and stored. A collection
// with no row is errCollectionPending.
func viewOf(c collection, v collectionView, s settings) (viewEntry, error) {
	ver, err := membersVersion(c.Slug)
	if err != nil {
		// No version: serve a held copy of the members, computed and not cached.
		members, err := cachedMembers(c)
		if err != nil {
			return viewEntry{}, err
		}
		return computeView(c, v, s, members)
	}
	if ver == nil {
		return viewEntry{}, errCollectionPending
	}
	k := viewKey{Slug: c.Slug, Ver: *ver, Updated: c.UpdatedAt, NewStock: s.NewStock, Query: viewQueryKey(v)}
	if hasStockRule(c) || v.Avail {
		// Read before any stock: a change in between only costs a recompute.
		if k.StockVer, err = stockVersion(); err != nil {
			return viewEntry{}, err
		}
	}
	if e, ok := cachedView(k); ok {
		return e, nil
	}
	members, rowVer, ok, err := membersAt(c.Slug, *ver)
	if err != nil {
		return viewEntry{}, err
	}
	if !ok {
		return viewEntry{}, errCollectionPending
	}
	e, err := computeView(c, v, s, members)
	if err != nil {
		return viewEntry{}, err
	}
	k.Ver = rowVer
	storeView(k, e)
	return e, nil
}

// computeView filters and sorts members for the view v. Stock is live: a
// stock rule needs it for every member, avail only for the members that pass
// the other filters.
func computeView(c collection, v collectionView, s settings, members []memberSummary) (viewEntry, error) {
	var stock map[string]map[string]int
	var err error
	if hasStockRule(c) {
		if stock, err = stockFor(memberIDs(members)); err != nil {
			return viewEntry{}, err
		}
		members = slices.DeleteFunc(slices.Clone(members), func(m memberSummary) bool {
			return !liveMember(c, m, stock[m.ID], s.NewStock)
		})
	} else if v.Avail {
		if stock, err = stockFor(memberIDs(preFilter(members, v))); err != nil {
			return viewEntry{}, err
		}
	}
	return viewEntry{IDs: memberIDs(filterSort(members, v, stock, s.NewStock)), Values: optValues(members)}, nil
}

// collectionUnavailable places the collection block with a short notice
// instead of its products: a host error or a cache that is still being built.
// The notice carries no error text.
func collectionUnavailable(p sdk.PageContext, c collection) sdk.PageContext {
	return placeBlock(p, secCollection, map[string]any{"slug": c.Slug, "title": c.Title,
		"unavailable": "This collection cannot be shown right now. Please try again in a moment."})
}

func memberIDs(ms []memberSummary) []string {
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	return ids
}

// shownProducts reads the products of ids, in order: one entities.get each
// and one variant statement for all. A product that is gone is skipped.
func shownProducts(ids []string, cur string) ([]product, error) {
	var out []product
	for _, id := range ids {
		var e entry
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
			var he *sdk.HostError
			if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
				continue
			}
			return nil, err
		}
		if pr, ok := parseProduct(e, cur); ok {
			out = append(out, pr)
		}
	}
	return out, variantsForMany(out)
}

// cardFor is one product of a collection page.
func cardFor(pr product, lvl stockLevel, cur string) productCard {
	low, high := pr.priceRange()
	price := cartmath.Short(low, cur)
	if low != high {
		price = "from " + price
	}
	card := productCard{Title: pr.Name, URL: pr.Path, Price: price, Compare: compareText(pr, cur)}
	switch lvl.State {
	case stockSoldOut:
		card.Stock = "Sold out"
	case stockLow:
		card.Stock = "Only " + strconv.Itoa(lvl.Left) + " left"
	}
	return card
}

// optValues lists the option values of the members by position, at most
// maxOptValues each.
func optValues(members []memberSummary) [3][]string {
	var out [3][]string
	for pos := range out {
		for _, m := range members {
			for _, v := range m.Opts[pos] {
				if len(out[pos]) < maxOptValues && !slices.Contains(out[pos], v) {
					out[pos] = append(out[pos], v)
				}
			}
		}
	}
	return out
}

// optGroupsFrom labels the option values by position. The label is the option
// name of a shown product, else "Option N".
func optGroupsFrom(values [3][]string, shown []product) []optGroup {
	var groups []optGroup
	for pos := 1; pos <= 3; pos++ {
		if len(values[pos-1]) == 0 {
			continue
		}
		label := "Option " + strconv.Itoa(pos)
		for _, pr := range shown {
			if len(pr.Options) >= pos && pr.Options[pos-1].Name != "" {
				label = pr.Options[pos-1].Name
				break
			}
		}
		groups = append(groups, optGroup{Pos: pos, Label: label, Values: values[pos-1]})
	}
	return groups
}
