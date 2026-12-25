package main

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func loadManifest(t *testing.T) (sdk.Manifest, []byte) {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m sdk.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m, raw
}

// TestManifestSDKValidate runs the manifest through the validation core
// applies at load, so a manifest core would refuse fails the build.
func TestManifestSDKValidate(t *testing.T) {
	m, _ := loadManifest(t)
	if err := m.Validate(); err != nil {
		t.Errorf("core would refuse this manifest: %v", err)
	}
	if len(m.Runs) == 0 {
		t.Error("the manifest decoded without runs")
	}
}

func TestManifestPermissions(t *testing.T) {
	m, _ := loadManifest(t)
	want := []string{"builder.data", "db", "entities.read", "mail.send", "settings", "site.scripts"}
	got := make([]string, 0, len(m.Permissions))
	for _, p := range m.Permissions {
		got = append(got, string(p))
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("permissions = %v, want %v", got, want)
	}
}

func TestManifestShape(t *testing.T) {
	m, raw := loadManifest(t)
	if len(m.PagePaths) != 5 {
		t.Errorf("page_paths = %d, want 5", len(m.PagePaths))
	}
	if len(m.Runs) != 1 || len(m.Runs[0].Inputs) != 16 {
		t.Errorf("want one run with 16 inputs, got %+v", m.Runs)
	}
	if len(m.Routes) != 17 {
		t.Errorf("routes = %d, want 17", len(m.Routes))
	}
	if strings.Contains(string(raw), "\"cookies\"") {
		t.Error("manifest declares cookies; stars live in the browser only")
	}
	for _, p := range m.Permissions {
		if p == "builder.island" {
			t.Error("builder.island must not be requested")
		}
	}
	if m.SDK != "^0.36" {
		t.Errorf("sdk = %q, want ^0.36", m.SDK)
	}
	crons := map[string]string{}
	for _, c := range m.Cron {
		crons[c.Name] = c.Every
	}
	if want := map[string]string{"index": "1h", "mail": "5m", "tidy": "24h"}; !reflect.DeepEqual(crons, want) {
		t.Errorf("cron = %v, want %v", crons, want)
	}
	if want := []string{"session_when", "session_speakers", "speaker_sessions", "session_info", "session_ics", "speaker_session_url", "cfp_open"}; !reflect.DeepEqual(m.Funcs, want) {
		t.Errorf("funcs = %v, want %v", m.Funcs, want)
	}
	for _, f := range m.Funcs {
		if m.Limits.HookTimeoutsMS["func_"+f] == 0 {
			t.Errorf("func %s has no timeout", f)
		}
	}
	if want := []string{"day", "track", "token", "cfp", "f"}; !reflect.DeepEqual(m.PageQuery, want) {
		t.Errorf("page_query = %v, want %v", m.PageQuery, want)
	}
	if m.Version != "0.1.1" {
		t.Errorf("version = %q, want 0.1.1", m.Version)
	}
	if m.RenderPage != nil {
		t.Error("page sections are not part of this release")
	}
	if re := regexp.MustCompile(`(?i)confer` + `ence|meet` + `up|sum` + `mit`); re.Match(raw) {
		t.Errorf("manifest names a vertical: %s", re.Find(raw))
	}
	if regexp.MustCompile(`writeOnly`).Match(raw) {
		t.Error("no setting is write-only")
	}
}

// The host passes If-None-Match to the routes only when the manifest names it;
// without it agenda.ics can never answer 304.
func TestManifestRequestHeaders(t *testing.T) {
	m, _ := loadManifest(t)
	if want := []string{"If-None-Match"}; !reflect.DeepEqual(m.RequestHeaders, want) {
		t.Errorf("request_headers = %v, want %v", m.RequestHeaders, want)
	}
}

func TestManifestSettingsDescribed(t *testing.T) {
	_, raw := loadManifest(t)
	var doc struct {
		Schema struct {
			Properties map[string]struct {
				Title       string `json:"title"`
				Description string `json:"description"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if n := len(doc.Schema.Properties); n != 24 {
		t.Errorf("settings = %d, want the 24 contract keys", n)
	}
	for k, p := range doc.Schema.Properties {
		if p.Title == "" || p.Description == "" {
			t.Errorf("setting %q needs a title and a description", k)
		}
	}
}

// TestReadmeListsTheRequestedPermissions keeps the README bullets in step with
// the manifest: one bullet per requested permission, none for others.
func TestReadmeListsTheRequestedPermissions(t *testing.T) {
	m, _ := loadManifest(t)
	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	section := regexp.MustCompile(`(?s)## Permissions\n(.*?)\n## `).FindSubmatch(raw)
	if section == nil {
		t.Fatal("README has no Permissions section")
	}
	var got []string
	for _, b := range regexp.MustCompile("(?m)^- `([^`]+)`").FindAllSubmatch(section[1], -1) {
		got = append(got, string(b[1]))
	}
	var want []string
	for _, p := range m.Permissions {
		want = append(want, string(p))
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("README permissions %v, manifest %v", got, want)
	}
}
