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
	g      map[string]any
	files  int
	picked map[string]bool // media ids the visitor picked
	note   string
	// pickedOrder is the answer of the favourites query.
	pickedOrder []string
	// partsIDs is the answer of the parts query; nil = no logged bundle.
	partsIDs []string
}

func newPageFake(t *testing.T, files int, g map[string]any) *pageFake {
	h := &pageFake{fakeHost: newFakeHost(t), files: files}
	h.g = map[string]any{
		"id": 1, "title": "Smith wedding", "date": "2026-06-20", "access": "password", "closes_on": nil,
		"closed": false, "cover": "cover-1", "message": "Enjoy", "count": files,
		"sets":    []map[string]any{{"id": 7, "key": "ceremony", "label": "Ceremony"}, {"id": 8, "key": "party", "label": "Party"}},
		"session": false, "preview_left": nil, "pick_limit": 0, "picks_open": true, "client_list": false,
		"preview": false, "me": nil, "sent": nil,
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
	case c.sql == sqlPickedTiles:
		var files []map[string]any
		for _, id := range h.pickedOrder {
			files = append(files, map[string]any{"id": id, "name": id + ".jpg", "set": "party"})
		}
		b, _ := json.Marshal(map[string]any{"files": files})
		return string(b), nil
	case c.sql == sqlPartsIDs:
		if h.partsIDs == nil {
			return "null", nil
		}
		b, _ := json.Marshal(h.partsIDs)
		return string(b), nil
	case strings.Contains(c.sql, "pos >= $2::int"):
		offset := int(c.args[1].(float64))
		var files []map[string]any
		for i := offset; i < min(offset+120, h.files); i++ {
			id := fmt.Sprintf("m%d", i)
			files = append(files, map[string]any{"id": id, "name": fmt.Sprintf("f%d.jpg", i), "picked": h.picked[id]})
		}
		b, _ := json.Marshal(map[string]any{"total": h.files, "files": files})
		return string(b), nil
	case strings.Contains(c.sql, "FROM cg_files f WHERE f.set_id"):
		var pos int
		if _, err := fmt.Sscanf(c.args[1].(string), "m%d", &pos); err != nil || pos >= h.files {
			return "null", nil
		}
		f := map[string]any{"pos": pos, "name": fmt.Sprintf("f%d.jpg", pos), "total": h.files, "prev": nil, "next": nil,
			"picked": h.picked[c.args[1].(string)], "note": h.note}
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
	if tiles[0]["anchor"] != fileAnchor(tiles[0]["id"].(string)) || !strings.HasPrefix(tiles[0]["anchor"].(string), "f-") {
		t.Errorf("anchor %v for %v", tiles[0]["anchor"], tiles[0]["id"])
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
		if c.sql != sqlPageGallery && (strings.Contains(c.sql, "cg_visitors") || strings.Contains(c.sql, "INSERT")) {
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
	if c["under_head"] != false {
		t.Errorf("no hero, the find heading is the page's h1: %+v", c)
	}
	withHero := sdk.PageContext{Path: "/galleries", Blocks: []sdk.Block{
		{ID: "b0", Type: "hero", Content: map[string]any{"headline": "Galleries"}},
		{ID: "b1", Type: sectionFind, Content: map[string]any{"heading": "Find your gallery"}},
	}}
	out, _ = pageFilter(withHero)
	if out.Blocks[1].Content["under_head"] != true {
		t.Errorf("hero page: %+v", out.Blocks[1].Content)
	}
	out, _ = pageFilter(sdk.PageContext{Path: "/galleries"})
	if len(out.Blocks) != 1 || out.Blocks[0].Content["sent"] != false || out.Blocks[0].Content["heading"] == nil {
		t.Errorf("no block: %+v", out.Blocks)
	}
	h.noCalls()
}

// TestSQLPageGuardWords checks the page queries pass the host's SQL guard.
func TestSQLPageGuardWords(t *testing.T) {
	for _, q := range []string{sqlPageGallery, sqlTilePage, sqlFileAt} {
		assertGuardWords(t, q)
	}
}

// pickMe is a session visitor of the page fake.
func pickMe(count int, counts bool) map[string]any {
	return map[string]any{"visitor": 5, "count": count, "counts": counts}
}

// TestPagePicks checks the picked flags, the counter, the limit and full tiles on the grid (ISC-11, ISC-13, ISC-14).
func TestPagePicks(t *testing.T) {
	h := newPageFake(t, 4, map[string]any{"session": true, "pick_limit": 2, "me": pickMe(2, true)})
	h.picked = map[string]bool{"m1": true, "m2": true}
	b := blockOf(t, h.render(nil, nil))
	c := b.Content
	if c["can_pick"] != true || c["limit"] != float64(2) && c["limit"] != 2 || c["count"] != 2 || c["full"] != true ||
		c["pick_action"] != "/p/client-gallery/pick/"+pageCodeFixture || c["set_key"] != "ceremony" ||
		c["favourites_href"] != "/g/"+pageCodeFixture+"?view=favourites" || c["send_href"] != "/g/"+pageCodeFixture+"?view=send" {
		t.Fatalf("grid props: %+v", c)
	}
	var got []string
	for _, tl := range tilesOf(b) {
		got = append(got, fmt.Sprintf("%v/%v/%v", tl["id"], tl["picked"], tl["full"]))
	}
	if strings.Join(got, " ") != "m0/false/true m1/true/false m2/true/false m3/false/true" {
		t.Errorf("tiles: %v", got)
	}
	if last := h.fnCalls(sdk.FnDBQuery); last[1].args[2] != float64(5) {
		t.Errorf("visitor arg: %v", last[1].args)
	}
	// No limit: no limit key. A guest list of a client-list gallery is not limited either.
	for name, g := range map[string]map[string]any{
		"unlimited": {"pick_limit": 0},
		"guest":     {"pick_limit": 2, "client_list": true, "me": pickMe(9, false)},
	} {
		g["session"] = true
		h := newPageFake(t, 2, g)
		c := blockOf(t, h.render(nil, nil)).Content
		if _, has := c["limit"]; has || c["can_pick"] != true {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

// TestPageCanPick checks preview, a sent list and a link gallery (ISC-6, ISC-11).
func TestPageCanPick(t *testing.T) {
	cases := map[string]struct {
		g   map[string]any
		can bool
	}{
		"session":   {map[string]any{"session": true}, true},
		"link":      {map[string]any{"access": "link"}, true},
		"preview":   {map[string]any{"preview_left": 600}, false},
		"previewed": {map[string]any{"session": true, "preview": true}, false},
		"sent":      {map[string]any{"session": true, "picks_open": false}, false},
	}
	for name, tc := range cases {
		h := newPageFake(t, 2, tc.g)
		c := blockOf(t, h.render(nil, nil)).Content
		if c["can_pick"] != tc.can {
			t.Errorf("%s: can_pick %v", name, c["can_pick"])
		}
		if name == "preview" || name == "previewed" {
			if _, has := c["pick_action"]; has {
				t.Errorf("%s: pick_action shown", name)
			}
		}
		for _, tl := range tilesOf(blockOf(t, h.render(nil, nil))) {
			if tl["picked"] != false {
				t.Errorf("%s: picked tile %v", name, tl)
			}
		}
	}
}

// TestPageFilePicks checks the file page props: picked, note, actions and a full list (ISC-11).
func TestPageFilePicks(t *testing.T) {
	h := newPageFake(t, 3, map[string]any{"session": true, "pick_limit": 1, "me": pickMe(1, true)})
	h.picked, h.note = map[string]bool{"m1": true}, "warmer"
	c := blockOf(t, h.render(map[string]string{"set": "ceremony", "photo": "m1"}, nil)).Content
	if c["picked"] != true || c["note"] != "warmer" || c["can_pick"] != true || c["id"] != "m1" || c["set_key"] != "ceremony" ||
		c["pick_action"] != "/p/client-gallery/pick/"+pageCodeFixture || c["note_action"] != "/p/client-gallery/note/"+pageCodeFixture ||
		c["full"] != false || c["count"] != 1 {
		t.Fatalf("file props: %+v", c)
	}
	if c := blockOf(t, h.render(map[string]string{"photo": "m2"}, nil)).Content; c["picked"] != false || c["full"] != true {
		t.Errorf("other file: %+v", c)
	}
	if n := h.count(sdk.FnDBQuery); n != 4 {
		t.Errorf("db calls %d", n)
	}
	h.g["preview_left"] = 600
	if c := blockOf(t, h.render(map[string]string{"photo": "m1"}, nil)).Content; c["can_pick"] != false || c["note_action"] != nil {
		t.Errorf("preview file: %+v", c)
	}
}

// TestFilePageCounter renders the file page with 38 of 60 picks and checks the counter text, not the file's own flag.
func TestFilePageCounter(t *testing.T) {
	h := newPageFake(t, 3, map[string]any{"session": true, "pick_limit": 60, "me": pickMe(38, true)})
	h.picked = map[string]bool{"m1": true}
	c := blockOf(t, h.render(map[string]string{"set": "ceremony", "photo": "m1"}, nil)).Content
	out := renderSection(t, "client_gallery_photo", c)
	if !strings.Contains(out, ">38 of 60</a>") || strings.Contains(out, "true of") || strings.Contains(out, "false of") {
		t.Errorf("file page counter: %s", out)
	}
	c = blockOf(t, h.render(nil, nil)).Content
	if out := renderSection(t, "client_gallery_grid", c); !strings.Contains(out, ">38 of 60</a>") {
		t.Errorf("grid counter: %s", out)
	}
}

// TestFilePageHeading checks the single-file section carries the gallery title as its h1 (hidden visually), once.
func TestFilePageHeading(t *testing.T) {
	h := newPageFake(t, 3, map[string]any{"session": true})
	c := blockOf(t, h.render(map[string]string{"set": "ceremony", "photo": "m1"}, nil)).Content
	if c["title"] == nil || c["title"] == "" {
		t.Fatalf("file content has no title: %+v", c)
	}
	out := renderSection(t, "client_gallery_photo", c)
	if n := strings.Count(out, "<h1"); n != 1 || !strings.Contains(out, `<h1 class="cg-vh">`) {
		t.Errorf("file page h1 count %d in %s", n, out)
	}
}
