package main

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const wantDescription = "Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds."

func loadManifest(t *testing.T, path string) sdk.Manifest {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m sdk.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestManifestValidAndCompatible(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	if ok, err := sdk.Satisfies("0.35.0", m.SDK); !ok || err != nil {
		t.Fatalf("Satisfies(0.35.0, %q) = %v, %v", m.SDK, ok, err)
	}
	if m.Name != "cart" || m.SDK != "^0.35" || m.Version != "0.4.1" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
	if m.Description != wantDescription || len(m.Description) > 200 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Fatalf("description %q", m.Description)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^(require\s+|\s+)hatamoto\.dev/sdk v0\.36\.\d+$`).Match(mod) {
		t.Fatal("go.mod must require hatamoto.dev/sdk v0.36.x")
	}
}

// The plugin never declares entity_schema: it would force entities.write.own.
func TestNoEntitySchema(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	if m.EntitySchema != "" || len(m.EntityFields) != 0 {
		t.Fatal("cart must not declare entity_schema or entity_fields")
	}
}

// A packaged schemas/product.json would be installed as a content type and
// clash with the kit-owned product type.
func TestNoShippedSchemas(t *testing.T) {
	if _, err := os.Stat("schemas"); !os.IsNotExist(err) {
		t.Fatalf("schemas/ must not exist (err %v)", err)
	}
}

func TestManifestDiscovery(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	eq := func(what string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	eq("permissions", m.Permissions, []string{"entities.read", "terms.read", "db", "settings", "log", "http.fetch", "mail.send", "builder.data", "media.read", "media.private", "access.read", "access.identity"})
	eq("allowed_hosts", m.AllowedHosts, []string{"api.stripe.com", "checkout.stripe.com"})
	eq("redirect_hosts", m.RedirectHosts, []string{"checkout.stripe.com"})
	eq("cookies", m.Cookies, []string{"cart", "msg"})
	eq("request_headers", m.RequestHeaders, []string{"stripe-signature", "sec-fetch-site"})
	eq("page_paths", m.PagePaths, []string{"/cart", "/checkout", "/order", "/orders", "/collections", "/gift-card", "/unsubscribe", "/alert", "/account"})
	eq("page_path_prefixes", m.PagePathPrefixes, []string{"/products/", "/collections/"})
	eq("page_query", m.PageQuery, []string{"t", "step", "new", "w", "sent", "c", "min", "max", "avail", "opt", "sort", "page", "code"})
	eq("funcs", m.Funcs, []string{"availability"})
	var params []string
	if len(m.BuilderSources) == 1 {
		for _, prm := range m.BuilderSources[0].Params {
			params = append(params, prm.Name)
		}
	}
	if len(m.BuilderSources) != 1 || m.BuilderSources[0].Name != "products" ||
		!slices.Equal(params, []string{"category", "ids", "collection", "related_to", "sort"}) ||
		len(m.BuilderSources[0].Params[4].Options) != 5 {
		t.Errorf("builder_sources = %+v", m.BuilderSources)
	}
	if want := (&sdk.AdminUI{Title: "Shop", Roles: []string{"owner", "editor"}}); !reflect.DeepEqual(m.UI, want) {
		t.Errorf("ui = %+v, want %+v", m.UI, want)
	}
	if len(m.Routes) != 64 {
		t.Fatalf("routes = %v", m.Routes)
	}
	for i, p := range []string{"/add", "/update", "/remove", "/note", "/checkout", "/pay", "/stripe/webhook", "/withdraw"} {
		if r := m.Routes[i]; r.Method != "POST" || r.Path != p || !r.Public {
			t.Errorf("route %d = %+v, want public POST %s", i, r, p)
		}
	}
	if r := m.Routes[8]; r.Method != "GET" || r.Path != "/feed.xml" || !r.Public {
		t.Errorf("route 8 = %+v, want public GET /feed.xml", r)
	}
	admin := []struct {
		method, path string
		owner        bool
	}{
		{"GET", "/admin/orders", false}, {"GET", "/admin/orders/{id}", false},
		{"POST", "/admin/orders/{id}/ship", false}, {"POST", "/admin/orders/{id}/ready", false},
		{"POST", "/admin/orders/{id}/collected", false}, {"POST", "/admin/orders/{id}/refund", true},
		{"POST", "/admin/orders/{id}/cancel", true}, {"GET", "/admin/orders/{id}/slip", false},
		{"GET", "/admin/orders.csv", true}, {"GET", "/admin/stock", false}, {"POST", "/admin/stock", false},
		{"GET", "/admin/zones", true}, {"POST", "/admin/zones", true},
		{"GET", "/admin/pickups", true}, {"POST", "/admin/pickups", true},
		{"GET", "/admin/status", false},
		{"GET", "/admin/tax", true}, {"POST", "/admin/tax", true},
		{"GET", "/admin/products", false}, {"GET", "/admin/products/{id}", false},
		{"POST", "/admin/products/{id}", true}, {"POST", "/admin/products/{id}/variants", true},
		{"GET", "/admin/collections", false}, {"POST", "/admin/collections", true},
	}
	for i, a := range admin {
		r := m.Routes[9+i]
		var roles []string
		if !a.owner {
			roles = []string{"owner", "editor"}
		}
		if r.Method != a.method || r.Path != a.path || r.Public || !slices.Equal(r.Roles, roles) {
			t.Errorf("route %d = %+v, want %s %s roles %v", 9+i, r, a.method, a.path, roles)
		}
	}
	// Routes added by later parts follow the 0.1 set, so the indices above stay.
	for i, a := range []struct {
		method, path string
		owner        bool
	}{
		{"POST", "/admin/orders/{id}/note", false}, {"POST", "/admin/orders/{id}/tags", false}, {"POST", "/admin/orders/ship", false},
		{"GET", "/admin/customers", false}, {"POST", "/admin/customers/export", true}, {"POST", "/admin/customers/erase", true},
	} {
		var roles []string
		if !a.owner {
			roles = []string{"owner", "editor"}
		}
		r := m.Routes[33+i]
		if r.Method != a.method || r.Path != a.path || r.Public || !slices.Equal(r.Roles, roles) {
			t.Errorf("route %d = %+v, want %s %s roles %v", 33+i, r, a.method, a.path, roles)
		}
	}
	if r := m.Routes[39]; r.Method != "GET" || r.Path != "/summary" || !r.Public || len(r.Roles) != 0 {
		t.Errorf("route 39 = %+v, want public GET /summary", r)
	}
	if r := m.Routes[40]; r.Method != "POST" || r.Path != "/orders" || !r.Public || len(r.Roles) != 0 {
		t.Errorf("route 40 = %+v, want public POST /orders", r)
	}
	for i, a := range []struct{ method, path string }{
		{"GET", "/admin/emails"}, {"POST", "/admin/emails"},
		{"GET", "/admin/emails/{name}/preview"}, {"POST", "/admin/emails/{name}/test"},
	} {
		if r := m.Routes[41+i]; r.Method != a.method || r.Path != a.path || r.Public || len(r.Roles) != 0 {
			t.Errorf("route %d = %+v, want owner-only %s %s", 41+i, r, a.method, a.path)
		}
	}
	if r := m.Routes[45]; r.Method != "POST" || r.Path != "/discount" || !r.Public || len(r.Roles) != 0 {
		t.Errorf("route 45 = %+v, want public POST /discount", r)
	}
	for i, method := range []string{"GET", "POST"} {
		if r := m.Routes[46+i]; r.Method != method || r.Path != "/admin/discounts" || r.Public || len(r.Roles) != 0 {
			t.Errorf("route %d = %+v, want owner-only %s /admin/discounts", 46+i, r, method)
		}
	}
	if r := m.Routes[48]; r.Method != "GET" || r.Path != "/dl/{id}" || !r.Public || len(r.Roles) != 0 {
		t.Errorf("route 48 = %+v, want public GET /dl/{id}", r)
	}
	for i, a := range []struct{ method, path string }{
		{"POST", "/admin/orders/{id}/downloads/reset"}, {"GET", "/admin/media"},
	} {
		if r := m.Routes[49+i]; r.Method != a.method || r.Path != a.path || r.Public || len(r.Roles) != 0 {
			t.Errorf("route %d = %+v, want owner-only %s %s", 49+i, r, a.method, a.path)
		}
	}
	if r := m.Routes[51]; r.Method != "POST" || r.Path != "/gift-card" || !r.Public {
		t.Errorf("route 51 = %+v, want public POST /gift-card", r)
	}
	if r := m.Routes[52]; r.Method != "POST" || r.Path != "/gift-card/apply" || !r.Public {
		t.Errorf("route 52 = %+v, want public POST /gift-card/apply", r)
	}
	for i, method := range []string{"GET", "POST"} {
		if r := m.Routes[53+i]; r.Method != method || r.Path != "/admin/gift-cards" || r.Public || len(r.Roles) != 0 {
			t.Errorf("route %d = %+v, want owner-only %s /admin/gift-cards", 53+i, r, method)
		}
	}
	for i, path := range []string{"/remind/unsubscribe", "/alert", "/alert/confirm"} {
		if r := m.Routes[55+i]; r.Method != "POST" || r.Path != path || !r.Public {
			t.Errorf("route %d = %+v, want public POST %s", 55+i, r, path)
		}
	}
	for i, p := range []string{"/admin/reports", "/admin/reports.csv"} {
		if r := m.Routes[58+i]; r.Method != "GET" || r.Path != p || r.Public || len(r.Roles) != 0 {
			t.Errorf("route %d = %+v, want owner-only GET %s", 58+i, r, p)
		}
	}
	if len(m.Cron) != 4 || m.Cron[3].Name != "refresh" || m.Cron[3].Every != "1m" || m.Cron[0].Name != "maintain" || m.Cron[0].Every != "5m" || m.Cron[1].Name != "mail" || m.Cron[1].Every != "5m" ||
		m.Cron[2].Name != "daily" || m.Cron[2].Every != "1h" {
		t.Errorf("cron = %v", m.Cron)
	}
	for _, hook := range []string{"on_cron_mail", "on_cron_daily", "on_cron_refresh"} {
		if m.Limits.HookTimeoutsMS[hook] != 10000 {
			t.Errorf("%s timeout = %d", hook, m.Limits.HookTimeoutsMS[hook])
		}
	}
	keys := settingKeys(t, m)
	if len(keys) != 39 {
		t.Errorf("settings = %v, want 39 keys", keys)
	}
	eq("settings", keys, []string{
		"allow_promotion_codes", "collect_phone", "confirmation_text", "currency", "discount_codes", "download_days", "download_limit", "feed_enabled", "gift_card_expiry_months", "hold_minutes",
		"invoice_creation", "low_stock_hour", "low_stock_threshold", "new_product_stock", "newsletter_tick", "order_prefix", "oversell_default", "owner_email", "prices_include_tax",
		"remind_after_minutes", "retention_years", "return_address", "return_days", "review_after_days", "review_requests", "sender_name", "shop_country", "shop_name",
		"stripe_automatic_tax", "stripe_customer", "stripe_secret_key", "stripe_webhook_secret", "tax_id_collection", "tax_mode", "tax_rate_percent", "terms_path",
		"withdrawal", "withdrawal_days", "withdrawal_grace_days",
	})
	for k, want := range map[string]uint64{"jsonld.enrich": 1000, "builder.data": 450, "func_availability": 1000} {
		if got := m.Limits.HookTimeoutsMS[k]; got != want {
			t.Errorf("timeout %s = %d, want %d", k, got, want)
		}
	}
	if m.Limits.MaxOutputBytes != 4194304 {
		t.Errorf("max_output_bytes = %d", m.Limits.MaxOutputBytes)
	}
	var schema struct {
		Properties map[string]struct {
			WriteOnly bool `json:"writeOnly"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"stripe_secret_key", "stripe_webhook_secret"} {
		if !schema.Properties[k].WriteOnly {
			t.Errorf("%s must be writeOnly", k)
		}
	}
	if m.Version != "0.4.1" {
		t.Errorf("version = %q, want 0.4.1", m.Version)
	}
	for _, banned := range []string{"site.scripts", "kv", "data.seal", "entities.write.own", "http.fetch.any"} {
		if slices.Contains(m.Permissions, sdk.Permission(banned)) {
			t.Errorf("permission %s must not be declared", banned)
		}
	}
}

