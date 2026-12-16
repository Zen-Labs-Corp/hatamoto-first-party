package main

import (
	"net/url"
	"testing"
)

func TestPostmarkLookupFound(t *testing.T) {
	h, f, p := tplSetup(t)
	f.accept("abc", "a@example.com")
	h.reqs = nil
	r := p.lookup("abc", "a@example.com", testBudget(t))
	if !r.Found || r.MessageID != "pm-abc" || r.Err != "" {
		t.Fatalf("result %+v", r)
	}
	if len(h.reqs) != 1 {
		t.Fatalf("requests %d", len(h.reqs))
	}
	req := h.reqs[0]
	u, _ := url.Parse(req.URL)
	q := u.Query()
	if req.Method != "GET" || u.Path != "/messages/outbound" ||
		q.Get("messagestream") != "broadcast" || q.Get("metadata_hm_send") != "abc" ||
		q.Get("recipient") != "a@example.com" || q.Get("count") != "50" ||
		req.Headers["X-Postmark-Server-Token"] != p.s.PostmarkToken || p.s.PostmarkToken == "" {
		t.Fatalf("request %+v", req)
	}
}

func TestPostmarkLookupMissing(t *testing.T) {
	_, _, p := tplSetup(t)
	if r := p.lookup("nope", "a@example.com", testBudget(t)); r.Found || r.Err != "" {
		t.Fatalf("result %+v", r)
	}
}

func TestPostmarkLookupUsesConfiguredStream(t *testing.T) {
	h, _, p := tplSetup(t)
	p.s.PostmarkStream = "outbound"
	p.lookup("abc", "a@example.com", testBudget(t))
	if u, _ := url.Parse(h.reqs[0].URL); u.Query().Get("messagestream") != "outbound" {
		t.Fatalf("url %s", h.reqs[0].URL)
	}
}

func TestPostmarkLookupIgnoresOtherCodes(t *testing.T) {
	h, _, p := tplSetup(t)
	h.answer = func(fetchReq) fetchResp {
		return fetchResp{Status: 200, Body: `{"TotalCount":1,"Messages":[{"MessageID":"x","Metadata":{"hm_send":"other"}}]}`}
	}
	if r := p.lookup("abc", "a@example.com", testBudget(t)); r.Found || r.Err != "" {
		t.Fatalf("result %+v", r)
	}
}

func TestPostmarkLookupWithoutMetadataIsInconclusive(t *testing.T) {
	h, _, p := tplSetup(t)
	h.answer = func(fetchReq) fetchResp {
		return fetchResp{Status: 200, Body: `{"TotalCount":1,"Messages":[{"MessageID":"x"}]}`}
	}
	if r := p.lookup("abc", "a@example.com", testBudget(t)); r.Found || r.Err != "no_metadata" {
		t.Fatalf("result %+v", r)
	}
}

func TestPostmarkLookupErrors(t *testing.T) {
	cases := []struct {
		name string
		resp fetchResp
		want string
	}{
		{"401", fetchResp{Status: 401, Body: "{}"}, "http_401"},
		{"503", fetchResp{Status: 503, Body: "{}"}, "http_503"},
		{"429", fetchResp{Status: 429, Body: "{}"}, "rate_limited"},
		{"host", fetchResp{Code: "timeout"}, "timeout"},
		{"unreadable", fetchResp{Status: 200, Body: "<html>"}, "unreadable"},
	}
	for _, c := range cases {
		h, _, p := tplSetup(t)
		h.answer = func(fetchReq) fetchResp { return c.resp }
		if r := p.lookup("abc", "a@example.com", testBudget(t)); r.Found || r.Err != c.want {
			t.Fatalf("%s: result %+v", c.name, r)
		}
	}
}

func TestPostmarkLookupBudgetSpent(t *testing.T) {
	_, _, p := tplSetup(t)
	b := testBudget(t)
	b.end = now()
	if r := p.lookup("abc", "a@example.com", b); r.Found || r.Err != budgetCode {
		t.Fatalf("result %+v", r)
	}
}

func TestPostmarkLookupTruncatedIsInconclusive(t *testing.T) {
	h, _, p := tplSetup(t)
	h.answer = func(fetchReq) fetchResp {
		return fetchResp{Status: 200, Body: `{"TotalCount":120,"Messages":[{"MessageID":"x","Metadata":{"hm_send":"other"}}]}`}
	}
	if r := p.lookup("abc", "a@example.com", testBudget(t)); r.Found || r.Err != "truncated" {
		t.Fatalf("result %+v", r)
	}
}
