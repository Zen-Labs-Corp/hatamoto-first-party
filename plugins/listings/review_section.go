package main

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	reviewsSectionType = "listing_reviews"
	latestDefaultLimit = 6 // the limit when the prop is absent
)

// fillReviews sets the view model "lst" of every visible listing_reviews block:
// the reviews of one entry, or with the prop kind "latest" the newest reviews
// of the site. A plugin template cannot decode the JSON of the
// reviews func (core only lets it call the plugin's own funcs), so the data
// reaches the section through render.page like every other listings section.
// A block whose data is not available is left as it was and renders nothing.
func fillReviews(blocks []sdk.Block, s settings) {
	for i, b := range blocks {
		if b.Hidden || b.Type != reviewsSectionType {
			continue
		}
		if paramText(b.Content["kind"]) == "latest" {
			if items := reviewsDoc(reviewsLatest(min(max(latestLimit(b.Content["limit"]), 1), latestDefaultMax))); items != nil {
				blocks[i].Content = withLst(b.Content, map[string]any{"latest": true, "items": items})
			}
			continue
		}
		id := strings.TrimSpace(paramText(b.Content["entry"]))
		if !entryIDRe.MatchString(id) {
			continue
		}
		if doc, ok := reviewsDoc(reviewsEntry(id, s)).(map[string]any); ok {
			doc["id"] = id
			if truthyProp(b.Content["claim"]) {
				doc["claim"] = true
				doc["claimed"] = entryClaimed(id)
			}
			blocks[i].Content = withLst(b.Content, doc)
		}
	}
}

// reviewsDoc decodes the text a reviews func answers; nil for "" or bad JSON.
func reviewsDoc(text string) any {
	var v any
	if text == "" || json.Unmarshal([]byte(text), &v) != nil {
		return nil
	}
	return v
}

// withLst returns a copy of the block content with "lst" set.
func withLst(content map[string]any, lst any) map[string]any {
	c := maps.Clone(content)
	if c == nil {
		c = map[string]any{}
	}
	c["lst"] = lst
	return c
}

// latestLimit is the prop limit as the reviews func takes it: a number or a
// numeric text; anything else gives the default.
func latestLimit(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		if k, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return k
		}
	}
	return latestDefaultLimit
}

// truthyProp reads a boolean prop: true, or the text "true" or "1".
func truthyProp(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		x = strings.TrimSpace(x)
		return x == "true" || x == "1"
	}
	return false
}
