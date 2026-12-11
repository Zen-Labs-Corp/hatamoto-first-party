package main

import (
	"encoding/json"
	"strconv"
	"time"

	"hatamoto.dev/sdk/guest"
)

// The menu board is read through a snapshot because a plugin template can
// call only the plugin's own funcs. One snapshot per wasm instance, rebuilt by
// the first call after menuTTL; it is short so that an owner's edit shows
// within a moment.
const menuTTL = 2 * time.Second

var (
	boardSnap boardView
	boardTime time.Time
	boardOK   bool
)

// invalidateBoard drops the snapshot (this instance only).
func invalidateBoard() { boardOK = false }

// currentBoard returns the snapshot, rebuilding it after menuTTL. A host
// error is returned and not cached, so the next call retries.
func currentBoard() (boardView, error) {
	if boardOK && menuNow().Sub(boardTime) < menuTTL {
		return boardSnap, nil
	}
	b, err := loadBoard()
	if err != nil {
		logStep("menus", err)
		return boardView{}, err
	}
	boardSnap, boardTime, boardOK = b, menuNow(), true
	return boardSnap, nil
}

func init() {
	// menu_board is the one func that may fail: an empty answer for a host
	// error must not be page-cached, a failed func is served no-store.
	guest.OnFunc("menu_board", boardFunc)
	guest.OnFunc("menu", safe(menuFunc))
	guest.OnFunc("menu_section", safe(sectionFunc))
	guest.OnFunc("menu_item", safe(itemFunc))
	guest.OnFunc("menu_allergen", safe(allergenFunc))
}

// boardFunc is `menu_board <field>`: count, has_diets, notice, checked.
func boardFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 1 {
		return "", nil
	}
	field, ok := fieldArg(args[0])
	if !ok {
		return "", nil
	}
	b, err := currentBoard()
	if err != nil {
		if field == "count" {
			return "", err
		}
		return "", nil
	}
	switch field {
	case "count":
		if len(b.Menus) == 0 {
			return "", nil
		}
		return strconv.Itoa(len(b.Menus)), nil
	case "has_diets":
		return flag(b.HasDiets), nil
	case "notice":
		return b.Notice, nil
	case "checked":
		return b.Checked, nil
	}
	return "", nil
}

// menuFunc is `menu <m> <field>`.
func menuFunc(args []json.RawMessage) string {
	if len(args) != 2 {
		return ""
	}
	i, ok1 := indexArg(args[0])
	field, ok2 := fieldArg(args[1])
	if !ok1 || !ok2 {
		return ""
	}
	b, err := currentBoard()
	if err != nil || i >= len(b.Menus) {
		return ""
	}
	m := b.Menus[i]
	switch field {
	case "slug":
		return m.Slug
	case "name":
		return m.Name
	case "served":
		return m.Served
	case "notes":
		return m.Notes
	case "when":
		return m.When
	case "updated":
		return m.Updated
	case "url":
		if m.URL != "" {
			return m.URL
		}
		return m.Path
	}
	return ""
}

// sectionFunc is `menu_section <m> <s> <field>`: name, items.
func sectionFunc(args []json.RawMessage) string {
	if len(args) != 3 {
		return ""
	}
	mi, ok1 := indexArg(args[0])
	si, ok2 := indexArg(args[1])
	field, ok3 := fieldArg(args[2])
	if !ok1 || !ok2 || !ok3 {
		return ""
	}
	b, err := currentBoard()
	if err != nil || mi >= len(b.Menus) || si >= len(b.Menus[mi].Sections) {
		return ""
	}
	s := b.Menus[mi].Sections[si]
	switch field {
	case "name":
		return s.Name
	case "items":
		return strconv.Itoa(len(s.Items))
	}
	return ""
}

// itemFunc is `menu_item <m> <s> <i> <field>`.
func itemFunc(args []json.RawMessage) string {
	if len(args) != 4 {
		return ""
	}
	mi, ok1 := indexArg(args[0])
	si, ok2 := indexArg(args[1])
	ii, ok3 := indexArg(args[2])
	field, ok4 := fieldArg(args[3])
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return ""
	}
	b, err := currentBoard()
	if err != nil || mi >= len(b.Menus) || si >= len(b.Menus[mi].Sections) || ii >= len(b.Menus[mi].Sections[si].Items) {
		return ""
	}
	it := b.Menus[mi].Sections[si].Items[ii]
	switch field {
	case "name":
		return it.Name
	case "description":
		return it.Description
	case "price":
		return it.Price
	case "photo":
		return it.Photo
	case "classes":
		return it.Classes
	case "diets":
		return it.Diets
	case "allergens":
		return it.Allergens
	case "sold_out":
		if it.SoldOut {
			return "Sold out"
		}
	}
	return ""
}

// allergenFunc is `menu_allergen <n> <field>`: label.
func allergenFunc(args []json.RawMessage) string {
	if len(args) != 2 {
		return ""
	}
	n, ok1 := indexArg(args[0])
	field, ok2 := fieldArg(args[1])
	if !ok1 || !ok2 || field != "label" {
		return ""
	}
	b, err := currentBoard()
	if err != nil || n >= len(b.Key) {
		return ""
	}
	return b.Key[n]
}

func flag(v bool) string {
	if v {
		return "1"
	}
	return ""
}

// fieldArg reads a field name: a JSON string.
func fieldArg(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// indexArg reads a template int: a JSON number with no fraction, 0 or more.
func indexArg(raw json.RawMessage) (int, bool) {
	var p *float64
	if json.Unmarshal(raw, &p) != nil || p == nil || *p < 0 || *p != float64(int(*p)) || *p > 1e6 {
		return 0, false
	}
	return int(*p), true
}

// safe turns a func body into a registered func that never fails.
func safe(fn func([]json.RawMessage) string) func([]json.RawMessage) (string, error) {
	return func(args []json.RawMessage) (out string, err error) {
		defer func() {
			if recover() != nil {
				out, err = "", nil
			}
		}()
		return fn(args), nil
	}
}
