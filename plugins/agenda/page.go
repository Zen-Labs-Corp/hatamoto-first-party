package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	pathAgenda = "/agenda"
	typeGrid   = "agenda_grid"
)

// pageFilter fills agenda_grid blocks on /agenda with the day's timetable. The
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
		return p, nil
	}
	locale := ""
	if p.Entity != nil {
		locale = p.Entity.Locale
	}
	c := buildGrid(pickLocale(rows, locale), s, p.Query["day"], p.Query["track"])
	c["capped"] = capped
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Type == typeGrid && (p.Path == pathAgenda || b.Fields["mode"] == "all") {
			blocks[i].Content = c
		}
	}
	p.Blocks = blocks
	return p, nil
}

func wantsGrid(p sdk.PageContext) bool {
	for _, b := range p.Blocks {
		if b.Type == typeGrid && (p.Path == pathAgenda || b.Fields["mode"] == "all") {
			return true
		}
	}
	return false
}
