package main

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const routeSettings = `{"time_zone":"Asia/Kolkata","cfp_opens_at":"2027-02-01T09:00","cfp_closes_at":"2027-03-14T23:59","cfp_per_email":3}`

var routeToken = strings.Repeat("ab", 32)

// routeHost fakes the host for the public CFP routes and records the writes.
type routeHost struct {
	t        *testing.T
	settings string
	consume  string // reply to the form-token statement
	mails    string // reply to the mails-per-hour count
	insert   string
	editable string
	update   string
	withdraw string
	dbErr    error
	writes   []string
}

func newRouteHost(t *testing.T) *routeHost {
	t.Helper()
	keyCache = testKey
	t.Cleanup(func() { keyCache = nil })
	h := &routeHost{t: t, settings: routeSettings, consume: "true", mails: "0", insert: `{"id":7,"slot":1}`,
		editable: `{"id":7,"email":"ada@example.org"}`, update: "true", withdraw: "true"}
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return jsonInto(h.settings, out)
		case "entities.get":
			return errors.New("not found")
		case "db.query":
			q := args.(map[string]any)["sql"].(string)
			if h.dbErr != nil {
				return h.dbErr
			}
			switch {
			case strings.Contains(q, "INTO meta"):
				return fakeCell(out, h.consume)
			case strings.Contains(q, "FROM outbox o"):
				return fakeCell(out, h.mails)
			case strings.Contains(q, "to_jsonb(r)"):
				return fakeCell(out, h.editable)
			case strings.Contains(q, "generate_series"):
				h.writes = append(h.writes, "insert")
				return fakeCell(out, h.insert)
			case strings.Contains(q, "UPDATE proposals SET title"):
				h.writes = append(h.writes, "update")
				return fakeCell(out, h.update)
			case strings.Contains(q, "status = 'withdrawn'"):
				h.writes = append(h.writes, "withdraw")
				return fakeCell(out, h.withdraw)
			}
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return h
}

func inCall(t *testing.T) { // 2027-02-10 12:00 local: the call is open
	t.Helper()
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
}

func postBody(extra map[string]string, ft string) string {
	v := url.Values{"title": {"T"}, "abstract": {"A"}, "name": {"Ada Example"}, "email": {"ada@example.org"}, "consent": {"1"}, "ft": {ft}}
	for k, x := range extra {
		v.Set(k, x)
	}
	return v.Encode()
}

func post(pattern, body string, headers map[string]string) sdk.HTTPRequest {
	r := formReq(body, headers)
	r.Path, r.Pattern = pattern, pattern
	return r
}

func answer(t *testing.T, r sdk.HTTPRequest) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("%s: Cache-Control = %q", r.Pattern, res.Headers["Cache-Control"])
	}
	return res
}

func wantLocation(t *testing.T, res sdk.HTTPResponse, loc string) {
	t.Helper()
	if res.Status != 303 || res.Headers["Location"] != loc {
		t.Errorf("answer = %d %q, want 303 %q", res.Status, res.Headers["Location"], loc)
	}
}

func TestCFPPostWindow(t *testing.T) {
	for _, c := range []struct {
		at, loc string
		writes  int
	}{
		{"2027-02-01T03:29:59Z", "/call-for-proposals?cfp=closed", 0},
		{"2027-02-01T03:30:00Z", "/call-for-proposals?cfp=sent", 1},
		{"2027-03-14T18:28:59Z", "/call-for-proposals?cfp=sent", 1},
		{"2027-03-14T18:29:00Z", "/call-for-proposals?cfp=closed", 0},
	} {
		h := newRouteHost(t)
		at, _ := time.Parse(time.RFC3339, c.at)
		fixedClock(t, at)
		res := answer(t, post("/cfp", postBody(nil, tokenIssuedAgo(time.Minute)), nil))
		wantLocation(t, res, c.loc)
		if len(h.writes) != c.writes {
			t.Errorf("at %s: writes = %v", c.at, h.writes)
		}
	}
}

