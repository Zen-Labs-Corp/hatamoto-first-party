package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const wantDescription = "Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds."

func loadManifest(t *testing.T, path string) sdk.Manifest {
	t.Helper()
	raw, err := os.ReadFile(path)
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
	m := loadManifest(t, "plugin.json")
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	if ok, err := sdk.Satisfies("0.30.0", m.SDK); !ok || err != nil {
		t.Fatalf("Satisfies(0.30.0, %q) = %v, %v", m.SDK, ok, err)
	}
	if m.Name != "cart" || m.SDK != "^0.30" || m.Version != "0.1.0" {
		t.Fatalf("name %q sdk %q version %q", m.Name, m.SDK, m.Version)
	}
	if m.Description != wantDescription || len(m.Description) > 200 || strings.ContainsAny(m.Description, "\"\\|&") {
		t.Fatalf("description %q", m.Description)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^require hatamoto\.dev/sdk v0\.30\.\d+$`).Match(mod) {
		t.Fatal("go.mod must require hatamoto.dev/sdk v0.30.x")
	}
}

// The plugin never declares entity_schema: it would force entities.write.own.
func TestNoEntitySchema(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	if m.EntitySchema != "" || len(m.EntityFields) != 0 {
		t.Fatal("cart must not declare entity_schema or entity_fields")
	}
}

// A packaged schemas/product.json would be installed as a content type and
// clash with the kit-owned product type.
func TestNoShippedSchemas(t *testing.T) {
	if _, err := os.Stat("schemas"); !os.IsNotExist(err) {
		t.Fatalf("schemas/ must not exist (err %v)", err)
	}
}
