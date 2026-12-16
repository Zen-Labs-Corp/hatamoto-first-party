package main

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const description = "Table and experience booking with deposits or card guarantees, private-space enquiries, gift cards and menus with diet tags, paid through your own Stripe."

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
	Funcs          []string `json:"funcs"`
	BuilderSources []struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"builder_sources"`
	Cron []struct {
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

func TestManifest(t *testing.T) {
	m := loadManifest(t)
	if m.Name != "table-booking" || m.Version != "0.1.0" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+\.\d+)`).FindStringSubmatch(readFile(t, "go.mod"))
	if m.SDK != "^0.30" || got == nil || !strings.HasPrefix(got[1], "0.30.") {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"builder.data", "data.seal", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com"}) {
		t.Errorf("allowed_hosts = %v, want only api.stripe.com", m.AllowedHosts)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v, want only stripe-signature", m.RequestHeaders)
	}
	if m.Description != description {
		t.Errorf("description = %q", m.Description)
	}
	if n := len(m.Description); n < 20 || n > 160 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description length %d or forbidden character", n)
	}
}

// TestManifestEngine pins what the engine declares: the ten page paths of the
// contract (C4; the engine serves the first four, the filter returns the
// others unchanged), the query keys and the render.page timeout.
func TestManifestEngine(t *testing.T) {
	var raw struct {
		PagePaths []string `json:"page_paths"`
		PageQuery []string `json:"page_query"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &raw); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		"/reserve", "/reserve/details", "/reserve/confirmed", "/my-reservation", "/enquire", "/enquire/sent",
		"/gift-cards", "/gift-cards/thanks", "/gift-cards/balance", "/gift-card",
	}
	if !slices.Equal(raw.PagePaths, paths) {
		t.Errorf("page_paths = %v, want %v", raw.PagePaths, paths)
	}
	query := []string{"date", "party", "time", "service", "area", "exp", "space", "t", "code", "step"}
	if !slices.Equal(raw.PageQuery, query) {
		t.Errorf("page_query = %v, want %v", raw.PageQuery, query)
	}
	if got := loadManifest(t).Limits.HookTimeouts["render.page"]; got != 5000 {
		t.Errorf("render.page timeout = %d, want 5000", got)
	}
}

func TestManifestUI(t *testing.T) {
	m := loadManifest(t)
	if m.UI.Title != "Table booking" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Errorf("ui = %+v", m.UI)
	}
}

// TestManifestRoutes pins the routes: setup and menus are staff only, the six
// engine routes are public and have no roles.
func TestManifestRoutes(t *testing.T) {
	m := loadManifest(t)
	want := []string{
		"GET /admin/status",
		"GET /admin/setup/{kind}",
		"POST /admin/setup/{kind}",
		"POST /admin/setup/{kind}/{id}/delete",
		"GET /admin/menus",
		"GET /slots",
		"POST /book/hold",
		"POST /book/details",
		"POST /my-booking/cancel",
		"POST /my-booking/change",
		"GET /ics/{token}",
		"POST /book/pay",
		"POST /stripe/webhook",
		"GET /admin/bookings",
		"POST /admin/bookings/{id}/no-show",
		"POST /admin/bookings/{id}/refund",
		"POST /enquire",
		"GET /admin/enquiries",
		"POST /admin/enquiries/{id}/reply",
		"POST /admin/enquiries/{id}/deposit",
		"POST /admin/enquiries/{id}/status",
		"POST /gift-cards/buy",
		"POST /gift-cards/balance",
		"GET /admin/giftcards",
		"POST /admin/giftcards/check",
		"POST /admin/giftcards/redeem",
		"POST /admin/giftcards",
		"POST /admin/giftcards/{id}/adjust",
		"POST /admin/giftcards/{id}/void",
		"GET /admin/desk",
		"POST /admin/desk/bookings",
		"POST /admin/bookings/{id}/seated",
		"POST /admin/bookings/{id}/left",
		"POST /admin/bookings/{id}/note",
		"POST /admin/blocks",
		"POST /admin/blocks/{id}/delete",
		"GET /admin/guests",
		"GET /admin/guests/{id}",
		"POST /admin/guests/{id}/note",
		"GET /admin/exports/bookings.csv",
	}
	ownerOnly := map[string]bool{
		"POST /admin/bookings/{id}/refund":  true,
		"POST /admin/giftcards":             true,
		"POST /admin/giftcards/{id}/adjust": true,
		"POST /admin/giftcards/{id}/void":   true,
		"GET /admin/exports/bookings.csv":   true,
	}
	var got []string
	for _, r := range m.Routes {
		got = append(got, r.Method+" "+r.Path)
		if ownerOnly[r.Method+" "+r.Path] {
			if r.Public || len(r.Roles) != 0 {
				t.Errorf("%s %s: public=%v roles=%v, want no roles (owner only)", r.Method, r.Path, r.Public, r.Roles)
			}
		} else if strings.HasPrefix(r.Path, "/admin/") {
			if r.Public || !slices.Equal(r.Roles, []string{"owner", "editor"}) {
				t.Errorf("%s %s: public=%v roles=%v, want roles [owner editor]", r.Method, r.Path, r.Public, r.Roles)
			}
		} else if !r.Public || len(r.Roles) != 0 {
			t.Errorf("%s %s: public=%v roles=%v, want public without roles", r.Method, r.Path, r.Public, r.Roles)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("routes = %v, want %v", got, want)
	}
}

// TestManifestPaymentsBudget keeps the payments routes inside the contract budget.
func TestManifestPaymentsBudget(t *testing.T) {
	m := loadManifest(t)
	payments := map[string]bool{
		"POST /book/pay": true, "POST /stripe/webhook": true, "GET /admin/bookings": true,
		"POST /admin/bookings/{id}/no-show": true, "POST /admin/bookings/{id}/refund": true,
	}
	n := 0
	for _, r := range m.Routes {
		if payments[r.Method+" "+r.Path] {
			n++
		}
	}
	if n != 5 || n > 6 {
		t.Errorf("payments routes = %d, want 5 (budget 6)", n)
	}
	if len(m.Routes) != 40 || len(m.Routes) > 64 {
		t.Errorf("routes = %d, want 40 (max 64)", len(m.Routes))
	}
}

// TestManifestSpacesBudget keeps the spaces routes inside the contract budget.
func TestManifestSpacesBudget(t *testing.T) {
	m := loadManifest(t)
	spaces := map[string]bool{
		"POST /enquire": true, "GET /admin/enquiries": true, "POST /admin/enquiries/{id}/reply": true,
		"POST /admin/enquiries/{id}/deposit": true, "POST /admin/enquiries/{id}/status": true,
	}
	n := 0
	for _, r := range m.Routes {
		if spaces[r.Method+" "+r.Path] {
			n++
		}
	}
	if n != 5 || n > 6 {
		t.Errorf("spaces routes = %d, want 5 (budget 6)", n)
	}
	if len(m.Routes) != 40 || len(m.Routes) > 64 {
		t.Errorf("routes = %d, want 40 (max 64)", len(m.Routes))
	}
}

// TestManifestGiftBudget keeps the gift card routes inside the contract budget.
func TestManifestGiftBudget(t *testing.T) {
	m := loadManifest(t)
	gifts := map[string]bool{
		"POST /gift-cards/buy": true, "POST /gift-cards/balance": true, "GET /admin/giftcards": true,
		"POST /admin/giftcards/check": true, "POST /admin/giftcards/redeem": true, "POST /admin/giftcards": true,
		"POST /admin/giftcards/{id}/adjust": true, "POST /admin/giftcards/{id}/void": true,
	}
	n := 0
	for _, r := range m.Routes {
		if gifts[r.Method+" "+r.Path] {
			n++
		}
	}
	if n != 8 || n > 8 {
		t.Errorf("gift routes = %d, want 8 (budget 8)", n)
	}
	if len(m.Routes) != 40 || len(m.Routes) > 64 {
		t.Errorf("routes = %d, want 40 (max 64)", len(m.Routes))
	}
}

// TestManifestDeskBudget keeps the desk routes inside the contract budget.
func TestManifestDeskBudget(t *testing.T) {
	m := loadManifest(t)
	desk := map[string]bool{
		"GET /admin/desk": true, "POST /admin/desk/bookings": true, "POST /admin/bookings/{id}/seated": true,
		"POST /admin/bookings/{id}/left": true, "POST /admin/bookings/{id}/note": true, "POST /admin/blocks": true,
		"POST /admin/blocks/{id}/delete": true, "GET /admin/guests": true, "GET /admin/guests/{id}": true,
		"POST /admin/guests/{id}/note": true, "GET /admin/exports/bookings.csv": true,
	}
	n := 0
	for _, r := range m.Routes {
		if desk[r.Method+" "+r.Path] {
			n++
		}
	}
	if n != 11 || n > 14 {
		t.Errorf("desk routes = %d, want 11 (budget 14)", n)
	}
	if len(m.Routes) != 40 || len(m.Routes) > 64 {
		t.Errorf("routes = %d, want 40 (max 64)", len(m.Routes))
	}
}

func TestManifestCron(t *testing.T) {
	m := loadManifest(t)
	got := map[string]string{}
	for _, c := range m.Cron {
		got[c.Name] = c.Every
	}
	if len(m.Cron) != 2 || got["maintain"] != "1h" || got["mail"] != "5m" {
		t.Errorf("cron = %+v, want maintain 1h and mail 5m", m.Cron)
	}
}

func TestManifestHookTimeouts(t *testing.T) {
	m := loadManifest(t)
	got := slices.Sorted(maps.Keys(m.Limits.HookTimeouts))
	want := []string{
		"builder.data", "func_experience", "func_experience_cards", "func_menu", "func_menu_allergen", "func_menu_board", "func_menu_item", "func_menu_section", "func_space", "func_space_cards",
		"http_handle", "jsonld.enrich", "on_cron_mail", "on_cron_maintain", "render.page",
	}
	if !slices.Equal(got, want) {
		t.Errorf("hook_timeouts_ms keys = %v, want %v", got, want)
	}
}

// TestManifestSettings pins every settings key of the contract and its default.
func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	want := map[string]any{
		"venue_name": "", "currency": "EUR", "timezone": "UTC", "contact_email": "", "phone": "",
		"address": "", "booking_window_days": 60.0, "cutoff_minutes": 120.0, "party_max_online": 8.0,
		"hold_minutes": 10.0, "walkin_default_pct": 0.0, "allergen_list": "eu14", "allergen_notice": "",
		"allergen_checked_on": "", "cancel_window_hours": 24.0, "reminder_hours_before": 24.0,
		"giftcard_validity_months": 60.0, "giftcard_presets": "25,50,100", "giftcard_prefix": "GC",
		"giftcard_terms": "", "retention_booking_months": 24.0, "retention_diet_days": 30.0,
		"retention_enquiry_months": 24.0, "retention_giftcard_years": 6.0, "max_unpaid_holds": 0.0,
		"allow_promotion_codes": false,
		"stripe_secret_key":     "", "stripe_webhook_secret": "",
	}
	if len(want) != 28 {
		t.Fatalf("the table holds %d keys, want 26 settings and 2 secrets", len(want))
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
		secret := k == "stripe_secret_key" || k == "stripe_webhook_secret"
		if p.WriteOnly != secret {
			t.Errorf("%s writeOnly = %v, want %v", k, p.WriteOnly, secret)
		}
	}
}

// TestManifestWasmExports fails when the manifest needs an export that
// exports_wasip1.go does not declare: core then skips the hook silently.
func TestManifestWasmExports(t *testing.T) {
	m := loadManifest(t)
	src := readFile(t, "exports_wasip1.go")
	has := func(name string) bool {
		return regexp.MustCompile(`(?m)^//go:wasmexport ` + regexp.QuoteMeta(name) + `$`).MatchString(src)
	}
	for _, c := range m.Cron {
		if name := "on_cron_" + c.Name; !has(name) {
			t.Errorf("cron job %q has no //go:wasmexport %s", c.Name, name)
		}
	}
	for hook := range m.Limits.HookTimeouts {
		name := hook
		if strings.Contains(hook, ".") {
			name = "filter_" + strings.ReplaceAll(hook, ".", "_")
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

// TestManifestMenus pins the menus part (five template funcs, one builder
// source) the two space funcs and the two experience funcs after them.
func TestManifestMenus(t *testing.T) {
	m := loadManifest(t)
	want := []string{"menu_board", "menu", "menu_section", "menu_item", "menu_allergen", "space_cards", "space", "experience_cards", "experience"}
	if !slices.Equal(m.Funcs, want) {
		t.Errorf("funcs = %v, want %v", m.Funcs, want)
	}
	if len(m.BuilderSources) != 1 || m.BuilderSources[0].Name != "menu_items" || m.BuilderSources[0].Kind != "items" {
		t.Errorf("builder_sources = %+v, want one items source menu_items", m.BuilderSources)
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

// TestContractLinesHintOnArray pins the "lines" widget hint to the includes
// array itself. On the items it is ignored and the field renders as tags.
func TestContractLinesHintOnArray(t *testing.T) {
	for _, slug := range []string{"experience", "space"} {
		var ct struct {
			Schema struct {
				Properties map[string]struct {
					Hint  string `json:"x-hm-field"`
					Items struct {
						Hint string `json:"x-hm-field"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"schema"`
		}
		if err := json.Unmarshal([]byte(readFile(t, "contract/"+slug+".json")), &ct); err != nil {
			t.Fatal(err)
		}
		inc := ct.Schema.Properties["includes"]
		if inc.Hint != "lines" || inc.Items.Hint != "" {
			t.Errorf("%s includes: array hint %q, items hint %q, want lines on the array only", slug, inc.Hint, inc.Items.Hint)
		}
	}
}
