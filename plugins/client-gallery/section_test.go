package main

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// parseSection parses a section file. The sections use no plugin template funcs.
func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderSection renders section-<name> with the given content.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	var sb strings.Builder
	err := parseSection(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": content})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) != 5 {
		t.Fatalf("sections found: %v %v", files, err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(strings.ToLower(src), bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		define := "section-" + strings.TrimSuffix(filepath.Base(file), ".html")
		if !strings.Contains(src, `{{define "`+define+`"}}`) {
			t.Errorf("%s does not define %s", file, define)
		}
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		if !strings.Contains(src, `<div class="cg" data-cg-mode="dark">`) {
			t.Errorf("%s lacks the cg wrapper", file)
		}
		parseSection(t, file)
	}
}

// tiles returns n tiles with signed-looking URLs of 200 bytes.
func tiles(n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		id := fmt.Sprintf("0b8d3a52-0000-4000-8000-%012d", i)
		out[i] = map[string]any{
			"id": id, "anchor": fmt.Sprintf("f-m%d", i), "name": fmt.Sprintf("IMG_%04d.jpg", i), "href": "?photo=" + id,
			"thumb": "/-/pm/t-" + id + "-" + strings.Repeat("x", 200-len("/-/pm/t--")-len(id)),
		}
	}
	return out
}

// TestGridSize checks 120 tiles render under 100 KB, all lazy.
func TestGridSize(t *testing.T) {
	out := renderSection(t, "client_gallery_grid", map[string]any{
		"title": "Spring", "tiles": tiles(120), "more_href": "?view=2",
		"sets": []map[string]any{{"key": "a", "label": "Ceremony", "href": "?set=a", "current": true}, {"key": "b", "label": "Party", "href": "?set=b"}},
	})
	if len(out) >= 100<<10 {
		t.Errorf("grid is %d bytes, want under 100 KB", len(out))
	}
	if n := strings.Count(out, `loading="lazy"`); n != 120 {
		t.Errorf("%d lazy tiles, want 120", n)
	}
	for _, want := range []string{`aria-current="page" href="?set=a"`, `<a class="cg-tab" href="?set=b">`, `class="cg-more" href="?view=2"`} {
		if !strings.Contains(out, want) {
			t.Errorf("grid lacks %q", want)
		}
	}
	if strings.Contains(out, "<script") {
		t.Error("script in grid")
	}
}

// TestGridClosedHasNoImages checks the closed grid shows the notice only.
func TestGridClosedHasNoImages(t *testing.T) {
	out := renderSection(t, "client_gallery_grid", map[string]any{"title": "Spring", "closed": true, "cover": "/-/pm/c", "tiles": tiles(3)})
	if strings.Contains(out, "<img") || strings.Contains(out, "cg-tab") || !strings.Contains(out, `class="cg-closed"`) {
		t.Errorf("closed grid = %s", out)
	}
}

// TestGridErrorShowsNoTiles checks an error line renders and an empty tile list makes an empty grid.
func TestGridErrorShowsNoTiles(t *testing.T) {
	out := renderSection(t, "client_gallery_grid", map[string]any{"title": "Spring", "error": "Try again in a minute."})
	if !strings.Contains(out, `class="cg-error"`) || strings.Contains(out, "<img") {
		t.Errorf("grid = %s", out)
	}
}

// TestGridCover checks the cover sits above the tabs.
func TestGridCover(t *testing.T) {
	out := renderSection(t, "client_gallery_grid", map[string]any{"title": "Spring", "cover": "/-/pm/c1", "sets": []map[string]any{{"label": "A", "href": "?set=a"}}})
	if c, tabs := strings.Index(out, "cg-cover"), strings.Index(out, "cg-tabs"); c < 0 || c > tabs {
		t.Errorf("cover at %d, tabs at %d", c, tabs)
	}
}

