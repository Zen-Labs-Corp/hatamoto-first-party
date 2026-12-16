package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func submitBlock(content map[string]any) sdk.Block {
	if content == nil {
		content = map[string]any{}
	}
	return sdk.Block{ID: "s", Type: submitType, Content: content}
}

// submitPageHost answers the session, a list of two categories and two areas,
// and the entry p1 (a duplicate).
func submitPageHost(t *testing.T, in bool) (*fakeHost, []byte) {
	h, key := dashHost(t, in, "[]", "null", nil)
	h.entities = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"id":"p1","schema_slug":"listing","name":"Corran & Daughters","status":"published","attributes":{}}`, nil
		}
		if args["schema_slug"] == "area" {
			return `{"items":[{"id":"a1","name":"Harbour"},{"id":"a2","name":"Abbey"}]}`, nil
		}
		return `{"items":[{"id":"c1","name":"Cafes"},{"id":"c2","name":"Bakers"}]}`, nil
	}
	return h, key
}

func TestSubmitSectionSignedOut(t *testing.T) {
	submitPageHost(t, false)
	out, _ := searchPage(dashCtx("", false, submitBlock(nil)))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if !strings.Contains(html, "Sign in to add your business.") || !strings.Contains(html, `href="/account"`) || strings.Contains(html, "<form") {
		t.Errorf("html = %s", html)
	}
}

func TestSubmitSectionForm(t *testing.T) {
	h, key := submitPageHost(t, true)
	out, _ := searchPage(dashCtx("", true, submitBlock(nil)))
	l := dashLst(t, out)
	form, _ := l["form"].(map[string]any)
	if form == nil || form["c"] != csrfFor(key, tokenHash(testSID)) {
		t.Fatalf("form = %v", form)
	}
	if b, ok := readBack(key, form["b"].(string)); !ok || b.P != "/account" {
		t.Error("b does not verify for the page path")
	}
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if n := strings.Count(html, `name="category"`); n != 3 {
		t.Errorf("category selects = %d", n)
	}
	for _, want := range []string{`action="/p/listings/c/submit"`, `name="b"`, `name="c"`, `<option value="c1">Cafes</option>`,
		`<option value="a2">Abbey</option>`, `name="postcode"`, `name="hours_0_opens"`, "Send for checking"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	lists := 0
	for _, c := range h.entityCalls {
		if c.fn == sdk.FnEntitiesList {
			lists++
		}
	}
	if lists != 2 {
		t.Fatalf("cold render made %d entities.list calls", lists)
	}
	searchPage(dashCtx("", true, submitBlock(nil)))
	for _, c := range h.entityCalls[2:] {
		if c.fn == sdk.FnEntitiesList {
			t.Error("the second render did not use the cache")
		}
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(strings.ToUpper(c.sql), "UPDATE") || strings.Contains(strings.ToUpper(c.sql), "INSERT") {
			t.Errorf("render changed a row: %s", c.sql)
		}
	}
}

func TestSubmitSectionDuplicateMessage(t *testing.T) {
	_, key := submitPageHost(t, true)
	tok := signView(key, view{K: "msg", M: "duplicate", E: "p1", X: now().Add(viewMsgTTL).Unix()})
	out, _ := searchPage(dashCtx(tok, true, submitBlock(nil)))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	// html/template escapes the ampersand.
	if !strings.Contains(html, "Possible duplicate: Corran &amp; Daughters") || !strings.Contains(html, `href="/claim?t=p1"`) || !strings.Contains(html, "Claim it instead") {
		t.Errorf("html = %s", html)
	}
	tok = signView(key, view{K: "msg", M: "submit_sent", X: now().Add(viewMsgTTL).Unix()})
	out, _ = searchPage(dashCtx(tok, true, submitBlock(nil)))
	if m := dashLst(t, out)["message"]; m != dashText["submit_sent"] {
		t.Errorf("message = %v", m)
	}
}

func TestSubmitSectionTextProp(t *testing.T) {
	submitPageHost(t, true)
	out, _ := searchPage(dashCtx("", true, submitBlock(map[string]any{"text": map[string]any{"title": "List your shop", "send": "Go"}})))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if !strings.Contains(html, "List your shop") || !strings.Contains(html, ">Go</button>") || strings.Contains(html, "Add your business") {
		t.Errorf("html = %s", html)
	}
}
