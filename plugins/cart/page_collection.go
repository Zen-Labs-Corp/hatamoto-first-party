package main

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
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

// defaultCollectionSort is the sort of a view without a sort key.
func defaultCollectionSort(c collection) string {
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
	{sortTitle, "Title"}, {sortManual, "Manual order"},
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
