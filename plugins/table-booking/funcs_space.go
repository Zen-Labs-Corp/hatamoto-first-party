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

// The listing section reads the spaces through a snapshot, like the menu board
// (funcs_menu.go): a plugin template can call only the plugin's own funcs, the
// snapshot lives menuTTL per wasm instance, and a token ties every call of one
// render to one version.
var (
	spaceSnap []spaceView
	spaceTime time.Time
	spaceOK   bool
	spaceGen  string
	// deadSpaceGen is a token that did not match after a rebuild; its remaining
	// calls fail without reloading.
	deadSpaceGen string
)

// errSpacesChanged fails a call whose token no longer matches the snapshot, so
// a render never mixes two versions and the page is not cached.
var errSpacesChanged = errors.New("spaces changed during the render")

// spaceLoader reads the spaces; tests replace it.
var spaceLoader = listSpaces

func spaceToken(list []spaceView) string {
	raw, _ := json.Marshal(list)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func setSpaces(list []spaceView) {
	spaceSnap, spaceTime, spaceOK, spaceGen = list, menuNow(), true, spaceToken(list)
}

func invalidateSpaces() { spaceOK = false }

func currentSpaces() ([]spaceView, error) {
	if spaceOK && menuNow().Sub(spaceTime) < menuTTL {
		return spaceSnap, nil
	}
	list, err := spaceLoader()
	if err != nil {
		logStep("spaces", err)
		return nil, err
	}
	setSpaces(list)
	return spaceSnap, nil
}

func freshSpaces() ([]spaceView, error) {
	invalidateSpaces()
	return currentSpaces()
}

// spacesForGen returns the snapshot only if it is the version the render
// started with, rebuilding once when this instance holds another version.
func spacesForGen(gen string) ([]spaceView, error) {
	list, err := currentSpaces()
	if err != nil {
		return nil, err
	}
	if spaceGen != gen {
		if gen == deadSpaceGen {
			return nil, errSpacesChanged
		}
		if list, err = freshSpaces(); err != nil {
			return nil, err
		}
		if spaceGen != gen {
			deadSpaceGen = gen
			return nil, errSpacesChanged
		}
	}
	return list, nil
}

func init() {
	guest.OnFunc("space_cards", spaceCardsFunc)
	guest.OnFunc("space", spaceFunc)
}

// spaceCardsFunc is `space_cards "gen"` (rebuilds the snapshot, returns its
// token) or `space_cards <gen> "count"` (how many spaces, at most
// maxSpaceCards; "" when none).
func spaceCardsFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	switch len(args) {
	case 1:
		if field, ok := fieldArg(args[0]); !ok || field != "gen" {
			return "", nil
		}
		if _, err = freshSpaces(); err != nil {
			return "", err
		}
		return spaceGen, nil
	case 2:
		gen, ok1 := fieldArg(args[0])
		field, ok2 := fieldArg(args[1])
		if !ok1 || !ok2 || field != "count" {
			return "", nil
		}
		list, err := spacesForGen(gen)
		if err != nil || len(list) == 0 {
			return "", err
		}
		return strconv.Itoa(min(len(list), maxSpaceCards)), nil
	}
	return "", nil
}

// spaceFunc is `space <gen> <i> <field>`.
func spaceFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 3 {
		return "", nil
	}
	gen, ok1 := fieldArg(args[0])
	i, ok2 := indexArg(args[1])
	field, ok3 := fieldArg(args[2])
	if !ok1 || !ok2 || !ok3 {
		return "", nil
	}
	list, err := spacesForGen(gen)
	if err != nil || i >= len(list) || i >= maxSpaceCards {
		return "", err
	}
	s := list[i]
	switch field {
	case "name":
		return s.Name, nil
	case "url":
		return s.URL, nil
	case "summary":
		return s.Summary, nil
	case "seated":
		return countText(s.Seated), nil
	case "standing":
		return countText(s.Standing), nil
	case "minimum_spend":
		return s.MinSpend, nil
	case "photo":
		return s.Photo, nil
	case "exclusive":
		return flag(s.Exclusive), nil
	case "enquire_href":
		return s.enquireHref(), nil
	}
	return "", nil
}

// countText prints a seat count; 0 means not given and prints nothing.
func countText(n int) string {
	if n < 1 {
		return ""
	}
	return strconv.Itoa(n)
}
