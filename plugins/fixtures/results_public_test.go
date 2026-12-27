package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var writeSQL = regexp.MustCompile(`(?i)^\s*(INSERT|UPDATE|DELETE)\s|\(\s*(INSERT|UPDATE|DELETE)\s`)

// linkHost is a fake host for the public result routes: a key in kv, one
// token row (match 5, side 10, home), and a record of every write.
type linkHost struct {
	t        *testing.T
	key      []byte
	goodHash string
	stored   bool // what the link statement answers
	taken    bool // a result exists once the link statement ran
	writes   []string
	args     []any // arguments of the latest db call
	noPage   bool  // the site has no /results page
	path     any   // the "path" argument of the latest call
}

func newLinkHost(t *testing.T) (*linkHost, string) {
	t.Helper()
	h := &linkHost{t: t, key: []byte("0123456789abcdef0123456789abcdef"), stored: true}
	oldKey := cachedKey
	cachedKey = h.key
	t.Cleanup(func() { cachedKey = oldKey })
	tok := signResult(h.key, 5, 10, time.Now().Add(48*time.Hour))
	h.goodHash = tokenHash(tok)
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		raw, _ := json.Marshal(args)
		m := map[string]any{}
		_ = json.Unmarshal(raw, &m)
		sql, _ := m["sql"].(string)
		h.args, _ = m["args"].([]any)
		h.path = m["path"]
		return h.reply(fn, sql, out)
	}
	return h, tok
}

func (h *linkHost) reply(fn, sql string, out any) error {
	switch fn {
	case sdk.FnSettingsGet:
		return json.Unmarshal([]byte(`{}`), out)
	case sdk.FnSiteInfo:
		return &sdk.HostError{Code: sdk.ErrUnavailable}
	case sdk.FnEntitiesGet:
		if h.path != nil && h.noPage {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return json.Unmarshal([]byte(`{"url":"https://club.example/matches/x"}`), out)
	case sdk.FnDBQuery, sdk.FnDBExec:
		if writeSQL.MatchString(sql) {
			h.writes = append(h.writes, sql)
		}
		cell := `null`
		switch {
		case strings.Contains(sql, "'stored'"):
			cell = `{"stored":` + map[bool]string{true: "true", false: "false"}[h.stored] + `}`
			h.taken = true
		case strings.Contains(sql, "FROM fx_result_tokens t JOIN"):
			cell = h.linkCell()
		}
		rows := [][]json.RawMessage{{json.RawMessage(cell)}}
		if cell == "null" {
			rows = nil
		}
		b, _ := json.Marshal(map[string]any{"rows": rows})
		return json.Unmarshal(b, out)
	}
	return nil
}

// linkCell answers only for the one good token row (hash, match and side are
// the arguments of the last call).
func (h *linkHost) linkCell() string {
	last := h.args
	if len(last) != 3 || last[0] != h.goodHash || last[1] != float64(5) || last[2] != float64(10) {
		return "null"
	}
	result := `null`
	if h.taken {
		result = `{"home_score":3,"away_score":1,"score_text":null,"outcome":"home","report_line":null}`
	}
	return `{"match_id":5,"side_id":10,"entity_id":"e1","home":"Home FC","away":"Away Town","home_side_id":10,"away_side_id":11,` +
		`"manager_name":"Sam","kickoff":"2026-12-13T14:00:00Z","state":"scheduled","has_result":` +
		map[bool]string{true: "true", false: "false"}[h.taken] + `,"result":` + result + `}`
}

func formReq(tok, body string) sdk.HTTPRequest {
	return sdk.HTTPRequest{
		Method: "POST", Pattern: "/r/{token}", PathValues: map[string]string{"token": tok},
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}, Body: body,
	}
}

func getReq(tok string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: "/r/{token}", PathValues: map[string]string{"token": tok}}
}

func alter(tok string, part int, f func(string) string) string {
	p := strings.Split(tok, ".")
	p[part] = f(p[part])
	return strings.Join(p, ".")
}

func TestResultTokenRouteRefusesAndWritesNothing(t *testing.T) {
	h, tok := newLinkHost(t)
	flip := func(s string) string {
		if s[0] == 'A' {
			return "B" + s[1:]
		}
		return "A" + s[1:]
	}
	expired := signResult(h.key, 5, 10, time.Now().Add(-time.Hour))
	otherMatch := signResult(h.key, 6, 10, time.Now().Add(time.Hour)) // valid signature, no such token row
	for name, bad := range map[string]string{
		"altered mac": alter(tok, 3, flip), "altered match": alter(tok, 0, func(string) string { return "6" }),
		"expired": expired, "other match": otherMatch, "garbage": "nope",
	} {
		for _, req := range []sdk.HTTPRequest{getReq(bad), formReq(bad, "home=1&away=0&ft=x")} {
			if resp := serveOrFail(t, req); resp.Status != 403 {
				t.Errorf("%s %s: status %d, want 403", name, req.Method, resp.Status)
			}
		}
	}
	if len(h.writes) != 0 {
		t.Fatalf("writes on refused links: %v", h.writes)
	}
}

