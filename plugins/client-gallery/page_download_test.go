package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func downloadOf(t *testing.T, b sdk.Block) map[string]any {
	t.Helper()
	dl, ok := b.Content["download"].(map[string]any)
	if !ok {
		t.Fatalf("no download prop: %+v", b.Content)
	}
	return dl
}

func pageDownloadFake(t *testing.T, g map[string]any) *pageFake {
	base := map[string]any{"session": true, "downloads": "all", "me": pickMe(38, true)}
	for k, v := range g {
		base[k] = v
	}
	return newPageFake(t, 3, base)
}

// TestPageDownloadLinks checks the link on the grid and the file page follows the mode (ISC-2 page side).
func TestPageDownloadLinks(t *testing.T) {
	h := pageDownloadFake(t, nil)
	if b := blockOf(t, h.render(nil, nil)); b.Content["download_href"] != "/g/"+pageCodeFixture+"?set=ceremony&view=download" {
		t.Errorf("grid link: %+v", b.Content["download_href"])
	}
	b := blockOf(t, h.render(map[string]string{"photo": "m1"}, nil))
	if b.Content["download_href"] != "/g/"+pageCodeFixture+"?photo=m1&set=ceremony&view=download" {
		t.Errorf("file link: %+v", b.Content["download_href"])
	}
	h = pageDownloadFake(t, map[string]any{"downloads": "none"})
	if b := blockOf(t, h.render(nil, nil)); b.Content["download_href"] != nil {
		t.Errorf("none shows a link: %+v", b.Content)
	}
	h = pageDownloadFake(t, map[string]any{"downloads": "favourites"})
	if b := blockOf(t, h.render(map[string]string{"photo": "m1"}, nil)); b.Content["download_href"] != nil {
		t.Errorf("unpicked file shows a link: %+v", b.Content)
	}
	h.picked = map[string]bool{"m1": true}
	if b := blockOf(t, h.render(map[string]string{"photo": "m1"}, nil)); b.Content["download_href"] == nil {
		t.Error("picked file has no link")
	}
	h = pageDownloadFake(t, map[string]any{"downloads": "favourites", "me": pickMe(2, false)})
	if b := blockOf(t, h.render(nil, nil)); b.Content["download_href"] != nil {
		t.Errorf("guest shows a link: %+v", b.Content)
	}
}

// TestPageDownloadOff checks refused modes show the off text and no form fields.
func TestPageDownloadOff(t *testing.T) {
	for name, g := range map[string]map[string]any{
		"none":            {"downloads": "none"},
		"guest favourite": {"downloads": "favourites", "me": pickMe(2, false)},
	} {
		h := pageDownloadFake(t, g)
		b := blockOf(t, h.render(map[string]string{"view": "download"}, nil))
		dl := downloadOf(t, b)
		if b.Type != sectionGrid || dl["error"] != textDLOff || dl["modes"] != nil {
			t.Errorf("%s: %+v", name, dl)
		}
		noMedia(t, h)
	}
	h := pageDownloadFake(t, map[string]any{"preview": true})
	if dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": "download"}, nil))); dl["error"] != textDLPreview {
		t.Errorf("preview: %+v", dl)
	}
}

// TestPageDownloadForm checks modes, sizes, the PIN flag, the error views and the single-file form.
func TestPageDownloadForm(t *testing.T) {
	h := pageDownloadFake(t, map[string]any{"has_pin": true})
	dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": "download"}, nil)))
	raw, _ := json.Marshal(dl["modes"])
	if string(raw) != `[{"disabled":false,"label":"Favourites (38)","value":"favourites"},{"checked":true,"label":"All 3","value":"all"}]` {
		t.Errorf("modes: %s", raw)
	}
	if dl["pin"] != true || dl["action"] != "/p/client-gallery/download/"+pageCodeFixture || dl["hint"] != textDLHint || dl["busy"] != textDLBusy || dl["sizes"] == nil {
		t.Errorf("form: %+v", dl)
	}
	if h.count(sdk.FnMediaSign)+h.count(sdk.FnMediaBundle) != 0 || h.count(sdk.FnDBQuery) != 1 {
		t.Errorf("calls: %+v", h.calls)
	}
	for view, want := range map[string]string{
		"download-wrong": textDLWrong, "download-wait": textDLWait, "download-off": textDLOff, "download-error": textDLError,
		"download-preview": textDLPreview, "download-limit-3": "You reached today's ZIP downloads. Try again in about 3 hours.",
	} {
		if dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": view}, nil))); dl["error"] != want || dl["modes"] == nil {
			t.Errorf("%s: %+v", view, dl)
		}
	}
	if dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": "download-limit-x"}, nil))); dl["error"] != nil || dl["modes"] == nil {
		t.Errorf("malformed view: %+v", dl)
	}
	dl = downloadOf(t, blockOf(t, h.render(map[string]string{"view": "download", "photo": "m1"}, nil)))
	file, _ := dl["file"].(map[string]any)
	if file["id"] != "m1" || file["set"] != "ceremony" || file["name"] != "f1.jpg" || dl["modes"] != nil || dl["hint"] != textDLFileHint || strings.Contains(textDLFileHint, "ZIP") {
		t.Errorf("file form: %+v", dl)
	}
}

