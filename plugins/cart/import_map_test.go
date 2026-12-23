package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// readImportFixture reads a fixture the way the page does: a header, the rows
// and the CSV line each row starts on.
func readImportFixture(t *testing.T, name string) ([]string, [][]string, []int) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	var all [][]string
	var lines []int
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		line, _ := r.FieldPos(0)
		all = append(all, rec)
		lines = append(lines, line)
	}
	if len(all) < 2 {
		t.Fatalf("%s: no rows", name)
	}
	return all[0], all[1:], lines[1:]
}

func importProductBySlug(ps []importProduct, slug string) *importProduct {
	for i := range ps {
		if ps[i].Slug == slug {
			return &ps[i]
		}
	}
	return nil
}

func skipSummary(ss []importSkip) string {
	var out []string
	for _, s := range ss {
		out = append(out, fmt.Sprintf("%d:%s:%s", s.Line, s.Ref, s.Reason))
	}
	return strings.Join(out, "|")
}

func countVariants(ps []importProduct) int {
	n := 0
	for _, p := range ps {
		n += len(p.Variants)
	}
	return n
}

func TestImportMapShopifyFixture(t *testing.T) {
	h, rows, lines := readImportFixture(t, "import_shopify.csv")
	ps, skips := mapImport(sourceShopify, h, rows, lines, "EUR")
	if len(ps) != 6 || countVariants(ps) != 16 {
		t.Fatalf("products %d variants %d", len(ps), countVariants(ps))
	}
	want := "16:ceramic-mug:archived|17:mystery-box:no title|18:enamel-pin:price 3,50 is not a number"
	if got := skipSummary(skips); got != want {
		t.Fatalf("skips\n got %s\nwant %s", got, want)
	}

	tote := importProductBySlug(ps, "canvas-tote")
	if tote == nil || tote.Line != 2 || len(tote.Variants) != 6 || tote.Images != 3 {
		t.Fatalf("tote %+v", tote)
	}
	if len(tote.Options) != 2 || tote.Options[0].Name != "Size" || strings.Join(tote.Options[0].Values, ",") != "Small,Medium,Large" ||
		strings.Join(tote.Options[1].Values, ",") != "Natural,Black" {
		t.Fatalf("tote options %+v", tote.Options)
	}
	v := tote.Variants[0]
	if *v.Price != 2400 || *v.CompareAt != 3000 || *v.Cost != 950 || v.SKU != "TOTE-S-N" || *v.WeightG != 300 || !v.Tracked || v.Qty != 10 {
		t.Fatalf("tote variant %+v", v)
	}
	if tote.Variants[5].Price == nil || *tote.Variants[5].Price != 2800 {
		t.Fatalf("last tote variant %+v", tote.Variants[5])
	}
	if tote.Entry["price"] != json.Number("24.00") || tote.Entry["compare_at_price"] != json.Number("30.00") {
		t.Fatalf("tote entry %v", tote.Entry)
	}
	if _, ok := tote.Entry["variants"]; ok {
		t.Fatal("entry must not carry variants")
	}
	if _, ok := tote.Entry["sku"]; ok {
		t.Fatal("a product with variants has no entry sku")
	}
	if d, _ := tote.Entry["details"].(string); !strings.Contains(d, "two handles") {
		t.Fatalf("details %q", d)
	}

	socks := importProductBySlug(ps, "wool-socks")
	if socks == nil || len(socks.Options) != 3 || len(socks.Variants) != 6 || socks.Options[2].Name != "Pack" {
		t.Fatalf("socks %+v", socks)
	}
	if socks.Variants[5].Tracked {
		t.Fatal("a row without the shopify tracker is untracked")
	}

	candle := importProductBySlug(ps, "beeswax-candle")
	if candle == nil || len(candle.Options) != 0 || len(candle.Variants) != 1 || len(candle.Variants[0].Values) != 0 {
		t.Fatalf("candle %+v", candle)
	}
	if candle.Entry["sku"] != "CAN-1" || candle.Entry["weight_g"] != 250 || candle.Entry["price"] != json.Number("9.50") {
		t.Fatalf("candle entry %v", candle.Entry)
	}
	if note := importProductBySlug(ps, "paper-notebook"); note == nil || note.Line != 20 {
		t.Fatalf("notebook %+v", note)
	}
	if apron := importProductBySlug(ps, "linen-apron"); apron == nil || apron.Variants[0].Tracked {
		t.Fatalf("apron %+v", apron)
	}
}

