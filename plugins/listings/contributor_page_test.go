package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func dashBlock(mode string) sdk.Block {
	c := map[string]any{}
	if mode != "" {
		c["mode"] = mode
	}
	return sdk.Block{ID: "d", Type: dashType, Content: c}
}

func dashCtx(t string, signedIn bool, b sdk.Block) sdk.PageContext {
	p := sdk.PageContext{Path: "/account", Query: map[string]string{}, Blocks: []sdk.Block{b}, Cookies: map[string]string{}}
	if t != "" {
		p.Query["t"] = t
	}
	if signedIn {
		p.Cookies["sid"] = testSID
	}
	return p
}

// dashHost answers a session (when in), the dashboard rows, the claim of the
// contributor on p1 and the entry p1 with the given attributes.
func dashHost(t *testing.T, in bool, rows, claim string, attrs map[string]any) (*fakeHost, []byte) {
	h := newFakeHost(t)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["id"] != "p1" {
			return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
		}
		return `{"id":"p1","schema_slug":"listing","name":"Entry One","status":"published","attributes":` + mustJSON(attrs) + `}`, nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "lst_sessions"):
			if in {
				return `{"id":7,"email":"jo@shop.example.org"}`, nil
			}
		case strings.Contains(c.sql, "jsonb_agg"):
			return rows, nil
		case strings.Contains(c.sql, "FROM lst_claims"):
			return claim, nil
		}
		return "null", nil
	}
	return h, key
}

func dashLst(t *testing.T, out sdk.PageContext) map[string]any {
	t.Helper()
	l, _ := out.Blocks[0].Content["lst"].(map[string]any)
	if l == nil {
		t.Fatalf("block not filled: %+v", out.Blocks[0])
	}
	return l
}

func TestDashboardSignedOutShowsSigninWithSignedBack(t *testing.T) {
	_, key := dashHost(t, false, "[]", "null", nil)
	out, _ := searchPage(dashCtx("", false, dashBlock("")))
	l := dashLst(t, out)
	if l["signin"] == nil || l["finish"] != nil || l["me"] != nil {
		t.Fatalf("lst = %v", l)
	}
	if b, ok := readBack(key, l["b"].(string)); !ok || b.P != "/account" {
		t.Errorf("b does not verify for the page path: %v", l["b"])
	}
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{`action="/p/listings/c/signin"`, `name="email"`, `name="b"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, `name="c"`) {
		t.Error("a signed-out form carries no CSRF field")
	}
}

func TestDashboardLinkViewShowsFinishForm(t *testing.T) {
	h, key := dashHost(t, false, "[]", "null", nil)
	tok := signView(key, view{K: "link", L: strings.Repeat("a", 64), X: now().Add(5 * 60 * 1e9).Unix()})
	out, _ := searchPage(dashCtx(tok, false, dashBlock("")))
	l := dashLst(t, out)
	f, _ := l["finish"].(map[string]any)
	if f == nil || f["t"] != tok {
		t.Fatalf("finish = %v", f)
	}
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	if !strings.Contains(html, `action="/p/listings/c/link"`) || !strings.Contains(html, `name="t"`) {
		t.Errorf("html = %s", html)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(strings.ToUpper(c.sql), "UPDATE") || strings.Contains(strings.ToUpper(c.sql), "INSERT") {
			t.Errorf("render changed a row: %s", c.sql)
		}
	}
}

func TestDashboardMessageFromViewToken(t *testing.T) {
	_, key := dashHost(t, false, "[]", "null", nil)
	tok := signView(key, view{K: "msg", M: "sent", X: now().Add(60 * 1e9).Unix()})
	out, _ := searchPage(dashCtx(tok, false, dashBlock("")))
	if m := dashLst(t, out)["message"]; m != dashText["sent"] {
		t.Errorf("message = %v", m)
	}
}

func TestDashboardRows(t *testing.T) {
	rows := `[{"status":"approved","name":"Entry One","path":"/e/one","rating_avg":4.3,"rating_count":21,"messages":3},
{"status":"waiting","name":"Entry Two","path":"/e/two","rating_avg":null,"rating_count":0,"messages":0}]`
	h, key := dashHost(t, true, rows, "null", nil)
	out, _ := searchPage(dashCtx("", true, dashBlock("")))
	l := dashLst(t, out)
	if l["me"].(map[string]any)["email"] != "j••••@shop.example.org" {
		t.Errorf("me = %v", l["me"])
	}
	if l["c"] != csrfFor(key, tokenHash(testSID)) {
		t.Error("c is not the session's CSRF value")
	}
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{"Entry One", "claimed", "3 new messages", "4.3 (21 reviews)", "Waiting for the site owner",
		`action="/p/listings/c/signout"`, `action="/p/listings/c/signout-all"`, `action="/p/listings/c/delete-me"`, `name="confirm"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "jo@shop") {
		t.Error("the full address is shown")
	}
	if n := len(h.dbCalls()); n != 3 {
		t.Errorf("%d db calls, want 1 session + 1 claims", n)
	}
}

