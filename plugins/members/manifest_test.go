package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func loadManifest(t *testing.T) sdk.Manifest {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m sdk.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func TestManifestIsValidForTheSDK(t *testing.T) {
	m := loadManifest(t)
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	if m.Name != "members" || m.SDK != ">=0.32.0 <0.34.0" || m.Version != "0.5.0" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
	// Core asks a provider only when its range admits the SDK of the feature
	// (ASSOCIATION_CONTRACT.md § 20 G1).
	for _, v := range []string{"0.32.0", "0.33.0"} { // access.check media, access.gate
		if ok, err := sdk.Satisfies(v, m.SDK); err != nil || !ok {
			t.Fatalf("sdk %q does not admit %s: core would not ask members", m.SDK, v)
		}
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "hatamoto.dev/sdk v0.33.0") {
		t.Fatal("go.mod does not require hatamoto.dev/sdk v0.33.0")
	}
	if strings.Contains(string(mod), "replace") {
		t.Fatal("go.mod has a replace")
	}
}

func TestManifestDescription(t *testing.T) {
	m := loadManifest(t)
	n := utf8.RuneCountInString(m.Description)
	if n < 1 || n > 200 {
		t.Fatalf("description has %d runes", n)
	}
	if strings.ContainsAny(m.Description, "\"\\|&\n") {
		t.Fatalf("description has a forbidden character: %q", m.Description)
	}
}

func TestManifestPermissions(t *testing.T) {
	m := loadManifest(t)
	got := make([]string, len(m.Permissions))
	for i, p := range m.Permissions {
		got[i] = string(p)
	}
	want := []string{"builder.data", "client.key", "data.seal", "db", "entities.read", "http.fetch", "kv", "log", "mail.send", "media.private", "media.read", "settings", "terms.read"}
	if !slices.Equal(sortedCopy(got), want) {
		t.Fatalf("permissions %v", sortedCopy(got))
	}
	raw, _ := os.ReadFile("plugin.json")
	for _, bad := range []string{"site.scripts", "full_blocks"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("plugin.json contains %q", bad)
		}
	}
	if !slices.Equal(m.Cookies, []string{"s", "ref", "sent"}) {
		t.Fatalf("cookies %v", m.Cookies)
	}
	if !m.AccessProvider {
		t.Fatal("access_provider is not true")
	}
	if len(m.BuilderSources) != 2 || m.BuilderSources[0].Name != "access_options" || m.BuilderSources[0].Kind != sdk.BuilderSourceItems {
		t.Fatalf("builder sources %+v", m.BuilderSources)
	}
	if c := m.BuilderSources[1]; c.Name != "courses" || c.Kind != sdk.BuilderSourceItems || len(c.Params) != 1 || c.Params[0].Name != "course" {
		t.Fatalf("courses source %+v", c)
	}
	hosts := []string{"api.stripe.com", "api.postmarkapp.com", "api.mailgun.net", "api.eu.mailgun.net"}
	for _, prefix := range []string{"email", "sns"} {
		for _, r := range []string{"us-east-1", "us-west-2", "eu-west-1", "eu-central-1"} {
			hosts = append(hosts, prefix+"."+r+".amazonaws.com")
		}
	}
	if !slices.Equal(m.AllowedHosts, hosts) {
		t.Fatalf("allowed hosts %v", m.AllowedHosts)
	}
	for _, h := range m.AllowedHosts {
		if strings.Contains(h, "*") {
			t.Errorf("allowed host %q has a wildcard", h)
		}
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature", "if-none-match"}) {
		t.Fatalf("request headers %v", m.RequestHeaders)
	}
}

// ownerOnlyRoutes declare no roles: the host default is the owner alone.
var ownerOnlyRoutes = map[string]bool{
	"GET /admin/tiers": true, "POST /admin/tiers": true, "POST /admin/tiers/{id}/sync": true,
	"POST /admin/tiers/{id}/archive": true, "POST /admin/stripe/test": true,
	"POST /admin/import/chunk": true, "POST /admin/import/dry-run": true, "GET /admin/import/dry-run.csv": true,
	"POST /admin/import/commit": true, "GET /admin/import/runs": true,
	"POST /admin/members/{id}/delete": true,
	"GET /admin/lists":                true, "POST /admin/lists": true, "POST /admin/lists/{id}": true, "POST /admin/lists/{id}/delete": true,
	"GET /admin/insights":       true,
	"GET /admin/courses/offers": true, "POST /admin/courses/offers": true,
	"POST /admin/courses/offers/{id}/sync": true,
	"GET /admin/courses/orders":            true, "POST /admin/courses/orders/{id}/refund": true,
}