// TestDoorForms checks the fields per mode, and no form without a mode.
func TestDoorForms(t *testing.T) {
	base := map[string]any{"title": "Spring", "date": "2026-05-01", "count": 40, "closes": "2027-05-01", "action": "/p/client-gallery/door/abc1234567"}
	with := func(extra map[string]any) string {
		c := map[string]any{}
		for k, v := range base {
			c[k] = v
		}
		for k, v := range extra {
			c[k] = v
		}
		return renderSection(t, "client_gallery_door", c)
	}
	pw := with(map[string]any{"password": true})
	if !strings.Contains(pw, `method="post" action="/p/client-gallery/door/abc1234567"`) || !strings.Contains(pw, `name="password"`) || strings.Contains(pw, `name="email"`) {
		t.Errorf("password door = %s", pw)
	}
	if !strings.Contains(pw, "40 files") || !strings.Contains(pw, "Open until 2027-05-01") {
		t.Errorf("password door lacks count or closing date: %s", pw)
	}
	if em := with(map[string]any{"email": true}); !strings.Contains(em, `name="email"`) || strings.Contains(em, `name="password"`) {
		t.Errorf("email door = %s", em)
	}
	if both := with(map[string]any{"email": true, "password": true, "wait": "Too many tries. Wait a few minutes."}); !strings.Contains(both, `name="email"`) || !strings.Contains(both, `name="password"`) || !strings.Contains(both, `role="alert"`) {
		t.Errorf("both door = %s", both)
	}
	if none := with(map[string]any{"error": "Not available."}); strings.Contains(none, "<form") || !strings.Contains(none, "Not available.") {
		t.Errorf("door without mode = %s", none)
	}
}

// TestDoorUnsubscribeNotice checks the notice and the one-button form, and no door fields without a mode.
func TestDoorUnsubscribeNotice(t *testing.T) {
	out := renderSection(t, "client_gallery_door", map[string]any{"title": "Spring", "notice": "Stop them?", "unsubscribe_action": "/p/client-gallery/unsubscribe/abc"})
	if !strings.Contains(out, `<p class="cg-message">Stop them?</p>`) || !strings.Contains(out, `method="post" action="/p/client-gallery/unsubscribe/abc"`) ||
		!strings.Contains(out, "Stop reminders") || strings.Contains(out, `name="password"`) || strings.Contains(out, `name="email"`) {
		t.Errorf("unsubscribe door = %s", out)
	}
	done := renderSection(t, "client_gallery_door", map[string]any{"title": "Spring", "notice": "Done."})
	if strings.Contains(done, "<form") || !strings.Contains(done, "Done.") {
		t.Errorf("done door = %s", done)
	}
}

// TestFileNav checks the links and that missing neighbours leave no empty link.
func TestFileNav(t *testing.T) {
	out := renderSection(t, "client_gallery_photo", map[string]any{
		"set_label": "Ceremony", "index": 2, "total": 118, "back_href": "?set=ceremony", "prev_href": "?photo=a", "next_href": "?photo=c",
		"src": "/-/pm/l-b", "name": "IMG_0002.jpg",
	})
	for _, want := range []string{`rel="prev" href="?photo=a"`, `rel="next"`, `href="?set=ceremony">Ceremony</a>`, "2 / 118", `src="/-/pm/l-b"`, "data-cg-hint hidden"} {
		if !strings.Contains(out, want) {
			t.Errorf("file page lacks %q in %s", want, out)
		}
	}
	first := renderSection(t, "client_gallery_photo", map[string]any{"set_label": "A", "back_href": "?set=a", "next_href": "?x", "src": "/s", "name": "n"})
	if strings.Contains(first, "rel=\"prev\"") {
		t.Errorf("first file has a previous link: %s", first)
	}
}

