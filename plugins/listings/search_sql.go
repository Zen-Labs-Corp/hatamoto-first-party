package main

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// argList collects the bound arguments of one statement. Every visitor value
// and every attribute name reaches SQL only through it.
type argList struct{ args []any }

func (a *argList) add(v any) string {
	a.args = append(a.args, v)
	return "$" + strconv.Itoa(len(a.args))
}

// cond is one WHERE condition, built per statement so the placeholders of a
// statement are numbered from 1 and every one is used.
type cond struct {
	Key   string // query key it came from ("q", "min", ...), "" for a base condition
	Build func(a *argList) string
}

// searchSQL is the filter of one search section, ready to become statements.
type searchSQL struct {
	Base  []cond      // hidden, archived and fixed: never dropped
	User  []cond      // one per active visitor filter, q first, then the spec order
	Order string      // chosen from a fixed map by sort id, never from input
	Near  *[2]float64 // visitor point: adds the dist column the distance order reads
	// Radius is the area radius in metres the public point is computed with.
	Radius int
	cols   [5]string
	deps   map[string][]string // parent filter key -> its dependents' keys
}

// orders are the sort clauses by id. The tiebreak keeps pages stable.
var orders = map[string]string{
	"newest":     "listed_at DESC, entity_id",
	"oldest":     "listed_at ASC, entity_id",
	"price_asc":  "price_minor ASC NULLS LAST, entity_id",
	"price_desc": "price_minor DESC NULLS LAST, entity_id",
	"rating":     "rating_avg DESC NULLS LAST, rating_count DESC, entity_id",
	"reviews":    "rating_count DESC, rating_avg DESC NULLS LAST, entity_id",
	"distance":   "dist ASC NULLS LAST, entity_id",
}

const archiveNewest = "COALESCE(price_changed_at, listed_at) DESC, entity_id"

// isArchive reports whether the section shows only archived statuses: its
// fixed status values are all in the archived list (D7).
func isArchive(spec searchSpec, s settings) bool {
	vals := spec.Fixed[s.attr("status_attr")]
	if len(vals) == 0 {
		return false
	}
	for _, v := range vals {
		text, _ := v.(string)
		if !slices.Contains(s.ArchivedStatuses, text) {
			return false
		}
	}
	return true
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// statusCond is `<array arg> @> to_jsonb(status)` (a jsonb array contains the
// scalar), negated when not is set.
func statusCond(list []string, not bool) cond {
	return cond{Build: func(a *argList) string {
		c := a.add(jsonText(list)) + "::jsonb @> to_jsonb(status)"
		if not {
			return "NOT (" + c + ")"
		}
		return c
	}}
}

// maxQWords bounds the words of q that count; the rest are ignored.
const maxQWords = 6

// qWords splits the search text on spaces, drops repeats (any case) and keeps
// the first maxQWords words.
func qWords(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(q) {
		k := strings.ToLower(w)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, w)
		if len(out) == maxQWords {
			break
		}
	}
	return out
}