func TestManifestRoles(t *testing.T) {
	m := loadManifest(t)
	if m.UI == nil || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Fatalf("ui %+v", m.UI)
	}
	seen := map[string]bool{}
	for _, r := range m.Routes {
		seen[r.Method+" "+r.Path] = true
		if strings.HasPrefix(r.Path, "/admin/") {
			if ownerOnlyRoutes[r.Method+" "+r.Path] {
				if r.Public || len(r.Roles) != 0 {
					t.Errorf("%s %s: owner-only route has public %v roles %v", r.Method, r.Path, r.Public, r.Roles)
				}
				continue
			}
			if r.Public || !slices.Equal(r.Roles, []string{"owner", "editor"}) {
				t.Errorf("%s %s: public %v roles %v", r.Method, r.Path, r.Public, r.Roles)
			}
			continue
		}
		if !r.Public || len(r.Roles) != 0 {
			t.Errorf("%s %s: public %v roles %v", r.Method, r.Path, r.Public, r.Roles)
		}
	}
	for _, key := range []string{"GET /verify", "POST /verify"} {
		if !seen[key] {
			t.Errorf("route %s is not declared", key)
		}
	}
}

func TestManifestPagePaths(t *testing.T) {
	m := loadManifest(t)
	if !slices.Equal(m.PagePaths, []string{"/subscribe", "/signin", "/welcome", "/account", "/enrol", "/directory"}) {
		t.Fatalf("page_paths %v", m.PagePaths)
	}
	if !slices.Equal(m.PageQuery, []string{"from", "join", "sent", "e", "t", "session_id", "claim", "course", "offer", "q", "type", "letter", "page", "f1", "f2", "member"}) {
		t.Fatalf("page_query %v", m.PageQuery)
	}
	if !slices.Equal(m.PagePathPrefixes, []string{"/courses/"}) {
		t.Fatalf("page_path_prefixes %v", m.PagePathPrefixes)
	}
	if len(m.Cron) != 6 || m.Cron[0].Name != "prune" || m.Cron[0].Every != "1h" || m.Cron[1].Name != "send" || m.Cron[1].Every != "1m" ||
		m.Cron[2].Name != "mailretry" || m.Cron[2].Every != "1m" || m.Cron[3].Name != "snapshot" || m.Cron[3].Every != "1h" ||
		m.Cron[4].Name != "renewals" || m.Cron[4].Every != "1h" || m.Cron[5].Name != "podcast" || m.Cron[5].Every != "1h" {
		t.Fatalf("cron %+v", m.Cron)
	}
	if m.Limits.MaxInstances != 5 {
		t.Fatalf("max_instances %d", m.Limits.MaxInstances)
	}
	if got := m.Limits.HookTimeoutsMS["access.check"]; got != 1000 {
		t.Fatalf("access.check timeout %d", got)
	}
	if got := m.Limits.HookTimeoutsMS["access.visitor"]; got != 1000 {
		t.Fatalf("access.visitor timeout %d", got)
	}
	if !m.AccessProvider || !m.SharesIdentity {
		t.Fatal("members must be an identity-sharing access provider")
	}
	if _, ok := m.Limits.HookTimeoutsMS["access.gate"]; ok {
		t.Fatal("access.gate timeout is refused for a range that admits 0.32.0")
	}
}

// The host drops query keys a plugin does not declare, so every key the page
// code reads (p.Query["x"], or q["x"] in the helpers that take the query) must
// be in page_query.
func TestManifestDeclaresEveryPageQueryKey(t *testing.T) {
	m := loadManifest(t)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	read := regexp.MustCompile(`\b(?:p\.Query|q)\["(\w+)"\]`)
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, hit := range read.FindAllStringSubmatch(string(src), -1) {
			found++
			if !slices.Contains(m.PageQuery, hit[1]) {
				t.Errorf("%s reads query key %q, which page_query does not declare", f, hit[1])
			}
		}
	}
	if found == 0 {
		t.Fatal("found no page query reads: the pattern is stale")
	}
}

