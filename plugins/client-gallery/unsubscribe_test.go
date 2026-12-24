package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var unsubToken = strings.Repeat("ab", 32)

func TestUnsubSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlUnsubCode, sqlUnsub} {
		assertGuardWords(t, q)
	}
}

// unsubFake answers both token statements with the gallery code, or null when known is false.
func unsubFake(t *testing.T, known bool) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if known && (c.sql == sqlUnsubCode || c.sql == sqlUnsub) {
			return `"` + doorCode + `"`, nil
		}
		return "null", nil
	}
	return h
}

func unsubGet(t *testing.T, token string) sdk.HTTPResponse {
	t.Helper()
	return publicGet(t, "/unsubscribe/{token}", map[string]string{"token": token}, nil)
}

func unsubPost(t *testing.T, token, body string) sdk.HTTPResponse {
	t.Helper()
	return publicPost(t, "/unsubscribe/{token}", map[string]string{"token": token}, body, nil, "addr-1")
}

// TestUnsubGetChangesNothing checks GET only reads and redirects to the confirm view.
func TestUnsubGetChangesNothing(t *testing.T) {
	h := unsubFake(t, true)
	res := unsubGet(t, unsubToken)
	wantRedirect(t, res, "/g/"+doorCode+"?view=unsubscribe-"+unsubToken, false)
	if len(h.fnCalls(sdk.FnDBExec)) != 0 || len(h.fnCalls(sdk.FnDBQuery)) != 1 {
		t.Errorf("calls = %+v", h.calls)
	}
	if got := h.calls[0].args[0]; got != tokenHash(unsubToken) {
		t.Errorf("query arg = %v, want the token hash", got)
	}
}

// TestUnsubMalformedAndUnknown checks a malformed token calls nothing and an unknown one answers 404 with the plain text.
func TestUnsubMalformedAndUnknown(t *testing.T) {
	h := unsubFake(t, false)
	for _, tok := range []string{"short", strings.ToUpper(unsubToken), unsubToken + "0"} {
		if res := unsubGet(t, tok); res.Status != http.StatusNotFound {
			t.Errorf("GET %q = %d", tok, res.Status)
		}
		if res := unsubPost(t, tok, "x=1"); res.Status != http.StatusNotFound {
			t.Errorf("POST %q = %d", tok, res.Status)
		}
	}
	h.noCalls()
	for _, res := range []sdk.HTTPResponse{unsubGet(t, unsubToken), unsubPost(t, unsubToken, "x=1")} {
		if res.Status != http.StatusNotFound || res.Body != textUnsubGone {
			t.Errorf("unknown token = %d %q", res.Status, res.Body)
		}
	}
}

// TestUnsubPost checks a one-click post answers 200 and the form post redirects to the done view.
func TestUnsubPost(t *testing.T) {
	h := unsubFake(t, true)
	if res := unsubPost(t, unsubToken, "List-Unsubscribe=One-Click"); res.Status != http.StatusOK || res.Body != "Reminders stopped." {
		t.Errorf("one-click = %d %q", res.Status, res.Body)
	}
	wantRedirect(t, unsubPost(t, unsubToken, "confirm=1"), "/g/"+doorCode+"?view=unsubscribed", false)
	if n := len(h.fnCalls(sdk.FnDBQuery)); n != 2 {
		t.Errorf("%d statements, want 2", n)
	}
	if res := unsubPost(t, unsubToken, ""); res.Status != http.StatusSeeOther {
		t.Errorf("empty form = %d", res.Status)
	}
}

// TestUnsubPageViews checks the confirm and done views show the notice, never tiles and no further db call, also for a closed gallery.
func TestUnsubPageViews(t *testing.T) {
	for _, closed := range []bool{false, true} {
		h := newPageFake(t, 50, map[string]any{"closed": closed})
		b := blockOf(t, h.render(map[string]string{"view": "unsubscribe-" + unsubToken}, nil))
		if b.Type != sectionDoor || b.Content["unsubscribe_action"] != unsubAction+unsubToken || b.Content["notice"] != textUnsubAsk || b.Content["tiles"] != nil {
			t.Errorf("confirm view (closed %v) = %+v", closed, b)
		}
		b = blockOf(t, h.render(map[string]string{"view": "unsubscribed"}, nil))
		if b.Type != sectionDoor || b.Content["notice"] != textUnsubDone || b.Content["unsubscribe_action"] != nil {
			t.Errorf("done view (closed %v) = %+v", closed, b)
		}
		if n := len(h.fnCalls(sdk.FnDBQuery)); n != 2 || h.count(sdk.FnMediaList) != 0 || h.count(sdk.FnMediaSign) != 0 {
			t.Errorf("calls = %d queries, %d media", n, h.count(sdk.FnMediaList)+h.count(sdk.FnMediaSign))
		}
	}
	h := newPageFake(t, 50, nil)
	if b := blockOf(t, h.render(map[string]string{"view": "unsubscribe-nothex"}, nil)); b.Content["unsubscribe_action"] != nil {
		t.Errorf("malformed token made a form: %+v", b)
	}
}

// TestUnsubOneClickBodies checks an RFC 8058 sender's post stops the reminders whatever its body type.
func TestUnsubOneClickBodies(t *testing.T) {
	multipart := "--b\r\nContent-Disposition: form-data; name=\"List-Unsubscribe\"\r\n\r\nOne-Click\r\n--b--\r\n"
	for name, hdr := range map[string]map[string]string{
		"multipart": {"content-type": "multipart/form-data; boundary=b"},
		"none":      {},
		"text":      {"content-type": "text/plain"},
	} {
		h := unsubFake(t, true)
		res, err := serve(sdk.HTTPRequest{
			Method: http.MethodPost, Path: "/unsubscribe/{token}", Pattern: "/unsubscribe/{token}",
			PathValues: map[string]string{"token": unsubToken}, Body: multipart, Headers: hdr, AddrKey: "addr-1",
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != http.StatusOK || res.Body != "Reminders stopped." || len(h.fnCalls(sdk.FnDBQuery)) != 1 {
			t.Errorf("%s = %d %q, %d statements", name, res.Status, res.Body, len(h.fnCalls(sdk.FnDBQuery)))
		}
	}
}
