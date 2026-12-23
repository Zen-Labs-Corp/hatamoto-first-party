package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"sync"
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

// feedStoreFake answers the stored feed statements like the database does and
// passes every other statement (the stock reads) to stock.
type feedStoreFake struct {
	t                    *testing.T
	build, gen           int64
	head, key            string
	nparts               int
	parts                map[[2]int64]string
	stale, old, claimed  bool
	flips, releases      int
	stock                func(call) (string, error)
	partWrites, partRead int
}

// withFeedStore puts a stored feed in front of h's db answers.
func withFeedStore(h *fakeHost, stock func(call) (string, error)) *feedStoreFake {
	st := &feedStoreFake{t: h.t, parts: map[[2]int64]string{}, stock: stock}
	h.answer = st.answer
	return st
}

func (st *feedStoreFake) answer(c call) (string, error) {
	switch c.sql {
	case sqlFeedState:
		fresh := st.build > 0 && !st.stale && !st.old
		return fmt.Sprintf(`{"build":%d,"head":%q,"parts":%d,"key":%q,"gen":%d,"fresh":%t}`, st.build, st.head, st.nparts, st.key, st.gen, fresh), nil
	case sqlFeedClaim:
		if st.claimed {
			return `{"claimed":false}`, nil
		}
		st.claimed = true
		return fmt.Sprintf(`{"claimed":true,"build":%d,"gen":%d}`, st.build+1, st.gen), nil
	case sqlFeedPartsClear:
		for k := range st.parts {
			if k[0] < st.build || k[0] == c.args[0].(int64) {
				delete(st.parts, k)
			}
		}
	case sqlFeedPartWrite:
		body := c.args[2].(string)
		if len(body) > feedPartBytes {
			st.t.Errorf("part of %d bytes, want at most %d", len(body), feedPartBytes)
		}
		st.parts[[2]int64{c.args[0].(int64), int64(c.args[1].(int))}] = body
		st.partWrites++
	case sqlFeedFlip:
		st.build, st.head, st.nparts, st.key = c.args[0].(int64), c.args[1].(string), c.args[2].(int), c.args[3].(string)
		st.stale, st.old, st.claimed = st.gen != c.args[5].(int64), false, false
		st.flips++
	case sqlFeedRelease:
		st.claimed = false
		st.releases++
	case sqlFeedPartRead:
		st.partRead++
		if body, ok := st.parts[[2]int64{c.args[0].(int64), int64(c.args[1].(int))}]; ok {
			b, _ := json.Marshal(body)
			return string(b), nil
		}
		return "null", nil
	default:
		return st.stock(c)
	}
	return "null", nil
}

// stocks is the stock answer of feedFixtures.
func stocks(call) (string, error) { return `{"p001":{"":5},"p002":{"s":0,"m":3},"p003":{"":2}}`, nil }

func feedHostStore(t *testing.T, items []string) (*fakeHost, *feedStoreFake) {
	h := newFakeHost(t)
	h.settings = `{"shop_name":"Acme & Sons"}`
	h.list = pagedList(items, 100)
	return h, withFeedStore(h, stocks)
}

func feedHost(t *testing.T, items []string) *fakeHost {
	h, _ := feedHostStore(t, items)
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
		switch c.sql {
		case sqlStockMany, sqlFeedState, sqlFeedClaim, sqlFeedPartsClear, sqlFeedPartWrite, sqlFeedFlip, sqlFeedPartRead:
		default:
			t.Errorf("unexpected statement %.60q", c.sql)
		}
		if strings.Contains(low, "orders") || strings.Contains(low, "carts") || strings.Contains(low, "withdrawals") {
			t.Errorf("unexpected statement %.60q", c.sql)
		}
	}
}

