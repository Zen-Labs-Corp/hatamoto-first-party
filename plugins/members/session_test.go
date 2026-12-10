package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func wantSessionHeaders(t *testing.T, res sdk.HTTPResponse, status int) {
	t.Helper()
	if res.Status != status || res.Headers["Cache-Control"] != "private, no-store" || len(res.SetCookies) != 0 {
		t.Fatalf("%d %v %v", res.Status, res.Headers, res.SetCookies)
	}
}

func TestSessionEndpointAnonymous(t *testing.T) {
	h, _ := site(t)
	res := do(sdkGet("/session", nil))
	wantSessionHeaders(t, res, 200)
	if res.Body != `{"signed_in":false}` || !strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		t.Fatalf("%q %v", res.Body, res.Headers)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("an empty cookie made %d db calls", n)
	}
	res = do(sdkGet("/session", map[string]string{"s": "nope"}))
	wantSessionHeaders(t, res, 200)
	if res.Body != `{"signed_in":false}` {
		t.Fatalf("bogus cookie: %q", res.Body)
	}
}

func TestSessionEndpointSignedIn(t *testing.T) {
	_, m, cookies := accountSetup(t)
	m.member(1).Name = "Ada"
	res := do(sdkGet("/session", cookies))
	wantSessionHeaders(t, res, 200)
	if res.Body != `{"account_url":"/account","name":"Ada","saved":3,"signed_in":true,"signout_url":"/account"}` {
		t.Fatalf("%s", res.Body)
	}
	m.member(1).Name = ""
	res = do(sdkGet("/session", cookies))
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.Body), &doc); err != nil || doc["name"] != "" || doc["signed_in"] != true {
		t.Fatalf("%s %v", res.Body, err)
	}
}

func TestSessionEndpointNoSecrets(t *testing.T) {
	_, m, cookies := accountSetup(t)
	res := do(sdkGet("/session", cookies))
	for _, bad := range []string{"ada@example.com", m.sessions[0].CSRF, m.sessions[0].Hash, "member_id", "csrf", "email"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("body holds %q", bad)
		}
	}
}

func TestSessionEndpointInactive(t *testing.T) {
	_, m, cookies := accountSetup(t)
	m.member(1).Status = "unsubscribed"
	res := do(sdkGet("/session", cookies))
	wantSessionHeaders(t, res, 200)
	if res.Body != `{"signed_in":false}` {
		t.Fatalf("%s", res.Body)
	}
}

func TestSessionEndpointError(t *testing.T) {
	h, _, cookies := accountSetup(t)
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: "internal", Message: "pq: secret host text"}
	res := do(sdkGet("/session", cookies))
	wantSessionHeaders(t, res, 503)
	if strings.Contains(res.Body, "secret") || strings.Contains(res.Body, "pq") {
		t.Fatalf("body leaks: %q", res.Body)
	}
}

func TestSessionEndpointHead(t *testing.T) {
	_, _, cookies := accountSetup(t)
	req := sdkGet("/session", cookies)
	req.Method = "HEAD"
	res := do(req)
	wantSessionHeaders(t, res, 200)
	if !strings.Contains(res.Body, `"signed_in":true`) {
		t.Fatalf("%s", res.Body)
	}
}
