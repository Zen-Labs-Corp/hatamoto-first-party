package main

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// The visitor's side of a collection page: page_query keys read into a view,
// then filter, sort and page over the cached member summaries (section 26).
// Nothing here reads the host and nothing is an error: a value that does not
// parse is ignored.

const (
	collectionPageSize = 24
	maxOptPairs        = 6
)

var (
	wholeUnitsRe = regexp.MustCompile(`^[0-9]{1,9}$`)
	pageNumberRe = regexp.MustCompile(`^[0-9]{1,4}$`)
)

// optPair is one option filter: a position 1 to 3 and a value.
type optPair struct {
	Pos   int
	Value string
}

// collectionView is the filter, sort and page of one request.
type collectionView struct {
	Min, Max int64 // minor units, Max 0 is no limit
	Avail    bool
	Opts     []optPair
	Sort     string
	Page     int
	Filtered bool // some filter is set (sort and page are not filters)
}

// parseCollectionQuery reads the page_query keys of /collections for c.
func parseCollectionQuery(q map[string]string, c collection, cur string) collectionView {
	v := collectionView{Page: 1, Sort: defaultCollectionSort(c)}
	if n, ok := wholeUnits(q[qMin], cur); ok && n > 0 {
		v.Min = n
	}
	if n, ok := wholeUnits(q[qMax], cur); ok && n > 0 {
		v.Max = n
	}
	v.Avail = q[qAvail] == "1"
	v.Opts = parseOptPairs(q[qOpt])
	switch s := q[qSort]; s {
	case sortNew, sortPriceAsc, sortPriceDesc, sortTitle:
		v.Sort = s
	case sortManual:
		if c.Kind == kindManual {
			v.Sort = s
		}
	}
	if s := q[qPage]; pageNumberRe.MatchString(s) {
		if n, _ := strconv.Atoi(s); n >= 1 {
			v.Page = n
		}
	}
	v.Filtered = v.Min > 0 || v.Max > 0 || v.Avail || len(v.Opts) > 0
	return v
}

// wholeUnits converts digits (whole currency units) to minor units.
func wholeUnits(s, cur string) (int64, bool) {
	if !wholeUnitsRe.MatchString(s) {
		return 0, false
	}
	return cartmath.MinorUnits(s, cur)
}

// parseOptPairs splits on "," first and decodes each pair after, so an
// encoded comma stays inside its value. At most 6 pairs count.
func parseOptPairs(raw string) []optPair {
	if raw == "" {
		return nil
	}
	var out []optPair
	for _, part := range strings.Split(raw, ",") {
		if len(out) == maxOptPairs {
			break
		}
		dec, err := url.PathUnescape(part)
		if err != nil {
			continue
		}
		pos, val, ok := strings.Cut(dec, ":")
		if !ok || val == "" || len(pos) != 1 || pos[0] < '1' || pos[0] > '3' {
			continue
		}
		pair := optPair{Pos: int(pos[0] - '0'), Value: val}
		if !slices.Contains(out, pair) {
			out = append(out, pair)
		}
	}
	return out
}

// optMatches: the same position matches any of its values, different
// positions must all match.
func optMatches(s memberSummary, opts []optPair) bool {
	for pos := 1; pos <= 3; pos++ {
		var wanted []string
		for _, o := range opts {
			if o.Pos == pos {
				wanted = append(wanted, o.Value)
			}
		}
		if len(wanted) == 0 {
			continue
		}
		if !slices.ContainsFunc(s.Opts[pos-1], func(have string) bool { return slices.Contains(wanted, have) }) {
			return false
		}
	}
	return true
}

// preFilter returns the members that pass the price and option filters of v
// (not avail) in a new slice: the candidates whose stock is worth reading.
func preFilter(items []memberSummary, v collectionView) []memberSummary {
	kept := make([]memberSummary, 0, len(items))
	for _, s := range items {
		switch {
		case v.Min > 0 && s.Price < v.Min, v.Max > 0 && s.Price > v.Max:
		case len(v.Opts) > 0 && !optMatches(s, v.Opts):
		default:
			kept = append(kept, s)
		}
	}
	return kept
}

// applyView filters, sorts and pages members (in manual order). stock holds
// the sellable units per product and variant key, for avail. It returns the
// shown page, the number of products that passed the filters and the number
// of pages (at least 1). A page past the last is clamped to the last.
func applyView(items []memberSummary, v collectionView, stock map[string]map[string]int, newStock string) (page []memberSummary, total, pages int) {
	return pageOf(filterSort(items, v, stock, newStock), v.Page)
}

// filterSort returns the members that pass the filters of v, sorted by its
// sort, in a new slice. items is not touched.
func filterSort(items []memberSummary, v collectionView, stock map[string]map[string]int, newStock string) []memberSummary {
	kept := make([]memberSummary, 0, len(items))
	for _, s := range items {
		switch {
		case v.Min > 0 && s.Price < v.Min, v.Max > 0 && s.Price > v.Max:
		case v.Avail && !purchasable(s, stock[s.ID], newStock):
		case len(v.Opts) > 0 && !optMatches(s, v.Opts):
		default:
			kept = append(kept, s)
		}
	}
	sortMembers(kept, v.Sort)
	return kept
}

// pageOf returns page n of items (collectionPageSize each), the number of
// items and the number of pages (at least 1). A page past the last is clamped
// to the last.
func pageOf[T any](items []T, n int) (page []T, total, pages int) {
	total = len(items)
	pages = max(1, (total+collectionPageSize-1)/collectionPageSize)
	n = min(max(n, 1), pages)
	from := (n - 1) * collectionPageSize
	return items[from:min(from+collectionPageSize, total)], total, pages
}

// sortMembers sorts in place. The sorts are stable, so ties keep the order
// the members came in (the manual order); sort manual leaves it as is.
func sortMembers(items []memberSummary, key string) {
	switch key {
	case sortNew:
		slices.SortStableFunc(items, func(a, b memberSummary) int { return cmp.Compare(b.At, a.At) })
	case sortPriceAsc:
		slices.SortStableFunc(items, func(a, b memberSummary) int { return cmp.Compare(a.Price, b.Price) })
	case sortPriceDesc:
		slices.SortStableFunc(items, func(a, b memberSummary) int { return cmp.Compare(b.Price, a.Price) })
	case sortTitle:
		slices.SortStableFunc(items, func(a, b memberSummary) int { return strings.Compare(a.Name, b.Name) })
	}
}