func TestFeed300CallCount(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(300), 100)
	st := withFeedStore(h, stockAll(nil, nil))
	res := getFeed(t, "GET")
	if res.Status != 200 || strings.Count(res.Body, "<item>") != 450 {
		t.Fatalf("status %d items %d", res.Status, strings.Count(res.Body, "<item>"))
	}
	// The first request builds: state, claim, clear, 2 stock chunks (200 and 100 products),
	// 2 part writes (450 items are about 190 KB, parts hold 128 KB), flip, then it reads
	// its 2 parts back: 10.
	if h.listCalls != 3 || len(h.calls) != 10 || h.entityCalls != 0 || st.flips != 1 || st.partWrites != 2 {
		t.Errorf("list %d, db %d, entity %d, flips %d, writes %d", h.listCalls, len(h.calls), h.entityCalls, st.flips, st.partWrites)
	}
	if len(res.Body) > feedBodyBudget {
		t.Errorf("body %d bytes", len(res.Body))
	}
	// The second request serves the stored copy: the state and the 2 parts, no walk, no stock.
	h.calls = nil
	again := getFeed(t, "GET")
	if again.Body != res.Body || h.listCalls != 3 || len(h.calls) != 3 || h.calls[0].sql != sqlFeedState || h.calls[1].sql != sqlFeedPartRead || h.calls[2].sql != sqlFeedPartRead {
		t.Errorf("second request: list %d, db %d, same body %t", h.listCalls, len(h.calls), again.Body == res.Body)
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
	st := withFeedStore(h, stockAll(nil, nil))
	res := getFeed(t, "GET")
	if st.nparts < 2 {
		t.Errorf("a budget-sized feed is %d parts", st.nparts)
	}
	if res.Status != 200 || len(res.Body) > feedBodyBudget+4096 || !strings.HasSuffix(res.Body, "</rss>\n") {
		t.Fatalf("status %d, body %d", res.Status, len(res.Body))
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "truncated") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestFeedHostFailure503(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	h.list = nil
	res := getFeed(t, "GET")
	if res.Status != 503 || res.Headers["Cache-Control"] != "no-store" || len(res.SetCookies) != 0 || st.releases != 1 || st.claimed {
		t.Errorf("list failure: %d %v releases %d", res.Status, res.Headers, st.releases)
	}
	h, st = feedHostStore(t, feedFixtures())
	st.stock = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if res = getFeed(t, "GET"); res.Status != 503 || st.releases != 1 || st.flips != 0 {
		t.Errorf("stock failure: %d", res.Status)
	}
	h, st = feedHostStore(t, feedFixtures())
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if res = getFeed(t, "GET"); res.Status != 503 {
		t.Errorf("state failure: %d", res.Status)
	}
	callHost = func(string, any, any) error { panic("boom") }
	if res = getFeed(t, "GET"); res.Status != 503 {
		t.Errorf("panic: %d", res.Status)
	}
}

// A failed rebuild serves the stored copy, and ends its claim.
func TestFeedFailedRebuildServesOldCopy(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	first := getFeed(t, "GET")
	if first.Status != 200 {
		t.Fatalf("first: %d", first.Status)
	}
	st.stale = true
	h.list = nil
	res := getFeed(t, "GET")
	if res.Status != 200 || res.Body != first.Body || st.releases != 1 || st.claimed {
		t.Errorf("status %d, same body %t, releases %d, claimed %t", res.Status, res.Body == first.Body, st.releases, st.claimed)
	}
}

// A request that loses the claim to a running build serves the old copy, or
// answers 503 when there is none, and never walks.
func TestFeedLosesClaimNoCopy503(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	st.claimed = true
	res := getFeed(t, "GET")
	if res.Status != 503 || res.Headers["Cache-Control"] != "no-store" || h.listCalls != 0 || st.flips != 0 {
		t.Errorf("status %d headers %v list %d", res.Status, res.Headers, h.listCalls)
	}
	st.claimed = false
	first := getFeed(t, "GET")
	st.stale, st.claimed = true, true
	h.listCalls = 0
	if res = getFeed(t, "GET"); res.Status != 200 || res.Body != first.Body || h.listCalls != 0 {
		t.Errorf("stale copy while another builds: %d, list %d", res.Status, h.listCalls)
	}
}

// Other shop settings make the stored feed unusable: it is rebuilt once.
func TestFeedSettingsChangeRebuilds(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	getFeed(t, "GET")
	getFeed(t, "GET")
	if st.flips != 1 {
		t.Fatalf("flips %d, want 1", st.flips)
	}
	h.settings = `{"shop_name":"Other Shop"}`
	res := getFeed(t, "GET")
	if st.flips != 2 || !strings.Contains(res.Body, "<title>Other Shop</title>") {
		t.Errorf("flips %d, body %.200s", st.flips, res.Body)
	}
	getFeed(t, "GET")
	if st.flips != 2 {
		t.Errorf("flips %d after the rebuild, want 2", st.flips)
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
	h, st := feedHostStore(t, feedFixtures()[:1])
	st.stock = func(c call) (string, error) { return `{"p001":{"s":0,"m":0,"l":0}}`, nil }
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

// feedOnce requests the feed like getFeed but reports failures as an error,
// so goroutines can use it.
func feedOnce() (sdk.HTTPResponse, error) {
	var res sdk.HTTPResponse
	in, _ := json.Marshal(sdk.HTTPRequest{Method: "GET", Path: "/feed.xml", Pattern: "/feed.xml"})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		return res, err
	}
	return res, json.Unmarshal(out, &res)
}

// feedBurst runs n feed requests at once.
func feedBurst(t *testing.T, h *fakeHost, n int) []sdk.HTTPResponse {
	t.Helper()
	h.serial = true
	defer func() { h.serial = false }()
	res := make([]sdk.HTTPResponse, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res[i], errs[i] = feedOnce()
		}()
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	return res
}

// A burst of requests on a cold store walks the catalogue once: the claimed
// request builds, the others serve its copy or answer 503. A burst on the
// stored copy reads no catalogue and no stock.
func TestFeed12ParallelRequests(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(1005), 100)
	st := withFeedStore(h, stockAll(nil, nil))

	var body string
	for _, r := range feedBurst(t, h, 12) {
		switch r.Status {
		case 200:
			if body == "" {
				body = r.Body
			}
			if r.Body != body {
				t.Error("two builds answered different bodies")
			}
		case 503:
			if r.Headers["Cache-Control"] != "no-store" {
				t.Errorf("503 headers %v", r.Headers)
			}
		default:
			t.Errorf("status %d", r.Status)
		}
	}
	if body == "" {
		t.Fatal("no request got the feed")
	}
	if h.listCalls != 11 || st.flips != 1 {
		t.Errorf("cold burst: %d list pages, %d builds, want 11 pages and 1 build", h.listCalls, st.flips)
	}

	h.calls = nil
	for _, r := range feedBurst(t, h, 12) {
		if r.Status != 200 || r.Body != body || len(r.Body) > feedBodyBudget {
			t.Errorf("warm: status %d, same body %t, %d bytes", r.Status, r.Body == body, len(r.Body))
		}
	}
	if h.listCalls != 11 || st.flips != 1 {
		t.Errorf("warm burst walked: %d list pages, %d builds", h.listCalls, st.flips)
	}
	for _, c := range h.calls {
		if c.sql == sqlStockMany {
			t.Fatal("warm burst read stock")
		}
	}
}
