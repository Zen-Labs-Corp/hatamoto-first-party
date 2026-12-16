package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const manageRows = `[{"id":4,"amount_minor":1000,"currency":"GBP","frequency":"monthly","status":"active","label":"Winter fund","started_at":1796601600,"period_end":1799280000},
{"id":5,"amount_minor":500,"currency":"GBP","frequency":"yearly","status":"past_due","label":"Roof <b>fund</b>","started_at":0,"period_end":0}]`

func managePage(tok string) sdk.PageContext {
	q := map[string]string{}
	if tok != "" {
		q["t"] = tok
	}
	return sdk.PageContext{Path: pathManage, Query: q}
}

// manageToken stores a token of the given kind for donor 3 and returns it.
func manageToken(t *testing.T, h *fakeHost, kind string) string {
	t.Helper()
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	h.kv[tokenKey(kind, tok)] = []byte(`{"donor_id":3}`)
	h.kvTTL[tokenKey(kind, tok)] = manageTTL
	return tok
}

func manageHost(t *testing.T) *fakeHost {
	h, _ := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) {
		if c.sql != manageListSQL {
			t.Errorf("unexpected SQL %.50q", c.sql)
		}
		return manageRows, nil
	}
	return h
}

func TestPageManageForm(t *testing.T) {
	h := manageHost(t)
	c := donateContent(t, managePage(""))
	if c["view"] != "manage_form" || c["action"] != "/p/donations/manage/link" {
		t.Fatalf("content %v", c)
	}
	out := renderDonateForm(t, c)
	for _, w := range []string{`<form method="post" action="/p/donations/manage/link">`, `type="email" required`, `name="website"`, "Send me a link"} {
		if !strings.Contains(out, w) {
			t.Errorf("form lacks %q", w)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.kv) != 0 {
		t.Error("the form touched the database or kv")
	}
}

func TestPageManageLinkTokenOpensOnce(t *testing.T) {
	h := manageHost(t)
	link := manageToken(t, h, "link")
	c := donateContent(t, managePage(link))
	if c["view"] != "manage_list" {
		t.Fatalf("content %v", c)
	}
	if _, ok := h.kv[tokenKey("link", link)]; ok {
		t.Error("the link key was kept")
	}
	var sess string
	for k, ttl := range h.kvTTL {
		if strings.HasPrefix(k, "manage:sess:") {
			if sess != "" || ttl != 1800 || string(h.kv[k]) != `{"donor_id":3}` {
				t.Errorf("session key %s = %s ttl %d", k, h.kv[k], ttl)
			}
			sess = k
		}
	}
	if sess == "" {
		t.Fatal("no session key")
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[0] != int64(3) {
		t.Errorf("db calls %+v", c)
	}
	gifts := c["gifts"].([]map[string]any)
	if len(gifts) != 2 || gifts[0]["text"] != "£10 monthly to Winter fund" || gifts[0]["since"] != "7 December 2026" || gifts[1]["failed"] != true {
		t.Fatalf("gifts %v", gifts)
	}
	href, _ := gifts[0]["portal_href"].(string)
	if !strings.HasPrefix(href, "/p/donations/manage/portal?") || strings.Contains(href, link) || !strings.Contains(href, "s=4") {
		t.Errorf("portal href %q", href)
	}
	// the href carries the session token, which opens the page again
	sessTok := strings.TrimSuffix(strings.SplitN(strings.SplitN(href, "t=", 2)[1], "&", 2)[0], "")
	if sess != tokenKey("sess", sessTok) {
		t.Errorf("href token does not match the session key: %q", href)
	}
	if again := donateContent(t, managePage(sessTok)); again["view"] != "manage_list" {
		t.Errorf("session reopen: %v", again)
	}
	// the mailed link is now dead
	if dead := donateContent(t, managePage(link)); dead["view"] != "notice" || dead["title"] != "This link has expired or was already used" {
		t.Errorf("reopened link: %v", dead)
	}
}

func TestPageManageUnknownAndMalformedTokens(t *testing.T) {
	h := manageHost(t)
	for _, tok := range []string{"short", strings.Repeat("a", 43) + "!", strings.Repeat("a", 44)} {
		before := len(h.calls)
		if c := donateContent(t, managePage(tok)); c["view"] != "notice" {
			t.Errorf("%q: %v", tok, c)
		}
		if len(h.calls) != before {
			t.Errorf("%q: malformed token reached the database", tok)
		}
	}
	unknown, _ := newToken()
	if c := donateContent(t, managePage(unknown)); c["view"] != "notice" || len(h.dbCalls()) != 0 {
		t.Errorf("unknown token: %v", c)
	}
}

func TestPageManageFailsOpen(t *testing.T) {
	h := manageHost(t)
	link := manageToken(t, h, "link")
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if c := donateContent(t, managePage(link)); c["view"] != "notice" {
		t.Errorf("db error: %v", c)
	}
}

func TestPageManageListRenders(t *testing.T) {
	out := renderDonateForm(t, sectionContent("manage_list", map[string]any{"title": "Your gifts", "gifts": []map[string]any{
		{"text": "£10 monthly to Roof <b>fund</b>", "since": "7 December 2026", "next": "5 January 2027", "failed": true, "portal_href": "/p/donations/manage/portal?s=4&t=abc"},
	}}))
	for _, w := range []string{"<h2>Your gifts</h2>", "£10 monthly to Roof &lt;b&gt;fund&lt;/b&gt;", "Since 7 December 2026", "Next payment 5 January 2027",
		"Last payment failed. Please update your card.", "Change card or stop this gift", `href="/p/donations/manage/portal?s=4&amp;t=abc" rel="noreferrer"`,
		"Link valid for 30 minutes. Lost it? Enter your email at"} {
		if !strings.Contains(out, w) {
			t.Errorf("list lacks %q in %s", w, out)
		}
	}
	empty := renderDonateForm(t, sectionContent("manage_list", map[string]any{"title": "Your gifts", "gifts": []map[string]any{}}))
	if !strings.Contains(empty, "There are no running gifts for this address.") || strings.Contains(empty, "Change card") {
		t.Errorf("empty list: %s", empty)
	}
	for _, o := range []string{out, empty} {
		if strings.Contains(o, "<script") || strings.Contains(o, "<b>") {
			t.Errorf("unsafe markup: %s", o)
		}
	}
}
