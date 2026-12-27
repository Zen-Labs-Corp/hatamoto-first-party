package main

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func pageAt(path string, query map[string]string, cookies map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: query, Cookies: cookies, Blocks: []sdk.Block{{ID: "b1", Type: "hero"}}}
}

func blockOf(t *testing.T, p sdk.PageContext, typ string) sdk.Block {
	t.Helper()
	for _, b := range p.Blocks {
		if b.Type == typ {
			return b
		}
	}
	t.Fatalf("no %s block in %+v", typ, p.Blocks)
	return sdk.Block{}
}

func TestPageFilterIgnoresOtherPaths(t *testing.T) {
	h := newFakeHost(t)
	for _, path := range []string{"/", "/posts/a", "/signin/", "/p/members/verify"} {
		in := pageAt(path, map[string]string{"t": newToken()}, map[string]string{"s": newToken()})
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("%s: changed the page: %+v %v", path, out, err)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("host calls on other paths: %v", h.calls)
	}
}

func TestPlaceBlockTypeFirst(t *testing.T) {
	content := map[string]any{"state": "form"}
	p := sdk.PageContext{Blocks: []sdk.Block{
		{ID: "a", Type: "text", Fields: map[string]any{"anchor": "members"}},
		{ID: "kit", Type: "members_signin", Title: "Sign in", Content: map[string]any{"old": true}},
	}}
	out := placeBlock(p, "members_signin", content)
	if out.Blocks[1].ID != "kit" || out.Blocks[1].Title != "Sign in" || out.Blocks[1].Content["state"] != "form" || out.Blocks[0].Type != "text" {
		t.Fatalf("type match: %+v", out.Blocks)
	}
	if p.Blocks[1].Content["old"] != true {
		t.Fatal("placeBlock changed its input")
	}
	// No block of the type: the anchored one is filled.
	p = sdk.PageContext{Blocks: []sdk.Block{{ID: "a", Type: "text", Fields: map[string]any{"anchor": "members"}}, {ID: "z", Type: "text"}}}
	out = placeBlock(p, "members_signin", content)
	if out.Blocks[0].Type != "members_signin" || out.Blocks[0].ID != "a" || len(out.Blocks) != 2 {
		t.Fatalf("anchor match: %+v", out.Blocks)
	}
	// Neither: one block is appended.
	p = sdk.PageContext{Blocks: []sdk.Block{{ID: "z", Type: "text"}}}
	out = placeBlock(p, "members_signin", content)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != "members-main" || out.Blocks[1].Type != "members_signin" {
		t.Fatalf("append: %+v", out.Blocks)
	}
}

func TestSigninPageStates(t *testing.T) {
	newFakeHost(t)
	cases := []struct {
		query map[string]string
		want  string
	}{
		{nil, "form"},
		{map[string]string{"sent": "1"}, "sent"},
		{map[string]string{"sent": "join"}, "joined"},
		{map[string]string{"join": "1"}, "form"},
		{map[string]string{"e": "link"}, "link"},
		{map[string]string{"e": "email"}, "email"},
		{map[string]string{"e": "other"}, "form"},
	}
	for _, c := range cases {
		out, _ := pageFilter(pageAt("/signin", c.query, nil))
		b := blockOf(t, out, "members_signin")
		if b.Content["state"] != c.want {
			t.Errorf("query %v: state %v, want %s", c.query, b.Content["state"], c.want)
		}
		html := renderSection(t, "members_signin", b.Content)
		if c.want == "link" && !strings.Contains(html, "That link has expired or was already used.") {
			t.Errorf("link state text missing: %s", html)
		}
		if c.want == "form" && !strings.Contains(html, `<form method="post" action="/p/members/signin">`) {
			t.Errorf("form missing: %s", html)
		}
		joinForm := strings.Contains(html, `name="join" value="1"`)
		if joinForm != (c.query["join"] == "1") {
			t.Errorf("query %v: join field %v in %s", c.query, joinForm, html)
		}
		if c.query["join"] == "1" && !strings.Contains(html, "<h2>Join free</h2>") {
			t.Errorf("join form heading missing: %s", html)
		}
		if c.want == "form" && c.query["join"] == "" && (strings.Contains(html, "<h2") || !strings.Contains(html, "We'll email you a link. No password.") || !strings.Contains(html, "Not a member yet?")) {
			t.Errorf("sign-in form copy missing: %s", html)
		}
		if c.want == "joined" && (!strings.Contains(html, "to confirm it") || strings.Contains(html, "Sign in")) {
			t.Errorf("joined copy wrong: %s", html)
		}
	}
}

