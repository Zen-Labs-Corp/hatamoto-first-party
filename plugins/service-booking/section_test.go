package main

import (
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// pluginFunc calls a guest func body the way the host does: each template
// argument JSON-encoded.
func pluginFunc(fn func([]json.RawMessage) (string, error)) func(...any) (string, error) {
	return func(args ...any) (string, error) {
		raw := make([]json.RawMessage, len(args))
		for i, a := range args {
			b, err := json.Marshal(a)
			if err != nil {
				return "", err
			}
			raw[i] = b
		}
		return fn(raw)
	}
}

// sectionFuncs is all a plugin template may call: its own funcs and "t". No
// core func (trim, dict, query...) is reachable from a plugin section.
var sectionFuncs = template.FuncMap{
	"plugin_service_booking_menu":       pluginFunc(safe(menuFunc)),
	"plugin_service_booking_team":       pluginFunc(safe(teamFunc)),
	"plugin_service_booking_price_line": pluginFunc(safe(priceLine)),
	"plugin_service_booking_bookable":   pluginFunc(safe(bookable)),
	"plugin_service_booking_staff_line": pluginFunc(safe(staffLine)),
	"t":                                 func(key string, _ ...any) string { return key },
}

// parseSection parses a section file with the plugin's funcs only.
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

// withCatalog primes both snapshots and installs a fake host, so a stray host
// call shows in the returned host's calls.
func withCatalog(t *testing.T, menu []menuItem, team []teamItem) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	menuSnap, menuAt, menuOK = menu, catalogNow(), true
	teamSnap, teamAt, teamOK = team, catalogNow(), true
	t.Cleanup(invalidateCatalog)
	return h
}

// noHostCalls fails when the render touched the host or printed a script.
func noHostCalls(t *testing.T, h *fakeHost, out string) {
	t.Helper()
	if n := len(h.calls) + len(h.entityCalls); n != 0 {
		t.Errorf("render made %d host calls", n)
	}
	if strings.Contains(out, "<script") {
		t.Error("render printed a script")
	}
}

// fixtureMenu is the mockup as buildMenu returns it: Colour, Cuts, then the
// services without a category.
func fixtureMenu() []menuItem {
	return []menuItem{
		{ID: "svc-root", Slug: "root-colour", Path: "/services/root-colour", Name: "Root colour", Category: "Colour",
			Price: "from 68", Time: "1 h 30", Meta: "patch test needed", Bookable: true},
		{ID: "svc-full", Slug: "full-head", Path: "/services/full-head", Name: "Full head highlights", Category: "Colour",
			Price: "from 120", Time: "2 h 30", Meta: "price by hair length", Bookable: true},
		{ID: "svc-gloss", Slug: "gloss", Path: "/services/gloss", Name: "Gloss", Category: "Colour", Price: "38", Time: "45 min", Bookable: true},
		{ID: "svc-cut", Slug: "cut", Path: "/services/cut", Name: "Cut and finish", Category: "Cuts",
			Price: "52 to 64", Time: "1 h", Meta: "Stylist or Senior stylist", Bookable: true},
		{ID: "svc-skin", Slug: "skin-fade", Path: "/services/skin-fade", Name: "Skin fade", Category: "Cuts", Price: "28", Time: "40 min", Bookable: true},
		{ID: "svc-consult", Slug: "consult", Path: "/services/consult", Name: "Consultation", Time: "15 min"},
	}
}

func fixtureTeam() []teamItem {
	return []teamItem{
		{ID: "team-priya", Slug: "priya", Path: "/team/priya", Name: "Priya", Role: "Senior stylist", Specs: "Colour, Curly cuts",
			Days: "Tue to Sat", Photo: "https://img.example/p.jpg", Bookable: true},
		{ID: "team-mia", Slug: "mia", Path: "/team/mia", Name: "Mia"},
	}
}

// A plugin template reaches only the plugin's funcs: a core func must fail to
// parse, so the harness catches one slipping into a section.
func TestSectionsUseOnlyPluginFuncs(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		parseSection(t, file)
	}
	for _, src := range []string{`{{trim "a"}}`, `{{query (dict)}}`} {
		if _, err := template.New("x").Funcs(sectionFuncs).Parse(src); err == nil {
			t.Errorf("%s parsed: the harness would not catch a core func", src)
		}
	}
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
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
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:", "queryparam"} {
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
	}
}