func TestCFPPostNotOpenWhenUnset(t *testing.T) {
	h := newRouteHost(t)
	h.settings = `{}`
	inCall(t)
	wantLocation(t, answer(t, post("/cfp", postBody(nil, tokenIssuedAgo(time.Minute)), nil)), "/call-for-proposals?cfp=closed")
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

func TestCFPPostSilentRefusals(t *testing.T) {
	inCall(t)
	for _, c := range []struct {
		name    string
		body    func() string
		consume string
		loc     string
	}{
		{"honeypot", func() string { return postBody(map[string]string{"website": "x"}, tokenIssuedAgo(time.Minute)) }, "true", "sent"},
		{"forged token", func() string { return postBody(nil, "1.deadbeef") }, "true", "sent"},
		{"no token", func() string { return postBody(nil, "") }, "true", "sent"},
		{"too young", func() string { return postBody(nil, tokenIssuedAgo(2*time.Second)) }, "true", "sent"},
		{"reused", func() string { return postBody(nil, tokenIssuedAgo(time.Minute)) }, "false", "sent"},
		{"stale", func() string { return postBody(nil, tokenIssuedAgo(25*time.Hour)) }, "true", "expired"},
	} {
		h := newRouteHost(t)
		h.consume = c.consume
		wantLocation(t, answer(t, post("/cfp", c.body(), nil)), "/call-for-proposals?cfp="+c.loc)
		if len(h.writes) != 0 {
			t.Errorf("%s: writes = %v", c.name, h.writes)
		}
	}
}

func TestCFPPostOutcomes(t *testing.T) {
	inCall(t)
	ft := tokenIssuedAgo(time.Minute)
	for _, c := range []struct {
		name  string
		setup func(*routeHost)
		extra map[string]string
		loc   string
	}{
		{"invalid", nil, map[string]string{"title": ""}, "invalid"},
		{"busy by rate", func(h *routeHost) { h.mails = "5" }, nil, "busy"},
		{"just under the rate", func(h *routeHost) { h.mails = "4" }, nil, "sent"},
		{"limit", func(h *routeHost) { h.insert = `{"id":0,"slot":null}` }, nil, "limit"},
		{"busy by race", func(h *routeHost) { h.insert = `{"id":0,"slot":1}` }, nil, "busy"},
		{"host error", func(h *routeHost) { h.dbErr = errors.New("pq: secret detail") }, nil, "error"},
	} {
		h := newRouteHost(t)
		if c.setup != nil {
			c.setup(h)
		}
		res := answer(t, post("/cfp", postBody(c.extra, ft), nil))
		wantLocation(t, res, "/call-for-proposals?cfp="+c.loc)
		if strings.Contains(res.Headers["Location"]+res.Body, "secret") {
			t.Errorf("%s: host text leaks", c.name)
		}
	}
}

func TestCFPPostGuards(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	ft := tokenIssuedAgo(time.Minute)
	if res := answer(t, post("/cfp", postBody(nil, ft), map[string]string{"content-type": "application/json"})); res.Status != 415 {
		t.Errorf("content type: %d", res.Status)
	}
	h.settings = `{"site_url":"https://example.org"}`
	if res := answer(t, post("/cfp", postBody(nil, ft), map[string]string{"origin": "https://evil.example"})); res.Status != 403 {
		t.Errorf("origin: %d", res.Status)
	}
	h.settings = routeSettings
	h.dbErr = nil
	callSettingsFail := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "settings.get" {
			return errors.New("down")
		}
		return callSettingsFail(fn, args, out)
	}
	wantLocation(t, answer(t, post("/cfp", postBody(nil, ft), nil)), "/call-for-proposals?cfp=error")
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

func editBody(extra map[string]string) string {
	v := url.Values{"title": {"T2"}, "abstract": {"A"}, "name": {"Ada Example"}, "token": {routeToken}, "ft": {tokenIssuedAgo(time.Minute)}}
	for k, x := range extra {
		v.Set(k, x)
	}
	return v.Encode()
}

func TestCFPEdit(t *testing.T) {
	inCall(t)
	saved := "/cfp-edit?cfp=saved&token=" + routeToken
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/edit", editBody(nil), nil)), saved)
	if len(h.writes) != 1 || h.writes[0] != "update" {
		t.Errorf("writes = %v", h.writes)
	}

	h = newRouteHost(t)
	h.editable = "null"
	wantLocation(t, answer(t, post("/cfp/edit", editBody(nil), nil)), "/call-for-proposals?cfp=expired")

	h = newRouteHost(t)
	h.update = "false"
	wantLocation(t, answer(t, post("/cfp/edit", editBody(nil), nil)), "/call-for-proposals?cfp=expired")

	h = newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/edit", editBody(map[string]string{"token": "short"}), nil)), "/call-for-proposals?cfp=expired")

	h = newRouteHost(t)
	h.mails = "5"
	wantLocation(t, answer(t, post("/cfp/edit", editBody(nil), nil)), "/cfp-edit?cfp=busy&token="+routeToken)

	h = newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/edit", editBody(map[string]string{"title": ""}), nil)), "/cfp-edit?cfp=invalid&token="+routeToken)
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

func TestCFPEditAfterClose(t *testing.T) {
	h := newRouteHost(t)
	at, _ := time.Parse(time.RFC3339, "2027-03-14T18:29:00Z")
	fixedClock(t, at)
	wantLocation(t, answer(t, post("/cfp/edit", editBody(nil), nil)), "/cfp-edit?cfp=closed&token="+routeToken)
	wantLocation(t, answer(t, post("/cfp/withdraw", editBody(nil), nil)), "/cfp-edit?cfp=closed&token="+routeToken)
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

func TestCFPWithdraw(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/withdraw", editBody(nil), nil)), "/call-for-proposals?cfp=withdrawn")
	if len(h.writes) != 1 || h.writes[0] != "withdraw" {
		t.Errorf("writes = %v", h.writes)
	}
	h = newRouteHost(t)
	h.withdraw = "false"
	wantLocation(t, answer(t, post("/cfp/withdraw", editBody(nil), nil)), "/call-for-proposals?cfp=expired")
	h = newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/withdraw", editBody(map[string]string{"token": "x"}), nil)), "/call-for-proposals?cfp=expired")
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}
