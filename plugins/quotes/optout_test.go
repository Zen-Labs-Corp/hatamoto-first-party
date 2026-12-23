package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func optOutRequest(method, tok string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: method, Pattern: "/optout", Query: map[string][]string{}}
	if tok != "" {
		r.Query["t"] = []string{tok}
	}
	return r
}

func TestServeOptOut(t *testing.T) {
	h := newFakeHost(t)
	tok := newToken()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := optOutRequest(method, tok)
		if method == http.MethodPost {
			r.Body = "List-Unsubscribe=One-Click"
		}
		resp, ok := servePublic(r)
		if !ok || resp.Status != 200 || !strings.Contains(resp.Body, optOutDone) {
			t.Fatalf("%s: %v %+v", method, ok, resp)
		}
		if resp.Headers["Content-Type"] != "text/html; charset=utf-8" || resp.Headers["Cache-Control"] != "no-store" || resp.Headers["Location"] != "" {
			t.Errorf("headers = %v", resp.Headers)
		}
	}
	calls := h.dbCalls()
	if len(calls) != 2 || calls[0].sql != optOutSQL || calls[0].args[0] != hashToken(tok) {
		t.Fatalf("calls = %+v", calls)
	}
	for _, c := range calls {
		for _, a := range c.args {
			if a == tok {
				t.Error("the raw token reached the database")
			}
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, tok) {
			t.Error("token logged")
		}
	}
}

func TestServeOptOutRefusals(t *testing.T) {
	h := newFakeHost(t)
	for _, bad := range []string{"", "x", strings.Repeat("a", 44), strings.Repeat("a", 42) + "!"} {
		if resp := serveOptOut(optOutRequest("GET", bad)); resp.Status != 404 || !strings.Contains(resp.Body, optOutBad) {
			t.Errorf("%q: %+v", bad, resp)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a malformed token reached the database: %+v", h.dbCalls())
	}
	h.affected = func(call) int64 { return 0 }
	if resp := serveOptOut(optOutRequest("GET", newToken())); resp.Status != 404 {
		t.Errorf("unknown token: %+v", resp)
	}
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if resp := serveOptOut(optOutRequest("GET", newToken())); resp.Status != 503 {
		t.Errorf("db error: %+v", resp)
	}
}

func TestOptOutHeaderURLActsOnPostOnly(t *testing.T) {
	h := newFakeHost(t)
	tok := newToken()
	r := optOutRequest(http.MethodGet, tok)
	r.Query["h"] = []string{optOutHeaderMark}
	resp, _ := servePublic(r)
	if resp.Status != 200 || !strings.Contains(resp.Body, optOutUseMail) || len(h.dbCalls()) != 0 {
		t.Fatalf("GET with h=1: %+v, db calls %d", resp, len(h.dbCalls()))
	}
	r.Method = http.MethodPost
	resp, _ = servePublic(r)
	if resp.Status != 200 || !strings.Contains(resp.Body, optOutDone) || len(h.dbCalls()) != 1 {
		t.Fatalf("POST with h=1: %+v, db calls %d", resp, len(h.dbCalls()))
	}
}