// The two discount switches explain each other: the owner reads that a code or
// offer from Shop / Discounts wins over Stripe's promotion code box.
func TestSettingsDescriptions(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	var schema struct {
		Properties map[string]struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"allow_promotion_codes", "discount_codes"} {
		if d := schema.Properties[k].Description; !strings.Contains(d, "Shop / Discounts") || !strings.Contains(d, "promotion code") {
			t.Errorf("%s description = %q, want it to name Shop / Discounts and promotion codes", k, d)
		}
	}
	if d := schema.Properties["allow_promotion_codes"].Description; !strings.Contains(d, "Ignored while a code or offer") {
		t.Errorf("allow_promotion_codes description = %q", d)
	}
}

// A manifest entry without its //go:wasmexport is skipped by core silently.
func TestManifestWasmExports(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	raw, err := os.ReadFile("exports_wasip1.go")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sub := range regexp.MustCompile(`(?m)^//go:wasmexport (\S+)$`).FindAllStringSubmatch(string(raw), -1) {
		got = append(got, sub[1])
	}
	slices.Sort(got)
	if want := []string{"filter_builder_data", "filter_jsonld_enrich", "filter_render_page", "func_availability", "http_handle", "on_cron_daily", "on_cron_mail", "on_cron_maintain", "on_cron_refresh", "on_entity_deleted", "on_entity_published", "on_entity_updated", "on_import_completed", "on_run_step"}; !slices.Equal(got, want) {
		t.Errorf("exports = %v, want %v", got, want)
	}
	for _, fn := range m.Funcs {
		if !slices.Contains(got, "func_"+fn) {
			t.Errorf("func %q has no export", fn)
		}
	}
	if len(m.Runs) > 0 && !slices.Contains(got, "on_run_step") {
		t.Error("runs are declared but there is no //go:wasmexport on_run_step")
	}
	for _, c := range m.Cron {
		if !slices.Contains(got, "on_cron_"+c.Name) {
			t.Errorf("cron %q has no export", c.Name)
		}
	}
}

