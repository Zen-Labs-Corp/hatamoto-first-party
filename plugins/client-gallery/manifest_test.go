package main

import (
	"encoding/json"
	"os"
	"slices"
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
	if !slices.Equal(m.PageQuery, []string{"set", "photo", "view"}) {
		t.Errorf("page_query = %v", m.PageQuery)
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
