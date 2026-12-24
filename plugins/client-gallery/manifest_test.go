package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func readManifest(t *testing.T) sdk.Manifest {
	t.Helper()
	b, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m sdk.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestManifestValid(t *testing.T) {
	if err := readManifest(t).Validate(); err != nil {
		t.Fatal(err)
	}
}

// TestContractNames pins the names CONTRACT.md fixes; never rename them.
func TestContractNames(t *testing.T) {
	m := readManifest(t)
	if m.Name != "client-gallery" {
		t.Errorf("name = %q", m.Name)
	}
	if m.SDK != "^0.32" {
		t.Errorf("sdk = %q", m.SDK)
	}
	if m.EntitySchema != "gallery" {
		t.Errorf("entity_schema = %q", m.EntitySchema)
	}
	if !slices.Equal(m.EntityFields, []string{"no_index", "seo"}) {
		t.Errorf("entity_fields = %v", m.EntityFields)
	}
	if !slices.Equal(m.PagePathPrefixes, []string{"/g/"}) {
		t.Errorf("page_path_prefixes = %v", m.PagePathPrefixes)
	}
	if !slices.Equal(m.PagePaths, []string{"/galleries"}) {
		t.Errorf("page_paths = %v", m.PagePaths)
	}
	if !slices.Equal(m.PageQuery, []string{"set", "photo", "view", "preview"}) {
		t.Errorf("page_query = %v", m.PageQuery)
	}
	if m.RenderPage == nil || !m.RenderPage.FullBlocks {
		t.Errorf("render_page = %+v, want full_blocks", m.RenderPage)
	}
	if !slices.Equal(m.Cookies, []string{"s"}) {
		t.Errorf("cookies = %v", m.Cookies)
	}

	cron := map[string]string{}
	for _, c := range m.Cron {
		cron[c.Name] = c.Every
	}
	if len(cron) != 2 || cron["expiry"] != "1h" || cron["retention"] != "24h" {
		t.Errorf("cron = %v", cron)
	}

	for _, p := range []string{"db", "settings", "mail.send", "media.read", "media.private", "entities.write.own", "client.key", "site.scripts"} {
		if !slices.Contains(m.Permissions, p) {
			t.Errorf("missing permission %q", p)
		}
	}
	if len(m.Permissions) != 8 {
		t.Errorf("permissions = %v", m.Permissions)
	}

	b, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Settings struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	want := []string{"default_access", "default_pin_full", "default_close_months", "default_pick_limit", "retention_months", "reminder_days", "downloads_per_day", "owner_email"}
	if len(raw.Settings.Properties) != len(want) {
		t.Errorf("settings keys = %d, want %d", len(raw.Settings.Properties), len(want))
	}
	for _, k := range want {
		if _, ok := raw.Settings.Properties[k]; !ok {
			t.Errorf("missing setting %q", k)
		}
	}
}

// TestRoutesMatchContract pins section 6 of CONTRACT.md.
func TestRoutesMatchContract(t *testing.T) {
	m := readManifest(t)
	type key struct{ method, path string }
	got := map[key]sdk.Route{}
	for _, r := range m.Routes {
		got[key{r.Method, r.Path}] = r
	}
	both := []string{"owner", "editor"}
	want := []struct {
		method, path string
		public       bool
		roles        []string
	}{
		{"POST", "/door/{code}", true, nil},
		{"POST", "/pick/{code}", true, nil},
		{"POST", "/note/{code}", true, nil},
		{"POST", "/send/{code}", true, nil},
		{"POST", "/download/{code}", true, nil},
		{"POST", "/find", true, nil},
		{"GET", "/unsubscribe/{token}", true, nil},
		{"POST", "/unsubscribe/{token}", true, nil},
		{"GET", "/admin/galleries", false, both},
		{"POST", "/admin/galleries", false, both},
		{"GET", "/admin/galleries/{id}", false, both},
		{"POST", "/admin/galleries/{id}", false, both},
		{"POST", "/admin/galleries/{id}/delete", false, both},
		{"GET", "/admin/folders", false, both},
		{"GET", "/admin/galleries/{id}/preview", false, both},
		{"GET", "/admin/galleries/{id}/picks", false, both},
		{"GET", "/admin/galleries/{id}/picks.csv", false, both},
		{"POST", "/admin/galleries/{id}/picks/reopen", false, both},
		{"POST", "/admin/galleries/{id}/invite", false, both},
		{"POST", "/admin/galleries/{id}/extend", false, both},
		{"POST", "/admin/galleries/{id}/close", false, both},
		{"POST", "/admin/galleries/{id}/reopen", false, both},
		{"GET", "/admin/galleries/{id}/activity", false, both},
		{"POST", "/admin/galleries/{id}/visitors/{visitor}/delete", false, nil},
		{"POST", "/admin/galleries/{id}/data/delete", false, nil},
	}
	for _, w := range want {
		r, ok := got[key{w.method, w.path}]
		if !ok {
			t.Errorf("missing route %s %s", w.method, w.path)
			continue
		}
		if r.Public != w.public || !slices.Equal(r.Roles, w.roles) {
			t.Errorf("%s %s: public=%v roles=%v, want public=%v roles=%v", w.method, w.path, r.Public, r.Roles, w.public, w.roles)
		}
	}
	if len(m.Routes) != len(want) || len(want) != 25 {
		t.Errorf("routes = %d, want 25", len(m.Routes))
	}
}

// TestUIAndLimits pins the admin page and the route time budget.
func TestUIAndLimits(t *testing.T) {
	m := readManifest(t)
	if m.UI == nil || m.UI.Title != "Client galleries" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Errorf("ui = %+v", m.UI)
	}
	b, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Limits struct {
			MemoryPages  int            `json:"memory_pages"`
			HookTimeouts map[string]int `json:"hook_timeouts_ms"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Limits.MemoryPages != 1024 || raw.Limits.HookTimeouts["http_handle"] != 10000 || raw.Limits.HookTimeouts["render.page"] != 2000 || len(raw.Limits.HookTimeouts) != 2 {
		t.Errorf("limits = %+v", raw.Limits)
	}
}

// TestOwnerEmailDescription checks the setting text does not promise a fallback the code lacks: an empty owner_email sends no picks mail.
func TestOwnerEmailDescription(t *testing.T) {
	b, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Settings struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	d := raw.Settings.Properties["owner_email"].Description
	if strings.Contains(d, "site admin") || !strings.Contains(d, "no picks mail") {
		t.Errorf("owner_email description = %q", d)
	}
}
