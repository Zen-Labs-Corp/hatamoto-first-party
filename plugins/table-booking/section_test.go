package main

import (
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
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
// core func (fromJSON, dict, split...) is reachable from a plugin section.
var sectionFuncs = template.FuncMap{
	"plugin_table_booking_menu_board":       pluginFunc(boardFunc),
	"plugin_table_booking_menu":             pluginFunc(indexed(menuFunc)),
	"plugin_table_booking_menu_section":     pluginFunc(indexed(sectionFunc)),
	"plugin_table_booking_menu_item":        pluginFunc(indexed(itemFunc)),
	"plugin_table_booking_menu_allergen":    pluginFunc(indexed(allergenFunc)),
	"plugin_table_booking_space_cards":      pluginFunc(spaceCardsFunc),
	"plugin_table_booking_space":            pluginFunc(spaceFunc),
	"plugin_table_booking_experience_cards": pluginFunc(expCardsFunc),
	"plugin_table_booking_experience":       pluginFunc(expFunc),
	"t":                                     func(key string, _ ...any) string { return key },
}

func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).Funcs(sectionFuncs).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderSection renders section-<name> with the given content and section ID.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	var sb strings.Builder
	data := map[string]any{"ID": "sec1", "Content": content}
	if err := parseSection(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, data); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// withBoard primes the snapshot and installs a fake host, so a stray host
// call shows in the returned host's calls.
func withBoard(t *testing.T, b boardView) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	primeBoard(t, b)
	orig := boardLoader
	boardLoader = func() (boardView, error) { return b, nil }
	t.Cleanup(func() { boardLoader = orig })
	return h
}

var styleBlock = regexp.MustCompile(`(?s)<style>.*?</style>`)

// markup is out without its style blocks, for checks on what is printed.
func markup(out string) string { return styleBlock.ReplaceAllString(out, "") }

func noHostCalls(t *testing.T, h *fakeHost, out string) {
	t.Helper()
	if n := len(h.calls) + len(h.entityCalls); n != 0 {
		t.Errorf("render made %d host calls", n)
	}
	if strings.Contains(out, "<script") {
		t.Error("render printed a script")
	}
}

