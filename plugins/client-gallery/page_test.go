package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const pageCodeFixture = "abc1234567"

// pageFake sets up a fake host for gallery pages: g is the gallery row (merged
// over defaults), files the count of the single set "ceremony" (set 7), plus a
// second set "party" (set 8).
type pageFake struct {
	*fakeHost
	g     map[string]any
	files int
}

func newPageFake(t *testing.T, files int, g map[string]any) *pageFake {
	h := &pageFake{fakeHost: newFakeHost(t), files: files}
	h.g = map[string]any{
		"id": 1, "title": "Smith wedding", "date": "2026-06-20", "access": "password", "closes_on": nil,
		"closed": false, "cover": "cover-1", "message": "Enjoy", "count": files,
		"sets":    []map[string]any{{"id": 7, "key": "ceremony", "label": "Ceremony"}, {"id": 8, "key": "party", "label": "Party"}},
		"session": false, "preview_left": nil,
	}
	for k, v := range g {
		h.g[k] = v
	}
	h.answer = h.respond
	return h
}

// respond answers the page queries.
func (h *pageFake) respond(c call) (string, error) {
	switch {
	case c.sql == sqlPageGallery:
		b, _ := json.Marshal(h.g)
		return string(b), nil
	case strings.Contains(c.sql, "pos >= $2::int"):
		offset := int(c.args[1].(float64))
		var files []map[string]any
		for i := offset; i < min(offset+120, h.files); i++ {
			files = append(files, map[string]any{"id": fmt.Sprintf("m%d", i), "name": fmt.Sprintf("f%d.jpg", i)})
		}
		b, _ := json.Marshal(map[string]any{"total": h.files, "files": files})
		return string(b), nil
	case strings.Contains(c.sql, "FROM cg_files f WHERE f.set_id"):
		var pos int
		if _, err := fmt.Sscanf(c.args[1].(string), "m%d", &pos); err != nil || pos >= h.files {
			return "null", nil
		}
		f := map[string]any{"pos": pos, "name": fmt.Sprintf("f%d.jpg", pos), "total": h.files, "prev": nil, "next": nil}
		if pos > 0 {
			f["prev"] = fmt.Sprintf("m%d", pos-1)
		}
		if pos+1 < h.files {
			f["next"] = fmt.Sprintf("m%d", pos+1)
		}
		b, _ := json.Marshal(f)
		return string(b), nil
	}
	return "null", nil
}