// TestFindSection checks the form, and the reply line only when sent.
func TestFindSection(t *testing.T) {
	c := map[string]any{"heading": "Find your gallery", "intro": "Enter your email.", "action": "/p/client-gallery/find"}
	out := renderSection(t, "client_gallery_find", c)
	if !strings.Contains(out, `method="post" action="/p/client-gallery/find"`) || !strings.Contains(out, "Find your gallery") || strings.Contains(out, "on their way") {
		t.Errorf("find = %s", out)
	}
	if !strings.Contains(out, "<h1>Find your gallery</h1>") {
		t.Errorf("a find page without a hero uses an h1: %s", out)
	}
	c["under_head"] = true
	if out := renderSection(t, "client_gallery_find", c); strings.Contains(out, "<h1") || !strings.Contains(out, "<h2>Find your gallery</h2>") {
		t.Errorf("under a hero the find heading is an h2: %s", out)
	}
	c["sent"] = true
	if out := renderSection(t, "client_gallery_find", c); !strings.Contains(out, `role="status"`) {
		t.Errorf("sent find = %s", out)
	}
}

// TestPluginCSSIsSelfContained checks the stylesheet is scoped and loads nothing.
func TestPluginCSSIsSelfContained(t *testing.T) {
	raw, err := os.ReadFile("assets/plugin.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	for _, bad := range []string{"@import", "url(", "http://", "https://"} {
		if strings.Contains(css, bad) {
			t.Errorf("plugin.css contains %q", bad)
		}
	}
	for _, line := range strings.Split(css, "\n") {
		if sel, _, ok := strings.Cut(line, "{"); ok && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "@") {
			for _, one := range strings.Split(sel, ",") {
				if one = strings.TrimSpace(one); !strings.HasPrefix(one, ".cg") {
					t.Errorf("rule outside .cg: %q", one)
				}
			}
		}
	}
	for _, want := range []string{"repeat(auto-fill, minmax(110px, 1fr))", "object-fit: cover", "overflow-x: auto", ":focus-visible", "[hidden]", `.cg .cg-heart[aria-pressed="true"]`, ".cg .cg-count", ".cg .cg-note", ".cg .cg-picks", "min-height: 44px"} {
		if !strings.Contains(css, want) {
			t.Errorf("plugin.css lacks %q", want)
		}
	}
}

// pickTiles is tiles with the pick flags every second tile.
func pickTiles(n int) []map[string]any {
	out := tiles(n)
	for i := range out {
		out[i]["picked"], out[i]["full"] = i%2 == 0, false
	}
	return out
}

// pickGrid is the grid content of a visitor who can pick.
func pickGrid(n int) map[string]any {
	return map[string]any{
		"title": "Spring", "tiles": pickTiles(n), "more_href": "?view=2", "can_pick": true, "pick_action": "/p/client-gallery/pick/abc1234567",
		"set_key": "ceremony", "page": 2, "count": 38, "limit": 60,
		"favourites_href": "/g/abc1234567?view=favourites", "send_href": "/g/abc1234567?view=send",
	}
}

