package main

import (
	"encoding/json"
	"os"
	"slices"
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
	if m.Name != "doc-tools" || m.SDK != "^0.30" || m.Version != "0.1.0" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
	if m.Description != wantDescription || len(m.Description) > 160 {
		t.Fatalf("description %q", m.Description)
	}
	if m.EntitySchema != "" || m.UI != nil || len(m.Cron) != 0 {
		t.Fatal("scaffold must declare no entity_schema, ui or cron")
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
