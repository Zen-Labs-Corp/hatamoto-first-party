package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func getFeed(t *testing.T, method string) sdk.HTTPResponse {
	t.Helper()
	in, _ := json.Marshal(sdk.HTTPRequest{Method: method, Path: "/feed.xml", Pattern: "/feed.xml"})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatal(err)
	}
	var res sdk.HTTPResponse
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func feedFixtures() []string {
	return []string{
		`{"id":"p001","schema_slug":"product","name":"Tee","status":"published","path":"/products/tee","url":"https://example.test/products/tee",
		 "terms":[{"kind":"category","slug":"tops","name":"Tops"}],
		 "attributes":{"price":14,"brand":"Acme","gtin":"12345678","summary":"Soft cotton.","gallery":["/media/tee.jpg"]}}`,
		`{"id":"p002","schema_slug":"product","name":"Cap","status":"published","path":"/products/cap","url":"https://example.test/products/cap","terms":[],
		 "attributes":{"price":10,"variants":[{"key":"s","label":"Small","gtin":"4006381333931"},{"key":"m","label":"Medium","price":12,"image":"https://example.test/m.jpg"}]}}`,
		`{"id":"p003","schema_slug":"product","name":"Mug <b>&\"x\"\u0001","status":"published","path":"/products/mug","url":"https://example.test/products/mug","terms":[],
		 "attributes":{"price":"7.50"}}`,
	}
}

