package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of the search section; every one bounds editor or visitor input.
const (
	maxSearchPage    = 1000
	maxSearchFilters = 10
	maxOptions       = 50
	maxAutoOptions   = 200 // auto lists, apart from the static maxOptions
	maxFixedAttrs    = 8
	maxFixedValues   = 20
	maxLabelRunes    = 80
	maxOptionText    = 100
)

// filterKeys are the keys a filter of the section props may use (contract
// section 5): the six attribute filters, the area, the type and the price range.
var filterKeys = map[string]bool{
	"f1": true, "f2": true, "f3": true, "f4": true, "f5": true, "f6": true,
	"area": true, "type": true, "min": true, "max": true,
}

// sortIDs are the sort orders, in the order they are offered.
var sortIDs = []string{"newest", "oldest", "price_asc", "price_desc"}

// extraSortIDs are the sort orders a section may list besides sortIDs; they are
// never offered unless the section lists them.
var extraSortIDs = []string{"rating", "reviews", "distance"}

// defaultText are the words of the section; the text prop overrides them.
var defaultText = map[string]string{
	"search": "Search", "q_label": "Search", "q_hint": "", "any": "Any", "sort": "Sort",
	"newest": "Newest", "oldest": "Oldest", "price_asc": "Lowest price", "price_desc": "Highest price",
	"grid": "Grid", "list": "List", "map": "Map", "map_note": "The map needs JavaScript.", "prev": "Previous", "next": "Next",
	"alert_all": "All listings", "count": "{n} entries", "count_one": "1 entry", "none": "No entries match. Try:",
	"reduced": "Reduced", "featured_tag": "Featured", "enquire": "", "similar": "See similar entries",
	"rating": "Best rated", "reviews": "Most reviewed", "distance": "Nearest", "near": "Use my location", "km": "{d} km", "mi": "{d} mi", "no_reviews": "No reviews yet", "rating_count": "({n})",
	"ranking": "How results are ranked", "feed": "RSS feed of this search",
	"alert": "Email me new matches", "alert_email": "Your email", "alert_daily": "Daily", "alert_instant": "Instant",
	"alert_create": "Create alert", "alert_note": "Check your inbox to confirm. Nothing is sent until you do.",
}

var (
	intText     = regexp.MustCompile(`^\d{1,12}$`)
	decimalText = regexp.MustCompile(`^\d{1,12}(\.\d{1,4})?$`)
)

// option is one choice of a filter. Value is typed as in the props (string,
// float64 or bool); Text is its query-string form.
type option struct {
	Value any
	Text  string
	Label string
	// Parent is the parent's value text of an auto child option.
	Parent string
	// Count is the number of entries behind an auto option.
	Count int
}

type filterSpec struct {
	Key, Attr, Label, Any, Kind string // Kind: select | range | bool | max | ref_any | rating_min | claimed | within_days | range_at_least | multi
	AttrMax                     string // range_at_least: the attribute with the upper end of the range
	Schema                      string // area and ref_any: the content type of the options
	Descendants                 bool   // area and ref_any: also match entries below the chosen one
	Options                     []option
	Auto                        bool   // options: "auto", the list comes from the index
	DependsOn                   string // key of the parent filter (auto select only)
	Step                        string // decimalText, number kinds
	OptionText                  string // {v} and {n} placeholders, "" for the default
	Thousands                   string // one rune, number steps only
	Pending                     string // empty option label while the parent is unset
}

type statusLabel struct{ Label, Tone string }

type searchSpec struct {
	Filters     []filterSpec
	Fixed       map[string][]any // attribute -> allowed values (scalars)
	Sorts       []string         // allowed sort ids
	Sort        string           // default sort id
	Labels      map[string]statusLabel
	PerPage     int
	Text        map[string]string
	Qualifiers  map[string]string
	Periods     map[string]string
	SimilarPath string
	Ratings     bool     // cards show the rating (prop ratings)
	RankingPath string   // site path of the page that explains the ranking (text.ranking_path)
	QFields     []string // columns the search text looks at: address, name, text
	QAttrs      []string // entry attributes the search text also looks at (prop q_attrs), dotted paths
	NearMe      bool     // the form offers the near-me button (prop near)
	Units       string   // distance unit on cards: km or mi (prop units)
}

