package main

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const contractDescription = "Entries with a price, status and place: search with filters, a map, email alerts for saved searches and builder sources."

type manifestFile struct {
	Name             string   `json:"name"`
	Version          string   `json:"version"`
	SDK              string   `json:"sdk"`
	Cookies          []string `json:"cookies"`
	Description      string   `json:"description"`
	Permissions      []string `json:"permissions"`
	AllowedHosts     []string `json:"allowed_hosts"`
	PagePathPrefixes []string `json:"page_path_prefixes"`
	Routes           []struct {
		Method string   `json:"method"`
		Path   string   `json:"path"`
		Public bool     `json:"public"`
		Roles  []string `json:"roles"`
	} `json:"routes"`
	UI struct {
		Title string   `json:"title"`
		Roles []string `json:"roles"`
	} `json:"ui"`
	RenderPage struct {
		FullBlocks bool     `json:"full_blocks"`
		Sections   []string `json:"sections"`
	} `json:"render_page"`
	PageQuery      []string `json:"page_query"`
	BuilderSources []struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Params []struct {
			Name string `json:"name"`
		} `json:"params"`
	} `json:"builder_sources"`
	Funcs []string `json:"funcs"`
	Runs  []struct {
		Name   string `json:"name"`
		Inputs []struct {
			Name     string `json:"name"`
			Type     string `json:"type"`
			Required bool   `json:"required"`
		} `json:"inputs"`
		Stages   []string `json:"stages"`
		Suggests []struct {
			Schema string   `json:"schema"`
			Fields []string `json:"fields"`
		} `json:"suggests"`
	} `json:"runs"`
	RequestHeaders []string `json:"request_headers"`
	Cron           []struct {
		Name  string `json:"name"`
		Every string `json:"every"`
	} `json:"cron"`
	Limits struct {
		HookTimeouts map[string]int `json:"hook_timeouts_ms"`
		MemoryPages  int            `json:"memory_pages"`
	} `json:"limits"`
	Settings struct {
		Properties map[string]struct {
			Format    string   `json:"format"`
			WriteOnly bool     `json:"writeOnly"`
			Default   any      `json:"default"`
			Type      string   `json:"type"`
			Enum      []string `json:"enum"`
		} `json:"properties"`
	} `json:"settings_schema"`
}

