package main

import (
	"math"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	maxSchemaSlugs = 10
	defaultSlug    = "listing"
	defaultCurr    = "GBP"

	defaultEnquiryForm = "listing-enquiry"
	defaultVisitLabel  = "Viewing"
	maxVisitLabel      = 40
	maxEmail           = 254

	defaultPerPage    = 12
	defaultAlertsPath = "/alerts"
	maxPerPage        = 48
	maxStatuses       = 20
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
	slugRe       = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	currencyRe   = regexp.MustCompile(`^[A-Z]{3}$`)
	attrNameRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	formSlugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	alertsPathRe = regexp.MustCompile(`^/[A-Za-z0-9/_-]{0,200}$`)
)

// settings is the plugin's configuration with every value checked.
type settings struct {
	SchemaSlugs []string          // content types to index
	Currency    string            // ISO 4217 code stored with each row
	Attr        map[string]string // *_attr key -> attribute name

	EnquiryForm string // slug of the form whose submissions are routed
	OwnerEmail  string // address for enquiries without a contact person, "" = none
	OwnerCopy   bool   // copy the owner on mails to a contact person
	VisitLabel  string // word for an appointment in the inbox and in mails

	PerPage          int      // search section page size, 1..48
	ArchivedStatuses []string // statuses an archive page shows; left out elsewhere
	HiddenStatuses   []string // never shown by the search section

	AlertsPath     string // site path of the page with the listing_alerts section
	AlertFrequency string // instant | daily | weekly, the sign-up default
	DigestPerRun   int    // alert mails one cron run may send, 1..200
	PerVisitorDay  int    // alert sign-ups per addr_key and day, 1..100
	PerNetworkDay  int    // alert sign-ups per net_key and day, 1..1000
}

func defaultSettings() settings {
	attr := make(map[string]string, len(attrDefaults))
	for k, v := range attrDefaults {
		attr[k] = v
	}
	return settings{
		SchemaSlugs: []string{defaultSlug}, Currency: defaultCurr, Attr: attr,
		EnquiryForm: defaultEnquiryForm, OwnerCopy: true, VisitLabel: defaultVisitLabel,
		PerPage: defaultPerPage, ArchivedStatuses: []string{"sold", "let"}, HiddenStatuses: []string{"withdrawn"},
		AlertsPath: defaultAlertsPath, AlertFrequency: "daily", DigestPerRun: 50, PerVisitorDay: 5, PerNetworkDay: 20,
	}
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
	if v := text("enquiry_form"); formSlugRe.MatchString(v) {
		s.EnquiryForm = v
	}
	if v := text("owner_email"); validEmail(v) {
		s.OwnerEmail = v
	}
	if v, ok := raw["owner_copy"].(bool); ok {
		s.OwnerCopy = v
	}
	if v := capRunes(plainText(text("visit_label"), false), maxVisitLabel); v != "" {
		s.VisitLabel = v
	}
	if n, ok := perPageValue(raw["per_page"]); ok {
		s.PerPage = n
	}
	if l := parseStatuses(text("archived_statuses")); len(l) > 0 {
		s.ArchivedStatuses = l
	}
	if l := parseStatuses(text("hidden_statuses")); len(l) > 0 {
		s.HiddenStatuses = l
	}
	if v := text("alerts_path"); alertsPathRe.MatchString(v) {
		s.AlertsPath = v
	}
	if v := text("alert_frequency"); v == "instant" || v == "daily" || v == "weekly" {
		s.AlertFrequency = v
	}
	if n, ok := intInRange(raw["alerts_digest_per_run"], 1, 200); ok {
		s.DigestPerRun = n
	}
	if n, ok := intInRange(raw["alerts_per_visitor_day"], 1, 100); ok {
		s.PerVisitorDay = n
	}
	if n, ok := intInRange(raw["alerts_per_network_day"], 1, 1000); ok {
		s.PerNetworkDay = n
	}
	return s, true
}

// perPageValue reads the per_page setting: an integer 1..48 as a JSON number
// or as numeric text.
func perPageValue(v any) (int, bool) { return intInRange(v, 1, maxPerPage) }

// intInRange reads an integer lo..hi given as a JSON number or numeric text.
func intInRange(v any, lo, hi float64) (int, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, false
		}
		f = float64(n)
	default:
		return 0, false
	}
	if f != math.Trunc(f) || f < lo || f > hi {
		return 0, false
	}
	return int(f), true
}

// parseStatuses reads a comma list: trimmed, capped, deduplicated, at most
// maxStatuses entries. Empty input gives nil (the caller keeps its default).
func parseStatuses(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(text, ",") {
		v := capRunes(plainText(part, false), maxTextRunes)
		if v == "" || seen[v] || len(out) == maxStatuses {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// validEmail reports whether s is one plain address (no display name).
func validEmail(s string) bool {
	if s == "" || len(s) > maxEmail {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// plainText trims s and turns control characters into spaces; keepLines lets
// line breaks and tabs stay.
func plainText(s string, keepLines bool) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case keepLines && (r == '\n' || r == '\t'):
			return r
		case r == '\r' && keepLines:
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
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
