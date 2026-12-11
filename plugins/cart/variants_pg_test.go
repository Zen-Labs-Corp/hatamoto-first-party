package main

import (
	"strconv"
	"strings"
	"testing"
)

const importEntry = `{"id":"p1","schema_slug":"product","slug":"tee","name":"Tee","status":"published","path":"/products/tee",
 "attributes":{"price":14,"option_label":"Colour","variants":[
  {"key":"moss","label":"Moss","sku":"TEE-M","weight_g":150},
  {"key":"sand","label":"Sand","price":"15.50"},
  {"key":"sand2","label":"Sand"},
  {"key":"bad","label":"Bad","price":"abc"}]}}`

func entryOf(t *testing.T, raw string) entry {
	t.Helper()
	var e entry
	if err := jsonInto(raw, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestImportSQLShape(t *testing.T) {
	assertGuardWords(t, importSQL)
	if strings.Contains(importSQL, ";") {
		t.Error("importSQL must be one statement")
	}
	if strings.Contains(strings.ToUpper(importSQL), "UPDATE STOCK") || strings.Contains(strings.ToUpper(importSQL), "INSERT INTO STOCK ") {
		t.Error("the import only reads stock")
	}
}

func TestPGImportEntryVariants(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return importEntry, nil }
	seedStock(t, e, "p1", "moss", 5)
	seedStock(t, e, "p1", "sand", 0)
	seedStock(t, e, "p1", "sand2", 3)
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES (repeat('a', 32), now(), now())`)
	seed(t, e, `INSERT INTO cart_lines (cart_id, product_id, variant_key, qty, price_seen, added_at) VALUES (repeat('a', 32), 'p1', 'sand', 1, 1550, now())`)
	ent := entryOf(t, importEntry)

	n, err := importVariants(ent, "GBP")
	if err != nil || n != 3 {
		t.Fatalf("import = %d, %v want 3 (the unpriced-bad variant stays out)", n, err)
	}
	if c := count(t, e, `SELECT count(*) FROM product_options WHERE product_id = 'p1' AND name = 'Colour'`); c != 1 {
		t.Errorf("options = %d", c)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p1' AND key IN ('moss', 'sand', 'sand2') AND oversell = 'deny'`); c != 3 {
		t.Errorf("variants = %d", c)
	}
	// Only the price the entry set is copied; the rest inherits.
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p1' AND price IS NOT NULL`); c != 1 {
		t.Errorf("explicit prices = %d, want 1", c)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p1' AND option1 = 'Sand 2' AND key = 'sand2'`); c != 1 {
		t.Error("a duplicate label must get a suffix")
	}
	// Moves for tracked non-zero stock only.
	if c := count(t, e, `SELECT count(*) FROM stock_moves WHERE product_id = 'p1' AND reason = 'import' AND actor = 'system'`); c != 2 {
		t.Errorf("import moves = %d, want 2", c)
	}
	if c := count(t, e, `SELECT sum(delta) FROM stock_moves WHERE product_id = 'p1'`); c != 8 {
		t.Errorf("moved units = %d, want 8", c)
	}
	if c := count(t, e, `SELECT sum(on_hand) FROM stock WHERE product_id = 'p1'`); c != 8 {
		t.Errorf("on_hand changed: %d", c)
	}

	// Idempotent: a second run inserts nothing, adds no move.
	if n, err := importVariants(ent, "GBP"); err != nil || n != 0 {
		t.Fatalf("second import = %d, %v", n, err)
	}
	if c := count(t, e, `SELECT count(*) FROM stock_moves WHERE product_id = 'p1'`); c != 2 {
		t.Errorf("moves after second import = %d", c)
	}

	// The reader now serves the table rows with the same keys, so a cart line
	// keyed by variant_key still resolves.
	p, code := getProduct("p1", "GBP")
	if code != "" || !p.Table || len(p.Variants) != 3 {
		t.Fatalf("getProduct = %+v, %q", p, code)
	}
	line := count(t, e, `SELECT count(*) FROM cart_lines l WHERE l.product_id = 'p1' AND l.variant_key = 'sand'`)
	found := false
	for _, v := range p.Variants {
		found = found || (line == 1 && v.Key == "sand")
	}
	if !found {
		t.Error("the open cart line no longer resolves to a variant")
	}
	prices := map[string]int64{}
	for _, v := range p.Variants {
		prices[v.Key] = v.Price
	}
	if prices["moss"] != 1400 || prices["sand"] != 1550 || prices["sand2"] != 1400 {
		t.Errorf("prices = %v", prices)
	}
	if p.VarExtra["moss"].SKU != "TEE-M" || p.VarExtra["moss"].WeightG != 150 {
		t.Errorf("extras = %+v", p.VarExtra["moss"])
	}
}

func TestPGImportWithoutVariants(t *testing.T) {
	e := openPG(t)
	ent := entryOf(t, strings.Replace(importEntry, `"variants":[`, `"nothing":[`, 1))
	if n, err := importVariants(ent, "GBP"); err != nil || n != 0 {
		t.Fatalf("import = %d, %v", n, err)
	}
	if c := count(t, e, `SELECT (SELECT count(*) FROM variants) + (SELECT count(*) FROM product_options) + (SELECT count(*) FROM stock_moves)`); c != 0 {
		t.Errorf("rows written = %d", c)
	}
}

// Imported values are what the options save keeps: trimmed after the cut, and
// the same ignoring case, so a later options save does not re-key them.
func TestImportValuesMatchTheOptionsSave(t *testing.T) {
	taken := map[string]bool{}
	long := strings.Repeat("a", 39) + " tail"
	if v := uniqueValue(long, "k1", taken); v != strings.Repeat("a", 39) {
		t.Errorf("cut value = %q, want no trailing space", v)
	}
	if v := uniqueValue("Small", "k2", taken); v != "Small" {
		t.Errorf("first = %q", v)
	}
	if v := uniqueValue(" small ", "k3", taken); v != "small 2" {
		t.Errorf("case duplicate = %q, want %q", v, "small 2")
	}
	if v := uniqueValue("   ", "k4", taken); v != "k4" {
		t.Errorf("blank label = %q, want the key", v)
	}
}

// An entry with more variants than an option takes stays on the entry: nothing
// is written, so the options save never has to refuse what the import made.
func TestImportSkipsMoreThanTheValueCap(t *testing.T) {
	var vs []string
	for i := 0; i <= maxOptionValues; i++ {
		vs = append(vs, `{"key":"v`+strconv.Itoa(i)+`","label":"V`+strconv.Itoa(i)+`"}`)
	}
	ent := entryOf(t, `{"id":"p1","schema_slug":"product","name":"Tee","status":"published","attributes":{"price":14,"variants":[`+strings.Join(vs, ",")+`]}}`)
	if n, err := importVariants(ent, "GBP"); err != nil || n != 0 {
		t.Fatalf("import = %d, %v want 0 (left on the entry)", n, err)
	}
}
