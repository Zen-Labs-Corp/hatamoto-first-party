package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func summaryGet(cookie string) sdk.HTTPResponse {
	r := sdk.HTTPRequest{Method: "GET", Pattern: "/summary", Path: "/summary"}
	if cookie != "" {
		r.Cookies = map[string]string{"cart": cookie}
	}
	resp, _ := serve(r)
	return resp
}

func summaryJSON(t *testing.T, resp sdk.HTTPResponse) map[string]any {
	t.Helper()
	var m map[string]any
	if resp.Status != 200 || json.Unmarshal([]byte(resp.Body), &m) != nil {
		t.Fatalf("summary = %d %s", resp.Status, resp.Body)
	}
	return m
}

func TestSummaryNoCookieZero(t *testing.T) {
	h := cartHost(t, twoLines, "")
	m := summaryJSON(t, summaryGet(""))
	if m["count"] != 0.0 || m["subtotal_text"] != "" || m["currency"] != "GBP" || len(m["lines"].([]any)) != 0 {
		t.Errorf("summary = %v", m)
	}
	if len(h.calls) != 0 {
		t.Errorf("no cookie made %d database calls", len(h.calls))
	}
}

func TestSummaryBadCookieZero(t *testing.T) {
	h := cartHost(t, twoLines, "")
	for _, cookie := range []string{"short", strings.Repeat("A", 32), strings.Repeat("g", 32), liveID + "0"} {
		m := summaryJSON(t, summaryGet(cookie))
		if m["count"] != 0.0 || len(m["lines"].([]any)) != 0 {
			t.Errorf("cookie %q = %v", cookie, m)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a malformed cookie made %d database calls", len(h.calls))
	}
	// A well-formed id that is not a live cart is empty too.
	h.answer = func(c call) (string, error) { return "false", nil }
	if m := summaryJSON(t, summaryGet(liveID)); m["count"] != 0.0 || len(m["lines"].([]any)) != 0 {
		t.Errorf("unknown cart = %v", m)
	}
}

func TestSummaryLines(t *testing.T) {
	cartHost(t, twoLines, "")
	resp := summaryGet(liveID)
	want := `{"count":3,"currency":"GBP","lines":[{"title":"Tea towel","variant_label":"Moss","qty":1,"price_text":"£14.00"},` +
		`{"title":"Mug","variant_label":"","qty":2,"price_text":"£7.50"}],"subtotal_text":"£29.00"}`
	if resp.Body != want {
		t.Errorf("summary =\n%s\nwant\n%s", resp.Body, want)
	}
	// No id and no price in minor units leaves the shop.
	for _, secret := range []string{liveID, "p1", "p2", "price_seen", "1400", "variant_key"} {
		if strings.Contains(resp.Body, secret) {
			t.Errorf("summary holds %q", secret)
		}
	}
}

func TestSummaryCapsAt50(t *testing.T) {
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf(`{"product_id":"p2","variant_key":"v%d","qty":2,"price_seen":750}`, i))
	}
	cartHost(t, "["+strings.Join(lines, ",")+"]", "")
	m := summaryJSON(t, summaryGet(liveID))
	if n := len(m["lines"].([]any)); n != 50 {
		t.Errorf("lines = %d, want 50", n)
	}
	if m["count"] != 120.0 {
		t.Errorf("count = %v, want the quantity of all 60 lines", m["count"])
	}
}

func TestSummaryHeadersPrivateNoStore(t *testing.T) {
	cartHost(t, twoLines, "")
	for name, resp := range map[string]sdk.HTTPResponse{"cart": summaryGet(liveID), "empty": summaryGet("")} {
		if resp.Headers["Cache-Control"] != "private, no-store" || resp.Headers["Content-Type"] != "application/json; charset=utf-8" {
			t.Errorf("%s headers = %v", name, resp.Headers)
		}
	}
}

func TestSummaryNoSetCookie(t *testing.T) {
	h := cartHost(t, twoLines, "")
	for _, cookie := range []string{liveID, "", "bad"} {
		if resp := summaryGet(cookie); len(resp.SetCookies) != 0 || resp.Headers["Set-Cookie"] != "" {
			t.Errorf("cookie %q set %v", cookie, resp.SetCookies)
		}
	}
	// It only reads: no write reaches the database.
	if len(h.execs()) != 0 {
		t.Errorf("summary wrote: %v", h.execs())
	}
}

func TestSummaryHostDownIs503(t *testing.T) {
	h := cartHost(t, twoLines, "")
	h.answer = func(c call) (string, error) { return "", fmt.Errorf("down") }
	resp := summaryGet(liveID)
	if resp.Status != 503 || resp.Headers["Cache-Control"] != "private, no-store" || strings.Contains(resp.Body, "down") {
		t.Errorf("down = %d %q %v", resp.Status, resp.Body, resp.Headers)
	}
}