func loadManifest(t *testing.T) manifestFile {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifestFile
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// scaffoldSettings is every setting of the first phase with its default
// (contract sections 10 and 12).
var scaffoldSettings = map[string]string{
	"schema_slugs": "listing", "currency": "GBP",
	"price_attr": "price", "status_attr": "status", "market_attr": "market",
	"price_qualifier_attr": "price_qualifier", "price_period_attr": "price_period",
	"latitude_attr": "latitude", "longitude_attr": "longitude",
	"location_precision_attr": "location_precision", "address_line_attr": "address_line",
	"town_attr": "town", "postcode_attr": "postcode", "featured_attr": "featured",
	"area_attr": "area", "contact_attr": "contact",
}

// refSettings is every setting of the index additions with its
// default (contract section 19).
var refSettings = map[string]string{
	"category_attr": "categories", "hours_attr": "hours", "schema_type_attr": "schema_type", "summary_attr": "summary",
}

// enquirySettings is every setting of the enquiries phase with its default.
var enquirySettings = map[string]any{
	"enquiry_form": "listing-enquiry", "owner_email": "", "owner_copy": true, "visit_label": "Viewing",
	"reply_info": defaultReply, "reply_test_drive": defaultReply, "reply_finance": defaultReply, "reply_part_exchange": defaultReply,
}

// searchSettings is every setting of the search phase with its default.
var searchSettings = map[string]any{"per_page": float64(12), "archived_statuses": "sold,let", "hidden_statuses": "withdrawn"}

// mapSettings is every setting of the map phase with its default.
var mapSettings = map[string]any{
	"default_location_precision": "area", "area_radius_m": float64(500),
	"tile_url":         "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
	"tile_attribution": "\u00a9 OpenStreetMap contributors",
	"geocoder":         "nominatim", "geocoder_key": "", "site_host": "", "office_address": "",
}

// TestManifestMapPermissions pins what the map phase asks the owner to grant.
func TestManifestMapPermissions(t *testing.T) {
	m := loadManifest(t)
	for _, p := range []string{"http.fetch", "site.scripts"} {
		if !slices.Contains(m.Permissions, p) {
			t.Errorf("permissions lack %s", p)
		}
	}
	wantHosts := []string{"nominatim.openstreetmap.org", "api.maptiler.com", "api.geoapify.com", "api.stripe.com"}
	if !slices.Equal(m.AllowedHosts, wantHosts) {
		t.Errorf("allowed_hosts = %v, want %v", m.AllowedHosts, wantHosts)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v, want [stripe-signature]", m.RequestHeaders)
	}
	if !slices.ContainsFunc(m.Cron, func(c struct {
		Name  string `json:"name"`
		Every string `json:"every"`
	}) bool {
		return c.Name == "geocode" && c.Every == "5m"
	}) {
		t.Errorf("cron = %+v, want geocode every 5m", m.Cron)
	}
	if m.Limits.HookTimeouts["on_cron_geocode"] != 10000 {
		t.Errorf("on_cron_geocode timeout = %d, want 10000", m.Limits.HookTimeouts["on_cron_geocode"])
	}
	if !slices.Contains(m.Funcs, "geo") {
		t.Errorf("funcs = %v, want geo among them", m.Funcs)
	}
}

var alertSettings = map[string]any{"alerts_path": "/alerts", "alert_frequency": "daily", "alerts_digest_per_run": float64(50),
	"alerts_per_visitor_day": float64(5), "alerts_per_network_day": float64(20)}

// paymentSettings are the settings of the payment estimate with their defaults.
// creditSettings are the finance example keys with a default; credit_apr has none.
var creditSettings = map[string]any{"credit_fees": float64(0), "credit_final_payment_percent": float64(0), "credit_terms": "24,36,48,60",
	"credit_min_deposit_percent": float64(10), "credit_statement": "", "credit_frn": ""}

var paymentSettings = map[string]any{"payment_deposit_percent": float64(10), "payment_rate_percent": float64(5), "payment_years": float64(25)}

// contributorSettings are the contributor and claim settings with their defaults.
var contributorSettings = map[string]any{"signin_minutes": float64(15), "session_days": float64(30), "claim_max_managers": float64(3),
	"claim_code_minutes": float64(15), "claim_code_tries": float64(5), "claim_auto_approve": "listed_and_domain", "claim_refused_domains": "",
	"suggest_fields": "summary,body,phone,public_email,website,social,hours,hours_note,features,price_range,categories"}

var reviewSettings = map[string]any{"review_hold": "first", "review_min_chars": float64(50), "review_max_chars": float64(2000),
	"review_confirm_hours": float64(24), "reviews_per_visitor_day": float64(3)}

var submitSettings = map[string]any{"submit_hold": "first", "contributor_retention_months": float64(24), "hold_new_link_hosts": true}

func TestManifest(t *testing.T) {
	m := loadManifest(t)
	if m.Name != "listings" || m.Version != "0.18.1" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	if !slices.Equal(m.Cookies, []string{"sid"}) {
		t.Errorf("cookies = %v, want [sid]", m.Cookies)
	}
	if m.Description != contractDescription {
		t.Errorf("description = %q", m.Description)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+)\.\d+(\s|$)`).FindSubmatch(mod)
	if got == nil || m.SDK != "^"+string(got[1]) {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"builder.data", "client.key", "db", "entities.read", "forms.files.link", "forms.read", "http.fetch", "kv", "log", "mail.send", "settings", "site.scripts"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	if m.UI.Title != "Listings" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Errorf("ui = %+v", m.UI)
	}
	if len(m.Cron) != 10 || m.Cron[0].Name != "maintain" || m.Cron[0].Every != "1h" || m.Cron[1].Name != "geocode" || m.Cron[1].Every != "5m" || m.Cron[2].Name != "alerts" || m.Cron[2].Every != "15m" || m.Cron[3].Name != "catchup" || m.Cron[3].Every != "1m" || m.Cron[4].Name != "contributors" || m.Cron[4].Every != "1h" || m.Cron[5].Name != "placements" || m.Cron[5].Every != "5m" || m.Cron[6].Name != "reviews" || m.Cron[6].Every != "1h" || m.Cron[7].Name != "pending" || m.Cron[7].Every != "1m" || m.Cron[8].Name != "publish" || m.Cron[8].Every != "1m" || m.Cron[9].Name != "responses" || m.Cron[9].Every != "1h" {
		t.Errorf("cron = %+v, want maintain every 1h, geocode every 5m, alerts every 15m, catchup every 1m, contributors every 1h placements every 5m, reviews every 1h pending every 1m, publish every 1m and responses every 1h", m.Cron)
	}
	if len(m.Limits.HookTimeouts) != 6 || m.Limits.HookTimeouts["form.submitted"] != 9000 || m.Limits.HookTimeouts["render.page"] != 500 || m.Limits.HookTimeouts["builder.data"] != 500 || m.Limits.HookTimeouts["func_payment"] != 1000 || m.Limits.HookTimeouts["func_credit_statement"] != 1000 {
		t.Errorf("hook_timeouts_ms = %v, want form.submitted 9000, render.page 500, on_cron_geocode and builder.data 500, func_payment and func_credit_statement 1000", m.Limits.HookTimeouts)
	}
	if m.Limits.MemoryPages != 512 {
		t.Errorf("memory_pages = %d, want 512", m.Limits.MemoryPages)
	}
	if !slices.Equal(m.Funcs, []string{"geo", "payment", "credit_statement", "claimed", "rating", "reviews", "placed", "latest"}) {
		t.Errorf("funcs = %v, want [geo payment credit_statement claimed rating reviews placed latest]", m.Funcs)
	}
	wantRoutes := []string{
		"GET /admin/status", "GET /admin/inventory", "GET /admin/inventory.csv",
		"GET /admin/enquiries", "POST /admin/enquiries/{id}/status", "POST /admin/enquiries/{id}/confirm",
		"GET /admin/enquiries.csv", "GET /admin/geocode", "POST /admin/geocode/{id}", "GET /ics/{token}",
		"POST /alerts", "GET /alerts/confirm/{token}", "GET /alerts/manage/{token}", "POST /alerts/confirm", "POST /alerts/update",
		"GET /alerts/unsubscribe/{token}", "POST /alerts/unsubscribe/{token}", "POST /alerts/unsubscribe",
		"GET /payment", "GET /feed",
		"POST /c/signin", "GET /c/link/{token}", "POST /c/link", "POST /c/claim", "POST /c/claim/code", "POST /c/suggest", "POST /c/submit", "POST /c/signout", "POST /c/signout-all", "POST /c/delete-me",
		"POST /r/new", "GET /r/confirm/{token}", "GET /r/manage/{token}", "POST /r/manage/{token}", "POST /r/report",
		"POST /c/reply/{review}",
		"GET /admin/reviews", "POST /admin/reviews/{id}/{action}",
		"GET /admin/reports", "POST /admin/reports/{id}/{action}",
		"GET /admin/alerts", "POST /admin/alerts/{id}/delete",
		"GET /admin/claims", "POST /admin/claims/{id}/{action}", "GET /admin/suggestions", "POST /admin/suggestions/{id}/{action}", "GET /admin/submissions", "POST /admin/submissions/{id}/{action}", "GET /admin/contributors", "POST /admin/contributors/{id}/{action}",
		"POST /checkout", "GET /checkout/return", "POST /stripe/webhook",
		"GET /admin/plans", "POST /admin/plans", "GET /admin/placements", "POST /admin/placements", "POST /admin/placements/{id}/{action}", "GET /admin/placements.csv",
		"POST /c/entry/{id}/{action}",
		"POST /c/responses/{id}/{action}", "GET /c/responses.csv", "GET /out/{entry}",
	}
	var gotRoutes []string
	for _, r := range m.Routes {
		route := r.Method + " " + r.Path
		gotRoutes = append(gotRoutes, route)
		wantRoles := []string{"owner", "editor"}
		switch route {
		case "GET /ics/{token}", "GET /payment", "GET /feed", "POST /alerts", "GET /alerts/confirm/{token}", "GET /alerts/manage/{token}", "POST /alerts/confirm", "POST /alerts/update",
			"GET /alerts/unsubscribe/{token}", "POST /alerts/unsubscribe/{token}", "POST /alerts/unsubscribe",
			"POST /c/signin", "GET /c/link/{token}", "POST /c/link", "POST /c/claim", "POST /c/claim/code", "POST /c/suggest", "POST /c/submit", "POST /c/signout", "POST /c/signout-all", "POST /c/delete-me",
			"POST /checkout", "GET /checkout/return", "POST /stripe/webhook",
			"POST /r/new", "GET /r/confirm/{token}", "GET /r/manage/{token}", "POST /r/manage/{token}", "POST /r/report", "POST /c/reply/{review}", "POST /c/entry/{id}/{action}",
			"POST /c/responses/{id}/{action}", "GET /c/responses.csv", "GET /out/{entry}":
			if !r.Public || len(r.Roles) != 0 {
				t.Errorf("route %s: public %v roles %v, want public without roles", route, r.Public, r.Roles)
			}
			continue
		case "GET /admin/enquiries.csv", "GET /admin/alerts", "POST /admin/alerts/{id}/delete",
			"GET /admin/claims", "POST /admin/claims/{id}/{action}", "GET /admin/suggestions", "POST /admin/suggestions/{id}/{action}", "GET /admin/submissions", "POST /admin/submissions/{id}/{action}", "GET /admin/contributors", "POST /admin/contributors/{id}/{action}",
			"GET /admin/plans", "POST /admin/plans", "GET /admin/placements", "POST /admin/placements", "POST /admin/placements/{id}/{action}", "GET /admin/placements.csv",
			"GET /admin/reviews", "POST /admin/reviews/{id}/{action}", "GET /admin/reports", "POST /admin/reports/{id}/{action}":
			wantRoles = []string{"owner"}
		}
		if r.Public {
			t.Errorf("route %s is public", route)
		}
		if !slices.Equal(r.Roles, wantRoles) {
			t.Errorf("route %s roles = %v, want %v", route, r.Roles, wantRoles)
		}
	}
	if !slices.Equal(gotRoutes, wantRoutes) {
		t.Errorf("routes = %v, want %v", gotRoutes, wantRoutes)
	}
}

// TestManifestSettings pins the scaffold keys of contract sections 10 and 12
// and their defaults.
func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	if len(m.Settings.Properties) != 81 {
		t.Errorf("%d settings, want 81", len(m.Settings.Properties))
	}
	for k, def := range scaffoldSettings {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
			continue
		}
		if p.Default != def {
			t.Errorf("%s default = %v, want %q", k, p.Default, def)
		}
	}
	for k, def := range refSettings {
		if p, ok := m.Settings.Properties[k]; !ok || p.Default != def {
			t.Errorf("index setting %q = %+v, want default %q", k, p, def)
		}
	}
	for k, def := range enquirySettings {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
		} else if p.Default != def {
			t.Errorf("%s default = %v, want %v", k, p.Default, def)
		}
	}
	for k, def := range searchSettings {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
		} else if p.Default != def {
			t.Errorf("%s default = %v, want %v", k, p.Default, def)
		}
	}
	for k, def := range mapSettings {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
		} else if p.Default != def {
			t.Errorf("%s default = %v, want %v", k, p.Default, def)
		}
	}
	for k, def := range alertSettings {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
		} else if p.Default != def {
			t.Errorf("%s default = %v, want %v", k, p.Default, def)
		}
	}
	for k, def := range paymentSettings {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
		} else if p.Default != def {
			t.Errorf("%s default = %v, want %v", k, p.Default, def)
		}
	}
	for k, def := range creditSettings {
		if p, ok := m.Settings.Properties[k]; !ok || p.Default != def {
			t.Errorf("credit setting %q = %+v, want default %v", k, p, def)
		}
	}
	for k, def := range contributorSettings {
		if p, ok := m.Settings.Properties[k]; !ok || p.Default != def {
			t.Errorf("contributor setting %q = %+v, want default %v", k, p, def)
		}
	}
	for k, def := range reviewSettings {
		if p, ok := m.Settings.Properties[k]; !ok || p.Default != def {
			t.Errorf("review setting %q = %+v, want default %v", k, p, def)
		}
	}
	for k, def := range submitSettings {
		if p, ok := m.Settings.Properties[k]; !ok || p.Default != def {
			t.Errorf("submit setting %q = %+v, want default %v", k, p, def)
		}
	}
	if got := m.Settings.Properties["submit_hold"].Enum; !slices.Equal(got, []string{"first", "all", "none"}) {
		t.Errorf("submit_hold enum = %v", got)
	}
	if p := m.Settings.Properties["response_digest_default"]; p.Default != "instant" || !slices.Equal(p.Enum, []string{"instant", "daily"}) {
		t.Errorf("response_digest_default = %+v", p)
	}
	if p := m.Settings.Properties["response_decline_text"]; p.Default != defaultDeclineText {
		t.Errorf("response_decline_text default = %v, want the built-in text", p.Default)
	}
	if p := m.Settings.Properties["credit_apr"]; p.Default != nil {
		t.Errorf("credit_apr has a default %v: unset must hide the example", p.Default)
	}
	for k, p := range m.Settings.Properties {
		_, alert := alertSettings[k]
		_, payment := paymentSettings[k]
		_, credit := creditSettings[k]
		_, contributor := contributorSettings[k]
		_, review := reviewSettings[k]
		_, submit := submitSettings[k]
		ledger := k == "free_first_entry" || k == "stripe_tax" || k == "stripe_invoices" || k == "response_digest_default" || k == "response_decline_text"
		_, scaffold := scaffoldSettings[k]
		_, refs := refSettings[k]
		_, enquiry := enquirySettings[k]
		_, search := searchSettings[k]
		_, mapped := mapSettings[k]
		if !scaffold && !enquiry && !search && !mapped && !refs && !alert && !payment && !credit && !contributor && !placementSettingKeys[k] && !review && !submit && !ledger && k != "credit_apr" {
			t.Errorf("unexpected setting %q", k)
		}
		if p.WriteOnly != (k == "geocoder_key" || k == "stripe_secret_key" || k == "stripe_webhook_secret") {
			t.Errorf("%s writeOnly = %v: only the geocoder and Stripe keys hold a secret", k, p.WriteOnly)
		}
	}
}

// contractRows returns the table rows of the contract section that starts with
// the given heading prefix whose Phase cell is "scaffold", as trimmed cells
// with the backticks removed.
func contractRows(t *testing.T, heading string) [][]string {
	t.Helper()
	var rows [][]string
	in := false
	for _, line := range strings.Split(readFile(t, "CONTRACT.md"), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.HasPrefix(line, heading)
			continue
		}
		if !in || !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		for i := range cells {
			cells[i] = strings.Trim(strings.TrimSpace(cells[i]), "`")
		}
		if len(cells) >= 3 && cells[2] == "scaffold" {
			rows = append(rows, cells)
		}
	}
	return rows
}