func fixtureBoard(settings boardSettings) boardView {
	items := []any{
		map[string]any{"name": "Leek soup", "description": "With chives", "price": "5.50", "section": "Starters",
			"diets": []any{"vegan", "gluten_free"}, "allergens": []any{"celery"}},
		map[string]any{"name": "Cheese plate", "price": "9", "section": "Starters", "diets": []any{"vegetarian"}, "allergens": []any{"sesame", "milk"}},
		map[string]any{"name": "Stew", "price": "14.00", "section": "Mains", "sold_out": true, "photo": "/uploads/stew.jpg"},
	}
	es := []entry{
		{Slug: "lunch", Name: "Lunch", Status: "published", UpdatedAt: "2026-12-18T15:40:00Z",
			Attributes: map[string]any{"items": items, "served": "Tue to Sat", "notes": "Ask for the daily special"}},
		{Slug: "dinner", Name: "Dinner", Status: "published", PublishedAt: "2026-12-01T00:00:00Z",
			Attributes: map[string]any{"items": []any{map[string]any{"name": "Fish", "price": "21"}}}},
	}
	return buildBoard(es, settings, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
}

func euSettings() boardSettings {
	return boardSettings{List: "eu14", Currency: "EUR", Loc: time.UTC}
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here. Inline style
// is allowed by the host and used by the board.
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
		for _, bad := range []string{"<textarea", "<script", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:",
			"fromjson", "{{dict", "{{split", "{{trim"} {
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
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseSection(t, file)
	}
}

func TestSectionBoardTabsPanelsAndChips(t *testing.T) {
	h := withBoard(t, fixtureBoard(euSettings()))
	out := renderSection(t, "menu_board", nil)
	noHostCalls(t, h, out)
	for _, want := range []string{
		`<a class="tb-tab" href="#lunch">Lunch</a>`, `<a class="tb-tab" href="#dinner">Dinner</a>`,
		`id="lunch"`, `id="dinner"`, `<h2 id="tb-h-lunch">Lunch</h2>`,
		`<h3 class="tb-sec__name">Starters</h3>`, `<h3 class="tb-sec__name">Mains</h3>`,
		`Leek soup`, `With chives`, `€5.50`, `€9`, `€14`, `Tue to Sat`, `Updated Fri 18 Dec, 15:40`, `Ask for the daily special`,
		`tb-d-vegan tb-d-vegetarian tb-d-gluten_free`,
		`<fieldset class="tb-chips">`, `name="tb-diet-sec1" value="all" checked>`,
		`class="tb-f-vegan"`, `class="tb-f-vegetarian"`, `class="tb-f-gluten_free"`,
		`.tb-chip:has(input:focus-visible)`, `.tb-chips{display:none`, `@supports selector(:has(a))`,
		`Food allergies? Please ask us before you order.`, `href="/allergens">Allergen guide</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if n := strings.Count(out, `class="tb-tab"`); n != 2 {
		t.Errorf("%d tab links, want 2", n)
	}
	if n := strings.Count(out, `<section class="tb-panel"`); n != 2 {
		t.Errorf("%d panels, want 2", n)
	}
	if n := strings.Count(out, `name="tb-diet-sec1"`); n != 4 {
		t.Errorf("%d radios share the name, want 4", n)
	}
	for _, d := range []string{"vegan", "vegetarian", "gluten_free"} {
		rule := `.tb-board:has(.tb-f-` + d + `:checked) .tb-item:not(.tb-d-` + d + `)`
		if !strings.Contains(out, rule) {
			t.Errorf("style lacks the %s filter rule", d)
		}
	}
	if strings.Contains(markup(out), "tb-checked") {
		t.Error("the last-checked line needs a date")
	}
	if !strings.Contains(out, `<img class="tb-item__photo" src="/uploads/stew.jpg" alt=""`) {
		t.Error("the photo is missing")
	}
}

func TestSectionBoardAllergenWords(t *testing.T) {
	withBoard(t, fixtureBoard(euSettings()))
	out := renderSection(t, "menu_board", nil)
	if !strings.Contains(out, `<span class="tb-vh">Allergens: </span>Celery</span>`) || !strings.Contains(out, `</span>Milk, Sesame</span>`) {
		t.Errorf("allergens are not printed as words in eu14 order: %s", markup(out))
	}
}

func TestSectionBoardAllergenOrderUS(t *testing.T) {
	s := euSettings()
	s.List = "us9"
	es := []entry{{Slug: "m", Name: "M", Status: "published", Attributes: map[string]any{"items": []any{
		map[string]any{"name": "Bun", "allergens": []any{"celery", "wheat", "milk"}},
	}}}}
	withBoard(t, buildBoard(es, s, time.Now()))
	if out := renderSection(t, "menu_board", nil); !strings.Contains(out, `</span>Milk, Wheat, Celery</span>`) {
		t.Errorf("us9 order not applied: %s", out)
	}
}

func TestSectionBoardSoldOut(t *testing.T) {
	withBoard(t, fixtureBoard(euSettings()))
	out := renderSection(t, "menu_board", nil)
	if !strings.Contains(out, `<li class="tb-item tb-is-soldout">`) || !strings.Contains(out, `<span class="tb-soldout">Sold out</span>`) {
		t.Errorf("sold out item is not marked: %s", out)
	}
	if n := strings.Count(out, `<span class="tb-soldout">`); n != 1 {
		t.Errorf("%d sold out words, want 1", n)
	}
}

func TestSectionBoardWineListShowsNoChips(t *testing.T) {
	es := []entry{{Slug: "wine", Name: "Wine list", Status: "published", Attributes: map[string]any{"items": []any{
		map[string]any{"name": "Rosso", "description": "Dry, red", "price": "28", "section": "Red", "allergens": []any{"sulphites"}},
		map[string]any{"name": "Bianco", "description": "Crisp", "price": "26", "section": "White", "allergens": []any{"sulphites"}},
	}}}}
	h := withBoard(t, buildBoard(es, euSettings(), time.Now()))
	out := renderSection(t, "menu_board", nil)
	noHostCalls(t, h, out)
	if strings.Contains(out, `class="tb-chips"`) || strings.Contains(out, `tb-f-all`) {
		t.Error("a menu without diets must not show chips")
	}
	for _, want := range []string{"Rosso", "Dry, red", "€28", "Sulphites", `class="tb-item__price"`, `class="tb-item__desc"`} {
		if !strings.Contains(out, want) {
			t.Errorf("wine list lacks %q", want)
		}
	}
}

func TestSectionBoardNoticeAndChecked(t *testing.T) {
	s := euSettings()
	s.Notice, s.CheckedOn = "Tell us about any allergy.", "2026-12-18"
	withBoard(t, fixtureBoard(s))
	out := renderSection(t, "menu_board", nil)
	for _, want := range []string{`<p class="tb-notice">Tell us about any allergy.</p>`, `<p class="tb-checked">Allergen info last checked 18 Dec 2026.</p>`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(out, "Food allergies?") {
		t.Error("the default notice replaced the owner's notice")
	}
}

func TestSectionBoardKeyURL(t *testing.T) {
	withBoard(t, fixtureBoard(euSettings()))
	if out := renderSection(t, "menu_board", map[string]any{"key_url": "/info/allergens"}); !strings.Contains(out, `href="/info/allergens">Allergen guide</a>`) {
		t.Error("key_url is not used")
	}
	if out := renderSection(t, "menu_board", map[string]any{"key_url": "-"}); strings.Contains(markup(out), "tb-guide") {
		t.Error(`key_url "-" must hide the link`)
	}
}

func TestSectionAllergenKey(t *testing.T) {
	for list, want := range map[string]struct {
		n     int
		first string
		last  string
	}{"eu14": {14, "Celery", "Sulphur dioxide and sulphites"}, "us9": {9, "Milk", "Sesame"}} {
		s := euSettings()
		s.List = list
		h := withBoard(t, fixtureBoard(s))
		out := renderSection(t, "menu_board", map[string]any{"show": "allergens"})
		noHostCalls(t, h, out)
		if n := strings.Count(out, "<li>"); n != want.n {
			t.Errorf("%s key lists %d labels, want %d", list, n, want.n)
		}
		if !strings.Contains(out, "<li>"+want.first+"</li>") || !strings.Contains(out, "<li>"+want.last+"</li>") {
			t.Errorf("%s key lacks %q or %q", list, want.first, want.last)
		}
		for _, no := range []string{"tb-tab", "tb-chips", "tb-panel", "tb-guide", "tb-checked"} {
			if strings.Contains(markup(out), no) {
				t.Errorf("%s key holds %s", list, no)
			}
		}
		if !strings.Contains(out, "Food allergies? Please ask us before you order.") {
			t.Errorf("%s key lacks the default notice", list)
		}
	}
	s := euSettings()
	s.CheckedOn = "2026-12-18"
	withBoard(t, fixtureBoard(s))
	if out := renderSection(t, "menu_board", map[string]any{"show": "allergens"}); !strings.Contains(out, "Allergen info last checked 18 Dec 2026.") {
		t.Error("the key lacks the checked line")
	}
}

func TestSectionEmptyBoardRendersNothing(t *testing.T) {
	h := withBoard(t, buildBoard(nil, euSettings(), time.Now()))
	out := renderSection(t, "menu_board", nil)
	noHostCalls(t, h, out)
	if strings.TrimSpace(out) != "" {
		t.Errorf("an empty board printed %q", out)
	}
}

func TestSectionHostErrorRendersNothing(t *testing.T) {
	newFakeHost(t)
	invalidateBoard()
	t.Cleanup(invalidateBoard)
	tpl := parseSection(t, "sections/menu_board.html")
	var sb strings.Builder
	// The count func fails; html/template surfaces the error, the host prints "".
	err := tpl.ExecuteTemplate(&sb, "section-menu_board", map[string]any{"ID": "x"})
	if err == nil {
		t.Error("a failing count func must fail the render so the host serves no-store")
	}
}

func TestSectionNoActionsInStyle(t *testing.T) {
	raw := readFile(t, "sections/menu_board.html")
	for _, m := range regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindAllStringSubmatch(raw, -1) {
		if strings.Contains(m[1], "{{") {
			t.Error("an action sits inside a <style> element")
		}
	}
}

// Core blanks a failed func and counts consecutive failures per func; three
// pause it for 30 s. An edit in the middle of an item must not give one func
// that many in a row: the board is checked between pairs of item calls.
func TestSectionMidRenderChangeStaysUnderTheFuncBreaker(t *testing.T) {
	before := fixtureBoard(euSettings())
	s := euSettings()
	s.Notice = "Changed"
	after := fixtureBoard(s)
	withBoard(t, before)
	cur := before
	boardLoader = func() (boardView, error) { return cur, nil }

	type streak struct{ run, worst int }
	streaks := map[string]*streak{}
	funcs := template.FuncMap{"t": sectionFuncs["t"]}
	itemCalls := 0
	for name, fn := range sectionFuncs {
		if name == "t" {
			continue
		}
		st := &streak{}
		streaks[name] = st
		call := fn.(func(...any) (string, error))
		funcs[name] = func(args ...any) (string, error) {
			if name == "plugin_table_booking_menu_item" {
				if itemCalls++; itemCalls == 2 { // the first item's diets
					cur = after
					invalidateBoard()
				}
			}
			out, err := call(args...)
			if err != nil {
				if st.run++; st.run > st.worst {
					st.worst = st.run
				}
				return "", nil
			}
			st.run = 0
			return out, nil
		}
	}
	tpl, err := template.New("menu_board.html").Funcs(funcs).ParseFiles("sections/menu_board.html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-menu_board", map[string]any{"ID": "x", "Content": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if itemCalls < 2 {
		t.Fatalf("the change never happened (%d item calls)", itemCalls)
	}
	for name, st := range streaks {
		if st.worst >= 3 {
			t.Errorf("%s failed %d times in a row; core pauses a func at 3", name, st.worst)
		}
	}
	if streaks["plugin_table_booking_menu_item"].worst == 0 {
		t.Error("the change was not noticed")
	}
}