// buildSearch turns the spec and the accepted query into conditions.
func buildSearch(spec searchSpec, q searchQuery, s settings, archive bool) searchSQL {
	b := searchSQL{Order: orders["newest"], Near: q.Near, Radius: s.AreaRadiusM}
	if o, ok := orders[q.Sort]; ok && (q.Sort != "distance" || q.Near != nil) {
		b.Order = o
	}
	if archive && (q.Sort == "newest" || q.Sort == "") {
		b.Order = archiveNewest
	}
	for i, k := range []string{"address_line_attr", "town_attr", "postcode_attr", "price_qualifier_attr", "price_period_attr"} {
		b.cols[i] = s.attr(k)
	}
	b.Base = append(b.Base, cond{Build: func(*argList) string { return "published" }}, statusCond(s.HiddenStatuses, true))
	statusAttr := s.attr("status_attr")
	if _, ok := spec.Fixed[statusAttr]; !ok {
		b.Base = append(b.Base, statusCond(s.ArchivedStatuses, true))
	}
	attrs := make([]string, 0, len(spec.Fixed))
	for attr := range spec.Fixed {
		attrs = append(attrs, attr)
	}
	sort.Strings(attrs)
	for _, attr := range attrs {
		vals := spec.Fixed[attr]
		if attr == statusAttr {
			list := make([]string, 0, len(vals))
			for _, v := range vals {
				text, _ := v.(string)
				list = append(list, text)
			}
			b.Base = append(b.Base, statusCond(list, false))
			continue
		}
		b.Base = append(b.Base, cond{Build: func(a *argList) string {
			return "jsonb_build_array(facets -> " + a.add(attr) + "::text) <@ " + a.add(jsonText(vals)) + "::jsonb"
		}})
	}
	if words := qWords(q.Q); len(words) > 0 {
		cols := b.cols[:3]
		fields := spec.QFields
		qattrs := spec.QAttrs
		b.User = append(b.User, cond{Key: "q", Build: func(a *argList) string {
			groups := make([]string, 0, len(words))
			for _, w := range words {
				p := a.add("%" + likeEscape(w) + "%")
				var parts []string
				for _, f := range qFieldsOrDefault(fields) {
					switch f {
					case "address":
						for _, c := range cols {
							parts = append(parts, "COALESCE(facets ->> "+a.add(c)+"::text, '') ILIKE "+p+`::text ESCAPE '\'`)
						}
					case "name":
						parts = append(parts, "name ILIKE "+p+`::text ESCAPE '\'`)
					case "text":
						parts = append(parts, "search_text ILIKE "+p+`::text ESCAPE '\'`)
					}
				}
				for _, attr := range qattrs {
					_, text := facetRefs(a, attr)
					parts = append(parts, "COALESCE("+text+", '') ILIKE "+p+`::text ESCAPE '\'`)
				}
				groups = append(groups, "("+strings.Join(parts, " OR ")+")")
			}
			return strings.Join(groups, " AND ")
		}})
	}
	for _, f := range spec.Filters {
		if f.DependsOn != "" {
			if b.deps == nil {
				b.deps = map[string][]string{}
			}
			b.deps[f.DependsOn] = append(b.deps[f.DependsOn], f.Key)
		}
		if v, ok := q.Vals[f.Key]; ok {
			if c, ok := filterCond(f, v); ok {
				b.User = append(b.User, c)
			}
		}
	}
	return b
}

// facetRefs binds the attribute once and returns its jsonb and text forms. One
// segment keeps the plain `facets -> $n::text` text; a dotted path is bound as
// one text array literal.
func facetRefs(a *argList, attr string) (jsonRef, textRef string) {
	parts := strings.Split(attr, ".")
	if len(parts) == 1 {
		at := a.add(attr)
		return "facets -> " + at + "::text", "facets ->> " + at + "::text"
	}
	elems := slices.Clone(parts)
	for i, p := range elems {
		if p == "null" { // an unquoted NULL element reads as SQL NULL; attrNameRe allows nothing else special
			elems[i] = `"null"`
		}
	}
	at := a.add("{" + strings.Join(elems, ",") + "}")
	return "facets #> " + at + "::text::text[]", "facets #>> " + at + "::text::text[]"
}

// facetRef is the SQL of one facet value, as jsonb or as text.
func facetRef(a *argList, attr string, asText bool) string {
	j, t := facetRefs(a, attr)
	if asText {
		return t
	}
	return j
}

// nestDoc wraps v under a dotted path: a.b -> {"a":{"b":v}}.
func nestDoc(attr string, v any) map[string]any {
	parts := strings.Split(attr, ".")
	doc := map[string]any{parts[len(parts)-1]: v}
	for i := len(parts) - 2; i >= 0; i-- {
		doc = map[string]any{parts[i]: doc}
	}
	return doc
}

// qFieldsOrDefault is the q_fields of a spec; a replayed alert may carry none.
func qFieldsOrDefault(f []string) []string {
	if len(f) == 0 {
		return []string{"address"}
	}
	return f
}

// numericOf reads a facet as a number: NULL unless it is a JSON number.
func numericOf(jsonRef, textRef string) string {
	return "(CASE WHEN jsonb_typeof(" + jsonRef + ") = 'number' THEN (" + textRef + ")::numeric END)"
}