// TestManifestMatchesContract reads the scaffold rows of CONTRACT.md: every
// permission of section 2, every setting of section 10 and every attribute
// setting of section 12. Rows of later phases are ignored, so a contract append
// never breaks this test.
func TestManifestMatchesContract(t *testing.T) {
	m := loadManifest(t)
	perms := contractRows(t, "## 2.")
	if len(perms) == 0 {
		t.Fatal("no scaffold permission rows in CONTRACT.md")
	}
	for _, r := range perms {
		if !slices.Contains(m.Permissions, r[0]) {
			t.Errorf("contract permission %q missing from plugin.json", r[0])
		}
	}
	settings := contractRows(t, "## 10.")
	for _, r := range settings {
		if strings.Contains(r[0], "*_attr") {
			continue // the attribute keys come from section 12
		}
		p, ok := m.Settings.Properties[r[0]]
		if !ok {
			t.Errorf("contract setting %q missing from plugin.json", r[0])
		} else if p.Default != r[1] {
			t.Errorf("%s default = %v, contract %q", r[0], p.Default, r[1])
		}
	}
	if len(settings) == 0 {
		t.Fatal("no scaffold setting rows in CONTRACT.md")
	}
	for _, r := range contractRows(t, "## 12.") {
		p, ok := m.Settings.Properties[r[1]]
		if !ok {
			t.Errorf("contract attribute setting %q missing from plugin.json", r[1])
		} else if p.Default != r[0] {
			t.Errorf("%s default = %v, contract %q", r[1], p.Default, r[0])
		}
	}
}