func TestSigninPageHouseholdJoin(t *testing.T) {
	newFakeHost(t)
	out, _ := pageFilter(pageAt("/signin", map[string]string{"join": "1", "from": "/account?join=family"}, nil))
	html := renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content)
	if !strings.Contains(html, "<h2>Create your account</h2>") || strings.Contains(html, "Join free") || !strings.Contains(html, `name="join" value="1"`) {
		t.Errorf("household join page: %s", html)
	}
}

func TestSigninPageSignedIn(t *testing.T) {
	h := newFakeHost(t)
	m := h.useModel()
	useClock(t, t0)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active"})
	raw, _, _ := createSession(1)
	out, _ := pageFilter(pageAt("/signin", nil, map[string]string{"s": raw}))
	b := blockOf(t, out, "members_signin")
	if b.Content["state"] != "signed_in" {
		t.Fatalf("state %v", b.Content["state"])
	}
	if html := renderSection(t, "members_signin", b.Content); !strings.Contains(html, "Signed in as ada@example.com") {
		t.Fatalf("signed-in page:\n%s", html)
	}
	if len(out.SetCookies) != 0 {
		t.Fatalf("cookies %+v", out.SetCookies)
	}
	// A cookie that matches nothing is cleared.
	out, _ = pageFilter(pageAt("/signin", nil, map[string]string{"s": newToken()}))
	if len(out.SetCookies) != 1 || out.SetCookies[0].Name != "s" || out.SetCookies[0].Value != "" {
		t.Fatalf("cookies %+v", out.SetCookies)
	}
	// A slid session gets its cookie renewed.
	useClock(t, t0.Add(2*time.Hour))
	out, _ = pageFilter(pageAt("/signin", nil, map[string]string{"s": raw}))
	if len(out.SetCookies) != 1 || out.SetCookies[0].Value != raw || out.SetCookies[0].MaxAge != 2592000 {
		t.Fatalf("cookies %+v", out.SetCookies)
	}
}

func TestSigninContinueForm(t *testing.T) {
	h := newFakeHost(t)
	tok := newToken()
	out, err := pageFilter(pageAt("/signin", map[string]string{"t": tok}, nil))
	if err != nil {
		t.Fatal(err)
	}
	b := blockOf(t, out, "members_signin")
	if b.Content["state"] != "continue" || b.Content["token"] != tok {
		t.Fatalf("content %v", b.Content)
	}
	html := renderSection(t, "members_signin", b.Content)
	for _, want := range []string{`<form method="post" action="/p/members/verify">`, `<input type="hidden" name="t" value="` + tok + `">`, "Continue"} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered section lacks %q:\n%s", want, html)
		}
	}
	// The page never looks the token up, consumes it or logs it.
	if len(h.dbCalls()) != 0 {
		t.Fatalf("database calls: %v", h.dbCalls())
	}
	blob := mustJSON(h.calls)
	if strings.Contains(blob, tok) || strings.Contains(blob, hashToken(tok)) {
		t.Fatalf("token reached a host call: %s", blob)
	}
	for _, bad := range []string{`"><b>x</b>` + strings.Repeat("a", 30), strings.Repeat("a", 42), strings.Repeat("a", 44), "//evil.example"} {
		out, _ := pageFilter(pageAt("/signin", map[string]string{"t": bad}, nil))
		b := blockOf(t, out, "members_signin")
		if b.Content["state"] != "link" || b.Content["token"] != nil {
			t.Errorf("t=%q: content %v", bad, b.Content)
		}
		if html := renderSection(t, "members_signin", b.Content); strings.Contains(html, bad) || strings.Contains(html, `name="t"`) {
			t.Errorf("t=%q echoed: %s", bad, html)
		}
	}
}

