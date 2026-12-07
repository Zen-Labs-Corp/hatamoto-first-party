package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// mdHost serves entities.get from byPath (anything else is not_found),
// settings from settingsJSON and kv from the store.
func mdHost(t *testing.T, settingsJSON string, byPath map[string]entity) (*fakeHost, *kvStore) {
	t.Helper()
	kv := newKV()
	f := newFakeHost(t, func(c call, out any) error {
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
		}
		return kv.reply(c, out)
	})
	return f, kv
}

func getMD(p string) sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/md", Query: map[string][]string{"path": {p}}})
	return res
}

func mdCount(kv *kvStore) int {
	n := 0
	for k := range kv.data {
		if strings.HasPrefix(k, "md1:") {
			n++
		}
	}
	return n
}

func TestMarkdownRoute200(t *testing.T) {
	body := readTestdata(t, "doc.html")
	e := page("1", "backup", "", "Back up and restore", "Take a full backup and restore it.", body)
	e.Path = "/docs/backup"
	e.UpdatedAt = "2026-01-01T00:00:00Z"
	mdHost(t, `{}`, map[string]entity{"/docs/backup": e})
	res := getMD("/docs/backup")
	want := toMarkdown("Back up and restore", "Take a full backup and restore it.", body)
	if res.Status != 200 || res.Body != want {
		t.Fatalf("got %d %q", res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/markdown; charset=utf-8" || res.Headers["Cache-Control"] != "public, max-age=60" {
		t.Fatalf("headers %v", res.Headers)
	}
}

func TestMarkdownCache(t *testing.T) {
	e := page("1", "a", "", "A", "d", "<p>one</p>")
	e.UpdatedAt = "v1"
	f, kv := mdHost(t, `{}`, map[string]entity{"/a": e})
	first, second := getMD("/a"), getMD("/a")
	if first.Body != second.Body || f.count("kv.set") != 1 {
		t.Fatalf("kv.set %d, bodies %q %q", f.count("kv.set"), first.Body, second.Body)
	}
	if kv.ttl["md1:1"] != 86400 {
		t.Fatalf("ttl %v", kv.ttl)
	}
	var v struct{ U, MD string }
	_ = json.Unmarshal(kv.data["md1:1"], &v)
	if v.U != "v1" || v.MD != first.Body {
		t.Fatalf("cached %+v", v)
	}
}

func TestMarkdownKVFailureStillAnswers(t *testing.T) {
	e := page("1", "a", "", "A", "", "<p>two</p>")
	newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		case sdk.FnEntitiesGet:
			b, _ := json.Marshal(e)
			return json.Unmarshal(b, out)
		}
		return errors.New("kv down")
	})
	if res := getMD("/a"); res.Status != 200 || !strings.Contains(res.Body, "two") {
		t.Fatalf("got %d %q", res.Status, res.Body)
	}
}

func TestMarkdownCacheMissOnUpdate(t *testing.T) {
	e := page("1", "a", "", "A", "", "<p>one</p>")
	e.UpdatedAt = "v1"
	byPath := map[string]entity{"/a": e}
	f, kv := mdHost(t, `{}`, byPath)
	getMD("/a")
	e.UpdatedAt = "v2"
	byPath["/a"] = e
	getMD("/a")
	if f.count("kv.set") != 2 || mdCount(kv) != 1 {
		t.Fatalf("kv.set %d keys %d", f.count("kv.set"), mdCount(kv))
	}
	if getMD("/a"); f.count("kv.set") != 2 {
		t.Fatal("the overwritten entry must hit")
	}
}

func TestMarkdownHugeNotCached(t *testing.T) {
	e := page("1", "a", "", "A", "", "<p>"+strings.Repeat("word ", 20000)+"</p>")
	_, kv := mdHost(t, `{}`, map[string]entity{"/a": e})
	if res := getMD("/a"); res.Status != 200 || mdCount(kv) != 0 {
		t.Fatalf("status %d keys %d", res.Status, mdCount(kv))
	}
}

func TestMarkdownRefuses(t *testing.T) {
	draft := page("2", "b", "", "B", "", "")
	withheld := page("3", "c", "", "C", "", "")
	other := page("4", "d", "", "D", "", "")
	draft.Status = "draft"
	withheld.BodyWithheld = true
	other.SchemaSlug = "page"
	f, kv := mdHost(t, `{}`, map[string]entity{
		"/a": page("1", "a", "", "A", "", ""), "/b": draft, "/c": withheld, "/d": other,
	})
	for _, p := range []string{"/b", "/c", "/d", "/missing", "//x", "/a?x=1", "/a#top", "", "relative"} {
		res := getMD(p)
		if res.Status != 404 || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("%q: %d %v", p, res.Status, res.Headers)
		}
	}
	if f.count("kv.set") != 0 || mdCount(kv) != 0 {
		t.Fatal("a refusal must not write kv")
	}
}

func TestMarkdownLookupErrorIs404(t *testing.T) {
	newFakeHost(t, func(call, any) error { return errors.New("down") })
	if res := getMD("/a"); res.Status != 404 {
		t.Fatalf("got %d", res.Status)
	}
}

func TestSchemaSlugSettingMD(t *testing.T) {
	e := page("1", "a", "", "A", "", "<p>x</p>")
	e.SchemaSlug = "guide"
	mdHost(t, `{"schema_slug":"guide"}`, map[string]entity{"/a": e})
	if res := getMD("/a"); res.Status != 200 {
		t.Fatalf("guide doc with slug guide: %d", res.Status)
	}
	mdHost(t, `{}`, map[string]entity{"/a": e})
	if res := getMD("/a"); res.Status != 404 {
		t.Fatalf("guide doc with default slug: %d", res.Status)
	}
}