// TestManifestSDKValidate runs the manifest through the validation core
// applies at load.
func TestManifestSDKValidate(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m sdk.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(); err != nil {
		t.Errorf("core would refuse this manifest: %v", err)
	}
}

// TestManifestWasmExports fails when the manifest needs an export that
// exports_wasip1.go does not declare: core then skips the hook silently.
func TestManifestWasmExports(t *testing.T) {
	m := loadManifest(t)
	raw, err := os.ReadFile("exports_wasip1.go")
	if err != nil {
		t.Fatal(err)
	}
	has := func(name string) bool {
		return regexp.MustCompile(`(?m)^//go:wasmexport ` + regexp.QuoteMeta(name) + `$`).Match(raw)
	}
	for _, c := range m.Cron {
		if c.Name == "publish" {
			continue // bound to the run publish_entries: core calls no hook for it
		}
		if name := "on_cron_" + c.Name; !has(name) {
			t.Errorf("cron job %q has no //go:wasmexport %s", c.Name, name)
		}
	}
	for _, hook := range []string{"entity.created", "entity.updated", "entity.published", "entity.deleted", "import.completed", "form.submitted", "form.submission.purged"} {
		if name := "on_" + strings.ReplaceAll(hook, ".", "_"); !has(name) {
			t.Errorf("hook %q has no //go:wasmexport %s", hook, name)
		}
	}
	for _, f := range m.Funcs {
		if name := "func_" + f; !has(name) {
			t.Errorf("func %q has no //go:wasmexport %s", f, name)
		}
	}
	if !has("filter_form_submit_before") {
		t.Error("form.submit.before is filtered but there is no //go:wasmexport filter_form_submit_before")
	}
	if !has("filter_render_head") {
		t.Error("render.head is filtered but there is no //go:wasmexport filter_render_head")
	}
	if len(m.RenderPage.Sections) > 0 && !has("filter_render_page") {
		t.Error("render_page is declared but there is no //go:wasmexport filter_render_page")
	}
	if len(m.Routes) > 0 && !has("http_handle") {
		t.Error("routes are declared but there is no //go:wasmexport http_handle")
	}
	if len(m.BuilderSources) > 0 && !has("filter_builder_data") {
		t.Error("builder_sources are declared but there is no //go:wasmexport filter_builder_data")
	}
	for _, f := range m.Funcs {
		if name := "func_" + f; !has(name) {
			t.Errorf("func %q has no //go:wasmexport %s", f, name)
		}
	}
	if !has("filter_jsonld_enrich") {
		t.Error("no //go:wasmexport filter_jsonld_enrich")
	}
	if len(m.Runs) > 0 && !has("on_run_step") {
		t.Error("runs are declared but there is no //go:wasmexport on_run_step")
	}
}

