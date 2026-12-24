package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func collect(t *testing.T, q listQuery, stop int) []string {
	t.Helper()
	var ids []string
	err := listProducts(q, "GBP", func(p product) bool {
		ids = append(ids, p.ID)
		return stop == 0 || len(ids) < stop
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestListProductsPages(t *testing.T) {
	h := newFakeHost(t)
	items := productFixtures(250)
	items[3] = strings.Replace(items[3], `"published"`, `"draft"`, 1)
	h.list = pagedList(items, 1000)
	ids := collect(t, listQuery{}, 0)
	if len(ids) != 249 || h.listCalls != 3 {
		t.Fatalf("ids %d, list calls %d", len(ids), h.listCalls)
	}
	for i, a := range h.listArgs {
		if a["schema_slug"] != "product" || a["status"] != "published" || a["limit"] != 100 {
			t.Errorf("call %d args = %v", i, a)
		}
		if _, has := a["cursor"]; has != (i > 0) {
			t.Errorf("call %d cursor = %v", i, a["cursor"])
		}
	}
	if h.listArgs[2]["cursor"] != "200" {
		t.Errorf("cursor = %v", h.listArgs[2]["cursor"])
	}
}

func TestListProductsStopsWhenVisitDoes(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(250), 1000)
	if ids := collect(t, listQuery{}, 5); len(ids) != 5 || h.listCalls != 1 {
		t.Fatalf("ids %d, list calls %d", len(ids), h.listCalls)
	}
}

func TestListProductsShortPageWithCursor(t *testing.T) {
	h := newFakeHost(t)
	items := productFixtures(120)
	h.list = pagedList(items, 30) // the host returns 30 of the 100 asked
	if ids := collect(t, listQuery{}, 0); len(ids) != 120 || h.listCalls != 4 {
		t.Fatalf("ids %d, list calls %d", len(ids), h.listCalls)
	}
}

func TestListProductsRetriesSmaller(t *testing.T) {
	h := newFakeHost(t)
	inner := pagedList(productFixtures(30), 1000)
	h.list = func(a map[string]any) (string, error) {
		if a["limit"] == 100 {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "page too large"}
		}
		return inner(a)
	}
	if ids := collect(t, listQuery{}, 0); len(ids) != 30 {
		t.Fatalf("ids %d", len(ids))
	}
	if h.listCalls != 4 || h.listArgs[1]["limit"] != 25 || h.listArgs[1]["cursor"] != nil {
		t.Errorf("calls %d args %v", h.listCalls, h.listArgs)
	}
}

func TestListProductsHostFailure(t *testing.T) {
	newFakeHost(t)
	if err := listProducts(listQuery{}, "GBP", func(product) bool { return true }); err == nil {
		t.Fatal("want an error")
	}
}

func TestListProductsTerm(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(2), 100)
	collect(t, listQuery{TermKind: "category", TermSlug: "tops"}, 0)
	term, _ := h.listArgs[0]["term"].(map[string]string)
	if term["kind"] != "category" || term["slug"] != "tops" {
		t.Errorf("term = %v", h.listArgs[0]["term"])
	}
}

func TestStockForChunks(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		var ids []string
		if err := json.Unmarshal([]byte(c.args[0].(string)), &ids); err != nil {
			t.Errorf("arg is not JSON text: %v", c.args[0])
		}
		m := map[string]map[string]int{}
		for _, id := range ids {
			m[id] = map[string]int{"": 2}
		}
		b, _ := json.Marshal(m)
		return string(b), nil
	}
	ids := make([]string, 450)
	for i := range ids {
		ids[i] = fmt.Sprintf("p%03d", i)
	}
	got, err := stockFor(ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 3 || len(got) != 450 || got["p449"][""] != 2 {
		t.Fatalf("calls %d, stock %d", len(h.calls), len(got))
	}
	assertGuardWords(t, sqlStockMany)
	assertGuardWords(t, sqlStockVersion)
	if h.calls[0].sql != sqlStockMany {
		t.Error("wrong statement")
	}
	if got, _ := stockFor(nil); len(got) != 0 || len(h.calls) != 3 {
		t.Error("no ids must not call the host")
	}
}

