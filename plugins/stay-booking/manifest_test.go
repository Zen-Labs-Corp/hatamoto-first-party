package main

import (
	"encoding/json"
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
	PageQuery []string `json:"page_query"`
	Funcs     []string `json:"funcs"`
	Cron      []struct {
		Name  string `json:"name"`
		Every string `json:"every"`
	} `json:"cron"`
	Limits struct {
		MemoryPages  int            `json:"memory_pages"`
		MaxInstances int            `json:"max_instances"`
		HookTimeouts map[string]int `json:"hook_timeouts_ms"`
	} `json:"limits"`
	Settings struct {
		Properties map[string]struct {
			WriteOnly bool `json:"writeOnly"`
			Default   any  `json:"default"`
			Minimum   any  `json:"minimum"`
			Maximum   any  `json:"maximum"`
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

func TestManifest(t *testing.T) {
	m := loadManifest(t)
	if m.Name != "stay-booking" || m.Version != "0.3.0" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+\.\d+)`).FindSubmatch(mod)
	if m.SDK != "^0.30" || got == nil || !strings.HasPrefix(string(got[1]), "0.30.") {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"data.seal", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	// Contract section 3: Stripe plus the five channel hosts.
	if wantHosts := []string{"api.stripe.com", "*.booking.com", "*.airbnb.com", "*.expedia.com", "*.vrbo.com", "calendar.google.com", "outlook.office365.com", "*.icloud.com"}; !slices.Equal(m.AllowedHosts, wantHosts) {
		t.Errorf("allowed_hosts = %v, want %v", m.AllowedHosts, wantHosts)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v, want only stripe-signature", m.RequestHeaders)
	}
	if slices.Contains(m.Permissions, "site.scripts") {
		t.Error("site.scripts must not be requested")
	}
	if n := len(m.Description); n < 20 || n > 160 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description length %d or forbidden character", n)
	}
	// The public routes are the booking flow's rows of contract section 7.
	allowed := map[string]bool{"POST /book/hold": true, "POST /book/details": true, "POST /book/pay": true,
		"POST /stripe/webhook": true, "POST /my-booking/cancel": true, "POST /my-booking/pay-balance": true, "GET /ics/{token}": true,
		"GET /ical/{room_type}": true, "POST /checkin/step": true, "POST /checkin/sign": true, "GET /qr/{token}": true}
	for _, r := range m.Routes {
		if r.Public && !allowed[r.Method+" "+r.Path] {
			t.Errorf("route %s %s is public", r.Method, r.Path)
		}
	}
}

// A hold's fresh read pins one plugin instance for up to 2 s and at most two
// run at once per site; eight instances leave six for pages and quick holds.
func TestManifestMaxInstances(t *testing.T) {
	m := loadManifest(t)
	if m.Limits.MaxInstances != 8 {
		t.Errorf("max_instances = %d, want 8", m.Limits.MaxInstances)
	}
	if m.Version != "0.3.0" {
		t.Errorf("version = %q, the release bumps it", m.Version)
	}
}

// TestManifestSettings pins the scaffold-inventory keys of the hotel contract
// and their defaults.
func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	want := map[string]any{
		"hotel_name": "", "currency": "EUR", "checkin_from": "15:00", "checkout_by": "11:00",
		"tax_percent": 0.0, "prices_include_tax": true, "city_tax_cents": 0.0,
		"city_tax_max_nights": 7.0, "city_tax_collect": "hotel", "child_free_under_age": 4.0,
		"hold_minutes": 30.0, "retention_booking_days": 1095.0, "allow_pay_at_hotel": false,
		"max_unpaid_holds": 0.0, "max_pay_at_hotel_per_email": 3.0, "max_stay_nights": 0.0,
		"guide_days_before": 7.0,
		"stripe_secret_key": "", "stripe_webhook_secret": "",
		"contact_email": "", "phone": "", "address": "", "timezone": "UTC",
		"checkin_preset": "off", "checkin_days_before": 3.0, "retention_id_days": 30.0,
		"arrival_notes": "", "de_foreign_only": true,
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
	for k := range m.Settings.Properties {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected setting %q", k)
		}
	}
	if g := m.Settings.Properties["guide_days_before"]; g.Minimum != 0.0 || g.Maximum != 30.0 {
		t.Errorf("guide_days_before range = %v..%v, want 0..30", g.Minimum, g.Maximum)
	}
	for _, k := range []string{"stripe_secret_key", "stripe_webhook_secret"} {
		if !m.Settings.Properties[k].WriteOnly {
			t.Errorf("%s is not writeOnly", k)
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

// routeRoles is the one table of every route with its access (contract
// sections 7 and 8). access is "public", "owner,editor", or "owner": the
// owner-only routes carry no roles key and are not public. Check the manifest
// by hand with:
//
//	jq -r '.routes[] | [.method, .path, (.public // false), (.roles | tostring)] | @tsv' plugins/stay-booking/plugin.json
//
// Later parts append their rows here.
var routeRoles = []struct{ method, path, access string }{
	{"GET", "/admin/status", "owner,editor"},
	{"GET", "/admin/checkin", "owner,editor"},
	{"GET", "/admin/checkin/{id}", "owner,editor"},
	{"POST", "/admin/checkin/{id}/reveal", "owner,editor"},
	{"GET", "/admin/me", "owner,editor"},
	{"GET", "/admin/today", "owner,editor"},
	{"POST", "/admin/bookings/{id}/arrived", "owner,editor"},
	{"POST", "/admin/bookings/{id}/departed", "owner,editor"},
	{"GET", "/admin/calendar", "owner,editor"},
	{"GET", "/admin/bookings", "owner,editor"},
	{"POST", "/admin/bookings", "owner,editor"},
	{"GET", "/admin/bookings/{id}", "owner,editor"},
	{"POST", "/admin/blocks", "owner,editor"},
	{"POST", "/admin/blocks/{id}/delete", "owner,editor"},
	{"POST", "/admin/bookings/{id}/notes", "owner,editor"},
	{"POST", "/admin/bookings/{id}/move", "owner,editor"},
	{"POST", "/admin/bookings/{id}/refund", "owner"},
	{"GET", "/admin/exports/bookings.csv", "owner"},
	{"GET", "/admin/exports/checkin.csv", "owner"},
	{"GET", "/admin/emails", "owner"},
	{"POST", "/admin/emails", "owner"},
	{"GET", "/admin/rates", "owner"},
	{"POST", "/admin/rates", "owner"},
	{"GET", "/admin/extras", "owner"},
	{"POST", "/admin/extras", "owner"},
	{"GET", "/admin/channels", "owner"},
	{"POST", "/admin/channels", "owner"},
	{"GET", "/admin/stayinfo/{room_type}", "owner"},
	{"POST", "/admin/stayinfo/{room_type}", "owner"},
	{"GET", "/ical/{room_type}", "public"},
	{"POST", "/book/hold", "public"},
	{"POST", "/book/details", "public"},
	{"POST", "/book/pay", "public"},
	{"POST", "/stripe/webhook", "public"},
	{"POST", "/my-booking/cancel", "public"},
	{"POST", "/my-booking/pay-balance", "public"},
	{"GET", "/ics/{token}", "public"},
	{"POST", "/checkin/step", "public"},
	{"POST", "/checkin/sign", "public"},
	{"GET", "/qr/{token}", "public"},
}

// TestManifestRoles pins the admin page and every route's access to the table.
func TestManifestRoles(t *testing.T) {
	m := loadManifest(t)
	both := []string{"owner", "editor"}
	if m.UI.Title != "Stay booking" || !slices.Equal(m.UI.Roles, both) {
		t.Errorf("ui = %+v", m.UI)
	}
	want := map[string]string{}
	for _, r := range routeRoles {
		want[r.method+" "+r.path] = r.access
	}
	if len(want) != len(routeRoles) {
		t.Fatal("routeRoles has a duplicate row")
	}
	contract := readFile(t, "CONTRACT.md")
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
		case "public":
			if !r.Public || r.Roles != nil {
				t.Errorf("%s: public=%v roles=%v, want public and no roles", key, r.Public, r.Roles)
			}
		case "owner,editor":
			if r.Public || !slices.Equal(r.Roles, both) {
				t.Errorf("%s: public=%v roles=%v, want roles [owner editor]", key, r.Public, r.Roles)
			}
		case "owner":
			if r.Public || r.Roles != nil {
				t.Errorf("%s: public=%v roles=%v, owner-only means no roles key", key, r.Public, r.Roles)
			}
		default:
			t.Errorf("%s: unknown access %q", key, access)
		}
	}
	for _, r := range routeRoles {
		if !seen[r.method+" "+r.path] {
			t.Errorf("routeRoles row %s %s is not in the manifest", r.method, r.path)
		}
		if !strings.Contains(contract, r.path) {
			t.Errorf("%s is not in CONTRACT.md", r.path)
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
// of them reaches the body (an export token, an import address, a Stripe id, a
// booking secret or pay code, a settings secret).
func TestEditorRoutesLeakNothing(t *testing.T) {
	secrets := []string{"SECRETTOKENHASH", "admin.booking.com/x?t=SECRET", "cs_test_x", "pi_test_x", "re_test_x",
		"BOOKINGSECRETVALUE", "PAYCODEVALUE", "sk_test_SECRETSECRET", "whsec_SECRETSECRET"}
	laced := `"ical_token_sha256":"SECRETTOKENHASH","url":"https://admin.booking.com/x?t=SECRET","session_id":"cs_test_x","payment_intent":"pi_test_x","refund_id":"re_test_x","secret":"BOOKINGSECRETVALUE","pay_code":"PAYCODEVALUE"`
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR","stripe_secret_key":"sk_test_SECRETSECRET","stripe_webhook_secret":"whsec_SECRETSECRET"}`
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "'live_holds'"):
			// The shipped statement selects three counts and nothing else.
			return `{"room_types":1,"units":1,"live_holds":0}`, nil
		case strings.Contains(c.sql, "'rate_plans'"):
			return `{"room_types":[{"id":"r","name":"R","active":true,"units":[],` + laced + `}],"rate_plans":[{"id":1,"code":"c","name":"P","payment_mode":"full","active":true,` + laced + `}]}`, nil
		}
		return `{` + laced + `}`, nil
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

func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Limits", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
	for _, want := range []string{"Tax rounding rule", "Season rule", "1095"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not mention %q", want)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	m := loadManifest(t)
	_, after, ok := strings.Cut(readFile(t, "README.md"), "## Permissions")
	if !ok {
		t.Fatal("README has no Permissions section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	for _, p := range m.Permissions {
		if !strings.Contains(section, "- `"+p+"`") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
}

// CONTRACT.md is the shared contract: it names everything this plugin ships.
func TestContractCopy(t *testing.T) {
	c := readFile(t, "CONTRACT.md")
	m := loadManifest(t)
	want := []string{"## 16. Renamed", "## 17.", "001_inventory.sql", "002_rates.sql", `"rate_code"`, "`GET /admin/status`"}
	for _, p := range m.Permissions {
		want = append(want, "`"+p+"`")
	}
	for k := range m.Settings.Properties {
		want = append(want, "`"+k+"`")
	}
	for _, cr := range m.Cron {
		want = append(want, "`"+cr.Name+"`")
	}
	for _, w := range want {
		if !strings.Contains(c, w) {
			t.Errorf("CONTRACT.md lacks %s", w)
		}
	}
	for _, bad := range []string{".pi/", "stay-checkin.md", "stay-admin-ical.md", "check-contract.sh", "brief", "prompt.md", "lane", "plugin-seal"} {
		if strings.Contains(c, bad) {
			t.Errorf("CONTRACT.md mentions %s", bad)
		}
	}
}

// TestManifestPagePaths pins the contract's seven page paths (section 5) and
// nine page_query keys (section 6), and the render.page timeout.
func TestManifestPagePaths(t *testing.T) {
	m := loadManifest(t)
	paths := []string{"/book", "/book/details", "/book/confirmed", "/my-booking", "/my-stay", "/check-in", "/check-in/done"}
	if !slices.Equal(slices.Sorted(slices.Values(m.PagePaths)), slices.Sorted(slices.Values(paths))) {
		t.Errorf("page_paths = %v", m.PagePaths)
	}
	keys := []string{"checkin", "checkout", "adults", "children", "room", "rate", "t", "step", "guest"}
	if !slices.Equal(slices.Sorted(slices.Values(m.PageQuery)), slices.Sorted(slices.Values(keys))) {
		t.Errorf("page_query = %v", m.PageQuery)
	}
	if got := m.Limits.HookTimeouts["render.page"]; got != 5000 {
		t.Errorf("render.page timeout = %d", got)
	}
}

// TestFlowManifest pins what the booking flow adds to the manifest, as the
// contract (sections 5 to 7, 10, 12 and 19) names it.
func TestFlowManifest(t *testing.T) {
	m := loadManifest(t)
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms,
		[]string{"data.seal", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}) {
		t.Errorf("permissions = %v", perms)
	}
	for _, p := range m.Permissions {
		if p == "site.scripts" || strings.HasPrefix(p, "builder.") {
			t.Errorf("permission %s is not for this plugin", p)
		}
	}
	if !slices.Contains(m.AllowedHosts, "api.stripe.com") || !slices.Contains(m.RequestHeaders, "stripe-signature") {
		t.Errorf("allowed_hosts %v request_headers %v", m.AllowedHosts, m.RequestHeaders)
	}
	if want := []string{"/book", "/book/details", "/book/confirmed", "/my-booking", "/my-stay", "/check-in", "/check-in/done"}; !slices.Equal(m.PagePaths, want) {
		t.Errorf("page_paths = %v, want %v", m.PagePaths, want)
	}
	want := []string{"checkin", "checkout", "adults", "children", "room", "rate", "t", "step", "guest"}
	if got := slices.Sorted(slices.Values(m.PageQuery)); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Errorf("page_query = %v, want %v", m.PageQuery, want)
	}
	var public []string
	for _, r := range m.Routes {
		if r.Public {
			public = append(public, r.Method+" "+r.Path)
		}
	}
	wantRoutes := []string{"GET /ical/{room_type}", "GET /ics/{token}", "GET /qr/{token}", "POST /book/details", "POST /book/hold", "POST /book/pay", "POST /checkin/sign", "POST /checkin/step", "POST /my-booking/cancel", "POST /my-booking/pay-balance", "POST /stripe/webhook"}
	if slices.Sort(public); !slices.Equal(public, wantRoutes) {
		t.Errorf("public routes = %v, want %v", public, wantRoutes)
	}
	every := map[string]string{}
	for _, c := range m.Cron {
		every[c.Name] = c.Every
	}
	if len(every) != 3 || every["mail"] != "5m" || every["maintain"] != "1h" || every["ical"] != "15m" {
		t.Errorf("cron = %v", every)
	}
	if !slices.Equal(m.Funcs, []string{"search_date", "from_price"}) {
		t.Errorf("funcs = %v", m.Funcs)
	}
	for _, k := range []string{"contact_email", "phone", "address", "timezone"} {
		if _, ok := m.Settings.Properties[k]; !ok {
			t.Errorf("settings_schema lacks %q", k)
		}
	}
	for _, k := range []string{"child_free_age", "keep_bookings_years", "pay_at_hotel", "city_tax_at_hotel"} {
		if _, ok := m.Settings.Properties[k]; ok {
			t.Errorf("settings_schema has the renamed key %q", k)
		}
	}
	// The version of the current release. After each release
	// the PR that bumps it must change it here and in TestManifest.
	if m.Version != "0.3.0" {
		t.Errorf("version = %q", m.Version)
	}
	// Every func and every filter or action hook has its wasm export.
	raw := readFile(t, "exports_wasip1.go")
	has := func(name string) bool {
		return regexp.MustCompile(`(?m)^//go:wasmexport ` + regexp.QuoteMeta(name) + `$`).MatchString(raw)
	}
	for _, f := range m.Funcs {
		if !has("func_" + f) {
			t.Errorf("func %s has no export", f)
		}
	}
	for hook := range m.Limits.HookTimeouts {
		name := hook
		if strings.Contains(hook, ".") {
			prefix := "on_"
			if slices.Contains(sdk.FilterNames, hook) {
				prefix = "filter_"
			}
			name = prefix + strings.ReplaceAll(hook, ".", "_")
		}
		if !has(name) {
			t.Errorf("hook %s has no export %s", hook, name)
		}
	}
	if !has("filter_jsonld_enrich") || !has("filter_render_page") {
		t.Error("the page and structured-data filters are not exported")
	}
}

func TestICalHostsMatchManifest(t *testing.T) {
	m := loadManifest(t)
	var want []string
	for _, h := range m.AllowedHosts {
		if h != "api.stripe.com" {
			want = append(want, h)
		}
	}
	if !slices.Equal(icalHosts, want) {
		t.Errorf("icalHosts = %v, manifest channel hosts = %v", icalHosts, want)
	}
	if m.Limits.HookTimeouts["on_cron_ical"] != 10000 {
		t.Errorf("on_cron_ical timeout = %d", m.Limits.HookTimeouts["on_cron_ical"])
	}
}

func TestManifestRoomHookTimeouts(t *testing.T) {
	m := loadManifest(t)
	for _, hook := range []string{"entity.created", "entity.published"} {
		if got := m.Limits.HookTimeouts[hook]; got != 5000 {
			t.Errorf("%s timeout = %d", hook, got)
		}
	}
}

// A long-lived instance that served large webhook bodies and bursts of holds
// ran out of its 16 MiB; 32 MiB leaves room.
func TestManifestMemoryPages(t *testing.T) {
	if m := loadManifest(t); m.Limits.MemoryPages != 512 {
		t.Errorf("memory_pages = %d, want 512", m.Limits.MemoryPages)
	}
}
