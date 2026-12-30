package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	alertSnapshotV = 1
	maxAlertTitle  = 200
)

// alertFilters is the saved search: what the visitor had chosen on a search
// section, reduced to what a digest needs to rebuild the same conditions. It
// travels in the signed form field and is stored as the alert's filters.
type alertFilters struct {
	V       int               `json:"v"`
	Path    string            `json:"path"`
	Title   string            `json:"title"`
	Filters []alertFilter     `json:"filters"`
	Fixed   map[string][]any  `json:"fixed"`
	Q       map[string]string `json:"q"`
	IAT     int64             `json:"iat"`
	QFields []string          `json:"q_fields,omitempty"` // only when not the default
	QAttrs  []string          `json:"q_attrs,omitempty"`  // only when the section had q_attrs
}

// alertFilter is one filter the visitor used. Value is the typed option value
// of a select filter (the value the stored facets are compared with); other
// kinds leave it out.
type alertFilter struct {
	Key   string `json:"key"`
	Attr  string `json:"attr,omitempty"`
	Kind  string `json:"kind"`
	Value any    `json:"value,omitempty"`
	Auto  bool   `json:"auto,omitempty"` // an auto select: the value is plain text
	Desc  bool   `json:"desc,omitempty"` // area and ref_any: entries below the chosen one match too
	// AttrMax is the upper-end attribute of a range_at_least filter.
	AttrMax string `json:"attr_max,omitempty"`
	// Values are the typed option values of a multi filter, in the order of its comma list.
	Values []any `json:"values,omitempty"`
}

// snapshot captures the accepted query of a search section. Only filters with
// an accepted value are kept; page, sort and view are not part of a saved
// search. Q holds each accepted filter value by key and the search text under
// "q".
func snapshot(path string, spec searchSpec, q searchQuery, areas []option, s settings) alertFilters {
	a := alertFilters{V: alertSnapshotV, Path: sitePath(path), Fixed: map[string][]any{}, Q: map[string]string{}, IAT: now().Unix()}
	for attr, vals := range spec.Fixed {
		a.Fixed[attr] = slices.Clone(vals)
	}
	for _, f := range spec.Filters {
		v, ok := q.Vals[f.Key]
		if !ok {
			continue
		}
		af := alertFilter{Key: f.Key, Attr: f.Attr, AttrMax: f.AttrMax, Kind: f.Kind, Auto: f.Auto, Desc: f.Descendants}
		if f.Kind == "multi" {
			for _, part := range strings.Split(v, ",") {
				af.Values = append(af.Values, optionValue(f.Options, part))
			}
		}
		if f.Kind == "select" && f.Key != "area" {
			for _, o := range f.Options {
				if o.Text == v {
					af.Value = o.Value
				}
			}
		}
		a.Filters = append(a.Filters, af)
		a.Q[f.Key] = v
	}
	if q.Q != "" {
		a.Q["q"] = q.Q
		if qf := qFieldsOrDefault(spec.QFields); !slices.Equal(qf, []string{"address"}) {
			a.QFields = qf
		}
		if len(spec.QAttrs) > 0 {
			a.QAttrs = slices.Clone(spec.QAttrs)
		}
	}
	a.Title = alertTitle(spec, q, areas, s)
	return a
}

// spec is the inverse of snapshot for digests: a spec whose filters carry just
// the saved values, and the query that selects them. buildSearch on the pair
// gives the conditions the visitor saw.
func (a alertFilters) spec() (searchSpec, searchQuery) {
	spec := searchSpec{Fixed: map[string][]any{}, Sorts: []string{"newest"}, Sort: "newest"}
	for attr, vals := range a.Fixed {
		spec.Fixed[attr] = slices.Clone(vals)
	}
	q := searchQuery{Vals: map[string]string{}, Sort: "newest", Page: 1, View: "grid"}
	for _, f := range a.Filters {
		v, ok := a.Q[f.Key]
		if !ok {
			continue
		}
		if f.Attr != "" {
			if _, ok := parsePath(f.Attr); !ok {
				continue
			}
		}
		fs := filterSpec{Key: f.Key, Attr: f.Attr, Kind: f.Kind, Auto: f.Auto, Descendants: f.Desc}
		switch f.Kind {
		case "range_at_least":
			if _, ok := parsePath(f.AttrMax); !ok || f.Attr == "" {
				continue
			}
			fs.AttrMax = f.AttrMax
		case "within_days":
			fs.Options = []option{{Value: v, Text: v}}
		case "multi":
			parts := strings.Split(v, ",")
			if len(parts) != len(f.Values) {
				continue
			}
			for i, part := range parts {
				fs.Options = append(fs.Options, option{Value: f.Values[i], Text: part, Label: part})
			}
		}
		if f.Kind == "select" && f.Key != "area" {
			fs.Options = []option{{Value: f.Value, Text: v}}
		}
		spec.Filters = append(spec.Filters, fs)
		q.Vals[f.Key] = v
	}
	q.Q = a.Q["q"]
	spec.QFields = parseQFields(anySlice(a.QFields))
	spec.QAttrs = parseQAttrs(anySlice(a.QAttrs))
	return spec, q
}

