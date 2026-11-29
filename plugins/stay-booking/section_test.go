package main

import (
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// sectionFuncs stubs the plugin's template funcs, which only the host defines.
var sectionFuncs = template.FuncMap{
	"plugin_stay_booking_search_date": func(string) string { return "2027-01-02" },
	"plugin_stay_booking_from_price":  func(string) string { return "from EUR 139" },
}

// parseSection parses sections/<name>.html with the stub funcs.
func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).Funcs(sectionFuncs).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderSection renders section-<name> with the given content.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	var sb strings.Builder
	err := parseSection(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": content})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here. Forms with a
// relative action and inline style are allowed by the host.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(strings.ToLower(src), bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		define := "section-" + strings.TrimSuffix(filepath.Base(file), ".html")
		if !strings.Contains(src, `{{define "`+define+`"}}`) {
			t.Errorf("%s does not define %s", file, define)
		}
		// Printing actions sit in text or whole quoted attribute values only.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseSection(t, file)
	}
}

// renderRoomFromPrice renders section-room_from_price with dot, using a stub
// that mirrors the real func: "" for "", a price otherwise.
func renderRoomFromPrice(t *testing.T, dot any) string {
	t.Helper()
	tpl, err := template.New("room_from_price.html").Funcs(template.FuncMap{
		"plugin_stay_booking_from_price": func(s string) string {
			if s == "" {
				return ""
			}
			return "from EUR 139 (" + s + ")"
		},
	}).ParseFiles("sections/room_from_price.html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-room_from_price", dot); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(sb.String())
}

func TestRoomFromPriceSection(t *testing.T) {
	got := renderRoomFromPrice(t, map[string]any{"Type": "room_from_price", "Content": map[string]any{"room": "r1"}})
	if want := `<p class="sb sb-from-price">from EUR 139 (r1)</p>`; got != want {
		t.Errorf("id: got %q, want %q", got, want)
	}
	got = renderRoomFromPrice(t, map[string]any{"Content": map[string]any{"room": "/rooms/garden-double"}})
	if want := `<p class="sb sb-from-price">from EUR 139 (/rooms/garden-double)</p>`; got != want {
		t.Errorf("path: got %q, want %q", got, want)
	}
	for name, dot := range map[string]any{
		"no content":  map[string]any{"Type": "room_from_price"},
		"nil content": map[string]any{"Content": nil},
		"no room":     map[string]any{"Content": map[string]any{}},
		"empty room":  map[string]any{"Content": map[string]any{"room": ""}},
	} {
		if got := renderRoomFromPrice(t, dot); got != "" {
			t.Errorf("%s: got %q, want nothing", name, got)
		}
	}
}
