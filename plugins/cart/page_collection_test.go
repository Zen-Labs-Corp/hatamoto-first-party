package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// collectionPageHost serves n product fixtures, the saved collections rows
// and a fresh cache row for every slug in cached (all products).
type collectionPageHost struct {
	*fakeHost
	rows   []collection
	cached map[string]bool
	stale  bool // cache rows are stale
	fail   bool
	ver    int // row version of the cached rows; bump it when they change
	// stocked answers every product as in stock (5 units per key) except the
	// ids in soldOut; off, the stock answer is empty. stockVer is the stock
	// version: bump it with every change of the stock answer.
	stocked  bool
	soldOut  map[string]bool
	stockVer int
}

func newCollectionPageHost(t *testing.T, n int, rows ...collection) *collectionPageHost {
	h := &collectionPageHost{fakeHost: newFakeHost(t), rows: rows, cached: map[string]bool{}}
	h.settings = `{"currency":"EUR"}`
	fixtures := productFixtures(n)
	h.list = pagedList(fixtures, 100)
	h.entities = func(args map[string]any) (string, error) {
		id, _ := args["id"].(string)
		for _, f := range fixtures {
			if strings.Contains(f, `"id":"`+id+`"`) {
				return f, nil
			}
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
	}
	var members []memberSummary
	for _, f := range fixtures {
		var e entry
		if err := jsonInto(f, &e); err != nil {
			t.Fatal(err)
		}
		pr, _ := parseProduct(e, "EUR")
		members = append(members, summarize(pr))
	}
	h.answer = func(c call) (string, error) {
		if h.fail && (c.sql == sqlCollectionBySlug || c.sql == sqlCollectionsPublished) {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		switch c.sql {
		case sqlCollectionBySlug:
			var out []collection
			for _, r := range h.rows {
				if r.Slug == c.args[0] {
					out = append(out, r)
				}
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		case sqlCollectionsPublished:
			var out []collection
			for _, r := range h.rows {
				if r.Published {
					out = append(out, r)
				}
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		case sqlMemberCounts:
			counts := map[string]int{}
			for slug := range h.cached {
				counts[slug] = len(members)
			}
			raw, _ := json.Marshal(counts)
			return string(raw), nil
		case sqlMembersVersion:
			if !h.cached[c.args[0].(string)] {
				return "null", nil
			}
			return fmt.Sprintf("%q", fmt.Sprint(h.ver)), nil
		case sqlMembersRead:
			if !h.cached[c.args[0].(string)] {
				return "null", nil
			}
			raw, _ := json.Marshal(map[string]any{"items": members, "ver": fmt.Sprint(h.ver), "fresh": !h.stale})
			return string(raw), nil
		case sqlStockVersion:
			return fmt.Sprintf("%q", fmt.Sprint(h.stockVer)), nil
		case sqlStockMany:
			if !h.stocked {
				return `{}`, nil
			}
			var ids []string
			if err := jsonInto(c.args[0].(string), &ids); err != nil {
				return "", err
			}
			out := map[string]map[string]int{}
			for _, id := range ids {
				n := 5
				if h.soldOut[id] {
					n = 0
				}
				out[id] = map[string]int{"": n, "a": n, "b": n}
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		}
		return "null", nil
	}
	return h
}

func (h *collectionPageHost) statements(sql string) int {
	n := 0
	for _, c := range h.calls {
		if c.sql == sql {
			n++
		}
	}
	return n
}

func (h *collectionPageHost) total() int {
	return len(h.calls) + len(h.variantCalls) + h.entityCalls + h.listCalls
}

func summer(published bool) collection {
	return collection{ID: 1, Slug: "summer", Title: "Summer", Description: "Light things", Kind: kindRules, Match: matchAll,
		Rules: []collectionRule{}, EntryIDs: []string{}, Sort: sortNew, Published: published}
}

func collectionsPageIn(path string, q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{{ID: "b1", Type: "content"}}, Cookies: map[string]string{}}
}

func TestCollectionsPageList(t *testing.T) {
	h := newCollectionPageHost(t, 5, summer(true), collection{ID: 2, Slug: "later", Title: "Later", Kind: kindRules})
	h.cached["all"] = true
	out := runFilter(t, collectionsPageIn("/collections", nil))
	if len(out.Blocks) != 2 || out.Blocks[1].Type != secCollection {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	html := renderSection(t, "cart_collection", out.Blocks[1].Content)
	for _, want := range []string{`href="/collections?c=all"`, "5 products", `href="/collections?c=summer"`, "Summer"} {
		if !strings.Contains(html, want) {
			t.Errorf("list lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "Later") {
		t.Error("a draft collection is listed")
	}
	if h.listCalls != 0 || h.entityCalls != 0 {
		t.Errorf("the list walked the catalogue: %d lists, %d reads", h.listCalls, h.entityCalls)
	}
}

func TestCollectionsPageOne(t *testing.T) {
	h := newCollectionPageHost(t, 30, summer(true))
	h.cached["summer"] = true
	out := runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer", "page": "2", "sort": "title"}))
	if len(out.Blocks) != 2 {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	html := renderSection(t, "cart_collection", out.Blocks[1].Content)
	for _, want := range []string{"<h2>Summer</h2>", "Light things", "30 products", "Item 7", `<option value="title" selected>`, `aria-current="page">2<`} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "Item 1<") {
		t.Error("page 1 product on page 2")
	}
	if h.listCalls != 0 {
		t.Error("a fresh cache was recomputed")
	}
}

func TestCollectionsPageAllIsBuiltin(t *testing.T) {
	h := newCollectionPageHost(t, 3)
	h.cached["all"] = true
	out := runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "all"}))
	if html := renderSection(t, "cart_collection", out.Blocks[1].Content); !strings.Contains(html, "All products") || !strings.Contains(html, "3 products") {
		t.Errorf("all:\n%s", html)
	}
	if h.statements(sqlCollectionBySlug) != 0 {
		t.Error("the built-in collection was read from the table")
	}
}

// A collection without a cache row shows the notice: a request never walks.
func TestCollectionsPageMissingRowNoticeNeverWalks(t *testing.T) {
	h := newCollectionPageHost(t, 4, summer(true))
	in := collectionsPageIn("/collections", map[string]string{"c": "summer"})
	out := runFilter(t, in)
	if len(out.Blocks) != len(in.Blocks)+1 {
		t.Fatalf("a page without a cache placed no notice: %+v", out.Blocks)
	}
	if html := renderSection(t, "cart_collection", out.Blocks[1].Content); !strings.Contains(html, "cannot be shown right now") {
		t.Errorf("notice missing:\n%s", html)
	}
	if h.listCalls != 0 || h.statements(sqlMembersUpsert) != 0 || h.statements(sqlMembersBegin) != 0 {
		t.Errorf("walks %d, cache writes %d", h.listCalls, h.statements(sqlMembersUpsert))
	}
}

func TestCollectionsPageStaleCacheIsServedNotWalked(t *testing.T) {
	h := newCollectionPageHost(t, 4, summer(true))
	h.cached["summer"], h.stale = true, true
	out := runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer"}))
	if html := renderSection(t, "cart_collection", out.Blocks[1].Content); !strings.Contains(html, "4 products") {
		t.Errorf("page:\n%s", html)
	}
	if h.listCalls != 0 || h.statements(sqlMembersUpsert) != 0 {
		t.Errorf("a view refreshed a stale cache: %d walks, %d writes", h.listCalls, h.statements(sqlMembersUpsert))
	}
}

func TestCollectionsPageUnknownShowsList(t *testing.T) {
	newCollectionPageHost(t, 2, summer(true))
	out := runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "nope"}))
	if html := renderSection(t, "cart_collection", out.Blocks[1].Content); !strings.Contains(html, `href="/collections?c=summer"`) {
		t.Errorf("an unknown c did not show the list:\n%s", html)
	}
}

func TestCollectionsPageDraftHidden(t *testing.T) {
	newCollectionPageHost(t, 2, summer(false))
	out := runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer"}))
	html := renderSection(t, "cart_collection", out.Blocks[1].Content)
	if strings.Contains(html, "Summer") || !strings.Contains(html, "All products") {
		t.Errorf("a draft collection leaked:\n%s", html)
	}
}

func TestCollectionPrefixPublished(t *testing.T) {
	h := newCollectionPageHost(t, 3, summer(true))
	h.cached["summer"] = true
	out := runFilter(t, collectionsPageIn("/collections/summer", nil))
	if len(out.Blocks) != 2 || out.Blocks[1].Type != secCollection {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if html := renderSection(t, "cart_collection", out.Blocks[1].Content); !strings.Contains(html, "<h2>Summer</h2>") {
		t.Errorf("page:\n%s", html)
	}
}

func TestCollectionPrefixUnknownAddsNothing(t *testing.T) {
	h := newCollectionPageHost(t, 3, summer(false))
	for _, path := range []string{"/collections/nope", "/collections/summer", "/collections/a/b", "/collections/", "/collections/Bad_Slug"} {
		h.calls = nil
		out := runFilter(t, collectionsPageIn(path, nil))
		if len(out.Blocks) != 1 {
			t.Errorf("%s: blocks = %+v", path, out.Blocks)
		}
		if n := h.total(); n > 1 {
			t.Errorf("%s: %d host calls", path, n)
		}
	}
}

func TestCollectionsPageHostErrorFailsOpen(t *testing.T) {
	h := newCollectionPageHost(t, 3, summer(true))
	h.fail = true
	// The list page and a collection that cannot be read (no title known) stay as they were.
	for _, p := range []sdk.PageContext{
		collectionsPageIn("/collections", nil),
		collectionsPageIn("/collections", map[string]string{"c": "summer"}),
		collectionsPageIn("/collections/summer", nil),
	} {
		if out := runFilter(t, p); len(out.Blocks) != 1 {
			t.Errorf("%s: blocks = %+v", p.Path, out.Blocks)
		}
	}
}

func TestCollectionsPageHostErrorShowsNotice(t *testing.T) {
	break_ := map[string]func(h *collectionPageHost){
		"members": func(h *collectionPageHost) {
			inner := h.answer
			h.answer = func(c call) (string, error) {
				if c.sql == sqlMembersVersion || c.sql == sqlMembersRead {
					return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
				}
				return inner(c)
			}
		},
		"stock": func(h *collectionPageHost) {
			inner := h.answer
			h.answer = func(c call) (string, error) {
				if c.sql == sqlStockMany {
					return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
				}
				return inner(c)
			}
		},
		"product": func(h *collectionPageHost) { h.entities = nil },
	}
	for name, breakIt := range break_ {
		h := newCollectionPageHost(t, 3, summer(true))
		h.cached["summer"] = true
		breakIt(h)
		for _, path := range []string{"/collections", "/collections/summer"} {
			q := map[string]string{"c": "summer"}
			if path != "/collections" {
				q = nil
			}
			out := runFilter(t, collectionsPageIn(path, q))
			if len(out.Blocks) != 2 {
				t.Fatalf("%s %s: blocks = %+v", name, path, out.Blocks)
			}
			html := renderSection(t, "cart_collection", out.Blocks[1].Content)
			if strings.Contains(html, "secret") {
				t.Errorf("%s: host error text leaked:\n%s", name, html)
			}
			goldenFile(t, "cart_collection_unavailable.html", html)
		}
	}
}

func TestCollectionsPageFilters(t *testing.T) {
	h := newCollectionPageHost(t, 10, summer(true))
	h.cached["summer"] = true
	h.stocked = true
	// Items with variants (even index 1,3,...) cost 14..16: "from"; max 14 EUR keeps the plain ones.
	out := runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer", "max": "14", "sort": "price_desc"}))
	html := renderSection(t, "cart_collection", out.Blocks[1].Content)
	if !strings.Contains(html, "10 products") {
		t.Errorf("lowest prices are all 14, all stay:\n%s", html)
	}
	out = runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer", "min": "15"}))
	if html := renderSection(t, "cart_collection", out.Blocks[1].Content); !strings.Contains(html, "0 products") || !strings.Contains(html, "No products match.") {
		t.Errorf("min 15:\n%s", html)
	}
	// avail reads the stock of the members that pass the other filters in one statement.
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer", "avail": "1"}))
	// One statement for the candidates, one for the shown page.
	if n := h.statements(sqlStockMany); n != 2 {
		t.Errorf("stock statements = %d", n)
	}
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer", "avail": "1", "max": "14"}))
	if ids := stockIDs(t, h); len(ids) != 20 {
		t.Errorf("max 14 passes all 10 members, stock read for %d, want 10 candidates and 10 shown", len(ids))
	}
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer", "avail": "1", "min": "15"}))
	if ids := stockIDs(t, h); len(ids) != 0 {
		t.Errorf("min 15 passes none, stock read for %v", ids)
	}
}

// stockIDs are the product ids of the sqlStockMany arguments of the calls so far.
func stockIDs(t *testing.T, h *collectionPageHost) []string {
	t.Helper()
	var all []string
	for _, c := range h.calls {
		if c.sql != sqlStockMany {
			continue
		}
		var ids []string
		if err := jsonInto(c.args[0].(string), &ids); err != nil {
			t.Fatal(err)
		}
		all = append(all, ids...)
	}
	return all
}

func TestPreFilterKeepsPriceAndOptionMatches(t *testing.T) {
	items := []memberSummary{{ID: "a", Price: 10}, {ID: "b", Price: 20}, {ID: "c", Price: 30}}
	got := preFilter(items, collectionView{Min: 15, Max: 25, Avail: true})
	if len(got) != 1 || got[0].ID != "b" {
		t.Errorf("preFilter = %+v", got)
	}
	if len(items) != 3 {
		t.Error("input changed")
	}
}

func TestCollectionsPageCallBudget(t *testing.T) {
	h := newCollectionPageHost(t, 100, summer(true))
	h.cached["summer"] = true
	runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer"}))
	if h.entityCalls > collectionPageSize {
		t.Errorf("entities.get = %d", h.entityCalls)
	}
	if n := len(h.calls) + len(h.variantCalls); n > 7 {
		t.Errorf("statements = %d", n)
	}
	if h.listCalls != 0 {
		t.Errorf("walks = %d", h.listCalls)
	}
	// A second view of the unchanged row reads the version, not the items.
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", map[string]string{"c": "summer"}))
	if n := h.statements(sqlMembersRead); n != 0 {
		t.Errorf("second view read the items %d times", n)
	}
	if n := h.statements(sqlMembersVersion); n != 1 {
		t.Errorf("second view version reads = %d", n)
	}
}

func TestCollectionsPageRereadsOnNewVersion(t *testing.T) {
	h := newCollectionPageHost(t, 10, summer(true))
	h.cached["summer"] = true
	q := map[string]string{"c": "summer"}
	runFilter(t, collectionsPageIn("/collections", q))
	h.ver++
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", q))
	if n := h.statements(sqlMembersRead); n != 1 {
		t.Errorf("items reads after a version change = %d, want 1", n)
	}
}

func TestMembersServeStaleCopyOnReadError(t *testing.T) {
	h := newCollectionPageHost(t, 10, summer(true))
	h.cached["summer"] = true
	if items, ok, err := readMembers("summer"); err != nil || !ok || len(items) != 10 {
		t.Fatalf("first read: %d %v %v", len(items), ok, err)
	}
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	h.logs = nil
	items, ok, err := readMembers("summer")
	if err != nil || !ok || len(items) != 10 {
		t.Errorf("stale copy: %d %v %v", len(items), ok, err)
	}
	if len(h.logs) != 1 {
		t.Errorf("logs = %v", h.logs)
	}
	resetMembersCache()
	if _, _, err := readMembers("summer"); err == nil {
		t.Error("no copy and a failing read must fail")
	}
}

func TestCollectionsPageListNoCountWithStockRule(t *testing.T) {
	stocked := collection{ID: 2, Slug: "stocked", Title: "Stocked", Kind: kindRules, Match: matchAll,
		Rules: []collectionRule{{Field: ruleInStock}}, Published: true}
	h := newCollectionPageHost(t, 5, summer(true), stocked)
	h.cached["summer"], h.cached["stocked"] = true, true
	out := runFilter(t, collectionsPageIn("/collections", nil))
	html := renderSection(t, "cart_collection", out.Blocks[1].Content)
	if n := strings.Count(html, "5 products"); n != 1 {
		t.Errorf("%d counts shown, want only the collection without a stock rule:\n%s", n, html)
	}
}

// cardsIn counts the product cards of the collection block in out.
func cardsIn(t *testing.T, out sdk.PageContext) int {
	t.Helper()
	if len(out.Blocks) != 2 {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	return strings.Count(renderSection(t, "cart_collection", out.Blocks[1].Content), `href="/products/`)
}

// A view of a 1005-member collection moves the member list once per instance,
// reads stock for the shown page once the view is cached, and never answers a
// page without the collection block.
func TestCollectionView1005Members(t *testing.T) {
	h := newCollectionPageHost(t, 1005, summer(true))
	h.cached["summer"] = true
	view := func(q map[string]string) sdk.PageContext {
		q["c"] = "summer"
		return runFilter(t, collectionsPageIn("/collections", q))
	}
	if n := cardsIn(t, view(map[string]string{})); n != collectionPageSize {
		t.Fatalf("first view shows %d cards", n)
	}
	for _, q := range []map[string]string{{"page": "2"}, {"page": "42", "sort": "title"}, {"max": "100"}, {"sort": "price"}} {
		view(q)
	}
	if n := h.statements(sqlMembersRead); n != 1 {
		t.Errorf("5 views read the member list %d times, want 1", n)
	}
	if n := h.statements(sqlMembersVersion); n != 5 {
		t.Errorf("version reads = %d, want 5", n)
	}
	if h.entityCalls > 5*collectionPageSize || h.listCalls != 0 {
		t.Errorf("entities.get %d, walks %d", h.entityCalls, h.listCalls)
	}

	h.ver++
	view(map[string]string{})
	if n := h.statements(sqlMembersRead); n != 2 {
		t.Errorf("after a row change the list was read %d times, want 2", n)
	}

	// Stock is read for the members that pass min/max/opt once per view, then
	// for the shown page only.
	view(map[string]string{"avail": "1", "max": "100"})
	h.calls = nil
	view(map[string]string{"avail": "1", "max": "100"})
	if n := len(stockIDs(t, h)); n > collectionPageSize {
		t.Errorf("stock ids on a repeated view = %d, want at most %d", n, collectionPageSize)
	}
	h.calls = nil
	view(map[string]string{"avail": "1", "max": "10"})
	if n := len(stockIDs(t, h)); n != 0 {
		t.Errorf("stock ids with no member passing = %d, want 0", n)
	}

	// A failing list read serves the instance's last list.
	h.ver++
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMembersRead {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
	if n := cardsIn(t, view(map[string]string{})); n != collectionPageSize {
		t.Errorf("stale copy shows %d cards", n)
	}

	// A fresh instance has no copy: the block carries the notice.
	resetMembersCache()
	out := view(map[string]string{})
	if len(out.Blocks) != 2 || !strings.Contains(renderSection(t, "cart_collection", out.Blocks[1].Content), "cannot be shown right now") {
		t.Errorf("no copy and a failing read: blocks = %+v", out.Blocks)
	}
}

// ruleViewHost serves 1005 members for five rule collections.
func ruleViewHost(t *testing.T) (*collectionPageHost, []string) {
	t.Helper()
	mk := func(i int, slug string, rules ...collectionRule) collection {
		return collection{ID: int64(i), Slug: slug, Title: slug, Kind: kindRules, Match: matchAll, Rules: rules,
			EntryIDs: []string{}, Sort: sortNew, Published: true}
	}
	h := newCollectionPageHost(t, 1005,
		mk(1, "everything"),
		mk(2, "under-50", collectionRule{Field: rulePrice, Max: 5000}),
		mk(3, "in-stock", collectionRule{Field: ruleInStock}),
		mk(4, "sale", collectionRule{Field: ruleOnSale}),
		mk(5, "newest", collectionRule{Field: ruleNewest, Days: 30}))
	h.stocked = true
	slugs := []string{"everything", "under-50", "in-stock", "sale", "newest"}
	for _, s := range slugs {
		h.cached[s] = true
	}
	return h, slugs
}

// Five collections of 1005 members exceed the member cache (5025 > 5000), but
// a repeated view comes from the view cache: no member row, no decode.
func TestRuleViewsServeCachedIDList(t *testing.T) {
	h, slugs := ruleViewHost(t)
	render := func() {
		for _, s := range slugs {
			if n := cardsIn(t, runFilter(t, collectionsPageIn("/collections", map[string]string{"c": s}))); n == 0 {
				t.Fatalf("%s shows no cards", s)
			}
		}
	}
	render()
	h.calls = nil
	render()
	if n := h.statements(sqlMembersRead); n != 0 || h.listCalls != 0 {
		t.Errorf("second round read %d member rows, %d walks", n, h.listCalls)
	}
}

// A stock view of 1005 members costs one stock version and one stock read of
// at most one page once it is cached.
func TestInStockViewReadsStockForPageOnly(t *testing.T) {
	h, _ := ruleViewHost(t)
	q := map[string]string{"c": "in-stock"}
	runFilter(t, collectionsPageIn("/collections", q))
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", q))
	if h.statements(sqlStockVersion) != 1 || h.statements(sqlStockMany) != 1 || len(stockIDs(t, h)) > collectionPageSize {
		t.Errorf("stock version reads %d, stock reads %d for %d ids", h.statements(sqlStockVersion), h.statements(sqlStockMany), len(stockIDs(t, h)))
	}
}

func TestAvailViewReadsStockForPageOnly(t *testing.T) {
	h, _ := ruleViewHost(t)
	q := map[string]string{"c": "everything", "avail": "1"}
	runFilter(t, collectionsPageIn("/collections", q))
	h.calls = nil
	runFilter(t, collectionsPageIn("/collections", q))
	if n := len(stockIDs(t, h)); n == 0 || n > collectionPageSize {
		t.Errorf("stock read for %d ids, want one page", n)
	}
}

// A stock change moves the stock version: the cached list is dropped.
func TestStockViewFollowsStockChange(t *testing.T) {
	h, _ := ruleViewHost(t)
	q := map[string]string{"c": "in-stock", "sort": "manual"}
	html := func() string {
		return renderSection(t, "cart_collection", runFilter(t, collectionsPageIn("/collections", q)).Blocks[1].Content)
	}
	first := html()
	if !strings.Contains(first, "1005 products") || !strings.Contains(first, `href="/products/item-1"`) {
		t.Fatalf("first view:\n%.400s", first)
	}
	h.soldOut = map[string]bool{"p001": true}
	if again := html(); !strings.Contains(again, "1005 products") {
		t.Fatal("the stock change was seen without a new stock version")
	}
	h.stockVer++
	if after := html(); !strings.Contains(after, "1004 products") || strings.Contains(after, `href="/products/item-1"`) {
		t.Errorf("after the stock change:\n%.400s", after)
	}
}

// The row version, new_stock and the collection's updated_at are in the key.
func TestRuleViewFollowsRowVersionAndSettings(t *testing.T) {
	h := newCollectionPageHost(t, 10, summer(true))
	h.cached["summer"] = true
	q := map[string]string{"c": "summer"}
	view := func() { runFilter(t, collectionsPageIn("/collections", q)) }
	view()
	h.calls = nil
	view()
	if h.statements(sqlMembersRead) != 0 {
		t.Fatal("an unchanged view read the row")
	}
	h.ver++
	view()
	if h.statements(sqlMembersRead) != 1 {
		t.Errorf("row version change: %d row reads", h.statements(sqlMembersRead))
	}
	// A cache hit does not decode: drop the member cache and see no read.
	resetMembersCache()
	h.calls = nil
	view()
	if h.statements(sqlMembersRead) != 0 {
		t.Error("a view cache hit read the member row")
	}
	h.settings = `{"currency":"EUR","new_product_stock":"untracked"}`
	resetMembersCache()
	h.calls = nil
	view()
	if h.statements(sqlMembersRead) != 1 {
		t.Errorf("new_stock change: %d row reads", h.statements(sqlMembersRead))
	}
	h.calls = nil
	resetMembersCache()
	h.rows[0].UpdatedAt = "2027-02-02T00:00:00Z"
	view()
	if h.statements(sqlMembersRead) != 1 {
		t.Errorf("collection updated_at change: %d row reads", h.statements(sqlMembersRead))
	}
}

// BenchmarkCollectionView1005 times a view of a 1005-member collection with a
// cold instance (the list is decoded each time) and a warm one. It measures
// native Go, so it gives a ratio, not a request rate for the wasm guest.
func BenchmarkCollectionView1005(b *testing.B) {
	t := &testing.T{}
	h := newCollectionPageHost(t, 1005, summer(true))
	h.cached["summer"] = true
	in, _ := json.Marshal(collectionsPageIn("/collections", map[string]string{"c": "summer"}))
	for _, cold := range []bool{true, false} {
		name := "warm"
		if cold {
			name = "cold"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if cold {
					resetMembersCache()
				}
				if _, err := guest.Handle(sdk.RenderPage.Export(), in); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
