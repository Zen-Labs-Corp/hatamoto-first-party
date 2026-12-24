package main

import (
	"encoding/json"
	"testing"
)

func TestCoursePaidSettings(t *testing.T) {
	m := loadManifest(t)
	var schema struct {
		Properties map[string]struct {
			Type      string `json:"type"`
			Default   any    `json:"default"`
			WriteOnly bool   `json:"writeOnly"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for key, def := range map[string]bool{"eu_waiver": true, "stripe_tax": false} {
		p, ok := schema.Properties[key]
		if !ok || p.Type != "boolean" || p.Default != def || p.WriteOnly {
			t.Errorf("%s: %+v (present %v)", key, p, ok)
		}
	}
	if !(settings{}).euWaiver() {
		t.Error("eu_waiver must default to on")
	}
	off := false
	if (settings{EUWaiver: &off}).euWaiver() {
		t.Error("explicit false must switch it off")
	}
	var s settings
	if err := json.Unmarshal([]byte(`{"eu_waiver":false,"stripe_tax":true}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.euWaiver() || !s.StripeTax {
		t.Errorf("decoded %+v", s)
	}
}
