package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// loadKitProps reads the properties of the directory kit's listing schema. The
// plugin is also built alone, without the kits folder: then the test skips.
func loadKitProps(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "kits", "directory", "listing.schema.json"))
	if os.IsNotExist(err) {
		t.Skip("kit schema not present (plugin built alone)")
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema struct {
			Properties map[string]any `json:"properties"`
		} `json:"schema"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Schema.Properties) == 0 {
		t.Fatal("kit schema has no properties")
	}
	return doc.Schema.Properties
}

// checkValue walks one schema node and returns what the value breaks. It knows
// only the keywords the schema uses: type, enum, pattern, maxLength, maxItems,
// minItems, items, properties and required.
func checkValue(path string, sch map[string]any, v any) []string {
	var errs []string
	fail := func(format string, a ...any) { errs = append(errs, path+": "+fmt.Sprintf(format, a...)) }
	if typ, ok := sch["type"].(string); ok {
		okType := false
		switch typ {
		case "string":
			_, okType = v.(string)
		case "boolean":
			_, okType = v.(bool)
		case "number", "integer":
			_, okType = v.(float64)
		case "array":
			_, okType = v.([]any)
		case "object":
			_, okType = v.(map[string]any)
		}
		if !okType {
			return append(errs, path+": want type "+typ+fmt.Sprintf(", got %T", v))
		}
	}
	if enum, ok := sch["enum"].([]any); ok && !slices.Contains(enum, v) {
		fail("%v not in %v", v, enum)
	}
	if str, ok := v.(string); ok {
		if p, ok := sch["pattern"].(string); ok && !regexp.MustCompile(p).MatchString(str) {
			fail("%q does not match %s", str, p)
		}
		if n, ok := sch["maxLength"].(float64); ok && float64(utf8.RuneCountInString(str)) > n {
			fail("longer than %v characters", n)
		}
	}
	if list, ok := v.([]any); ok {
		if n, ok := sch["maxItems"].(float64); ok && float64(len(list)) > n {
			fail("more than %v items", n)
		}
		if n, ok := sch["minItems"].(float64); ok && float64(len(list)) < n {
			fail("fewer than %v items", n)
		}
		if item, ok := sch["items"].(map[string]any); ok {
			for i, it := range list {
				errs = append(errs, checkValue(fmt.Sprintf("%s[%d]", path, i), item, it)...)
			}
		}
	}
	if m, ok := v.(map[string]any); ok {
		props, _ := sch["properties"].(map[string]any)
		for k, pv := range m {
			if ps, ok := props[k].(map[string]any); ok {
				errs = append(errs, checkValue(path+"."+k, ps, pv)...)
			}
		}
		if req, ok := sch["required"].([]any); ok {
			for _, r := range req {
				if _, has := m[r.(string)]; !has {
					fail("missing %v", r)
				}
			}
		}
	}
	return errs
}

// checkAttrs validates entry attributes after a JSON round trip, so a []string
// reaches the check as the []any core sees.
func checkAttrs(props map[string]any, attrs map[string]any) []string {
	raw, err := json.Marshal(attrs)
	if err != nil {
		return []string{err.Error()}
	}
	var seen map[string]any
	if err := json.Unmarshal(raw, &seen); err != nil {
		return []string{err.Error()}
	}
	var errs []string
	for k, v := range seen {
		ps, ok := props[k].(map[string]any)
		if !ok {
			errs = append(errs, k+": not a property of the schema")
			continue
		}
		errs = append(errs, checkValue(k, ps, v)...)
	}
	if site, ok := seen["website"].(string); ok && !strings.HasPrefix(site, "http") {
		errs = append(errs, "website: not an http(s) url")
	}
	return errs
}

func TestSubmitFormMatchesKitSchema(t *testing.T) {
	props := loadKitProps(t)
	s := defaultSettings()

	form := bizForm(url.Values{
		"area": {catD}, "address": {strings.Repeat("é", 150)}, "phone": {"01632 960 411"}, "website": {"https://example.com/x"},
		"hours_0_opens": {"09:00"}, "hours_1_opens": {"09:00"}, "hours_2_opens": {"09:00"}, "hours_3_opens": {"09:00"},
		"hours_4_opens": {"09:00"}, "hours_5_opens": {"10:00"},
		"hours_0_closes": {"17:00"}, "hours_1_closes": {"17:00"}, "hours_2_closes": {"17:00"}, "hours_3_closes": {"17:00"},
		"hours_4_closes": {"17:00"}, "hours_5_closes": {"13:00"}, "hours_6_closed": {"on"},
	})
	sub, w := readBizForm(s, form)
	if w != "" {
		t.Fatal(w)
	}
	for _, key := range []string{"area", "address_line", "hours", "categories", "website"} {
		if sub.Attrs[key] == nil {
			t.Fatalf("form payload lacks %s: %v", key, sub.Attrs)
		}
	}
	if errs := checkAttrs(props, filterSubmit(s, sub.Attrs)); len(errs) > 0 {
		t.Errorf("new-entry payload: %v", errs)
	}

	// The edit grid's hours.
	s.SuggestFields = []string{"hours"}
	grid := readSuggestForm(s, form, nil)
	if errs := checkAttrs(props, grid); len(errs) > 0 || grid["hours"] == nil {
		t.Errorf("grid hours %v: %v", grid["hours"], errs)
	}

	// A submission stored by 0.13.0.
	var stored map[string]any
	if err := json.Unmarshal([]byte(`{"area":"`+catD+`","hours":[{"day":"Monday","opens":"09:00","closes":"17:00"},{"day":"Sunday","closed":true}]}`), &stored); err != nil {
		t.Fatal(err)
	}
	if errs := checkAttrs(props, filterSubmit(defaultSettings(), stored)); len(errs) > 0 {
		t.Errorf("stored 0.13.0 payload: %v", errs)
	}

	// The check itself: the old shapes must fail.
	if errs := checkAttrs(props, stored); len(errs) < 2 {
		t.Errorf("old shapes passed the schema check: %v", errs)
	}
}
