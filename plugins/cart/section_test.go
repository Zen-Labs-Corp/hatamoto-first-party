package main

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// parseSection parses sections/<name>.html.
func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).ParseFiles(file)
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

// golden compares got with testdata/<name>.html; CART_UPDATE_GOLDEN=1 rewrites it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	goldenFile(t, name+".html", got)
}

// goldenFile compares got with testdata/<file>; CART_UPDATE_GOLDEN=1 rewrites it.
func goldenFile(t *testing.T, file, got string) {
	t.Helper()
	path := filepath.Join("testdata", file)
	if os.Getenv("CART_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s differs (CART_UPDATE_GOLDEN=1 rewrites it)\n--- got\n%s\n--- want\n%s", path, got, want)
	}
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same rules here: core's banned
// element list, no event handlers, srcdoc, formaction, script URLs, and no
// template action inside a tag outside quotes.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	tag := regexp.MustCompile(`(?i)<\s*([a-z][a-z0-9]*)`)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, m := range tag.FindAllStringSubmatch(src, -1) {
			if slices.Contains(bannedElements, strings.ToLower(m[1])) {
				t.Errorf("%s uses banned element <%s>", file, m[1])
			}
		}
		for _, bad := range []string{"<textarea", "formaction", "srcdoc", "javascript:", "data:", "vbscript:"} {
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
		// Actions sit in text or whole quoted attribute values only.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseSection(t, file)
	}
}

// Every class a section uses is a name of CONTRACT.md (§ 16.3).
func TestSectionClassesInContract(t *testing.T) {
	contract := readFile(t, "CONTRACT.md")
	files, _ := filepath.Glob("sections/*.html")
	class := regexp.MustCompile(`class="([^"]*)"`)
	for _, file := range files {
		for _, m := range class.FindAllStringSubmatch(readFile(t, file), -1) {
			for _, c := range strings.Fields(m[1]) {
				if !strings.Contains(contract, "`"+c+"`") {
					t.Errorf("%s: class %q is not in CONTRACT.md", file, c)
				}
			}
		}
	}
}

// buyFixture builds the buy box content of a product entry.
func buyFixture(t *testing.T, attrs string, stock map[string]int, inCart int) map[string]any {
	t.Helper()
	return buyFixtureLow(t, attrs, stock, inCart, 3)
}

// buyFixtureLow is buyFixture with the low_stock_threshold setting.
func buyFixtureLow(t *testing.T, attrs string, stock map[string]int, inCart, low int) map[string]any {
	t.Helper()
	var e entry
	raw := fmt.Sprintf(`{"id":"p1","schema_slug":"product","name":"Tee","status":"published","path":"/products/tee","attributes":%s}`, attrs)
	if err := jsonInto(raw, &e); err != nil {
		t.Fatal(err)
	}
	pr, ok := parseProduct(e, "GBP")
	if !ok {
		t.Fatal("fixture is not a product")
	}
	return buyContent(pr, stock, settings{Currency: "GBP", NewStock: "sold_out", LowStock: low}, inCart, "")
}

func TestSectionGoldens(t *testing.T) {
	basic := `{"price":20,"option_label":"Colour","variants":[{"key":"moss","label":"Moss","price":14},{"key":"sand","label":"Sand","price":7.5},{"key":"ink","label":"Ink","price":9},{"key":"clay","label":"Clay"}]}`
	stock := map[string]int{"moss": 5, "sand": 2, "ink": 0, "clay": 9}
	golden(t, "cart_buy_basic", renderSection(t, "cart_buy", buyFixture(t, basic, stock, 2)))

	row := func(l, v string) string { return fmt.Sprintf(`{"label":%q,"value":%q}`, l, v) }
	specs := `{"price":20,"specs":[` + row("Material", "Cotton") + `,` + row("Size", "50 x 70 cm") + `,` + row("Care", "Wash at 40") + `]}`
	one := map[string]int{"": 4}
	golden(t, "cart_buy_specs", renderSection(t, "cart_buy", buyFixture(t, specs, one, 0)))

	var many []string
	for i := range 25 {
		many = append(many, row(fmt.Sprintf("L%02d", i), strings.Repeat("v", 130)))
	}
	over := buyFixture(t, `{"price":20,"specs":[`+strings.Join(many, ",")+`]}`, one, 0)
	out := renderSection(t, "cart_buy", over)
	if n := strings.Count(out, `class="cart-specs__row"`); n != 20 {
		t.Errorf("%d spec rows, want 20", n)
	}
	golden(t, "cart_buy_specs_over", out)

	golden(t, "cart_buy_specs_html", renderSection(t, "cart_buy", buyFixture(t, `{"price":20,"specs":[`+row("Note", "<b>x</b>")+`]}`, one, 0)))
	golden(t, "cart_buy_steps", renderSection(t, "cart_buy", buyFixture(t, `{"price":20,"quantity_step":2,"min_per_order":4}`, one, 0)))
}

