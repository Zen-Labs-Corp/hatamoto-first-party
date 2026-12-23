package main

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type manifestFile struct {
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	SDK            string   `json:"sdk"`
	Description    string   `json:"description"`
	Permissions    []string `json:"permissions"`
	AllowedHosts   []string `json:"allowed_hosts"`
	RequestHeaders []string `json:"request_headers"`
	Routes         []struct {
		Method string   `json:"method"`
		Path   string   `json:"path"`
		Public bool     `json:"public"`
		Roles  []string `json:"roles"`
	} `json:"routes"`
	UI struct {
		Title string   `json:"title"`
		Roles []string `json:"roles"`
	} `json:"ui"`
	PagePaths []string `json:"page_paths"`
	Funcs     []string `json:"funcs"`
	Cron      []struct {
		Name  string `json:"name"`
		Every string `json:"every"`
	} `json:"cron"`
	Limits struct {
		HookTimeouts map[string]int `json:"hook_timeouts_ms"`
	} `json:"limits"`
	Settings struct {
		Properties map[string]struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			WriteOnly   bool   `json:"writeOnly"`
			Default     any    `json:"default"`
			Enum        []any  `json:"enum"`
		} `json:"properties"`
	} `json:"settings_schema"`
}

func loadManifest(t *testing.T) manifestFile {
	t.Helper()
	var m manifestFile
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestManifest(t *testing.T) {
	m := loadManifest(t)
	if m.Name != "service-booking" || m.Version != "0.3.0" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+\.\d+)`).FindStringSubmatch(readFile(t, "go.mod"))
	if m.SDK != "^0.36" || got == nil || !strings.HasPrefix(got[1], "0.36.") {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"data.seal", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com"}) {
		t.Errorf("allowed_hosts = %v, want only api.stripe.com", m.AllowedHosts)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v, want only stripe-signature", m.RequestHeaders)
	}
	if len(m.Cron) != 2 || m.Cron[0].Name != "maintain" || m.Cron[0].Every != "1h" || m.Cron[1].Name != "mail" || m.Cron[1].Every != "5m" {
		t.Errorf("cron = %+v, want maintain every 1h and mail every 5m", m.Cron)
	}
	if m.UI.Title != "Appointments" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Errorf("ui = %+v", m.UI)
	}
	if n := len(m.Description); n < 20 || n > 160 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description length %d or forbidden character", n)
	}
}

// TestManifestSettings pins the 33 settings keys of the contract (section 8)
// and their defaults.
func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	want := map[string]any{
		"contact_email": "", "phone": "", "address": "", "timezone": "UTC", "currency": "EUR",
		"slot_step_minutes": 15.0, "horizon_days": 90.0, "min_notice_minutes": 120.0,
		"hold_minutes": 10.0, "cancel_window_hours": 48.0, "reminder_hours": 24.0,
		"deposit_percent_default": 25.0, "anyone_rule": "first_free",
		"test_lead_hours": 48.0, "test_valid_days": 183.0,
		"voucher_validity_months": 60.0, "voucher_amounts": "25,50,100", "voucher_min": 10.0,
		"voucher_max": 500.0, "voucher_prefix": "",
		"retention_client_months": 24.0, "retention_test_months": 24.0, "retention_voucher_years": 6.0,
		"stripe_secret_key": "", "stripe_webhook_secret": "",
		"area_type": "service-area", "travel_minutes": 30.0, "after_visit_email": false, "review_url": "",
		"discreet_messages": false, "ask_birth_date": "off", "intake_link_key": "", "accepting_new": true,
	}
	if len(m.Settings.Properties) != 33 || len(want) != 33 {
		t.Errorf("%d settings, want 33", len(m.Settings.Properties))
	}
	for k, def := range want {
		p, ok := m.Settings.Properties[k]
		if !ok {
			t.Errorf("settings_schema lacks %q", k)
			continue
		}
		if p.Default != def {
			t.Errorf("%s default = %v, want %v", k, p.Default, def)
		}
	}
	for k, p := range m.Settings.Properties {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected setting %q", k)
		}
		if p.Title == "" || p.Description == "" {
			t.Errorf("%s lacks a title or description", k)
		}
		secret := k == "stripe_secret_key" || k == "stripe_webhook_secret" || k == "intake_link_key"
		if p.WriteOnly != secret {
			t.Errorf("%s writeOnly = %v, want %v", k, p.WriteOnly, secret)
		}
	}
	if e := m.Settings.Properties["anyone_rule"].Enum; len(e) != 1 || e[0] != "first_free" {
		t.Errorf("anyone_rule enum = %v, want [first_free]", e)
	}
}

// TestManifestSDKValidate runs the manifest through the validation core
// applies at load.
func TestManifestSDKValidate(t *testing.T) {
	var m sdk.Manifest
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(); err != nil {
		t.Errorf("core would refuse this manifest: %v", err)
	}
}

// routeRoles is the one table of every route with its access (contract
// sections 6 and 7: the book and scaffold rows). access is "owner,editor",
// "owner" or "public". The owner-only routes carry no roles key and are not
// public; the public routes carry no roles either. Check the manifest
// by hand with:
//
//	jq -r '.routes[] | [.method, .path, (.public // false), (.roles | tostring)] | @tsv' plugins/service-booking/plugin.json
//
// Later parts append their rows here.
var routeRoles = []struct{ method, path, access string }{
	{"GET", "/admin/status", "owner,editor"},
	{"GET", "/admin/me", "owner,editor"},
	{"GET", "/admin/day", "owner,editor"},
	{"GET", "/admin/staff", "owner,editor"},
	{"POST", "/admin/staff", "owner"},
	{"POST", "/admin/hours", "owner"},
	{"GET", "/admin/time-off", "owner,editor"},
	{"POST", "/admin/time-off", "owner,editor"},
	{"GET", "/admin/resources", "owner,editor"},
	{"POST", "/admin/resources", "owner"},
	{"GET", "/admin/services", "owner,editor"},
	{"POST", "/admin/services", "owner"},
	{"POST", "/admin/bookings", "owner,editor"},
	{"GET", "/admin/bookings/{id}", "owner,editor"},
	{"POST", "/admin/bookings/{id}/refund", "owner"},
	{"GET", "/admin/desk", "owner,editor"},
	{"POST", "/admin/bookings/{id}/move", "owner,editor"},
	{"POST", "/admin/bookings/{id}/arrived", "owner,editor"},
	{"POST", "/admin/bookings/{id}/done", "owner,editor"},
	{"POST", "/admin/bookings/{id}/paid", "owner,editor"},
	{"POST", "/admin/bookings/{id}/no-show", "owner,editor"},
	{"POST", "/admin/bookings/{id}/cancel", "owner,editor"},
	{"GET", "/admin/clients", "owner,editor"},
	{"GET", "/admin/clients/{id}", "owner,editor"},
	{"POST", "/admin/clients/{id}/notes", "owner,editor"},
	{"POST", "/admin/clients/{id}/tests", "owner,editor"},
	{"GET", "/admin/exports/clients.csv", "owner"},
	{"GET", "/admin/exports/bookings.csv", "owner"},
	{"POST", "/admin/blocks", "owner,editor"},
	{"POST", "/admin/blocks/{id}/delete", "owner,editor"},
	{"GET", "/admin/vouchers", "owner,editor"},
	{"POST", "/admin/vouchers", "owner,editor"},
	{"POST", "/admin/vouchers/{id}/redeem", "owner,editor"},
	{"GET", "/admin/exports/vouchers.csv", "owner"},
	{"POST", "/book/hold", "public"},
	{"POST", "/book/details", "public"},
	{"POST", "/book/confirm", "public"},
	{"POST", "/book/pay", "public"},
	{"POST", "/stripe/webhook", "public"},
	{"POST", "/my-booking/move", "public"},
	{"POST", "/my-booking/cancel", "public"},
	{"GET", "/ics/{token}", "public"},
	{"POST", "/vouchers/buy", "public"},
	{"POST", "/vouchers/check", "public"},
}

// TestManifestRoles pins the admin page and every route's access to the table.
func TestManifestRoles(t *testing.T) {
	m := loadManifest(t)
	both := []string{"owner", "editor"}
	if m.UI.Title != "Appointments" || !slices.Equal(m.UI.Roles, both) {
		t.Errorf("ui = %+v", m.UI)
	}
	want := map[string]string{}
	for _, r := range routeRoles {
		want[r.method+" "+r.path] = r.access
	}
	if len(want) != len(routeRoles) {
		t.Fatal("routeRoles has a duplicate row")
	}
	seen := map[string]bool{}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		seen[key] = true
		access, ok := want[key]
		if !ok {
			t.Errorf("route %s is not in routeRoles", key)
			continue
		}
		if slices.Contains(r.Roles, "viewer") {
			t.Errorf("%s allows viewer", key)
		}
		switch access {
		case "owner,editor":
			if r.Public || !slices.Equal(r.Roles, both) {
				t.Errorf("%s: public=%v roles=%v, want roles [owner editor]", key, r.Public, r.Roles)
			}
		case "owner":
			if r.Public || r.Roles != nil {
				t.Errorf("%s: public=%v roles=%v, owner-only means no roles key", key, r.Public, r.Roles)
			}
		case "public":
			if !r.Public || r.Roles != nil {
				t.Errorf("%s: public=%v roles=%v, want public with no roles", key, r.Public, r.Roles)
			}
		default:
			t.Errorf("%s: unknown access %q", key, access)
		}
	}
	for _, r := range routeRoles {
		if !seen[r.method+" "+r.path] {
			t.Errorf("routeRoles row %s %s is not in the manifest", r.method, r.path)
		}
	}
	// Owner-only rows must stay without a roles key in the raw file too.
	raw := readFile(t, "plugin.json")
	if strings.Contains(raw, `"roles": ["owner"]`) || strings.Contains(raw, `"roles":["owner"]`) {
		t.Error(`plugin.json writes "roles": ["owner"]; owner-only is no roles key`)
	}
}

// TestEditorRoutesLeakNothing calls every owner+editor route as an editor
// against a host whose database and settings hold secrets, and fails when any
// of them reaches the body.
func TestEditorRoutesLeakNothing(t *testing.T) {
	secrets := []string{"sk_test_SECRETSECRET", "whsec_SECRETSECRET"}
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR","stripe_secret_key":"sk_test_SECRETSECRET","stripe_webhook_secret":"whsec_SECRETSECRET"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'live_holds'") {
			// The shipped statement selects names, flags and counts, nothing else.
			return `{"ok":true,"staff":[],"services":[],"resources":0,"upcoming_bookings":0,"live_holds":0}`, nil
		}
		return `{"stripe_secret_key":"sk_test_SECRETSECRET","stripe_webhook_secret":"whsec_SECRETSECRET"}`, nil
	}
	for _, row := range routeRoles {
		if row.access != "owner,editor" {
			continue
		}
		res, err := serve(sdk.HTTPRequest{Method: row.method, Path: row.path, Pattern: row.path,
			PathValues: map[string]string{"id": "1"}, User: asEditor, Body: "{}"})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range secrets {
			if strings.Contains(res.Body, s) {
				t.Errorf("%s %s leaks %q to an editor", row.method, row.path, s)
			}
		}
	}
}

// TestOwnerOnlyHandlersRefuseEditor: every owner-only route answers an editor 403.
func TestOwnerOnlyHandlersRefuseEditor(t *testing.T) {
	newFakeHost(t)
	for _, row := range routeRoles {
		if row.access != "owner" {
			continue
		}
		res, err := serve(sdk.HTTPRequest{Method: row.method, Path: row.path, Pattern: row.path,
			User: asEditor, Body: `{"op":"save","row":{}}`})
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != http.StatusForbidden {
			t.Errorf("%s %s as editor = %d, want 403", row.method, row.path, res.Status)
		}
	}
}

// TestManifestWasmExports fails when the manifest needs an export that
// exports_wasip1.go does not declare: core then skips the hook silently.
func TestManifestWasmExports(t *testing.T) {
	m := loadManifest(t)
	raw := readFile(t, "exports_wasip1.go")
	has := func(name string) bool {
		return regexp.MustCompile(`(?m)^//go:wasmexport ` + regexp.QuoteMeta(name) + `$`).MatchString(raw)
	}
	for _, c := range m.Cron {
		if name := "on_cron_" + c.Name; !has(name) {
			t.Errorf("cron job %q has no //go:wasmexport %s", c.Name, name)
		}
	}
	for hook := range m.Limits.HookTimeouts {
		name := hook
		if strings.Contains(hook, ".") {
			// Filters export as filter_<hook>, actions as on_<hook>.
			prefix := "on_"
			if slices.Contains(sdk.FilterNames, hook) {
				prefix = "filter_"
			}
			name = prefix + strings.ReplaceAll(hook, ".", "_")
		}
		if !has(name) {
			t.Errorf("hook timeout %q has no //go:wasmexport %s", hook, name)
		}
	}
	for _, f := range m.Funcs {
		if name := "func_" + f; !has(name) {
			t.Errorf("func %q has no //go:wasmexport %s", f, name)
		}
	}
	if len(m.Routes) > 0 && !has("http_handle") {
		t.Error("routes are declared but there is no //go:wasmexport http_handle")
	}
}

