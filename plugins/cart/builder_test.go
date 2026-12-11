package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// stockAll answers the batched stock statement: every product has 9 of each
// variant, except those named in low (1 unit) or out (0).
func stockAll(low, out map[string]bool) func(c call) (string, error) {
	return func(c call) (string, error) {
		var ids []string
		_ = json.Unmarshal([]byte(c.args[0].(string)), &ids)
		m := map[string]map[string]int{}
		for _, id := range ids {
			n := 9
			if low[id] {
				n = 1
			}
			if out[id] {
				n = 0
			}
			m[id] = map[string]int{"": n, "a": n, "b": n}
		}
		b, _ := json.Marshal(m)
		return string(b), nil
	}
}

func builderReq(qs ...sdk.BuilderDataQuery) sdk.BuilderDataRequest {
	return sdk.BuilderDataRequest{Requests: qs}
}

func productsQuery(id string, limit int, params map[string]any) sdk.BuilderDataQuery {
	return sdk.BuilderDataQuery{ID: id, Source: sourceProducts, Limit: limit, Params: params}
}

func TestBuilderA5ThreeHundred(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(300), 100)
	h.answer = stockAll(nil, nil)
	out, err := answerProducts(builderReq(
		productsQuery("a", 48, nil),
		productsQuery("b", 0, map[string]any{"ids": "p001,p150,p299"}),
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 2 || len(out.Results[0].Items) != 48 || len(out.Results[1].Items) != 3 {
		t.Fatalf("results = %+v", out.Results)
	}
	if h.listCalls > 6 || len(h.calls) != 1 || h.entityCalls != 0 {
		t.Errorf("list calls %d, db calls %d, entity calls %d", h.listCalls, len(h.calls), h.entityCalls)
	}
	for _, res := range out.Results {
		for _, it := range res.Items {
			if it.Attrs["id"] == "" || it.Attrs["price_text"] == "" || it.Attrs["availability"] == "" || it.Title == "" || it.URL == "" {
				t.Fatalf("incomplete item %+v", it)
			}
		}
	}
	if got := out.Results[1].Items[2].Attrs["id"]; got != "p299" {
		t.Errorf("third id = %s", got)
	}
}

func TestBuilderIDsOrderAndCap(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(60), 100)
	h.answer = stockAll(nil, nil)
	out, _ := answerProducts(builderReq(productsQuery("a", 0, map[string]any{"ids": " p003 , p001,p003,../x,p999,p002"})))
	var got []string
	for _, it := range out.Results[0].Items {
		got = append(got, it.Attrs["id"])
	}
	if strings.Join(got, ",") != "p003,p001,p002" {
		t.Errorf("ids = %v", got)
	}
	var many []string
	for _, p := range productFixtures(60) {
		many = append(many, p[7:11])
	}
	if n := len(parseIDs(strings.Join(many, ","))); n != maxBuilderIDs {
		t.Errorf("parseIDs kept %d", n)
	}
}

func TestBuilderCategoryTerm(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(3), 100)
	h.answer = stockAll(nil, nil)
	for param, want := range map[string]string{"tops": "category/tops", "brand:acme": "brand/acme"} {
		h.listArgs = nil
		answerProducts(builderReq(productsQuery("a", 0, map[string]any{"category": param})))
		term, _ := h.listArgs[0]["term"].(map[string]string)
		if term["kind"]+"/"+term["slug"] != want {
			t.Errorf("%s: term = %v", param, h.listArgs[0]["term"])
		}
	}
	h.listCalls = 0
	out, err := answerProducts(builderReq(productsQuery("a", 0, map[string]any{"category": "Bad Slug!"})))
	if err != nil || h.listCalls != 0 || len(out.Results[0].Items) != 0 {
		t.Errorf("malformed category: err %v calls %d items %d", err, h.listCalls, len(out.Results[0].Items))
	}
}

