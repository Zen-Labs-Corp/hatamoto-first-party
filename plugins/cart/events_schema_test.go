package main

import (
	"encoding/json"
	"regexp"
	"sort"
	"testing"
)

var allowedSchemaKeys = map[string]bool{
	"type": true, "properties": true, "required": true, "items": true,
	"enum": true, "maxLength": true, "x-personal": true,
}

var personalFieldName = regexp.MustCompile(`^(name|first_name|last_name|phone|address|line1|line2|city|postal_code|country|review_token|ship_.*)$`)

// walkSchema checks every keyword and property name below one schema node and
// returns the paths of the properties marked x-personal.
func walkSchema(t *testing.T, path string, node map[string]any) []string {
	t.Helper()
	var personal []string
	for k, v := range node {
		if !allowedSchemaKeys[k] {
			t.Errorf("%s: keyword %q is not allowed", path, k)
		}
		if k == "x-personal" && v == true {
			personal = append(personal, path)
		}
	}
	if props, ok := node["properties"].(map[string]any); ok {
		for name, sub := range props {
			if personalFieldName.MatchString(name) {
				t.Errorf("%s.%s: field must not be in an event", path, name)
			}
			if m, ok := sub.(map[string]any); ok {
				personal = append(personal, walkSchema(t, path+"."+name, m)...)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		personal = append(personal, walkSchema(t, path+"[]", items)...)
	}
	return personal
}

func TestEmitsSchemas(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	var names []string
	var personal []string
	for _, e := range m.Emits {
		names = append(names, e.Name)
		raw, err := json.Marshal(e.Schema)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > 8192 {
			t.Errorf("%s: schema is %d bytes", e.Name, len(raw))
		}
		var node map[string]any
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatal(err)
		}
		if node["type"] != "object" {
			t.Errorf("%s: root type %v", e.Name, node["type"])
		}
		personal = append(personal, walkSchema(t, e.Name, node)...)
	}
	sort.Strings(names)
	want := []string{"cart.purchase", "cart.refunded", "cart.review_requested", "cart.shipped"}
	if len(names) != len(want) {
		t.Fatalf("emits %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("emits %v, want %v", names, want)
		}
	}
	sort.Strings(personal)
	if len(personal) != 2 || personal[0] != "cart.purchase.email" || personal[1] != "cart.shipped.tracking_url" {
		t.Fatalf("x-personal fields %v, want cart.purchase.email and cart.shipped.tracking_url", personal)
	}
}