func claimCtx(t string, mode string) sdk.PageContext { return dashCtx(t, true, dashBlock(mode)) }

func methodsOf(t *testing.T, l map[string]any) []string {
	t.Helper()
	box, _ := l["claim"].(map[string]any)
	if box == nil {
		t.Fatalf("no claim box: %v", l)
	}
	var vs []string
	for _, m := range box["methods"].([]map[string]any) {
		vs = append(vs, m["v"].(string))
	}
	return vs
}

func TestDashboardClaimMethodsHideUnusableAddresses(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]any
		want  string
	}{
		{"listed and domain", map[string]any{"public_email": "hello@example.org", "website": "https://shop.example.org"}, "domain listed manual"},
		{"listed at a refused domain", map[string]any{"public_email": "hello@wixsite.com", "website": "https://shop.example.org"}, "domain manual"},
		{"nothing usable", map[string]any{}, "manual"},
	}
	for _, tc := range cases {
		dashHost(t, true, "[]", "null", tc.attrs)
		out, _ := searchPage(claimCtx("p1", "claim"))
		if got := strings.Join(methodsOf(t, dashLst(t, out)), " "); got != tc.want {
			t.Errorf("%s: methods %q, want %q", tc.name, got, tc.want)
		}
	}
	dashHost(t, true, "[]", "null", map[string]any{"public_email": "hello@example.org"})
	out, _ := searchPage(claimCtx("p1", "claim"))
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{"h••••@example.org", `action="/p/listings/c/claim"`, `name="method"`, `name="note"`, `name="c"`, "Claim Entry One"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "hello@example.org") {
		t.Error("the listed address is shown in full")
	}
}

func TestDashboardClaimSteps(t *testing.T) {
	attrs := map[string]any{"public_email": "hello@example.org"}
	cases := []struct {
		claim string
		want  string
	}{
		{`{"status":"pending","locked":false}`, `action="/p/listings/c/claim/code"`},
		{`{"status":"pending","locked":true}`, dashText["locked_text"]},
		{`{"status":"waiting","locked":false}`, dashText["waiting_text"]},
		{`{"status":"approved","locked":false}`, "You now manage Entry One"},
	}
	for _, tc := range cases {
		dashHost(t, true, "[]", tc.claim, attrs)
		out, _ := searchPage(claimCtx("p1", "claim"))
		html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
		if !strings.Contains(html, tc.want) {
			t.Errorf("claim %s: html lacks %q", tc.claim, tc.want)
		}
		if strings.Contains(html, `name="method"`) {
			t.Errorf("claim %s: shows the method choice", tc.claim)
		}
	}
}

func TestDashboardClaimViewTokenCarriesTheEntry(t *testing.T) {
	_, key := dashHost(t, true, "[]", `{"status":"pending","locked":false}`, map[string]any{"public_email": "hello@example.org"})
	tok := signView(key, view{K: "claim", M: "code_sent", E: "p1", L: "5", X: now().Add(60 * 1e9).Unix()})
	out, _ := searchPage(claimCtx(tok, "claim"))
	l := dashLst(t, out)
	if l["message"] != dashText["code_sent"] || l["claim"] == nil {
		t.Fatalf("lst = %v", l)
	}
	if b, ok := readBack(key, l["b"].(string)); !ok || b.E != "p1" {
		t.Errorf("b = %v", l["b"])
	}
}

