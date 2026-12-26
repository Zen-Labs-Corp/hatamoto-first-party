package main

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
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
