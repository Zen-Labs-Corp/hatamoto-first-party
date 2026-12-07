package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// fbHost serves settings, entities.get from byPath and kv, and records every
// db.exec call for inserts().
type fbHost struct {
	*fakeHost
	kv *kvStore
}

func newFBHost(t *testing.T, settingsJSON string, byPath map[string]entity) *fbHost {
	t.Helper()
	fixedNow(t, "2026-03-01T10:00:30Z")
	h := &fbHost{kv: newKV()}
	h.fakeHost = newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(settingsJSON), out)
		case sdk.FnEntitiesGet:
			p, _ := c.Args["path"].(string)
			e, ok := byPath[p]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			b, _ := json.Marshal(e)
			return json.Unmarshal(b, out)
		case "db.exec":
			return nil
		}
		return h.kv.reply(c, out)
	})
	return h
}

func (h *fbHost) inserts() []call {
	var out []call
	for _, c := range h.calls {
		if c.Fn == "db.exec" {
			out = append(out, c)
		}
	}
	return out
}

func docAt(id, p string) entity {
	e := page(id, strings.Trim(p, "/"), "", "Doc "+id, "", "")
	e.Path = p
	e.URL = "https://docs.example" + p
	return e
}

func post(form url.Values, headers map[string]string) sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/feedback", Body: form.Encode(), Headers: headers})
	return res
}

func vote(p, v string) url.Values { return url.Values{"path": {p}, "vote": {v}} }

func wantSee(t *testing.T, res sdk.HTTPResponse, loc string) {
	t.Helper()
	if res.Status != 303 || res.Headers["Location"] != loc || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("got %d %v, want 303 %q", res.Status, res.Headers, loc)
	}
}

func TestFeedbackStores(t *testing.T) {
	h := newFBHost(t, `{}`, map[string]entity{"/docs/a": docAt("1", "/docs/a"), "/docs/a/": docAt("1", "/docs/a")})

	wantSee(t, post(vote("/docs/a", "yes"), nil), "/docs/a?fb=thanks")
	if in := h.inserts(); len(in) != 1 || in[0].sql() != sqlInsert || fmt.Sprint(in[0].params()) != "[/docs/a yes <nil>]" {
		t.Fatalf("inserts %+v", in)
	}

	wantSee(t, post(vote("/docs/a?x=1", "yes"), nil), "/docs/a?x=1&fb=thanks")
	if got := h.calls[len(h.calls)-1]; got.Fn != "db.exec" {
		t.Fatalf("last call %+v", got)
	}
	wantSee(t, post(vote("/docs/a/", "yes"), nil), "/docs/a/?fb=thanks")
	if p := h.inserts()[2].params(); p[0] != "/docs/a" {
		t.Fatalf("page_path %v must be the entity path", p[0])
	}

	n := len(h.inserts())
	form := vote("/docs/a", "no")
	form.Set("comment", "  Too short  ")
	wantSee(t, post(form, nil), "/docs/a?fb=thanks")
	if p := h.inserts()[n].params(); p[1] != "no" || p[2] != "Too short" {
		t.Fatalf("params %v", p)
	}

	form = vote("/docs/a", "yes")
	form.Set("comment", "ignored")
	post(form, nil)
	if p := h.inserts()[n+1].params(); p[2] != nil {
		t.Fatalf("a yes vote keeps no comment: %v", p)
	}

	form = vote("/docs/a", "no")
	form.Set("comment", strings.Repeat("x", 1000))
	wantSee(t, post(form, nil), "/docs/a?fb=thanks")
	if p := h.inserts()[n+2].params(); len(p[2].(string)) != 1000 {
		t.Fatalf("1000 bytes must be stored whole")
	}

	before := len(h.inserts())
	form.Set("comment", strings.Repeat("x", 1001))
	wantSee(t, post(form, nil), "/docs/a?fb=error")
	if len(h.inserts()) != before {
		t.Fatal("1001 bytes must store nothing")
	}

	form.Set("comment", "   ")
	post(form, nil)
	if p := h.inserts()[before].params(); p[2] != nil {
		t.Fatalf("blank comment is NULL: %v", p)
	}
}