func TestDashboardIgnoresGarbageAndOtherModes(t *testing.T) {
	h, _ := dashHost(t, true, "[]", "null", map[string]any{})
	for _, tc := range []struct{ t, mode string }{{"not a token", "claim"}, {"p1", "dashboard"}, {"v1.x.y", "claim"}, {"../x", "claim"}} {
		out, _ := searchPage(claimCtx(tc.t, tc.mode))
		if dashLst(t, out)["claim"] != nil {
			t.Errorf("t=%q mode=%s opened a claim", tc.t, tc.mode)
		}
	}
	_ = h
}

func TestDashboardUnknownEntry(t *testing.T) {
	dashHost(t, true, "[]", "null", map[string]any{})
	out, _ := searchPage(claimCtx("zz9", "claim"))
	l := dashLst(t, out)
	if l["message"] != dashText["gone"] || l["claim"] != nil {
		t.Errorf("lst = %v", l)
	}
}

func TestDashboardTextOverride(t *testing.T) {
	dashHost(t, false, "[]", "null", nil)
	b := dashBlock("")
	b.Content["text"] = map[string]any{"signin_title": "Business sign in"}
	out, _ := searchPage(dashCtx("", false, b))
	if renderSection(t, "contributor_dashboard", out.Blocks[0].Content); dashLst(t, out)["signin"].(map[string]any)["title"] != "Business sign in" {
		t.Error("text prop ignored")
	}
}

func TestDashboardFailsOpen(t *testing.T) {
	h, _ := dashHost(t, true, "[]", "null", nil)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	out, _ := searchPage(dashCtx("", true, dashBlock("")))
	if l, _ := out.Blocks[0].Content["lst"].(map[string]any); l["me"] != nil || l["dash"] != nil {
		t.Error("a session read error must not show a signed-in view")
	}
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "lst_sessions") {
			return `{"id":7,"email":"jo@shop.example.org"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	out, _ = searchPage(dashCtx("", true, dashBlock("")))
	if out.Blocks[0].Content["lst"] != nil {
		t.Error("a claims read error must leave the block as it was")
	}
}

func TestDashboardNoBlockNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	p := sdk.PageContext{Path: "/x", Blocks: []sdk.Block{{ID: "a", Type: "other"}}}
	if _, _ = searchPage(p); len(h.dbCalls()) != 0 || len(h.kvCalls) != 0 {
		t.Error("a page without the section made host calls")
	}
}

func TestDashboardSetsNoCookie(t *testing.T) {
	dashHost(t, true, "[]", "null", nil)
	out, _ := searchPage(dashCtx("", true, dashBlock("")))
	if len(out.SetCookies) != 0 {
		t.Errorf("render set cookies: %v", out.SetCookies)
	}
}

// A contributor with posts but no claims is not told they manage nothing.
func TestDashboardEmptyTextOnlyWithoutPosts(t *testing.T) {
	const empty = "You manage no entry yet."
	h, _ := dashHost(t, true, `[]`, "null", nil)
	base := h.answer
	posts := `[{"id":"5","kind":"post","name":"Night baker","status":"waiting_review"}]`
	for name, c := range map[string]struct {
		rows string
		want bool
	}{"no posts": {`[]`, true}, "one pending post": {posts, false}} {
		h.answer = func(call call) (string, error) {
			if strings.Contains(call.sql, "json_agg(r ORDER BY") {
				return c.rows, nil
			}
			return base(call)
		}
		out, _ := searchPage(dashCtx("", true, dashBlock("")))
		html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
		if got := strings.Contains(html, empty); got != c.want {
			t.Errorf("%s: empty text shown = %v, want %v\n%s", name, got, c.want, html)
		}
		if !c.want && !strings.Contains(html, "Night baker") {
			t.Errorf("%s: the post is not listed", name)
		}
	}
}
