package main

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// A kit that sets quotes settings is checked against the schema with the
// defaults merged in, so the empty default of notify_email must be valid.
func TestNotifyEmailSchemaAcceptsEmptyDefault(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Schema struct {
			Properties map[string]struct {
				Format  string `json:"format"`
				Pattern string `json:"pattern"`
				Default any    `json:"default"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	p := m.Schema.Properties["notify_email"]
	if p.Format != "" {
		t.Fatalf("notify_email format %q rejects its empty default", p.Format)
	}
	re, err := regexp.Compile(p.Pattern)
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]bool{"": true, "owner@example.com": true, "owner": false, "a b@example.com": false, "@": false} {
		if re.MatchString(v) != want {
			t.Errorf("notify_email %q: match %v, want %v", v, !want, want)
		}
	}
}
