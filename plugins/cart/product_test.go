package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const productJSON = `{"id":"p1","schema_slug":"product","slug":"tee","name":"Tee","status":"published","path":"/products/tee",
 "attributes":{"price":14,"option_label":"Colour","confirm_text":"Thanks","pickup_only":true,"quantity_step":2,"min_per_order":4,"max_per_order":8,
 "variants":[{"key":"moss","label":"Moss","price":14},{"key":"sand","label":"Sand"},{"key":"ink","label":"Ink","price":"15.50"},{"key":"BAD KEY","label":"x"},{"key":"moss","label":"dup"}]}}`

func hostWithProduct(t *testing.T, raw string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(args map[string]any) (string, error) { return raw, nil }
	return h
}

func TestProductParse(t *testing.T) {
	hostWithProduct(t, productJSON)
	p, code := getProduct("p1", "GBP")
	if code != "" {
		t.Fatalf("code %q", code)
	}
	if p.Price != 1400 || p.Path != "/products/tee" || p.OptionLabel != "Colour" || !p.PickupOnly || p.Confirm != "Thanks" {
		t.Errorf("product = %+v", p)
	}
	if p.Rules.Step != 2 || p.Rules.Min != 4 || p.Rules.Max != 8 {
		t.Errorf("rules = %+v", p.Rules)
	}
	want := []variant{{Key: "moss", Label: "Moss", Price: 1400}, {Key: "sand", Label: "Sand", Price: 1400}, {Key: "ink", Label: "Ink", Price: 1550}}
	if len(p.Variants) != len(want) {
		t.Fatalf("variants = %+v", p.Variants)
	}
	for i, v := range want {
		if p.Variants[i] != v {
			t.Errorf("variant %d = %+v want %+v", i, p.Variants[i], v)
		}
	}
}

func TestProductPrices(t *testing.T) {
	for _, c := range []struct {
		price string
		want  int64
		ok    bool
	}{{`7.50`, 750, true}, {`"7.50"`, 750, true}, {`1.005`, 101, true}, {`14`, 1400, true}, {`-1`, 0, false}, {`null`, 0, false}, {`"abc"`, 0, false}} {
		e := entry{ID: "p1", SchemaSlug: "product", Status: "published", Path: "/products/x", Attributes: map[string]any{}}
		var v any
		_ = json.Unmarshal([]byte(c.price), &v)
		e.Attributes["price"] = v
		p, ok := parseProduct(e, "GBP")
		if ok != c.ok || p.Price != c.want {
			t.Errorf("price %s -> %d,%v want %d,%v", c.price, p.Price, ok, c.want, c.ok)
		}
	}
}

func TestProductGone(t *testing.T) {
	for name, raw := range map[string]string{
		"draft":       strings.Replace(productJSON, `"published"`, `"draft"`, 1),
		"not product": strings.Replace(productJSON, `"product"`, `"post"`, 1),
		"no path":     strings.Replace(productJSON, `"/products/tee"`, `""`, 1),
		"no price":    strings.Replace(productJSON, `"price":14,"option`, `"option`, 1),
	} {
		hostWithProduct(t, raw)
		if _, code := getProduct("p1", "GBP"); code != "gone" {
			t.Errorf("%s: code %q want gone", name, code)
		}
	}
	h := newFakeHost(t)
	h.entities = func(map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entity"}
	}
	if _, code := getProduct("p1", "GBP"); code != "gone" {
		t.Errorf("not_found: code %q", code)
	}
	h.entities = nil
	if _, code := getProduct("p1", "GBP"); code != "error" {
		t.Errorf("host error: code %q want error", code)
	}
	before := h.entityCalls
	for _, id := range []string{"", "a b", "x/y", strings.Repeat("a", 65), "p1'; --"} {
		if _, code := getProduct(id, "GBP"); code != "gone" {
			t.Errorf("id %q: code %q", id, code)
		}
	}
	if h.entityCalls != before {
		t.Error("an invalid id reached the host")
	}
}

