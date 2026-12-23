package main

import (
	"encoding/json"
	"os"
	"testing"
)

// areaServed and provider are valid on Service, not on the Thing core falls
// back to, so the service-area schema must declare its JSON-LD type.
func TestServiceAreaSettingsType(t *testing.T) {
	raw, err := os.ReadFile("kit-schemas/service-area.settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s["schema_org_type"] != "Service" {
		t.Errorf("schema_org_type = %q, want Service", s["schema_org_type"])
	}
	if s["url_pattern"] != "/areas/{slug}" {
		t.Errorf("url_pattern = %q", s["url_pattern"])
	}
}
