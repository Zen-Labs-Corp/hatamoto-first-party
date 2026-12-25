package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	pathAgenda = "/agenda"
	pathMine   = "/my-agenda"
	typeGrid   = "agenda_grid"
)

// pageFilter fills agenda_grid blocks on /agenda with the day's timetable and on
// /my-agenda with the personal agenda (every session; the island picks the
// starred ones). The
// hook runs on every page of its paths, so any other path, and /agenda
// without such a block, returns at once and calls no host function. It fails
// open: a panic or a host error leaves the page as it was. A block asks for
// the grid by its path, or by a mode field "all".
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	if wantsCFP(p) {
		return fillCFP(p), nil
	}
	if !wantsGrid(p) {
		return p, nil
	}
	s := loadSettings()
	rows, capped, err := loadSchedule()
	if err != nil {
		// A returned error would fail open and bring the empty grid back, so
		// the blocks themselves say the agenda is unavailable.
		blocks := append([]sdk.Block(nil), p.Blocks...)
		for i, b := range blocks {
			if m := gridMode(p, b); m == "all" || m == "mine" {
				blocks[i].Content = map[string]any{"unavailable": true}
			}
		}
		p.Blocks = blocks
		return p, nil
	}
	locale := ""
	if p.Entity != nil {
		locale = p.Entity.Locale
	}
	var all, mine map[string]any
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		switch gridMode(p, b) {
		case "all":
			if all == nil {
				all = buildGrid(pickLocale(rows, locale), s, p.Query["day"], p.Query["track"])
				all["capped"] = capped
			}
			blocks[i].Content = all
		case "mine":
			if mine == nil {
				mine = buildMine(rows, capped)
			}
			blocks[i].Content = mine
		}
	}
	p.Blocks = blocks
	return p, nil
}

// gridMode says what an agenda_grid block shows: "mine" (the personal agenda)
// on /my-agenda or with the field mode "mine", "all" on /agenda or with the
// field mode "all", and "" for any other block.
func gridMode(p sdk.PageContext, b sdk.Block) string {
	if b.Type != typeGrid {
		return ""
	}
	switch {
	case p.Path == pathMine || b.Fields["mode"] == "mine":
		return "mine"
	case p.Path == pathAgenda || b.Fields["mode"] == "all":
		return "all"
	}
	return ""
}

func wantsGrid(p sdk.PageContext) bool {
	for _, b := range p.Blocks {
		if gridMode(p, b) != "" {
			return true
		}
	}
	return false
}