// TestGridHearts checks the heart forms: labelled buttons with aria-pressed, a no-JS form per tile, the counter and the 100 KB budget (ISC-11).
func TestGridHearts(t *testing.T) {
	out := renderSection(t, "client_gallery_grid", pickGrid(120))
	if len(out) >= 100<<10 {
		t.Errorf("grid with hearts is %d bytes, want under 100 KB", len(out))
	}
	if n := strings.Count(out, `<form class="cg-heart-form" method="post" action="/p/client-gallery/pick/abc1234567">`); n != 120 {
		t.Errorf("%d heart forms, want 120", n)
	}
	if strings.Count(out, `aria-pressed="true">Favourite</button>`) != 60 || strings.Count(out, `name="on" value="1" aria-pressed="false">Favourite</button>`) != 60 {
		t.Error("pressed and unpressed hearts are not split 60/60")
	}
	for _, want := range []string{`name="at" value="grid"`, `name="set" value="ceremony"`, `name="page" value="2"`,
		`<span class="cg-live" role="status"><a class="cg-count" href="/g/abc1234567?view=favourites">38 of 60</a></span>`, `<li id="f-m0">`, `class="cg-send" href="/g/abc1234567?view=send">Send your picks</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("grid lacks %q", want)
		}
	}
	if n := strings.Count(out, `<li id="f-`); n != 120 {
		t.Errorf("%d tile anchors, want 120", n)
	}
	// A full list disables the unpressed hearts with a visible reason; no limit means no "of".
	c := pickGrid(2)
	c["tiles"] = []map[string]any{{"id": "a", "thumb": "/t", "name": "n", "href": "?photo=a", "picked": false, "full": true}}
	delete(c, "limit")
	delete(c, "page")
	out = renderSection(t, "client_gallery_grid", c)
	if !strings.Contains(out, `aria-pressed="false" disabled>Limit reached</button>`) || strings.Contains(out, " of ") || !strings.Contains(out, "38 chosen") || strings.Contains(out, `name="page"`) {
		t.Errorf("full grid = %s", out)
	}
	// Read-only (sent or preview): no form, picked tiles keep a text mark.
	c = pickGrid(2)
	c["can_pick"] = false
	out = renderSection(t, "client_gallery_grid", c)
	if strings.Contains(out, "<form") || strings.Count(out, `class="cg-faved">In favourites`) != 1 {
		t.Errorf("read-only grid = %s", out)
	}
	delete(c, "favourites_href")
	if out := renderSection(t, "client_gallery_grid", c); strings.Contains(out, "cg-picks-bar") {
		t.Error("preview grid has the picks bar")
	}
}