// TestManifestRunsSuggests pins the stage_suggestion run: its payload inputs (the first required), its stages, a suggests list equal to suggestAllow, no standing
// approval, no cron, and the unchanged permissions.
func TestManifestRunsSuggests(t *testing.T) {
	m := loadManifest(t)
	if len(m.Runs) != 2 || m.Runs[0].Name != "stage_suggestion" || m.Runs[1].Name != "publish_entries" {
		t.Fatalf("runs = %+v", m.Runs)
	}
	r := m.Runs[0]
	if len(r.Inputs) != 4 || r.Inputs[0].Name != "payload" || !r.Inputs[0].Required {
		t.Errorf("inputs = %+v", r.Inputs)
	}
	for i, in := range r.Inputs {
		if in.Type != "text" || in.Required != (i == 0) || i > 0 && in.Name != "payload_"+strconv.Itoa(i+1) {
			t.Errorf("input %d = %+v", i, in)
		}
	}
	if !slices.Equal(r.Stages, []string{"fetch", "transform"}) {
		t.Errorf("stages = %v", r.Stages)
	}
	if len(r.Suggests) != 1 || r.Suggests[0].Schema != suggestSchema || !slices.Equal(r.Suggests[0].Fields, suggestAllow) {
		t.Errorf("suggests = %+v, want schema %s with %v", r.Suggests, suggestSchema, suggestAllow)
	}
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var generic struct {
		Runs []map[string]json.RawMessage `json:"runs"`
	}
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cron", "standing_approval", "proposes"} {
		if _, bad := generic.Runs[0][key]; bad {
			t.Errorf("the run declares %q", key)
		}
	}
	want := []string{"entities.read", "db", "settings", "log", "kv", "forms.read", "mail.send", "client.key", "http.fetch", "site.scripts", "builder.data", "forms.files.link"}
	if !slices.Equal(m.Permissions, want) {
		t.Errorf("permissions = %v, want %v", m.Permissions, want)
	}
	// The one place the sdk range is pinned. Bump it with go.mod when the
	// range moves; TestPrivateMailNeedsSDK036 holds the floor.
	if m.Version != "0.18.1" || m.SDK != "^0.36" {
		t.Errorf("version %s sdk %s", m.Version, m.SDK)
	}
}