// TestManifestRunsImport pins the import_products run: 16 inputs with the
// first required, the stages, no cron or standing approval, and no new
// permission or host.
func TestManifestRunsImport(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	if len(m.Runs) != 1 || m.Runs[0].Name != runImportProducts {
		t.Fatalf("runs = %+v", m.Runs)
	}
	r := m.Runs[0]
	if len(r.Inputs) != 16 || r.Inputs[0].Name != "payload" || !r.Inputs[0].Required {
		t.Fatalf("inputs = %+v", r.Inputs)
	}
	for i, in := range r.Inputs[:payloadParts] {
		want := "payload"
		if i > 0 {
			want += "_" + strconv.Itoa(i+1)
		}
		if in.Name != want || in.Type != "text" || in.Required != (i == 0) {
			t.Errorf("input %d = %+v", i, in)
		}
	}
	if st := r.Inputs[15]; st.Name != "status" || st.Type != "select" || !slices.Equal(st.Options, []string{"published", "draft"}) {
		t.Errorf("status input = %+v", st)
	}
	if !slices.Equal(r.Stages, []string{"fetch", "transform"}) {
		t.Errorf("stages = %v", r.Stages)
	}
	if r.Cron != "" || r.StandingApproval != nil || len(r.Proposes) > 0 || len(r.Suggests) > 0 {
		t.Errorf("the run declares more than it needs: %+v", r)
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com", "checkout.stripe.com"}) {
		t.Errorf("allowed_hosts = %v", m.AllowedHosts)
	}
	var perms []string
	for _, p := range m.Permissions {
		perms = append(perms, string(p))
	}
	if want := []string{"entities.read", "terms.read", "db", "settings", "log", "http.fetch", "mail.send", "builder.data", "media.read", "media.private", "access.read", "access.identity"}; !slices.Equal(perms, want) {
		t.Errorf("permissions = %v", perms)
	}
}

// TestManifestLimits pins the instance pool and the guest memory cap, which the
// wasip1 build also uses for the Go memory limit.
func TestManifestLimits(t *testing.T) {
	for _, path := range []string{"plugin.json", fixturePath} {
		m := loadManifest(t, path)
		if m.Limits.MemoryPages != 384 {
			t.Errorf("%s memory_pages = %d, want 384", path, m.Limits.MemoryPages)
		}
		if m.Limits.MemoryPages != guestMemoryPages {
			t.Errorf("%s memory_pages = %d, want guestMemoryPages (%d)", path, m.Limits.MemoryPages, guestMemoryPages)
		}
		if m.Limits.MaxInstances != 8 {
			t.Errorf("%s max_instances = %d, want 8", path, m.Limits.MaxInstances)
		}
		if m.Limits.MemoryPages < 64 || m.Limits.MemoryPages > 1024 || m.Limits.MaxInstances < 1 || m.Limits.MaxInstances > 16 {
			t.Errorf("%s limits outside the host ranges: %+v", path, m.Limits)
		}
	}
}