func welcomeSetup(t *testing.T) (*fakeHost, *model, string) {
	h := newFakeHost(t)
	m := h.useModel()
	useClock(t, t0)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active"})
	raw, _, _ := createSession(1)
	h.db[sqlListsForMember] = func(a []any) (string, int64, error) {
		return `[{"slug":"weekly","name":"Weekly digest","description":"One note a week","on":true},{"slug":"news","name":"News & views","on":false}]`, 0, nil
	}
	h.entities = append(h.entities, map[string]any{"id": "e9", "path": "/posts/x", "name": "A good post", "url": "https://site.example.com/posts/x"})
	h.settings = `{"welcome_text":"Glad you are here."}`
	return h, m, raw
}

func TestWelcomeBackLink(t *testing.T) {
	_, _, raw := welcomeSetup(t)
	cookies := map[string]string{"s": raw}
	out, _ := pageFilter(pageAt("/welcome", map[string]string{"from": "/posts/x"}, cookies))
	b := blockOf(t, out, "members_welcome")
	if b.Content["state"] != "member" || b.Content["back_href"] != "/posts/x" || b.Content["back_title"] != "A good post" {
		t.Fatalf("content %v", b.Content)
	}
	html := renderSection(t, "members_welcome", b.Content)
	for _, want := range []string{"You're in.", "Glad you are here.", `<a href="/posts/x">Back to A good post</a>`,
		`<form method="post" action="/p/members/prefs">`, `name="csrf"`,
		`<input type="checkbox" name="list" value="weekly" aria-labelledby="hm-ln-weekly" aria-describedby="hm-ld-weekly" checked>`, `<input type="checkbox" name="list" value="news" aria-labelledby="hm-ln-news" aria-describedby="hm-ld-news">`, "News &amp; views",
		"Signed in as ada@example.com", `<span><span id="hm-ln-weekly">Weekly digest</span> <small id="hm-ld-weekly">One note a week</small></span>`, `<span id="hm-ln-news">News &amp; views</span>`,
		`<input type="hidden" name="from" value="/posts/x">`, "Save and keep reading"} {
		if !strings.Contains(html, want) {
			t.Errorf("welcome lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `value="news" checked`) {
		t.Error("an off list is checked")
	}
	for _, from := range []string{"//evil.example", "https://evil.example", "", `/\evil`} {
		out, _ := pageFilter(pageAt("/welcome", map[string]string{"from": from}, cookies))
		b := blockOf(t, out, "members_welcome")
		if b.Content["back_href"] != nil {
			t.Errorf("from %q gave a link: %v", from, b.Content)
		}
		if html := renderSection(t, "members_welcome", b.Content); strings.Contains(html, "Back to") {
			t.Errorf("from %q rendered a link", from)
		}
	}
	// No back link: plain Save and no hidden from.
	out, _ = pageFilter(pageAt("/welcome", nil, cookies))
	if html := renderSection(t, "members_welcome", blockOf(t, out, "members_welcome").Content); strings.Contains(html, `name="from"`) ||
		strings.Contains(html, "keep reading") || !strings.Contains(html, ">Save</button>") {
		t.Errorf("no back link:\n%s", html)
	}
	// A path the host does not know still links back, with a plain title.
	out, _ = pageFilter(pageAt("/welcome", map[string]string{"from": "/" + url.PathEscape("elsewhere")}, cookies))
	if b := blockOf(t, out, "members_welcome"); b.Content["back_title"] != "where you were" {
		t.Fatalf("content %v", b.Content)
	}
}

func TestWelcomeEscapesEmailAndDescription(t *testing.T) {
	html := renderSection(t, "members_welcome", map[string]any{"state": "member", "csrf": "c", "email": "<b>&@example.com",
		"lists": []map[string]any{{"slug": "a", "name": "A", "description": "<b>&", "on": false}}})
	if strings.Contains(html, "<b>") || strings.Count(html, "&lt;b&gt;&amp;") != 2 {
		t.Errorf("not escaped:\n%s", html)
	}
}

func TestWelcomeSignedOut(t *testing.T) {
	newFakeHost(t)
	out, _ := pageFilter(pageAt("/welcome", nil, nil))
	b := blockOf(t, out, "members_welcome")
	if b.Content["state"] != "signed_out" {
		t.Fatalf("content %v", b.Content)
	}
	if html := renderSection(t, "members_welcome", b.Content); !strings.Contains(html, `href="/signin"`) || strings.Contains(html, "<h2") {
		t.Fatalf("no sign-in link: %s", html)
	}
}

func TestPageFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.hostErr[sdk.FnSettingsGet] = &sdk.HostError{Code: sdk.ErrUnavailable}
	raw := newToken()
	in := pageAt("/welcome", nil, map[string]string{"s": raw})
	h.useModel()
	out, err := pageFilter(in)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("settings error changed the page: %+v %v", out, err)
	}
	// A database error while resolving the session also leaves the page alone.
	h2 := newFakeHost(t)
	h2.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	in = pageAt("/signin", nil, map[string]string{"s": raw})
	if out, err := pageFilter(in); err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("db error changed the page: %+v %v", out, err)
	}
	assertNoSecrets(t, h2.logs, raw)
	// A panic does too.
	h3 := newFakeHost(t)
	m := h3.useModel()
	m.members = append(m.members, &memberRow{ID: 1, Status: "active"})
	h3.db[sqlSessionByHash] = func([]any) (string, int64, error) { panic("boom") }
	in = pageAt("/signin", nil, map[string]string{"s": raw})
	if out, err := pageFilter(in); err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("panic changed the page: %+v %v", out, err)
	}
}

