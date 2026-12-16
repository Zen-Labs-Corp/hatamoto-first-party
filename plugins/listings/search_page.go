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
	maxSearchBlocks = 2   // blocks filled per page: bounds the hook time
	maxAreaOptions  = 200 // entries read for the area select
)

func init() { guest.OnFilter(sdk.RenderPage, searchPage) }

// searchPage fills every listing_search block of the page (at most two) with
// results. It never fails a render: bad props, a host error or a panic leaves
// the page, or that block, as it was. A page without such a block makes no
// host call.
func searchPage(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	path := sitePath(p.Path)
	pathOK := path != "" && !strings.ContainsAny(path, "?#")
	if !slices.ContainsFunc(p.Blocks, func(b sdk.Block) bool {
		return !b.Hidden && ((b.Type == sectionType && pathOK) || b.Type == alertsSectionType)
	}) {
		return p, nil
	}
	s := loadSettings()
	type areaSet struct {
		options []option
		ids     map[string]bool
	}
	areaCache := map[string]areaSet{} // one entities.list per content type and render
	blocks := slices.Clone(p.Blocks)
	var alertKey []byte // read once per render; an error leaves the forms out
	keyRead := false
	key := func() []byte {
		if !keyRead {
			keyRead = true
			if k, err := hmacSecret(); err == nil {
				alertKey = k
			}
		}
		return alertKey
	}
	filled, alertsFilled := 0, 0
	for i, b := range blocks {
		if b.Type == alertsSectionType && !b.Hidden && alertsFilled == 0 {
			alertsFilled++
			if nb, ok := alertsPage(b, p.Query["t"], s, key); ok {
				blocks[i] = nb
			}
			continue
		}
		if b.Type != sectionType || b.Hidden || filled == maxSearchBlocks || !pathOK {
			continue
		}
		filled++
		spec := parseSpec(b.Content, s)
		var areas []option
		ids := map[string]bool{}
		for _, f := range spec.Filters {
			if f.Key != "area" {
				continue
			}
			set, ok := areaCache[f.Schema]
			if !ok {
				set.options = areaOptions(f.Schema)
				set.ids = map[string]bool{}
				for _, o := range set.options {
					set.ids[o.Text] = true
				}
				areaCache[f.Schema] = set
			}
			areas, ids = set.options, set.ids
		}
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
		view := searchView(path, spec, q, res, hints, areas, archive, s)
		if k := key(); k != nil && !archive {
			if a := alertView(k, path, spec, q, areas, s); a != nil {
				view["alert"] = a
			}
		}
		c["lst"] = view
		b.Content = c
		blocks[i] = b
	}
	p.Blocks = blocks
	return p, nil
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
