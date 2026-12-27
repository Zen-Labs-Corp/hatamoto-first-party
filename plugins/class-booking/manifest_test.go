package main

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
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
	Cookies   []string `json:"cookies"`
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
			WriteOnly bool     `json:"writeOnly"`
			Default   any      `json:"default"`
			Minimum   *float64 `json:"minimum"`
			Maximum   *float64 `json:"maximum"`
			MaxLength *float64 `json:"maxLength"`
			Enum      []string `json:"enum"`
		} `json:"properties"`
	} `json:"settings_schema"`
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func loadManifest(t *testing.T) manifestFile {
	t.Helper()
	var m manifestFile
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// routeRoles is the one table of the admin routes (CONTRACT.md section 8).
// Later lanes append their rows.
var routeRoles = []struct{ method, path, access string }{
	{"GET", "/admin/status", "owner,editor"},
	{"GET", "/admin/timetable", "owner,editor"},
	{"GET", "/admin/rooms", "owner,editor"},
	{"POST", "/admin/rooms", "owner,editor"},
	{"POST", "/admin/rooms/{id}/delete", "owner,editor"},
	{"POST", "/admin/rooms/{id}/hours", "owner,editor"},
	{"GET", "/admin/rooms/grid", "owner,editor"},
	{"POST", "/admin/rooms/{id}/blocks", "owner,editor"},
	{"POST", "/admin/room-blocks/{id}/delete", "owner,editor"},
	{"POST", "/admin/rooms/{id}/book", "owner,editor"},
	{"POST", "/admin/room-bookings/{id}/move", "owner,editor"},
	{"POST", "/admin/room-bookings/{id}/cancel", "owner,editor"},
	{"POST", "/admin/room-bookings/{id}/paid", "owner,editor"},
	{"POST", "/admin/rules", "owner,editor"},
	{"POST", "/admin/rules/{id}/delete", "owner,editor"},
	{"GET", "/admin/class-rules", "owner,editor"},
	{"POST", "/admin/class-rules", "owner,editor"},
	{"POST", "/admin/sessions", "owner,editor"},
	{"GET", "/admin/sessions/{id}", "owner,editor"},
	{"POST", "/admin/sessions/{id}", "owner,editor"},
	{"POST", "/admin/sessions/{id}/cover", "owner,editor"},
	{"POST", "/admin/sessions/{id}/cancel", "owner,editor"},
	{"GET", "/admin/emails", "owner"},
	{"POST", "/admin/emails", "owner"},
	{"GET", "/admin/instructors", "owner,editor"},
	{"POST", "/admin/instructors", "owner,editor"},
	{"GET", "/admin/products", "owner"},
	{"POST", "/admin/products", "owner"},
	{"POST", "/admin/products/{id}/archive", "owner"},
	{"GET", "/admin/stripe", "owner"},
	{"GET", "/admin/today", "owner,editor"},
	{"GET", "/admin/sessions/{id}/roster", "owner,editor"},
	{"POST", "/admin/bookings/{id}/checkin", "owner,editor"},
	{"POST", "/admin/bookings/{id}/noshow", "owner,editor"},
	{"POST", "/admin/sessions/{id}/walkin", "owner,editor"},
	{"POST", "/admin/bookings/{id}/paid", "owner,editor"},
	{"POST", "/admin/bookings/{id}/cancel", "owner,editor"},
	{"GET", "/admin/customers", "owner,editor"},
	{"POST", "/admin/customers", "owner,editor"},
	{"GET", "/admin/customers/{id}", "owner,editor"},
	{"POST", "/admin/customers/{id}/purchases", "owner,editor"},
	{"POST", "/admin/customers/{id}/delete", "owner"},
	{"GET", "/admin/exports/customers.csv", "owner"},
}

// publicRouteRows are the public routes of online booking (CONTRACT.md
// section 7): no roles, every POST carries a form token and checks Origin. Pay
// appends its own.
var publicRouteRows = []struct{ method, path string }{
	{"POST", "/signin"},
	{"GET", "/s/{token}"},
	{"POST", "/verify"},
	{"POST", "/signout"},
	{"POST", "/terms/accept"},
	{"POST", "/book"},
	{"POST", "/days/hold"},
	{"POST", "/rooms/hold"},
	{"POST", "/holds/release"},
	{"POST", "/cancel"},
	{"POST", "/waitlist/join"},
	{"POST", "/waitlist/leave"},
	{"GET", "/ics/{token}"},
	{"GET", "/account/data"},
	{"POST", "/account/delete"},
	{"POST", "/account/attendees/delete"},
	{"POST", "/checkout"},
	{"POST", "/stripe/webhook"},
	{"GET", "/portal"},
	{"GET", "/register/{token}"},
	{"POST", "/register/{token}"},
}

// manifestVersion is the version plugin.json must declare; a release bumps it here too.
const manifestVersion = "0.1.11"

func TestManifest(t *testing.T) {
	m := loadManifest(t)
	if m.Name != "class-booking" || m.Version != manifestVersion {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+\.\d+)`).FindSubmatch([]byte(readFile(t, "go.mod")))
	if m.SDK != "^0.32" || got == nil || !strings.HasPrefix(string(got[1]), "0.33.") {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"access.identity", "access.read", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com"}) || !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("allowed_hosts %v, request_headers %v", m.AllowedHosts, m.RequestHeaders)
	}
	if m.UI.Title != "Class booking" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Errorf("ui = %+v", m.UI)
	}
	want2 := map[string][]string{}
	for _, r := range routeRoles {
		want2[r.method+" "+r.path] = strings.Split(r.access, ",")
	}
	for _, r := range publicRouteRows {
		want2[r.method+" "+r.path] = nil
	}
	isPublic := map[string]bool{}
	for _, r := range publicRouteRows {
		isPublic[r.method+" "+r.path] = true
	}
	contract := readFile(t, "CONTRACT.md")
	seen := map[string]bool{}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		seen[key] = true
		roles, ok := want2[key]
		if !ok {
			t.Errorf("route %s is not in routeRoles", key)
		}
		if r.Public != isPublic[key] || (!r.Public && !slices.Equal(r.Roles, roles)) || (r.Public && len(r.Roles) != 0) {
			t.Errorf("%s: public=%v roles=%v, want public=%v roles %v", key, r.Public, r.Roles, isPublic[key], roles)
		}
		if !strings.Contains(contract, "`"+key+"`") {
			t.Errorf("%s is not in CONTRACT.md", key)
		}
	}
	for key := range want2 {
		if !seen[key] {
			t.Errorf("routeRoles row %s is not in the manifest", key)
		}
	}
	var names []string
	for _, c := range m.Cron {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"maintain", "tick", "mail"}) {
		t.Errorf("cron = %v, want [maintain tick mail]", names)
	}
	// Items the contract gives to later lanes stay out of this release.
	raw := readFile(t, "plugin.json")
	for _, banned := range []string{"greeting"} {
		if strings.Contains(raw, banned) {
			t.Errorf("plugin.json mentions %q", banned)
		}
	}
}

// TestManifestSettings pins the 28 contract keys (CONTRACT.md section 9).
func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	want := map[string]any{
		"studio_name": "", "currency": "EUR", "timezone": "UTC", "booking_opens_days": 14.0,
		"cancel_window_hours": 12.0, "late_cancel_rule": "forfeit", "waitlist_cutoff_minutes": 120.0,
		"waitlist_max": 10.0, "max_attendees": 4.0, "register_link_hours_before": 2.0, "hold_minutes": 30.0, "signin_link_minutes": 30.0, "pay_at_desk": true,
		"terms_path": "/waiver", "terms_version": 1.0, "retention_months": 24.0, "signin_mode": "own",
		"label_customer": "Client", "mail_from_name": "", "signin_links_per_hour": 3.0,
		"day_strip_days": 14.0, "arrival_default": "",
		"room_cancel_window_hours": 24.0, "room_step_minutes_default": 30.0, "rooms_grid_from": "08:00", "rooms_grid_to": "20:00",
		"member_event_code": "", "checkout_business_fields": true, "checkout_promo_codes": true,
		"stripe_secret_key": "", "stripe_webhook_secret": "",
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
		if secret := k == "stripe_secret_key" || k == "stripe_webhook_secret"; p.WriteOnly != secret {
			t.Errorf("%s writeOnly = %v", k, p.WriteOnly)
		}
	}
	bounds := func(k string, lo, hi float64) {
		p := m.Settings.Properties[k]
		if p.Minimum == nil || p.Maximum == nil || *p.Minimum != lo || *p.Maximum != hi {
			t.Errorf("%s bounds = %v..%v, want %v..%v", k, p.Minimum, p.Maximum, lo, hi)
		}
	}
	if enum := m.Settings.Properties["signin_mode"].Enum; !slices.Equal(enum, []string{"own", "site"}) {
		t.Errorf("signin_mode enum = %v", enum)
	}
	bounds("room_cancel_window_hours", 0, 168)
	bounds("hold_minutes", 30, 120)
	bounds("register_link_hours_before", 1, 24)
	bounds("signin_links_per_hour", 1, 10)
	if p := m.Settings.Properties["timezone"]; p.MaxLength == nil || *p.MaxLength != 64 {
		t.Errorf("timezone maxLength = %v, want 64", p.MaxLength)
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

// TestManifestWasmExports fails when the manifest needs an export that
// exports_wasip1.go does not declare (core skips the hook silently), and when
// an export of a later lane is already there.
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
	if len(m.Routes) > 0 && !has("http_handle") {
		t.Error("routes are declared but there is no //go:wasmexport http_handle")
	}
	got := regexp.MustCompile(`(?m)^//go:wasmexport (\S+)$`).FindAllStringSubmatch(raw, -1)
	for _, f := range m.Funcs {
		if !has(guest.FuncExport(f)) {
			t.Errorf("func %q has no //go:wasmexport %s", f, guest.FuncExport(f))
		}
	}
	if len(got) != 13 {
		t.Errorf("%d exports, want 13 (entity.updated, entity.deleted, http_handle, maintain, tick, mail, render.page, jsonld.enrich, next_sessions, teaches, from_price, day_pass_price, room_from_price)", len(got))
	}
}

// Schedule, book and pay declare their paths, query keys and funcs.
func TestManifestSchedule(t *testing.T) {
	m := loadManifest(t)
	sorted := func(s []string) []string { return slices.Sorted(slices.Values(s)) }
	if got := sorted(m.PagePaths); !slices.Equal(got, []string{"/", "/account", "/book", "/day-pass", "/meeting-rooms", "/new-here", "/pricing", "/register", "/schedule", "/signin"}) {
		t.Errorf("page_paths = %v", got)
	}
	if got := sorted(m.PageQuery); !slices.Equal(got, []string{"class", "dates", "day", "e", "hold", "instructor", "length", "next", "owing", "product", "room", "session", "step", "t", "time", "week"}) {
		t.Errorf("page_query = %v", got)
	}
	if got := sorted(m.Funcs); !slices.Equal(got, []string{"day_pass_price", "from_price", "next_sessions", "room_from_price", "teaches"}) {
		t.Errorf("funcs = %v", got)
	}
	for hook, ms := range map[string]int{"render.page": 5000, "jsonld.enrich": 1000, "func_next_sessions": 1000, "func_teaches": 1000, "func_from_price": 1000, "func_day_pass_price": 1000, "func_room_from_price": 1000} {
		if got := m.Limits.HookTimeouts[hook]; got != ms {
			t.Errorf("hook timeout %s = %d, want %d", hook, got, ms)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	for _, key := range m.PageQuery {
		if !strings.Contains(contract, "| `"+key+"` |") {
			t.Errorf("CONTRACT.md has no row for page_query key %q", key)
		}
	}
	for _, path := range m.PagePaths {
		if !strings.Contains(contract, "| `"+path+"` |") {
			t.Errorf("CONTRACT.md has no row for page path %q", path)
		}
	}
}

// TestManifestBook pins what online booking declares and what it leaves to
// pay and the desk.
func TestManifestBook(t *testing.T) {
	m := loadManifest(t)
	if !slices.Equal(m.Cookies, []string{"s"}) {
		t.Errorf("cookies = %v, want [s]", m.Cookies)
	}
	for _, ms := range []string{"on_cron_tick", "on_cron_mail"} {
		if got := m.Limits.HookTimeouts[ms]; got != 10000 {
			t.Errorf("hook timeout %s = %d, want 10000", ms, got)
		}
	}
	want := []string{"access.identity", "access.read", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v", m.RequestHeaders)
	}
	for _, c := range m.Cron {
		if c.Name == "tick" && c.Every != "1m" || c.Name == "mail" && c.Every != "5m" {
			t.Errorf("cron %s every %s", c.Name, c.Every)
		}
	}
}

// TestManifestPay (ISC-A-3): what the payment lane declares and nothing else.
func TestManifestPay(t *testing.T) {
	m := loadManifest(t)
	if m.Version != manifestVersion || m.SDK != "^0.32" {
		t.Errorf("version %q sdk %q", m.Version, m.SDK)
	}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, []string{"access.identity", "access.read", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}) {
		t.Errorf("permissions = %v", perms)
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com"}) {
		t.Errorf("allowed_hosts = %v, want only api.stripe.com", m.AllowedHosts)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v", m.RequestHeaders)
	}
	raw := readFile(t, "plugin.json")
	for _, host := range []string{"checkout.stripe.com", "billing.stripe.com", "files.stripe.com"} {
		if strings.Contains(raw, host) {
			t.Errorf("plugin.json lists %s", host)
		}
	}
	routes := map[string][]string{}
	for _, r := range m.Routes {
		if r.Public {
			routes[r.Method+" "+r.Path] = nil
		} else {
			routes[r.Method+" "+r.Path] = r.Roles
		}
	}
	for key, roles := range map[string][]string{
		"GET /admin/products": {"owner"}, "POST /admin/products": {"owner"}, "POST /admin/products/{id}/archive": {"owner"}, "GET /admin/stripe": {"owner"},
		"POST /admin/sessions/{id}/cancel": {"owner", "editor"},
		"POST /checkout":                   nil, "GET /portal": nil, "POST /stripe/webhook": nil,
	} {
		got, ok := routes[key]
		if !ok || !slices.Equal(got, roles) {
			t.Errorf("route %s: present %v, roles %v, want %v", key, ok, got, roles)
		}
	}
	for _, path := range []string{"/pricing", "/new-here"} {
		if !slices.Contains(m.PagePaths, path) {
			t.Errorf("page_paths lacks %s", path)
		}
	}
	if !slices.Contains(m.PageQuery, "product") || !slices.Contains(m.PageQuery, "step") || !slices.Contains(m.PageQuery, "owing") {
		t.Errorf("page_query = %v", m.PageQuery)
	}
	if !strings.Contains(raw, `"from_price"`) {
		t.Error("the from_price function is not declared")
	}
}

// TestManifestDesk: every desk route is non-public with the roles of
// deskRoutes, and the desk lane adds no permission.
func TestManifestDesk(t *testing.T) {
	m := loadManifest(t)
	if m.Version != manifestVersion {
		t.Errorf("version %q", m.Version)
	}
	roles := map[string][]string{}
	for _, r := range m.Routes {
		if !r.Public {
			roles[r.Method+" "+r.Path] = r.Roles
		}
	}
	for _, d := range deskRoutes {
		want := []string{"owner", "editor"}
		if d.ownerOnly {
			want = []string{"owner"}
		}
		if got, ok := roles[d.method+" "+d.pattern]; !ok || !slices.Equal(got, want) {
			t.Errorf("desk route %s %s: present %v, roles %v, want %v", d.method, d.pattern, ok, got, want)
		}
	}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, []string{"access.identity", "access.read", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}) {
		t.Errorf("permissions = %v", perms)
	}
}
