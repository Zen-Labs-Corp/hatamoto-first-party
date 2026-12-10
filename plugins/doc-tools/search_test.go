package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// searchHost serves settings, docs (one list page) and kv.
func searchHost(t *testing.T, settingsJSON string, docs []entity) (*fakeHost, *kvStore) {
	t.Helper()
	kv := newKV()
	f := newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(settingsJSON), out)
		case sdk.FnEntitiesList:
			b, _ := json.Marshal(map[string]any{"items": docs})
			return json.Unmarshal(b, out)
		}
		return kv.reply(c, out)
	})
	return f, kv
}

func search(q string, extra ...string) sdk.HTTPResponse {
	query := map[string][]string{"q": {q}}
	for i := 0; i+1 < len(extra); i += 2 {
		query[extra[i]] = []string{extra[i+1]}
	}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/search", Query: query})
	return res
}

func decodeSearch(t *testing.T, res sdk.HTTPResponse) searchReply {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(res.Body))
	dec.DisallowUnknownFields()
	var out searchReply
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("body %q: %v", res.Body, err)
	}
	return out
}

func page(id, slug, parent, name, desc, content string) entity {
	e := withBody(doc(id, slug, parent), desc, content)
	e.Name = name
	return e
}

func TestSearchPublishedOnly(t *testing.T) {
	draft := page("2", "b", "", "Backup draft", "", "")
	withheld := page("3", "c", "", "Backup withheld", "", "")
	other := page("4", "d", "", "Backup page", "", "")
	draft.Status = "draft"
	withheld.BodyWithheld = true
	other.SchemaSlug = "page"
	searchHost(t, `{}`, []entity{page("1", "a", "", "Backup", "", ""), draft, withheld, other})
	got := decodeSearch(t, search("backup"))
	if len(got.Results) != 1 || got.Results[0].Path != "/a" {
		t.Fatalf("got %+v", got.Results)
	}
}

func TestSearchLimitsAndShape(t *testing.T) {
	var docs []entity
	for i := range 15 {
		docs = append(docs, page("id"+string(rune('a'+i)), "s"+string(rune('a'+i)), "", "Backup "+string(rune('a'+i)),
			"", strings.Repeat("backup words go on ", 40)))
	}
	searchHost(t, `{}`, docs)
	res := search("backup", "limit", "50")
	got := decodeSearch(t, res)
	if len(got.Results) != 10 {
		t.Fatalf("limit 50 gave %d rows", len(got.Results))
	}
	for _, r := range got.Results {
		if utf8.RuneCountInString(r.Excerpt) > 160 || r.Excerpt == "" {
			t.Fatalf("excerpt %q", r.Excerpt)
		}
		if r.Group != "guide" && r.Group != "reference" && r.Group != "other" {
			t.Fatalf("group %q", r.Group)
		}
	}
	var raw struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.Body), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Results[0]) != 5 {
		t.Fatalf("keys %v", raw.Results[0])
	}
	if got.AllURL != "/search?type=doc&q=backup" {
		t.Fatalf("all_url %q", got.AllURL)
	}
	if res.Headers["Cache-Control"] != "public, max-age=60" {
		t.Fatalf("headers %v", res.Headers)
	}
	if len(decodeSearch(t, search("backup", "limit", "3")).Results) != 3 {
		t.Fatal("limit 3 must give 3 rows")
	}

	long := strings.Repeat("x", 150)
	got = decodeSearch(t, search(long))
	q, _ := url.ParseQuery(strings.TrimPrefix(got.AllURL, "/search?"))
	if q.Get("q") != long[:100] || q.Get("type") != "doc" {
		t.Fatalf("all_url %q", got.AllURL)
	}
}

