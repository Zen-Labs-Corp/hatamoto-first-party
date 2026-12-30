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
	t           *testing.T
	settings    string
	used        string // reply to the token-used statement
	consume     string // reply to the form-token statement
	mails       string // reply to the mails-per-hour count
	recent      string // reply to the proposals-per-hour count
	insert      string
	editable    string
	update      string
	withdraw    string
	answerRes   string // reply to the answer statement
	answerState string // reply to the answered check
	answerArgs  []any
	dbErr       error
	insertErr   error // failure of the insert statement alone
	writes      []string
	tokenOps    []string // form-token spends and refunds
}

func newRouteHost(t *testing.T) *routeHost {
	t.Helper()
	keyCache = testKey
	t.Cleanup(func() { keyCache = nil })
	h := &routeHost{t: t, settings: routeSettings, used: "false", consume: "true", mails: "0", recent: "0", insert: `{"id":7,"slot":1}`,
		editable: `{"id":7,"email":"ada@example.org"}`, update: "true", withdraw: "true", answerRes: "true", answerState: "false"}
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return jsonInto(h.settings, out)
		case "entities.get":
			return errors.New("not found")
		case "db.exec":
			h.tokenOps = append(h.tokenOps, "release")
			return nil
		case "db.query":
			q := args.(map[string]any)["sql"].(string)
			if h.dbErr != nil {
				return h.dbErr
			}
			switch {
			case strings.Contains(q, "INTO meta"):
				h.tokenOps = append(h.tokenOps, "consume")
				return fakeCell(out, h.consume)
			case strings.Contains(q, "FROM meta"):
				return fakeCell(out, h.used)
			case strings.Contains(q, "FROM outbox o"):
				return fakeCell(out, h.mails)
			case strings.HasPrefix(q, "SELECT to_jsonb(count(*)) FROM proposals WHERE created_at"):
				return fakeCell(out, h.recent)
			case strings.Contains(q, "SET used_at"):
				h.writes = append(h.writes, "answer")
				h.answerArgs = args.(map[string]any)["args"].([]any)
				return fakeCell(out, h.answerRes)
			case strings.Contains(q, "d.answer IS NOT NULL"):
				return fakeCell(out, h.answerState)
			case strings.Contains(q, "to_jsonb(r)"):
				return fakeCell(out, h.editable)
			case strings.Contains(q, "generate_series"):
				h.writes = append(h.writes, "insert")
				if h.insertErr != nil {
					return h.insertErr
				}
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
		name string
		body func() string
		loc  string
	}{
		{"honeypot", func() string { return postBody(map[string]string{"website": "x"}, tokenIssuedAgo(time.Minute)) }, "sent"},
		{"forged token", func() string { return postBody(nil, "1.deadbeef") }, "sent"},
		{"no token", func() string { return postBody(nil, "") }, "sent"},
		{"too young", func() string { return postBody(nil, tokenIssuedAgo(2*time.Second)) }, "early"},
		{"stale", func() string { return postBody(nil, tokenIssuedAgo(25*time.Hour)) }, "expired"},
	} {
		h := newRouteHost(t)
		wantLocation(t, answer(t, post("/cfp", c.body(), nil)), "/call-for-proposals?cfp="+c.loc)
		if len(h.writes) != 0 {
			t.Errorf("%s: writes = %v", c.name, h.writes)
		}
	}
}

// A signed token younger than the minimum age answers "early" on every public
// post, stores nothing and is not spent.
func TestCFPEarlyPostAnswersEarly(t *testing.T) {
	inCall(t)
	young := tokenIssuedAgo(2 * time.Second)
	for _, c := range []struct{ pattern, body, loc string }{
		{"/cfp/edit", editBody(map[string]string{"ft": young}), "/cfp-edit?cfp=early&token=" + routeToken},
		{"/cfp/withdraw", editBody(map[string]string{"ft": young}), "/cfp-edit?cfp=early&token=" + routeToken},
	} {
		h := newRouteHost(t)
		wantLocation(t, answer(t, post(c.pattern, c.body, nil)), c.loc)
		if len(h.writes)+len(h.tokenOps) != 0 {
			t.Errorf("%s: writes %v, token %v", c.pattern, h.writes, h.tokenOps)
		}
	}
}

// A token a post already used answers "expired", never the fake "sent", on
// every public post.
func TestCFPUsedTokenAnswersExpired(t *testing.T) {
	inCall(t)
	for _, c := range []struct{ pattern, body, loc string }{
		{"/cfp", postBody(nil, tokenIssuedAgo(time.Minute)), "/call-for-proposals?cfp=expired"},
		{"/cfp/edit", editBody(nil), "/cfp-edit?cfp=expired&token=" + routeToken},
		{"/cfp/withdraw", editBody(nil), "/cfp-edit?cfp=expired&token=" + routeToken},
	} {
		h := newRouteHost(t)
		h.used = "true"
		wantLocation(t, answer(t, post(c.pattern, c.body, nil)), c.loc)
		if len(h.writes)+len(h.tokenOps) != 0 {
			t.Errorf("%s: writes %v, token %v", c.pattern, h.writes, h.tokenOps)
		}
	}
}

