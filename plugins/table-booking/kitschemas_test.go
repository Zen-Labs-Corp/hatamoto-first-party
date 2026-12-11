package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestKitSchemas: kit-schemas/<slug>.json is contract/<slug>.json .schema and
// <slug>.settings.json its .settings, so scripts/check-kit.sh checks a kit's
// types against the same files the contract fixes. kit-schemas/ is never packed.
func TestKitSchemas(t *testing.T) {
	slugs := []string{"menu", "experience", "space", "table-booking-page"}
	for _, slug := range slugs {
		var c struct {
			Schema   any `json:"schema"`
			Settings any `json:"settings"`
		}
		if err := json.Unmarshal([]byte(readFile(t, "contract/"+slug+".json")), &c); err != nil {
			t.Fatalf("contract/%s.json: %v", slug, err)
		}
		for file, want := range map[string]any{"kit-schemas/" + slug + ".json": c.Schema, "kit-schemas/" + slug + ".settings.json": c.Settings} {
			var got any
			if err := json.Unmarshal([]byte(readFile(t, file)), &got); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s differs from contract/%s.json", file, slug)
			}
		}
	}
	entries, err := os.ReadDir("kit-schemas")
	if err != nil || len(entries) != 2*len(slugs) {
		t.Errorf("kit-schemas/ holds %d files (%v), want %d", len(entries), err, 2*len(slugs))
	}
}

// TestNoPackedSchemas: core installs every packaged schemas/<slug>.json as a
// content type; the kit owns these types, so they live in kit-schemas/.
func TestNoPackedSchemas(t *testing.T) {
	if _, err := os.Stat("schemas"); !os.IsNotExist(err) {
		t.Errorf("schemas/ exists (%v): the entry schemas live in kit-schemas/", err)
	}
}
