package main

import (
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// geoStub stands in for the plugin func the section calls: the geo text of the
// entry whose id it gets.
var geoStub = func(any) string { return "" }

// placedStub and latestStub stand in for the plugin funcs of the home sections.
var (
	placedStub = func(scope any, i int, field string) string { return "" }
	latestStub = func(limit any, i int, field string) string { return "" }
)

// creditStub holds the credit_* answers of the payment stub; nil means the
// finance example is not configured.
var creditStub map[string]string

// creditStatementStub is the text of the statement func stub.
var creditStatementStub string

var (
	creditFail     map[string]bool // payment fields (plain or "=credit_x") whose call fails: answer ""
	statementCalls int             // calls of plugin_listings_credit_statement
)

// stubPayment stands in for the plugin func plugin_listings_payment: fixed
// answers for the entry "e1", "" for any other; credit_* fields come from
// creditStub for any entry or price.
func stubPayment(id string, args ...any) string {
	if len(args) == 0 {
		return ""
	}
	field, _ := args[0].(string)
	if creditFail[field] {
		return ""
	}
	if field == "credit_state" {
		switch state, set := creditStub["credit_state"]; {
		case set:
			return state
		case creditStub == nil:
			return "none"
		}
		return "show"
	}
	if strings.HasPrefix(field, "=credit_") {
		if creditStub == nil {
			return ""
		}
		v := creditStub[field[1:]]
		if field == "=credit_statement" {
			v = creditStatementStub
		}
		if v == "" && field != "=credit_last" && field != "=credit_final" {
			return ""
		}
		return "=" + v
	}
	if strings.HasPrefix(field, "credit_") {
		return creditStub[field]
	}
	if id != "e1" || len(args) != 1 {
		return ""
	}
	return map[string]string{"price": "425000", "deposit": "10", "rate": "5", "years": "25", "monthly": "£2,236"}[field]
}

// parseSection parses sections/<name>.html with the plugin funcs stubbed.
func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).Funcs(template.FuncMap{
		"plugin_listings_geo":              func(v any) string { return geoStub(v) },
		"plugin_listings_placed":           func(s any, i int, f string) string { return placedStub(s, i, f) },
		"plugin_listings_latest":           func(l any, i int, f string) string { return latestStub(l, i, f) },
		"plugin_listings_payment":          stubPayment,
		"plugin_listings_credit_statement": func() string { statementCalls++; return creditStatementStub },
	}).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderSection renders section-<name> with the given content.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	var sb strings.Builder
	err := parseSection(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": content})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(strings.ToLower(src), bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		define := "section-" + strings.TrimSuffix(filepath.Base(file), ".html")
		if !strings.Contains(src, `{{define "`+define+`"}}`) {
			t.Errorf("%s does not define %s", file, define)
		}
		// Printing actions sit in text or whole quoted attribute values only.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseSection(t, file)
	}
}

func sampleLst() map[string]any {
	return map[string]any{
		"action": "/entries-page", "view_keep": "list", "q": "orchard", "q_label": "Search", "q_hint": "Street or town", "search_label": "Search",
		"filters": []map[string]any{
			{"key": "type", "label": "Kind", "kind_select": true, "any_label": "Any", "options": []map[string]any{
				{"v": "semi", "l": "Semi", "sel": true}, {"v": "flat", "l": "Flat", "sel": false}}},
			{"key": "min", "label": "Min", "kind_number": true, "value": "100", "any_label": "Any", "options": []map[string]any{}},
			{"key": "f2", "label": "Garden", "kind_bool": true, "checked": true, "any_label": "Any", "options": []map[string]any{}},
		},
		"sort_label": "Sort", "sorts": []map[string]any{{"v": "newest", "l": "Newest", "sel": false}, {"v": "price_asc", "l": "Lowest price", "sel": true}},
		"count_text": "42 entries",
		"views": []map[string]any{{"l": "Grid", "href": "/entries-page", "cur": false, "v": "grid"}, {"l": "List", "href": "/entries-page?view=list", "cur": true, "v": "list"},
			{"l": "Map", "href": "/entries-page?view=map", "cur": false, "v": "map"}},
		"map_slot": true, "map_note": "The map needs JavaScript.",
		"results_class": "lst-results lst-list",
		"cards": []map[string]any{
			{"href": "/entries/orchard-row", "photo": "/media/a.jpg", "name": "4 Orchard Row", "place": "Kingsbridge", "price": "£425,000", "reduced": "Reduced",
				"status": "Available", "tone_class": "lst-tone-positive", "cta_text": "Enquire", "cta_href": "/entries/orchard-row"},
			{"href": "", "photo": "", "name": "<script>alert(1)</script>", "place": "", "price": "", "reduced": "",
				"status": "Sold", "tone_class": "lst-tone-neutral", "cta_text": "", "cta_href": ""},
		},
		"pager": map[string]any{"label": "Pages", "prev_href": "/entries-page?page=1", "prev_label": "Previous", "next_href": "/entries-page?page=3", "next_label": "Next",
			"pages": []map[string]any{{"n": 1, "href": "/entries-page", "cur": false, "label": "Page 1"}, {"n": 2, "href": "/entries-page?page=2", "cur": true, "label": "Page 2"}}},
		"none_text": "No entries match. Try:",
		"hints":     []map[string]any{{"text": "Kind: Any", "href": "/entries-page?min=100"}},
	}
}