func TestStockState(t *testing.T) {
	plain := product{Price: 100}
	two := product{Variants: []variant{{Key: "a", Label: "A", Price: 1}, {Key: "b", Label: "B", Price: 1}}}
	for _, c := range []struct {
		name  string
		p     product
		stock map[string]int
		newSt string
		want  stockLevel
	}{
		{"zero", plain, map[string]int{"": 0}, "sold_out", stockLevel{State: stockSoldOut}},
		{"untracked row", plain, map[string]int{"": -1}, "sold_out", stockLevel{State: stockUntracked}}, // sqlStock reports a stock.tracked = false row as -1
		{"two left", plain, map[string]int{"": 2}, "sold_out", stockLevel{State: stockLow, Left: 2}},
		{"five", plain, map[string]int{"": 5}, "sold_out", stockLevel{State: stockIn}},
		{"no row sold out", plain, nil, "sold_out", stockLevel{State: stockSoldOut}},
		{"no row untracked", plain, nil, "untracked", stockLevel{State: stockUntracked}},
		{"mixed one unlimited", two, map[string]int{"a": 0}, "untracked", stockLevel{State: stockIn}},
		{"variants sum low", two, map[string]int{"a": 1, "b": 2}, "sold_out", stockLevel{State: stockLow, Left: 3}},
		{"variants sum in", two, map[string]int{"a": 2, "b": 2}, "sold_out", stockLevel{State: stockIn}},
		{"all sold out", two, map[string]int{"a": 0, "b": 0}, "sold_out", stockLevel{State: stockSoldOut}},
	} {
		if got := stockState(c.p, c.stock, c.newSt, 3); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	if k := variantKeys(plain); len(k) != 1 || k[0] != "" {
		t.Errorf("keys = %v", k)
	}
}

// An untracked row sells without a limit on every surface, whatever on_hand says.
func TestStockForUntrackedPostgres(t *testing.T) {
	e := openPG(t)
	e.settings = `{"feed_enabled":true}`
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			return json.Unmarshal([]byte(`{"items":[
 {"id":"p-u","schema_slug":"product","name":"Made","status":"published","path":"/p/made","url":"https://example.test/p/made","attributes":{"price":5,"variants":[{"key":"a","label":"A"},{"key":"b","label":"B"}]}}
],"next_cursor":null}`), out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-u', 'a', 0, 0, false, now()), ('p-u', 'b', 2, 0, false, now())`)
	got, err := stockFor([]string{"p-u"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b"} {
		if _, tracked := available(got["p-u"], k, "sold_out"); tracked {
			t.Errorf("variant %s reads %d, want untracked", k, got["p-u"][k])
		}
	}
	body := feedRoute().Body
	if n := strings.Count(body, "<g:availability>in_stock</g:availability>"); n != 2 || strings.Contains(body, "out_of_stock") || strings.Contains(body, "Only") {
		t.Errorf("feed: %d in_stock items\n%s", n, body)
	}
}

func TestListProductsReadVariantsOncePerPage(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(150), 1000)
	h.variants = func(c call) (string, error) {
		return `{"p001":{"options":[{"name":"Size","values":["S"]}],"variants":[{"key":"s","option1":"S","price":900}]}}`, nil
	}
	var first product
	err := listProducts(listQuery{}, "GBP", func(p product) bool {
		if p.ID == "p001" {
			first = p
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.listCalls != 2 || len(h.variantCalls) != 2 {
		t.Errorf("list calls %d, variant reads %d, want 2 and 2", h.listCalls, len(h.variantCalls))
	}
	if !first.Table || len(first.Variants) != 1 || first.Variants[0].Price != 900 {
		t.Errorf("p001 = %+v", first)
	}
}

func TestListAllProductsTakesTableVariants(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(3), 1000)
	h.variants = func(c call) (string, error) {
		return `{"p001":{"options":[],"variants":[{"key":"x","option1":"X","sku":"SKU-X"}]}}`, nil
	}
	got, err := listAllProducts()
	if err != nil || len(got) != 3 {
		t.Fatalf("%d products, %v", len(got), err)
	}
	if !got[0].Table || len(got[0].Variants) != 1 || got[0].Variants[0].Label != "X" || got[0].Extra["x"].SKU != "SKU-X" {
		t.Errorf("p001 = %+v", got[0])
	}
	if got[1].Table {
		t.Errorf("p002 = %+v", got[1])
	}
}