func TestBuilderPriceTextFrom(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(2), 100) // p001 plain 14, p002 variants 14 and 16
	h.answer = stockAll(nil, nil)
	out, _ := answerProducts(builderReq(productsQuery("a", 0, nil)))
	if got := out.Results[0].Items[0].Attrs["price_text"]; got != "£14" {
		t.Errorf("plain = %q", got)
	}
	if got := out.Results[0].Items[1].Attrs["price_text"]; got != "from £14" {
		t.Errorf("variants = %q", got)
	}
}

func TestBuilderAvailabilityStates(t *testing.T) {
	h := newFakeHost(t)
	items := productFixtures(5)
	h.list = pagedList([]string{items[0], items[2], items[4]}, 100) // plain products
	h.answer = stockAll(map[string]bool{"p003": true}, map[string]bool{"p005": true})
	out, _ := answerProducts(builderReq(productsQuery("a", 0, nil)))
	var got []string
	for _, it := range out.Results[0].Items {
		got = append(got, it.Attrs["availability"])
	}
	if strings.Join(got, ",") != "in_stock,low,sold_out" {
		t.Errorf("states = %v", got)
	}
	h.settings = `{"new_product_stock":"untracked"}`
	h.answer = func(call) (string, error) { return "{}", nil }
	out, _ = answerProducts(builderReq(productsQuery("a", 1, nil)))
	if got := out.Results[0].Items[0].Attrs["availability"]; got != "untracked" {
		t.Errorf("untracked = %q", got)
	}
}

func TestBuilderOtherSourceUntouched(t *testing.T) {
	h := newFakeHost(t)
	in := builderReq(sdk.BuilderDataQuery{ID: "x", Source: "ext.other.things"})
	out, err := answerProducts(in)
	if err != nil || len(out.Results) != 0 || h.listCalls != 0 || len(h.calls) != 0 {
		t.Errorf("err %v results %v calls %d/%d", err, out.Results, h.listCalls, len(h.calls))
	}
}

func TestBuilderHostFailureGeneric(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(2), 100)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "SELECT secret FROM stock failed"}
	}
	_, err := answerProducts(builderReq(productsQuery("a", 0, nil)))
	if err == nil || strings.Contains(err.Error(), "SELECT") || strings.Contains(err.Error(), "unavailable host") {
		t.Errorf("stock failure err = %v", err)
	}
	h.list = nil
	if _, err = answerProducts(builderReq(productsQuery("a", 0, nil))); err != errProductsUnavailable {
		t.Errorf("list failure err = %v", err)
	}
}

func TestBuilderExcerptPlainText(t *testing.T) {
	h := newFakeHost(t)
	item := strings.Replace(productFixtures(1)[0], `"attributes":{`, `"attributes":{"summary":"<p>Soft</p>",`, 1)
	h.list = pagedList([]string{item}, 100)
	h.answer = stockAll(nil, nil)
	out, _ := answerProducts(builderReq(productsQuery("a", 0, nil)))
	if it := out.Results[0].Items[0]; it.Excerpt != "Soft" {
		t.Errorf("excerpt = %q", it.Excerpt)
	}
}

func TestBuilderStringsCapped(t *testing.T) {
	h := newFakeHost(t)
	long := strings.Repeat("é", 3000)
	item := strings.Replace(productFixtures(1)[0], `"name":"Item 1"`, `"name":"`+long+`"`, 1)
	item = strings.Replace(item, `"attributes":{`, `"attributes":{"summary":"`+long+`",`, 1)
	h.list = pagedList([]string{item}, 100)
	h.answer = stockAll(nil, nil)
	out, _ := answerProducts(builderReq(productsQuery("a", 0, nil)))
	it := out.Results[0].Items[0]
	for _, s := range []string{it.Title, it.Excerpt} {
		if len(s) > sdk.MaxBuilderDataString || len(s) == 0 || !strings.HasSuffix(s, "é") {
			t.Errorf("string len %d", len(s))
		}
	}
}