// TestFileHeartAndNote checks the file page heart, the note field with its label and the read-only state (ISC-11).
func TestFileHeartAndNote(t *testing.T) {
	c := map[string]any{
		"set_label": "A", "back_href": "?set=a", "src": "/s", "name": "n", "id": "m1", "set_key": "a", "can_pick": true,
		"pick_action": "/p/client-gallery/pick/abc1234567", "note_action": "/p/client-gallery/note/abc1234567", "picked": true, "note": `a "quoted" <b>`,
		"favourites_href": "/f", "send_href": "/s2", "picked_count": 1, "count": 1, "limit": 5,
	}
	out := renderSection(t, "client_gallery_photo", c)
	for _, want := range []string{`name="at" value="file"`, `name="file" value="m1"`, `name="on" value="0" aria-pressed="true">Favourite</button>`,
		`<label for="cg-note">Note</label>`, `id="cg-note" type="text" name="note" maxlength="500" value="a &#34;quoted&#34; &lt;b&gt;"`,
		`action="/p/client-gallery/note/abc1234567"`, `>Save note</button>`, `<span class="cg-live" role="status"><a class="cg-count" href="/f">1 of 5</a></span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("file page lacks %q in %s", want, out)
		}
	}
	if strings.Contains(out, "<textarea") || strings.Contains(out, "<script") {
		t.Error("banned markup")
	}
	c["picked"] = false
	if out := renderSection(t, "client_gallery_photo", c); !strings.Contains(out, `name="on" value="1" aria-pressed="false">Favourite</button>`) {
		t.Errorf("unpressed heart missing: %s", out)
	}
	c["full"] = true
	if out := renderSection(t, "client_gallery_photo", c); !strings.Contains(out, `aria-pressed="false" disabled>Limit reached</button>`) {
		t.Errorf("full heart missing: %s", out)
	}
	c["can_pick"], c["picked"] = false, true
	out = renderSection(t, "client_gallery_photo", c)
	if strings.Contains(out, "<form") || !strings.Contains(out, "In favourites") || !strings.Contains(out, "Note: a &#34;quoted&#34;") {
		t.Errorf("read-only file page = %s", out)
	}
}

// TestPicksSection renders the favourites and send views in their states (ISC-11, ISC-13, ISC-14).
func TestPicksSection(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{
			"title": "Spring", "back_href": "/g/abc1234567", "count": 2, "message": "2 files chosen, 3 left in your package.",
			"can_pick": true, "can_send": true, "pick_action": "/p/client-gallery/pick/abc1234567", "action": "/p/client-gallery/send/abc1234567",
			"favourites_href": "/g/abc1234567?view=favourites", "send_href": "/g/abc1234567?view=send", "limit": 5, "left": 3,
		}
	}
	// Send view with the form.
	c := base()
	c["view"] = "send"
	out := renderSection(t, "client_gallery_picks", c)
	for _, want := range []string{"<h1>Send your picks</h1>", `<p class="cg-count">2 of 5</p>`, `role="status">2 files chosen, 3 left`, `<form class="cg-send-form" method="post" action="/p/client-gallery/send/abc1234567">`,
		`<label for="cg-message">Message</label>`, `name="message" maxlength="2000"`, ">Send my picks</button>", `href="/g/abc1234567?view=favourites">See your favourites`} {
		if !strings.Contains(out, want) {
			t.Errorf("send view lacks %q in %s", want, out)
		}
	}
	// Send view that cannot send: a disabled button, the reason in the status line, no form, no "of" without a limit.
	c["can_send"], c["message"] = false, "Sent. Your 2 picks are in."
	delete(c, "limit")
	out = renderSection(t, "client_gallery_picks", c)
	if strings.Contains(out, "<form") || !strings.Contains(out, "<button type=\"button\" disabled>Send my picks</button>") || !strings.Contains(out, "2 chosen") || strings.Contains(out, " of ") || !strings.Contains(out, "Sent. Your 2 picks are in.") {
		t.Errorf("closed send view = %s", out)
	}
	// Favourites with tiles: pressed hearts that remove, the send link.
	c = base()
	c["view"] = "favourites"
	c["tiles"] = []map[string]any{{"id": "m1", "set": "party", "thumb": "/t1", "name": "F1.jpg", "href": "/g/abc1234567?photo=m1&set=party", "picked": true, "anchor": "f-m1", "near": "m2"}}
	out = renderSection(t, "client_gallery_picks", c)
	for _, want := range []string{"<h1>Your favourites</h1>", `src="/t1" alt="F1.jpg"`, `name="set" value="party"`, `name="at" value="favourites"`, `<li id="f-m1">`, `name="near" value="m2"`, `name="on" value="0" aria-pressed="true">Favourite</button>`, `class="cg-send" href="/g/abc1234567?view=send">Send your picks`} {
		if !strings.Contains(out, want) {
			t.Errorf("favourites lacks %q in %s", want, out)
		}
	}
	// Read-only favourites, empty favourites and the error notice.
	c["can_pick"] = false
	if out := renderSection(t, "client_gallery_picks", c); strings.Contains(out, "<form") || !strings.Contains(out, "cg-tile") {
		t.Errorf("read-only favourites = %s", out)
	}
	delete(c, "tiles")
	c["error"] = "These files cannot be shown right now."
	if out := renderSection(t, "client_gallery_picks", c); !strings.Contains(out, "No favourites yet.") || !strings.Contains(out, `role="alert">These files`) {
		t.Errorf("empty favourites = %s", out)
	}
}

// TestGridDownload checks the download form, the parts list and the links (ISC-5 markup).
func TestGridDownload(t *testing.T) {
	dl := map[string]any{
		"action": "/p/client-gallery/download/abc1234567", "back": "/g/abc1234567", "hint": "One ZIP.", "busy": "Site busy.",
		"modes": []map[string]any{{"value": "favourites", "label": "Favourites (38)"}, {"value": "all", "label": "All 612", "checked": true}},
		"sizes": []map[string]any{{"value": "web", "label": "Web size", "checked": true}, {"value": "full", "label": "Full size"}},
		"pin":   true,
	}
	out := renderSection(t, "client_gallery_grid", map[string]any{"title": "T", "download": dl, "error": "x", "tiles": []map[string]any{{"id": "a", "thumb": "/t", "name": "n", "href": "?photo=a"}}})
	for _, want := range []string{`<form class="cg-download" method="post" action="/p/client-gallery/download/abc1234567">`,
		`name="what" value="all" checked> All 612`, `name="what" value="favourites"> Favourites (38)`, `name="size" value="web" checked>`,
		`type="password" name="pin"`, `<button type="submit">Download</button>`, `One ZIP.`, `href="/g/abc1234567">Back to the gallery`} {
		if !strings.Contains(out, want) {
			t.Errorf("download form lacks %q", want)
		}
	}
	if strings.Contains(out, "<img") || strings.Contains(out, "cg-grid") {
		t.Error("the download view shows tiles")
	}
	dl["pin"] = false
	if out = renderSection(t, "client_gallery_grid", map[string]any{"title": "T", "download": dl}); strings.Contains(out, `name="pin"`) {
		t.Error("PIN field without a PIN")
	}
	dl["file"] = map[string]any{"id": "m1", "set": "ceremony", "name": "f1.jpg"}
	delete(dl, "modes")
	if out = renderSection(t, "client_gallery_grid", map[string]any{"title": "T", "download": dl}); !strings.Contains(out, `name="what" value="file"`) ||
		!strings.Contains(out, `name="file" value="m1"`) || !strings.Contains(out, "<p>f1.jpg</p>") || strings.Contains(out, `type="radio" name="what"`) {
		t.Errorf("file form: %s", out)
	}
	parts := map[string]any{"action": "/a", "back": "/b", "parts": []map[string]any{{"href": "/-/pm/p1", "label": "Part 1 of 2", "size": "2.1 GB"}, {"href": "/-/pm/p2", "label": "Part 2 of 2", "size": "9 MB"}}}
	out = renderSection(t, "client_gallery_grid", map[string]any{"title": "T", "download": parts})
	if !strings.Contains(out, `<a href="/-/pm/p1" download>Part 1 of 2</a> 2.1 GB`) || strings.Contains(out, "<input") || strings.Contains(out, "<button") {
		t.Errorf("parts: %s", out)
	}
	off := map[string]any{"action": "/a", "back": "/b", "error": "This download is not open for you."}
	if out = renderSection(t, "client_gallery_grid", map[string]any{"title": "T", "download": off}); !strings.Contains(out, "not open for you") || strings.Contains(out, "<button") {
		t.Errorf("off: %s", out)
	}
	link := pickGrid(2)
	link["download_href"] = "/g/abc1234567?view=download"
	if out = renderSection(t, "client_gallery_grid", link); !strings.Contains(out, `<a class="cg-download-link" href="/g/abc1234567?view=download">Download</a>`) {
		t.Error("grid lacks the download link")
	}
	if out = renderSection(t, "client_gallery_grid", pickGrid(2)); strings.Contains(out, "cg-download-link") {
		t.Error("grid shows a link without download_href")
	}
}

// TestFileDownloadLink checks the file page shows the link only when set.
func TestFileDownloadLink(t *testing.T) {
	c := map[string]any{"set_label": "S", "index": 1, "total": 2, "name": "n", "src": "/s", "back_href": "/b", "id": "m1", "set_key": "s",
		"favourites_href": "/f", "send_href": "/s2", "count": 1}
	if out := renderSection(t, "client_gallery_photo", c); strings.Contains(out, "cg-download-link") {
		t.Error("link without download_href")
	}
	c["download_href"] = "/g/x?photo=m1&view=download"
	if out := renderSection(t, "client_gallery_photo", c); !strings.Contains(out, `class="cg-download-link" href="/g/x?photo=m1&amp;view=download">Download</a>`) {
		t.Errorf("file page lacks the link: %s", out)
	}
}
