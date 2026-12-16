package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func payRequest(method string, query map[string]string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: method, Path: "/payment", Pattern: "/payment", Query: map[string][]string{}}
	for k, v := range query {
		r.Query[k] = []string{v}
	}
	return r
}

func payHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if hasArg(c.args, "e1") {
			return payRowJSON("42500000", "null"), nil
		}
		return "null", nil
	}
	return h
}

func TestPaymentRoute(t *testing.T) {
	h := payHost(t)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		res, err := serve(payRequest(method, map[string]string{"entry": "e1", "price": "425000", "deposit": "10", "rate": "5", "term": "25"}))
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s: %d %v", method, res.Status, err)
		}
		if !strings.HasPrefix(res.Headers["Content-Type"], "text/html") || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("headers = %v", res.Headers)
		}
		for _, want := range []string{"<!doctype html>", `name="robots" content="noindex"`, "About <strong>£2,236</strong> a month",
			"Price £425,000, deposit 10 % (£42,500), rate 5 %, 25 years.", "Estimate only, not advice",
			`<a href="/for-sale/seaview#lst-pay">Change the figures</a>`} {
			if !strings.Contains(res.Body, want) {
				t.Errorf("%s: missing %q in %s", method, want, res.Body)
			}
		}
		if strings.Contains(strings.ToLower(res.Body), "<script") || strings.Contains(res.Body, "<form") {
			t.Errorf("script or form in %s", res.Body)
		}
	}
	assertNoWrites(t, h)
}

func assertNoWrites(t *testing.T, h *fakeHost) {
	t.Helper()
	for _, c := range h.dbCalls() {
		if c.fn != sdk.FnDBQuery {
			t.Errorf("host call %s: the route must only read", c.fn)
		}
	}
	if len(h.kvCalls) != 0 || len(h.logs) != 0 {
		t.Errorf("kv %v logs %v", h.kvCalls, h.logs)
	}
}

func TestPaymentRouteDefaultsFromEntry(t *testing.T) {
	payHost(t)
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "e1"}))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "<strong>£2,236</strong>") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	res, _ = serve(payRequest(http.MethodGet, map[string]string{"entry": "e1", "price": "300000", "deposit": "0", "rate": "0", "term": "25"}))
	if !strings.Contains(res.Body, "<strong>£1,000</strong>") {
		t.Errorf("zero rate: %s", res.Body)
	}
}

func TestPaymentRouteGarbage(t *testing.T) {
	h := payHost(t)
	long := strings.Repeat("9", 5000)
	for name, query := range map[string]map[string]string{
		"big price":     {"entry": "e1", "price": "1e9"},
		"bad rate":      {"entry": "e1", "rate": "abc"},
		"negative term": {"entry": "e1", "term": "-3"},
		"long values":   {"entry": "e1", "price": long, "deposit": long, "rate": long, "term": long},
		"high figures":  {"entry": "e1", "deposit": "999", "rate": "99", "term": "999"},
	} {
		res, err := serve(payRequest(http.MethodGet, query))
		if err != nil || res.Status != http.StatusOK || !strings.Contains(res.Body, "a month") {
			t.Errorf("%s: %d %v", name, res.Status, err)
		}
		if strings.Contains(res.Body, long) {
			t.Errorf("%s echoes the raw query", name)
		}
	}
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "e1", "deposit": "999", "rate": "99", "term": "999"}))
	if !strings.Contains(res.Body, "deposit 95 %") || !strings.Contains(res.Body, "rate 25 %") || !strings.Contains(res.Body, "50 years") {
		t.Errorf("clamp: %s", res.Body)
	}
	for name, query := range map[string]map[string]string{
		"nothing":           {},
		"unknown, no price": {"entry": "zzz"},
		"zero price":        {"entry": "zzz", "price": "0"},
		"junk price":        {"price": "1e9"},
		"huge price":        {"price": "9999999999999"},
	} {
		res, err := serve(payRequest(http.MethodGet, query))
		if err != nil || res.Status != http.StatusBadRequest || res.Body != "Enter a price." {
			t.Errorf("%s: %d %q %v", name, res.Status, res.Body, err)
		}
	}
	assertNoWrites(t, h)
}

func TestPaymentRouteUnknownEntryWithPrice(t *testing.T) {
	payHost(t)
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "zzz", "price": "200000", "deposit": "0", "rate": "0", "term": "25"}))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "<strong>£667</strong>") || strings.Contains(res.Body, "<a href") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestPaymentRouteEscapes(t *testing.T) {
	payHost(t)
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "<script>", "price": "200000"}))
	if res.Status != http.StatusOK || strings.Contains(strings.ToLower(res.Body), "<script") || strings.Contains(res.Body, "&lt;script") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestPaymentRouteFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "e1", "price": "200000"}))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "a month") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
	if res, _ = serve(payRequest(http.MethodGet, map[string]string{"entry": "e1"})); res.Status != http.StatusBadRequest {
		t.Errorf("no price on a host error: %d", res.Status)
	}
}

// An entry on request never has its price printed: neither the stored one nor
// a figure typed into the query.
func TestPaymentRouteOnRequest(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if hasArg(c.args, "e1") {
			return payRowQualifierJSON("42500000", "on_request"), nil
		}
		return "null", nil
	}
	for _, query := range []map[string]string{
		{"entry": "e1"},
		{"entry": "e1", "price": "425000", "deposit": "10", "rate": "5", "term": "25"},
	} {
		res, _ := serve(payRequest(http.MethodGet, query))
		if res.Status != http.StatusBadRequest || res.Body != "No price is published for this entry." {
			t.Errorf("%v: %d %q", query, res.Status, res.Body)
		}
		if strings.Contains(res.Body, "425") {
			t.Errorf("price printed: %s", res.Body)
		}
	}
}

func TestPaymentRouteSettingsFailure(t *testing.T) {
	h := payHost(t)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "e1", "price": "425000"}))
	if res.Status != http.StatusServiceUnavailable || !strings.HasPrefix(res.Headers["Content-Type"], "text/plain") || strings.Contains(res.Body, "<") {
		t.Errorf("%d %v %q", res.Status, res.Headers, res.Body)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d db calls without settings", n)
	}
}
