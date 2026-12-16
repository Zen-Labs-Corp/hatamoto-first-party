package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The fields mode of the listing_submit section: a site declares the form in
// the block (contract kits/jobs/CONTRACT.md section 6) and the plugin checks
// every value against that declaration on the way in.

const (
	specKeyPrefix = "submit_spec:"
	specTTL       = 7 * 24 * 3600
	specHashLen   = 32
	maxSpecFields = 24
	maxSpecOpts   = 50
	maxSpecFixed  = 8
	maxOptRunes   = 120
	maxFieldMax   = 10000      // text length or item count
	maxNumberMax  = 1000000000 // upper bound of a number field
	defaultDays   = 30
	formFieldPref = "f_"
)

var (
	specAttrRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	specHashRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
	blankRe    = regexp.MustCompile(`\n[ \t]*\n\s*`)

	specKinds = []string{"text", "textarea", "select", "multi", "number", "date", "url", "bool"}
	// imageAttrs are never taken from a contributor: there is no upload.
	imageAttrs = []string{"hero_image", "thumbnail", "headshot", "logo", "image", "photo", "featured_image", "og_image"}
)

// fieldSpec is one declared form field.
type fieldSpec struct {
	Attr     string     `json:"attr"`
	Kind     string     `json:"kind"`
	Label    string     `json:"label"`
	Required bool       `json:"required,omitempty"`
	Options  []fieldOpt `json:"options,omitempty"`
	Max      int        `json:"max,omitempty"`
}

// fieldOpt is one option of a select or multi field.
type fieldOpt struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// UnmarshalJSON accepts a bare string or {value, label}.
func (o *fieldOpt) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		o.Value, o.Label = s, s
		return nil
	}
	var raw struct{ Value, Label string }
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	o.Value, o.Label = raw.Value, raw.Label
	if o.Label == "" {
		o.Label = o.Value
	}
	return nil
}

// postSpec is the form a block declares.
type postSpec struct {
	Fields     []fieldSpec    `json:"fields"`
	Fixed      map[string]any `json:"fixed,omitempty"`
	DaysAttr   string         `json:"days_attr"`
	Days       int            `json:"days"`
	SigninPath string         `json:"signin_path"`
}

// parseSpec reads the block's field declaration. ok is false when the block
// has no fields (the old form) or the declaration is invalid.
func parsePostSpec(b sdk.Block) (postSpec, bool) {
	rawFields, present := b.Content["fields"]
	if !present {
		return postSpec{}, false
	}
	var sp postSpec
	enc, err := json.Marshal(rawFields)
	if err != nil || json.Unmarshal(enc, &sp.Fields) != nil {
		return postSpec{}, false
	}
	if len(sp.Fields) == 0 || len(sp.Fields) > maxSpecFields {
		return postSpec{}, false
	}
	seen := map[string]bool{}
	for i := range sp.Fields {
		f := &sp.Fields[i]
		f.Label = plainText(f.Label, false)
		if !validField(*f) || seen[f.Attr] {
			return postSpec{}, false
		}
		seen[f.Attr] = true
	}
	if fixed, ok := b.Content["fixed"]; ok && fixed != nil {
		m, isMap := fixed.(map[string]any)
		if !isMap || len(m) > maxSpecFixed {
			return postSpec{}, false
		}
		for k, v := range m {
			if !specAttrRe.MatchString(k) || k == "name" || seen[k] || slices.Contains(imageAttrs, k) {
				return postSpec{}, false
			}
			switch v.(type) {
			case string, float64, bool:
			default:
				return postSpec{}, false
			}
		}
		sp.Fixed = m
	}
	sp.DaysAttr = submitProp(b, "days_attr", validThroughAttr)
	if sp.DaysAttr != validThroughAttr {
		return postSpec{}, false
	}
	sp.Days = defaultDays
	if v, ok := b.Content["days"]; ok && v != nil {
		n, ok := intInRange(v, 1, 365)
		if !ok {
			return postSpec{}, false
		}
		sp.Days = n
	}
	sp.SigninPath = submitProp(b, "signin_path", defaultSignin)
	if !alertsPathRe.MatchString(sp.SigninPath) {
		return postSpec{}, false
	}
	return sp, true
}

// validField checks one declared field.
func validField(f fieldSpec) bool {
	if !specAttrRe.MatchString(f.Attr) || f.Attr == "name" || slices.Contains(ruleFields, f.Attr) || slices.Contains(imageAttrs, f.Attr) {
		return false
	}
	if !slices.Contains(specKinds, f.Kind) || f.Label == "" || utf8.RuneCountInString(f.Label) > maxOptRunes {
		return false
	}
	if f.Max < 0 || f.Max > maxFieldMax && f.Kind != "number" || f.Max > maxNumberMax || len(f.Options) > maxSpecOpts {
		return false
	}
	for _, o := range f.Options {
		if o.Value == "" || utf8.RuneCountInString(o.Value) > maxOptRunes || utf8.RuneCountInString(o.Label) > maxOptRunes {
			return false
		}
	}
	if f.Kind == "select" && len(f.Options) == 0 {
		return false
	}
	if len(f.Options) > 0 && f.Kind != "select" && f.Kind != "multi" {
		return false
	}
	return true
}

