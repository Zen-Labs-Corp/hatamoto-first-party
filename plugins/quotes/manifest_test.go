package main

import (
	"encoding/json"
	"os"
	"reflect"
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
	PageQuery []string `json:"page_query"`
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
			WriteOnly bool `json:"writeOnly"`
			Default   any  `json:"default"`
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

func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func sorted(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func TestManifest(t *testing.T) {
	m := loadManifest(t)
	if m.Name != "quotes" || m.Version != "0.5.4" || m.SDK != "^0.36" {
		t.Fatalf("name/version/sdk = %q %q %q", m.Name, m.Version, m.SDK)
	}
	if len(m.Description) == 0 || len(m.Description) > 200 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description is out of bounds: %q", m.Description)
	}
	wantPerms := []string{"db", "forms.read", "entities.read", "mail.send", "http.fetch", "settings", "log"}
	if !reflect.DeepEqual(sorted(m.Permissions), sorted(wantPerms)) {
		t.Errorf("permissions = %v", m.Permissions)
	}
	if !reflect.DeepEqual(m.AllowedHosts, []string{"api.stripe.com"}) {
		t.Errorf("allowed_hosts = %v", m.AllowedHosts)
	}
	if !reflect.DeepEqual(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v", m.RequestHeaders)
	}
	if !reflect.DeepEqual(m.PagePaths, []string{"/quote", "/coverage", "/dates"}) {
		t.Errorf("page_paths = %v", m.PagePaths)
	}
	if !reflect.DeepEqual(m.PageQuery, []string{"t", "v", "s", "postcode", "month", "date", "resource", "units"}) {
		t.Errorf("page_query = %v", m.PageQuery)
	}
	for _, r := range m.Routes {
		if r.Public != publicRoutes[r.Method+" "+r.Path] {
			t.Errorf("route %s %s: public = %v", r.Method, r.Path, r.Public)
		}
	}
	if len(m.Cron) != 2 || m.Cron[0].Name != "maintain" || m.Cron[0].Every != "1h" || m.Cron[1].Name != "purge" || m.Cron[1].Every != "24h" {
		t.Errorf("cron = %v, want maintain every 1h and purge every 24h", m.Cron)
	}
	for _, p := range []string{"site.scripts", "kv"} {
		if slices.Contains(m.Permissions, p) {
			t.Errorf("permission %q must not be declared", p)
		}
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

// publicRoutes are the only routes open to guests; the token in the form is
// their access control; the webhook is signed by Stripe.
var publicRoutes = map[string]bool{
	"POST /q/accept": true, "POST /q/decline": true, "POST /q/ask": true, "POST /q/checkout": true,
	"POST /stripe/webhook": true, "GET /q/print": true, "POST /coverage": true,
	"GET /optout": true, "POST /optout": true, "GET /cal/{file}": true,
}

// routeRoles is the one table of every route with its access (contract
// section 6). access is "owner,editor", or "owner": the owner-only route
// carries no roles key and is not public. Check the manifest by hand with:
//
//	jq -r '.routes[] | [.method, .path, (.public // false), (.roles | tostring)] | @tsv' plugins/quotes/plugin.json
//
// Later parts append their rows here.
var routeRoles = []struct{ method, path, access string }{
	{"GET", "/admin/inbox", "owner,editor"},
	{"GET", "/admin/requests/{id}", "owner,editor"},
	{"POST", "/admin/requests/{id}", "owner,editor"},
	{"POST", "/admin/requests/{id}/status", "owner,editor"},
	{"POST", "/admin/requests/{id}/notes", "owner,editor"},
	{"POST", "/admin/requests/{id}/quote", "owner,editor"},
	{"GET", "/admin/quotes/{id}", "owner,editor"},
	{"POST", "/admin/quotes/{id}", "owner,editor"},
	{"POST", "/admin/quotes/{id}/send", "owner,editor"},
	{"GET", "/admin/quotes/{id}/print", "owner,editor"},
	{"GET", "/admin/customers", "owner,editor"},
	{"GET", "/admin/exports/customers.csv", "owner"},
	{"GET", "/admin/prices", "owner,editor"},
	{"POST", "/admin/prices", "owner,editor"},
	{"POST", "/admin/quotes/{id}/template", "owner,editor"},
	{"GET", "/admin/templates", "owner,editor"},
	{"POST", "/admin/templates", "owner,editor"},
	{"POST", "/admin/templates/{id}/delete", "owner,editor"},
	{"GET", "/admin/calendar", "owner,editor"},
	{"POST", "/admin/dates/hold", "owner,editor"},
	{"POST", "/admin/dates/close", "owner,editor"},
	{"POST", "/admin/dates/{id}/extend", "owner,editor"},
	{"POST", "/admin/dates/{id}/release", "owner,editor"},
	{"POST", "/admin/dates/{id}/reopen", "owner,editor"},
	{"POST", "/admin/queue", "owner,editor"},
	{"POST", "/admin/queue/{id}/remove", "owner,editor"},
	{"POST", "/admin/payments/{id}/refund", "owner"},
	{"POST", "/admin/cal/rotate", "owner"},
	{"GET", "/cal/{file}", "public"},
	{"GET", "/q/print", "public"},
	{"POST", "/q/accept", "public"},
	{"POST", "/q/decline", "public"},
	{"POST", "/q/ask", "public"},
	{"POST", "/q/checkout", "public"},
	{"POST", "/stripe/webhook", "public"},
	{"POST", "/coverage", "public"},
	{"GET", "/optout", "public"},
	{"POST", "/optout", "public"},
}

func TestManifestRoles(t *testing.T) {
	m := loadManifest(t)
	if !reflect.DeepEqual(m.UI.Roles, []string{"owner", "editor"}) || m.UI.Title != "Quotes" {
		t.Errorf("ui = %+v", m.UI)
	}
	if len(m.Routes) != len(routeRoles) {
		t.Fatalf("manifest has %d routes, table has %d", len(m.Routes), len(routeRoles))
	}
	for _, want := range routeRoles {
		found := false
		for _, r := range m.Routes {
			if r.Method != want.method || r.Path != want.path {
				continue
			}
			found = true
			if want.access == "public" {
				if !r.Public || len(r.Roles) != 0 {
					t.Errorf("%s %s: public = %v, roles %v, want public without roles", r.Method, r.Path, r.Public, r.Roles)
				}
				continue
			}
			if slices.Contains(r.Roles, "viewer") || r.Public {
				t.Errorf("%s %s: viewer or public access", r.Method, r.Path)
			}
			if got := strings.Join(r.Roles, ","); got != want.access && !(want.access == "owner" && got == "") {
				t.Errorf("%s %s: roles %q, want %q", r.Method, r.Path, got, want.access)
			}
		}
		if !found {
			t.Errorf("manifest lacks %s %s", want.method, want.path)
		}
	}
}

// TestManifestRoutesInContract keeps the manifest inside the closed route
// list of CONTRACT.md section 6.
func TestManifestRoutesInContract(t *testing.T) {
	contract := readFile(t, "CONTRACT.md")
	for _, r := range loadManifest(t).Routes {
		if strings.Contains(contract, "`"+r.Method+" "+r.Path+"`") {
			continue
		}
		// The contract writes `GET\|POST /admin/requests/{id}` for a shared path.
		shared := regexp.MustCompile("`[A-Z\\\\|]*" + r.Method + "[A-Z\\\\|]* " + regexp.QuoteMeta(r.Path) + "`")
		if !shared.MatchString(contract) {
			t.Errorf("%s %s is not in CONTRACT.md", r.Method, r.Path)
		}
	}
}

// TestManifestBudgets keeps the manifest inside the host's limits for routes
// and page query keys, and holds the names the dates pages need.
func TestManifestBudgets(t *testing.T) {
	var m struct {
		Routes    []json.RawMessage `json:"routes"`
		PageQuery []string          `json:"page_query"`
		PagePaths []string          `json:"page_paths"`
		Limits    struct {
			MaxInstances int `json:"max_instances"`
		} `json:"limits"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	// Worst case 8 x 256 pages x 64 KiB x 2 = 256 MiB.
	if m.Limits.MaxInstances != 8 {
		t.Errorf("max_instances = %d, want 8", m.Limits.MaxInstances)
	}
	if len(m.Routes) > 64 {
		t.Errorf("%d routes, the limit is 64", len(m.Routes))
	}
	if len(m.PageQuery) > 16 {
		t.Errorf("%d page_query keys, the limit is 16", len(m.PageQuery))
	}
	for _, k := range []string{"month", "date", "resource", "units"} {
		if !slices.Contains(m.PageQuery, k) {
			t.Errorf("page_query lacks %q", k)
		}
	}
	if !slices.Contains(m.PagePaths, "/dates") {
		t.Error("page_paths lacks /dates")
	}
}

func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	for _, k := range []string{"notify_email", "retention_open_months", "retention_accepted_years"} {
		if _, ok := m.Settings.Properties[k]; !ok {
			t.Errorf("settings_schema lacks %q", k)
		}
	}
	if len(m.Settings.Properties) != 38 {
		t.Errorf("settings_schema has %d keys, want 38", len(m.Settings.Properties))
	}
	p := m.Settings.Properties
	for k, want := range map[string]any{
		"currency": "EUR", "tax_rate_bp": 0.0, "prices_include_tax": false, "deposit_rule": "percent",
		"deposit_percent": 20.0, "deposit_fixed_minor": 0.0, "valid_days": 30.0, "quote_prefix": "Q-",
		"quote_terms": "", "cancellation_notice": "", "early_start_request": false,
		"stripe_secret_key": "", "stripe_webhook_secret": "", "early_start_text": defaultEarlyStartText, "no_match_url": "/contact",
		"review_request": true, "review_link": "",
	} {
		if got, ok := p[k]; !ok || got.Default != want {
			t.Errorf("setting %s default = %v (present %v), want %v", k, got.Default, ok, want)
		}
	}
	if p["notify_email"].Default != "" || p["retention_open_months"].Default != 12.0 || p["retention_accepted_years"].Default != 6.0 {
		t.Errorf("defaults = %v %v %v", p["notify_email"].Default, p["retention_open_months"].Default, p["retention_accepted_years"].Default)
	}
	if days, ok := p["follow_up_days"].Default.([]any); !ok || !reflect.DeepEqual(days, []any{3.0, 7.0}) {
		t.Errorf("follow_up_days default = %v", p["follow_up_days"].Default)
	}
	for k, prop := range p {
		if want := k == "stripe_secret_key" || k == "stripe_webhook_secret"; prop.WriteOnly != want {
			t.Errorf("setting %s writeOnly = %v, want %v", k, prop.WriteOnly, want)
		}
	}
	forms, ok := p["request_forms"].Default.([]any)
	if !ok || len(forms) != 3 {
		t.Fatalf("request_forms default = %v", p["request_forms"].Default)
	}
	var slugs []string
	for _, f := range forms {
		slugs = append(slugs, f.(map[string]any)["form"].(string))
	}
	if !reflect.DeepEqual(slugs, []string{"quote-request", "callback", "enquiry"}) {
		t.Errorf("default forms = %v", slugs)
	}
}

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
	if !has("on_form_submitted") {
		t.Error("no //go:wasmexport on_form_submitted")
	}
	if got := m.Limits.HookTimeouts; len(got) != 6 || got["jsonld.enrich"] != 1000 || got["render.site_graph"] != 500 || got["http_handle"] != 10000 || got["render.page"] != 5000 || got["on_cron_maintain"] != 10000 || got["on_cron_purge"] != 10000 {
		t.Errorf("hook_timeouts_ms = %v, want http_handle 10000, render.page 5000, jsonld.enrich 1000, render.site_graph 500, on_cron_maintain 10000 and on_cron_purge 10000", got)
	}
}