var tones = map[string]bool{"neutral": true, "positive": true, "warning": true, "muted": true}

// maxPathSegments bounds a dotted attribute path.
const maxPathSegments = 3

// parsePath splits a dotted attribute path: 1 to 3 segments, each one a valid
// attribute name.
func parsePath(s string) ([]string, bool) {
	parts := strings.Split(s, ".")
	if len(parts) > maxPathSegments {
		return nil, false
	}
	for _, p := range parts {
		if !attrNameRe.MatchString(p) {
			return nil, false
		}
	}
	return parts, true
}

// parseSpec reads the block props. The props are editor content, so anything
// of an odd shape or value is dropped, key by key; it never fails.
func parseSpec(content map[string]any, s settings) searchSpec {
	spec := searchSpec{Fixed: map[string][]any{}, Labels: map[string]statusLabel{}, PerPage: s.PerPage,
		Text: map[string]string{}, Qualifiers: map[string]string{}, Periods: map[string]string{}}
	spec.Filters = parseFilters(content["filters"])
	spec.QFields = parseQFields(content["q_fields"])
	spec.QAttrs = parseQAttrs(content["q_attrs"])
	spec.Ratings = content["ratings"] == true
	spec.NearMe = content["near"] == true
	spec.Units = "km"
	if u, _ := content["units"].(string); u == "mi" {
		spec.Units = u
	}
	spec.Fixed = parseFixed(content["fixed"])
	spec.Sorts, spec.Sort = parseSort(content["sort"])
	if m, ok := content["labels"].(map[string]any); ok {
		for status, v := range m {
			if status = capRunes(plainText(status, false), maxTextRunes); status == "" || len(spec.Labels) >= maxOptions {
				continue
			}
			l := statusLabel{Tone: "neutral"}
			switch x := v.(type) {
			case string:
				l.Label = label(x)
			case map[string]any:
				l.Label, _ = x["label"].(string)
				l.Label = label(l.Label)
				if t, _ := x["tone"].(string); tones[t] {
					l.Tone = t
				}
			default:
				continue
			}
			if l.Label == "" {
				l.Label = humanise(status)
			}
			spec.Labels[status] = l
		}
	}
	if n, ok := perPageValue(content["per_page"]); ok {
		spec.PerPage = n
	}
	for k, v := range defaultText {
		spec.Text[k] = v
	}
	if m, ok := content["text"].(map[string]any); ok {
		for k := range defaultText {
			if v, ok := m[k].(string); ok && label(v) != "" {
				spec.Text[k] = label(v)
			}
		}
		spec.RankingPath = sitePathProp(m["ranking_path"])
		spec.Qualifiers = wordMap(m["qualifiers"])
		spec.Periods = wordMap(m["periods"])
	}
	if p, ok := content["similar_path"].(string); ok && !strings.ContainsAny(p, "?#") {
		spec.SimilarPath = sitePath(p)
	}
	return spec
}

// label is a short plain-text word: control characters gone, capped.
func label(s string) string { return capRunes(plainText(s, false), maxLabelRunes) }

// wordMap reads {value: word} with every value and word cleaned and capped.
func wordMap(v any) map[string]string {
	out := map[string]string{}
	m, _ := v.(map[string]any)
	for k, w := range m {
		word, _ := w.(string)
		if k = capRunes(plainText(k, false), maxTextRunes); k != "" && len(out) < maxOptions {
			out[k] = label(word)
		}
	}
	return out
}

// humanise turns a stored value into words: "under_offer" -> "Under offer".
func humanise(s string) string {
	s = strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(s)), " ")
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// scalarText is the query-string form of a prop scalar (string, number, bool);
// ok is false for anything else or for an empty or overlong text.
func scalarText(v any) (string, bool) {
	var t string
	switch x := v.(type) {
	case string:
		t = strings.TrimSpace(x)
	case float64:
		t = strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		t = strconv.FormatBool(x)
	default:
		return "", false
	}
	if t == "" || utf8.RuneCountInString(t) > maxOptionText || !utf8.ValidString(t) {
		return "", false
	}
	return t, true
}

func scalarValue(v any) any {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return v
}