// TestPageDownloadFavouritesMode checks favourites mode offers only the list, disabled when empty.
func TestPageDownloadFavouritesMode(t *testing.T) {
	h := pageDownloadFake(t, map[string]any{"downloads": "favourites", "me": pickMe(0, true)})
	dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": "download"}, nil)))
	raw, _ := json.Marshal(dl["modes"])
	if string(raw) != `[{"checked":false,"disabled":true,"label":"Favourites (0)","value":"favourites"}]` {
		t.Errorf("modes: %s", raw)
	}
}

// TestPageDownloadLargeGallery checks that above the bundle limit All becomes one choice per set.
func TestPageDownloadLargeGallery(t *testing.T) {
	sets := []map[string]any{{"id": 7, "key": "ceremony", "label": "Ceremony", "files": 6000}, {"id": 8, "key": "party", "label": "Party", "files": 5000}}
	h := pageDownloadFake(t, map[string]any{"count": 11000, "sets": sets})
	dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": "download"}, nil)))
	raw, _ := json.Marshal(dl["modes"])
	if !strings.Contains(string(raw), `"value":"set:ceremony"`) || !strings.Contains(string(raw), `"label":"Party (5000)"`) || strings.Contains(string(raw), `"value":"all"`) {
		t.Errorf("modes: %s", raw)
	}
}

// TestPageDownloadParts checks the parts view mints only for a logged bundle (ISC-5, ISC-6).
func TestPageDownloadParts(t *testing.T) {
	q := map[string]string{"view": "download-parts-web-all"}
	h := pageDownloadFake(t, nil)
	dl := downloadOf(t, blockOf(t, h.render(q, nil)))
	if dl["error"] != textDLError || dl["parts"] != nil || h.count(sdk.FnMediaBundle) != 0 {
		t.Errorf("no log row: %+v calls %+v", dl, h.calls)
	}
	h.partsIDs = []string{"m0", "m1", "m2"}
	h.bundle = func(map[string]any) (sdk.MediaBundle, error) {
		return sdk.MediaBundle{Parts: []sdk.MediaBundlePart{{URL: "/-/pm/p1", Bytes: 2100000000}, {URL: "/-/pm/p2", Bytes: 900000}}}, nil
	}
	dl = downloadOf(t, blockOf(t, h.render(q, nil)))
	raw, _ := json.Marshal(dl["parts"])
	if string(raw) != `[{"href":"/-/pm/p1","label":"Part 1 of 2","size":"2.1 GB"},{"href":"/-/pm/p2","label":"Part 2 of 2","size":"900 KB"}]` || dl["error"] != nil {
		t.Errorf("parts: %s %+v", raw, dl)
	}
	if h.count(sdk.FnMediaBundle) != 1 || h.fnCalls(sdk.FnMediaBundle)[0].raw["size"] != "large" {
		t.Errorf("calls: %+v", h.calls)
	}
	for _, view := range []string{"download-parts-huge-all", "download-parts-web-file", "download-parts-web"} {
		before := h.count(sdk.FnMediaBundle)
		dl := downloadOf(t, blockOf(t, h.render(map[string]string{"view": view}, nil)))
		if dl["parts"] != nil || h.count(sdk.FnMediaBundle) != before {
			t.Errorf("%s: %+v", view, dl)
		}
	}
	h.bundle = func(map[string]any) (sdk.MediaBundle, error) {
		return sdk.MediaBundle{}, &sdk.HostError{Code: sdk.ErrUnavailable}
	}
	if dl := downloadOf(t, blockOf(t, h.render(q, nil))); dl["error"] != textDLError || dl["parts"] != nil {
		t.Errorf("bundle error: %+v", dl)
	}
}

// TestPageDownloadClosed checks a closed gallery shows the closed notice without any mint.
func TestPageDownloadClosed(t *testing.T) {
	h := pageDownloadFake(t, map[string]any{"closed": true})
	b := blockOf(t, h.render(map[string]string{"view": "download-parts-web-all"}, nil))
	if b.Content["closed"] != true || b.Content["download"] != nil || h.count(sdk.FnMediaBundle)+h.count(sdk.FnMediaSign) != 0 {
		t.Errorf("closed: %+v", b.Content)
	}
}

func TestSQLPartsGuardWords(t *testing.T) { assertGuardWords(t, sqlPartsIDs) }
