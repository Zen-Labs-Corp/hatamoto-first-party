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

const wantDescription = "Reader tools for documentation: instant search, page feedback and a Markdown copy of every doc page."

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

func TestManifestValidAndCompatible(t *testing.T) {
	m := loadManifest(t)
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	if ok, err := sdk.Satisfies("0.30.0", m.SDK); !ok || err != nil {
		t.Fatalf("Satisfies(0.30.0, %q) = %v, %v", m.SDK, ok, err)
	}
	if m.Name != "doc-tools" || m.SDK != "^0.30" || m.Version != "0.1.1" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
	if m.Description != wantDescription || len(m.Description) > 160 {
		t.Fatalf("description %q", m.Description)
	}
	if m.EntitySchema != "" {
		t.Fatalf("entity_schema %q, want none", m.EntitySchema)
	}
	if m.UI == nil || m.UI.Title != "Feedback" {
		t.Fatalf("ui %+v, want title Feedback", m.UI)
	}
	if len(m.Cron) != 1 || m.Cron[0].Name != "gc" || m.Cron[0].Every != "24h" {
		t.Fatalf("cron %+v, want one gc every 24h", m.Cron)
	}
	if m.Limits.MemoryPages != 256 || m.Limits.MaxInstances != 4 ||
		!maps.Equal(m.Limits.HookTimeoutsMS, map[string]uint64{"http_handle": 10000, "on_cron_gc": 10000}) {
		t.Fatalf("limits %+v", m.Limits)
	}
	if strings.ContainsAny(m.Description, `"\|&`) {
		t.Fatalf("description %q has a character the registry refuses", m.Description)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil || !strings.Contains(string(mod), "hatamoto.dev/sdk v0.30.0") {
		t.Fatalf("go.mod must pin hatamoto.dev/sdk v0.30.0 (err %v)", err)
	}
}

func TestManifestPermissionsAndHeaders(t *testing.T) {
	m := loadManifest(t)
	got := slices.Clone(m.Permissions)
	slices.Sort(got)
	if want := []string{"db", "entities.read", "kv", "log", "settings"}; !slices.Equal(got, want) {
		t.Fatalf("permissions %v, want %v", got, want)
	}
	if want := []string{"sec-fetch-site"}; !slices.Equal(m.RequestHeaders, want) {
		t.Fatalf("request_headers %v, want %v", m.RequestHeaders, want)
	}
	if len(m.AllowedHosts) != 0 || len(m.Cookies) != 0 {
		t.Fatalf("allowed_hosts %v cookies %v, want none", m.AllowedHosts, m.Cookies)
	}
	for _, banned := range []string{"menus.read", "client.key", "site.scripts", "http.fetch"} {
		if slices.Contains(m.Permissions, banned) {
			t.Fatalf("permission %s must not be requested", banned)
		}
	}
}

func TestManifestRoutes(t *testing.T) {
	m := loadManifest(t)
	want := map[string]bool{
		"GET /search":         true,
		"GET /md":             true,
		"POST /feedback":      true,
		"GET /ping":           true,
		"GET /admin/feedback": false,
	}
	if len(m.Routes) != len(want) {
		t.Fatalf("%d routes, want %d", len(m.Routes), len(want))
	}
	for _, r := range m.Routes {
		pub, ok := want[r.Method+" "+r.Path]
		if !ok {
			t.Fatalf("unexpected route %s %s", r.Method, r.Path)
		}
		if r.Public != pub || len(r.Roles) != 0 {
			t.Fatalf("route %s %s: public %v roles %v", r.Method, r.Path, r.Public, r.Roles)
		}
	}
}

func TestManifestSettings(t *testing.T) {
	m := loadManifest(t)
	var schema struct {
		Properties map[string]struct {
			Default any      `json:"default"`
			Minimum *float64 `json:"minimum"`
			Maximum *float64 `json:"maximum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Properties) != 3 {
		t.Fatalf("settings %v, want 3 keys", schema.Properties)
	}
	if p := schema.Properties["schema_slug"]; p.Default != "doc" {
		t.Fatalf("schema_slug default %v", p.Default)
	}
	p := schema.Properties["feedback_retention_days"]
	if p.Default != float64(180) || p.Minimum == nil || *p.Minimum != 1 || p.Maximum == nil || *p.Maximum != 730 {
		t.Fatalf("feedback_retention_days %+v", p)
	}
	if p := schema.Properties["feedback_comment"]; p.Default != true {
		t.Fatalf("feedback_comment default %v", p.Default)
	}
}

// A packaged schemas/doc.json would be installed as a content type and clash
// with the docs kit, which owns `doc`.
func TestNoShippedSchemas(t *testing.T) {
	if _, err := os.Stat("schemas"); !os.IsNotExist(err) {
		t.Fatalf("schemas/ must not exist (err %v)", err)
	}
}

// The plugin answers routes and the gc cron only: no render hook.
func TestExportsHaveNoRenderHook(t *testing.T) {
	raw, err := os.ReadFile("exports_wasip1.go")
	if err != nil {
		t.Fatal(err)
	}
	got := regexp.MustCompile(`(?m)^//go:wasmexport (\S+)$`).FindAllStringSubmatch(string(raw), -1)
	var names []string
	for _, m := range got {
		names = append(names, m[1])
	}
	if want := []string{"http_handle", "on_cron_gc"}; !slices.Equal(names, want) {
		t.Fatalf("exports %v, want %v", names, want)
	}
}