func TestSearchEmptyQuery(t *testing.T) {
	f, _ := searchHost(t, `{}`, nil)
	for _, q := range []string{"", "   "} {
		res := search(q)
		if res.Status != 200 || res.Body != `{"results":[],"all_url":""}` {
			t.Fatalf("q %q: %d %q", q, res.Status, res.Body)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("empty query made host calls: %v", f.calls)
	}
}

func TestSearchBodyWord(t *testing.T) {
	searchHost(t, `{}`, []entity{
		page("1", "a", "", "Operations", "How to run it", "<p>Rotate the zebrafish key every month.</p>"),
	})
	got := decodeSearch(t, search("ZEBRAFISH"))
	if len(got.Results) != 1 || !strings.Contains(got.Results[0].Excerpt, "zebrafish") {
		t.Fatalf("got %+v", got.Results)
	}
}

func TestSearchSection(t *testing.T) {
	searchHost(t, `{}`, []entity{
		withNav(page("1", "ops", "", "Operations", "", ""), "Operating it"),
		page("2", "backup", "1", "Backup", "", ""),
		page("3", "intro", "", "Intro backup", "", ""),
	})
	got := decodeSearch(t, search("backup"))
	if len(got.Results) != 2 {
		t.Fatalf("got %+v", got.Results)
	}
	by := map[string]searchResult{}
	for _, r := range got.Results {
		by[r.Path] = r
	}
	if by["/backup"].Section != "Operating it" || by["/intro"].Section != "" {
		t.Fatalf("sections %+v", by)
	}
}

func withNav(e entity, nav string) entity {
	e.Attributes["nav_title"] = nav
	return e
}

func TestSearchGroup(t *testing.T) {
	searchHost(t, `{}`, []entity{
		page("1", "reference", "", "Reference", "", ""),
		page("2", "flags", "1", "Flags zeta", "", ""),
		page("3", "guides", "", "Guides", "", ""),
		page("4", "start", "3", "Start zeta", "", ""),
		page("5", "about", "", "About zeta", "", ""),
	})
	groups := map[string]string{}
	for _, r := range decodeSearch(t, search("zeta")).Results {
		groups[r.Path] = r.Group
	}
	if groups["/flags"] != "reference" || groups["/start"] != "guide" || groups["/about"] != "other" {
		t.Fatalf("groups %v", groups)
	}
}

func TestSchemaSlugSetting(t *testing.T) {
	f, _ := searchHost(t, `{"schema_slug":"guide"}`, []entity{page("1", "a", "", "Backup", "", "")})
	got := decodeSearch(t, search("backup"))
	if !strings.HasPrefix(got.AllURL, "/search?type=guide&q=") {
		t.Fatalf("all_url %q", got.AllURL)
	}
	for _, c := range f.calls {
		if c.Fn == sdk.FnEntitiesList && c.Args["schema_slug"] != "guide" {
			t.Fatalf("list args %v", c.Args)
		}
	}
	if len(got.Results) != 0 {
		t.Fatalf("doc of schema doc must not match slug guide: %+v", got.Results)
	}
}

func TestSearchRanking(t *testing.T) {
	searchHost(t, `{}`, []entity{
		page("1", "a", "", "Misc", "", "<p>backup restore notes</p>"),
		page("2", "b", "", "Backup and restore", "", ""),
		page("3", "c", "", "Zeta", "About backup and restore", ""),
		page("4", "d", "", "Backup only", "", ""),
	})
	var paths []string
	for _, r := range decodeSearch(t, search("backup restore")).Results {
		paths = append(paths, r.Path)
	}
	if strings.Join(paths, ",") != "/b,/c,/a" {
		t.Fatalf("order %v", paths)
	}
}

func TestSearchNonASCII(t *testing.T) {
	searchHost(t, `{}`, []entity{page("1", "a", "", "\u00dcber den Start", "", "<p>caf\u00e9 au lait</p>")})
	if got := decodeSearch(t, search("\u00fcber")); len(got.Results) != 1 {
		t.Fatalf("got %+v", got.Results)
	}
	got := decodeSearch(t, search("CAF\u00c9"))
	if len(got.Results) != 1 || !utf8.ValidString(got.Results[0].Excerpt) {
		t.Fatalf("got %+v", got.Results)
	}
}

func TestSearchIndexErrorFailsOpen(t *testing.T) {
	newFakeHost(t, func(call, any) error { return errors.New("down") })
	res := search("backup")
	if res.Status != 200 || !bytes.Contains([]byte(res.Body), []byte(`"results":[]`)) {
		t.Fatalf("got %d %q", res.Status, res.Body)
	}
}

func TestExcerptWindow(t *testing.T) {
	text := strings.Repeat("alpha beta ", 30) + "needle " + strings.Repeat("gamma delta ", 30)
	got := excerpt(indexEntry{Text: text}, []string{"needle"})
	if !strings.Contains(got, "needle") || utf8.RuneCountInString(got) > 160 || strings.HasPrefix(got, "lpha") {
		t.Fatalf("excerpt %q", got)
	}
	if got := excerpt(indexEntry{Text: "Short desc", DescLen: 10}, []string{"zzz"}); got != "Short desc" {
		t.Fatalf("got %q", got)
	}
}

// kvGets counts the kv.get calls for one key.
func kvGets(f *fakeHost, key string) int {
	n := 0
	for _, c := range f.calls {
		if c.Fn == "kv.get" && c.Args["key"] == key {
			n++
		}
	}
	return n
}

// liveHost is a search host whose settings and docs can change between requests.
func liveHost(t *testing.T, settings *string, docs *[]entity) (*fakeHost, *kvStore) {
	t.Helper()
	kv := newKV()
	f := newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(*settings), out)
		case sdk.FnEntitiesList:
			b, _ := json.Marshal(map[string]any{"items": *docs})
			return json.Unmarshal(b, out)
		}
		return kv.reply(c, out)
	})
	return f, kv
}

