package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const liveID = "11111111-2222-3333-4444-555555555555"

func fieldsBlock() sdk.Block {
	return submitBlock(map[string]any{"fields": kitFields(), "signin_path": "/employers"})
}

// fieldsHost answers the session, the pending rows (id 5 is the contributor's own
// draft, id 6 is somebody else's) and the managed entry p1.
func fieldsHost(t *testing.T, in bool, managed bool) (*fakeHost, []byte) {
	h, key := submitPageHost(t, in)
	base := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_pending WHERE id"):
			if len(c.args) >= 2 && fmt.Sprint(c.args[0]) == "5" && fmt.Sprint(c.args[1]) == "7" {
				return `{"id":5,"contributor_id":7,"kind":"create","entity_id":"","schema_slug":"listing","name":"Night baker","state":"draft","reason":"",
"attrs":{"employment_type":"part_time","body":"<p>One</p><p>Two&amp;</p>","salary_min":1200,"remote":true,"tags":["a","c"],"remote_regions":["Wales","Kent"]},"days":30}`, nil
			}
			return "null", nil
		case strings.Contains(c.sql, "FROM lst_entry_expiry x"):
			if managed {
				return `{"entity_id":"` + liveID + `","ends_at":"2030-01-01","pending_id":3,"days":30,"reopen":"open","status":"open","schema_slug":"listing"}`, nil
			}
			return "null", nil
		}
		return base(c)
	}
	return h, key
}

func TestFieldsPageSignedOut(t *testing.T) {
	fieldsHost(t, false, false)
	out, _ := searchPage(dashCtx("", false, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if strings.Contains(html, `href="/employers"`) {
		t.Errorf("fields mode links to the sign-in page: %s", html)
	}
	for _, want := range []string{`<form method="post" action="/p/listings/c/signin"`, `type="email"`, `name="email"`, `name="b"`, `Continue`, "We send a sign-in link. No password."} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q: %s", want, html)
		}
	}
	if strings.Contains(html, `name="c"`) || strings.Contains(html, `name="a"`) {
		t.Errorf("a signed-out form carries no CSRF field: %s", html)
	}
}

func TestFieldsPageSignedOutTextOverride(t *testing.T) {
	fieldsHost(t, false, false)
	b := submitBlock(map[string]any{"fields": kitFields(), "text": map[string]any{"signin_note": "Link by mail.", "signin_continue": "Go"}})
	out, _ := searchPage(dashCtx("", false, b))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if !strings.Contains(html, "Link by mail.") || !strings.Contains(html, ">Go<") || strings.Contains(html, "No password") {
		t.Errorf("html = %s", html)
	}
}

