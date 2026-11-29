package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const offersList = `{"items":[
{"id":"o1","slug":"summer","name":"Summer deal","status":"published","attributes":{"rate_code":"summer-deal","valid_from":"2026-06-01","valid_to":"2027-09-30"}},
{"id":"o2","slug":"old","name":"Old deal","status":"published","attributes":{"rate_code":"old-deal","valid_to":"2026-12-31"}},
{"id":"o3","slug":"later","name":"Later deal","status":"published","attributes":{"rate_code":"later-deal","valid_from":"2027-02-01"}},
{"id":"o4","slug":"draft","name":"Draft deal","status":"draft","attributes":{"rate_code":"draft-deal"}},
{"id":"o5","slug":"open","name":"Open deal","status":"published","attributes":{"rate_code":"open-deal"}}],"next_cursor":null}`

// offerHost serves rooms and offers by schema, and a plan for every offer code.
func offerHost(t *testing.T) *flowHostT {
	h := flowHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"` + siteURL + `/book"}`, nil
		}
		if a["schema_slug"] == offerSchema {
			return offersList, nil
		}
		return roomsList, nil
	}
	h.plans = `[{"id":1,"code":"summer-deal","name":"Summer deal","payment_mode":"full","deposit_percent":0,"cancel_days_before":14},
{"id":2,"code":"old-deal","name":"Old","payment_mode":"full","deposit_percent":0,"cancel_days_before":null}]`
	return h
}

func TestOfferForRate(t *testing.T) {
	offerHost(t)
	today := "2027-01-01"
	if title, slug, ok := offerForRate("summer-deal", today); !ok || title != "Summer deal" || slug != "summer" {
		t.Errorf("summer = %q %q %v", title, slug, ok)
	}
	if _, slug, ok := offerForRate("open-deal", today); !ok || slug != "open" {
		t.Errorf("open-ended offer: %q %v", slug, ok)
	}
	for _, code := range []string{"old-deal", "later-deal", "draft-deal", "unknown"} {
		if _, _, ok := offerForRate(code, today); ok {
			t.Errorf("%s matched", code)
		}
	}
	if _, _, ok := offerForRate("later-deal", "2027-02-01"); !ok {
		t.Error("an offer is valid on its first day")
	}
	if _, _, ok := offerForRate("old-deal", "2026-12-31"); !ok {
		t.Error("an offer is valid on its last day")
	}
}

func TestOfferRateCodeRegex(t *testing.T) {
	h := offerHost(t)
	for _, code := range []string{"", "Summer Deal", "../x", "a;b", strings.Repeat("a", 41), "x\ny"} {
		if _, _, ok := offerForRate(code, "2027-01-01"); ok {
			t.Errorf("%q matched", code)
		}
	}
	if len(h.entityCalls) != 0 {
		t.Errorf("%d host calls for malformed codes", len(h.entityCalls))
	}
	// One bounded read of published offers.
	var args map[string]any
	old := callHost
	callHost = func(fn string, a, out any) error {
		args = a.(map[string]any)
		return old(fn, a, out)
	}
	offerForRate("summer-deal", "2027-01-01")
	if args["schema_slug"] != "offer" || args["status"] != "published" || args["limit"] != offerLimit {
		t.Errorf("args = %v", args)
	}
}

func TestOfferHostErrorIsNoOffer(t *testing.T) {
	h := offerHost(t)
	h.entities = nil
	if _, _, ok := offerForRate("summer-deal", "2027-01-01"); ok {
		t.Error("matched without a host")
	}
}

func TestOfferPreselectsRate(t *testing.T) {
	h := offerHost(t)
	out := ratesPage(t, h, map[string]string{"rate": "summer-deal"})
	c := out.Blocks[0].Content
	plans := c["plans"].([]map[string]any)
	if c["offer"] != "Summer deal" || plans[0]["checked"] != true || plans[1]["checked"] != false {
		t.Errorf("content = %+v", c)
	}
	if html := renderSection(t, "stay_rates", c); !strings.Contains(html, "Offer: Summer deal") || !strings.Contains(html, `value="summer-deal" required checked`) {
		t.Errorf("html = %s", html)
	}
	// The search form and the results carry the banner as well.
	search, _ := pageFilter(sdk.PageContext{Path: pathBook, Query: map[string]string{"rate": "summer-deal"}})
	if c := search.Blocks[0].Content; search.Blocks[0].Type != "stay_search" || c["offer"] != "Summer deal" || c["rate"] != "summer-deal" {
		t.Errorf("search = %+v", search.Blocks[0])
	}
	if !strings.Contains(renderSection(t, "stay_search", search.Blocks[0].Content), "Offer: Summer deal") {
		t.Error("search banner not rendered")
	}
	q := map[string]string{"rate": "summer-deal"}
	for k, v := range ratesQuery {
		if k != "room" {
			q[k] = v
		}
	}
	res, _ := pageFilter(sdk.PageContext{Path: pathBook, Query: q})
	if c := res.Blocks[0].Content; res.Blocks[0].Type != "stay_results" || c["offer"] != "Summer deal" {
		t.Errorf("results = %+v", res.Blocks[0])
	}
	if href := res.Blocks[0].Content["rooms"].([]map[string]any)[0]["href"].(string); !strings.Contains(href, "rate=summer-deal") {
		t.Errorf("room link loses the rate: %s", href)
	}
}

func TestUnknownOfferNormalSearch(t *testing.T) {
	offerHost(t)
	for _, rate := range []string{"nothing", "old-deal", "draft-deal"} {
		out, _ := pageFilter(sdk.PageContext{Path: pathBook, Query: map[string]string{"rate": rate}})
		b := out.Blocks[0]
		if b.Type != "stay_search" || b.Content["offer"] != nil {
			t.Errorf("%s: %+v", rate, b)
		}
		if strings.Contains(renderSection(t, "stay_search", b.Content), "Offer:") {
			t.Errorf("%s: banner shown", rate)
		}
	}
	// A rate that is no plan on the rates step is not preselected.
	h := offerHost(t)
	c := ratesPage(t, h, map[string]string{"rate": "nothing"}).Blocks[0].Content
	for _, p := range c["plans"].([]map[string]any) {
		if p["checked"] != false {
			t.Errorf("plan %v preselected for an unknown rate", p["key"])
		}
	}
	if c["offer"] != nil {
		t.Error("banner for an unknown rate")
	}
}

func TestExpiredOfferIgnored(t *testing.T) {
	h := offerHost(t)
	c := ratesPage(t, h, map[string]string{"rate": "old-deal"}).Blocks[0].Content
	if c["offer"] != nil {
		t.Errorf("expired offer shown: %v", c["offer"])
	}
	// The plan is still a plan: it is preselected, there is just no banner.
	if plans := c["plans"].([]map[string]any); plans[1]["checked"] != true {
		t.Errorf("plans = %+v", plans)
	}
}

func TestHoldStoresOfferSlug(t *testing.T) {
	h := offerHost(t)
	res, _ := serve(holdForm(t, url.Values{"rate": {"summer-deal"}}))
	location(t, res)
	if a := h.statements("INSERT INTO stay_bookings")[0].args; a[23] != "summer" || a[9] != int64(1) {
		t.Errorf("offer %v plan %v", a[23], a[9])
	}
	// A plan without an offer stores NULL.
	h2 := offerHost(t)
	res, _ = serve(holdForm(t, url.Values{"rate": {"old-deal"}}))
	location(t, res)
	if a := h2.statements("INSERT INTO stay_bookings")[0].args; a[23] != nil {
		t.Errorf("expired offer stored: %v", a[23])
	}
	// The offer is never a form field.
	h3 := offerHost(t)
	res, _ = serve(holdForm(t, url.Values{"rate": {"old-deal"}, "offer": {"summer"}}))
	location(t, res)
	if a := h3.statements("INSERT INTO stay_bookings")[0].args; a[23] != nil {
		t.Errorf("offer taken from the form: %v", a[23])
	}
}
