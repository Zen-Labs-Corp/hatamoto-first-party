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
// results, then every listing_map block and the listing_alerts block. An
// indexed entry page under entryReviewsPrefix first gets a listing_reviews
// block appended when it holds none (withEntryReviews). It never fails a render: bad props,
// a host error or a panic leaves the page, or that block, as it was. A page
// without such a block makes no host call (beyond recording a map section).
func searchPage(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	var cached *settings
	get := func() settings {
		if cached == nil {
			s := loadSettings()
			cached = &s
		}
		return *cached
	}
	p.Blocks = withEntryReviews(p, get)
	visible := func(typ string) bool {
		return slices.ContainsFunc(p.Blocks, func(b sdk.Block) bool { return b.Type == typ && !b.Hidden })
	}
	hasSearch, hasMapBlock, hasAlerts, hasDash, hasSubmit := visible(sectionType), visible(mapType), visible(alertsSectionType), visible(dashType), visible(submitType)
	hasPlans := visible(plansType)
	if hasMapBlock {
		trackMapPage(p)
	}
	hasReviews := visible(reviewsSectionType)
	if !hasSearch && !hasMapBlock && !hasAlerts && !hasDash && !hasSubmit && !hasPlans && !hasReviews {
		return p, nil
	}
	s := get()
	blocks := slices.Clone(p.Blocks)
	areas := areaCache{}
	key := lazyAlertKey()
	if hasSearch {
		fillSearch(p, blocks, s, areas, key)
	}
	if hasAlerts {
		fillAlerts(p, blocks, s, key)
	}
	if hasDash {
		fillDashboard(p, blocks, s)
	}
	if hasSubmit {
		fillSubmit(p, blocks, s)
	}
	if hasPlans {
		fillPlans(p, blocks, s)
	}
	if hasReviews {
		fillReviews(blocks, s)
	}
	if hasMapBlock {
		fillMaps(p, blocks, s, areas)
	}
	p.Blocks = blocks
	return p, nil
}

// lazyAlertKey reads the alert signing key once per render, on first use. A
// read error leaves the key nil and the alert forms out.
func lazyAlertKey() func() []byte {
	var alertKey []byte
	read := false
	return func() []byte {
		if !read {
			read = true
			if k, err := hmacSecret(); err == nil {
				alertKey = k
			}
		}
		return alertKey
	}
}

// fillAlerts sets the view model of the first visible listing_alerts block.
func fillAlerts(p sdk.PageContext, blocks []sdk.Block, s settings, key func() []byte) {
	for i, b := range blocks {
		if b.Type != alertsSectionType || b.Hidden {
			continue
		}
		rememberAlertsPath(p.Path)
		if nb, ok := alertsPage(b, p.Query["t"], s, key); ok {
			blocks[i] = nb
		}
		return
	}
}

// areaSet is the area filter options of one content type and their ids.
type areaSet struct {
	options []option
	ids     map[string]bool
}

// areaCache holds one entities.list per content type and render.
type areaCache map[string]areaSet

// forSpec returns the options and ids of the spec's area filter, if it has one.
// It also fills, in place, the options of the spec's ref_any filters.
func (c areaCache) forSpec(spec searchSpec) ([]option, map[string]bool) {
	var areas []option
	ids := map[string]bool{}
	for i, f := range spec.Filters {
		if f.Kind == "ref_any" {
			spec.Filters[i].Options = c.set(f.Schema).options
		}
		if f.Key != "area" {
			continue
		}
		set := c.set(f.Schema)
		areas, ids = set.options, set.ids
	}
	return areas, ids
}

// set returns the options and ids of one content type, listed once per render.
func (c areaCache) set(schema string) areaSet {
	set, ok := c[schema]
	if !ok {
		set.options = areaOptions(schema)
		set.ids = map[string]bool{}
		for _, o := range set.options {
			set.ids[o.Text] = true
		}
		c[schema] = set
	}
	return set
}

// fillSearch sets the view model of each visible listing_search block in blocks.
func fillSearch(p sdk.PageContext, blocks []sdk.Block, s settings, areaSets areaCache, key func() []byte) {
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
		if hasDependents(spec) && dropOrphans(spec, &q, stmt) {
			stmt = buildSearch(spec, q, s, archive)
		}
		if hasAuto(spec) {
			spec = applyFacets(spec, q, loadFacets(spec, stmt))
		}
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
		view := searchView(path, spec, q, res, hints, areas, archive, s, hasMap)
		if k := key(); k != nil && !archive {
			if a := alertView(k, path, spec, q, areas, s); a != nil {
				view["alert"] = a
			}
			if f := feedView(k, path, spec, q, areas, s); f != nil {
				view["feed"] = f
			}
		}
		if sc := placementScope(spec, q); sc != "" && !archive {
			if f := featuredCards(sc, spec, q, s, archive); len(f) > 0 {
				view["featured"], view["featured_label"] = f, featuredLabel
			}
		}
		c["lst"] = view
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

// hasAuto reports whether a filter of the spec takes its options from the index.
func hasAuto(spec searchSpec) bool {
	return slices.ContainsFunc(spec.Filters, func(f filterSpec) bool { return f.Auto })
}

// hasDependents reports whether a filter of the spec depends on another.
func hasDependents(spec searchSpec) bool {
	return slices.ContainsFunc(spec.Filters, func(f filterSpec) bool { return f.DependsOn != "" })
}
