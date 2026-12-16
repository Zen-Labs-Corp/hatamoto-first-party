package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestClaimCodeMalformedIsNotATry(t *testing.T) {
	h, _, key := claimUnitHost(t, map[string]any{"public_email": "hello@shop.example.org"})
	cookies := map[string]string{"sid": testSID}
	for _, code := range []string{"", "12345", "1234567", "abcdef", "12 456", "１２３４５６"} {
		f := claimForm(t, key, "p1", url.Values{"code": {code}})
		r := serveClaimCode(contributorFormReq("/c/claim/code", f, cookies))
		if _, v := viewOf(t, key, location(t, r)); v.M != "bad_code" {
			t.Errorf("code %q answered %+v", code, v)
		}
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "lst_claims") || strings.Contains(c.sql, "lst_claim_codes") {
			t.Errorf("a malformed code reached the claims: %.60s", c.sql)
		}
	}
}

func TestClaimCodeNeedsSessionAndCSRF(t *testing.T) {
	h, _, key := claimUnitHost(t, map[string]any{})
	f := claimForm(t, key, "p1", url.Values{"code": {"123456"}})
	f.Set("c", "bad")
	if r := serveClaimCode(contributorFormReq("/c/claim/code", f, map[string]string{"sid": testSID})); r.Status != 400 {
		t.Errorf("bad csrf: status %d", r.Status)
	}
	h.answer = func(call) (string, error) { return "null", nil }
	r := serveClaimCode(contributorFormReq("/c/claim/code", claimForm(t, key, "p1", url.Values{"code": {"123456"}}), map[string]string{"sid": testSID}))
	if _, v := viewOf(t, key, location(t, r)); v.M != "signed_out" {
		t.Errorf("no session answered %+v", v)
	}
}

func TestClaimCodeSQLPassesTheHostGuard(t *testing.T) {
	for _, q := range []string{codeTrySQL, codeLockedSQL, codeHashSQL} {
		assertGuardWords(t, q)
	}
}

func TestClaimCodeRouteIsDispatched(t *testing.T) {
	if _, ok := serveContributors(sdk.HTTPRequest{Method: "GET", Pattern: "/c/claim/code"}); ok {
		t.Error("GET /c/claim/code is routed")
	}
	if _, ok := serveContributors(sdk.HTTPRequest{Method: "POST", Pattern: "/c/claim/code", Body: "%zz"}); !ok {
		t.Error("POST /c/claim/code is not routed")
	}
}
