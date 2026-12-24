package main

import (
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPickSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlPick, sqlUnpick, sqlPickCount, sqlOpenGallery} {
		assertGuardWords(t, q)
	}
	for _, q := range []string{sqlPick, sqlUnpick} {
		if strings.Contains(strings.ToLower(q), "count(*)") {
			t.Error("the limit must not be checked by counting rows")
		}
	}
}

// pickPost posts a pick form for the fixture gallery.
func pickPost(t *testing.T, body, cookie string) sdk.HTTPResponse {
	t.Helper()
	var cookies map[string]string
	if cookie != "" {
		cookies = map[string]string{"s": cookie}
	}
	return publicPost(t, "/pick/{code}", map[string]string{"code": doorCode}, body, cookies, "")
}

// TestPickRouteRules checks the form rules: type, size, code shape, no body, no host call before a valid form.
func TestPickRouteRules(t *testing.T) {
	h := newFakeHost(t)
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/pick/{code}", PathValues: map[string]string{"code": doorCode},
		Body: "file=m1&on=1", Headers: map[string]string{"content-type": "application/json"}})
	if res.Status != 415 {
		t.Errorf("json: %d", res.Status)
	}
	if res := pickPost(t, "file="+strings.Repeat("x", 5000), ""); res.Status != 413 {
		t.Errorf("oversize: %d", res.Status)
	}
	res = publicPost(t, "/pick/{code}", map[string]string{"code": "BAD"}, "file=m1&on=1", nil, "")
	if res.Status != 404 {
		t.Errorf("bad code: %d", res.Status)
	}
	for _, body := range []string{"on=1", "file=m1", "file=m1&on=2", "file=" + strings.Repeat("x", 101) + "&on=1", "file=a%00b&on=1"} {
		res := pickPost(t, body, "")
		wantRedirect(t, res, "/g/"+doorCode, false)
		if res.Body != "" {
			t.Errorf("%q: body %q", body, res.Body)
		}
	}
	h.noCalls()
}

// TestPickBackTo checks where each kind of post returns to.
func TestPickBackTo(t *testing.T) {
	cases := []struct {
		form url.Values
		want string
	}{
		{url.Values{"at": {"file"}, "set": {"ceremony"}}, "/g/abc1234567?photo=m1&set=ceremony"},
		{url.Values{"at": {"file"}}, "/g/abc1234567?photo=m1"},
		{url.Values{"at": {"grid"}, "set": {"party"}, "page": {"3"}}, "/g/abc1234567?set=party&view=3#f-m1"},
		{url.Values{"at": {"grid"}, "set": {"party"}, "page": {"1"}}, "/g/abc1234567?set=party#f-m1"},
		{url.Values{"at": {"grid"}, "page": {"x"}}, "/g/abc1234567#f-m1"},
		{url.Values{"at": {"favourites"}, "set": {"party"}}, "/g/abc1234567?view=favourites"},
		{url.Values{"at": {"favourites"}, "near": {"m2"}}, "/g/abc1234567?view=favourites#f-m2"},
		{url.Values{"at": {"favourites"}, "near": {"m\x012"}}, "/g/abc1234567?view=favourites"},
		{url.Values{"at": {"other"}}, "/g/abc1234567"},
		{url.Values{}, "/g/abc1234567"},
		{url.Values{"at": {"file"}, "set": {"a&b=c"}}, "/g/abc1234567?photo=m1"},
		{url.Values{"at": {"file"}, "set": {"../x"}}, "/g/abc1234567?photo=m1"},
		{url.Values{"at": {"grid"}, "set": {"A"}}, "/g/abc1234567#f-m1"},
	}
	for _, c := range cases {
		res := backTo(doorCode, c.form, "m1")
		if res.Status != 303 || res.Headers["Location"] != c.want {
			t.Errorf("%v: %d %q, want %q", c.form, res.Status, res.Headers["Location"], c.want)
		}
	}
}

// TestFileAnchor checks anchors are always safe ids and never collide across prefixes.
func TestFileAnchor(t *testing.T) {
	const uuid = "0b6f3c1e-1d2a-4c55-9a3e-7f1d2c3b4a5e"
	if got := fileAnchor(uuid); got != "f-"+uuid {
		t.Errorf("uuid: %q", got)
	}
	safe := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	for _, id := range []string{"a b", "x#y", "%41", "ü"} {
		got := fileAnchor(id)
		if !strings.HasPrefix(got, "h-") || got != "h-"+hex.EncodeToString([]byte(id)) || !safe.MatchString(got) {
			t.Errorf("%q: %q", id, got)
		}
	}
	if fileAnchor("m1") == fileAnchor("6d31") || fileAnchor("m1") != "f-m1" {
		t.Error("anchors collide")
	}
}

// TestPickRouteWrites checks a valid post runs one pick statement with the resolved ids and redirects back; remove uses the other statement.
func TestPickRouteWrites(t *testing.T) {
	tok := strings.Repeat("d", 64)
	h := pickerFake(t, map[string]any{"visitor": 12}, 0)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlPick || c.sql == sqlUnpick {
			return `{"open":true,"changed":true,"count":3}`, nil
		}
		return inner(c)
	}
	res := pickPost(t, "file=m9&on=1&at=file&set=ceremony", tok)
	wantRedirect(t, res, "/g/abc1234567?photo=m9&set=ceremony", false)
	last := h.calls[len(h.calls)-1]
	if last.sql != sqlPick || last.args[0] != float64(5) || last.args[1] != float64(12) || last.args[2] != "m9" {
		t.Errorf("pick call = %+v", last)
	}
	pickPost(t, "file=m9&on=0", tok)
	if got := h.calls[len(h.calls)-1].sql; got != sqlUnpick {
		t.Errorf("remove ran %.40q", got)
	}
}

// TestPickRouteRefusalsWriteNothing checks door, preview and closed refusals redirect without a pick statement.
func TestPickRouteRefusalsWriteNothing(t *testing.T) {
	tok := strings.Repeat("e", 64)
	for _, g := range []map[string]any{{"session": false}, {"preview": true}, {"closed": true}} {
		h := pickerFake(t, g, 0)
		res := pickPost(t, "file=m9&on=1&at=grid", tok)
		wantRedirect(t, res, "/g/abc1234567#f-m9", false)
		for _, c := range h.calls {
			if c.sql == sqlPick || c.sql == sqlUnpick {
				t.Errorf("%v: wrote", g)
			}
		}
	}
}

// TestPickFullAnswer checks the limit CHECK is read as Full with the count, and other errors are errors.
func TestPickFullAnswer(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlPick:
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: new row for relation "cg_visitors" violates check constraint "cg_visitors_pick_cap"`}
		case sqlPickCount:
			return "50", nil
		}
		return "null", nil
	}
	res, err := pickFile(picker{Gallery: 1, Visitor: 2}, "m1", true)
	if err != nil || !res.Full || res.Count != 50 || res.Changed {
		t.Errorf("full: %+v %v", res, err)
	}
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: other"}
	}
	if _, err := pickFile(picker{Gallery: 1, Visitor: 2}, "m1", true); err == nil {
		t.Error("another database error was swallowed")
	}
}
