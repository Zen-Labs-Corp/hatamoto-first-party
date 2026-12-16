package main

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	maxMapBlocks = 2   // blocks filled per page: bounds the hook time
	maxMapPoints = 300 // markers of one results map
)

// mapMode is the mode of a listing_map block: "results" (default), "point",
// or "entry" (theme dispatch, left as it is).
func mapMode(b sdk.Block) string {
	switch m, _ := b.Content["mode"].(string); m {
	case "point", "entry":
		return m
	}
	return "results"
}

// mapRow is one row of mapSQL.
type mapRow struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	PriceMinor *int64   `json:"price_minor"`
	Currency   string   `json:"currency"`
	Precision  string   `json:"precision"`
	Lat        *float64 `json:"lat"`
	Lng        *float64 `json:"lng"`
}

// fillMaps sets the view model "lst" of each visible results or point
// listing_map block (at most two). A block whose data cannot be read, and
// every block while maps are off, is left as it was and renders nothing.
func fillMaps(p sdk.PageContext, blocks []sdk.Block, s settings, areaSets areaCache) {
	if s.TileURL == "" {
		return
	}
	var searchBlock *sdk.Block
	for i := range blocks {
		if blocks[i].Type == sectionType && !blocks[i].Hidden {
			searchBlock = &blocks[i]
			break
		}
	}
	filled := 0
	for i, b := range blocks {
		mode := mapMode(b)
		if b.Type != mapType || b.Hidden || mode == "entry" || filled == maxMapBlocks {
			continue
		}
		filled++
		var points [][]any
		var ok bool
		if mode == "point" {
			points, ok = officePoints()
		} else {
			points, ok = resultPoints(p, b, searchBlock, s, areaSets)
		}
		if !ok {
			continue
		}
		raw, err := json.Marshal(points)
		if err != nil {
			continue
		}
		name, _ := b.Content["label"].(string)
		if name = label(name); name == "" {
			name = "Map"
		}
		c := maps.Clone(b.Content)
		if c == nil {
			c = map[string]any{}
		}
		c["lst"] = map[string]any{"class": "lst-map lst-map-" + mode, "mode": mode, "points": string(raw), "label": name, "credit": s.credit()}
		b.Content = c
		blocks[i] = b
	}
}

// officePoints is the office point set by the geocode cron; ok is false when
// there is none.
func officePoints() ([][]any, bool) {
	var pt struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	}
	if found, err := kvGet(keyOfficePoint, &pt); err != nil || !found || pt.Lat == nil || pt.Lng == nil {
		return nil, false
	}
	return [][]any{{*pt.Lat, *pt.Lng, 0, "", ""}}, true
}

// resultPoints lists the public points of the entries the page's search (the
// first listing_search block, else the map block's own props) matches.
func resultPoints(p sdk.PageContext, b sdk.Block, searchBlock *sdk.Block, s settings, areaSets areaCache) ([][]any, bool) {
	content := b.Content
	if searchBlock != nil {
		content = searchBlock.Content
	}
	spec := parseSpec(content, s)
	_, ids := areaSets.forSpec(spec)
	q := readQuery(p.Query, spec, ids)
	archive := isArchive(spec, s)
	stmt := buildSearch(spec, q, s, archive)
	if hasDependents(spec) && dropOrphans(spec, &q, stmt) {
		stmt = buildSearch(spec, q, s, archive)
	}
	sql, args := stmt.mapSQL(maxMapPoints)
	var rows []mapRow
	if dbJSON(sql, &rows, args...) != nil {
		return nil, false
	}
	points := make([][]any, 0, len(rows))
	for _, r := range rows {
		if r.Lat == nil || r.Lng == nil {
			continue
		}
		lat, lng, radius := publicPoint(r.ID, *r.Lat, *r.Lng, r.Precision, s.AreaRadiusM)
		tag := ""
		if r.PriceMinor != nil {
			tag = compactPrice(*r.PriceMinor, r.Currency)
		}
		points = append(points, []any{lat, lng, radius, tag, sitePath(r.Path)})
	}
	return points, true
}

// compactPrice is a short price for a map marker: 425k, 1.2m, or the whole
// amount below 10,000 ("£1,150").
func compactPrice(minor int64, currency string) string {
	units := minor / 100
	sym := priceSymbol(currency)
	short := func(v, div int64, suffix string) string {
		tenths := (v*10 + div/2) / div
		out := strconv.FormatInt(tenths/10, 10)
		if f := tenths % 10; f != 0 {
			out += "." + strconv.FormatInt(f, 10)
		}
		return sym + out + suffix
	}
	switch {
	case units >= 999_950:
		return short(units, 1_000_000, "m")
	case units >= 10_000:
		return short(units, 1_000, "k")
	}
	return sym + strings.TrimSpace(groupDigits(int(units)))
}