// specHash names a spec: the first 32 hex characters of the SHA-256 of its
// canonical JSON.
func specHash(sp postSpec) string {
	b, _ := json.Marshal(sp) // plain data: cannot fail
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:specHashLen]
}

// storeSpec keeps the spec in kv under its hash (set only on a miss, so a hot
// page does not write on every view) and returns the hash. "" means kv failed.
func storeSpec(sp postSpec) string {
	h := specHash(sp)
	var have postSpec
	if ok, err := kvGet(specKeyPrefix+h, &have); err == nil && ok {
		return h
	}
	if kvSetTTL(specKeyPrefix+h, sp, specTTL) != nil {
		return ""
	}
	return h
}

// loadSpec reads a stored spec; false for a malformed hash, a miss or an error.
func loadSpec(hash string) (postSpec, bool) {
	var sp postSpec
	if !specHashRe.MatchString(hash) {
		return sp, false
	}
	ok, err := kvGet(specKeyPrefix+hash, &sp)
	return sp, err == nil && ok
}

// readPostForm checks the submitted values against the spec. name is the
// built-in entity name input. On error msg is a message key and field the label
// the message is about.
func readPostForm(sp postSpec, form url.Values) (name string, attrs map[string]any, urlAttrs []string, msg, field string) {
	name = plainText(form.Get("name"), false)
	if n := utf8.RuneCountInString(name); n < 2 || n > 120 {
		return "", nil, nil, "field_missing", "name"
	}
	attrs = map[string]any{}
	for k, v := range sp.Fixed {
		attrs[k] = v
	}
	for _, f := range sp.Fields {
		v, empty, bad := readField(f, form[formFieldPref+f.Attr])
		switch {
		case bad != "":
			return "", nil, nil, bad, f.Label
		case empty && f.Required:
			return "", nil, nil, "field_missing", f.Label
		case empty:
			continue
		}
		attrs[f.Attr] = v
		if f.Kind == "url" {
			urlAttrs = append(urlAttrs, f.Attr)
		}
	}
	return name, attrs, urlAttrs, "", ""
}

// readField converts the posted values of one field. empty means nothing was
// given; bad is a message key for a value that does not fit.
func readField(f fieldSpec, vals []string) (v any, empty bool, bad string) {
	first := ""
	if len(vals) > 0 {
		first = vals[0]
	}
	switch f.Kind {
	case "bool":
		on := first == "1" || first == "on"
		return on, !on, ""
	case "multi":
		return readMulti(f, vals)
	case "textarea":
		s := plainText(first, true)
		if s == "" {
			return nil, true, ""
		}
		if utf8.RuneCountInString(s) > maxOr(f.Max, 5000) {
			return nil, false, "too_long"
		}
		return richText(s), false, ""
	}
	s := plainText(first, false)
	if s == "" {
		return nil, true, ""
	}
	switch f.Kind {
	case "text":
		if utf8.RuneCountInString(s) > maxOr(f.Max, 200) {
			return nil, false, "too_long"
		}
		return s, false, ""
	case "select":
		if !slices.ContainsFunc(f.Options, func(o fieldOpt) bool { return o.Value == s }) {
			return nil, false, "field_invalid"
		}
		return s, false, ""
	case "number":
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || f.Max > 0 && n > float64(f.Max) {
			return nil, false, "field_invalid"
		}
		return n, false, ""
	case "date":
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil, false, "field_invalid"
		}
		return s, false, ""
	case "url":
		u, err := url.Parse(s)
		if err != nil || len(s) > 2048 || strings.ContainsAny(s, " \t") || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
			return nil, false, "field_invalid"
		}
		return s, false, ""
	}
	return nil, false, "field_invalid"
}

// readMulti reads a multi field: a subset of the options, or without options
// one comma separated text.
func readMulti(f fieldSpec, vals []string) (any, bool, string) {
	var out []string
	if len(f.Options) > 0 {
		for _, v := range vals {
			v = plainText(v, false)
			if v == "" || slices.Contains(out, v) {
				continue
			}
			if !slices.ContainsFunc(f.Options, func(o fieldOpt) bool { return o.Value == v }) {
				return nil, false, "field_invalid"
			}
			out = append(out, v)
		}
	} else if len(vals) > 0 {
		for _, p := range strings.Split(vals[0], ",") {
			p = plainText(p, false)
			if p == "" || slices.Contains(out, p) {
				continue
			}
			if utf8.RuneCountInString(p) > maxOptRunes {
				return nil, false, "too_long"
			}
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, true, ""
	}
	if len(out) > maxOr(f.Max, 12) {
		return nil, false, "too_long"
	}
	return out, false, ""
}

func maxOr(n, def int) int {
	if n > 0 {
		return n
	}
	return def
}

// richText turns plain text into escaped paragraphs: blank lines split
// paragraphs, single line breaks become <br>.
func richText(s string) string {
	var b strings.Builder
	for _, p := range blankRe.Split(s, -1) {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(p), "\n", "<br>") + "</p>")
	}
	return b.String()
}
