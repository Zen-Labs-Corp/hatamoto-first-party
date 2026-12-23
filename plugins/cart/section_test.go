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

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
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

// The notice section carries an optional one-button form, set from code only;
// without one its output is what it always was.
func TestSectionNoticeForm(t *testing.T) {
	plain := renderSection(t, "cart_notice", map[string]any{"text": "Added to your cart."})
	if plain != `<p class="cart cart-notice">Added to your cart.</p>` {
		t.Errorf("a notice without a form changed: %q", plain)
	}
	tok := "0123456789abcdef0123456789abcdef"
	html := renderSection(t, "cart_notice", map[string]any{"text": "Stop these emails?",
		"form": map[string]any{"action": actionPrefix + routeUnsubscribe, "t": tok, "button": "Unsubscribe"}})
	for _, want := range []string{`action="/p/cart/remind/unsubscribe"`, `<input type="hidden" name="t" value="` + tok + `">`, `<button class="cart-button" type="submit">Unsubscribe</button>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, `method="get"`) || !strings.Contains(html, `method="post"`) {
		t.Error("the form is not a POST")
	}
	golden(t, "cart_notice_form", html)
	// A value is escaped, never markup.
	esc := renderSection(t, "cart_notice", map[string]any{"text": "x", "form": map[string]any{"action": "/p/cart/alert/confirm", "t": `"><script>`, "button": "<b>"}})
	if strings.Contains(esc, "<script>") || strings.Contains(esc, "<b>") {
		t.Errorf("form values are not escaped: %s", esc)
	}
}

// optionFixture is a table product with the given options; every pair of
// values is a variant, priced 10 + its position, the first with a compare-at.
func optionFixture(t *testing.T, opts []option) product {
	t.Helper()
	p := product{ID: "p1", Name: "Tee", Path: "/products/tee", Price: 1000, Table: true, Options: opts,
		Rules: cartmath.ParseRules(nil, nil, nil)}
	var walk func(i int, vals [3]string)
	walk = func(i int, vals [3]string) {
		if i == len(opts) {
			n := len(p.Variants) + 1
			v := variant{Key: fmt.Sprintf("v%d", n), Price: int64(1000 + n*100), Opts: vals, Position: n,
				Label: strings.Join(slices.DeleteFunc(slices.Clone(vals[:]), func(s string) bool { return s == "" }), " / ")}
			if n == 1 {
				v.CompareAt = 2400
			}
			p.Variants = append(p.Variants, v)
			return
		}
		for _, val := range opts[i].Values {
			vals[i] = val
			walk(i+1, vals)
		}
	}
	walk(0, [3]string{})
	return p
}

func TestSectionOptionGoldens(t *testing.T) {
	set := settings{Currency: "GBP", NewStock: "sold_out", LowStock: 3}
	small := optionFixture(t, []option{{Name: "Colour", Values: []string{"Sand", "Ink"}}, {Name: "Size", Values: []string{"S", "M"}}})
	// Sand/M is sold out, so is no other pair of Ink.
	stock := map[string]int{"v1": 2, "v2": 0, "v3": 5, "v4": 0}
	golden(t, "cart_buy_options", renderSection(t, "cart_buy", buyContent(small, stock, set, 0, "")))

	twelve := optionFixture(t, []option{{Name: "Colour", Values: []string{"Sand", "Ink"}}, {Name: "Size", Values: []string{"S", "M", "L", "XL", "2XL", "3XL"}}})
	if len(twelve.Variants) != 12 {
		t.Fatalf("%d variants", len(twelve.Variants))
	}
	golden(t, "cart_buy_options_pairs", renderSection(t, "cart_buy", buyContentFor(twelve, map[string]int{}, settings{Currency: "GBP", NewStock: "untracked"}, 0, "", 0)))

	// More than 12 variants: the groups stay, the pairs table goes.
	many := optionFixture(t, []option{{Name: "Size", Values: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13"}}})
	html := renderSection(t, "cart_buy", buyContent(many, map[string]int{}, settings{Currency: "GBP", NewStock: "untracked"}, 0, ""))
	if strings.Contains(html, "cart-pairs") || !strings.Contains(html, "cart-opt__group") {
		t.Errorf("13 variants: %s", html)
	}
	for _, bad := range []string{"<script", "onchange", "cart-buy__variants"} {
		if strings.Contains(html, bad) {
			t.Errorf("options box has %q", bad)
		}
	}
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

// The selected pair's stock line says how many are in stock, the low-stock
// wording is kept, and the pairs table has a stock cell per row.
func TestSectionOptionStockLine(t *testing.T) {
	set := settings{Currency: "GBP", NewStock: "sold_out", LowStock: 3}
	p := optionFixture(t, []option{{Name: "Colour", Values: []string{"Sand", "Ink"}}, {Name: "Size", Values: []string{"S", "M"}}})
	// Sand / S 6, Sand / M 2 (low), Ink / S sold out, Ink / M not counted
	stock := map[string]int{"v1": 6, "v2": 2, "v3": 0}
	set.NewStock = "untracked"
	html := renderSection(t, "cart_buy", buyContent(p, stock, set, 0, ""))
	for _, want := range []string{
		`<p class="cart-buy__stock">Sand / S: 6 in stock</p>`,
		`<th scope="row">Sand / S</th><td>£11</td><td>6 in stock</td>`,
		`<th scope="row">Sand / M</th><td>£12</td><td>Only 2 left</td>`,
		`<th scope="row">Ink / S, sold out</th><td>£13</td><td>Sold out</td>`,
		`<th scope="row">Ink / M</th><td>£14</td><td></td>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %q in\n%s", want, html)
		}
	}
	// a pair that is not counted shows no stock line; a low one keeps its wording
	if html := renderSection(t, "cart_buy", buyContent(p, map[string]int{"v1": 2}, set, 0, "")); !strings.Contains(html, "Only 2 left in Sand / S") || strings.Contains(html, "in stock</p>") {
		t.Errorf("low stock line: %s", html)
	}
	if html := renderSection(t, "cart_buy", buyContent(p, map[string]int{}, set, 0, "")); strings.Contains(html, "cart-buy__stock") {
		t.Errorf("untracked pair has a stock line: %s", html)
	}
}

// A continue variant at zero shows its own note (else the plain word) in the
// stock line when selected and in its row of the pairs table.
func TestSectionOptionBackorderNote(t *testing.T) {
	set := settings{Currency: "GBP", NewStock: "sold_out", LowStock: 3}
	p := optionFixture(t, []option{{Name: "Size", Values: []string{"S", "M", "L"}}})
	p.Variants[1].Oversell, p.Variants[1].OversellText = oversellContinue, "Ships from 20 Jan"
	p.Variants[2].Oversell = oversellContinue
	// S sold out, M and L continue at zero: M is the first pair that can be bought
	html := renderSection(t, "cart_buy", buyContent(p, map[string]int{"v1": 0, "v2": 0, "v3": 0}, set, 0, ""))
	for _, want := range []string{
		`<p class="cart-buy__stock">Ships from 20 Jan</p>`,
		`<th scope="row">M</th><td>£12</td><td>Ships from 20 Jan</td>`,
		`<th scope="row">L</th><td>£13</td><td>Back-ordered</td>`,
		`<th scope="row">S, sold out</th><td>£11</td><td>Sold out</td>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %q in\n%s", want, html)
		}
	}
	// stock left: the count, not the note
	if html := renderSection(t, "cart_buy", buyContent(p, map[string]int{"v1": 0, "v2": 5, "v3": 0}, set, 0, "")); !strings.Contains(html, `<td>5 in stock</td>`) || strings.Contains(html, "<td>Ships from 20 Jan</td>") || !strings.Contains(html, `>M: 5 in stock</p>`) {
		t.Errorf("continue variant with stock: %s", html)
	}
}

// collectionFixtureCards are n product cards named P01...
func collectionFixtureCards(n int) []productCard {
	var cards []productCard
	for i := 1; i <= n; i++ {
		c := productCard{Title: fmt.Sprintf("P%02d", i), URL: fmt.Sprintf("/products/p%02d", i), Price: "£10"}
		if i == 1 {
			c.Compare = "£12"
		}
		if i == 2 {
			c.Stock = "Only 2 left"
		}
		cards = append(cards, c)
	}
	return cards
}

func TestSectionCollectionList(t *testing.T) {
	out := renderSection(t, "cart_collection", collectionListContent([]collectionCard{
		{Title: "All products", Slug: "all", Count: 12, HasCount: true},
		{Title: "Knit & wool", Description: "Warm <things>", Slug: "knit-wool", Count: 1, HasCount: true},
		{Title: "Later", Slug: "later"},
	}))
	golden(t, "cart_collection_list", out)
}

func TestSectionCollectionEmpty(t *testing.T) {
	c := collection{Slug: "summer", Title: "Summer", Kind: kindRules}
	v := collectionView{Sort: sortNew, Page: 1}
	golden(t, "cart_collection_empty", renderSection(t, "cart_collection", collectionContent(c, v, nil, nil, 0, 1, "GBP")))
	// An empty section prints nothing at all.
	if out := renderSection(t, "cart_collection", map[string]any{}); out != "" {
		t.Errorf("no content gave %q", out)
	}
}

func TestSectionCollectionFiltered(t *testing.T) {
	c := collection{Slug: "summer", Title: "Summer", Description: "Light & bright", Kind: kindRules}
	v := collectionView{Min: 1000, Max: 5000, Avail: true, Opts: []optPair{{1, "Red"}, {2, "S,M"}}, Sort: sortPriceAsc, Page: 1, Filtered: true}
	groups := []optGroup{{Pos: 1, Label: "Colour", Values: []string{"Red", "Blue"}}, {Pos: 2, Label: "Size", Values: []string{"S,M", "L"}}}
	out := renderSection(t, "cart_collection", collectionContent(c, v, groups, collectionFixtureCards(2), 2, 1, "GBP"))
	golden(t, "cart_collection_filtered", out)
	if strings.Contains(out, "<script") || strings.Contains(out, "onchange") {
		t.Error("the filter needs no script")
	}
}

func TestSectionCollectionPaged(t *testing.T) {
	c := collection{Slug: "summer", Title: "Summer", Kind: kindRules}
	v := collectionView{Sort: sortNew, Page: 5}
	out := renderSection(t, "cart_collection", collectionContent(c, v, nil, collectionFixtureCards(3), 200, 9, "GBP"))
	golden(t, "cart_collection_paged", out)
}

func TestSectionCollectionManual(t *testing.T) {
	c := collection{Slug: "picks", Title: "Our picks", Kind: kindManual}
	v := collectionView{Sort: sortManual, Page: 1}
	out := renderSection(t, "cart_collection", collectionContent(c, v, nil, collectionFixtureCards(3), 3, 1, "GBP"))
	golden(t, "cart_collection_manual", out)
	if !strings.Contains(out, `<option value="manual" selected>`) {
		t.Error("manual order is not the selected sort")
	}
}

// A pay what you want variant shows the minimum and a name your price field
// with the suggested amount as decimal text.
func TestSectionPWYWField(t *testing.T) {
	var e entry
	if err := jsonInto(`{"id":"p1","schema_slug":"product","name":"Zine","status":"published","path":"/products/zine","attributes":{"price":12}}`, &e); err != nil {
		t.Fatal(err)
	}
	pr, ok := parseProduct(e, "GBP")
	if !ok {
		t.Fatal("fixture is not a product")
	}
	applyVariantRows(&pr, variantRows{Variants: []variantRow{{Key: "", Kind: "digital", PWYWMin: ptr(int64(500)), PWYWSuggested: ptr(int64(1200))}}})
	set := settings{Currency: "GBP", NewStock: "untracked", LowStock: 3}
	html := renderSection(t, "cart_buy", buyContent(pr, map[string]int{}, set, 0, ""))
	golden(t, "cart_buy_pwyw", html)
	for _, want := range []string{`From £5.00`, `Name your price (minimum 5.00)`, `name="pwyw" value="12.00"`, `inputmode="decimal"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	// No suggestion: the field starts at the minimum.
	pr.Base.PWYWSuggested = 0
	if html := renderSection(t, "cart_buy", buyContent(pr, map[string]int{}, set, 0, "")); !strings.Contains(html, `value="5.00"`) {
		t.Errorf("html = %s", html)
	}
	// A fixed price product has no field.
	if html := renderSection(t, "cart_buy", buyFixture(t, `{"price":20}`, map[string]int{"": 4}, 0)); strings.Contains(html, "pwyw") {
		t.Errorf("fixed price product shows the field:\n%s", html)
	}
}

// A product that sells gift cards shows the recipient fields beside the amount
// choice; any other product does not.
func TestSectionGiftCardFields(t *testing.T) {
	var e entry
	if err := jsonInto(`{"id":"p1","schema_slug":"product","name":"Gift card","status":"published","path":"/products/gift-card","attributes":{"price":25}}`, &e); err != nil {
		t.Fatal(err)
	}
	pr, ok := parseProduct(e, "GBP")
	if !ok {
		t.Fatal("fixture is not a product")
	}
	row := func(key, label string, price int64, kind string) variantRow {
		return variantRow{Key: key, Option1: label, Price: ptr(price), Kind: kind, Position: len(key)}
	}
	rows := variantRows{
		Options:  []option{{Name: "Amount", Values: []string{"25", "50", "100"}}},
		Variants: []variantRow{row("a", "25", 2500, "gift_card"), row("bb", "50", 5000, "gift_card"), row("ccc", "100", 10000, "gift_card")},
	}
	applyVariantRows(&pr, rows)
	set := settings{Currency: "GBP", NewStock: "untracked", LowStock: 3}
	html := renderSection(t, "cart_buy", buyContent(pr, map[string]int{}, set, 0, ""))
	golden(t, "cart_buy_giftcard", html)
	for _, want := range []string{`name="gc_to"`, `type="email"`, `name="gc_msg" maxlength="500"`, `name="gc_on" min="2027-01-01" max="2028-01-01"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	// One physical variant among them hides the fields.
	rows.Variants[2].Kind = ""
	applyVariantRows(&pr, rows)
	if html := renderSection(t, "cart_buy", buyContent(pr, map[string]int{}, set, 0, "")); strings.Contains(html, "gc_to") {
		t.Errorf("mixed product shows the fields:\n%s", html)
	}
	if html := renderSection(t, "cart_buy", buyFixture(t, `{"price":20}`, map[string]int{"": 4}, 0)); strings.Contains(html, "gc_") {
		t.Errorf("plain product shows the fields:\n%s", html)
	}
}
