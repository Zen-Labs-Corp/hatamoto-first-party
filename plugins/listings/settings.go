package main

import (
	"math"
	"net/mail"
	"regexp"
	"slices"
	"sort"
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
	maxReply           = 1000
	defaultReply       = "Thanks, we have your request and will be in touch soon."
	// defaultApplicationReply is the candidate's reply text for kindApplication.
	defaultApplicationReply = "Application sent. We emailed you a copy; the employer replies to you directly."
	defaultDeclineText      = "Thank you for your interest. We have decided not to take this further."
	maxEmail                = 254

	defaultPerPage    = 12
	defaultAlertsPath = "/alerts"
	maxPerPage        = 48
	maxStatuses       = 20

	defaultAreaRadius = 500
	minAreaRadius     = 100
	maxAreaRadius     = 5000
	defaultTileURL    = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	defaultTileCredit = "\u00a9 OpenStreetMap contributors"
	maxTileURL        = 300
	maxTileCredit     = 200
	maxGeocoderKey    = 200
	maxOfficeAddress  = 300
)

var siteHostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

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
	"category_attr":           "categories",
	"hours_attr":              "hours",
	"schema_type_attr":        "schema_type",
	"summary_attr":            "summary",
}

var (
	slugRe       = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	currencyRe   = regexp.MustCompile(`^[A-Z]{3}$`)
	attrNameRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	formSlugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	alertsPathRe = regexp.MustCompile(`^/[A-Za-z0-9/_-]{0,200}$`)
	domainRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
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

	DefaultPrecision string // "area" | "exact"
	AreaRadiusM      int    // 100..5000
	TileURL          string // "" = maps off; https with {z}, {x} and {y}
	TileCredit       string
	Geocoder         string // nominatim | maptiler | geoapify | off
	GeocoderKey      string // never logged, never returned by a route
	SiteHost         string
	OfficeAddress    string
	AlertsPath       string // site path of the page with the listing_alerts section
	AlertFrequency   string // instant | daily | weekly, the sign-up default
	DigestPerRun     int    // alert mails one cron run may send, 1..200
	PerVisitorDay    int    // alert sign-ups per addr_key and day, 1..100
	PerNetworkDay    int    // alert sign-ups per net_key and day, 1..1000

	SigninMinutes    int      // signin_minutes, 5..60
	SessionDays      int      // session_days, 1..365
	ClaimMaxManagers int      // claim_max_managers, 1..10
	ClaimCodeMinutes int      // claim_code_minutes, 5..60
	ClaimCodeTries   int      // claim_code_tries, 3..10
	ClaimAutoApprove string   // listed_and_domain | listed | none
	ClaimRefused     []string // claim_refused_domains: extra domains, lower-case

	SuggestFields []string // suggest_fields: a subset of suggestAllow, never wider

	ReviewHold           string // review_hold: first | all | none
	ReviewMinChars       int    // review_min_chars, 1..500
	ReviewMaxChars       int    // review_max_chars, 100..4000, never below the minimum
	ReviewConfirmHours   int    // review_confirm_hours, 1..168
	ReviewsPerVisitorDay int    // reviews_per_visitor_day, 1..50

	SubmitHold      string // submit_hold: first | all | none
	RetentionMonths int    // contributor_retention_months, 1..120

	HoldNewLinkHosts bool // hold_new_link_hosts: hold a create whose link host is new

	Replies map[string]string // kind -> auto-reply text, only the kinds the owner set

	ResponseDigest string // response_digest_default: instant | daily, how a submitter gets responses
	DeclineText    string // response_decline_text: mailed to a sender when the submitter declines

	Place placeSettings // paid placements (placement_settings.go)

	Ledger ledgerSettings // credit plans (ledger_settings.go)

	PayDepositPct int     // payment estimate deposit in percent, 0..95
	PayRatePct    float64 // payment estimate yearly rate in percent, 0..25
	PayYears      int     // payment estimate term in years, 1..50

	CreditAPRSet        bool   // credit_apr present: the full example may show
	CreditAPRbp         int    // hundredths of a percent, 990 = 9.9 %
	CreditFeesMinor     int64  // 0..10,000,000
	CreditFinalPct      int    // 0..60
	CreditTerms         []int  // months, ascending, unique, 1..120, at most 12
	CreditMinDepositPct int    // 0..95
	CreditStatement     string // plain text, at most 1000 runes
	CreditFRN           string // [A-Za-z0-9]{1,20}
}

// replyKinds are the kinds with an auto-reply setting reply_<kind>.
var replyKinds = []string{"info", "test_drive", "finance", "part_exchange"}

// replyText is the auto-reply text of a kind: the setting, else the default.
func (s settings) replyText(kind string) string {
	if v := s.Replies[kind]; v != "" {
		return v
	}
	if kind == kindApplication {
		return defaultApplicationReply
	}
	return defaultReply
}