// With two lists seeded, the choices and the Save form show on /welcome and
// /account; with none they stay out (the lists come from members-newsletter).
func TestPrefsChoicesRender(t *testing.T) {
	_, m, cookies := accountSetup(t)
	for _, tc := range []struct{ path, typ string }{{"/welcome", "members_welcome"}, {"/account", "members_account"}} {
		out, _ := pageFilter(pageAt(tc.path, map[string]string{"from": "/posts/one"}, cookies))
		html := renderSection(t, tc.typ, blockOf(t, out, tc.typ).Content)
		for _, want := range []string{`<form method="post" action="/p/members/prefs">`, `<input type="checkbox" name="list" value="weekly" aria-labelledby="hm-ln-weekly" aria-describedby="hm-ld-weekly" checked>`,
			`<input type="checkbox" name="list" value="news" aria-labelledby="hm-ln-news" aria-describedby="hm-ld-news">`, "Weekly digest", `<button type="submit">Save`} {
			if !strings.Contains(html, want) {
				t.Errorf("%s lacks %q:\n%s", tc.path, want, html)
			}
		}
		if tc.path == "/welcome" {
			for _, want := range []string{"We signed you in on this device.", "What should we send you?", `<a href="/posts/one">Back to Post one</a>`} {
				if !strings.Contains(html, want) {
					t.Errorf("welcome lacks %q:\n%s", want, html)
				}
			}
		}
	}
	m.segments = nil
	for _, tc := range []struct{ path, typ string }{{"/welcome", "members_welcome"}, {"/account", "members_account"}} {
		out, _ := pageFilter(pageAt(tc.path, nil, cookies))
		if html := renderSection(t, tc.typ, blockOf(t, out, tc.typ).Content); strings.Contains(html, "/p/members/prefs") {
			t.Errorf("%s shows choices without lists", tc.path)
		}
	}
}

func TestSigninPageFreeSignupOffKeepsHouseholdJoin(t *testing.T) {
	h := newFakeHost(t)
	tm := h.useTiers()
	tm.rows = append(tm.rows, &tier{ID: 1, Slug: "family", Name: "Family", Currency: "EUR", Annual: i64(9000), Pricing: pricingFamily, MaxAdults: i64Int(2)})
	h.settings = `{"free_signup":false}`
	for from, want := range map[string]bool{"/account?join=family": true, "/account?join=nosuch": false, "/posts/a": false} {
		out, _ := pageFilter(pageAt("/signin", map[string]string{"join": "1", "from": from}, nil))
		if _, got := blockOf(t, out, "members_signin").Content["join"]; got != want {
			t.Errorf("from %q: join %v, want %v", from, got, want)
		}
	}
}
