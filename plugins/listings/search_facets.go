package main

import (
	"slices"
	"strings"
)

// filterByKey finds a filter of the spec by its key.
func filterByKey(spec searchSpec, key string) (filterSpec, bool) {
	for _, f := range spec.Filters {
		if f.Key == key {
			return f, true
		}
	}
	return filterSpec{}, false
}

// facetSQL answers one document for the auto filters of spec:
// {"f1": [[value, count, parent], ...], "f5": {"lo": x, "hi": y}, ...}.
// A select gets its distinct scalar values with counts (text A to Z, numbers
// ascending, at most maxAutoOptions); a number kind gets the guarded minimum
// and maximum. Without live only the base conditions count (the cacheable
// form); with live every visitor condition counts except the filter's own and
// its dependents'. It is "" when the spec has no auto filter. Attribute names,
// paths and values are bound; only the filter key, a fixed whitelist entry,
// is written into the text.
func facetSQL(spec searchSpec, b searchSQL, live bool) (string, []any) {
	var a argList
	var parts []string
	for _, f := range spec.Filters {
		if !f.Auto {
			continue
		}
		var user []cond
		if live {
			for _, c := range b.User {
				if c.Key != f.Key && !slices.Contains(b.deps[f.Key], c.Key) {
					user = append(user, c)
				}
			}
		}
		w := where(&a, b.Base, user)
		var sub string
		if f.Kind == "select" {
			parent := "NULL::jsonb"
			if p, ok := filterByKey(spec, f.DependsOn); ok && f.DependsOn != "" {
				parent = facetRef(&a, p.Attr, false)
			}
			value := facetRef(&a, f.Attr, false)
			maxLen, lim := a.add(maxOptionText), a.add(maxAutoOptions)
			sub = `SELECT COALESCE(jsonb_agg(jsonb_build_array(s.v, s.n, s.p) ORDER BY s.o1 NULLS LAST, s.o2, s.o3), '[]'::jsonb) FROM
 (SELECT v, p, count(*) AS n, (CASE WHEN jsonb_typeof(v) = 'number' THEN (v #>> '{}')::numeric END) AS o1,
   lower(v #>> '{}') AS o2, v #>> '{}' AS o3
  FROM (SELECT ` + value + ` AS v, ` + parent + ` AS p FROM lst_entries WHERE ` + w + `) x
  WHERE jsonb_typeof(v) IN ('string', 'number', 'boolean') AND length(v #>> '{}') BETWEEN 1 AND ` + maxLen + `::int
  GROUP BY v, p ORDER BY o1 NULLS LAST, o2, o3 LIMIT ` + lim + `::int) s`
		} else {
			j, t := facetRefs(&a, f.Attr)
			sub = `SELECT jsonb_build_object('lo', min(n), 'hi', max(n)) FROM
 (SELECT CASE WHEN jsonb_typeof(` + j + `) = 'number' THEN (` + t + `)::numeric END AS n FROM lst_entries WHERE ` + w + `) x`
		}
		parts = append(parts, "'"+f.Key+"', ("+sub+")")
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "SELECT jsonb_build_object(" + strings.Join(parts, ", ") + ")", a.args
}

// orphanSQL answers {"f2": true|false} for each dependent filter whose value
// and parent value are both set: whether any entry holds that pair. It is ""
// when no pair is set.
func orphanSQL(spec searchSpec, q searchQuery, b searchSQL) (string, []any) {
	var a argList
	var parts []string
	for _, f := range spec.Filters {
		if f.DependsOn == "" {
			continue
		}
		p, ok := filterByKey(spec, f.DependsOn)
		cv, pv := q.Vals[f.Key], q.Vals[f.DependsOn]
		if !ok || cv == "" || pv == "" {
			continue
		}
		pc, pok := filterCond(p, pv)
		cc, cok := filterCond(f, cv)
		if !pok || !cok {
			continue
		}
		w := where(&a, b.Base, []cond{pc, cc})
		parts = append(parts, "'"+f.Key+"', EXISTS(SELECT 1 FROM lst_entries WHERE "+w+")")
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "SELECT jsonb_build_object(" + strings.Join(parts, ", ") + ")", a.args
}