func TestBuilderCompareText(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(3), 100) // p001 plain, p002 two variants, p003 plain
	h.answer = stockAll(nil, nil)
	h.variants = func(call) (string, error) {
		return `{"p001":{"variants":[{"key":"","price":1400,"compare_at":2400}]},
 "p002":{"options":[{"name":"Size","values":["A","B"]}],"variants":[
  {"key":"a","option1":"A","price":1400,"position":1},{"key":"b","option1":"B","price":1200,"compare_at":1800,"position":2}]}}`, nil
	}
	out, _ := answerProducts(builderReq(productsQuery("a", 0, nil)))
	var got []string
	for _, it := range out.Results[0].Items {
		got = append(got, it.Attrs["compare_text"])
	}
	if strings.Join(got, "|") != "£24|£18|" {
		t.Errorf("compare_text = %q, want £24, £18 and empty", got)
	}
}

func builderTitles(t *testing.T, out sdk.BuilderDataRequest) []string {
	t.Helper()
	if len(out.Results) != 1 {
		t.Fatalf("results = %+v", out.Results)
	}
	var titles []string
	for _, it := range out.Results[0].Items {
		titles = append(titles, it.Title)
	}
	return titles
}

func TestBuilderCollectionParam(t *testing.T) {
	h := newCollectionPageHost(t, 30, summer(true))
	h.cached["summer"] = true
	out, err := answerProducts(builderReq(productsQuery("a", 5, map[string]any{"collection": "summer", "sort": "title"})))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 1,Item 10,Item 11,Item 12,Item 13" {
		t.Errorf("titles = %s", got)
	}
	// The default of a rules collection is newest first, which is the cache order here.
	out, _ = answerProducts(builderReq(productsQuery("a", 2, map[string]any{"collection": "summer", "sort": "manual"})))
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 1,Item 2" {
		t.Errorf("manual on a rules collection = %s", got)
	}
	if h.listCalls != 0 {
		t.Errorf("a fresh cache was walked: %d", h.listCalls)
	}
}

func TestBuilderCollectionDraftEmpty(t *testing.T) {
	h := newCollectionPageHost(t, 3, summer(false))
	h.cached["summer"] = true
	for _, slug := range []string{"summer", "nope", "Bad Slug"} {
		out, err := answerProducts(builderReq(productsQuery("a", 5, map[string]any{"collection": slug})))
		if err != nil || len(out.Results) != 1 || len(out.Results[0].Items) != 0 {
			t.Errorf("%s: %+v %v", slug, out.Results, err)
		}
	}
	if h.entityCalls != 0 {
		t.Errorf("entity reads = %d", h.entityCalls)
	}
}

func TestBuilderCollectionMissingCacheComputes(t *testing.T) {
	h := newCollectionPageHost(t, 4, summer(true))
	out, err := answerProducts(builderReq(productsQuery("a", 10, map[string]any{"collection": "summer"})))
	if err != nil || len(builderTitles(t, out)) != 4 {
		t.Fatalf("items %v %v", builderTitles(t, out), err)
	}
	if h.listCalls != 1 || h.statements(sqlMembersUpsert) != 1 {
		t.Errorf("walks %d, cache writes %d", h.listCalls, h.statements(sqlMembersUpsert))
	}
}

func TestBuilderCollectionStaleServesCache(t *testing.T) {
	h := newCollectionPageHost(t, 4, summer(true))
	h.cached["summer"] = true
	h.stale = true
	out, err := answerProducts(builderReq(productsQuery("a", 10, map[string]any{"collection": "summer"})))
	if err != nil || len(builderTitles(t, out)) != 4 {
		t.Fatalf("items %v %v", builderTitles(t, out), err)
	}
	if h.listCalls != 0 || h.statements(sqlMembersUpsert) != 0 {
		t.Errorf("a stale row was recomputed: walks %d, writes %d", h.listCalls, h.statements(sqlMembersUpsert))
	}
}

