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

const description = "Table and experience booking with deposits or card guarantees, private-space enquiries, gift cards and menus with diet tags, paid through your own Stripe."

type manifestFile struct {
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	SDK            string   `json:"sdk"`
	Description    string   `json:"description"`
	Permissions    []string `json:"permissions"`
	AllowedHosts   []string `json:"allowed_hosts"`
	RequestHeaders []string `json:"request_headers"`
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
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
	if m.Name != "table-booking" || m.Version != "0.1.0" {
		t.Errorf("name %q version %q", m.Name, m.Version)
	}
	got := regexp.MustCompile(`hatamoto\.dev/sdk v(\d+\.\d+\.\d+)`).FindStringSubmatch(readFile(t, "go.mod"))
	if m.SDK != "^0.30" || got == nil || !strings.HasPrefix(got[1], "0.30.") {
		t.Errorf("sdk range %q, go.mod %q", m.SDK, got)
	}
	want := []string{"builder.data", "data.seal", "db", "entities.read", "http.fetch", "log", "mail.send", "settings"}
	if perms := slices.Sorted(slices.Values(m.Permissions)); !slices.Equal(perms, want) {
		t.Errorf("permissions = %v, want %v", perms, want)
	}
	if !slices.Equal(m.AllowedHosts, []string{"api.stripe.com"}) {
		t.Errorf("allowed_hosts = %v, want only api.stripe.com", m.AllowedHosts)
	}
	if !slices.Equal(m.RequestHeaders, []string{"stripe-signature"}) {
		t.Errorf("request_headers = %v, want only stripe-signature", m.RequestHeaders)
	}
	if m.Description != description {
		t.Errorf("description = %q", m.Description)
	}
	if n := len(m.Description); n < 20 || n > 160 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Errorf("description length %d or forbidden character", n)
	}
}

// TestManifestScaffoldOnly pins what this scaffold does not declare yet. The
// table-booking-scaffold part replaces this test when it declares them.
func TestManifestScaffoldOnly(t *testing.T) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"page_paths", "page_query", "routes", "cron", "settings_schema", "funcs", "ui"} {
		if _, ok := raw[key]; ok {
			t.Errorf("plugin.json declares %q before the scaffold part", key)
		}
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

// TestContractLinesHintOnArray pins the "lines" widget hint to the includes
// array itself. On the items it is ignored and the field renders as tags.
func TestContractLinesHintOnArray(t *testing.T) {
	for _, slug := range []string{"experience", "space"} {
		var ct struct {
			Schema struct {
				Properties map[string]struct {
					Hint  string `json:"x-hm-field"`
					Items struct {
						Hint string `json:"x-hm-field"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"schema"`
		}
		if err := json.Unmarshal([]byte(readFile(t, "contract/"+slug+".json")), &ct); err != nil {
			t.Fatal(err)
		}
		inc := ct.Schema.Properties["includes"]
		if inc.Hint != "lines" || inc.Items.Hint != "" {
			t.Errorf("%s includes: array hint %q, items hint %q, want lines on the array only", slug, inc.Hint, inc.Items.Hint)
		}
	}
}