// filterCond is the condition of one accepted filter value.
func filterCond(f filterSpec, v string) (cond, bool) {
	c := cond{Key: f.Key}
	switch {
	case f.Key == "min" || f.Key == "max":
		units, err := strconv.ParseInt(v, 10, 64)
		if err != nil || units < 0 || units >= maxUnits {
			return c, false
		}
		op := ">="
		if f.Key == "max" {
			op = "<="
		}
		c.Build = func(a *argList) string { return "price_minor " + op + " " + a.add(units*100) + "::bigint" }
	case f.Key == "area":
		if f.Descendants {
			c.Build = func(a *argList) string {
				e := a.add(v)
				return "(area_id = " + e + "::text OR ancestors @> ARRAY[" + e + "::text])"
			}
			break
		}
		c.Build = func(a *argList) string { return "area_id = " + a.add(v) + "::text" }
	case f.Kind == "rating_min":
		c.Build = func(a *argList) string { return "(rating_count > 0 AND rating_avg >= " + a.add(v) + "::text::numeric)" }
	case f.Kind == "claimed":
		c.Build = func(*argList) string { return "claimed" }
	case f.Kind == "ref_any":
		ids := strings.Split(v, ",")
		if len(ids) > maxRefValues {
			return c, false
		}
		for _, id := range ids {
			if !entryIDRe.MatchString(id) {
				return c, false
			}
		}
		list := "{" + v + "}" // ids hold no comma, quote or brace
		c.Build = func(a *argList) string {
			e := a.add(list)
			if f.Descendants {
				return "(refs && " + e + "::text[] OR ancestors && " + e + "::text[])"
			}
			return "refs && " + e + "::text[]"
		}
	case f.Kind == "bool":
		c.Build = func(a *argList) string { return facetRef(a, f.Attr, false) + " = 'true'::jsonb" }
	case f.Kind == "within_days":
		days, err := strconv.Atoi(v)
		if err != nil || days < 1 || days > maxWithinDays {
			return c, false
		}
		c.Build = func(a *argList) string {
			return "listed_at >= now() - make_interval(days => " + a.add(strconv.Itoa(days)) + "::text::int)"
		}
	case f.Kind == "range_at_least":
		c.Build = func(a *argList) string {
			hi, hiText := facetRefs(a, f.AttrMax)
			lo, loText := facetRefs(a, f.Attr)
			return "COALESCE(" + numericOf(hi, hiText) + ", " + numericOf(lo, loText) + ") >= " + a.add(v) + "::text::numeric"
		}
	case f.Kind == "multi":
		var docs [][2]string // per value: the scalar form and the array form
		for _, part := range strings.Split(v, ",") {
			for _, o := range f.Options {
				if o.Text == part {
					docs = append(docs, [2]string{jsonText(nestDoc(f.Attr, o.Value)), jsonText(nestDoc(f.Attr, []any{o.Value}))})
				}
			}
		}
		if len(docs) == 0 {
			return c, false
		}
		c.Build = func(a *argList) string {
			parts := make([]string, len(docs))
			for i, d := range docs {
				// a nested @> never matches a scalar against an array element, so test both forms
				parts[i] = "(facets @> " + a.add(d[0]) + "::jsonb OR facets @> " + a.add(d[1]) + "::jsonb)"
			}
			return "(" + strings.Join(parts, " OR ") + ")"
		}
	case f.Kind == "range" || f.Kind == "max":
		cmp := ">="
		if f.Kind == "max" {
			cmp = "<="
		}
		c.Build = func(a *argList) string {
			j, t := facetRefs(a, f.Attr)
			return numericOf(j, t) + " " + cmp + " " + a.add(v) + "::text::numeric"
		}
	case f.Auto && f.Kind == "select":
		c.Build = func(a *argList) string { return facetRef(a, f.Attr, true) + " = " + a.add(v) + "::text" }
	default:
		for _, o := range f.Options {
			if o.Text == v {
				doc := jsonText(nestDoc(f.Attr, o.Value))
				c.Build = func(a *argList) string { return "facets @> " + a.add(doc) + "::jsonb" }
				return c, true
			}
		}
		return c, false
	}
	return c, true
}

func where(a *argList, conds ...[]cond) string {
	var parts []string
	for _, list := range conds {
		for _, c := range list {
			parts = append(parts, c.Build(a))
		}
	}
	if len(parts) == 0 {
		return "true"
	}
	return strings.Join(parts, " AND ")
}