func TestImportMapWooFixture(t *testing.T) {
	h, rows, lines := readImportFixture(t, "import_woo.csv")
	ps, skips := mapImport(sourceWooCommerce, h, rows, lines, "EUR")
	if len(ps) != 5 || countVariants(ps) != 9 {
		t.Fatalf("products %d variants %d", len(ps), countVariants(ps))
	}
	got := skipSummary(skips)
	for _, w := range []string{"12:id:999:unknown parent", "13:CARD-1:price abc is not a number", "14:SET-1:type grouped is not supported", "15:TAPE-1:no title"} {
		if !strings.Contains(got, w) {
			t.Fatalf("skips %s lack %s", got, w)
		}
	}
	if len(skips) != 4 {
		t.Fatalf("skips %s", got)
	}

	honey := importProductBySlug(ps, "wildflower-honey")
	if honey == nil || *honey.Variants[0].WeightG != 350 || !honey.Variants[0].Tracked || honey.Variants[0].Qty != 40 || honey.Images != 1 {
		t.Fatalf("honey %+v", honey)
	}
	if honey.Entry["weight_g"] != 350 || honey.Entry["sku"] != "HONEY-250" {
		t.Fatalf("honey entry %v", honey.Entry)
	}
	if importProductBySlug(ps, "wildflower-honey-2") == nil {
		t.Fatal("a second product with the same name needs the -2 slug")
	}

	soap := importProductBySlug(ps, "oat-soap")
	if soap == nil || *soap.Variants[0].Price != 450 || *soap.Variants[0].CompareAt != 600 || *soap.Variants[0].WeightG != 100 {
		t.Fatalf("soap %+v", soap)
	}
	if soap.Entry["price"] != json.Number("4.50") || soap.Entry["compare_at_price"] != json.Number("6.00") || soap.Entry["summary"] != "Gentle bar" {
		t.Fatalf("soap entry %v", soap.Entry)
	}
	honeyJar := importProductBySlug(ps, "wildflower-honey")
	if honeyJar.Entry["summary"] != "Raw & local." {
		t.Fatalf("summary %q", honeyJar.Entry["summary"])
	}

	tee := importProductBySlug(ps, "meadow-tee")
	if tee == nil || len(tee.Variants) != 4 || len(tee.Options) != 2 || tee.Line != 4 {
		t.Fatalf("tee %+v", tee)
	}
	if strings.Join(tee.Options[0].Values, ",") != "S,M" || strings.Join(tee.Options[1].Values, ",") != "Sage,Clay" {
		t.Fatalf("tee options %+v", tee.Options)
	}
	if tee.Images != 1 || tee.Entry["price"] != json.Number("18.00") || tee.Entry["compare_at_price"] != json.Number("22.00") {
		t.Fatalf("tee %v images %d", tee.Entry, tee.Images)
	}
	if _, ok := tee.Entry["sku"]; ok {
		t.Fatal("a variable product has no entry sku")
	}
	if tee.Variants[3].Tracked || *tee.Variants[2].WeightG != 220 {
		t.Fatalf("tee variants %+v", tee.Variants)
	}

	cup := importProductBySlug(ps, "tin-cup")
	if cup == nil || len(cup.Variants) != 2 || cup.Options[0].Values[0] != "Red" || cup.Variants[0].SKU != "CUP-1-RED" {
		t.Fatalf("cup (variation before its parent) %+v", cup)
	}
}

func TestImportMapOptionLimits(t *testing.T) {
	h := []string{"ID", "Type", "Name", "Regular price", "Parent",
		"Attribute 1 name", "Attribute 1 value(s)", "Attribute 2 name", "Attribute 2 value(s)",
		"Attribute 3 name", "Attribute 3 value(s)", "Attribute 4 name", "Attribute 4 value(s)"}
	rows := [][]string{
		{"1", "variable", "Four Way", "", "", "A", "a", "B", "b", "C", "c", "D", "d"},
		{"2", "variation", "", "5", "id:1", "", "a", "", "b", "", "c", "", "d"},
		{"3", "variable", "Three Way", "", "", "A", "a", "B", "b", "C", "c", "", ""},
		{"4", "variation", "", "5", "id:3", "", "a", "", "b", "", "c", "", ""},
	}
	ps, skips := mapImport(sourceWooCommerce, h, rows, []int{2, 3, 4, 5}, "EUR")
	if len(ps) != 1 || ps[0].Slug != "three-way" || len(ps[0].Options) != 3 || len(ps[0].Variants[0].Values) != 3 {
		t.Fatalf("products %+v", ps)
	}
	if len(skips) != 1 || skips[0].Line != 2 || skips[0].Reason != "At most 3 options per product" {
		t.Fatalf("skips %+v", skips)
	}
}

