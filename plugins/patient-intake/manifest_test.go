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
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	SDK         string   `json:"sdk"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	Routes      []struct {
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
			Title     string  `json:"title"`
			Default   any     `json:"default"`
			WriteOnly bool    `json:"writeOnly"`
			Minimum   float64 `json:"minimum"`
			Maximum   float64 `json:"maximum"`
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
	if m.Name != "patient-intake" || m.Version != "0.3.0" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+)\.\d+`).FindStringSubmatch(readFile(t, "go.mod"))
	if got == nil || m.SDK != "^"+got[1] || m.SDK != "^0.36" {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"data.seal", "db", "entities.read", "log", "mail.send", "settings"}
	if !slices.Equal(m.Permissions, want) {
		t.Errorf("permissions = %v, want exactly %v in this order", m.Permissions, want)
	}
	if len(m.Cron) != 1 || m.Cron[0].Name != "upkeep" || m.Cron[0].Every != "1h" {
		t.Errorf("cron = %+v, want upkeep every 1h", m.Cron)
	}
	if m.UI.Title != "Forms" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Errorf("ui = %+v", m.UI)
	}
	if n := len(m.Description); n < 20 || n > 160 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description length %d or forbidden character", n)
	}
	var public []string
	for _, r := range m.Routes {
		switch {
		case r.Public && len(r.Roles) != 0:
			t.Errorf("public route %s %s has roles", r.Method, r.Path)
		case r.Public:
			public = append(public, r.Method+" "+r.Path)
		case !strings.HasPrefix(r.Path, "/admin/"):
			t.Errorf("route %s %s is neither public nor under /admin/", r.Method, r.Path)
		}
	}
	if want := []string{"GET /start", "POST /step", "POST /sign", "POST /unchanged"}; !slices.Equal(public, want) {
		t.Errorf("public routes = %v, want %v", public, want)
	}
}

func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	want := map[string]any{
		"notify_email": "", "guardian_age": 16.0, "contact_phone": "", "demo_banner": false,
	}
	if len(m.Settings.Properties) != len(want) {
		t.Errorf("%d settings, want %d", len(m.Settings.Properties), len(want))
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
		if p.Title == "" || p.WriteOnly {
			t.Errorf("%s: title %q writeOnly %v", k, p.Title, p.WriteOnly)
		}
	}
	if a := m.Settings.Properties["guardian_age"]; a.Minimum != 12 || a.Maximum != 21 {
		t.Errorf("guardian_age range %v..%v, want 12..21", a.Minimum, a.Maximum)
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

// routeRoles is the one table of every route with its access: "owner,editor"
// or "owner". Owner-only routes carry no roles key. Later parts append rows.
var routeRoles = []struct{ method, path, access string }{
	{"GET", "/admin/status", "owner,editor"},
	{"GET", "/admin/forms", "owner,editor"},
	{"GET", "/admin/forms/{id}", "owner,editor"},
	{"POST", "/admin/forms", "owner"},
	{"PUT", "/admin/forms/{id}", "owner"},
	{"DELETE", "/admin/forms/{id}", "owner"},
	{"POST", "/admin/forms/{id}/clone", "owner"},
	{"POST", "/admin/forms/{id}/publish", "owner"},
	{"POST", "/admin/forms/{id}/archive", "owner"},
	{"GET", "/admin/consent-texts", "owner"},
	{"POST", "/admin/consent-texts", "owner"},
	{"GET", "/admin/key", "owner"},
	{"POST", "/admin/key/rotate", "owner"},
	{"POST", "/admin/key/test", "owner"},
	{"POST", "/admin/send", "owner,editor"},
	{"GET", "/admin/inbox", "owner,editor"},
	{"GET", "/admin/responses/{id}", "owner,editor"},
	{"POST", "/admin/responses/{id}/reviewed", "owner,editor"},
	{"GET", "/admin/responses/{id}/print", "owner,editor"},
	{"GET", "/admin/people/{id}/export", "owner"},
	{"POST", "/admin/people/{id}/erase", "owner"},
	{"GET", "/admin/readers", "owner"},
	{"POST", "/admin/readers", "owner"},
	{"DELETE", "/admin/readers/{user}", "owner"},
	{"POST", "/admin/access-request", "owner,editor"},
	{"GET", "/admin/news-optins", "owner"},
}

// TestManifestRoles pins the admin page and every admin route's access to the
// table; the public routes are pinned by TestManifest.
func TestManifestRoles(t *testing.T) {
	m := loadManifest(t)
	both := []string{"owner", "editor"}
	want := map[string]string{}
	for _, r := range routeRoles {
		want[r.method+" "+r.path] = r.access
	}
	if len(want) != len(routeRoles) {
		t.Fatal("routeRoles has a duplicate row")
	}
	seen := map[string]bool{}
	for _, r := range m.Routes {
		if r.Public {
			continue
		}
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
		default:
			t.Errorf("%s: unknown access %q", key, access)
		}
	}
	for _, r := range routeRoles {
		if !seen[r.method+" "+r.path] {
			t.Errorf("routeRoles row %s %s is not in the manifest", r.method, r.path)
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
	if len(m.PagePaths) > 0 && !has("filter_render_page") {
		t.Error("page_paths are declared but there is no //go:wasmexport filter_render_page")
	}
	if len(m.Routes) > 0 && !has("http_handle") {
		t.Error("routes are declared but there is no //go:wasmexport http_handle")
	}
	for _, f := range m.Funcs {
		if name := "func_" + f; !has(name) {
			t.Errorf("func %q has no //go:wasmexport %s", f, name)
		}
	}
}

func TestManifestPagePaths(t *testing.T) {
	m := loadManifest(t)
	if !slices.Equal(m.PagePaths, []string{"/intake", "/intake/done"}) {
		t.Errorf("page_paths = %v", m.PagePaths)
	}
	if !slices.Equal(m.PageQuery, []string{"t", "step", "f"}) {
		t.Errorf("page_query = %v", m.PageQuery)
	}
}