// Two posts racing for one token: the loser of the spend stores nothing.
func TestCFPLostSpendStoresNothing(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	h.consume = "false"
	wantLocation(t, answer(t, post("/cfp", postBody(nil, tokenIssuedAgo(time.Minute)), nil)), "/call-for-proposals?cfp=expired")
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

// A rejected post leaves the token unspent, so the corrected form goes through
// with the same token; a write that fails after the spend gives it back.
func TestCFPRejectedPostKeepsToken(t *testing.T) {
	inCall(t)
	ft := tokenIssuedAgo(time.Minute)
	for name, setup := range map[string]func(*routeHost){
		"invalid": nil,
		"busy":    func(h *routeHost) { h.mails = "5" },
	} {
		h := newRouteHost(t)
		if setup != nil {
			setup(h)
		}
		extra := map[string]string{}
		if name == "invalid" {
			extra["title"] = ""
		}
		answer(t, post("/cfp", postBody(extra, ft), nil))
		if len(h.tokenOps) != 0 {
			t.Errorf("%s: token ops = %v, want none", name, h.tokenOps)
		}
	}
	h := newRouteHost(t)
	h.insert = `{"id":0,"slot":null}`
	wantLocation(t, answer(t, post("/cfp", postBody(nil, ft), nil)), "/call-for-proposals?cfp=limit")
	if got := strings.Join(h.tokenOps, ","); got != "consume,release" {
		t.Errorf("token ops after a limit = %q", got)
	}
	h = newRouteHost(t)
	h.insertErr = errors.New("context deadline exceeded")
	wantLocation(t, answer(t, post("/cfp", postBody(nil, ft), nil)), "/call-for-proposals?cfp=error")
	if got := strings.Join(h.tokenOps, ","); got != "consume" {
		t.Errorf("token ops after a generic insert error = %q, want the token kept spent", got)
	}
	h = newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp", postBody(nil, ft), nil)), "/call-for-proposals?cfp=sent")
	if got := strings.Join(h.tokenOps, ","); got != "consume" {
		t.Errorf("token ops after a store = %q", got)
	}
}

// The site takes at most cfpNewPerHour new proposals an hour; a refused post
// stores nothing and keeps the form token. Edits are not capped.
func TestCFPNewSiteCap(t *testing.T) {
	inCall(t)
	ft := tokenIssuedAgo(time.Minute)
	h := newRouteHost(t)
	h.recent = "30"
	wantLocation(t, answer(t, post("/cfp", postBody(nil, ft), nil)), "/call-for-proposals?cfp=full")
	if len(h.writes) != 0 || len(h.tokenOps) != 0 {
		t.Errorf("a refused post wrote %v, token ops %v", h.writes, h.tokenOps)
	}
	h = newRouteHost(t)
	h.recent = "29"
	wantLocation(t, answer(t, post("/cfp", postBody(nil, ft), nil)), "/call-for-proposals?cfp=sent")
	h = newRouteHost(t)
	h.recent = "30"
	wantLocation(t, answer(t, post("/cfp/edit", editBody(nil), nil)), "/cfp-edit?cfp=saved&token="+routeToken)
	h = newRouteHost(t)
	h.dbErr = errors.New("pq: secret detail")
	res := answer(t, post("/cfp", postBody(nil, ft), nil))
	wantLocation(t, res, "/call-for-proposals?cfp=error")
}

// A failed post names the invalid fields from the fixed list in the redirect,
// never what the visitor typed.
func TestCFPInvalidNamesFields(t *testing.T) {
	inCall(t)
	ft := tokenIssuedAgo(time.Minute)
	newRouteHost(t)
	res := answer(t, post("/cfp", postBody(map[string]string{"title": "", "email": "typed-secret"}, ft), nil))
	wantLocation(t, res, "/call-for-proposals?cfp=invalid&f=title%2Cemail")
	if strings.Contains(res.Headers["Location"], "secret") {
		t.Error("typed text in the redirect")
	}
	newRouteHost(t)
	res = answer(t, post("/cfp/edit", editBody(map[string]string{"title": "", "bio": strings.Repeat("x", maxBio+1)}), nil))
	wantLocation(t, res, "/cfp-edit?cfp=invalid&f=title%2Cbio&token="+routeToken)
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
		{"invalid", nil, map[string]string{"title": ""}, "invalid&f=title"},
		{"busy by rate", func(h *routeHost) { h.mails = "5" }, nil, "busy"},
		{"just under the rate", func(h *routeHost) { h.mails = "4" }, nil, "sent"},
		{"limit", func(h *routeHost) { h.insert = `{"id":0,"slot":null}` }, nil, "limit"},
		{"full at the insert", func(h *routeHost) { h.insert = `{"id":0,"slot":1,"full":true}` }, nil, "full"},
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
	wantLocation(t, answer(t, post("/cfp/edit", editBody(map[string]string{"title": ""}), nil)), "/cfp-edit?cfp=invalid&f=title&token="+routeToken)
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