// TestManifestPublishRun pins the publish_entries run and its standing
// approval (contract kits/jobs/CONTRACT.md section 6) and the cron that starts it.
func TestManifestPublishRun(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Runs []struct {
			Name     string          `json:"name"`
			Cron     string          `json:"cron"`
			Inputs   json.RawMessage `json:"inputs"`
			Stages   []string        `json:"stages"`
			Approval struct {
				Fields     []string `json:"fields"`
				Schemas    []string `json:"schemas"`
				MaxPerHour int      `json:"max_per_hour"`
				ReadStore  bool     `json:"read_store"`
				Create     struct {
					Schemas    []string `json:"schemas"`
					MaxPerHour int      `json:"max_per_hour"`
					LinkFields []string `json:"link_fields"`
				} `json:"create"`
			} `json:"standing_approval"`
		} `json:"runs"`
		Cron []struct{ Name, Every string } `json:"cron"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var r = m.Runs[len(m.Runs)-1]
	a := r.Approval
	if r.Name != "publish_entries" || r.Cron != "publish" || r.Inputs != nil || !slices.Equal(r.Stages, []string{"fetch", "transform"}) {
		t.Errorf("run = %+v", r)
	}
	if !slices.Equal(a.Fields, ruleFields) || !slices.Equal(a.Fields, []string{"status", "valid_through", "featured", "featured_until"}) ||
		!slices.Equal(a.Schemas, []string{"listing"}) || a.MaxPerHour != 200 || !a.ReadStore {
		t.Errorf("standing_approval = %+v", a)
	}
	if !slices.Equal(a.Create.Schemas, []string{"listing"}) || a.Create.MaxPerHour != 60 || !slices.Equal(a.Create.LinkFields, linkFields) || !slices.Equal(linkFields, []string{"apply_url"}) {
		t.Errorf("create rule = %+v", a.Create)
	}
	if last := m.Cron[len(m.Cron)-2]; last.Name != "publish" || last.Every != "1m" {
		t.Errorf("last cron = %+v", last)
	}
}

// readFile reads a file of the plugin folder. Tests that scan plugin files
// must skip CONTRACT.md, which another change owns.
func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestManifestRenderPage pins the section scope: only pages holding a
// listing_search, listing_map, listing_alerts, listing_submit, listing_reviews section call render.page (no page_paths, so core caches every
// other page), and the section template ships in the same release.
func TestManifestRenderPage(t *testing.T) {
	m := loadManifest(t)
	if !m.RenderPage.FullBlocks || !slices.Equal(m.RenderPage.Sections, []string{"listing_search", "listing_map", "listing_alerts", "payment_estimate", "contributor_dashboard", "listing_submit", "placement_plans", "listing_reviews"}) {
		t.Errorf("render_page = %+v", m.RenderPage)
	}
	wantQuery := []string{"q", "min", "max", "area", "type", "sort", "page", "f1", "f2", "f3", "f4", "f5", "f6", "view", "t", "near"}
	if !slices.Equal(m.PageQuery, wantQuery) {
		t.Errorf("page_query = %v", m.PageQuery)
	}
}

func TestManifestSectionsShipped(t *testing.T) {
	m := loadManifest(t)
	for _, typ := range m.RenderPage.Sections {
		raw, err := os.ReadFile("sections/" + typ + ".html")
		if err != nil {
			t.Errorf("section %q has no template: %v", typ, err)
			continue
		}
		if !strings.Contains(string(raw), `{{define "section-`+typ+`"}}`) {
			t.Errorf("sections/%s.html does not define section-%s", typ, typ)
		}
	}
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	// The one allowed prefix is pinned by TestManifestEntryPrefix.
	if _, ok := keys["page_paths"]; ok {
		t.Error("plugin.json declares page_paths: every page would be uncached")
	}
}

// TestManifestBuilderSources pins the six sources, their order and params.
func TestManifestBuilderSources(t *testing.T) {
	m := loadManifest(t)
	var names []string
	for _, b := range m.BuilderSources {
		names = append(names, b.Name)
		if b.Kind != "items" {
			t.Errorf("source %s kind = %q", b.Name, b.Kind)
		}
		var params []string
		for _, p := range b.Params {
			params = append(params, p.Name)
		}
		if !slices.Contains(params, "limit") {
			t.Errorf("source %s has no limit param", b.Name)
		}
		wantEntry := b.Name == "similar" || b.Name == "by_contact" || b.Name == "by_area" || b.Name == "by_ref"
		if slices.Contains(params, "entry") != wantEntry {
			t.Errorf("source %s params = %v, entry want %v", b.Name, params, wantEntry)
		}
		if slices.Contains(params, "type_attr") != (b.Name == "similar") {
			t.Errorf("source %s params = %v, type_attr only on similar", b.Name, params)
		}
	}
	want := []string{"latest", "featured", "similar", "by_contact", "by_area", "by_ref", "archived"}
	if !slices.Equal(names, want) {
		t.Errorf("sources = %v, want %v", names, want)
	}
}

// TestManifestMatchesSuggestContract reads the rows of CONTRACT.md section 21:
// every route, setting, run and section it names exists in plugin.json, and
// the counts it states are the manifest's.
func TestManifestMatchesSuggestContract(t *testing.T) {
	m := loadManifest(t)
	if len(m.Routes) != 63 || len(m.Settings.Properties) != 81 || len(m.RenderPage.Sections) != 8 {
		t.Errorf("routes %d, settings %d, sections %d; want 63, 81, 8", len(m.Routes), len(m.Settings.Properties), len(m.RenderPage.Sections))
	}
	contract := readFile(t, "CONTRACT.md")
	for _, want := range []string{"The manifest has 37 routes after this part", "The manifest has 62 settings after this part"} {
		if !strings.Contains(contract, want) {
			t.Errorf("section 21 lacks %q", want)
		}
	}
	routes := map[string]bool{}
	for _, r := range m.Routes {
		routes[r.Method+" "+r.Path] = true
	}
	word := regexp.MustCompile("^(setting|section|run) `([a-z_]+)`$")
	runs := map[string]bool{}
	for _, r := range m.Runs {
		runs[r.Name] = true
	}
	seen := 0
	section21 := contract[strings.Index(contract, "\n## 21."):]
	for _, line := range strings.Split(section21, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		if len(cells) < 3 || strings.TrimSpace(cells[2]) != "directory" {
			continue
		}
		name := strings.TrimSpace(cells[0])
		switch w := word.FindStringSubmatch(name); {
		case w != nil && w[1] == "setting":
			seen++
			if _, ok := m.Settings.Properties[w[2]]; !ok {
				t.Errorf("contract setting %q missing from plugin.json", w[2])
			}
		case w != nil && w[1] == "section":
			seen++
			if !slices.Contains(m.RenderPage.Sections, w[2]) {
				t.Errorf("contract section %q missing from render_page", w[2])
			}
		case w != nil && w[1] == "run":
			seen++
			if !runs[w[2]] {
				t.Errorf("contract run %q missing from plugin.json", w[2])
			}
		case strings.HasPrefix(name, "`GET /") || strings.HasPrefix(name, "`POST /"):
			seen++
			route := strings.Trim(name, "`")
			if !routes[route] {
				t.Errorf("contract route %q missing from plugin.json", route)
			}
		}
	}
	if seen != 9 {
		t.Errorf("section 21 rows checked = %d, want 9", seen)
	}
}

