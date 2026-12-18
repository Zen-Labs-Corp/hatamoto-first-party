package main

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	defaultSourceLimit = 6
	maxSourceLimit     = 48
	maxMarketRunes     = 64
	maxFilterRunes     = 256
)

var entryIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// sourceParams are the checked params of one builder request.
type sourceParams struct {
	Limit                                            int // 1..48
	Market, FilterAttr, FilterValue, Entry, TypeAttr string
	Attr                                             string // by_ref: the reference attribute followed, "" for any
	Descendants                                      bool   // by_ref: include the children of the entry (default true)
	PlacedFirst                                      bool   // by_ref: active placements of the entry come first (placement_builder.go, default true)
}

// paramText reads a text param: text as is, a number as its plain form.
func paramText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// paramBool reads a bool param: a bool, or the text 1/true and 0/false; def
// for anything else.
func paramBool(v any, def bool) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "1", "true":
			return true
		case "0", "false":
			return false
		}
	}
	return def
}

// readParams checks the params of one request. The limit comes from the
// param, else from the request, else 6; an entry param wins over entityID.
func readParams(p map[string]any, reqLimit int, entityID string) sourceParams {
	out := sourceParams{Limit: defaultSourceLimit, Descendants: paramBool(p["descendants"], true), PlacedFirst: paramBool(p["placed_first"], true)}
	if v := strings.TrimSpace(paramText(p["attr"])); attrNameRe.MatchString(v) {
		out.Attr = v
	}
	if n, ok := intInRange(p["limit"], 1, maxSourceLimit); ok {
		out.Limit = n
	} else if reqLimit >= 1 && reqLimit <= maxSourceLimit {
		out.Limit = reqLimit
	}
	out.Market = capRunes(plainText(paramText(p["market"]), false), maxMarketRunes)
	if v := plainText(paramText(p["filter_value"]), false); v != "" {
		out.FilterValue = capRunes(v, maxFilterRunes)
	}
	if v := strings.TrimSpace(paramText(p["filter_attr"])); attrNameRe.MatchString(v) {
		out.FilterAttr = v
	}
	if v := strings.TrimSpace(paramText(p["type_attr"])); attrNameRe.MatchString(v) {
		out.TypeAttr = v
	}
	if v := strings.TrimSpace(paramText(p["entry"])); entryIDRe.MatchString(v) {
		out.Entry = v
	} else if v == "" && entryIDRe.MatchString(entityID) {
		out.Entry = entityID
	}
	return out
}

// sourceSQL builds the one statement of a builder source. It answers a jsonb
// array of rows in the shape of searchRow plus market and listed_at. ok is
// false for an unknown source or one that needs an entry and has none.
// Parameter text reaches SQL only as bound arguments.
func sourceSQL(name string, p sourceParams, s settings) (sql string, args []any, ok bool) {
	var a argList
	var base []cond
	base = append(base,
		cond{Build: func(a *argList) string {
			return "schema_slug IN (SELECT jsonb_array_elements_text(" + a.add(jsonText(s.SchemaSlugs)) + "::jsonb))"
		}},
		cond{Build: func(*argList) string { return "published" }},
		statusCond(s.HiddenStatuses, true))
	if name == "archived" {
		base = append(base, statusCond(s.ArchivedStatuses, false))
	} else {
		base = append(base, statusCond(s.ArchivedStatuses, true))
	}

	order := "x.listed_at DESC, x.entity_id DESC"
	var from string
	var pre string // text before the SELECT, the CTE of similar
	switch name {
	case "latest":
	case "featured":
		base = append(base, cond{Build: func(*argList) string { return "featured" }})
	case "by_contact", "by_area":
		if p.Entry == "" {
			return "", nil, false
		}
		col := "contact_id"
		if name == "by_area" {
			col = "area_id"
		}
		base = append(base, cond{Build: func(a *argList) string { return col + " = " + a.add(p.Entry) + "::text" }})
	case "by_ref":
		// The index holds the category and area ids of an entry in one refs
		// column; ids are unique, so the entry alone picks the rows. attr only
		// has to name one of the two reference attributes.
		if p.Entry == "" || (p.Attr != "" && p.Attr != s.attr("category_attr") && p.Attr != s.attr("area_attr")) {
			return "", nil, false
		}
		// placed_first: placed rows are read separately (placement_builder.go).
		base = append(base, cond{Build: func(a *argList) string {
			e := a.add(p.Entry) + "::text"
			if p.Descendants {
				return "(x.refs @> ARRAY[" + e + "] OR x.ancestors @> ARRAY[" + e + "])"
			}
			return "x.refs @> ARRAY[" + e + "]"
		}})
	case "archived":
		order = "COALESCE(x.status_changed_at, x.listed_at) DESC, x.entity_id DESC"
	case "similar":
		if p.Entry == "" {
			return "", nil, false
		}
		pre = "WITH c AS (SELECT entity_id, market, price_minor, area_id, facets FROM lst_entries WHERE entity_id = " +
			a.add(p.Entry) + "::text AND price_minor IS NOT NULL) "
		from = ", c"
		sim := "x.entity_id <> c.entity_id AND x.market IS NOT DISTINCT FROM c.market" +
			" AND x.price_minor BETWEEN c.price_minor * 0.8 AND c.price_minor * 1.2"
		if p.TypeAttr != "" {
			sim += " AND x.facets ->> " + a.add(p.TypeAttr) + "::text = c.facets ->> " + a.add(p.TypeAttr) + "::text"
		}
		base = append(base, cond{Build: func(*argList) string { return sim }})
		order = "(x.area_id IS NOT DISTINCT FROM c.area_id) DESC, abs(x.price_minor - c.price_minor), x.listed_at DESC, x.entity_id"
	default:
		return "", nil, false
	}
	if p.Market != "" {
		base = append(base, cond{Build: func(a *argList) string { return "x.market = " + a.add(p.Market) + "::text" }})
	}
	if p.FilterAttr != "" && p.FilterValue != "" {
		base = append(base, cond{Build: func(a *argList) string {
			return "x.facets ->> " + a.add(p.FilterAttr) + "::text = " + a.add(p.FilterValue) + "::text"
		}})
	}
	w := where(&a, base)
	var col [5]string
	for i, k := range []string{"address_line_attr", "town_attr", "postcode_attr", "price_qualifier_attr", "price_period_attr"} {
		col[i] = a.add(s.attr(k))
	}
	lim := a.add(p.Limit)
	sql = pre + `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', y.entity_id, 'name', y.name, 'status', y.status,
    'price_minor', y.price_minor, 'previous_price_minor', y.previous_price_minor, 'currency', y.currency,
    'path', y.path, 'photo', y.photo, 'area_id', y.area_id, 'market', y.market, 'listed_at', y.listed_at,
    'address', y.facets -> ` + col[0] + `::text, 'town', y.facets -> ` + col[1] + `::text, 'postcode', y.facets -> ` + col[2] + `::text,
    'qualifier', y.facets -> ` + col[3] + `::text, 'period', y.facets -> ` + col[4] + `::text,
    'card', y.ld -> 'card', 'featured', y.featured, 'precision', y.location_precision) ORDER BY y.rn), '[]'::jsonb)
  FROM (SELECT x.*, row_number() OVER (ORDER BY ` + order + `) AS rn FROM lst_entries x` + from +
		` WHERE ` + w + ` ORDER BY ` + order + ` LIMIT ` + lim + `::int) y`
	return sql, a.args, true
}