// contractRoutes is the members route list of the publisher-kit contract that
// this part declares, plus POST /verify (the Continue form of the sign-in page).
var contractRoutes = []string{
	"POST /signup", "POST /signin", "GET /verify", "POST /verify", "POST /signout",
	"POST /save", "POST /unsave", "POST /prefs", "GET /export/me",
	// header state for themes, 0.1.3
	"GET /session",
	// podcast feed, 0.3.0
	"GET /podcast.xml",
	// private feeds, 0.3.0
	"GET /podcast/{file}",
	"GET /admin/me", "GET /admin/members", "POST /admin/members",
	"POST /admin/members/{id}/labels", "POST /admin/members/{id}/comp", "GET /admin/members.csv",
	// newsletter
	"GET /unsubscribe", "POST /unsubscribe", "POST /hooks/postmark/{secret}", "POST /hooks/mailgun", "POST /hooks/ses",
	"GET /o/{token}", "GET /c/{token}",
	"GET /admin/emails", "POST /admin/emails/plan", "POST /admin/emails/test", "POST /admin/emails/{id}/cancel", "POST /admin/emails/{id}/stop",
	"GET /admin/segments", "POST /admin/segments",
	// email lists, 0.1.2
	"GET /admin/lists", "POST /admin/lists", "POST /admin/lists/{id}", "POST /admin/lists/{id}/delete",
	"POST /checkout", "GET /portal", "POST /hooks/stripe",
	"GET /admin/tiers", "POST /admin/tiers", "POST /admin/tiers/{id}/sync",
	"POST /admin/tiers/{id}/archive", "POST /admin/stripe/test",
	// erasure (the contract's route table does not list it yet, like POST /verify)
	"POST /admin/members/{id}/delete",
	// import and insights
	"POST /admin/import/chunk", "POST /admin/import/dry-run", "GET /admin/import/dry-run.csv",
	"POST /admin/import/commit", "GET /admin/import/runs",
	"GET /admin/insights",
	// courses, 0.1.7
	"GET /admin/courses", "POST /admin/courses/{id}", "GET /admin/courses/students",
	"POST /admin/courses/enrol", "POST /admin/courses/enrolments/{id}/revoke",
	// courses learn, 0.1.8
	"POST /complete",
	// courses paid, 0.1.9
	"GET /admin/courses/offers", "POST /admin/courses/offers",
	"POST /admin/courses/offers/{id}/sync", "POST /enrol", "POST /withdraw",
	"GET /admin/courses/orders", "POST /admin/courses/orders/{id}/refund",
}

func TestManifestRoutesInContract(t *testing.T) {
	for _, r := range loadManifest(t).Routes {
		if key := r.Method + " " + r.Path; !slices.Contains(contractRoutes, key) {
			t.Errorf("route %q is not in the contract list", key)
		}
	}
}

// TestManifestWasmExports: exports_wasip1.go declares one export for every
// hook, cron job and the routes, and nothing else. A missing one makes core
// skip the hook silently.
func TestManifestWasmExports(t *testing.T) {
	m := loadManifest(t)
	raw, err := os.ReadFile("exports_wasip1.go")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, match := range regexp.MustCompile(`(?m)^//go:wasmexport (\w+)$`).FindAllStringSubmatch(string(raw), -1) {
		got = append(got, match[1])
	}
	want := []string{"http_handle", "filter_render_page", "filter_request_redirect", "filter_access_check", "filter_access_visitor", "filter_access_gate", "filter_builder_data", "filter_jsonld_enrich", "filter_sitemap_urls", "on_cron_prune", "on_cron_podcast",
		"on_entity_published", "on_entity_updated", "on_entity_deleted", "on_import_completed", "on_cron_send", "on_cron_mailretry", "on_cron_snapshot", "on_cron_renewals"}
	if !slices.Equal(sortedCopy(got), sortedCopy(want)) {
		t.Fatalf("exports %v, want %v", got, want)
	}
	if len(m.Routes) == 0 || !m.AccessProvider || len(m.Cron) != 6 {
		t.Fatalf("manifest no longer matches the exports: routes %d, access %v, cron %v", len(m.Routes), m.AccessProvider, m.Cron)
	}
}