func TestBuilderCollectionManualOrder(t *testing.T) {
	c := collection{ID: 3, Slug: "picks", Title: "Picks", Kind: kindManual, Match: matchAll, Sort: sortManual, Published: true,
		EntryIDs: []string{"p003", "p001", "p002"}}
	h := newCollectionPageHost(t, 5, c)
	out, err := answerProducts(builderReq(productsQuery("a", 10, map[string]any{"collection": "picks"})))
	if err != nil || strings.Join(builderTitles(t, out), ",") != "Item 3,Item 1,Item 2" {
		t.Errorf("manual order: %v %v", builderTitles(t, out), err)
	}
	if h.listCalls != 1 {
		t.Errorf("walks = %d", h.listCalls)
	}
}

func TestBuilderCollectionCallBudget(t *testing.T) {
	h := newCollectionPageHost(t, 100, summer(true))
	h.cached["summer"] = true
	if _, err := answerProducts(builderReq(productsQuery("a", 12, map[string]any{"collection": "summer"}))); err != nil {
		t.Fatal(err)
	}
	// collection row, cache row, stock of the 12; one variant statement; 12 reads.
	if len(h.calls) > 3 || len(h.variantCalls) > 1 || h.entityCalls > 12 || h.listCalls != 0 {
		t.Errorf("statements %d, variant statements %d, entity reads %d, walks %d", len(h.calls), len(h.variantCalls), h.entityCalls, h.listCalls)
	}
}

// relatedHost serves entries p1..p7 for related_to. Collections A and B hold p1;
// category "tops" holds p1, p3, p5, p6 and p7 (the host lists newest first).
func relatedHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP"}`
	entries := map[string]string{}
	for i := 1; i <= 7; i++ {
		terms := `[]`
		if i == 1 {
			terms = `[{"kind":"category","slug":"tops","name":"Tops"},{"kind":"tag","slug":"sale","name":"Sale"},{"kind":"category","slug":"sale","name":"Sale"},{"kind":"category","slug":"third","name":"Third"}]`
		}
		entries[fmt.Sprintf("p%d", i)] = fmt.Sprintf(`{"id":"p%d","schema_slug":"product","name":"Item %d","status":"published","path":"/products/i%d","terms":%s,`+
			`"published_at":"2026-01-0%dT00:00:00Z","attributes":{"price":10}}`, i, i, i, terms, i)
	}
	h.entities = func(args map[string]any) (string, error) {
		if e, ok := entries[args["id"].(string)]; ok {
			return e, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "none"}
	}
	h.list = func(args map[string]any) (string, error) {
		term, _ := args["term"].(map[string]string)
		switch term["slug"] {
		case "tops":
			return `{"items":[` + entries["p7"] + `,` + entries["p5"] + `,` + entries["p6"] + `,` + entries["p3"] + `,` + entries["p1"] + `],"next_cursor":null}`, nil
		case "sale":
			return `{"items":[` + entries["p5"] + `,` + entries["p2"] + `],"next_cursor":null}`, nil
		}
		t.Errorf("unexpected term walk %v", term)
		return `{"items":[],"next_cursor":null}`, nil
	}
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMembersContaining {
			// A: p1 p2 p3, B: p1 p3 p4 (p4 newer than p2).
			return `[[{"id":"p1","at":1},{"id":"p2","at":10},{"id":"p3","at":5}],[{"id":"p1","at":1},{"id":"p3","at":5},{"id":"p4","at":20}]]`, nil
		}
		return "null", nil
	}
	return h
}

