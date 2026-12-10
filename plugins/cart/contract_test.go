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

const fixturePath = "testdata/contract-manifest.json"

func readFile(t *testing.T, p string) string {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func settingKeys(t *testing.T, m sdk.Manifest) []string {
	t.Helper()
	if len(m.SettingsSchema) == 0 {
		return nil
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &s); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range s.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// routeAccess is "public", or the roles joined, per "METHOD /path".
func routeAccess(m sdk.Manifest) map[string]string {
	out := map[string]string{}
	for _, r := range m.Routes {
		access := strings.Join(r.Roles, ",")
		if r.Public {
			access = "public"
		}
		out[r.Method+" "+r.Path] = access
	}
	return out
}

func TestContractManifestValid(t *testing.T) {
	m := loadManifest(t, fixturePath)
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	p := loadManifest(t, "plugin.json")
	if m.Name != p.Name || m.Version != p.Version || m.SDK != p.SDK || m.Description != p.Description {
		t.Fatalf("fixture name/version/sdk/description differ from plugin.json")
	}
}

// Every name plugin.json declares comes from the contract fixture, with the same access.
func TestManifestUsesContractNames(t *testing.T) {
	c := loadManifest(t, fixturePath)
	p := loadManifest(t, "plugin.json")

	subset := func(what string, have, want []string) {
		for _, h := range have {
			if !slices.Contains(want, h) {
				t.Errorf("%s %q is not in the contract fixture", what, h)
			}
		}
	}
	perms := func(m sdk.Manifest) []string {
		var out []string
		for _, x := range m.Permissions {
			out = append(out, string(x))
		}
		return out
	}
	cron := func(m sdk.Manifest) []string {
		var out []string
		for _, x := range m.Cron {
			out = append(out, x.Name+" "+x.Every)
		}
		return out
	}
	sources := func(m sdk.Manifest) []string {
		var out []string
		for _, x := range m.BuilderSources {
			out = append(out, x.Name)
		}
		return out
	}
	subset("permission", perms(p), perms(c))
	subset("allowed host", p.AllowedHosts, c.AllowedHosts)
	subset("request header", p.RequestHeaders, c.RequestHeaders)
	subset("cookie", p.Cookies, c.Cookies)
	subset("page path", p.PagePaths, c.PagePaths)
	subset("page path prefix", p.PagePathPrefixes, c.PagePathPrefixes)
	subset("page query key", p.PageQuery, c.PageQuery)
	subset("func", p.Funcs, c.Funcs)
	subset("cron", cron(p), cron(c))
	subset("builder source", sources(p), sources(c))
	subset("setting", settingKeys(t, p), settingKeys(t, c))

	want := routeAccess(c)
	for key, access := range routeAccess(p) {
		got, ok := want[key]
		if !ok {
			t.Errorf("route %s is not in the contract fixture", key)
		} else if got != access {
			t.Errorf("route %s access %q, contract %q", key, access, got)
		}
	}
	if p.UI != nil && !reflect.DeepEqual(p.UI, c.UI) {
		t.Errorf("ui %+v, contract %+v", p.UI, c.UI)
	}
}

// CONTRACT.md is the shared contract: it names everything the fixture holds.
func TestContractCopy(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	m := loadManifest(t, fixturePath)

	var names []string
	for _, x := range m.Permissions {
		names = append(names, string(x))
	}
	names = append(names, m.AllowedHosts...)
	names = append(names, m.RequestHeaders...)
	names = append(names, m.Cookies...)
	names = append(names, m.PagePaths...)
	names = append(names, m.PagePathPrefixes...)
	names = append(names, m.PageQuery...)
	names = append(names, m.Funcs...)
	for _, x := range m.Cron {
		names = append(names, x.Name, x.Every)
	}
	for _, x := range m.BuilderSources {
		names = append(names, x.Name)
		for _, prm := range x.Params {
			names = append(names, prm.Name)
		}
	}
	names = append(names, settingKeys(t, m)...)
	for _, r := range m.Routes {
		names = append(names, r.Method+" "+r.Path)
	}
	for _, n := range names {
		if !strings.Contains(doc, "`"+n+"`") {
			t.Errorf("CONTRACT.md lacks `%s`", n)
		}
	}

	headings := []string{
		"## 1. Plugin", "## 2. Permissions", "## 3. `allowed_hosts`", "## 4. `request_headers`", "## 5. Cookies",
		"## 6. Page paths and kit pages", "## 7. `page_query`", "## 8. Public routes", "## 9. Admin `ui` and admin routes",
		"## 10. Sections and kit page anchors", "## 11. Builder source", "## 12. Func", "## 13. Cron", "## 14. Hooks",
		"## 15. Database", "## 16. Settings, emails and markup classes",
	}
	last := -1
	for _, h := range headings {
		i := strings.Index(doc, "\n"+h+"\n")
		if i < 0 || i < last {
			t.Errorf("heading %q missing or out of order", h)
		}
		last = i
	}

	plain := []string{"## 17. Shared extras", "## 21. Renamed", "## Appendix: product schema",
		"cart_buy", "cart_lines", "cart_checkout", "cart_pay", "cart_order", "cart_withdraw", "cart_notice",
		"order_confirmed", "order_shipped", "order_ready", "order_collected", "order_refunded", "order_cancelled",
		"withdrawal_received", "owner_new_order", "owner_paid_short", "owner_address_check", "owner_double_paid", "owner_withdrawal", "owner_low_stock",
		"carts", "cart_lines", "stock", "orders", "order_lines", "zones", "pickup_locations", "withdrawals", "stripe_events", "mail_queue",
		"specs", "quantity_step", "min_per_order", "regions", "region", "address_check", "owner_address_check", "cart-specs", "cart-region"}
	for _, w := range plain {
		if !strings.Contains(doc, w) {
			t.Errorf("CONTRACT.md lacks %s", w)
		}
	}
	for _, bad := range []string{".p" + "i/", "brief", "prompt.md", "lane", "Goland" + "Projects", "check-contract.sh"} {
		if strings.Contains(doc, bad) {
			t.Errorf("CONTRACT.md mentions %s", bad)
		}
	}
}

func TestContractAppendix(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	_, after, ok := strings.Cut(doc, "## Appendix: product schema")
	if !ok {
		t.Fatal("no appendix")
	}
	_, after, ok = strings.Cut(after, "```json\n")
	if !ok {
		t.Fatal("no json fence in the appendix")
	}
	body, _, ok := strings.Cut(after, "\n```")
	if !ok {
		t.Fatal("unterminated json fence")
	}
	var entry struct {
		Slug     string         `json:"slug"`
		Schema   map[string]any `json:"schema"`
		Settings struct {
			URLPattern  string `json:"url_pattern"`
			ArchivePath string `json:"archive_path"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(body), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Slug != "product" || entry.Settings.URLPattern != "/products/{slug}" || entry.Settings.ArchivePath != "/shop" {
		t.Fatalf("appendix entry %+v", entry)
	}
	if !reflect.DeepEqual(entry.Schema, readProductSchema(t)) {
		t.Fatal("appendix schema differs from kit-schemas/product.json")
	}
}

// Neutral words only: a line that names a product kind must say it is an example.
func TestContractNeutral(t *testing.T) {
	fixed := strings.NewReplacer("shop_name", "", "shop_country", "", "`/shop`", "", `"/shop"`, "", `"Shop"`, "", "hasMerchantReturnPolicy", "")
	words := regexp.MustCompile(`(?i)wine|museum|band|merch|retail|shop|drink|vintage|\babv\b|permit`)
	for _, f := range []string{"CONTRACT.md", "plugin.json", "kit-schemas/product.json"} {
		for i, line := range strings.Split(readFile(t, f), "\n") {
			if w := words.FindString(fixed.Replace(line)); w != "" && !strings.Contains(strings.ToLower(line), "example") {
				t.Errorf("%s:%d: %q needs an example mark: %s", f, i+1, w, line)
			}
		}
	}
}

// bannedElements is a copy of the list core's section markup check refuses
// (core backend/internal/render/widgetpack.go); <form> and <style> are the
// two elements sections may use.
var bannedElements = []string{
	"script", "iframe", "object", "embed", "link", "meta", "base",
	"svg", "math", "use", "animate", "set", "foreignobject",
	"noscript", "template", "textarea", "title",
	"xmp", "plaintext", "noembed", "noframes", "frame", "frameset",
	"applet", "portal", "dialog",
}

// Every html sample in CONTRACT.md must pass core's section markup check.
func TestContractSamplesMarkup(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	tag := regexp.MustCompile(`</?([A-Za-z][A-Za-z0-9]*)`)
	attr := regexp.MustCompile(`(?i)\s(on[a-z]+|srcdoc|formaction|http-equiv|xlink:href)\s*=`)
	rest := doc
	samples := 0
	for {
		_, after, ok := strings.Cut(rest, "```html\n")
		if !ok {
			break
		}
		body, next, _ := strings.Cut(after, "\n```")
		rest = next
		samples++
		for _, m := range tag.FindAllStringSubmatch(body, -1) {
			if slices.Contains(bannedElements, strings.ToLower(m[1])) {
				t.Errorf("sample %d uses banned element <%s>", samples, m[1])
			}
		}
		if m := attr.FindString(body); m != "" {
			t.Errorf("sample %d uses banned attribute %q", samples, strings.TrimSpace(m))
		}
	}
	if samples == 0 {
		t.Fatal("no html samples")
	}
}
