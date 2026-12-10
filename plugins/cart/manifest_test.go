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
	if ok, err := sdk.Satisfies("0.30.0", m.SDK); !ok || err != nil {
		t.Fatalf("Satisfies(0.30.0, %q) = %v, %v", m.SDK, ok, err)
	}
	if m.Name != "cart" || m.SDK != "^0.30" || m.Version != "0.1.0" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
	if m.Description != wantDescription || len(m.Description) > 200 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Fatalf("description %q", m.Description)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^(require\s+|\s+)hatamoto\.dev/sdk v0\.30\.\d+$`).Match(mod) {
		t.Fatal("go.mod must require hatamoto.dev/sdk v0.30.x")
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

func TestManifestCheckout(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	eq := func(what string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	eq("permissions", m.Permissions, []string{"entities.read", "db", "settings", "log", "http.fetch", "mail.send"})
	eq("allowed_hosts", m.AllowedHosts, []string{"api.stripe.com"})
	eq("cookies", m.Cookies, []string{"cart", "msg"})
	eq("request_headers", m.RequestHeaders, []string{"stripe-signature", "sec-fetch-site"})
	eq("page_paths", m.PagePaths, []string{"/cart", "/checkout", "/order"})
	eq("page_path_prefixes", m.PagePathPrefixes, []string{"/products/"})
	eq("page_query", m.PageQuery, []string{"t", "step", "new", "w"})
	if len(m.Funcs)+len(m.BuilderSources) != 0 || m.UI != nil {
		t.Error("funcs, builder_sources and ui belong to later parts")
	}
	if len(m.Routes) != 7 {
		t.Fatalf("routes = %v", m.Routes)
	}
	for i, p := range []string{"/add", "/update", "/remove", "/note", "/checkout", "/pay", "/stripe/webhook"} {
		if r := m.Routes[i]; r.Method != "POST" || r.Path != p || !r.Public {
			t.Errorf("route %d = %+v, want public POST %s", i, r, p)
		}
	}
	if len(m.Cron) != 2 || m.Cron[0].Name != "maintain" || m.Cron[0].Every != "5m" || m.Cron[1].Name != "mail" || m.Cron[1].Every != "5m" {
		t.Errorf("cron = %v", m.Cron)
	}
	if m.Limits.HookTimeoutsMS["on_cron_mail"] != 10000 {
		t.Errorf("on_cron_mail timeout = %d", m.Limits.HookTimeoutsMS["on_cron_mail"])
	}
	keys := settingKeys(t, m)
	if len(keys) != 18 {
		t.Errorf("settings = %v, want 18 keys", keys)
	}
	eq("settings", keys, []string{
		"allow_promotion_codes", "collect_phone", "confirmation_text", "currency", "hold_minutes",
		"invoice_creation", "new_product_stock", "order_prefix", "owner_email", "prices_include_tax",
		"sender_name", "shop_country", "shop_name", "stripe_automatic_tax", "stripe_secret_key",
		"stripe_webhook_secret", "tax_rate_percent", "terms_path",
	})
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
	if m.Version != "0.1.0" {
		t.Errorf("version = %q, the release part owns the bump", m.Version)
	}
	for _, banned := range []string{"site.scripts", "kv", "data.seal", "entities.write.own", "http.fetch.any"} {
		if slices.Contains(m.Permissions, sdk.Permission(banned)) {
			t.Errorf("permission %s must not be declared", banned)
		}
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
	if want := []string{"filter_render_page", "http_handle", "on_cron_mail", "on_cron_maintain"}; !slices.Equal(got, want) {
		t.Errorf("exports = %v, want %v", got, want)
	}
	for _, c := range m.Cron {
		if !slices.Contains(got, "on_cron_"+c.Name) {
			t.Errorf("cron %q has no export", c.Name)
		}
	}
}