func TestFieldsPageForm(t *testing.T) {
	_, key := fieldsHost(t, true, false)
	out, _ := searchPage(dashCtx("", true, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	for _, want := range []string{`action="/p/listings/c/submit"`, `name="name"`, `name="f_employment_type"`, `name="f_summary"`,
		`name="f_body" value="" maxlength="5000" data-lst-textarea="1" data-lst-value=""`, `name="f_salary_min"`, `type="number"`, `name="f_start_date"`, `type="date"`, `type="url"`,
		`name="f_remote" value="1"`, `name="f_remote_regions"`, `Separate with commas`, `name="f_tags" value="b"`, `name="s"`, `name="a" value="save"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "<textarea") || strings.Contains(html, "lst-submit-preview") || strings.Contains(html, `name="p"`) {
		t.Errorf("unexpected markup: %s", html)
	}
	post := dashLst(t, out)["post"].(map[string]any)
	if post["c"] != csrfFor(key, tokenHash(testSID)) {
		t.Errorf("csrf = %v", post["c"])
	}
	if sp, ok := loadSpec(post["s"].(string)); !ok || len(sp.Fields) != len(kitFields()) {
		t.Errorf("spec not stored under s: %v", ok)
	}
}

func TestFieldsPagePreviewOwnDraftOnly(t *testing.T) {
	_, key := fieldsHost(t, true, false)
	tok := signView(key, view{K: "post", E: "5", X: now().Add(viewMsgTTL).Unix()})
	out, _ := searchPage(dashCtx(tok, true, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	for _, want := range []string{"Check your entry", "Night baker", "Part time", "1200", "One\n\nTwo&amp;", "Wales, Kent", "Yes",
		`name="a" value="send"`, `name="p" value="5"`, `value="Night baker"`, `name="f_tags" value="c" checked`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	other := signView(key, view{K: "post", E: "6", X: now().Add(viewMsgTTL).Unix()})
	out, _ = searchPage(dashCtx(other, true, fieldsBlock()))
	html = renderSection(t, "listing_submit", out.Blocks[0].Content)
	if strings.Contains(html, "lst-submit-preview") || strings.Contains(html, "Night baker") || !strings.Contains(html, `name="f_body"`) {
		t.Errorf("another contributor's draft shows: %s", html)
	}
}

// The long text input carries the saved value, paragraph breaks kept, in an
// attribute the page script reads: a text input flattens newlines in value.
func TestFieldsPageLongTextKeepsParagraphs(t *testing.T) {
	_, key := fieldsHost(t, true, false)
	tok := signView(key, view{K: "post", E: "5", X: now().Add(viewMsgTTL).Unix()})
	out, _ := searchPage(dashCtx(tok, true, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if !strings.Contains(html, `data-lst-textarea="1" data-lst-value="One`) || !(strings.Contains(html, "One\n\nTwo&amp;") || strings.Contains(html, "One&#10;&#10;Two&amp;")) {
		t.Errorf("html = %s", html)
	}
	if strings.Count(html, "data-lst-textarea") != 1 || strings.Contains(html, "<textarea") {
		t.Errorf("only the textarea field is marked: %s", html)
	}
}

func TestFieldsPageEditPrefillOnlyWhenManaged(t *testing.T) {
	for _, managed := range []bool{true, false} {
		h, key := fieldsHost(t, true, managed)
		h.entities = func(fn string, args map[string]any) (string, error) {
			return `{"id":"p1","schema_slug":"listing","name":"Live entry","status":"published","attributes":{"summary":"Hello"}}`, nil
		}
		tok := signView(key, view{K: "post_edit", E: liveID, X: now().Add(viewMsgTTL).Unix()})
		out, _ := searchPage(dashCtx(tok, true, fieldsBlock()))
		html := renderSection(t, "listing_submit", out.Blocks[0].Content)
		has := strings.Contains(html, `value="Live entry"`) && strings.Contains(html, `value="Hello"`)
		if has != managed {
			t.Errorf("managed=%v prefilled=%v", managed, has)
		}
		if b, ok := readBack(key, dashLst(t, out)["post"].(map[string]any)["b"].(string)); !ok || (b.E == liveID) != managed {
			t.Errorf("managed=%v back = %+v", managed, b)
		}
	}
}

func TestFieldsPageMessageAndSent(t *testing.T) {
	_, key := fieldsHost(t, true, false)
	tok := signView(key, view{K: "msg", M: "field_missing", L: "Summary", X: now().Add(viewMsgTTL).Unix()})
	out, _ := searchPage(dashCtx(tok, true, fieldsBlock()))
	if m := dashLst(t, out)["message"]; m != "Fill in Summary." {
		t.Errorf("message = %v", m)
	}
	tok = signView(key, view{K: "msg", M: "post_queued", X: now().Add(viewMsgTTL).Unix()})
	out, _ = searchPage(dashCtx(tok, true, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if !strings.Contains(html, "goes live in a few minutes") || !strings.Contains(html, `href="/employers"`) || !strings.Contains(html, "See your entries") {
		t.Errorf("html = %s", html)
	}
}

func TestFieldsPageShowsSigninMessages(t *testing.T) {
	_, key := fieldsHost(t, false, false)
	for m, want := range map[string]string{"sent": "Check your inbox", "signed_in": "You are signed in.", "signin_limit": "too many sign-in links"} {
		tok := signView(key, view{K: "msg", M: m, X: now().Add(viewMsgTTL).Unix()})
		out, _ := searchPage(dashCtx(tok, false, fieldsBlock()))
		if got, _ := dashLst(t, out)["message"].(string); !strings.Contains(got, want) {
			t.Errorf("%s: message = %q, want it to hold %q", m, got, want)
		}
	}
}

func TestFieldsPageNameMissingUsesTheNameLabel(t *testing.T) {
	_, key := fieldsHost(t, true, false)
	tok := signView(key, view{K: "msg", M: "field_missing", L: "name", X: now().Add(viewMsgTTL).Unix()})
	for text, want := range map[string]string{"": "Fill in Name.", "Job title": "Fill in Job title."} {
		b := fieldsBlock()
		if text != "" {
			b.Content["text"] = map[string]any{"name": text}
		}
		out, _ := searchPage(dashCtx(tok, true, b))
		if m := dashLst(t, out)["message"]; m != want {
			t.Errorf("name label %q: message = %v, want %q", text, m, want)
		}
	}
}

func TestFieldsPageNoFieldsUnchanged(t *testing.T) {
	submitPageHost(t, true)
	out, _ := searchPage(dashCtx("", true, submitBlock(nil)))
	l := dashLst(t, out)
	if l["form"] == nil || l["post"] != nil || l["preview"] != nil {
		t.Errorf("lst = %v", l)
	}
}

func TestFieldsPageLinkViewShowsFinishForm(t *testing.T) {
	_, key := fieldsHost(t, false, false)
	tok := signView(key, view{K: "link", L: strings.Repeat("a", 64), X: now().Add(5 * 60 * 1e9).Unix()})
	out, _ := searchPage(dashCtx(tok, false, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	for _, want := range []string{`action="/p/listings/c/link"`, `name="t"`, "Finish signing in"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q: %s", want, html)
		}
	}
	if strings.Contains(html, `name="email"`) {
		t.Errorf("the finish step shows the email form: %s", html)
	}
}

func TestFieldsPageStepAndCostWords(t *testing.T) {
	_, key := fieldsHost(t, true, false)
	out, _ := searchPage(dashCtx("", true, fieldsBlock()))
	html := renderSection(t, "listing_submit", out.Blocks[0].Content)
	if strings.Contains(html, "lst-submit-step") || strings.Contains(html, "lst-submit-cost") {
		t.Errorf("no text keys, yet step or cost render: %s", html)
	}
	text := map[string]any{"step_form": "Step 1 of 2", "step_preview": "Step 2 of 2", "cost_note": "Posting uses 1 credit."}
	b := submitBlock(map[string]any{"fields": kitFields(), "signin_path": "/employers", "text": text})
	out, _ = searchPage(dashCtx("", true, b))
	html = renderSection(t, "listing_submit", out.Blocks[0].Content)
	for _, want := range []string{"Step 1 of 2", "Posting uses 1 credit."} {
		if !strings.Contains(html, want) {
			t.Errorf("form page lacks %q: %s", want, html)
		}
	}
	if strings.Contains(html, "Step 2 of 2") {
		t.Errorf("form page shows the preview step: %s", html)
	}
	tok := signView(key, view{K: "post", E: "5", X: now().Add(viewMsgTTL).Unix()})
	out, _ = searchPage(dashCtx(tok, true, b))
	html = renderSection(t, "listing_submit", out.Blocks[0].Content)
	if !strings.Contains(html, "Step 2 of 2") || strings.Contains(html, "Step 1 of 2") {
		t.Errorf("preview step wrong: %s", html)
	}
}