func parseOptions(v any) []option {
	list, _ := v.([]any)
	var out []option
	seen := map[string]bool{}
	for _, item := range list {
		raw := item
		lbl := ""
		if m, ok := item.(map[string]any); ok {
			raw = m["value"]
			lbl, _ = m["label"].(string)
		}
		text, ok := scalarText(raw)
		if !ok || seen[text] || len(out) == maxOptions {
			continue
		}
		seen[text] = true
		if lbl = label(lbl); lbl == "" {
			lbl = humanise(text)
		}
		out = append(out, option{Value: scalarValue(raw), Text: text, Label: lbl})
	}
	return out
}

func parseFilters(v any) []filterSpec {
	list, _ := v.([]any)
	var out []filterSpec
	seen := map[string]bool{}
	rawDeps := map[string]string{} // depends_on as written, by key
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok || len(out) == maxSearchFilters {
			continue
		}
		key, _ := m["key"].(string)
		if !filterKeys[key] || seen[key] {
			continue
		}
		f := filterSpec{Key: key, Kind: "select", Options: parseOptions(m["options"])}
		f.Label = label(strAt(m, "label"))
		if f.Label == "" {
			f.Label = humanise(key)
		}
		f.Any = label(strAt(m, "any"))
		switch key {
		case "min", "max":
			f.Kind = "range"
		case "area":
			f.Schema = strAt(m, "schema")
			if !slugRe.MatchString(f.Schema) {
				f.Schema = "area"
			}
			f.Descendants = m["descendants"] == true
		case "type":
			if strAt(m, "kind") == "multi" {
				f.Kind = "multi"
			}
		default:
			switch k := strAt(m, "kind"); k {
			case "range", "bool", "max", "rating_min", "claimed":
				f.Kind = k
			case "ref_any":
				f.Kind = k
				f.Schema = strAt(m, "schema")
				if !slugRe.MatchString(f.Schema) {
					f.Schema = "category"
				}
				f.Descendants = m["descendants"] == true
				f.Options = nil // the options come from the entries of the schema
			case "min":
				f.Kind = "range" // same comparison (>=)
			case "within_days", "range_at_least", "multi":
				f.Kind = k
			}
		}
		if key != "min" && key != "max" && key != "area" && !attrless(f.Kind) {
			f.Attr = strAt(m, "attr")
			if _, ok := parsePath(f.Attr); !ok {
				continue
			}
			if auto, _ := m["options"].(string); auto == "auto" && f.Kind != "bool" {
				f.Auto = true
				f.Options = nil
				if st := strAt(m, "step"); decimalText.MatchString(st) {
					if n, err := strconv.ParseFloat(st, 64); err == nil && n > 0 {
						f.Step = st
					}
				}
				f.OptionText = label(strAt(m, "option_text"))
				if t := strAt(m, "thousands"); utf8.RuneCountInString(t) == 1 && plainText(t, false) == t && (t[0] < '0' || t[0] > '9') {
					f.Thousands = t
				}
				f.Pending = label(strAt(m, "pending"))
			}
			if f.Kind == "select" && len(f.Options) == 0 && !f.Auto {
				continue
			}
			if f.Kind == "range_at_least" {
				f.AttrMax = strAt(m, "attr_max")
				if _, ok := parsePath(f.AttrMax); !ok {
					continue
				}
			}
			if f.Kind == "multi" && (f.Auto || len(f.Options) == 0) {
				continue // the facet counts handle only auto select
			}
		}
		if f.Kind == "bool" || f.Kind == "claimed" {
			f.Options = nil
		}
		if f.Kind == "rating_min" && len(f.Options) == 0 {
			continue
		}
		f.Options = optionsFitting(f, f.Options)
		if f.Kind == "within_days" && len(f.Options) == 0 {
			continue
		}
		if f.Kind == "multi" && len(f.Options) == 0 {
			continue
		}
		seen[key] = true
		rawDeps[key] = strAt(m, "depends_on")
		out = append(out, f)
	}
	linkDependents(out, rawDeps)
	return out
}

// attrless reports the filter kinds that read an index column, not an attribute.
func attrless(kind string) bool {
	return kind == "ref_any" || kind == "rating_min" || kind == "claimed" || kind == "within_days"
}

// qFieldIDs are the columns the search text may look at; the first is the default.
var qFieldIDs = []string{"address", "name", "text"}