func TestVariantResolve(t *testing.T) {
	with := product{Price: 1400, Variants: []variant{{Key: "moss", Label: "Moss", Price: 1400}, {Key: "ink", Label: "Ink", Price: 1550}}}
	without := product{Price: 900}
	for _, c := range []struct {
		name string
		p    product
		key  string
		want variant
		code string
	}{
		{"match", with, "ink", variant{Key: "ink", Label: "Ink", Price: 1550}, ""},
		{"unknown", with, "red", variant{}, "unknown"},
		{"empty on variants", with, "", variant{}, "unknown"},
		{"html key", with, "<b>", variant{}, "unknown"},
		{"no variants", without, "", variant{Price: 900}, ""},
		{"key on none", without, "moss", variant{}, "unknown"},
	} {
		v, code := resolveVariant(c.p, c.key)
		if v != c.want || code != c.code {
			t.Errorf("%s: %+v,%q want %+v,%q", c.name, v, code, c.want, c.code)
		}
	}
}

func TestProductSpecs(t *testing.T) {
	var rows []any
	for i := 0; i < 25; i++ {
		rows = append(rows, map[string]any{"label": "L", "value": "V"})
	}
	rows[0] = map[string]any{"label": strings.Repeat("é", 50), "value": "<b>x</b> & y" + strings.Repeat("z", 200)}
	rows[1] = map[string]any{"label": "no value"}
	rows[2] = map[string]any{"label": "n", "value": 5.0}
	rows[3] = map[string]any{"label": " ", "value": "x"}
	got := parseSpecs(rows)
	if len(got) != 20 {
		t.Fatalf("rows = %d want 20", len(got))
	}
	if len([]rune(got[0].Label)) != 40 || len([]rune(got[0].Value)) != 120 || !strings.HasPrefix(got[0].Value, "<b>x</b> & y") {
		t.Errorf("first row = %+v", got[0])
	}
	if parseSpecs(nil) != nil || parseSpecs("x") != nil {
		t.Error("no specs must give none")
	}
}

// An entry with every key of the product schema parses: a renamed key shows up here.
func TestProductEveryKey(t *testing.T) {
	attrs := map[string]any{}
	for _, k := range productKeys {
		attrs[k] = nil
	}
	attrs[kPrice] = 9.5
	attrs[kVariants] = []any{map[string]any{"key": "a", "label": "A"}}
	attrs[kSpecs] = []any{map[string]any{"label": "l", "value": "v"}}
	attrs[kStep], attrs[kMin], attrs[kMaxPerOrder] = 3.0, 6.0, 12.0
	attrs[kOptionLabel], attrs[kConfirm], attrs[kPickupOnly] = "Size", "ok", true
	p, ok := parseProduct(entry{ID: "p", SchemaSlug: "product", Status: "published", Path: "/products/p", Attributes: attrs}, "GBP")
	if !ok || p.Price != 950 || len(p.Variants) != 1 || len(p.Specs) != 1 || p.Rules.Step != 3 || p.Rules.Min != 6 || p.Rules.Max != 12 ||
		p.OptionLabel != "Size" || p.Confirm != "ok" || !p.PickupOnly {
		t.Errorf("product = %+v ok=%v", p, ok)
	}
}