func TestManifestNewsletterSettings(t *testing.T) {
	m := loadManifest(t)
	var schema struct {
		Properties map[string]struct {
			WriteOnly bool `json:"writeOnly"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"postmark_token", "postmark_webhook_secret", "ses_access_key_id", "ses_secret_key", "mailgun_key", "mailgun_webhook_signing_key"} {
		p, ok := schema.Properties[key]
		if !ok || !p.WriteOnly {
			t.Errorf("secret setting %s: declared %v, writeOnly %v", key, ok, p.WriteOnly)
		}
	}
	if _, ok := schema.Properties["site_url"]; ok {
		t.Error("site_url must not be a setting")
	}
	for hook, want := range map[string]uint64{"entity.published": 10000, "entity.updated": 5000, "entity.deleted": 5000, "on_cron_send": 10000, "on_cron_snapshot": 10000} {
		if got := m.Limits.HookTimeoutsMS[hook]; got != want {
			t.Errorf("%s timeout %d, want %d", hook, got, want)
		}
	}
}

func TestManifestPaid(t *testing.T) {
	m := loadManifest(t)
	public := map[string]bool{}
	for _, r := range m.Routes {
		if r.Public {
			public[r.Method+" "+r.Path] = true
		}
	}
	for _, key := range []string{"POST /checkout", "GET /portal", "POST /hooks/stripe"} {
		if !public[key] {
			t.Errorf("%s is not a public route", key)
		}
	}
	for key := range ownerOnlyRoutes {
		found := false
		for _, r := range m.Routes {
			found = found || r.Method+" "+r.Path == key
		}
		if !found {
			t.Errorf("route %s is not declared", key)
		}
	}
	var schema struct {
		Properties map[string]struct {
			WriteOnly bool `json:"writeOnly"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	props := schema.Properties
	for _, key := range []string{"stripe_secret_key", "stripe_webhook_secret"} {
		if p, ok := props[key]; !ok || !p.WriteOnly {
			t.Errorf("setting %s missing or not writeOnly", key)
		}
	}
	if _, ok := props["past_due_grace_days"]; !ok {
		t.Error("setting past_due_grace_days missing")
	}
	if !slices.Contains(m.PagePaths, "/subscribe") || !slices.Contains(m.PageQuery, "session_id") {
		t.Errorf("page_paths %v page_query %v", m.PagePaths, m.PageQuery)
	}
	if !slices.Contains(m.RequestHeaders, "stripe-signature") || !slices.Contains(m.AllowedHosts, "api.stripe.com") {
		t.Error("stripe-signature header or api.stripe.com host missing")
	}
	if got := m.Limits.HookTimeoutsMS["render.page"]; got != 5000 {
		t.Errorf("render.page timeout %d", got)
	}
	want := []string{"db", "kv", "settings", "mail.send", "entities.read", "terms.read", "http.fetch", "builder.data", "log", "media.read", "media.private", "data.seal", "client.key"}
	if !slices.Equal(m.Permissions, want) {
		t.Errorf("permissions %v", m.Permissions)
	}
}

func TestManifestCoursesSetting(t *testing.T) {
	m := loadManifest(t)
	var schema struct {
		Properties map[string]struct {
			Enum    []string        `json:"enum"`
			Default json.RawMessage `json:"default"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	p, ok := schema.Properties["courses_enabled"]
	if !ok || !slices.Equal(p.Enum, []string{"auto", "on", "off"}) || string(p.Default) != `"auto"` {
		t.Fatalf("courses_enabled %+v (declared %v)", p, ok)
	}
	if slices.Contains(m.Permissions, "entities.filter") {
		t.Error("entities.filter belongs to a later release")
	}
}

// The SDK refuses a manifest of more than 64 routes. The directory shares
// POST /prefs (field directory) and the admin routes rather than declaring
// its own, so the plugin stays within the limit.
func TestManifestStaysWithinTheRouteLimit(t *testing.T) {
	if n := len(loadManifest(t).Routes); n > 64 {
		t.Fatalf("%d routes, the SDK allows 64", n)
	}
}

func TestManifestPodcastLimits(t *testing.T) {
	m := loadManifest(t)
	if m.Limits.MaxOutputBytes != 4194304 || m.Limits.MemoryPages != 512 {
		t.Errorf("max_output_bytes %d memory_pages %d", m.Limits.MaxOutputBytes, m.Limits.MemoryPages)
	}
	if got := m.Limits.HookTimeoutsMS["on_cron_podcast"]; got != 10000 {
		t.Errorf("on_cron_podcast timeout %d", got)
	}
}

func TestManifestRedirectPaths(t *testing.T) {
	m := loadManifest(t)
	if want := []string{"/subscribe", "/signin", "/welcome", "/account"}; !slices.Equal(m.RedirectPaths, want) {
		t.Fatalf("redirect_paths = %v, want %v", m.RedirectPaths, want)
	}
	var doc struct {
		Settings struct {
			Properties map[string]struct {
				Type    string `json:"type"`
				Default any    `json:"default"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	p := doc.Settings.Properties["sign_in_enabled"]
	if p.Type != "boolean" || p.Default != true {
		t.Fatalf("sign_in_enabled = %+v", p)
	}
}