func TestSectionRendersSearch(t *testing.T) {
	out := renderSection(t, "listing_search", map[string]any{"lst": sampleLst()})
	for _, want := range []string{
		`<form method="get" action="/entries-page"`, `<option value="semi" selected>Semi</option>`, `<option value="flat">Flat</option>`,
		`<option value="price_asc" selected>`, `<input type="number" name="min" value="100"`, `<input type="checkbox" name="f2" value="1" checked>`,
		`<input type="hidden" name="view" value="list">`, `value="orchard"`, `42 entries`, `<span aria-current="true" data-lst-view="list">List</span>`, `<a href="/entries-page?view=map" data-lst-view="map">Map</a>`,
		`<div class="lst-map-slot"></div>`, `<p class="lst-map-note">The map needs JavaScript.</p>`,
		`<a class="lst-name" href="/entries/orchard-row">4 Orchard Row</a>`, `<span class="lst-reduced">Reduced</span>`, `<a class="lst-cta"`,
		`<a href="/entries-page?page=2" aria-current="page" aria-label="Page 2">2</a>`, `<a href="/entries-page" aria-label="Page 1">1</a>`, `<nav class="lst-pager" aria-label="Pages">`,
		`<a class="lst-cta" href="/entries/orchard-row" aria-label="Enquire: 4 Orchard Row">`, `rel="next"`, `<ul class="lst-hints"><li><a href="/entries-page?min=100">Kind: Any</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Count(out, `<form method="get"`) != 1 {
		t.Error("want exactly one GET form")
	}
	if strings.Contains(out, "<script>") || !strings.Contains(out, "&lt;script&gt;") {
		t.Error("a hostile name is not escaped")
	}
	if strings.Count(out, `class="lst-place"`) != 1 {
		t.Errorf("a card without a place must print no lst-place: %d", strings.Count(out, `class="lst-place"`))
	}
	if strings.Count(out, `<a class="lst-name"`) != 1 || !strings.Contains(out, `<span class="lst-name">`) {
		t.Error("a card without a link must show its name as text")
	}
}

func TestSectionArchiveHasNoEnquiryLink(t *testing.T) {
	l := sampleLst()
	l["cards"] = []map[string]any{{"href": "/entries/a", "name": "A", "status": "Sold", "tone_class": "lst-tone-muted", "cta_text": "", "cta_href": ""}}
	l["hints"], l["pager"] = []map[string]any{}, nil
	out := renderSection(t, "listing_search", map[string]any{"lst": l})
	if strings.Contains(out, "lst-cta") || strings.Contains(out, "Enquire") || strings.Contains(out, "lst-hints") || strings.Contains(out, "lst-pager") {
		t.Errorf("unexpected markup: %s", out)
	}
}

func TestSectionCardImageAltIsEntryName(t *testing.T) {
	l := sampleLst()
	card := map[string]any{"href": "/entries/a", "name": "Mill <House>", "photo": "/m/a.jpg", "status": "Sold", "tone_class": "lst-tone-muted"}
	l["cards"] = []map[string]any{card}
	l["featured"] = []map[string]any{card}
	out := renderSection(t, "listing_search", map[string]any{"lst": l})
	if n := strings.Count(out, `alt="Mill &lt;House&gt;"`); n != 2 {
		t.Errorf("alt count = %d, want 2: %s", n, out)
	}
	if strings.Contains(out, `alt=""`) {
		t.Errorf("empty alt left: %s", out)
	}
}

func TestSectionEmptyWithoutResults(t *testing.T) {
	for _, c := range []map[string]any{nil, {}, {"filters": []any{}}} {
		if out := renderSection(t, "listing_search", c); strings.TrimSpace(out) != "" {
			t.Errorf("content %v rendered %q", c, out)
		}
	}
}

func TestSectionMapRendersResultsAndPoint(t *testing.T) {
	points := `[[51.50012,-0.12034,500,"£425k","/entries/orchard-row"]]`
	for _, mode := range []string{"results", "point"} {
		out := renderSection(t, "listing_map", map[string]any{"lst": map[string]any{
			"class": "lst-map lst-map-" + mode, "mode": mode, "points": points, "label": "Map", "credit": "© Example tiles"}})
		for _, want := range []string{`<div class="lst-map lst-map-` + mode + `" data-lst-mode="` + mode + `"`, `data-lst-label="Map"`,
			`<p class="lst-map-credit">© Example tiles</p>`, `data-lst-points="[[51.50012,-0.12034,500,&#34;£425k&#34;,&#34;/entries/orchard-row&#34;]]"`} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output lacks %q:\n%s", mode, want, out)
			}
		}
		if strings.Contains(out, "<script") || strings.Contains(out, "data-lst-geo") {
			t.Errorf("%s: unexpected markup", mode)
		}
	}
}

func TestSectionMapEntryUsesTheGeoFunc(t *testing.T) {
	var got any
	geoStub = func(v any) string { got = v; return "51.5,-0.1,500" }
	t.Cleanup(func() { geoStub = func(any) string { return "" } })
	out := renderSection(t, "listing_map", map[string]any{"entry": "e1"})
	if got != "e1" || !strings.Contains(out, `data-lst-mode="entry" data-lst-geo="51.5,-0.1,500"`) {
		t.Errorf("got %v, output %q", got, out)
	}
	if strings.Contains(out, "lst-map-credit") {
		t.Error("the entry map prints no credit; map.js adds it from the head meta")
	}
	// no point, no markup
	geoStub = func(any) string { return "" }
	if out := renderSection(t, "listing_map", map[string]any{"entry": "e1"}); strings.TrimSpace(out) != "" {
		t.Errorf("rendered %q without a point", out)
	}
	for _, c := range []map[string]any{nil, {}} {
		if out := renderSection(t, "listing_map", c); strings.TrimSpace(out) != "" {
			t.Errorf("content %v rendered %q", c, out)
		}
	}
}

func TestSectionRendersAlertForm(t *testing.T) {
	l := sampleLst()
	l["alert"] = map[string]any{"action": "/p/listings/alerts", "s": "abc.def", "summary": "Email me new matches", "email_label": "Your email",
		"daily": "Daily", "instant": "Instant", "create": "Create alert", "note": "Check your inbox.", "title": "2+ bed <b>",
		"daily_on": true, "instant_on": false, "freq_label": "How often"}
	out := renderSection(t, "listing_search", map[string]any{"lst": l})
	for _, want := range []string{`<details class="lst-alert">`, `<form method="post" action="/p/listings/alerts"`, `name="email"`,
		`<div class="lst-alert-freq" role="radiogroup" aria-label="How often">`, `<input type="radio" name="frequency" value="daily" checked>`, `<input type="radio" name="frequency" value="instant">`,
		`<input type="hidden" name="s" value="abc.def">`, `&lt;b&gt;`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if out := renderSection(t, "listing_search", map[string]any{"lst": sampleLst()}); strings.Contains(out, "lst-alert") {
		t.Error("a form without alert content")
	}
}

func TestSectionPaymentEstimate(t *testing.T) {
	out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1"})
	for _, want := range []string{
		`action="/p/listings/payment"`, `method="get"`, `<input type="hidden" name="entry" value="e1">`,
		`name="price" min="1" max="999999999999" step="1" value="425000"`, `name="deposit" min="0" max="95" step="1" value="10"`,
		`name="rate" min="0" max="25" step="0.01" value="5"`, `name="term" min="1" max="50" step="1" value="25"`,
		`data-lst-pay="e1"`, `id="lst-pay"`, "About <strong>£2,236</strong> a month (estimate only, not advice)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestSectionPaymentEmpty(t *testing.T) {
	for name, content := range map[string]map[string]any{
		"unknown id":    {"entry": "zzz"},
		"missing entry": {},
		"empty entry":   {"entry": ""},
		"number entry":  {"entry": 7},
	} {
		if out := renderSection(t, "payment_estimate", content); strings.TrimSpace(out) != "" {
			t.Errorf("%s renders %q", name, out)
		}
	}
}

func TestSectionRendersJobCard(t *testing.T) {
	l := sampleLst()
	cards := l["cards"].([]map[string]any)
	cards[0]["company"], cards[0]["chips"], cards[0]["featured"] = "Tinsmith Labs", []string{"Remote", "Full time"}, "Featured"
	out := renderSection(t, "listing_search", map[string]any{"lst": l})
	for _, want := range []string{`class="lst-company">Tinsmith Labs`, `<ul class="lst-chips"><li>Remote</li><li>Full time</li></ul>`, `class="lst-featured-tag">Featured`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestSectionAlertsManageNamesItsControls(t *testing.T) {
	out := renderSection(t, "listing_alerts", map[string]any{"lst": map[string]any{
		"alert": map[string]any{"action": "/p/listings/alerts", "s": "x", "summary": "Email me", "email_label": "Your email", "title": "All",
			"daily": "Daily", "instant": "Instant", "create": "Create", "note": "n", "daily_on": true, "freq_label": "How often"},
		"manage": map[string]any{"t": "v", "email": "j***@example.com", "title": "Your alerts", "base": "/p/listings/alerts", "pending_text": "Waiting",
			"change": "Change", "delete": "Delete", "delete_all": "Delete all", "freq_label": "How often",
			"alerts": []map[string]any{{"id": int64(1), "title": "2 bed", "pending": true, "can_confirm": true, "confirm_label": "Confirm",
				"freqs": []map[string]any{{"v": "daily", "l": "Daily", "sel": true}}}}},
	}})
	for _, want := range []string{`<select name="frequency" aria-label="How often: 2 bed">`, `aria-label="Change: 2 bed"`, `aria-label="Confirm: 2 bed"`,
		`aria-label="Delete: 2 bed"`, `<div class="lst-alert-freq" role="radiogroup" aria-label="How often">`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}
