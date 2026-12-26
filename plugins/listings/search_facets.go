package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	facetCacheTTL      = 86400    // seconds a cached facet list lives at most
	maxFacetCacheBytes = 32 << 10 // over this the list is served live, not stored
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
			parent, parentOK := "NULL::jsonb", ""
			if p, ok := filterByKey(spec, f.DependsOn); ok && f.DependsOn != "" {
				parent = facetRef(&a, p.Attr, false)
				parentOK = " AND jsonb_typeof(p) IN ('string', 'number', 'boolean')" // a dependent option needs a scalar parent
			}
			value := facetRef(&a, f.Attr, false)
			maxLen, lim := a.add(maxOptionText), a.add(maxAutoOptions)
			sub = `SELECT COALESCE(jsonb_agg(jsonb_build_array(s.v, s.n, s.p) ORDER BY s.o1 NULLS LAST, s.o2, s.o3), '[]'::jsonb) FROM
 (SELECT v, p, count(*) AS n, (CASE WHEN jsonb_typeof(v) = 'number' THEN (v #>> '{}')::numeric END) AS o1,
   lower(v #>> '{}') AS o2, v #>> '{}' AS o3
  FROM (SELECT ` + value + ` AS v, ` + parent + ` AS p FROM lst_entries WHERE ` + w + `) x
  WHERE jsonb_typeof(v) IN ('string', 'number', 'boolean') AND length(v #>> '{}') BETWEEN 1 AND ` + maxLen + `::int` + parentOK + `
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

// facetItem is one [value, count, parent] triple of a select's facet list.
type facetItem struct {
	V      json.RawMessage
	N      int
	Parent json.RawMessage
}

func (it *facetItem) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if len(raw) != 3 {
		return errNoRows
	}
	it.V, it.Parent = raw[0], raw[2]
	return json.Unmarshal(raw[1], &it.N)
}

type facetCache struct {
	V int64                      `json:"v"`
	D map[string]json.RawMessage `json:"d"`
}

func facetKey(sql string, args []any) string {
	sum := sha256.Sum256([]byte(sql + jsonText(args)))
	return "facets_" + hex.EncodeToString(sum[:])[:24]
}

// cachedFacets is the stored base (unfiltered) list of the block, whatever
// index version it was built under; nil when there is none. Used only after
// a db error.
func cachedFacets(spec searchSpec, b searchSQL) map[string]json.RawMessage {
	sql, args := facetSQL(spec, b, false)
	if sql == "" {
		return nil
	}
	var c facetCache
	if ok, err := kvGet(facetKey(sql, args), &c); err != nil || !ok {
		return nil
	}
	return c.D
}

// loadFacets returns the facet document of the section's auto filters, nil
// when it has none (no host call then) or on any error (fail open). With no
// visitor filter the statement is cacheable: the list is read from kv under a
// key made of the statement and its arguments, and kept while the index
// version it was built under is current. When the db fails, the cached list
// of any version is served (stale beats empty). With a visitor filter active
// the counts run live, so visitor input never makes a key; when the db fails
// the base list of the block is served instead (counts unfiltered).
func loadFacets(spec searchSpec, b searchSQL) map[string]json.RawMessage {
	live := len(b.User) > 0
	sql, args := facetSQL(spec, b, live)
	if sql == "" {
		return nil
	}
	var doc map[string]json.RawMessage
	if live {
		if dbJSON(sql, &doc, args...) != nil {
			return cachedFacets(spec, b)
		}
		return doc
	}
	key, ver := facetKey(sql, args), indexVersion()
	var c facetCache
	if ok, err := kvGet(key, &c); err == nil && ok && c.V == ver && c.D != nil {
		return c.D
	}
	if dbJSON(sql, &doc, args...) != nil {
		return c.D
	}
	if raw, err := json.Marshal(map[string]any{"v": ver, "d": doc}); err == nil && len(raw) <= maxFacetCacheBytes {
		_ = kvSetTTL(key, json.RawMessage(raw), facetCacheTTL)
	}
	return doc
}

// applyFacets returns spec with the options of its auto filters filled from
// the facet document. A value the visitor chose stays in the list even when
// nothing matches it (count 0), so the form round-trips.
func applyFacets(spec searchSpec, q searchQuery, doc map[string]json.RawMessage) searchSpec {
	out := spec
	out.Filters = slices.Clone(spec.Filters)
	for i, f := range out.Filters {
		raw, ok := doc[f.Key]
		if !f.Auto || !ok {
			continue
		}
		if f.Kind == "select" {
			out.Filters[i].Options = selectOptions(f, q, raw)
		} else {
			out.Filters[i].Options = stepOptions(f, q.Vals[f.Key], raw)
		}
	}
	return out
}

// scalarOf decodes a stored scalar into its typed value and text form.
func scalarOf(raw json.RawMessage) (any, string, bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, "", false
	}
	switch x := v.(type) {
	case string:
		return x, x, x != ""
	case float64:
		return x, strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return x, strconv.FormatBool(x), true
	}
	return nil, "", false
}

func optionLabelText(tmpl, v string, n int) string {
	return label(strings.NewReplacer("{v}", v, "{n}", strconv.Itoa(n)).Replace(tmpl))
}

func selectOptions(f filterSpec, q searchQuery, raw json.RawMessage) []option {
	var items []facetItem
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	tmpl := f.OptionText
	if tmpl == "" {
		tmpl = "{v} ({n})"
	}
	var opts []option
	for _, it := range items {
		val, text, ok := scalarOf(it.V)
		if !ok || it.N < 1 {
			continue
		}
		_, ptext, _ := scalarOf(it.Parent)
		opts = append(opts, option{Value: val, Text: text, Label: optionLabelText(tmpl, text, it.N), Parent: ptext, Count: it.N})
	}
	if sel := q.Vals[f.Key]; sel != "" && !slices.ContainsFunc(opts, func(o option) bool { return o.Text == sel }) {
		opts = append(opts, option{Value: sel, Text: sel, Label: optionLabelText(tmpl, sel, 0), Parent: q.Vals[f.DependsOn]})
	}
	return opts
}

// stepOptions turns the stock minimum and maximum of a number filter into
// evenly spaced steps: a min filter from the step below the minimum up to the
// maximum, a max filter from the step above the minimum up to the step above
// the maximum. Values are never negative; there are at most maxAutoOptions.
func stepOptions(f filterSpec, selected string, raw json.RawMessage) []option {
	var r struct {
		Lo *float64 `json:"lo"`
		Hi *float64 `json:"hi"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Lo == nil || r.Hi == nil {
		return nil
	}
	step := 1.0
	if f.Step != "" {
		step, _ = strconv.ParseFloat(f.Step, 64)
	}
	if step <= 0 {
		return nil
	}
	lo, hi := math.Max(*r.Lo, 0), math.Max(*r.Hi, 0)
	bounds := func() (float64, float64) {
		if f.Kind == "max" {
			return math.Ceil(lo / step), math.Ceil(hi / step)
		}
		return math.Floor(lo / step), math.Floor(hi / step)
	}
	if hi/step >= 1e12 {
		return nil // no option that large fits decimalText
	}
	first, last := bounds()
	if n := last - first + 1; n > maxAutoOptions {
		step *= math.Ceil(n / maxAutoOptions)
		first, last = bounds()
	}
	tmpl := f.OptionText
	if tmpl == "" {
		tmpl = "{v}"
	}
	var opts []option
	add := func(x float64) {
		x = math.Round(x*1e4) / 1e4
		text := strconv.FormatFloat(x, 'f', -1, 64)
		if !decimalText.MatchString(text) || slices.ContainsFunc(opts, func(o option) bool { return o.Text == text }) {
			return
		}
		opts = append(opts, option{Value: x, Text: text, Label: optionLabelText(tmpl, groupThousands(text, f.Thousands), 0)})
	}
	for k := 0.0; first+k <= last && len(opts) < maxAutoOptions; k++ {
		add((first + k) * step)
	}
	if v, err := strconv.ParseFloat(selected, 64); err == nil && selected != "" {
		add(v)
		sort.SliceStable(opts, func(a, b int) bool { return opts[a].Value.(float64) < opts[b].Value.(float64) })
	}
	return opts
}

// groupThousands puts sep between the thousands of the integer part of text.
func groupThousands(text, sep string) string {
	if sep == "" {
		return text
	}
	whole, frac, _ := strings.Cut(text, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	if frac != "" {
		b.WriteString("." + frac)
	}
	return b.String()
}

// dropOrphans removes the value of every dependent filter that no entry holds
// together with its parent's value, and reports whether it removed any. It
// asks the host only when a dependent and its parent both have a value, and
// keeps the value on a host error (fail open).
func dropOrphans(spec searchSpec, q *searchQuery, b searchSQL) (dropped bool) {
	sql, args := orphanSQL(spec, *q, b)
	if sql == "" {
		return false
	}
	var found map[string]bool
	if dbJSON(sql, &found, args...) != nil {
		return false
	}
	for key, ok := range found {
		if !ok {
			delete(q.Vals, key)
			dropped = true
		}
	}
	return dropped
}
