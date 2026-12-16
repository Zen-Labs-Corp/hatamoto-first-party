package main

import (
	"maps"
	"slices"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	sectionType     = "listing_search"
	mapType         = "listing_map"
	maxSearchBlocks = 2   // blocks filled per page: bounds the hook time
	maxAreaOptions  = 200 // entries read for the area select
)

func init() { guest.OnFilter(sdk.RenderPage, searchPage) }

// searchPage fills every listing_search block of the page (at most two) with
// results, then every listing_map block. It never fails a render: bad props,
// a host error or a panic leaves the page, or that block, as it was. A page
// without such a block makes no host call (beyond recording a map section).
func searchPage(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	visible := func(typ string) bool {
		return slices.ContainsFunc(p.Blocks, func(b sdk.Block) bool { return b.Type == typ && !b.Hidden })
	}
	hasSearch, hasMapBlock := visible(sectionType), visible(mapType)
	if hasMapBlock {
		trackMapPage(p)
	}
	if !hasSearch && !hasMapBlock {
		return p, nil
	}
	s := loadSettings()
	blocks := slices.Clone(p.Blocks)
	areas := areaCache{}
	if hasSearch {
		fillSearch(p, blocks, s, areas)
	}
	if hasMapBlock {
		fillMaps(p, blocks, s, areas)
	}
	p.Blocks = blocks
	return p, nil
}

// areaSet is the area filter options of one content type and their ids.
type areaSet struct {
	options []option
	ids     map[string]bool
}

// areaCache holds one entities.list per content type and render.
type areaCache map[string]areaSet

// forSpec returns the options and ids of the spec's area filter, if it has one.
func (c areaCache) forSpec(spec searchSpec) ([]option, map[string]bool) {
	var areas []option
	ids := map[string]bool{}
	for _, f := range spec.Filters {
		if f.Key != "area" {
			continue
		}
		set, ok := c[f.Schema]
		if !ok {
			set.options = areaOptions(f.Schema)
			set.ids = map[string]bool{}
			for _, o := range set.options {
				set.ids[o.Text] = true
			}
			c[f.Schema] = set
		}
		areas, ids = set.options, set.ids
	}
	return areas, ids
}

// fillSearch sets the view model of each visible listing_search block in blocks.
func fillSearch(p sdk.PageContext, blocks []sdk.Block, s settings, areaSets areaCache) {
	path := sitePath(p.Path)
	if path == "" || strings.ContainsAny(path, "?#") {
		return
	}
	hasMap := s.TileURL != "" && slices.ContainsFunc(blocks, func(b sdk.Block) bool {
		return b.Type == mapType && !b.Hidden && mapMode(b) == "results"
	})
	filled := 0
	for i, b := range blocks {
		if b.Type != sectionType || b.Hidden || filled == maxSearchBlocks {
			continue
		}
		filled++
		spec := parseSpec(b.Content, s)
		areas, ids := areaSets.forSpec(spec)
		q := readQuery(p.Query, spec, ids)
		archive := isArchive(spec, s)
		stmt := buildSearch(spec, q, s, archive)
		sql, args := stmt.pageSQL(spec.PerPage, (q.Page-1)*spec.PerPage)
		var res searchResult
		if dbJSON(sql, &res, args...) != nil {
			continue
		}
		var hints map[string]int
		if res.Total == 0 {
			if w, wargs := stmt.widenSQL(); w != "" {
				_ = dbJSON(w, &hints, wargs...)
			}
		}
		c := maps.Clone(b.Content)
		if c == nil {
			c = map[string]any{}
		}
		c["lst"] = searchView(path, spec, q, res, hints, areas, archive, s, hasMap)
		b.Content = c
		blocks[i] = b
	}
}

// areaOptions lists the published entries of the area content type, by name.
// A host error gives none (the area filter is then ignored).
func areaOptions(schema string) []option {
	var out struct {
		Items []entityDTO `json:"items"`
	}
	// A page over the host's result cap is refused: ask for fewer entries, as
	// the sync does.
	for limit := maxAreaOptions; ; limit = smallerPage(limit) {
		args := map[string]any{"schema_slug": schema, "status": "published", "limit": limit}
		err := callHost(sdk.FnEntitiesList, args, &out)
		if err == nil {
			break
		}
		if !isInvalid(err) || limit <= smallestPage {
			return nil
		}
	}
	var opts []option
	for _, e := range out.Items {
		if name := label(e.Name); e.ID != "" && name != "" && len(opts) < maxAreaOptions {
			opts = append(opts, option{Value: e.ID, Text: e.ID, Label: name})
		}
	}
	slices.SortStableFunc(opts, func(a, b option) int { return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)) })
	return opts
}

// trackMapPage records that the page shows a map section, so the head filter
// (which runs after render.page) loads the map assets on it. An error is
// ignored: the page then renders without a map script.
func trackMapPage(p sdk.PageContext) {
	if p.Entity == nil || p.Entity.ID == "" {
		return
	}
	_ = dbExec("INSERT INTO lst_map_pages (entity_id) VALUES ($1) ON CONFLICT DO NOTHING", p.Entity.ID)
}