func TestFeedbackCommentSettingOff(t *testing.T) {
	h := newFBHost(t, `{"feedback_comment":false}`, map[string]entity{"/a": docAt("1", "/a")})
	form := vote("/a", "no")
	form.Set("comment", "words")
	wantSee(t, post(form, nil), "/a?fb=thanks")
	if p := h.inserts()[0].params(); p[1] != "no" || p[2] != nil {
		t.Fatalf("params %v", p)
	}
}

func TestFeedbackRefusals(t *testing.T) {
	draft, other := docAt("2", "/draft"), docAt("3", "/page")
	draft.Status = "draft"
	other.SchemaSlug = "page"
	noHost := docAt("4", "/nohost")
	noHost.URL = "/nohost"
	byPath := map[string]entity{"/a": docAt("1", "/a"), "/draft": draft, "/page": other, "/nohost": noHost}

	tests := []struct {
		name    string
		path    string
		vote    string
		headers map[string]string
		stored  bool
	}{
		{"cross-site", "/a", "yes", map[string]string{"sec-fetch-site": "cross-site"}, false},
		{"same-origin", "/a", "yes", map[string]string{"sec-fetch-site": "same-origin", "origin": "https://other.example"}, true},
		{"same-site without origin", "/a", "yes", map[string]string{"sec-fetch-site": "same-site"}, false},
		{"none without origin", "/a", "yes", map[string]string{"sec-fetch-site": "none"}, false},
		{"matching origin", "/a", "yes", map[string]string{"origin": "https://docs.example"}, true},
		{"matching origin, same-site", "/a", "yes", map[string]string{"sec-fetch-site": "same-site", "origin": "https://DOCS.example"}, true},
		{"other origin", "/a", "yes", map[string]string{"origin": "https://evil.example"}, false},
		{"origin null", "/a", "yes", map[string]string{"origin": "null"}, false},
		{"no headers", "/a", "yes", nil, true},
		{"url without host, any origin", "/nohost", "yes", map[string]string{"origin": "https://evil.example"}, true},
		{"bad vote", "/a", "maybe", nil, false},
		{"missing vote", "/a", "", nil, false},
		{"unknown path", "/missing", "yes", nil, false},
		{"draft", "/draft", "yes", nil, false},
		{"other type", "/page", "yes", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newFBHost(t, `{}`, byPath)
			res := post(vote(tc.path, tc.vote), tc.headers)
			want := tc.path + "?fb=error"
			if tc.stored {
				want = tc.path + "?fb=thanks"
			}
			wantSee(t, res, want)
			if got := len(h.inserts()) == 1; got != tc.stored {
				t.Fatalf("stored %v, want %v", got, tc.stored)
			}
		})
	}
}

func TestFeedbackCrossSiteMakesNoHostCall(t *testing.T) {
	h := newFBHost(t, `{}`, nil)
	post(vote("/a", "yes"), map[string]string{"sec-fetch-site": "cross-site"})
	if len(h.calls) != 0 {
		t.Fatalf("calls %v", h.calls)
	}
}