// TestManifestLedgerSettings pins the three settings the kit contract names
// for credit plans: boolean, default off.
func TestManifestLedgerSettings(t *testing.T) {
	m := loadManifest(t)
	for _, k := range []string{"free_first_entry", "stripe_tax", "stripe_invoices"} {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("setting %s missing", k)
			continue
		}
		if p.Type != "boolean" || p.Default != false {
			t.Errorf("%s: type %q default %v, want boolean false", k, p.Type, p.Default)
		}
	}
}

// TestManifestEntryPrefix pins the one path prefix that calls render.page on
// entry pages; it must equal the Go constant that appends the reviews block.
func TestManifestEntryPrefix(t *testing.T) {
	m := loadManifest(t)
	if !slices.Equal(m.PagePathPrefixes, []string{entryReviewsPrefix}) {
		t.Errorf("page_path_prefixes = %v, want [%s]", m.PagePathPrefixes, entryReviewsPrefix)
	}
}

// TestManifestEmptyDefaultsHaveNoFormat: a string with default "" and a format
// is refused by `plugin settings set` on a fresh install, because the empty
// default does not match the format. Addresses are checked in Go instead.
func TestManifestEmptyDefaultsHaveNoFormat(t *testing.T) {
	m := loadManifest(t)
	for k, p := range m.Settings.Properties {
		if p.Default == "" && p.Format != "" {
			t.Errorf("%s has default \"\" and format %q", k, p.Format)
		}
	}
	if _, ok := m.Settings.Properties["owner_email"]; !ok {
		t.Error("owner_email is missing")
	}
}