// alertTitle describes a search in a few words, "2+ bedrooms, £200k-£500k,
// Kingsbridge", or "All listings" when nothing is chosen.
func alertTitle(spec searchSpec, q searchQuery, areas []option, s settings) string {
	all := spec.Text["alert_all"]
	if all == "" {
		all = "All listings" // specs built without Text (digests, tests)
	}
	var parts []string
	minV, maxV := q.Vals["min"], q.Vals["max"]
	for _, f := range spec.Filters {
		v, ok := q.Vals[f.Key]
		if !ok {
			continue
		}
		switch {
		case f.Key == "min" || f.Key == "max":
			if f.Key == "max" && minV != "" {
				continue // written with min
			}
			parts = append(parts, priceRange(minV, maxV, s.Currency))
		case f.Key == "area":
			parts = append(parts, optionLabel(areas, v))
		case f.Kind == "bool" || f.Kind == "claimed":
			parts = append(parts, f.Label)
		case f.Kind == "ref_any":
			var names []string
			for _, id := range strings.Split(v, ",") {
				names = append(names, optionLabel(f.Options, id))
			}
			parts = append(parts, strings.Join(names, ", "))
		case f.Kind == "within_days":
			if v == "1" {
				parts = append(parts, "last day")
			} else {
				parts = append(parts, "last "+v+" days")
			}
		case f.Kind == "multi":
			var names []string
			for _, p := range strings.Split(v, ",") {
				names = append(names, optionLabel(f.Options, p))
			}
			parts = append(parts, strings.Join(names, ", "))
		case f.Kind == "range" || f.Kind == "rating_min" || f.Kind == "range_at_least":
			word := strings.ToLower(f.Label)
			if f.Label == "" {
				word = f.Key
			}
			parts = append(parts, v+"+ "+word)
		case f.Auto && f.Kind == "select":
			l := countSuffix.ReplaceAllString(optionLabel(f.Options, v), "")
			if l == "" || l == v {
				l = humanise(v)
			}
			parts = append(parts, l)
		case f.Kind == "max":
			word := strings.ToLower(f.Label)
			if f.Label == "" {
				word = f.Key
			}
			parts = append(parts, "up to "+v+" "+word)
		default:
			parts = append(parts, optionLabel(f.Options, v))
		}
	}
	if q.Q != "" {
		parts = append(parts, "matching your search words")
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "" })
	if len(parts) == 0 {
		return all
	}
	title := capRunes(plainText(strings.Join(parts, ", "), false), maxAlertTitle)
	if utf8.ValidString(title) {
		return title
	}
	return all
}

// optionValue is the typed value of the option with that text, nil when none.
func optionValue(opts []option, text string) any {
	for _, o := range opts {
		if o.Text == text {
			return o.Value
		}
	}
	return nil
}

// countSuffix is the " (12)" an auto option label ends with when the search
// shows entry counts.
var countSuffix = regexp.MustCompile(` \(\d+\)$`)

func optionLabel(opts []option, text string) string {
	for _, o := range opts {
		if o.Text == text {
			return o.Label
		}
	}
	return ""
}

var currencySymbols = map[string]string{"GBP": "£", "EUR": "€", "USD": "$"}

// priceRange writes whole-unit bounds: "£200k-£500k", "from £200k", "up to £500k".
func priceRange(minV, maxV, currency string) string {
	lo, hi := shortPrice(minV, currency), shortPrice(maxV, currency)
	switch {
	case lo != "" && hi != "":
		return lo + "-" + hi
	case lo != "":
		return "from " + lo
	case hi != "":
		return "up to " + hi
	}
	return ""
}

func shortPrice(units, currency string) string {
	n, err := strconv.ParseInt(units, 10, 64)
	if err != nil || n < 0 {
		return ""
	}
	sym, ok := currencySymbols[currency]
	if !ok {
		sym = currency + " "
	}
	switch {
	case n >= 1_000_000 && n%100_000 == 0:
		return sym + trimZero(strconv.FormatFloat(float64(n)/1_000_000, 'f', 1, 64)) + "m"
	case n >= 1000 && n%1000 == 0:
		return sym + strconv.FormatInt(n/1000, 10) + "k"
	}
	return sym + strconv.FormatInt(n, 10)
}

func trimZero(s string) string { return strings.TrimSuffix(s, ".0") }

func anySlice(v []string) []any {
	out := make([]any, len(v))
	for i, x := range v {
		out[i] = x
	}
	return out
}