// parseQFields reads the q_fields prop: a subset of qFieldIDs, in the order
// written; anything else gives the default (address).
func parseQFields(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		if id, _ := x.(string); slices.Contains(qFieldIDs, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return []string{"address"}
	}
	return out
}

// maxQAttrs bounds the q_attrs prop.
const maxQAttrs = 8

// parseQAttrs reads the q_attrs prop: up to 8 distinct valid dotted attribute
// paths, in order; anything else is skipped.
func parseQAttrs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		a, _ := x.(string)
		if _, ok := parsePath(a); ok && !slices.Contains(out, a) {
			out = append(out, a)
			if len(out) == maxQAttrs {
				break
			}
		}
	}
	return out
}

// linkDependents sets DependsOn where the raw depends_on is valid: the child is
// an auto select, the parent another declared select filter that depends on
// nothing itself (depth 1), both keyed f1..f6 or type. Anything else is ignored
// and the filter stays.
func linkDependents(filters []filterSpec, raw map[string]string) {
	byKey := map[string]filterSpec{}
	for _, f := range filters {
		byKey[f.Key] = f
	}
	linkable := func(k string) bool { return k == "type" || (len(k) == 2 && k[0] == 'f') }
	for i, f := range filters {
		dep := raw[f.Key]
		parent, ok := byKey[dep]
		if dep == "" || dep == f.Key || !ok || !f.Auto || f.Kind != "select" || !linkable(f.Key) {
			continue
		}
		if !linkable(dep) || parent.Kind != "select" || raw[dep] != "" {
			continue
		}
		filters[i].DependsOn = dep
	}
}

// optionsFitting drops the options whose value does not have the format the
// filter compares against (a number for min, max and range filters).
func optionsFitting(f filterSpec, opts []option) []option {
	re := valueFormat(f)
	if re == nil && f.Kind != "multi" {
		return opts
	}
	var out []option
	for _, o := range opts {
		if f.Kind == "multi" && (o.Text == "" || strings.Contains(o.Text, ",")) {
			continue // a comma would split the option in the list
		}
		if re != nil && !re.MatchString(o.Text) {
			continue
		}
		if f.Kind == "within_days" {
			if n, _ := strconv.Atoi(o.Text); n < 1 || n > maxWithinDays {
				continue
			}
		}
		out = append(out, o)
	}
	return out
}

// valueFormat is the pattern a value of f must match, nil when any text will do.
func valueFormat(f filterSpec) *regexp.Regexp {
	switch {
	case f.Key == "min" || f.Key == "max":
		return intText
	case f.Kind == "range" || f.Kind == "max" || f.Kind == "rating_min" || f.Kind == "range_at_least":
		return decimalText
	case f.Kind == "within_days":
		return intText
	}
	return nil
}

func strAt(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}

func parseFixed(v any) map[string][]any {
	out := map[string][]any{}
	m, _ := v.(map[string]any)
	for attr, raw := range m {
		if !attrNameRe.MatchString(attr) || len(out) == maxFixedAttrs {
			continue
		}
		list, ok := raw.([]any)
		if !ok {
			list = []any{raw}
		}
		var vals []any
		for _, x := range list {
			if _, ok := scalarText(x); ok && len(vals) < maxFixedValues {
				vals = append(vals, scalarValue(x))
			}
		}
		if len(vals) > 0 {
			out[attr] = vals
		}
	}
	return out
}

func parseSort(v any) (sorts []string, def string) {
	m, _ := v.(map[string]any)
	allowed := map[string]bool{}
	for _, id := range slices.Concat(sortIDs, extraSortIDs) {
		allowed[id] = true
	}
	seen := map[string]bool{}
	if list, ok := m["options"].([]any); ok {
		for _, x := range list {
			if id, _ := x.(string); allowed[id] && !seen[id] {
				seen[id] = true
				sorts = append(sorts, id)
			}
		}
	}
	if len(sorts) == 0 {
		sorts = append([]string(nil), sortIDs...)
	}
	def = "newest"
	if d, _ := m["default"].(string); d != "" {
		for _, id := range sorts {
			if id == d {
				def = d
			}
		}
	}
	found := false
	for _, id := range sorts {
		found = found || id == def
	}
	if !found {
		def = sorts[0]
	}
	return sorts, def
}