func TestImportMapVariantCap(t *testing.T) {
	h := []string{"Handle", "Title", "Option1 Name", "Option1 Value", "Variant Price"}
	gen := func(handle string, n int) ([][]string, []int) {
		var rows [][]string
		var lines []int
		for i := 0; i < n; i++ {
			title := ""
			if i == 0 {
				title = "Many"
			}
			rows = append(rows, []string{handle, title, "Size", fmt.Sprintf("s%d", i), "1.00"})
			lines = append(lines, i+2)
		}
		return rows, lines
	}
	rows, lines := gen("many", variantsCap+1)
	ps, skips := mapImport(sourceShopify, h, rows, lines, "EUR")
	if len(ps) != 0 || len(skips) != 1 || skips[0].Reason != "more than 250 variants" || skips[0].Line != 2 {
		t.Fatalf("251: products %d skips %+v", len(ps), skips)
	}
	// 250 variants need three options (20 values at most per option): 5 x 5 x 10.
	h3 := []string{"Handle", "Title", "Option1 Name", "Option1 Value", "Option2 Name", "Option2 Value", "Option3 Name", "Option3 Value", "Variant Price"}
	rows, lines = nil, nil
	for i := 0; i < variantsCap; i++ {
		title := ""
		if i == 0 {
			title = "Many"
		}
		rows = append(rows, []string{"many", title, "A", fmt.Sprint(i % 5), "B", fmt.Sprint(i / 5 % 5), "C", fmt.Sprint(i / 25), "1.00"})
		lines = append(lines, i+2)
	}
	ps, skips = mapImport(sourceShopify, h3, rows, lines, "EUR")
	if len(ps) != 1 || len(skips) != 0 || len(ps[0].Variants) != variantsCap {
		t.Fatalf("250: products %d skips %+v", len(ps), skips)
	}
}

func TestImportMapDuplicatesAndLongEntry(t *testing.T) {
	h := []string{"Handle", "Title", "Body (HTML)", "Option1 Name", "Option1 Value", "Variant Price"}
	rows := [][]string{
		{"dup", "Dup", "", "Size", "M", "1.00"},
		{"dup", "", "", "", "m", "2.00"},
		{"big", "Big", strings.Repeat("x", maxEntryPayload), "", "", "1.00"},
	}
	ps, skips := mapImport(sourceShopify, h, rows, []int{2, 3, 4}, "EUR")
	if len(ps) != 0 || skipSummary(skips) != "2:dup:duplicate option values|4:big:description too long" {
		// "M" and "m" are one option value, so the two rows share a combination
		t.Fatalf("products %d skips %s", len(ps), skipSummary(skips))
	}
}

func TestImportMapDuplicateCombination(t *testing.T) {
	h := []string{"Handle", "Title", "Variant Price", "Variant SKU"}
	rows := [][]string{{"twice", "Twice", "1.00", "A"}, {"twice", "", "2.00", "B"}}
	ps, skips := mapImport(sourceShopify, h, rows, []int{2, 3}, "EUR")
	if len(ps) != 0 || skipSummary(skips) != "2:twice:duplicate option values" {
		t.Fatalf("products %d skips %s", len(ps), skipSummary(skips))
	}
}

func TestImportMapCurrencyDecimals(t *testing.T) {
	h := []string{"Handle", "Title", "Variant Price"}
	ps, _ := mapImport(sourceShopify, h, [][]string{{"a", "A", "1200"}}, []int{2}, "JPY")
	if len(ps) != 1 || *ps[0].Variants[0].Price != 1200 || ps[0].Entry["price"] != json.Number("1200") {
		t.Fatalf("%+v", ps)
	}
	ps, _ = mapImport(sourceShopify, h, [][]string{{"a", "A", "0.05"}}, []int{2}, "EUR")
	if ps[0].Entry["price"] != json.Number("0.05") {
		t.Fatalf("%v", ps[0].Entry["price"])
	}
}

// A long title, a huge weight or a huge quantity must not reach a column it
// does not fit: the title is cut, the weight is left out and the quantity is capped.
func TestImportMapBoundsValues(t *testing.T) {
	h := []string{"Handle", "Title", "Variant Price", "Variant Grams", "Variant Inventory Qty", "Variant Inventory Tracker"}
	rows := [][]string{{"big", strings.Repeat("é", 250), "1.00", "100000001", "99999999999", "shopify"}}
	ps, skips := mapImport(sourceShopify, h, rows, []int{2}, "EUR")
	if len(ps) != 1 || len(skips) != 0 {
		t.Fatalf("products %d skips %+v", len(ps), skips)
	}
	if n := len([]rune(ps[0].Name)); n != 200 {
		t.Errorf("name has %d characters, want 200", n)
	}
	if v := ps[0].Variants[0]; v.WeightG != nil || v.Qty != 2147483647 {
		t.Errorf("weight %v qty %d", v.WeightG, v.Qty)
	}
	if _, ok := ps[0].Entry["weight_g"]; ok {
		t.Error("an out-of-range weight reached the entry")
	}
}