// TestManifestPagePaths pins the six page paths and the funcs of the
// contract: the three section 1 funcs and the two section 22 funcs.
func TestManifestPagePaths(t *testing.T) {
	m := loadManifest(t)
	paths := []string{"/appointments", "/appointments/details", "/appointments/confirmed", "/my-appointment", "/gift-vouchers", "/voucher"}
	if !slices.Equal(m.PagePaths, paths) {
		t.Errorf("page_paths = %v", m.PagePaths)
	}
	if !slices.Equal(m.Funcs, []string{"price_line", "bookable", "staff_line", "menu", "team"}) {
		t.Errorf("funcs = %v", m.Funcs)
	}
}

// TestManifestBookSurface: online booking adds six public routes, the five
// page query keys, the render.page filter and the mail cron. The payment and
// voucher parts add their routes later; the jsonld hook is the menu part's.
func TestManifestBookSurface(t *testing.T) {
	m := loadManifest(t)
	var public []string
	for _, r := range m.Routes {
		if r.Public {
			public = append(public, r.Method+" "+r.Path)
			if len(r.Roles) != 0 {
				t.Errorf("public route %s %s has roles %v", r.Method, r.Path, r.Roles)
			}
		}
	}
	wantRoutes := []string{"GET /ics/{token}", "POST /book/confirm", "POST /book/details", "POST /book/hold", "POST /book/pay", "POST /my-booking/cancel", "POST /my-booking/move", "POST /stripe/webhook", "POST /vouchers/buy", "POST /vouchers/check"}
	if slices.Sort(public); !slices.Equal(public, wantRoutes) {
		t.Errorf("public routes = %v, want %v", public, wantRoutes)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &raw); err != nil {
		t.Fatal(err)
	}
	var query []string
	if err := json.Unmarshal(raw["page_query"], &query); err != nil || !slices.Equal(query, []string{"service", "staff", "date", "t", "step", "postcode", "mode"}) {
		t.Errorf("page_query = %s", raw["page_query"])
	}
	for _, k := range []string{"page_path_prefixes", "render_page"} {
		if _, ok := raw[k]; ok {
			t.Errorf("plugin.json has %q", k)
		}
	}
	if got := m.Limits.HookTimeouts; got["render.page"] != 5000 || got["on_cron_mail"] != 10000 || got["on_cron_maintain"] != 10000 {
		t.Errorf("hook timeouts = %v", got)
	}
	if got := m.Limits.HookTimeouts["jsonld.enrich"]; got != 1000 {
		t.Errorf("jsonld.enrich timeout = %d, want 1000", got)
	}
}

// TestManifestSiteGraph: the site graph filter has its timeout and the plugin
// never asks to replace the graph.
func TestManifestSiteGraph(t *testing.T) {
	m := loadManifest(t)
	if got := m.Limits.HookTimeouts["render.site_graph"]; got != 1000 {
		t.Errorf("render.site_graph timeout = %d, want 1000", got)
	}
	for _, p := range m.Permissions {
		if p == "site.graph" {
			t.Error("the plugin must not ask to replace the site graph")
		}
	}
	if strings.Contains(readFile(t, "plugin.json"), "replace_site_graph") {
		t.Error("replace_site_graph is set")
	}
}
