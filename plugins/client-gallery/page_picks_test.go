package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// TestPageFavourites checks the favourites view: tiles of the picked files link to the file page, one db call and one thumbnail sign (ISC-11).
func TestPageFavourites(t *testing.T) {
	h := newPageFake(t, 5, map[string]any{"session": true, "pick_limit": 5, "me": pickMe(2, true)})
	h.pickedOrder = []string{"m1", "m3"}
	b := blockOf(t, h.render(map[string]string{"view": "favourites"}, nil))
	if b.Type != sectionPicks || b.Content["view"] != "favourites" || b.Content["count"] != 2 || b.Content["limit"] != 5 || b.Content["left"] != 3 ||
		b.Content["can_send"] != true || b.Content["action"] != "/p/client-gallery/send/"+pageCodeFixture || b.Content["back_href"] != "/g/"+pageCodeFixture ||
		b.Content["message"] != "2 files chosen, 3 left in your package." || b.Content["sent"] != false {
		t.Fatalf("favourites: %+v", b.Content)
	}
	tiles := tilesOf(b)
	if len(tiles) != 2 || tiles[0]["href"] != "/g/"+pageCodeFixture+"?photo=m1&set=party" || tiles[0]["picked"] != true {
		t.Fatalf("tiles: %+v", tiles)
	}
	if tiles[0]["anchor"] != "f-m1" || tiles[0]["near"] != "m3" || tiles[1]["near"] != "m1" {
		t.Errorf("anchor/near: %+v", tiles)
	}
	if h.count(sdk.FnDBQuery) != 2 || h.count(sdk.FnMediaSign) != 1 || h.fnCalls(sdk.FnMediaSign)[0].raw["size"] != "thumbnail" {
		t.Errorf("calls: %+v", h.calls)
	}
}

// TestPageFavouritesSingle checks a lone picked tile has no near file.
func TestPageFavouritesSingle(t *testing.T) {
	h := newPageFake(t, 5, map[string]any{"session": true, "pick_limit": 5, "me": pickMe(1, true)})
	h.pickedOrder = []string{"m1"}
	tiles := tilesOf(blockOf(t, h.render(map[string]string{"view": "favourites"}, nil)))
	if len(tiles) != 1 || tiles[0]["near"] != "" {
		t.Errorf("tiles: %+v", tiles)
	}
}

// TestPageFavouritesSkipsMissing checks a picked file the host refuses to sign is left out, and an outage still fails closed.
func TestPageFavouritesSkipsMissing(t *testing.T) {
	render := func(h *pageFake, order ...string) sdk.Block {
		h.pickedOrder = order
		return blockOf(t, h.render(map[string]string{"view": "favourites"}, nil))
	}
	me := map[string]any{"session": true, "pick_limit": 5, "me": pickMe(3, true)}
	h := newPageFake(t, 5, me)
	h.signMissing = map[string]bool{"m3": true}
	b := render(h, "m1", "m3", "m4")
	tiles := tilesOf(b)
	if len(tiles) != 2 || tiles[0]["id"] != "m1" || tiles[1]["id"] != "m4" || tiles[0]["near"] != "m4" || tiles[1]["near"] != "m1" || b.Content["error"] != nil {
		t.Fatalf("content %+v tiles %+v", b.Content, tiles)
	}
	if n := h.count(sdk.FnMediaSign); n != 4 {
		t.Errorf("media.sign calls = %d, want 1 + 3", n)
	}
	h = newPageFake(t, 5, me)
	h.signMissing = map[string]bool{"m1": true, "m3": true, "m4": true}
	b = render(h, "m1", "m3", "m4")
	if len(tilesOf(b)) != 0 || b.Content["error"] != nil {
		t.Errorf("all missing: %+v", b.Content)
	}
	h = newPageFake(t, 5, me)
	h.signErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	b = render(h, "m1", "m3", "m4")
	if len(tilesOf(b)) != 0 || b.Content["error"] != textNoFiles || h.count(sdk.FnMediaSign) != 1 {
		t.Errorf("outage: %+v, sign calls %d", b.Content, h.count(sdk.FnMediaSign))
	}
}

// TestPageSendView checks the send view makes no media call and shows each state (ISC-13, ISC-14, A3).
func TestPageSendView(t *testing.T) {
	sent := map[string]any{"at": "2026-08-02T21:14:00Z", "count": 38, "visitor": 5}
	cases := []struct {
		name    string
		g       map[string]any
		message string
		canSend bool
	}{
		{"open", map[string]any{"pick_limit": 60, "me": pickMe(38, true)}, "38 files chosen, 22 left in your package.", true},
		{"no limit", map[string]any{"me": pickMe(3, true)}, "3 files chosen.", true},
		{"empty", map[string]any{"me": pickMe(0, true)}, textEmptyList, false},
		{"no visitor yet", nil, textEmptyList, false},
		{"guest", map[string]any{"client_list": true, "me": pickMe(4, false)}, textGuestList, false},
		{"sent by me", map[string]any{"picks_open": false, "sent": sent, "me": pickMe(38, true)},
			"Sent. Your 38 picks are in. You can still look, but changes now need the gallery owner to reopen them.", false},
		{"sent elsewhere", map[string]any{"picks_open": false, "sent": map[string]any{"at": "2026-08-02T21:14:00Z", "count": 9, "visitor": 99}, "me": pickMe(2, true)}, textSentOther, false},
		{"preview", map[string]any{"preview": true}, textPreview, false},
	}
	for _, tc := range cases {
		g := map[string]any{"session": true}
		for k, v := range tc.g {
			g[k] = v
		}
		h := newPageFake(t, 3, g)
		b := blockOf(t, h.render(map[string]string{"view": "send"}, nil))
		if b.Type != sectionPicks || b.Content["message"] != tc.message || b.Content["can_send"] != tc.canSend {
			t.Errorf("%s: %+v", tc.name, b.Content)
		}
		if h.count(sdk.FnMediaSign) != 0 || h.count(sdk.FnDBQuery) != 1 {
			t.Errorf("%s: calls %+v", tc.name, h.calls)
		}
	}
	h := newPageFake(t, 3, map[string]any{"session": true, "picks_open": false, "sent": sent, "me": pickMe(38, true)})
	c := blockOf(t, h.render(map[string]string{"view": "send"}, nil)).Content
	if c["sent"] != true || c["sent_at"] != "2 August 2026, 21:14 UTC" {
		t.Errorf("sent props: %+v", c)
	}
}

// TestPagePicksNeedSession checks the views do not open the door and keep unknown view values on the grid.
func TestPagePicksNeedSession(t *testing.T) {
	h := newPageFake(t, 3, nil)
	for _, view := range []string{"favourites", "send"} {
		if b := blockOf(t, h.render(map[string]string{"view": view}, nil)); b.Type != sectionDoor {
			t.Errorf("%s without session: %s", view, b.Type)
		}
	}
	h.g["session"] = true
	if b := blockOf(t, h.render(map[string]string{"view": "other"}, nil)); b.Type != sectionGrid {
		t.Errorf("unknown view: %s", b.Type)
	}
	if !strings.Contains(sqlPickedTiles, "LIMIT 120") {
		t.Error("favourites are not capped")
	}
	assertGuardWords(t, sqlPickedTiles)
}