func TestSectionBuyDetails(t *testing.T) {
	steps := renderSection(t, "cart_buy", buyFixture(t, `{"price":20,"quantity_step":2,"min_per_order":4}`, map[string]int{"": 4}, 0))
	for _, want := range []string{"Sold in 2s", "Minimum 4", `step="2"`, `min="4"`, `name="entry" value="p1"`, `action="/p/cart/add"`} {
		if !strings.Contains(steps, want) {
			t.Errorf("steps box lacks %q", want)
		}
	}
	if !strings.Contains(steps, `value="4"> <span>(steps of 2)</span>`) {
		t.Error("steps box lacks the steps hint after the quantity input")
	}
	for _, want := range []string{`<label>Quantity <input class="cart-buy__qty"`, `(steps of 2)</span></label>`} {
		if !strings.Contains(steps, want) {
			t.Errorf("steps box lacks %q", want)
		}
	}
	if strings.Contains(steps, " id=") {
		t.Error("the quantity label must not use an id: buy boxes repeat on a page")
	}
	plain := renderSection(t, "cart_buy", buyFixture(t, `{"price":20}`, map[string]int{"": 4}, 0))
	if strings.Contains(plain, "steps of") {
		t.Error("a step of 1 shows no hint")
	}
	for _, bad := range []string{"cart-specs", "cart-buy__variants", "cart-buy__incart", "cart-notice", "cart-buy__rule"} {
		if strings.Contains(plain, bad) {
			t.Errorf("plain box has %q", bad)
		}
	}
	soldOut := renderSection(t, "cart_buy", buyFixture(t, `{"price":20}`, map[string]int{}, 0))
	if !strings.Contains(soldOut, "Sold out") || !strings.Contains(soldOut, " disabled>") {
		t.Errorf("sold out box = %s", soldOut)
	}
	one := renderSection(t, "cart_buy", buyFixture(t, `{"price":20,"variants":[{"key":"moss","label":"Moss"}]}`, map[string]int{"moss": 1}, 0))
	if !strings.Contains(one, `name="variant" value="moss">`) || strings.Contains(one, "fieldset") || !strings.Contains(one, "Only 1 left in Moss") {
		t.Errorf("single variant box = %s", one)
	}
}

func TestBuyBoxUsesTheLowStockThreshold(t *testing.T) {
	const attrs = `{"price":20}`
	stock := map[string]int{"": 3}
	if html := renderSection(t, "cart_buy", buyFixtureLow(t, attrs, stock, 0, 1)); strings.Contains(html, "Only 3 left") {
		t.Errorf("threshold 1 still shows 3 left: %s", html)
	}
	if html := renderSection(t, "cart_buy", buyFixtureLow(t, attrs, map[string]int{"": 4}, 0, 5)); !strings.Contains(html, "Only 4 left") {
		t.Errorf("threshold 5 hides 4 left: %s", html)
	}
	if html := renderSection(t, "cart_buy", buyFixtureLow(t, attrs, stock, 0, 0)); strings.Contains(html, "Only") {
		t.Errorf("threshold 0 shows a low-stock line: %s", html)
	}
}