func feedHost(t *testing.T, items []string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"shop_name":"Acme & Sons"}`
	h.list = pagedList(items, 100)
	h.answer = func(c call) (string, error) { return `{"p001":{"":5},"p002":{"s":0,"m":3},"p003":{"":2}}`, nil }
	return h
}

func TestFeedGolden(t *testing.T) {
	feedHost(t, feedFixtures())
	goldenFile(t, "cart_feed.xml", getFeed(t, "GET").Body)
}

func TestFeedWellFormed(t *testing.T) {
	feedHost(t, feedFixtures())
	res := getFeed(t, "GET")
	dec := xml.NewDecoder(strings.NewReader(res.Body))
	var path []string
	var item map[string]string
	var items []map[string]string
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("not well formed: %v", err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			path = append(path, e.Name.Local)
			text.Reset()
			if e.Name.Local == "item" {
				item = map[string]string{}
			}
		case xml.CharData:
			text.Write(e)
		case xml.EndElement:
			if e.Name.Local == "item" {
				items = append(items, item)
				item = nil
			} else if item != nil {
				item[e.Name.Local] = text.String()
			}
			path = path[:len(path)-1]
		}
	}
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4 (1 + 2 variants + 1)", len(items))
	}
	ids := map[string]bool{}
	for _, it := range items {
		for _, k := range []string{"id", "title", "link", "price", "availability"} {
			if it[k] == "" {
				t.Errorf("item %v lacks %s", it, k)
			}
		}
		if ids[it["id"]] {
			t.Errorf("duplicate g:id %s", it["id"])
		}
		ids[it["id"]] = true
	}
	if items[1]["item_group_id"] != "p002" || items[2]["item_group_id"] != "p002" || items[0]["item_group_id"] != "" {
		t.Errorf("item_group_id: %v %v %v", items[0], items[1], items[2])
	}
	if items[1]["availability"] != "out_of_stock" || items[2]["availability"] != "in_stock" || items[2]["price"] != "12.00 GBP" {
		t.Errorf("variants: %v %v", items[1], items[2])
	}
	if items[3]["title"] != `Mug <b>&"x"` || items[3]["identifier_exists"] != "no" {
		t.Errorf("mug = %v", items[3])
	}
}

func TestFeedDisabled404(t *testing.T) {
	h := feedHost(t, feedFixtures())
	h.settings = `{"feed_enabled":false}`
	if res := getFeed(t, "GET"); res.Status != 404 || h.listCalls != 0 {
		t.Errorf("status %d, list calls %d", res.Status, h.listCalls)
	}
}

func TestFeedHeadersNoCookies(t *testing.T) {
	feedHost(t, feedFixtures())
	res := getFeed(t, "GET")
	if res.Status != 200 || res.Headers["Content-Type"] != "application/rss+xml; charset=utf-8" ||
		res.Headers["Cache-Control"] != "public, max-age=3600" || len(res.SetCookies) != 0 {
		t.Errorf("status %d headers %v cookies %v", res.Status, res.Headers, res.SetCookies)
	}
	if !strings.Contains(res.Body, `xmlns:g="http://base.google.com/ns/1.0"`) || !strings.Contains(res.Body, `<rss version="2.0"`) {
		t.Error("rss root missing")
	}
}

func TestFeedSkipsRelativeURL(t *testing.T) {
	items := feedFixtures()
	items[0] = strings.Replace(items[0], "https://example.test/products/tee", "/products/tee", 1)
	feedHost(t, items)
	body := getFeed(t, "GET").Body
	if strings.Contains(body, "<g:id>p001</g:id>") || !strings.Contains(body, "<g:id>p003</g:id>") {
		t.Errorf("relative url item not skipped:\n%s", body)
	}
}

func TestFeedNoSiteAddress404(t *testing.T) {
	items := feedFixtures()
	for i := range items {
		items[i] = strings.Replace(items[i], `"url":"https://example.test`, `"url":"`, 1)
	}
	h := feedHost(t, items)
	if res := getFeed(t, "GET"); res.Status != 404 {
		t.Errorf("status %d", res.Status)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "no site address") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestFeedDraftExcluded(t *testing.T) {
	items := feedFixtures()
	items[0] = strings.Replace(items[0], `"published"`, `"draft"`, 1)
	feedHost(t, items)
	if body := getFeed(t, "GET").Body; strings.Contains(body, "p001") {
		t.Error("draft in the feed")
	}
}

func TestFeedNoPersonalData(t *testing.T) {
	h := feedHost(t, feedFixtures())
	getFeed(t, "GET")
	if len(h.calls) == 0 {
		t.Fatal("no db call")
	}
	for _, c := range h.calls {
		low := strings.ToLower(c.sql)
		if c.sql != sqlStockMany || strings.Contains(low, "orders") || strings.Contains(low, "carts") || strings.Contains(low, "withdrawals") {
			t.Errorf("unexpected statement %.60q", c.sql)
		}
	}
}

func TestFeed300CallCount(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(300), 100)
	h.answer = stockAll(nil, nil)
	res := getFeed(t, "GET")
	if res.Status != 200 || strings.Count(res.Body, "<item>") != 450 {
		t.Fatalf("status %d items %d", res.Status, strings.Count(res.Body, "<item>"))
	}
	if h.listCalls != 3 || len(h.calls) > 2 || h.entityCalls != 0 {
		t.Errorf("list %d, db %d, entity %d", h.listCalls, len(h.calls), h.entityCalls)
	}
	if len(res.Body) > feedBodyBudget {
		t.Errorf("body %d bytes", len(res.Body))
	}
}

func TestFeedSummaryPlainText(t *testing.T) {
	items := feedFixtures()
	items[0] = strings.Replace(items[0], `"summary":"Soft cotton."`, `"summary":"<p>Soft <b>cotton</b>.</p>"`, 1)
	feedHost(t, items)
	res := getFeed(t, "GET")
	if strings.Contains(res.Body, "&lt;p") {
		t.Errorf("feed leaks tags: %s", res.Body)
	}
	if !strings.Contains(res.Body, "<description>Soft cotton.</description>") {
		t.Errorf("description missing: %s", res.Body)
	}
}

func TestFeedTruncatesAtBudget(t *testing.T) {
	h := newFakeHost(t)
	long := strings.Repeat("x", 4000)
	items := make([]string, 0, 700)
	for _, p := range productFixtures(700) {
		items = append(items, strings.Replace(p, `"attributes":{`, `"attributes":{"summary":"`+long+`",`, 1))
	}
	h.list = pagedList(items, 100)
	h.answer = stockAll(nil, nil)
	res := getFeed(t, "GET")
	if res.Status != 200 || len(res.Body) > feedBodyBudget+4096 || !strings.HasSuffix(res.Body, "</rss>\n") {
		t.Fatalf("status %d, body %d", res.Status, len(res.Body))
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "truncated") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestFeedHostFailure503(t *testing.T) {
	h := feedHost(t, feedFixtures())
	h.list = nil
	res := getFeed(t, "GET")
	if res.Status != 503 || res.Headers["Cache-Control"] != "no-store" || len(res.SetCookies) != 0 {
		t.Errorf("list failure: %d %v", res.Status, res.Headers)
	}
	h = feedHost(t, feedFixtures())
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if res = getFeed(t, "GET"); res.Status != 503 {
		t.Errorf("stock failure: %d", res.Status)
	}
	callHost = func(string, any, any) error { panic("boom") }
	if res = getFeed(t, "GET"); res.Status != 503 {
		t.Errorf("panic: %d", res.Status)
	}
}

func TestFeedPOSTStill404(t *testing.T) {
	h := feedHost(t, feedFixtures())
	if res := send(t, post{pattern: "/feed.xml", body: "a=b"}); res.Status != 404 || h.listCalls != 0 {
		t.Errorf("POST /feed.xml = %d", res.Status)
	}
	if res := getFeed(t, "POST"); res.Status != 404 {
		t.Errorf("POST = %d", res.Status)
	}
}

func TestFeedItemIDWithinGoogleLimit(t *testing.T) {
	const uuid = "0b7f3c52-9d1e-4a6b-8c3d-5e2f1a7b9c04"
	key := strings.Repeat("k", 40)
	long := feedItemID(uuid, key)
	if len(long) > 50 {
		t.Errorf("id %q is %d chars, want at most 50", long, len(long))
	}
	if long != feedItemID(uuid, key) {
		t.Error("id is not stable")
	}
	if other := feedItemID(uuid, key[:39]+"x"); other == long {
		t.Error("variants share an id")
	}
	if got := feedItemID(uuid, "large"); got != uuid+"-large" {
		t.Errorf("short key id = %q", got)
	}
}

func TestFeedHasNoShippingElement(t *testing.T) {
	feedHost(t, feedFixtures())
	if body := getFeed(t, "GET").Body; strings.Contains(body, "shipping") {
		t.Error("the feed carries a shipping element")
	}
}

// A table product with a compare-at price and a continue variant at zero
// stock: g:price is the compare-at price, g:sale_price what is charged.
func TestFeedVariantsGolden(t *testing.T) {
	h := feedHost(t, feedFixtures()[:1])
	h.answer = func(c call) (string, error) { return `{"p001":{"s":0,"m":0,"l":0}}`, nil }
	h.variants = func(call) (string, error) {
		return `{"p001":{"options":[{"name":"Size","values":["S","M","L"]}],"variants":[
 {"key":"s","option1":"S","price":1400,"compare_at":2000,"barcode":"4006381333931","oversell":"continue","position":1},
 {"key":"m","option1":"M","price":1400,"compare_at":1400,"position":2},
 {"key":"l","option1":"L","price":1600,"position":3}]}}`, nil
	}
	body := getFeed(t, "GET").Body
	if strings.Contains(body, "cost") || strings.Count(body, "<g:sale_price>") != 1 {
		t.Errorf("sale prices or cost in the feed:\n%s", body)
	}
	goldenFile(t, "cart_feed_variants.xml", body)
}
