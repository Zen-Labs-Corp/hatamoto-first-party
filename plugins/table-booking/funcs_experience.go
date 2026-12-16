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

// The listing section reads the experiences through a snapshot, like the menu board
// (funcs_menu.go): a plugin template can call only the plugin's own funcs, the
// snapshot lives menuTTL per wasm instance, and a token ties every call of one
// render to one version.
var (
	expSnap []expCardView
	expTime time.Time
	expOK   bool
	expGen  string
	// deadExpGen is a token that did not match after a rebuild; its remaining
	// calls fail without reloading.
	deadExpGen string
)

// errExpsChanged fails a call whose token no longer matches the snapshot, so
// a render never mixes two versions and the page is not cached.
var errExpsChanged = errors.New("experiences changed during the render")

// expLoader reads the experiences; tests replace it.
var expLoader = listExpCards

func expToken(list []expCardView) string {
	raw, _ := json.Marshal(list)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func setExps(list []expCardView) {
	expSnap, expTime, expOK, expGen = list, menuNow(), true, expToken(list)
}

func invalidateExps() { expOK = false }

func currentExps() ([]expCardView, error) {
	if expOK && menuNow().Sub(expTime) < menuTTL {
		return expSnap, nil
	}
	list, err := expLoader()
	if err != nil {
		logStep("experiences", err)
		return nil, err
	}
	setExps(list)
	return expSnap, nil
}

func freshExps() ([]expCardView, error) {
	invalidateExps()
	return currentExps()
}

// expsForGen returns the snapshot only if it is the version the render
// started with, rebuilding once when this instance holds another version.
func expsForGen(gen string) ([]expCardView, error) {
	list, err := currentExps()
	if err != nil {
		return nil, err
	}
	if expGen != gen {
		if gen == deadExpGen {
			return nil, errExpsChanged
		}
		if list, err = freshExps(); err != nil {
			return nil, err
		}
		if expGen != gen {
			deadExpGen = gen
			return nil, errExpsChanged
		}
	}
	return list, nil
}

func init() {
	guest.OnFunc("experience_cards", expCardsFunc)
	guest.OnFunc("experience", expFunc)
}

// expCardsFunc is `experience_cards "gen"` (rebuilds the snapshot, returns its
// token) or `experience_cards <gen> "count"` (how many experiences, at most
// maxExpCards; "" when none).
func expCardsFunc(args []json.RawMessage) (out string, err error) {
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
		if _, err = freshExps(); err != nil {
			return "", err
		}
		return expGen, nil
	case 2:
		gen, ok1 := fieldArg(args[0])
		field, ok2 := fieldArg(args[1])
		if !ok1 || !ok2 || field != "count" {
			return "", nil
		}
		list, err := expsForGen(gen)
		if err != nil || len(list) == 0 {
			return "", err
		}
		return strconv.Itoa(min(len(list), maxExpCards)), nil
	}
	return "", nil
}

// expFunc is `experience <gen> <i> <field>`.
func expFunc(args []json.RawMessage) (out string, err error) {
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
	list, err := expsForGen(gen)
	if err != nil || i >= len(list) || i >= maxExpCards {
		return "", err
	}
	x := list[i]
	switch field {
	case "name":
		return x.Name, nil
	case "url":
		return x.URL, nil
	case "summary":
		return x.Summary, nil
	case "price":
		return x.Price, nil
	case "guests":
		return x.Guests, nil
	case "duration":
		return x.Duration, nil
	case "photo":
		return x.Photo, nil
	case "code":
		return x.Code, nil
	case "book_href":
		return x.bookHref(), nil
	}
	return "", nil
}