func TestStockRead(t *testing.T) {
	assertGuardWords(t, sqlStock)
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"moss":3,"":0}`, nil }
	st, err := readStock("p1")
	if err != nil || st["moss"] != 3 {
		t.Fatalf("stock = %v, %v", st, err)
	}
	if len(h.calls) != 1 || h.calls[0].sql != sqlStock || h.calls[0].args[0] != "p1" {
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestStockAvailable(t *testing.T) {
	st := map[string]int{"moss": 4, "ink": 0, "free": -1}
	for _, c := range []struct {
		key, setting string
		avail        int
		tracked      bool
	}{
		{"moss", "sold_out", 4, true}, {"moss", "untracked", 4, true}, {"ink", "untracked", 0, true},
		{"free", "sold_out", 0, false}, {"sand", "sold_out", 0, true}, {"sand", "untracked", 0, false}, {"sand", "", 0, true},
	} {
		if a, tr := available(st, c.key, c.setting); a != c.avail || tr != c.tracked {
			t.Errorf("available(%s,%q) = %d,%v want %d,%v", c.key, c.setting, a, tr, c.avail, c.tracked)
		}
	}
}

func TestProductSummaryPlainText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"<p>Soft &amp; warm</p>", "Soft & warm"},
		{"<p>" + strings.Repeat("é", 6000) + "</p>", strings.Repeat("é", 5000)},
	} {
		raw := `{"id":"p1","schema_slug":"product","name":"Tee","status":"published","path":"/products/tee",
		 "attributes":{"price":14,"summary":"` + c.in + `"}}`
		hostWithProduct(t, raw)
		p, code := getProduct("p1", "GBP")
		if code != "" {
			t.Fatal(code)
		}
		if p.Summary != c.want {
			t.Errorf("summary %q (%d runes), want %q", p.Summary, utf8.RuneCountInString(p.Summary), c.want)
		}
	}
}

func TestProductDiscoveryFacts(t *testing.T) {
	long := strings.Repeat("é", 130)
	raw := `{"id":"p1","schema_slug":"product","name":"Tee","status":"published","path":"/products/tee",
	 "url":"https://example.test/products/tee","terms":[{"kind":"category","slug":"tops","name":"Tops"}],
	 "attributes":{"price":14,"brand":"` + long + `","gtin":"12345678","summary":" Soft. ","no_withdrawal":true,
	 "gallery":["https://example.test/a.jpg","https://example.test/b.jpg"],
	 "variants":[{"key":"moss","label":"Moss","gtin":"4006381333931","image":"/media/moss.jpg"},
	  {"key":"sand","label":"Sand","gtin":"123","image":"javascript:alert(1)"}]}}`
	hostWithProduct(t, raw)
	p, code := getProduct("p1", "GBP")
	if code != "" {
		t.Fatal(code)
	}
	if utf8.RuneCountInString(p.Brand) != 120 || p.GTIN != "12345678" || p.Summary != "Soft." || !p.NoWithdrawal {
		t.Errorf("product = %+v", p)
	}
	if p.Image != "https://example.test/a.jpg" || p.URL != "https://example.test/products/tee" || len(p.Terms) != 1 || p.Terms[0].Name != "Tops" {
		t.Errorf("image %q url %q terms %v", p.Image, p.URL, p.Terms)
	}
	if x := p.VarExtra["moss"]; x.GTIN != "4006381333931" || x.Image != "/media/moss.jpg" {
		t.Errorf("moss = %+v", x)
	}
	if _, ok := p.VarExtra["sand"]; ok {
		t.Errorf("sand keeps invalid facts: %+v", p.VarExtra["sand"])
	}
	for _, bad := range []any{"//x/y.jpg", "javascript:alert(1)", "/a b.jpg", []any{}, nil} {
		if got := imageRef(bad); got != "" {
			t.Errorf("imageRef(%v) = %q", bad, got)
		}
	}
	rel := strings.Replace(raw, "https://example.test/products/tee", "/products/tee", 1)
	hostWithProduct(t, rel)
	if p, _ := getProduct("p1", "GBP"); p.URL != "" {
		t.Errorf("relative url kept: %q", p.URL)
	}
}

func TestPriceRange(t *testing.T) {
	if lo, hi := (product{Price: 500}).priceRange(); lo != 500 || hi != 500 {
		t.Errorf("plain = %d %d", lo, hi)
	}
	p := product{Price: 500, Variants: []variant{{Key: "a", Label: "A", Price: 900}, {Key: "b", Label: "B", Price: 400}, {Key: "c", Label: "C", Price: 700}}}
	if lo, hi := p.priceRange(); lo != 400 || hi != 900 {
		t.Errorf("variants = %d %d", lo, hi)
	}
}

const tableRows = `{"options":[{"name":"Size","values":["S","M"]},{"name":"Colour","values":["Red"]}],
 "variants":[{"key":"s-red","option1":"S","option2":"Red","price":null,"sku":"TEE-S","barcode":"4006381333931","weight_g":200,"position":2},
 {"key":"m-red","option1":"M","option2":"Red","price":1900,"compare_at":2400,"oversell":"continue","oversell_text":"Ships in May","position":1}]}`

func TestVariantTableOverridesEntry(t *testing.T) {
	h := hostWithProduct(t, productJSON)
	// No plugin rows: the entry variants are unchanged.
	p, code := getProduct("p1", "GBP")
	if code != "" || p.Table || len(p.Variants) != 3 || p.Variants[0].Key != "moss" {
		t.Fatalf("fallback = %+v, %q", p, code)
	}
	if len(h.variantCalls) != 1 || len(h.calls) != 0 {
		t.Errorf("variant reads %d, other db calls %d", len(h.variantCalls), len(h.calls))
	}
	// Plugin rows win, in position order, NULL price inherits the product's.
	h.variants = func(call) (string, error) { return tableRows, nil }
	p, code = getProduct("p1", "GBP")
	if code != "" || !p.Table || len(p.Variants) != 2 || len(p.Options) != 2 {
		t.Fatalf("table = %+v, %q", p, code)
	}
	if p.Variants[0].Key != "s-red" || p.Variants[0].Label != "S / Red" || p.Variants[0].Price != 1400 {
		t.Errorf("first = %+v", p.Variants[0])
	}
	m := p.Variants[1]
	if m.Price != 1900 || m.CompareAt != 2400 || m.Oversell != oversellContinue || m.OversellText != "Ships in May" || m.Opts != [3]string{"M", "Red", ""} {
		t.Errorf("second = %+v", m)
	}
	if x := p.VarExtra["s-red"]; x.SKU != "TEE-S" || x.GTIN != "4006381333931" || x.WeightG != 200 {
		t.Errorf("extras = %+v", x)
	}
}

func TestVariantTableBaseRow(t *testing.T) {
	p := product{ID: "p1", Price: 500, SKU: "OLD"}
	applyVariantRows(&p, variantRows{Variants: []variantRow{{Key: "", Price: ptr(int64(700)), SKU: "NEW", Oversell: "continue"}}})
	if !p.Table || len(p.Variants) != 0 || p.Price != 700 || p.SKU != "NEW" || p.Base.Oversell != oversellContinue {
		t.Errorf("base row = %+v", p)
	}
}

func TestVariantKindAndPWYW(t *testing.T) {
	h := hostWithProduct(t, productJSON)
	// Entry variants stay physical and fixed price.
	p, _ := getProduct("p1", "GBP")
	for _, v := range p.Variants {
		if v.digital() || v.pwyw() {
			t.Errorf("entry variant %+v must be physical and fixed", v)
		}
	}
	h.variants = func(call) (string, error) {
		return `{"variants":[{"key":"pdf","option1":"PDF","kind":"digital","pwyw_min":500,"pwyw_suggested":1200,"position":1},
 {"key":"print","option1":"Print","kind":"physical","pwyw_min":null,"pwyw_suggested":null,"position":2}]}`, nil
	}
	p, code := getProduct("p1", "GBP")
	if code != "" || len(p.Variants) != 2 {
		t.Fatalf("table = %+v, %q", p, code)
	}
	d, f := p.Variants[0], p.Variants[1]
	if !d.digital() || !d.pwyw() || *d.PWYWMin != 500 || d.PWYWSuggested != 1200 {
		t.Errorf("digital variant = %+v", d)
	}
	if f.digital() || f.pwyw() || f.PWYWSuggested != 0 {
		t.Errorf("physical variant = %+v", f)
	}
	base := product{ID: "p1", Price: 500}
	applyVariantRows(&base, variantRows{Variants: []variantRow{{Key: "", Kind: "digital", PWYWMin: ptr(int64(0))}}})
	if !base.Base.digital() || !base.Base.pwyw() {
		t.Errorf("base = %+v", base.Base)
	}
}

func TestVariantKindGiftCard(t *testing.T) {
	base := product{ID: "p1", Price: 2500}
	applyVariantRows(&base, variantRows{Variants: []variantRow{{Key: "", Kind: "gift_card"}}})
	if !base.Base.giftCard() || base.Base.digital() {
		t.Errorf("base = %+v", base.Base)
	}
	other := product{ID: "p1", Price: 2500}
	applyVariantRows(&other, variantRows{Variants: []variantRow{{Key: "x", Kind: "nope"}}})
	if other.Base.giftCard() || other.Base.digital() {
		t.Errorf("unknown kind must read physical: %+v", other.Base)
	}
}

func ptr[T any](v T) *T { return &v }

func TestVariantReadFailsClosed(t *testing.T) {
	h := hostWithProduct(t, productJSON)
	h.variants = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	if _, code := getProduct("p1", "GBP"); code != "error" {
		t.Errorf("code %q want error", code)
	}
}

func TestVariantReaderSQL(t *testing.T) {
	for name, sql := range map[string]string{"one": sqlVariantsFor, "many": sqlVariantsMany} {
		assertGuardWords(t, sql)
		if !strings.Contains(sql, "archived_at IS NULL") {
			t.Errorf("%s: archived rows must be filtered in SQL", name)
		}
		if strings.Contains(strings.ToLower(sql), "cost") || strings.Contains(sql, ";") {
			t.Errorf("%s: must not select cost and must be one statement", name)
		}
	}
}

// Only variantsFor and variantsForMany set product.Variants after parseProduct
// (the admin Stock list takes the table rows into its own copy), and only parseProduct reads
// the entry list.
func TestOneVariantReader(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	assign := regexp.MustCompile(`\.Variants = `)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if n := strings.Count(text, "parseVariants("); n > 0 && f != "product.go" {
			t.Errorf("%s calls parseVariants", f)
		}
		if assign.MatchString(text) && f != "product.go" && f != "admin_stock.go" {
			t.Errorf("%s assigns .Variants", f)
		}
	}
}

func TestAvailableForOversell(t *testing.T) {
	p := product{Table: true, Variants: []variant{{Key: "c", Oversell: oversellContinue}, {Key: "d"}}}
	stock := map[string]int{"c": 0, "d": 0, "u": -1}
	for _, tc := range []struct {
		key             string
		avail           int
		tracked, backor bool
	}{
		{"c", 0, false, true}, {"d", 0, true, false},
	} {
		avail, tracked, backor := availableFor(p, stock, tc.key, "")
		if avail != tc.avail || tracked != tc.tracked || backor != tc.backor {
			t.Errorf("%s = %d %v %v", tc.key, avail, tracked, backor)
		}
	}
	stock["c"] = 3
	if avail, tracked, backor := availableFor(p, stock, "c", ""); avail != 3 || tracked || backor {
		t.Errorf("covered continue = %d %v %v", avail, tracked, backor)
	}
	base := product{Table: true, Base: variant{Oversell: oversellContinue}}
	if _, tracked, backor := availableFor(base, map[string]int{}, "", ""); tracked || !backor {
		t.Errorf("base row without stock = %v %v", tracked, backor)
	}
	if oversellOf(p, "nope") != "" {
		t.Error("unknown key is not deny by name")
	}
}

func TestSelectionRoundTrip(t *testing.T) {
	values := func(n int) []string {
		var out []string
		for i := 1; i <= n; i++ {
			out = append(out, fmt.Sprintf("v%d", i))
		}
		return out
	}
	for _, opts := range [][]int{{3}, {20, 20}, {2, 3, 20}, {20, 20, 20}} {
		p := product{Table: true}
		for i, n := range opts {
			p.Options = append(p.Options, option{Name: fmt.Sprint("o", i), Values: values(n)})
		}
		seen := map[int]bool{}
		walk := func(i1, i2, i3 int) {
			v := [3]string{"v" + fmt.Sprint(i1), "", ""}
			if len(opts) > 1 {
				v[1] = "v" + fmt.Sprint(i2)
			}
			if len(opts) > 2 {
				v[2] = "v" + fmt.Sprint(i3)
			}
			p.Variants = []variant{{Key: "k", Opts: v}}
			got, code, n := resolveOptions(p, v)
			if code != "" || got.Key != "k" || n < 1 || n > 8000 || seen[n] {
				t.Fatalf("%v %v: %q %d", opts, v, code, n)
			}
			seen[n] = true
			if back, ok := selectionOf(p, n); !ok || back != v {
				t.Fatalf("selectionOf(%d) = %v %v, want %v", n, back, ok, v)
			}
		}
		last := func(i int) int {
			if i < len(opts) {
				return opts[i]
			}
			return 1
		}
		for a := 1; a <= last(0); a++ {
			for b := 1; b <= last(1); b++ {
				for c := 1; c <= last(2); c++ {
					walk(a, b, c)
				}
			}
		}
	}
	p := product{Options: []option{{Name: "A", Values: []string{"x"}}}}
	for _, n := range []int{0, -1, 2, 8001} {
		if _, ok := selectionOf(p, n); ok {
			t.Errorf("selectionOf(%d) is ok", n)
		}
	}
}