func TestBookButtonService(t *testing.T) {
	h := withCatalog(t, fixtureMenu(), fixtureTeam())
	for _, svc := range []string{"svc-root", "root-colour"} {
		out := renderSection(t, "book_button", map[string]any{"service": svc})
		for _, want := range []string{`<p class="sbk-menu__price">from 68</p>`, `href="/appointments?service=svc-root"`, `>Book</a>`} {
			if !strings.Contains(out, want) {
				t.Errorf("service %q: missing %q in %s", svc, want, out)
			}
		}
		noHostCalls(t, h, out)
	}
}

func TestBookButtonStaff(t *testing.T) {
	h := withCatalog(t, fixtureMenu(), fixtureTeam())
	for _, staff := range []string{"team-priya", "priya"} {
		out := renderSection(t, "book_button", map[string]any{"staff": staff})
		for _, want := range []string{`href="/appointments?staff=team-priya"`, `>Book with Priya</a>`} {
			if !strings.Contains(out, want) {
				t.Errorf("staff %q: missing %q in %s", staff, want, out)
			}
		}
		noHostCalls(t, h, out)
	}
	// Not bookable or unknown: left out of the link.
	for _, staff := range []string{"team-mia", "nobody"} {
		out := renderSection(t, "book_button", map[string]any{"staff": staff})
		if !strings.Contains(out, `href="/appointments"`) || !strings.Contains(out, `>Book</a>`) || strings.Contains(out, "staff=") {
			t.Errorf("staff %q: %s", staff, out)
		}
	}
}

func TestBookButtonBoth(t *testing.T) {
	h := withCatalog(t, fixtureMenu(), fixtureTeam())
	out := renderSection(t, "book_button", map[string]any{"service": "svc-root", "staff": "priya"})
	if !strings.Contains(out, `href="/appointments?service=svc-root&amp;staff=team-priya"`) || !strings.Contains(out, `>Book with Priya</a>`) {
		t.Errorf("both: %s", out)
	}
	noHostCalls(t, h, out)
	out = renderSection(t, "book_button", map[string]any{"service": "svc-root", "staff": "priya", "label": "Reserve"})
	if !strings.Contains(out, `>Reserve</a>`) || strings.Contains(out, "Book with") {
		t.Errorf("label: %s", out)
	}
}

func TestBookButtonNoLink(t *testing.T) {
	h := withCatalog(t, fixtureMenu(), fixtureTeam())
	out := renderSection(t, "book_button", map[string]any{"service": "svc-consult"})
	if strings.Contains(out, "<a") || strings.Contains(out, "sbk-menu__price") {
		t.Errorf("consultation: %s", out)
	}
	for _, content := range []map[string]any{{"service": "nope"}, {"service": 7}} {
		out := renderSection(t, "book_button", content)
		if strings.Contains(out, "<a") {
			t.Errorf("%v: %s", content, out)
		}
	}
	// A zero value is "no service": the plain link.
	for _, content := range []map[string]any{{}, nil, {"service": 0}} {
		out := renderSection(t, "book_button", content)
		if strings.Count(out, "<a") != 1 || !strings.Contains(out, `href="/appointments"`) {
			t.Errorf("%v: %s", content, out)
		}
		noHostCalls(t, h, out)
	}
}

// flipSnapshots makes every other func call read the other snapshot, the way
// concurrent wasm instances with different 15 s snapshots would.
func flipSnapshots(t *testing.T, a, b []menuItem, ta, tb []teamItem) template.FuncMap {
	t.Helper()
	n := 0
	flip := func() {
		n++
		if n%2 == 0 {
			menuSnap, teamSnap = b, tb
		} else {
			menuSnap, teamSnap = a, ta
		}
	}
	fm := template.FuncMap{}
	for k, v := range sectionFuncs {
		fm[k] = v
	}
	menu, team := pluginFunc(safe(menuFunc)), pluginFunc(safe(teamFunc))
	fm["plugin_service_booking_menu"] = func(args ...any) (string, error) { flip(); return menu(args...) }
	fm["plugin_service_booking_team"] = func(args ...any) (string, error) { flip(); return team(args...) }
	return fm
}

func renderWith(t *testing.T, fm template.FuncMap, name string) string {
	t.Helper()
	tpl, err := template.New(name).Funcs(fm).ParseFiles("sections/" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": nil}); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}
