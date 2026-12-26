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

func TestManifestIsValidForTheSDK(t *testing.T) {
	m := loadManifest(t)
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	if m.Name != "fixtures" || m.SDK != "^0.27" || m.Version != "0.1.0" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
}

func TestManifestSDKMatchesGoMod(t *testing.T) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`hatamoto\.dev/sdk v0\.(\d+)\.\d+(-rc\.\d+)?`).FindSubmatch(mod)
	if m == nil {
		t.Fatal("go.mod has no hatamoto.dev/sdk requirement")
	}
	if want := "^0." + string(m[1]); loadManifest(t).SDK != want {
		t.Fatalf("plugin.json sdk %q, go.mod requires %q", loadManifest(t).SDK, want)
	}
}

func TestEntityFieldsMatchSchema(t *testing.T) {
	var man struct {
		EntitySchema string   `json:"entity_schema"`
		EntityFields []string `json:"entity_fields"`
	}
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatal(err)
	}
	if man.EntitySchema != "match" {
		t.Fatalf("entity_schema %q", man.EntitySchema)
	}
	if len(man.EntityFields) > 16 {
		t.Fatalf("%d entity_fields, core allows 16", len(man.EntityFields))
	}
	raw, err = os.ReadFile("schemas/match.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Order      []string                   `json:"x-hm-order"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range schema.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fields := slices.Clone(man.EntityFields)
	slices.Sort(fields)
	if !slices.Equal(keys, fields) {
		t.Fatalf("schema properties %v, entity_fields %v", keys, fields)
	}
	if !slices.Equal(schema.Order, man.EntityFields) {
		t.Fatalf("x-hm-order %v, entity_fields %v", schema.Order, man.EntityFields)
	}
}

func TestManifestPermissions(t *testing.T) {
	m := loadManifest(t)
	got := make([]string, len(m.Permissions))
	for i, p := range m.Permissions {
		got[i] = string(p)
	}
	want := []string{"settings", "entities.write.own", "db", "kv", "entities.read", "mail.send", "log"}
	if !slices.Equal(got, want) {
		t.Fatalf("permissions %v, want %v", got, want)
	}
	for _, bad := range []string{"http.fetch", "data.seal", "site.scripts"} {
		if slices.Contains(got, bad) {
			t.Errorf("permission %q must not be declared", bad)
		}
	}
}

func TestManifestSettings(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var man struct {
		Settings struct {
			Properties map[string]struct {
				Default any `json:"default"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range man.Settings.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"default_duration_minutes", "mail_from_name", "timezone"}; !slices.Equal(keys, want) {
		t.Fatalf("settings %v, want %v", keys, want)
	}
	p := man.Settings.Properties
	if p["timezone"].Default != "" || p["default_duration_minutes"].Default != float64(105) || p["mail_from_name"].Default != "" {
		t.Fatalf("defaults %+v", p)
	}
	if strings.Contains(string(raw), "writeOnly") {
		t.Fatal("plugin.json has writeOnly")
	}
}

var p1Routes = []string{
	"GET /admin/status",
	"GET /admin/seasons", "POST /admin/seasons", "POST /admin/seasons/{id}/delete",
	"GET /admin/competitions", "POST /admin/competitions", "POST /admin/competitions/{id}/delete",
	"GET /admin/divisions", "POST /admin/divisions", "POST /admin/divisions/{id}/delete",
	"GET /admin/sides", "POST /admin/sides", "POST /admin/sides/{id}/delete",
	"GET /admin/matches", "POST /admin/matches", "POST /admin/matches/{id}/delete",
	"POST /admin/import/dry-run", "POST /admin/import/commit",
	"POST /admin/generate/preview", "POST /admin/generate", "GET /admin/jobs/{id}",
}

// isOwnerOnly: the delete routes declare no roles, so the host default (the owner) applies.
func isOwnerOnly(key string) bool { return strings.HasSuffix(key, "/delete") }

func TestManifestRoutes(t *testing.T) {
	m := loadManifest(t)
	if m.UI == nil || m.UI.Title != "Fixtures" || !slices.Equal(m.UI.Roles, []string{"owner", "editor"}) {
		t.Fatalf("ui %+v", m.UI)
	}
	var got []string
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		got = append(got, key)
		if r.Public {
			t.Errorf("%s is public", key)
		}
		if isOwnerOnly(key) {
			if len(r.Roles) != 0 {
				t.Errorf("%s carries roles %v", key, r.Roles)
			}
		} else if !slices.Equal(r.Roles, []string{"owner", "editor"}) {
			t.Errorf("%s roles %v", key, r.Roles)
		}
	}
	if !slices.Equal(got, p1Routes) {
		t.Fatalf("routes %v, want %v", got, p1Routes)
	}
}

// TestManifestWasmExports: exports_wasip1.go declares one export for every
// handled hook, and nothing else. A missing one makes core skip the hook.
func TestManifestWasmExports(t *testing.T) {
	raw, err := os.ReadFile("exports_wasip1.go")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, match := range regexp.MustCompile(`(?m)^//go:wasmexport (\w+)$`).FindAllStringSubmatch(string(raw), -1) {
		got = append(got, match[1])
	}
	if want := []string{"http_handle", "on_cron_maintain", "on_entity_updated", "on_entity_deleted"}; !slices.Equal(got, want) {
		t.Fatalf("exports %v, want %v", got, want)
	}
}

func TestManifestCron(t *testing.T) {
	m := loadManifest(t)
	if len(m.Cron) != 1 || m.Cron[0].Name != "maintain" || m.Cron[0].Every != "1h" {
		t.Fatalf("cron %+v, want exactly maintain every 1h", m.Cron)
	}
	if len(m.Limits.HookTimeoutsMS) != 0 {
		t.Fatalf("hook_timeouts_ms %v: the 7 s batch budget fits the default", m.Limits.HookTimeoutsMS)
	}
}