func serveOrFail(t *testing.T, r sdk.HTTPRequest) sdk.HTTPResponse {
	t.Helper()
	resp, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestResultPostChecks(t *testing.T) {
	h, tok := newLinkHost(t)
	ft := formToken(h.key, tok)
	good := "home=1&away=0&ft=" + url.QueryEscape(ft)
	with := func(f func(*sdk.HTTPRequest)) sdk.HTTPRequest {
		r := formReq(tok, good)
		f(&r)
		return r
	}
	for name, c := range map[string]struct {
		req  sdk.HTTPRequest
		want int
	}{
		"content type": {with(func(r *sdk.HTTPRequest) { r.Headers["content-type"] = "application/json" }), 415},
		"base64":       {with(func(r *sdk.HTTPRequest) { r.BodyB64 = "AAAA"; r.Body = "" }), 400},
		"too big":      {with(func(r *sdk.HTTPRequest) { r.Body = good + "&report=" + strings.Repeat("a", 8<<10) }), 413},
		"origin":       {with(func(r *sdk.HTTPRequest) { r.Headers["origin"] = "https://evil.example" }), 403},
		"bad ft":       {formReq(tok, "home=1&away=0&ft=nope"), 403},
		"no ft":        {formReq(tok, "home=1&away=0"), 403},
	} {
		if resp := serveOrFail(t, c.req); resp.Status != c.want {
			t.Errorf("%s: status %d, want %d", name, resp.Status, c.want)
		}
	}
	if len(h.writes) != 0 {
		t.Fatalf("writes on refused posts: %v", h.writes)
	}
}

func TestResultPostStoresAndRedirects(t *testing.T) {
	h, tok := newLinkHost(t)
	body := "home=2&away=1&ft=" + url.QueryEscape(formToken(h.key, tok))
	req := formReq(tok, body)
	req.Headers["origin"] = "https://club.example"
	resp := serveOrFail(t, req)
	if resp.Status != 303 || resp.Headers["Location"] != pageLoc(tok, "sent") || resp.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("status %d headers %v", resp.Status, resp.Headers)
	}
	if len(h.writes) == 0 || !strings.Contains(h.writes[0], "OVERRIDING SYSTEM VALUE") {
		t.Fatalf("writes %v", h.writes)
	}
}

// pageLoc is where a post to the site page sends the visitor.
func pageLoc(tok, step string) string {
	q := url.Values{"t": {tok}}
	if step != "" {
		q.Set("step", step)
	}
	return "/results?" + q.Encode()
}

func TestResultPostStoresAndRedirectsStandalone(t *testing.T) {
	h, tok := newLinkHost(t)
	h.noPage = true
	req := formReq(tok, "home=2&away=1&ft="+url.QueryEscape(formToken(h.key, tok)))
	resp := serveOrFail(t, req)
	if resp.Status != 303 || resp.Headers["Location"] != "/p/fixtures/r/"+tok+"?sent=1" {
		t.Fatalf("status %d headers %v", resp.Status, resp.Headers)
	}
}

func TestResultPostOriginNullRefused(t *testing.T) {
	h, tok := newLinkHost(t)
	for _, noPage := range []bool{false, true} {
		h.noPage = noPage
		req := formReq(tok, "home=2&away=1&ft="+url.QueryEscape(formToken(h.key, tok)))
		req.Headers["origin"] = "null"
		if resp := serveOrFail(t, req); resp.Status != 403 || resp.Headers["Location"] != "" {
			t.Fatalf("noPage=%v: status %d headers %v", noPage, resp.Status, resp.Headers)
		}
	}
	if len(h.writes) != 0 {
		t.Fatalf("writes %v", h.writes)
	}
}

func TestResultGetRedirectsToThePage(t *testing.T) {
	h, tok := newLinkHost(t)
	resp := serveOrFail(t, getReq(tok))
	if resp.Status != 303 || resp.Headers["Location"] != pageLoc(tok, "") || resp.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("status %d headers %v", resp.Status, resp.Headers)
	}
	req := getReq(tok)
	req.Query = map[string][]string{"sent": {"1"}}
	if resp := serveOrFail(t, req); resp.Headers["Location"] != pageLoc(tok, "sent") {
		t.Fatalf("sent: %v", resp.Headers)
	}
	h.noPage = true
	if resp := serveOrFail(t, getReq(tok)); resp.Status != 200 || !strings.Contains(resp.Body, "Send result") {
		t.Fatalf("standalone: status %d", resp.Status)
	}
	bad := serveOrFail(t, getReq("nope"))
	if bad.Status != 403 || bad.Headers["Location"] != "" {
		t.Fatalf("refused link: %d %v", bad.Status, bad.Headers)
	}
}

