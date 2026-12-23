package main

import (
	"encoding/json"
	"strconv"
	"strings"
)

// importSQL copies the entry variants of one product into the variant table,
// once: $1 product id, $2 option name, $3 option values (JSON list), $4 rows
// (JSON list of {key, label, price, sku, barcode, weight_g, position}), $5 now.
// A product that already has any variant row is left alone. A tracked stock
// row with units gets an import move. Stock is only read here.
const importSQL = `WITH none AS (SELECT NOT EXISTS (SELECT 1 FROM variants WHERE product_id = $1) AS go),
po AS (
  INSERT INTO product_options (product_id, position, name, values)
  SELECT $1, 1, $2, $3::jsonb FROM none WHERE go ON CONFLICT DO NOTHING RETURNING 1),
va AS (
  INSERT INTO variants (product_id, key, option1, price, sku, barcode, weight_g, oversell, position)
  SELECT $1, x.key, x.label, x.price, x.sku, x.barcode, x.weight_g, 'deny', x.position
  FROM none, jsonb_to_recordset($4::jsonb) AS x(key text, label text, price bigint, sku text, barcode text, weight_g integer, position integer)
  WHERE none.go ON CONFLICT DO NOTHING RETURNING key),
mv AS (
  INSERT INTO stock_moves (product_id, variant_key, delta, reason, ref, actor, at)
  SELECT $1, s.variant_key, s.on_hand, 'import', '', 'system', $5::timestamptz
  FROM stock s JOIN va ON s.product_id = $1 AND s.variant_key = va.key
  WHERE s.tracked AND s.on_hand <> 0 RETURNING 1)
SELECT jsonb_build_object('imported', (SELECT count(*) FROM va), 'moves', (SELECT count(*) FROM mv), 'options', (SELECT count(*) FROM po))`

// importRow is one entry variant as importSQL takes it. A nil price inherits
// the product's, so an unchanged entry price is not frozen into the table.
type importRow struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Price    *int64 `json:"price"`
	SKU      string `json:"sku"`
	Barcode  string `json:"barcode"`
	WeightG  *int   `json:"weight_g"`
	Position int    `json:"position"`
}

// importRows is what importVariants would copy: the sellable variants of the
// entry as rows, and their option values.
func importRows(e entry, cur string) ([]importRow, []string) {
	raw, _ := e.Attributes[kVariants].([]any)
	if len(raw) == 0 || !validProductID(e.ID) {
		return nil, nil
	}
	explicit := map[string]map[string]any{}
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			if key, _ := m["key"].(string); key != "" && explicit[key] == nil {
				explicit[key] = m
			}
		}
	}
	extras := variantExtras(e.Attributes[kVariants])
	var rows []importRow
	var values []string
	taken := map[string]bool{}
	for _, v := range looseVariants(e.Attributes[kVariants]) {
		row := importRow{Key: v.Key, Position: len(rows) + 1}
		if raw, has := explicit[v.Key][kPrice]; has && raw != nil {
			price, ok := attrMoney(raw, cur)
			if !ok {
				continue // unsellable on the entry, so never sellable here
			}
			row.Price = &price
		}
		row.Label = uniqueValue(v.Label, v.Key, taken)
		x := extras[v.Key]
		row.SKU, row.Barcode = x.SKU, x.GTIN
		if x.WeightG > 0 {
			w := x.WeightG
			row.WeightG = &w
		}
		rows = append(rows, row)
		values = append(values, row.Label)
	}
	return rows, values
}

// entryTooBigToImport reports an entry whose variants are in use but were left
// out of the table because they are more than an option takes.
func entryTooBigToImport(e entry, cur string) bool {
	rows, _ := importRows(e, cur)
	return len(rows) > maxOptionValues
}

// importVariants copies the variants of an entry into the variant table and
// returns how many rows it inserted: 0 when the entry has none, or the product
// already has table rows. Only the admin product screen calls it.
func importVariants(e entry, cur string) (int, error) {
	rows, values := importRows(e, cur)
	if len(rows) == 0 || len(rows) > maxOptionValues {
		return 0, nil // none, or more than the options save takes: keep the entry
	}
	optName := strings.TrimSpace(cutRunes(strings.TrimSpace(attrString(e.Attributes[kOptionLabel])), maxOptionLabel))
	if optName == "" {
		optName = "Option"
	}
	rowsJSON, err := json.Marshal(rows)
	if err != nil {
		return 0, err
	}
	valuesJSON, err := json.Marshal(values)
	if err != nil {
		return 0, err
	}
	var res struct {
		Imported int `json:"imported"`
	}
	if err := dbJSON(importSQL, &res, e.ID, optName, string(valuesJSON), string(rowsJSON), stamp(now())); err != nil {
		return 0, err
	}
	if res.Imported > 0 {
		markStale("variants import")
	}
	return res.Imported, nil
}

// uniqueValue is label as the options save would keep it (trimmed, cut to the
// option value length), with " 2", " 3" and so on added when an earlier value
// is the same ignoring case. An empty label becomes the variant key.
func uniqueValue(label, key string, taken map[string]bool) string {
	cut := func(s string, n int) string { return strings.TrimSpace(cutRunes(strings.TrimSpace(s), n)) }
	if cut(label, maxOptionValueLen) == "" {
		label = key
	}
	v := cut(label, maxOptionValueLen)
	for n := 2; taken[strings.ToLower(v)]; n++ {
		suffix := " " + strconv.Itoa(n)
		v = cut(label, maxOptionValueLen-len(suffix)) + suffix
	}
	taken[strings.ToLower(v)] = true
	return v
}
