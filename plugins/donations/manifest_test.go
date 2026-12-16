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
	RedirectHosts  []string `json:"redirect_hosts"`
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
	PagePaths  []string `json:"page_paths"`
	PageQuery  []string `json:"page_query"`
	RenderPage struct {
		FullBlocks bool `json:"full_blocks"`
	} `json:"render_page"`
	Funcs  []string `json:"funcs"`
	Limits struct {
		HookTimeouts map[string]int `json:"hook_timeouts_ms"`
	} `json:"limits"`
	Cron []struct {
		Name  string `json:"name"`
		Every string `json:"every"`
	} `json:"cron"`
	Settings struct {
		Properties map[string]struct {
			WriteOnly bool  `json:"writeOnly"`
			Default   any   `json:"default"`
			Enum      []any `json:"enum"`
		} `json:"properties"`
	} `json:"settings_schema"`
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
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
	if m.Name != "donations" || m.Version != "0.1.3" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+)\.\d+`).FindStringSubmatch(readFile(t, "go.mod"))
	if got == nil || m.SDK != "^"+got[1] || m.SDK != "^0.33" {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"db", "entities.read", "http.fetch", "kv", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	for _, banned := range []string{"site.scripts", "client.key", "data.seal"} {
		if slices.Contains(m.Permissions, banned) {
			t.Errorf("%s must not be requested", banned)
		}
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com", "checkout.stripe.com", "billing.stripe.com"}) {
		t.Errorf("allowed_hosts = %v", m.AllowedHosts)
	}
	if !slices.Equal(m.RedirectHosts, []string{"checkout.stripe.com", "billing.stripe.com"}) {
		t.Errorf("redirect_hosts = %v", m.RedirectHosts)
	}
	for _, h := range m.RedirectHosts {
		if !slices.Contains(m.AllowedHosts, h) {
			t.Errorf("%s not in allowed_hosts", h)
		}
		if !checkoutHosts[h] && !portalHosts[h] {
			t.Errorf("%s is not a host the routes redirect to", h)
		}
	}
	if len(checkoutHosts)+len(portalHosts) != len(m.RedirectHosts) {
		t.Error("checkoutHosts/portalHosts differ from redirect_hosts")
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v", m.RequestHeaders)
	}
	if n := len(m.Description); n < 20 || n > 200 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description length %d or forbidden character", n)
	}
	if !slices.Equal(m.PagePaths, []string{"/donate", "/donate/thanks", "/donate/manage"}) {
		t.Errorf("page_paths = %v", m.PagePaths)
	}
	if !slices.Equal(m.PageQuery, []string{"for", "freq", "amount", "session_id", "t", "first_name", "last_name", "email", "tribute", "news", "gift_aid", "house", "postcode"}) {
		t.Errorf("page_query = %v", m.PageQuery)
	}
	if len(m.Cron) != 1 || m.Cron[0].Name != "upkeep" || m.Cron[0].Every != "6h" {
		t.Errorf("cron = %+v", m.Cron)
	}
}

func TestManifestRoutes(t *testing.T) {
	m := loadManifest(t)
	both := []string{"owner", "editor"}
	if m.UI.Title != "Donations" || !slices.Equal(m.UI.Roles, both) {
		t.Errorf("ui = %+v", m.UI)
	}
	want := map[string]string{
		"POST /checkout":            "public",
		"POST /stripe/webhook":      "public",
		"POST /manage/link":         "public",
		"GET /manage/portal":        "public",
		"GET /admin/recurring":      "owner,editor",
		"GET /admin/summary":        "owner,editor",
		"GET /admin/gifts":          "owner,editor",
		"GET /admin/gifts.csv":      "owner",
		"GET /admin/giftaid.csv":    "owner",
		"POST /admin/gifts/offline": "owner,editor",
	}
	if len(m.Routes) != len(want) {
		t.Errorf("%d routes, want %d", len(m.Routes), len(want))
	}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		switch want[key] {
		case "public":
			if !r.Public || r.Roles != nil {
				t.Errorf("%s: public=%v roles=%v", key, r.Public, r.Roles)
			}
		case "owner,editor":
			if r.Public || !slices.Equal(r.Roles, both) {
				t.Errorf("%s: public=%v roles=%v", key, r.Public, r.Roles)
			}
		case "owner":
			if r.Public || r.Roles != nil {
				t.Errorf("%s: owner-only means no roles key, got public=%v roles=%v", key, r.Public, r.Roles)
			}
		default:
			t.Errorf("unexpected route %s", key)
		}
	}
}

// Every route of the manifest has a case in serve.
func TestManifestRoutesAreServed(t *testing.T) {
	m := loadManifest(t)
	checkoutEnv(t, "")
	for _, r := range m.Routes {
		req := sdk.HTTPRequest{Method: r.Method, Pattern: r.Path, Path: r.Path, User: &sdk.HTTPUser{ID: "u1", Role: "owner"}}
		res, err := serve(req)
		if err != nil || res.Status == http.StatusNotFound {
			t.Errorf("%s %s: status %d, err %v", r.Method, r.Path, res.Status, err)
		}
	}
}

func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	want := map[string]any{
		"currency": "GBP", "min_amount": 1.0, "max_amount": 10000.0,
		"stripe_secret_key": "", "stripe_webhook_secret": "",
		"statement_text": "No goods or services were provided in return for this gift.",
		"notify_mode":    "daily", "retention_years": 7.0, "max_sessions_per_minute": 20.0,
		"gift_aid_enabled": false, "gift_aid_scope": "enduring", "gift_aid_text": "",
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
	for _, k := range []string{"presets", "frequencies", "funds", "designation_types", "registered_number",
		"nonprofit_status", "receipt_sender_name", "notify_email"} {
		if _, ok := m.Settings.Properties[k]; !ok {
			t.Errorf("settings_schema lacks %q", k)
		}
	}
	if f := m.Settings.Properties["frequencies"].Default; !slices.Equal(toStrings(f), []string{"monthly", "yearly", "one_off"}) {
		t.Errorf("frequencies default = %v", f)
	}
	for _, k := range []string{"stripe_secret_key", "stripe_webhook_secret"} {
		if !m.Settings.Properties[k].WriteOnly {
			t.Errorf("%s is not writeOnly", k)
		}
	}
	if e := m.Settings.Properties["gift_aid_scope"].Enum; !slices.Equal(toStrings(e), []string{"enduring", "this_gift"}) {
		t.Errorf("gift_aid_scope enum = %v", e)
	}
	if e := m.Settings.Properties["nonprofit_status"].Enum; e != nil {
		t.Errorf("nonprofit_status has an enum: %v", e)
	}
}

func toStrings(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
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

// The page filter reads the anchored block's "heading", which the slim payload
// never carries (only variant, anchor and label), so full blocks are required.
func TestManifestFullBlocks(t *testing.T) {
	var m manifestFile
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	if !m.RenderPage.FullBlocks {
		t.Error("render_page.full_blocks must be true")
	}
}

func TestManifestFuncs(t *testing.T) {
	m := loadManifest(t)
	want := []string{"raised", "percent", "donors", "days_left", "goal"}
	if !slices.Equal(m.Funcs, want) {
		t.Errorf("funcs = %v, want %v", m.Funcs, want)
	}
	if m.Limits.HookTimeouts["render.site_graph"] != 500 {
		t.Errorf("render.site_graph timeout = %d", m.Limits.HookTimeouts["render.site_graph"])
	}
	for _, f := range want {
		if m.Limits.HookTimeouts["func_"+f] != 1500 {
			t.Errorf("func_%s timeout = %d", f, m.Limits.HookTimeouts["func_"+f])
		}
	}
}
