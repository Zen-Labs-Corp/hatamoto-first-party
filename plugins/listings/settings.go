package main

import (
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	maxSchemaSlugs = 10
	defaultSlug    = "listing"
	defaultCurr    = "GBP"
)

// attrDefaults maps each *_attr setting to the attribute name it defaults to
// (contract section 12).
var attrDefaults = map[string]string{
	"price_attr":              "price",
	"status_attr":             "status",
	"market_attr":             "market",
	"price_qualifier_attr":    "price_qualifier",
	"price_period_attr":       "price_period",
	"latitude_attr":           "latitude",
	"longitude_attr":          "longitude",
	"location_precision_attr": "location_precision",
	"address_line_attr":       "address_line",
	"town_attr":               "town",
	"postcode_attr":           "postcode",
	"featured_attr":           "featured",
	"area_attr":               "area",
	"contact_attr":            "contact",
}

var (
	slugRe     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	attrNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// settings is the plugin's configuration with every value checked.
type settings struct {
	SchemaSlugs []string          // content types to index
	Currency    string            // ISO 4217 code stored with each row
	Attr        map[string]string // *_attr key -> attribute name
}

func defaultSettings() settings {
	attr := make(map[string]string, len(attrDefaults))
	for k, v := range attrDefaults {
		attr[k] = v
	}
	return settings{SchemaSlugs: []string{defaultSlug}, Currency: defaultCurr, Attr: attr}
}

// loadSettings never fails: a host error, a missing key or an invalid value
// falls back to the default of that key. Hooks and routes use it.
func loadSettings() settings {
	s, _ := readSettings()
	return s
}

// readSettings is loadSettings plus whether the host answered. A caller that
// acts on the slug list (the reconcile pass and its sweep) must not run on the
// defaults a failed read returns.
func readSettings() (settings, bool) {
	s := defaultSettings()
	var raw map[string]any
	if err := callHost(sdk.FnSettingsGet, map[string]any{}, &raw); err != nil {
		return s, false
	}
	text := func(key string) string {
		v, _ := raw[key].(string)
		return strings.TrimSpace(v)
	}
	if slugs := parseSlugs(text("schema_slugs")); len(slugs) > 0 {
		s.SchemaSlugs = slugs
	}
	if c := text("currency"); currencyRe.MatchString(c) {
		s.Currency = c
	}
	for k := range attrDefaults {
		if v := text(k); attrNameRe.MatchString(v) {
			s.Attr[k] = v
		}
	}
	return s, true
}

// parseSlugs splits a comma list, drops invalid and repeated slugs and keeps
// at most maxSchemaSlugs.
func parseSlugs(list string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(list, ",") {
		p = strings.TrimSpace(p)
		if !slugRe.MatchString(p) || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) == maxSchemaSlugs {
			break
		}
	}
	return out
}

// accepts reports whether entries of the content type are indexed.
func (s settings) accepts(slug string) bool {
	for _, c := range s.SchemaSlugs {
		if c == slug {
			return true
		}
	}
	return false
}

// attr returns the attribute name a *_attr setting selects.
func (s settings) attr(key string) string {
	if v, ok := s.Attr[key]; ok {
		return v
	}
	return attrDefaults[key]
}