func defaultSettings() settings {
	attr := make(map[string]string, len(attrDefaults))
	for k, v := range attrDefaults {
		attr[k] = v
	}
	return settings{
		SchemaSlugs: []string{defaultSlug}, Currency: defaultCurr, Attr: attr,
		EnquiryForm: defaultEnquiryForm, OwnerCopy: true, VisitLabel: defaultVisitLabel, Replies: map[string]string{},
		ResponseDigest: "instant", DeclineText: defaultDeclineText,
		PerPage: defaultPerPage, ArchivedStatuses: []string{"sold", "let"}, HiddenStatuses: []string{"withdrawn"},
		DefaultPrecision: "area", AreaRadiusM: defaultAreaRadius, TileURL: defaultTileURL,
		TileCredit: defaultTileCredit, Geocoder: "nominatim",
		AlertsPath: defaultAlertsPath, AlertFrequency: "daily", DigestPerRun: 50, PerVisitorDay: 5, PerNetworkDay: 20,
		SigninMinutes: 15, SessionDays: 30, ClaimMaxManagers: 3, ClaimCodeMinutes: 15, ClaimCodeTries: 5,
		ClaimAutoApprove: "listed_and_domain", SuggestFields: slices.Clone(suggestAllow),
		ReviewHold: "first", ReviewMinChars: 50, ReviewMaxChars: 2000, ReviewConfirmHours: 24, ReviewsPerVisitorDay: 3,
		SubmitHold: "first", RetentionMonths: 24, HoldNewLinkHosts: true,
		PayDepositPct: 10, PayRatePct: 5, PayYears: 25,
		CreditTerms: []int{24, 36, 48, 60}, CreditMinDepositPct: 10,
		Place: defaultPlaceSettings(),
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
	s.SuggestFields = parseSuggestFields(text("suggest_fields"))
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
	for _, k := range replyKinds {
		if v := capRunes(plainText(text("reply_"+k), true), maxReply); v != "" {
			s.Replies[k] = v
		}
	}
	if v := text("response_digest_default"); v == "instant" || v == "daily" {
		s.ResponseDigest = v
	}
	if v := capRunes(plainText(text("response_decline_text"), true), maxReply); v != "" {
		s.DeclineText = v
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
	if v := text("default_location_precision"); v == "area" || v == "exact" {
		s.DefaultPrecision = v
	}
	if n, ok := intInRange(raw["area_radius_m"], minAreaRadius, maxAreaRadius); ok {
		s.AreaRadiusM = n
	}
	if v, present := raw["tile_url"].(string); present {
		if v = strings.TrimSpace(v); v == "" || validTileURL(v) {
			s.TileURL = v
		}
	}
	if v, present := raw["tile_attribution"].(string); present {
		s.TileCredit = capRunes(plainText(strings.TrimSpace(v), false), maxTileCredit)
	}
	switch v := text("geocoder"); v {
	case "nominatim", "maptiler", "geoapify", "off":
		s.Geocoder = v
	}
	if v := text("geocoder_key"); len(v) <= maxGeocoderKey {
		s.GeocoderKey = v
	}
	if v := strings.ToLower(text("site_host")); siteHostRe.MatchString(v) {
		s.SiteHost = v
	}
	s.OfficeAddress = capRunes(plainText(text("office_address"), false), maxOfficeAddress)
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
	if n, ok := intInRange(raw["signin_minutes"], 5, 60); ok {
		s.SigninMinutes = n
	}
	if n, ok := intInRange(raw["session_days"], 1, 365); ok {
		s.SessionDays = n
	}
	if n, ok := intInRange(raw["claim_max_managers"], 1, 10); ok {
		s.ClaimMaxManagers = n
	}
	if n, ok := intInRange(raw["claim_code_minutes"], 5, 60); ok {
		s.ClaimCodeMinutes = n
	}
	if n, ok := intInRange(raw["claim_code_tries"], 3, 10); ok {
		s.ClaimCodeTries = n
	}
	if v := text("claim_auto_approve"); v == "listed_and_domain" || v == "listed" || v == "none" {
		s.ClaimAutoApprove = v
	}
	s.ClaimRefused = parseDomains(text("claim_refused_domains"))
	if n, ok := intInRange(raw["payment_deposit_percent"], 0, 95); ok {
		s.PayDepositPct = n
	}
	if f, ok := numberInRange(raw["payment_rate_percent"], 0, 25); ok {
		s.PayRatePct = f
	}
	if n, ok := intInRange(raw["payment_years"], 1, 50); ok {
		s.PayYears = n
	}
	if f, ok := numberInRange(raw["credit_apr"], 0, 99.99); ok {
		s.CreditAPRSet, s.CreditAPRbp = true, int(math.Round(f*100))
	}
	if f, ok := numberInRange(raw["credit_fees"], 0, 100000); ok {
		s.CreditFeesMinor = int64(math.Round(f * 100))
	}
	if n, ok := intInRange(raw["credit_final_payment_percent"], 0, 60); ok {
		s.CreditFinalPct = n
	}
	if terms := parseTerms(text("credit_terms")); terms != nil {
		s.CreditTerms = terms
	}
	if n, ok := intInRange(raw["credit_min_deposit_percent"], 0, 95); ok {
		s.CreditMinDepositPct = n
	}
	s.CreditStatement = capRunes(plainText(text("credit_statement"), false), 1000)
	if v := text("credit_frn"); creditFRNRe.MatchString(v) {
		s.CreditFRN = v
	}
	s.Place = readPlaceSettings(raw)
	s.Ledger = readLedgerSettings(raw)
	readReviewSettings(raw, &s)
	readSubmitSettings(raw, &s)
	return s, true
}

// readSubmitSettings reads the contributor post settings; an invalid
// value keeps the default.
func readSubmitSettings(raw map[string]any, s *settings) {
	switch v, _ := raw["submit_hold"].(string); strings.TrimSpace(v) {
	case "first", "all", "none":
		s.SubmitHold = strings.TrimSpace(v)
	}
	if n, ok := intInRange(raw["contributor_retention_months"], 1, 120); ok {
		s.RetentionMonths = n
	}
	if v, ok := raw["hold_new_link_hosts"].(bool); ok {
		s.HoldNewLinkHosts = v
	}
}

// readReviewSettings reads the five review settings; an invalid value keeps
// the default, and a maximum below the minimum resets both.
func readReviewSettings(raw map[string]any, s *settings) {
	switch v, _ := raw["review_hold"].(string); strings.TrimSpace(v) {
	case "first", "all", "none":
		s.ReviewHold = strings.TrimSpace(v)
	}
	if n, ok := intInRange(raw["review_min_chars"], 1, 500); ok {
		s.ReviewMinChars = n
	}
	if n, ok := intInRange(raw["review_max_chars"], 100, 4000); ok {
		s.ReviewMaxChars = n
	}
	if s.ReviewMaxChars < s.ReviewMinChars {
		s.ReviewMinChars, s.ReviewMaxChars = 50, 2000
	}
	if n, ok := intInRange(raw["review_confirm_hours"], 1, 168); ok {
		s.ReviewConfirmHours = n
	}
	if n, ok := intInRange(raw["reviews_per_visitor_day"], 1, 50); ok {
		s.ReviewsPerVisitorDay = n
	}
}

var creditFRNRe = regexp.MustCompile(`^[A-Za-z0-9]{1,20}$`)

// parseTerms reads a comma list of months: ascending and unique. Any invalid
// part, a value outside 1..120 or more than 12 values gives nil (keep default).
func parseTerms(text string) []int {
	if text == "" {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(text, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > 120 {
			return nil
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) > 12 {
		return nil
	}
	sort.Ints(out)
	return out
}

// validTileURL accepts an https address with the three tile placeholders and
// no whitespace, quote or angle bracket.
func validTileURL(v string) bool {
	if len(v) > maxTileURL || !strings.HasPrefix(v, "https://") || strings.ContainsAny(v, " \t\r\n\"'<>") {
		return false
	}
	return strings.Contains(v, "{z}") && strings.Contains(v, "{x}") && strings.Contains(v, "{y}")
}

// credit is the text printed under a map: the configured credit, else the tile
// host, else nothing.
func (s settings) credit() string {
	if s.TileCredit != "" {
		return s.TileCredit
	}
	if s.TileURL == "" {
		return ""
	}
	rest := strings.TrimPrefix(s.TileURL, "https://")
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	return "Map tiles: " + rest
}

// perPageValue reads the per_page setting: an integer 1..48 as a JSON number
// or as numeric text.
func perPageValue(v any) (int, bool) { return intInRange(v, 1, maxPerPage) }

// intInRange reads an integer lo..hi given as a JSON number or numeric text.
func intInRange(v any, lo, hi int) (int, bool) {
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
	if f != math.Trunc(f) || f < float64(lo) || f > float64(hi) {
		return 0, false
	}
	return int(f), true
}

// numberInRange reads a number lo..hi given as a JSON number or numeric text,
// rounded to two decimals.
func numberInRange(v any, lo, hi float64) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		x = strings.TrimSpace(x)
		if !decimalText.MatchString(x) {
			return 0, false
		}
		f, _ = strconv.ParseFloat(x, 64)
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f < lo || f > hi {
		return 0, false
	}
	return math.Round(f*100) / 100, true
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

// maxRefusedDomains caps claim_refused_domains.
const maxRefusedDomains = 200

// parseDomains reads a comma list of domains: lower-cased, invalid and
// repeated entries dropped, at most maxRefusedDomains kept.
func parseDomains(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(text, ",") {
		d := strings.ToLower(strings.TrimSpace(part))
		if !domainRe.MatchString(d) || len(d) > 253 || seen[d] || len(out) == maxRefusedDomains {
			continue
		}
		seen[d] = true
		out = append(out, d)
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
