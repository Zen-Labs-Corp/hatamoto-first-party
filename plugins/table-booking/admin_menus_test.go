package main

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func decodePNG(t *testing.T, dataURI string) (w, h int) {
	t.Helper()
	b64, ok := strings.CutPrefix(dataURI, "data:image/png;base64,")
	if !ok {
		t.Fatalf("not a PNG data URI: %.40q", dataURI)
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

const posterEntries = `[
 {"slug":"dinner","name":"Dinner","status":"published","sort_order":2,"url":"https://example.com/menu/dinner"},
 {"slug":"lunch","name":"Lunch","status":"published","sort_order":1,"url":"https://example.com/menu/lunch"},
 {"slug":"Bad Slug","name":"Skipped","status":"published"}
]`

// menusHost answers entities.list with entries and entities.get with page.
func menusHost(t *testing.T, entries, page string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			if page == "" {
				return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such page"}
			}
			return page, nil
		}
		return `{"items":` + entries + `,"next_cursor":null}`, nil
	}
	return h
}

func TestMenusRouteRoles(t *testing.T) {
	menusHost(t, posterEntries, `{"path":"/menu","url":"https://example.com/menu"}`)
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		if code, _ := adminGet(t, "/admin/menus", u, nil); code != http.StatusOK {
			t.Errorf("%s got %d", u.Role, code)
		}
	}
	for _, u := range []*sdk.HTTPUser{nil, {ID: "u", Role: "viewer"}} {
		if code, _ := adminGet(t, "/admin/menus", u, nil); code != http.StatusForbidden {
			t.Errorf("user %+v got %d, want 403", u, code)
		}
	}
}

func TestMenusHostErrorIs503(t *testing.T) {
	newFakeHost(t)
	if code, _ := adminGet(t, "/admin/menus", asOwner, nil); code != http.StatusServiceUnavailable {
		t.Errorf("code = %d, want 503", code)
	}
}

func TestMenusQRForPageAndEachMenu(t *testing.T) {
	menusHost(t, posterEntries, `{"path":"/menu","url":"https://example.com/menu"}`)
	code, body := adminGet(t, "/admin/menus", asOwner, nil)
	if code != http.StatusOK || body["ok"] != true || body["no_address"] != false {
		t.Fatalf("%d %v", code, body)
	}
	if body["menu_url"] != "https://example.com/menu" {
		t.Errorf("menu_url = %v", body["menu_url"])
	}
	if w, h := decodePNG(t, body["qr"].(string)); w != 512 || h != 512 {
		t.Errorf("poster code is %dx%d, want 512x512", w, h)
	}
	rows := body["menus"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %v, want 2 (the bad slug is skipped)", rows)
	}
	for i, want := range []string{"lunch", "dinner"} {
		r := rows[i].(map[string]any)
		if r["slug"] != want || r["url"] != "https://example.com/menu#"+want {
			t.Errorf("row %d = %v", i, r)
		}
		if strings.Contains(r["url"].(string), "?") {
			t.Errorf("row %d url has a query: %v", i, r["url"])
		}
		decodePNG(t, r["qr"].(string))
	}
}

func TestMenusNoQueryEver(t *testing.T) {
	menusHost(t, posterEntries, `{"path":"/menu","url":"https://example.com/menu?table=4#top"}`)
	_, body := adminGet(t, "/admin/menus", asOwner, map[string][]string{"table": {"4"}})
	if body["menu_url"] != "https://example.com/menu" {
		t.Errorf("menu_url = %v", body["menu_url"])
	}
	for _, r := range body["menus"].([]any) {
		if strings.ContainsAny(r.(map[string]any)["url"].(string), "?") {
			t.Errorf("row has a query: %v", r)
		}
	}
}

func TestMenusWithoutPageUseEntryURL(t *testing.T) {
	menusHost(t, posterEntries, "")
	_, body := adminGet(t, "/admin/menus", asOwner, nil)
	if body["menu_url"] != "" || body["qr"] != "" || body["no_address"] != false {
		t.Errorf("body = %v", body)
	}
	r := body["menus"].([]any)[0].(map[string]any)
	if r["url"] != "https://example.com/menu/lunch" {
		t.Errorf("row = %v", r)
	}
	decodePNG(t, r["qr"].(string))
}

func TestMenusRelativeOnlyNeedsAddress(t *testing.T) {
	menusHost(t, `[{"slug":"lunch","name":"Lunch","status":"published","path":"/menu/lunch","url":"/menu/lunch"}]`, `{"path":"/menu"}`)
	code, body := adminGet(t, "/admin/menus", asEditor, nil)
	if code != http.StatusOK || body["no_address"] != true || body["qr"] != "" {
		t.Fatalf("%d %v", code, body)
	}
	r := body["menus"].([]any)[0].(map[string]any)
	if r["url"] != "" || r["qr"] != "" || r["name"] != "Lunch" {
		t.Errorf("row = %v", r)
	}
}

func TestMenusAnswerIsNotCached(t *testing.T) {
	menusHost(t, posterEntries, "")
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/menus", Pattern: "/admin/menus", User: asOwner})
	if err != nil || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers = %v, err %v", res.Headers, err)
	}
}

func TestQRDataURIDrawsAPNG(t *testing.T) {
	if w, h := decodePNG(t, qrDataURI("https://example.com/menu#lunch")); w != qrSize || h != qrSize {
		t.Errorf("size %dx%d", w, h)
	}
}