// searchQuery is the visitor's request, with every value checked against the
// spec.
type searchQuery struct {
	Q    string            // search text, "" when absent or invalid
	Vals map[string]string // filter key -> accepted raw value
	Sort string
	Page int
	View string      // grid | list | map
	Near *[2]float64 // visitor point (lat, lng), 3 decimals; never logged or stored
}

// readQuery keeps a value only when the spec allows it; everything else is
// ignored. areaIDs are the ids the area select lists.
func readQuery(q map[string]string, spec searchSpec, areaIDs map[string]bool) searchQuery {
	out := searchQuery{Vals: map[string]string{}, Sort: spec.Sort, Page: 1, View: "grid"}
	if v := plainText(q["q"], false); v != "" && utf8.RuneCountInString(v) <= maxSearch && utf8.ValidString(v) {
		out.Q = v
	}
	for _, f := range spec.Filters {
		v := strings.TrimSpace(q[f.Key])
		if v == "" || !acceptValue(f, v, areaIDs) {
			continue
		}
		out.Vals[f.Key] = v
	}
	for _, f := range spec.Filters {
		if f.DependsOn != "" && out.Vals[f.DependsOn] == "" {
			delete(out.Vals, f.Key)
		}
	}
	if slices.Contains(spec.Sorts, "distance") {
		out.Near = parseNear(q["near"])
	}
	sortSet := false
	for _, id := range spec.Sorts {
		if q["sort"] == id {
			out.Sort, sortSet = id, true
		}
	}
	switch {
	case out.Near != nil && !sortSet:
		out.Sort = "distance"
	case out.Near == nil && out.Sort == "distance":
		out.Sort = "newest" // the default is the nearest but there is no point
		if i := slices.IndexFunc(spec.Sorts, func(id string) bool { return id != "distance" }); i >= 0 {
			out.Sort = spec.Sorts[i]
		}
	}
	if v := q["view"]; v == "list" || v == "map" {
		out.View = v
	}
	if n, err := strconv.Atoi(q["page"]); err == nil && n >= 1 && n <= maxSearchPage {
		out.Page = n
	}
	return out
}

func acceptValue(f filterSpec, v string, areaIDs map[string]bool) bool {
	if f.Key == "area" {
		return areaIDs[v]
	}
	if f.Kind == "bool" || f.Kind == "claimed" {
		return v == "1"
	}
	if f.Kind == "ref_any" {
		return acceptRefs(f, v)
	}
	if f.Kind == "multi" {
		return acceptMulti(f, v)
	}
	if re := valueFormat(f); re != nil && !re.MatchString(v) {
		return false
	}
	if f.Auto {
		if f.Kind != "select" {
			return true // the decimal format above is the whole check
		}
		return plainText(v, false) == v && utf8.RuneCountInString(v) <= maxOptionText && utf8.ValidString(v)
	}
	if len(f.Options) > 0 {
		for _, o := range f.Options {
			if o.Text == v {
				return true
			}
		}
		return false
	}
	return valueFormat(f) != nil
}

// maxRefValues bounds the ids of one ref_any value.
const maxRefValues = 20

// acceptRefs accepts a comma list of 1 to maxRefValues distinct ids that the
// filter lists.
func acceptRefs(f filterSpec, v string) bool {
	parts := strings.Split(v, ",")
	if len(parts) > maxRefValues {
		return false
	}
	known := make(map[string]bool, len(f.Options))
	for _, o := range f.Options {
		known[o.Text] = true
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if !known[p] || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

// maxMultiValues bounds the values of one multi filter.
const maxMultiValues = 8

// maxWithinDays is the largest window of a within_days option.
const maxWithinDays = 365

// acceptMulti accepts a comma list of 1 to maxMultiValues distinct values that
// the filter lists.
func acceptMulti(f filterSpec, v string) bool {
	parts := strings.Split(v, ",")
	if len(parts) > maxMultiValues {
		return false
	}
	known := make(map[string]bool, len(f.Options))
	for _, o := range f.Options {
		known[o.Text] = true
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if !known[p] || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

// sitePathProp is a clean site path from a prop, "" for anything else.
func sitePathProp(v any) string {
	p, _ := v.(string)
	if strings.ContainsAny(p, "?#") {
		return ""
	}
	return sitePath(p)
}