// render runs the page filter for /g/<code> and returns the page.
func (h *pageFake) render(query, cookies map[string]string) sdk.PageContext {
	h.t.Helper()
	p := sdk.PageContext{Path: "/g/" + pageCodeFixture, Entity: &sdk.EntitySummary{Slug: pageCodeFixture}, Query: query, Cookies: cookies}
	out, err := pageFilter(p)
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

// blockOf returns the plugin block of a page.
func blockOf(t *testing.T, p sdk.PageContext) sdk.Block {
	t.Helper()
	for _, b := range p.Blocks {
		if b.ID == mainBlockID {
			return b
		}
	}
	t.Fatalf("no plugin block in %+v", p.Blocks)
	return sdk.Block{}
}

// tilesOf returns the tiles of a grid block.
func tilesOf(b sdk.Block) []map[string]any {
	raw, _ := json.Marshal(b.Content["tiles"])
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

// galleryQuery returns the last sqlPageGallery call.
func galleryQuery(h *pageFake) call {
	h.t.Helper()
	var last call
	for _, c := range h.fnCalls(sdk.FnDBQuery) {
		if c.sql == sqlPageGallery {
			last = c
		}
	}
	if last.sql == "" {
		h.t.Fatal("no gallery query")
	}
	return last
}

func noMedia(t *testing.T, h *pageFake) {
	t.Helper()
	if n := h.count(sdk.FnMediaList) + h.count(sdk.FnMediaSign); n != 0 {
		t.Fatalf("%d media calls", n)
	}
}

// TestPageDoorOrGrid checks the door without a session, the grid with one and the grid in link mode (ISC-2).
func TestPageDoorOrGrid(t *testing.T) {
	h := newPageFake(t, 3, nil)
	b := blockOf(t, h.render(nil, nil))
	if b.Type != sectionDoor || b.Content["password"] != true || b.Content["email"] != false || b.Content["action"] != "/p/client-gallery/door/"+pageCodeFixture || b.Content["date"] != "20 June 2026" {
		t.Fatalf("door: %+v", b)
	}
	noMedia(t, h)
	if b := blockOf(t, h.render(map[string]string{"view": "wrong"}, nil)); b.Content["error"] != textWrong {
		t.Errorf("wrong: %+v", b.Content)
	}
	if b := blockOf(t, h.render(map[string]string{"view": "wait"}, nil)); b.Content["wait"] != textWait {
		t.Errorf("wait: %+v", b.Content)
	}
	tok := strings.Repeat("ab", 32)
	h.calls = nil
	h.g["session"] = true
	b = blockOf(t, h.render(nil, map[string]string{"s": tok}))
	if b.Type != sectionGrid || len(tilesOf(b)) != 3 {
		t.Fatalf("grid: %+v", b)
	}
	q := galleryQuery(h)
	if q.args[2] != tokenHash(tok) || q.args[3] != "" {
		t.Errorf("cookie hash args: %v", q.args)
	}
	h.g["session"], h.g["access"] = false, "link"
	if b := blockOf(t, h.render(nil, nil)); b.Type != sectionGrid {
		t.Errorf("link mode: %s", b.Type)
	}
}

// TestPageTileBudget checks a 600-file set makes no media.list and at most two media.sign calls (ISC-6).
func TestPageTileBudget(t *testing.T) {
	h := newPageFake(t, 600, map[string]any{"session": true})
	b := blockOf(t, h.render(nil, nil))
	tiles := tilesOf(b)
	if len(tiles) != 120 || b.Content["more_href"] != "/g/"+pageCodeFixture+"?view=2" || b.Content["cover"] == nil {
		t.Fatalf("tiles %d, content %+v", len(tiles), b.Content)
	}
	if h.count(sdk.FnMediaList) != 0 || h.count(sdk.FnMediaSign) != 2 {
		t.Fatalf("list %d sign %d", h.count(sdk.FnMediaList), h.count(sdk.FnMediaSign))
	}
	signs := h.fnCalls(sdk.FnMediaSign)
	if signs[0].raw["size"] != "thumbnail" || len(signs[0].raw["ids"].([]any)) != 120 || signs[1].raw["size"] != "large" || signs[0].raw["ttl_s"] != float64(3600) {
		t.Errorf("sign calls: %+v", signs)
	}
	// Page 2 of the set: no cover, one sign call, next page link keeps the set key only when asked.
	h.calls = nil
	b = blockOf(t, h.render(map[string]string{"set": "ceremony", "view": "2"}, nil))
	if h.count(sdk.FnMediaSign) != 1 || b.Content["cover"] != nil || b.Content["more_href"] != "/g/"+pageCodeFixture+"?set=ceremony&view=3" {
		t.Errorf("page 2: signs %d content %+v", h.count(sdk.FnMediaSign), b.Content)
	}
	// The last page has no more link.
	b = blockOf(t, h.render(map[string]string{"view": "5"}, nil))
	if b.Content["more_href"] != nil || len(tilesOf(b)) != 120 {
		t.Errorf("last page: %+v", b.Content)
	}
}

// TestPageSingleFile checks the single file page: one media.sign (large), prev and next from the database (ISC-9).
func TestPageSingleFile(t *testing.T) {
	h := newPageFake(t, 300, map[string]any{"session": true})
	b := blockOf(t, h.render(map[string]string{"set": "ceremony", "photo": "m130"}, nil))
	if b.Type != sectionFile || b.Content["index"] != float64(131) && b.Content["index"] != 131 {
		t.Fatalf("file: %+v", b)
	}
	if h.count(sdk.FnMediaSign) != 1 || h.fnCalls(sdk.FnMediaSign)[0].raw["size"] != "large" || h.count(sdk.FnMediaList) != 0 {
		t.Fatalf("calls: %+v", h.calls)
	}
	want := map[string]string{
		"prev_href": "/g/abc1234567?photo=m129&set=ceremony", "next_href": "/g/abc1234567?photo=m131&set=ceremony",
		"back_href": "/g/abc1234567?set=ceremony&view=2", "src": "/-/pm/t-m130",
	}
	for k, v := range want {
		if b.Content[k] != v {
			t.Errorf("%s = %v, want %s", k, b.Content[k], v)
		}
	}
	b = blockOf(t, h.render(map[string]string{"photo": "m0"}, nil))
	if _, has := b.Content["prev_href"]; has || b.Content["next_href"] == nil {
		t.Errorf("first file: %+v", b.Content)
	}
	// An unknown file id falls back to the tile page.
	if b := blockOf(t, h.render(map[string]string{"photo": "zzz"}, nil)); b.Type != sectionGrid {
		t.Errorf("unknown file: %s", b.Type)
	}
}

// TestPageClosed checks a closed gallery makes no media call, with and without a session (ISC-11).
func TestPageClosed(t *testing.T) {
	for _, session := range []bool{false, true} {
		h := newPageFake(t, 50, map[string]any{"closed": true, "session": session})
		b := blockOf(t, h.render(nil, nil))
		if b.Type != sectionGrid || b.Content["closed"] != true || b.Content["tiles"] != nil {
			t.Fatalf("session %v: %+v", session, b)
		}
		noMedia(t, h)
	}
}

// TestPagePreview checks an owner preview opens the gallery, sets the cookie and makes no visitor row (ISC-12).
func TestPagePreview(t *testing.T) {
	h := newPageFake(t, 5, map[string]any{"preview_left": 840})
	tok := strings.Repeat("cd", 32)
	out := h.render(map[string]string{"preview": tok}, nil)
	if b := blockOf(t, out); b.Type != sectionGrid {
		t.Fatalf("preview block: %s", b.Type)
	}
	if len(out.SetCookies) != 1 || out.SetCookies[0].Name != "s" || out.SetCookies[0].Value != tok || out.SetCookies[0].MaxAge != 840 {
		t.Fatalf("cookies: %+v", out.SetCookies)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "cg_visitors") || strings.Contains(c.sql, "INSERT") {
			t.Errorf("preview wrote: %s", c.sql)
		}
	}
	if q := galleryQuery(h); q.args[3] != tokenHash(tok) {
		t.Errorf("preview hash arg: %v", q.args)
	}
	// A bad token shape is not hashed and sets no cookie.
	h.g["preview_left"] = nil
	out = h.render(map[string]string{"preview": "nothex"}, nil)
	if blockOf(t, out).Type != sectionDoor || len(out.SetCookies) != 0 {
		t.Errorf("bad token: %+v", out)
	}
}

// TestPageFailsClosed checks a database or media.sign error shows no tile (ISC-A-3).
func TestPageFailsClosed(t *testing.T) {
	h := newPageFake(t, 10, map[string]any{"session": true})
	h.signErr = errors.New("boom")
	b := blockOf(t, h.render(nil, nil))
	if b.Type != sectionGrid || b.Content["error"] != textNoFiles || b.Content["tiles"] != nil || b.Content["cover"] != nil {
		t.Fatalf("sign error: %+v", b.Content)
	}
	b = blockOf(t, h.render(map[string]string{"photo": "m1"}, nil))
	if b.Type != sectionGrid || b.Content["error"] != textNoFiles || b.Content["src"] != nil {
		t.Fatalf("file sign error: %+v", b.Content)
	}
	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	p := sdk.PageContext{Path: "/g/" + pageCodeFixture, Entity: &sdk.EntitySummary{Slug: pageCodeFixture}}
	out, err := pageFilter(p)
	if err != nil {
		t.Fatal(err)
	}
	b = blockOf(t, out)
	if b.Type != sectionDoor || b.Content["mode"] != "" || b.Content["error"] != errNotShown || b.Content["tiles"] != nil {
		t.Fatalf("db error: %+v", b)
	}
	if h2.count(sdk.FnMediaSign) != 0 {
		t.Error("media.sign after a database error")
	}
}

// TestPageUnrelatedPaths checks other paths and bad codes make no host call.
func TestPageUnrelatedPaths(t *testing.T) {
	h := newFakeHost(t)
	for _, path := range []string{"/", "/gallery", "/g", "/galleries/x", "/g/"} {
		out, err := pageFilter(sdk.PageContext{Path: path})
		if err != nil || len(out.Blocks) != 0 {
			t.Errorf("%s: %+v %v", path, out, err)
		}
	}
	out, _ := pageFilter(sdk.PageContext{Path: "/g/BAD"})
	if len(out.Blocks) != 0 {
		t.Errorf("bad code: %+v", out)
	}
	h.noCalls()
}

// TestFindPage checks the find page keeps the kit's heading and intro and adds the action and the reply flag, with no host call.
func TestFindPage(t *testing.T) {
	h := newFakeHost(t)
	in := sdk.PageContext{Path: "/galleries", Query: map[string]string{"view": "sent"}, Blocks: []sdk.Block{
		{ID: "b0", Type: "text"},
		{ID: "b1", Type: sectionFind, Content: map[string]any{"heading": "Find your gallery", "intro": "Type your email."}},
	}}
	out, err := pageFilter(in)
	if err != nil {
		t.Fatal(err)
	}
	c := out.Blocks[1].Content
	if len(out.Blocks) != 2 || c["heading"] != "Find your gallery" || c["intro"] != "Type your email." || c["action"] != findAction || c["sent"] != true {
		t.Fatalf("find: %+v", out.Blocks)
	}
	if in.Blocks[1].Content["action"] != nil {
		t.Error("input block changed")
	}
	out, _ = pageFilter(sdk.PageContext{Path: "/galleries"})
	if len(out.Blocks) != 1 || out.Blocks[0].Content["sent"] != false || out.Blocks[0].Content["heading"] == nil {
		t.Errorf("no block: %+v", out.Blocks)
	}
	h.noCalls()
}
