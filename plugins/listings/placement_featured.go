package main

import (
	"maps"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	featuredLabel  = "Featured · paid placement"
	placedCacheTTL = 300 // seconds the site list stays in kv
)

// placementScope returns the one scope a search shows placements for: the
// accepted value of the category (ref_any) filter or of the area filter, with no
// search text and no other filter set. "" means no placements on this list:
// an ancestor of the scope never inherits its spots.
func placementScope(spec searchSpec, q searchQuery) string {
	if q.Q != "" || q.Page != 1 || len(q.Vals) != 1 {
		return ""
	}
	for _, f := range spec.Filters {
		v, ok := q.Vals[f.Key]
		if !ok || strings.Contains(v, ",") {
			continue
		}
		if f.Key == "area" || f.Kind == "ref_any" {
			return v
		}
	}
	return ""
}

// placedColumns builds the row of one placed entry as pageSQL builds a result
// row; $1 to $5 are the five card columns.
const placedColumns = `jsonb_build_object('id', y.entity_id, 'name', y.name, 'status', y.status,
    'price_minor', y.price_minor, 'previous_price_minor', y.previous_price_minor, 'currency', y.currency,
    'path', y.path, 'photo', y.photo, 'area_id', y.area_id, 'market', y.market, 'listed_at', y.listed_at,
    'address', y.facets -> $1::text, 'town', y.facets -> $2::text, 'postcode', y.facets -> $3::text,
    'qualifier', y.facets -> $4::text, 'period', y.facets -> $5::text,
    'rating_avg', y.rating_avg, 'rating_count', y.rating_count,
    'card', y.ld -> 'card', 'featured', y.featured, 'precision', y.location_precision) ORDER BY y.ps, y.pslot`

// featuredSQL builds one SELECT of the active placements of one scope joined
// to published entries, started at the clock, at most limit of them, oldest
// first. The base conditions of the search (published, hidden and archived
// statuses, fixed values) apply, so a paused entry never shows. Only plans of
// kind site count when site is set, only the other kinds otherwise, so an
// entry id can never be mistaken for the site scope.
func featuredSQL(b searchSQL, cols [5]string, scope string, site bool, at string, limit int) (string, []any) {
	kind := "<> 'site'"
	if site {
		kind = "= 'site'"
	}
	var a argList
	for _, c := range cols {
		a.add(c)
	}
	w := where(&a, b.Base)
	sc, ts, lim := a.add(scope), a.add(at), a.add(limit)
	sql := `SELECT coalesce(jsonb_agg(` + placedColumns + `), '[]'::jsonb) FROM (
 SELECT x.*, pl.starts_at AS ps, pl.slot AS pslot FROM (SELECT * FROM lst_entries WHERE ` + w + `) x
 JOIN (SELECT entity_id, starts_at, slot FROM lst_placements WHERE scope_id = ` + sc + `::text AND status = 'active'
   AND plan_id IN (SELECT id FROM lst_plans WHERE scope_kind ` + kind + `)
   AND starts_at <= ` + ts + `::timestamptz AND ends_at > ` + ts + `::timestamptz) pl ON pl.entity_id = x.entity_id
 ORDER BY pl.starts_at, pl.slot LIMIT ` + lim + `::int) y`
	return sql, a.args
}

// featuredCards returns the placed cards of one scope, each a card with the
// label. A database error gives none: the organic list is never held back.
func featuredCards(scope string, spec searchSpec, q searchQuery, s settings, archive bool) []map[string]any {
	b := buildSearch(spec, q, s, archive)
	sql, args := featuredSQL(b, b.cols, scope, false, stamp(now()), s.Place.FeaturedCap)
	var rows []searchRow
	if dbJSON(sql, &rows, args...) != nil {
		return nil
	}
	return placedCards(rows, spec, archive)
}

func placedCards(rows []searchRow, spec searchSpec, archive bool) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		c := cardView(r, spec, archive)
		c["placement"] = featuredLabel
		out = append(out, c)
	}
	return out
}

// isPlacedBlock is a placement_plans block with the prop kind "site": it shows
// the active spots of the site front page instead of the offers.
func isPlacedBlock(b sdk.Block) bool {
	return b.Type == plansType && paramText(b.Content["kind"]) == "site"
}

// fillPlaced sets the view model of each visible placement_plans block with
// kind "site": the active spots of kind site, cached in kv for five minutes.
func fillPlaced(p sdk.PageContext, blocks []sdk.Block, s settings) {
	var rows []searchRow
	loaded := false
	for i, b := range blocks {
		if !isPlacedBlock(b) || b.Hidden {
			continue
		}
		if !loaded {
			found, err := kvGet(placedCacheKey, &rows)
			if err != nil || !found {
				rows = nil
				var ok bool
				if rows, ok = placedSiteRows(s); !ok {
					return
				}
				_ = kvSetTTL(placedCacheKey, rows, placedCacheTTL)
			}
			loaded = true
		}
		spec := parseSpec(b.Content, s)
		cards := placedCards(rows, spec, false)
		limit := s.Place.FeaturedCap
		if n, ok := b.Content["limit"].(float64); ok && n >= 1 && n <= 6 {
			limit = int(n)
		}
		if len(cards) > limit {
			cards = cards[:limit]
		}
		view := map[string]any{"featured": cards, "featured_label": featuredLabel, "results_class": "lst-results lst-grid"}
		if spec.RankingPath != "" && spec.Text["ranking"] != "" {
			view["ranking_href"], view["ranking_text"] = spec.RankingPath, spec.Text["ranking"]
		}
		c := maps.Clone(b.Content)
		if c == nil {
			c = map[string]any{}
		}
		c["lst"] = view
		b.Content = c
		blocks[i] = b
	}
}

// placedSiteRows reads the active placements of the site scope, up to the
// largest cap a block may ask for.
func placedSiteRows(s settings) ([]searchRow, bool) {
	b := buildSearch(parseSpec(nil, s), searchQuery{Vals: map[string]string{}, Page: 1}, s, false)
	sql, args := featuredSQL(b, b.cols, siteScope, true, stamp(now()), 6)
	var rows []searchRow
	if dbJSON(sql, &rows, args...) != nil {
		return nil, false
	}
	return rows, true
}