func TestResultPostOffReportSteps(t *testing.T) {
	h, tok := newLinkHost(t)
	body := "off=1&reason=Pitch+waterlogged&ft=" + url.QueryEscape(formToken(h.key, tok))
	if resp := serveOrFail(t, formReq(tok, body)); resp.Headers["Location"] != pageLoc(tok, "sent") {
		t.Fatalf("stored: %d %v", resp.Status, resp.Headers)
	}
	h.stored, h.taken = false, false
	if resp := serveOrFail(t, formReq(tok, body)); resp.Status != 303 || resp.Headers["Location"] != pageLoc(tok, "off-dup") {
		t.Fatalf("duplicate: %d %v", resp.Status, resp.Headers)
	}
	h.taken = false
	if resp := serveOrFail(t, formReq(tok, "off=1&ft="+url.QueryEscape(formToken(h.key, tok)))); resp.Headers["Location"] != pageLoc(tok, "reason") {
		t.Fatalf("no reason: %v", resp.Headers)
	}
}

func TestResultPostValidationSteps(t *testing.T) {
	h, tok := newLinkHost(t)
	ft := "&ft=" + url.QueryEscape(formToken(h.key, tok))
	for body, step := range map[string]string{
		"home=1000&away=1": "score", "home=1&away=1&outcome=x": "outcome", "home=2": "check", "home=1&away=0&score_text=%00": "check",
	} {
		if resp := serveOrFail(t, formReq(tok, body+ft)); resp.Status != 303 || resp.Headers["Location"] != pageLoc(tok, step) {
			t.Errorf("%s: %d %v, want step %s", body, resp.Status, resp.Headers, step)
		}
	}
	if len(h.writes) != 0 {
		t.Fatalf("writes %v", h.writes)
	}
}

func TestResultPostLostRace(t *testing.T) {
	h, tok := newLinkHost(t)
	h.stored = false
	if resp := serveOrFail(t, formReq(tok, "home=2&away=1&ft="+url.QueryEscape(formToken(h.key, tok)))); resp.Status != 303 || resp.Headers["Location"] != pageLoc(tok, "") {
		t.Fatalf("on the page: %d %v", resp.Status, resp.Headers)
	}
	h.noPage = true
	resp := serveOrFail(t, formReq(tok, "home=2&away=1&ft="+url.QueryEscape(formToken(h.key, tok))))
	if resp.Status != 409 || !strings.Contains(resp.Body, "already sent") || !strings.Contains(resp.Body, "3-1") {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
}

func TestResultPostValidationKeepsValues(t *testing.T) {
	h, tok := newLinkHost(t)
	h.noPage = true
	resp := serveOrFail(t, formReq(tok, "home=2&ft="+url.QueryEscape(formToken(h.key, tok))))
	if resp.Status != 400 || !strings.Contains(resp.Body, "Enter both scores") || !strings.Contains(resp.Body, `value="2"`) {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
	if len(h.writes) != 0 {
		t.Fatalf("writes %v", h.writes)
	}
}

func TestResultPageNoScriptAndViewport(t *testing.T) {
	h, tok := newLinkHost(t)
	h.noPage = true
	resp := serveOrFail(t, getReq(tok))
	if resp.Status != 200 || resp.Headers["Cache-Control"] != "no-store" || !strings.HasPrefix(resp.Headers["Content-Type"], "text/html") {
		t.Fatalf("status %d headers %v", resp.Status, resp.Headers)
	}
	for _, want := range []string{`<meta name="viewport" content="width=device-width, initial-scale=1">`, "Send result", "Home FC", "Away Town", "Hi Sam", "expires on"} {
		if !strings.Contains(resp.Body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(strings.ToLower(resp.Body), "<script") {
		t.Error("the page must not carry a script")
	}
}

func TestServePublicSkipsUserCheck(t *testing.T) {
	h, tok := newLinkHost(t)
	h.noPage = true
	req := getReq(tok)
	req.User = nil
	resp := serveOrFail(t, req)
	if resp.Status != 200 || strings.Contains(resp.Body, "Not allowed.") {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
	// admin routes still need a user
	admin := adminReq("GET", "/admin/status", "")
	if resp := serveOrFail(t, admin); resp.Status != 403 {
		t.Fatalf("admin route without user: %d", resp.Status)
	}
}