// pageSQL answers one document {"total": n, "rows": [...]}: the count
// of all matches and one page of them.
func (b searchSQL) pageSQL(limit, offset int) (string, []any) {
	var a argList
	w := where(&a, b.Base, b.User)
	var col [5]string
	for i, c := range b.cols {
		col[i] = a.add(c)
	}
	lim, off := a.add(limit), a.add(offset)
	from, point := "lst_entries", ""
	if b.Near != nil {
		from, point = b.geoRows(&a), ", 'lat', x.lat, 'lng', x.lng"
	}
	sql := `SELECT jsonb_build_object(
 'total', (SELECT count(*) FROM lst_entries WHERE ` + w + `),
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.entity_id, 'name', x.name, 'status', x.status,
    'price_minor', x.price_minor, 'previous_price_minor', x.previous_price_minor, 'currency', x.currency,
    'path', x.path, 'photo', x.photo, 'area_id', x.area_id,
    'address', x.facets -> ` + col[0] + `::text, 'town', x.facets -> ` + col[1] + `::text, 'postcode', x.facets -> ` + col[2] + `::text,
    'qualifier', x.facets -> ` + col[3] + `::text, 'period', x.facets -> ` + col[4] + `::text,
    'rating_avg', x.rating_avg, 'rating_count', x.rating_count,
    'card', x.ld -> 'card', 'featured', x.featured, 'precision', x.location_precision` + point + `) ORDER BY ` + qualify(b.Order, "x") + `)
  FROM (SELECT * FROM ` + from + ` WHERE ` + w + ` ORDER BY ` + b.Order + ` LIMIT ` + lim + `::int OFFSET ` + off + `::int) x), '[]'::jsonb))`
	return sql, a.args
}

// mapSQL answers a jsonb array of at most limit rows that have a point, in the
// order of the search: id, path, price_minor, currency, precision, lat, lng.
// The point is the manual pair when both coordinates are set, else the cached
// geocode pair (as geoQuery). The stored point never leaves the plugin: the
// caller turns it into a public one.
func (b searchSQL) mapSQL(limit int) (string, []any) {
	var a argList
	w := where(&a, b.Base, b.User)
	lim := a.add(limit)
	geo := b.geoRows(&a)
	sql := `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.entity_id, 'path', x.path, 'price_minor', x.price_minor,
    'currency', x.currency, 'precision', x.location_precision, 'lat', x.lat, 'lng', x.lng) ORDER BY ` + qualify(b.Order, "x") + `), '[]'::jsonb)
FROM (SELECT * FROM ` + geo + `
  WHERE ` + w + ` AND j.lat IS NOT NULL AND j.lng IS NOT NULL ORDER BY ` + b.Order + ` LIMIT ` + lim + `::int) x`
	return sql, a.args
}

// geoRows is the aliased (j) set of entries with their point, the manual pair
// when both coordinates are set, else the cached geocode pair. With a visitor
// point it also has dist, a flat-earth distance in degrees that only orders
// rows (no row shows it); rows without a point have a NULL dist. The distance
// is to the public point the cards show (publicPoint in privacy.go, repeated
// here in SQL: grid cell centre plus the sha256(id) offset), never to the
// stored point of an area-precision entry, so the order matches the shown
// distances and cannot be probed for the hidden point.
func (b searchSQL) geoRows(a *argList) string {
	const rows = `(SELECT e.*,
    CASE WHEN e.latitude IS NOT NULL AND e.longitude IS NOT NULL THEN e.latitude ELSE g.latitude END AS lat,
    CASE WHEN e.latitude IS NOT NULL AND e.longitude IS NOT NULL THEN e.longitude ELSE g.longitude END AS lng
  FROM lst_entries e LEFT JOIN lst_geocode g ON e.address_hash <> '' AND g.address_hash = e.address_hash) j`
	if b.Near == nil {
		return rows
	}
	la, ln, r := a.add(b.Near[0])+"::float8", a.add(b.Near[1])+"::float8", a.add(b.Radius)+"::float8"
	m := strconv.FormatFloat(metresPerDegree, 'f', -1, 64)
	cosOf := func(lat string) string { return "greatest(cos(radians(" + lat + ")), 0.01)" } // lngScale
	return `(SELECT j.*, sqrt(power(CASE WHEN j.location_precision = 'exact' THEN j.lat ELSE p4.lat END - ` + la + `, 2)
    + power((CASE WHEN j.location_precision = 'exact' THEN j.lng ELSE p4.lng END - ` + ln + `) * cos(radians(` + la + `)), 2)) AS dist
  FROM ` + rows + `
  CROSS JOIN LATERAL (SELECT sha256(convert_to(j.entity_id, 'UTF8')) AS h) p0
  CROSS JOIN LATERAL (SELECT (floor(j.lat / (` + r + ` / ` + m + `)) + 0.5) * (` + r + ` / ` + m + `) AS lat) p1
  CROSS JOIN LATERAL (SELECT (floor(j.lng / (` + r + ` / (` + m + ` * ` + cosOf("p1.lat") + `))) + 0.5) * (` + r + ` / (` + m + ` * ` + cosOf("p1.lat") + `)) AS lng,
    (get_byte(p0.h, 0) * 256 + get_byte(p0.h, 1)) / 65536.0 * 2 * pi() AS ang,
    (get_byte(p0.h, 2) * 256 + get_byte(p0.h, 3)) / 65536.0 * ` + r + ` / 4 AS d) p2
  CROSS JOIN LATERAL (SELECT least(90, greatest(-90, p1.lat + p2.d * cos(p2.ang) / ` + m + `)) AS lat) p3
  CROSS JOIN LATERAL (SELECT p2.lng + p2.d * sin(p2.ang) / (` + m + ` * ` + cosOf("p3.lat") + `) AS lng,
    p3.lat AS lat) p4) j`
}