func TestSearchNoMatch(t *testing.T) {
	searchHost(t, `{}`, []entity{page("1", "a", "", "Backup", "Keep copies", "<p>restore</p>")})
	for _, state := range []string{"cold", "warm"} {
		res := search("zzzqqq")
		got := decodeSearch(t, res)
		if res.Status != 200 || len(got.Results) != 0 || got.AllURL == "" || !strings.Contains(res.Body, `"results":[]`) {
			t.Fatalf("%s: status %d body %s", state, res.Status, res.Body)
		}
	}
}

func TestSearchWarmUsesMemory(t *testing.T) {
	f, _ := searchHost(t, `{}`, []entity{
		page("1", "a", "", "Backup", "Keep copies", "<p>restore</p>"),
		page("2", "b", "", "Restore", "", "<p>backup steps</p>"),
	})
	search("backup") // cold: builds and stores
	before := len(f.calls)
	got := decodeSearch(t, search("backup"))
	if len(got.Results) != 2 {
		t.Fatalf("got %+v", got.Results)
	}
	var fns []string
	for _, c := range f.calls[before:] {
		fn := c.Fn
		if fn == "kv.get" {
			fn += " " + c.Args["key"].(string)
		}
		fns = append(fns, fn)
	}
	if want := []string{sdk.FnSettingsGet, "kv.get idx:meta"}; !reflect.DeepEqual(fns, want) {
		t.Fatalf("warm search made %v, want %v", fns, want)
	}
}

func TestSearchMetaExpiryRebuilds(t *testing.T) {
	settings := `{}`
	docs := []entity{page("1", "a", "", "Backup", "", ""), page("2", "b", "", "Gone", "", "")}
	f, kv := liveHost(t, &settings, &docs)
	search("backup")
	if got := decodeSearch(t, search("gone")); len(got.Results) != 1 {
		t.Fatalf("warm: %+v", got.Results)
	}
	lists := f.count(sdk.FnEntitiesList)
	delete(kv.data, "idx:meta") // the 300 s expiry
	docs = []entity{page("1", "a", "", "Backup", "", ""), page("3", "z", "", "Zebra", "", "")}
	if got := decodeSearch(t, search("zebra")); len(got.Results) != 1 || got.Results[0].Path != "/z" {
		t.Fatalf("new doc: %+v", got.Results)
	}
	if n := f.count(sdk.FnEntitiesList) - lists; n != 1 {
		t.Fatalf("%d list calls after expiry, want 1", n)
	}
	if got := decodeSearch(t, search("gone")); len(got.Results) != 0 {
		t.Fatalf("unpublished doc still found: %+v", got.Results)
	}
}

func TestSearchNewVersionReadsShards(t *testing.T) {
	f, _ := searchHost(t, `{}`, []entity{page("1", "a", "", "Backup", "", "")})
	search("backup")
	// Another instance rewrites the index.
	storeIndex("doc", []indexEntry{{ID: "9", Title: "Zebra", Path: "/z", Text: "zebra", Group: "other"}})
	lists, reads := f.count(sdk.FnEntitiesList), kvGets(f, "idx:0")
	got := decodeSearch(t, search("zebra"))
	if len(got.Results) != 1 || got.Results[0].Path != "/z" {
		t.Fatalf("got %+v", got.Results)
	}
	if n := kvGets(f, "idx:0") - reads; n != 1 {
		t.Fatalf("%d shard reads, want 1", n)
	}
	if n := f.count(sdk.FnEntitiesList) - lists; n != 0 {
		t.Fatalf("%d list calls, want 0", n)
	}
}

func TestSearchSlugChangeMissesCache(t *testing.T) {
	settings := `{}`
	docs := []entity{page("1", "a", "", "Backup", "", "")}
	f, _ := liveHost(t, &settings, &docs)
	search("backup")
	lists := f.count(sdk.FnEntitiesList)
	settings = `{"schema_slug":"guide"}`
	if got := decodeSearch(t, search("backup")); len(got.Results) != 0 {
		t.Fatalf("got %+v", got.Results)
	}
	if n := f.count(sdk.FnEntitiesList) - lists; n != 1 {
		t.Fatalf("%d list calls after a slug change, want 1", n)
	}
}
