package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	boardGen  string
	// deadGen is a token that did not match after a rebuild: its render is
	// outdated, and its remaining calls fail without reloading the board.
	deadGen string
)

// errBoardChanged is returned by an indexed func whose token no longer matches
// the snapshot: the render would mix two versions of the menus, so it fails
// and the page is not cached.
var errBoardChanged = errors.New("menu board changed during the render")

// boardToken names the content of a snapshot.
func boardToken(b boardView) string {
	raw, _ := json.Marshal(b)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func setBoard(b boardView) {
	boardSnap, boardTime, boardOK, boardGen = b, menuNow(), true, boardToken(b)
}

// boardLoader reads the board; tests replace it.
var boardLoader = loadBoard

// invalidateBoard drops the snapshot (this instance only).
func invalidateBoard() { boardOK = false }

// currentBoard returns the snapshot, rebuilding it after menuTTL. A host
// error is returned and not cached, so the next call retries.
func currentBoard() (boardView, error) {
	if boardOK && menuNow().Sub(boardTime) < menuTTL {
		return boardSnap, nil
	}
	b, err := boardLoader()
	if err != nil {
		logStep("menus", err)
		return boardView{}, err
	}
	setBoard(b)
	return boardSnap, nil
}

// freshBoard always rebuilds the snapshot (the start of a render).
func freshBoard() (boardView, error) {
	invalidateBoard()
	return currentBoard()
}

// boardForGen returns the snapshot only if it is the version the render started
// with. It rebuilds once when this instance holds another version, and fails
// when the content still differs.
func boardForGen(gen string) (boardView, error) {
	b, err := currentBoard()
	if err != nil {
		return boardView{}, err
	}
	if boardGen != gen {
		if gen == deadGen {
			return boardView{}, errBoardChanged
		}
		if b, err = freshBoard(); err != nil {
			return boardView{}, err
		}
		if boardGen != gen {
			deadGen = gen
			return boardView{}, errBoardChanged
		}
	}
	return b, nil
}

func init() {
	// An empty answer for a host error or a changed board must not be
	// page-cached; a failed func is served no-store.
	guest.OnFunc("menu_board", boardFunc)
	guest.OnFunc("menu", indexed(menuFunc))
	guest.OnFunc("menu_section", indexed(sectionFunc))
	guest.OnFunc("menu_item", indexed(itemFunc))
	guest.OnFunc("menu_allergen", indexed(allergenFunc))
}

// boardFunc is `menu_board "gen"` or `menu_board <gen> <field>` with field
// count, has_diets, notice or checked. gen rebuilds the snapshot and returns
// its token; the other fields take that token like the indexed funcs, so a
// stale instance cannot answer from another version of the menus.
func boardFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	var b boardView
	switch len(args) {
	case 1:
		if field, ok := fieldArg(args[0]); !ok || field != "gen" {
			return "", nil
		}
		if _, err = freshBoard(); err != nil {
			return "", err
		}
		return boardGen, nil
	case 2:
	default:
		return "", nil
	}
	gen, ok1 := fieldArg(args[0])
	field, ok2 := fieldArg(args[1])
	if !ok1 || !ok2 {
		return "", nil
	}
	if b, err = boardForGen(gen); err != nil {
		return "", err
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
func menuFunc(b boardView, args []json.RawMessage) string {
	if len(args) != 2 {
		return ""
	}
	i, ok1 := indexArg(args[0])
	field, ok2 := fieldArg(args[1])
	if !ok1 || !ok2 || i >= len(b.Menus) {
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
func sectionFunc(b boardView, args []json.RawMessage) string {
	if len(args) != 3 {
		return ""
	}
	mi, ok1 := indexArg(args[0])
	si, ok2 := indexArg(args[1])
	field, ok3 := fieldArg(args[2])
	if !ok1 || !ok2 || !ok3 {
		return ""
	}
	if mi >= len(b.Menus) || si >= len(b.Menus[mi].Sections) {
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

// itemFunc is `menu_item <m> <s> <i> <field>` or, with the items of a menu
// counted through in one run, `menu_item <m> <k> <field>`. The second form
// also answers section (the section's name, on its first item) and opens ("1"
// on the first item of a section): core allows a plugin template two nested
// ranges, and menus, sections and items would be three.
func itemFunc(b boardView, args []json.RawMessage) string {
	if len(args) == 3 {
		return flatItemFunc(b, args)
	}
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
	if mi >= len(b.Menus) || si >= len(b.Menus[mi].Sections) || ii >= len(b.Menus[mi].Sections[si].Items) {
		return ""
	}
	return itemField(b.Menus[mi].Sections[si].Items[ii], field)
}

// flatItemFunc is the `menu_item <m> <k> <field>` form of itemFunc.
func flatItemFunc(b boardView, args []json.RawMessage) string {
	mi, ok1 := indexArg(args[0])
	k, ok2 := indexArg(args[1])
	field, ok3 := fieldArg(args[2])
	if !ok1 || !ok2 || !ok3 || mi >= len(b.Menus) {
		return ""
	}
	for _, s := range b.Menus[mi].Sections {
		if k >= len(s.Items) {
			k -= len(s.Items)
			continue
		}
		switch field {
		case "opens":
			return flag(k == 0)
		case "section":
			if k == 0 {
				return s.Name
			}
			return ""
		}
		return itemField(s.Items[k], field)
	}
	return ""
}

func itemField(it itemView, field string) string {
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
func allergenFunc(b boardView, args []json.RawMessage) string {
	if len(args) != 2 {
		return ""
	}
	n, ok1 := indexArg(args[0])
	field, ok2 := fieldArg(args[1])
	if !ok1 || !ok2 || field != "label" {
		return ""
	}
	if n >= len(b.Key) {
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

// indexed turns a func body into a registered func. The first argument is
// the token from `menu_board "gen"`; the body sees only the snapshot of that
// version. A host error or a changed board is an error, which keeps the page
// out of the cache; an index past the end gives "".
func indexed(fn func(boardView, []json.RawMessage) string) func([]json.RawMessage) (string, error) {
	return func(args []json.RawMessage) (out string, err error) {
		defer func() {
			if recover() != nil {
				out, err = "", nil
			}
		}()
		if len(args) == 0 {
			return "", nil
		}
		gen, ok := fieldArg(args[0])
		if !ok {
			return "", nil
		}
		b, err := boardForGen(gen)
		if err != nil {
			return "", err
		}
		return fn(b, args[1:]), nil
	}
}