// qualify prefixes the columns of an order clause with a table alias.
func qualify(order, alias string) string {
	parts := strings.Split(order, ", ")
	for i, p := range parts {
		parts[i] = strings.Replace(p, "COALESCE(price_changed_at, listed_at)", "COALESCE("+alias+".price_changed_at, "+alias+".listed_at)", 1)
		if !strings.HasPrefix(parts[i], "COALESCE") {
			parts[i] = alias + "." + parts[i]
		}
	}
	return strings.Join(parts, ", ")
}

// widenSQL counts, for each active visitor filter N, the entries that
// match when only that filter is dropped: {"h0": n, "h1": n, ...}. It is ""
// when no visitor filter is active.
func (b searchSQL) widenSQL() (string, []any) {
	if len(b.User) == 0 {
		return "", nil
	}
	var a argList
	cols := make([]string, len(b.User))
	for i := range b.User {
		rest := make([]cond, 0, len(b.User))
		for j, c := range b.User {
			if j != i && !slices.Contains(b.deps[b.User[i].Key], c.Key) {
				rest = append(rest, c)
			}
		}
		cols[i] = "'h" + strconv.Itoa(i) + "', count(*) FILTER (WHERE " + where(&a, rest) + ")"
	}
	base := where(&a, b.Base)
	return "SELECT jsonb_build_object(" + strings.Join(cols, ", ") + ") FROM lst_entries WHERE " + base, a.args
}

// searchRow is one result row as pageSQL returns it. Address, Town,
// Postcode, Qualifier and Period are raw facet values.
type searchRow struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Status             string     `json:"status"`
	PriceMinor         *int64     `json:"price_minor"`
	PreviousPriceMinor *int64     `json:"previous_price_minor"`
	Currency           string     `json:"currency"`
	Path               string     `json:"path"`
	Photo              string     `json:"photo"`
	AreaID             string     `json:"area_id"`
	Address            any        `json:"address"`
	Town               any        `json:"town"`
	Postcode           any        `json:"postcode"`
	Qualifier          any        `json:"qualifier"`
	Period             any        `json:"period"`
	RatingAvg          *float64   `json:"rating_avg"`
	RatingCount        int        `json:"rating_count"`
	Lat                *float64   `json:"lat"` // only with a visitor point; never shown
	Lng                *float64   `json:"lng"`
	Precision          string     `json:"precision"`
	Card               *entryCard `json:"card"`
	Featured           bool       `json:"featured"`
}

// street is the street address of the row for a public card: only an entry
// that publishes its exact location shows it, an area entry shows the town.
func (r searchRow) street() any { return streetFor(r.Precision, r.Address) }

func streetFor(precision string, address any) any {
	if precision == "exact" {
		return address
	}
	return nil
}

// searchResult is the document pageSQL answers.
type searchResult struct {
	Total int         `json:"total"`
	Rows  []searchRow `json:"rows"`
}
