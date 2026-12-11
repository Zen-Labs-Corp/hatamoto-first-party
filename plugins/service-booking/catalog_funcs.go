package main

import (
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk/guest"
)

// menu and team are the template funcs of the plugin's own sections (contract
// section 22): plain text read from the catalogue snapshot, "" for anything
// unknown. Like every func here they never return an error.
const (
	funcMenu = "menu"
	funcTeam = "team"
)

func init() {
	guest.OnFunc(funcMenu, safe(menuFunc))
	guest.OnFunc(funcTeam, safe(teamFunc))
}

// selector picks one entry: a position in the list or an entry id, slug or
// path end.
type selector struct {
	index   int
	key     string
	byIndex bool
}

// readSelector reads a whole JSON number 0..9999 as a position and a JSON
// string of 1..200 characters as a key; a number is never a key.
func readSelector(raw json.RawMessage) (selector, bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return selector{}, false
	}
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || x < 0 || x > 9999 {
			return selector{}, false
		}
		return selector{index: int(x), byIndex: true}, true
	case string:
		key := strings.TrimSpace(x)
		if n := utf8.RuneCountInString(key); n < 1 || n > 200 {
			return selector{}, false
		}
		return selector{key: key}, true
	}
	return selector{}, false
}

// textArg reads a string argument; null reads as "".
func textArg(raw json.RawMessage) (string, bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "", false
	}
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(x), true
	}
	return "", false
}

// pathEnds reports whether key is the path or its end after a "/".
func pathEnds(path, key string) bool { return path == key || strings.HasSuffix(path, "/"+key) }

// findMenu: exact id, else exact slug, else a path ending in "/<key>"; the
// first match in list order.
func findMenu(list []menuItem, key string) (menuItem, bool) {
	for _, match := range []func(menuItem) bool{
		func(it menuItem) bool { return it.ID == key },
		func(it menuItem) bool { return it.Slug == key },
		func(it menuItem) bool { return pathEnds(it.Path, key) },
	} {
		for _, it := range list {
			if match(it) {
				return it, true
			}
		}
	}
	return menuItem{}, false
}

func findTeam(list []teamItem, key string) (teamItem, bool) {
	for _, match := range []func(teamItem) bool{
		func(it teamItem) bool { return it.ID == key },
		func(it teamItem) bool { return it.Slug == key },
		func(it teamItem) bool { return pathEnds(it.Path, key) },
	} {
		for _, it := range list {
			if match(it) {
				return it, true
			}
		}
	}
	return teamItem{}, false
}

// menuFunc is `menu <category> <selector> <field>`.
func menuFunc(args []json.RawMessage) string {
	if len(args) != 3 {
		return ""
	}
	cat, ok1 := textArg(args[0])
	field, ok2 := textArg(args[2])
	sel, ok3 := readSelector(args[1])
	if !ok1 || !ok2 || !ok3 {
		return ""
	}
	list := currentMenu()
	var it menuItem
	first := false // the first item of its category group in the filtered list
	if sel.byIndex {
		if cat != "" {
			var kept []menuItem
			for _, m := range list {
				if m.Category == cat {
					kept = append(kept, m)
				}
			}
			list = kept
		}
		if sel.index >= len(list) {
			return ""
		}
		it = list[sel.index]
		first = sel.index == 0 || list[sel.index-1].Category != it.Category
	} else {
		var found bool
		if it, found = findMenu(list, sel.key); !found {
			return ""
		}
	}
	switch field {
	case "name":
		return it.Name
	case "url":
		return it.Path
	case "price":
		return it.Price
	case "time":
		return it.Time
	case "meta":
		return it.Meta
	case "id":
		return it.ID
	case "book":
		if it.Bookable {
			return "/appointments?service=" + url.QueryEscape(it.ID)
		}
	case "group":
		if first {
			return "1"
		}
	case "cat":
		if first {
			return it.Category
		}
	}
	return ""
}

// teamFunc is `team <selector> <field>`.
func teamFunc(args []json.RawMessage) string {
	if len(args) != 2 {
		return ""
	}
	field, ok1 := textArg(args[1])
	sel, ok2 := readSelector(args[0])
	if !ok1 || !ok2 {
		return ""
	}
	list := currentTeam()
	var it teamItem
	if sel.byIndex {
		if sel.index >= len(list) {
			return ""
		}
		it = list[sel.index]
	} else {
		var found bool
		if it, found = findTeam(list, sel.key); !found {
			return ""
		}
	}
	switch field {
	case "name":
		return it.Name
	case "url":
		return it.Path
	case "role":
		return it.Role
	case "specs":
		return it.Specs
	case "days":
		return it.Days
	case "photo":
		return it.Photo
	case "id":
		return it.ID
	case "book":
		if it.Bookable {
			return "/appointments?staff=" + url.QueryEscape(it.ID)
		}
	}
	return ""
}