func TestBuilderRelatedTo(t *testing.T) {
	h := relatedHost(t)
	out, err := answerProducts(builderReq(productsQuery("a", 0, map[string]any{"related_to": "p1"})))
	if err != nil {
		t.Fatal(err)
	}
	// Shared collections: p3 (two), then p4 (newer) and p2 (one each); then the
	// terms: p5 is in "tops" and "sale" (two), p7 and p6 in "tops" (newest first).
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 3,Item 4,Item 2,Item 5,Item 7,Item 6" {
		t.Errorf("related = %s", got)
	}
	if h.listCalls != 2 {
		t.Errorf("term walks = %d, want 2 (tops, sale; the tag and the third term are skipped)", h.listCalls)
	}
	// The limit cuts inside the first tier without a term walk.
	h.listCalls = 0
	out, _ = answerProducts(builderReq(productsQuery("a", 2, map[string]any{"related_to": "p1"})))
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 3,Item 4" || h.listCalls != 0 {
		t.Errorf("limit 2 = %s, walks %d", got, h.listCalls)
	}
}

func TestBuilderRelatedToEdges(t *testing.T) {
	h := relatedHost(t)
	for _, id := range []string{"p999", "bad id", "p1,p2"} {
		out, err := answerProducts(builderReq(productsQuery("a", 5, map[string]any{"related_to": id})))
		if err != nil || len(out.Results) != 1 || len(out.Results[0].Items) != 0 {
			t.Errorf("%q: %+v %v", id, out.Results, err)
		}
	}
	if h.listCalls != 0 {
		t.Errorf("walks = %d", h.listCalls)
	}
}

func TestBuilderSortParam(t *testing.T) {
	h := newCollectionPageHost(t, 12)
	h.cached["all"] = true
	// ids: sorted before the limit cuts.
	out, _ := answerProducts(builderReq(productsQuery("a", 2, map[string]any{"ids": "p003,p011,p002", "sort": "title"})))
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 11,Item 2" {
		t.Errorf("ids by title = %s", got)
	}
	out, _ = answerProducts(builderReq(productsQuery("a", 3, map[string]any{"ids": "p003,p011,p002", "sort": "manual"})))
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 3,Item 11,Item 2" {
		t.Errorf("ids manual = %s", got)
	}
	// A plain list sorted by price comes from the cache of the built-in collection.
	h.listCalls = 0
	out, _ = answerProducts(builderReq(productsQuery("a", 3, map[string]any{"sort": "price_desc"})))
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 1,Item 2,Item 3" || h.listCalls != 0 {
		t.Errorf("plain by price = %s, walks %d", got, h.listCalls)
	}
	// A category is walked whole, then sorted.
	out, _ = answerProducts(builderReq(productsQuery("a", 3, map[string]any{"category": "tops", "sort": "title"})))
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 1,Item 10,Item 11" || h.listCalls != 1 {
		t.Errorf("category by title = %s, walks %d", got, h.listCalls)
	}
}

func TestBuilderCategoryAndIDsUnchanged(t *testing.T) {
	run := func(params map[string]any) string {
		h := newFakeHost(t)
		h.list = pagedList(productFixtures(20), 100)
		h.answer = stockAll(nil, nil)
		out, err := answerProducts(builderReq(productsQuery("a", 5, params)))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(out.Results)
		return string(raw)
	}
	for name, pair := range map[string][2]map[string]any{
		"ids":      {{"ids": "p003,p001"}, {"ids": "p003,p001", "sort": "bogus", "collection": "", "related_to": ""}},
		"category": {{"category": "tops"}, {"category": "tops", "sort": "new"}},
		"plain":    {{}, {"sort": "manual"}},
	} {
		if a, b := run(pair[0]), run(pair[1]); a != b {
			t.Errorf("%s changed:\n%s\n%s", name, a, b)
		}
	}
}

func TestBuilderCollectionUsesSavedSort(t *testing.T) {
	c := summer(true)
	c.Sort = sortTitle
	h := newCollectionPageHost(t, 30, c)
	h.cached["summer"] = true
	out, err := answerProducts(builderReq(productsQuery("a", 3, map[string]any{"collection": "summer"})))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(builderTitles(t, out), ","); got != "Item 1,Item 10,Item 11" {
		t.Errorf("saved sort ignored: %s", got)
	}
}