func TestFeedbackRateLimit(t *testing.T) {
	byPath := map[string]entity{}
	for i := range 5 {
		p := fmt.Sprintf("/p%d", i)
		byPath[p] = docAt(fmt.Sprint(i), p)
	}
	h := newFBHost(t, `{}`, byPath)
	for i := range 20 {
		post(vote("/p0", "yes"), nil)
		if len(h.inserts()) != i+1 {
			t.Fatalf("post %d stored %d", i+1, len(h.inserts()))
		}
	}
	wantSee(t, post(vote("/p0", "yes"), nil), "/p0?fb=thanks")
	if len(h.inserts()) != 20 {
		t.Fatal("21st vote on one page must store nothing")
	}
	// The next minute counts afresh.
	fixedNow(t, "2026-03-01T10:01:00Z")
	post(vote("/p0", "yes"), nil)
	if len(h.inserts()) != 21 {
		t.Fatal("a new minute must store again")
	}

	// Site wide: 60 per minute over several pages.
	h = newFBHost(t, `{}`, byPath)
	for i := range 60 {
		post(vote(fmt.Sprintf("/p%d", 1+i%4), "no"), nil)
	}
	if len(h.inserts()) != 60 {
		t.Fatalf("stored %d of 60", len(h.inserts()))
	}
	wantSee(t, post(vote("/p1", "yes"), nil), "/p1?fb=thanks")
	if len(h.inserts()) != 60 {
		t.Fatal("61st post must store nothing")
	}
	for k, ttl := range h.kv.ttl {
		if ttl != 120 {
			t.Fatalf("%s ttl %d", k, ttl)
		}
	}

	// An unknown path counts only against the site.
	h = newFBHost(t, `{}`, byPath)
	wantSee(t, post(vote("/nowhere", "yes"), nil), "/nowhere?fb=error")
	if len(h.kv.data) != 1 {
		t.Fatalf("keys %v", h.kv.data)
	}
	for k := range h.kv.data {
		if !strings.HasPrefix(k, "rl:site:") {
			t.Fatalf("unknown path wrote %q", k)
		}
	}
}

func TestFeedbackRateLimitFailsOpen(t *testing.T) {
	e := docAt("1", "/a")
	h := newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		case sdk.FnEntitiesGet:
			b, _ := json.Marshal(e)
			return json.Unmarshal(b, out)
		case "db.exec":
			return nil
		}
		return errors.New("kv down")
	})
	wantSee(t, post(vote("/a", "yes"), nil), "/a?fb=thanks")
	if h.count("db.exec") != 1 {
		t.Fatal("a kv failure must not block a vote")
	}
}

func TestFeedbackDBErrorIsFbError(t *testing.T) {
	e := docAt("1", "/a")
	newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		case sdk.FnEntitiesGet:
			b, _ := json.Marshal(e)
			return json.Unmarshal(b, out)
		case "db.exec":
			return errors.New("down")
		}
		return nil
	})
	wantSee(t, post(vote("/a", "yes"), nil), "/a?fb=error")
}

func TestFeedbackLocationSafe(t *testing.T) {
	newFBHost(t, `{}`, map[string]entity{"/": docAt("1", "/")})
	for _, p := range []string{"//evil.example", "/\\evil", "http://evil.example", "/a\x01", "/a b", "", "evil"} {
		res := post(vote(p, "yes"), nil)
		loc := res.Headers["Location"]
		if res.Status != 303 || loc != "/?fb=error" && loc != "/?fb=thanks" {
			t.Errorf("%q must fall back to /, got %d %q", p, res.Status, loc)
		}
	}
}

func TestFeedbackBodyTooLarge(t *testing.T) {
	h := newFBHost(t, `{}`, nil)
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/feedback", Body: strings.Repeat("a", 8193)})
	if res.Status != 413 {
		t.Fatalf("got %d", res.Status)
	}
	res, _ = serve(sdk.HTTPRequest{Method: "POST", Pattern: "/feedback", BodyB64: "AAAA"})
	if res.Status != 413 || len(h.calls) != 0 {
		t.Fatalf("got %d, calls %v", res.Status, h.calls)
	}
}

func TestFeedbackReadsNoVisitorData(t *testing.T) {
	h := newFBHost(t, `{}`, map[string]entity{"/a": docAt("1", "/a")})
	secrets := map[string]string{
		"user-agent": "UA-SECRET", "x-forwarded-for": "203.0.113.77", "referer": "https://ref.example/SECRET", "cookie": "sid=SECRET",
	}
	post(vote("/a", "yes"), secrets)
	raw, _ := json.Marshal(h.calls)
	for k, v := range secrets {
		if strings.Contains(string(raw), v) || strings.Contains(string(raw), "SECRET") {
			t.Fatalf("%s leaked into a host call", k)
		}
	}
	src, err := os.ReadFile("feedback.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{`"referer"`, `"cookie"`, `"user-agent"`, `"x-forwarded-for"`, "RemoteAddr"} {
		if strings.Contains(string(src), banned) {
			t.Fatalf("feedback.go reads %s", banned)
		}
	}
}
