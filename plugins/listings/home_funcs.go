package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("placed", placedFunc)
	guest.OnFunc("latest", latestFunc)
}

// placedHomeKey caches the flattened cards of the site placements for the
// plain home section; dropPlacedCache forgets it with the other placed keys.
const placedHomeKey = "placed:home"

// placedFunc is the template func placed: one text field of the i-th active
// placement of the site scope (`placed "home" 0 "name"`). Scope "home" or ""
// is the site scope; any other scope gives "". It never returns an error: ""
// when the index, the field or anything else is off.
func placedFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 3 {
		return "", nil
	}
	var scope, field string
	if json.Unmarshal(args[0], &scope) != nil || (scope != "" && scope != "home") {
		return "", nil
	}
	i, ok := intArg(args[1])
	if !ok || json.Unmarshal(args[2], &field) != nil {
		return "", nil
	}
	cards, ok := homeCards()
	if !ok || i < 0 || i >= len(cards) {
		return "", nil
	}
	return cards[i][field], nil
}

// intArg reads a JSON number (or numeric text) argument as an int.
func intArg(raw jsontext.Value) (int, bool) {
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return int(f), true
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		var n int
		if _, err := fmt.Sscanf(s, "%d", &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

// homeCards is the flattened site placement cards, from kv or, on a miss,
// from the index (settings are read only then).
func homeCards() ([]map[string]string, bool) {
	var cards []map[string]string
	if found, err := kvGet(placedHomeKey, &cards); err == nil && found {
		return cards, true
	}
	s := loadSettings()
	rows, ok := placedSiteRows(s)
	if !ok {
		return nil, false
	}
	placed := placedCards(rows, parseSpec(nil, s), false)
	if len(placed) > s.Place.FeaturedCap {
		placed = placed[:max(s.Place.FeaturedCap, 0)]
	}
	cards = make([]map[string]string, 0, len(placed))
	for _, c := range placed {
		flat := map[string]string{}
		for k, v := range c {
			if str, ok := v.(string); ok {
				flat[k] = str
			}
		}
		if flat["rating"] != "" {
			flat["rating"] = flat["stars"] + " " + flat["rating"] + " " + flat["rating_count"]
		}
		cards = append(cards, flat)
	}
	_ = kvSetTTL(placedHomeKey, cards, placedCacheTTL)
	return cards, true
}

// latestKey caches the flattened newest reviews for the plain home section;
// syncRating and onEntityDeleted drop it through dropLatestCache.
const latestKey = "reviews:latest"

// latestFunc is the template func latest: one text field of the i-th newest
// published review (`latest 6 0 "entry"`). The limit is the section prop (a
// number or numeric text), clamped to 1..latestDefaultMax. It never returns an
// error: "" when the index, the field or anything else is off.
func latestFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 3 {
		return "", nil
	}
	var limit any
	var field string
	if json.Unmarshal(args[0], &limit) != nil || json.Unmarshal(args[2], &field) != nil {
		return "", nil
	}
	i, ok := intArg(args[1])
	n := min(max(latestLimit(limit), 1), latestDefaultMax)
	if !ok || i < 0 || i >= n {
		return "", nil
	}
	items, ok := homeReviews()
	if !ok || i >= len(items) {
		return "", nil
	}
	return items[i][field], nil
}

// homeReviews is the newest reviews, as flat text fields, from kv or, on a
// miss, from the index. Only fields safe to print are kept.
func homeReviews() ([]map[string]string, bool) {
	var items []map[string]string
	if found, err := kvGet(latestKey, &items); err == nil && found {
		return items, true
	}
	raw := reviewsLatest(latestDefaultMax)
	if raw == "" {
		return nil, false
	}
	var rows []map[string]any
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return nil, false
	}
	items = make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		flat := map[string]string{}
		for _, k := range []string{"stars_text", "entry", "href", "body", "name"} {
			flat[k], _ = r[k].(string)
		}
		items = append(items, flat)
	}
	_ = kvSetTTL(latestKey, items, placedCacheTTL)
	return items, true
}

// dropLatestCache forgets the cached newest reviews. A failure only leaves the
// cache to expire on its own.
func dropLatestCache() {
	_ = callHost(sdk.FnKVDelete, map[string]any{"key": latestKey}, nil)
}
