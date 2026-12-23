package main

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	importRetention = 30 * 24 * time.Hour // import_items rows go this long after they were staged
	sweepBudget     = 7 * time.Second     // one hook or request may run 10 s
	queueWindow     = 7 * 24 * time.Hour  // a queued item waits this long for the owner to publish its changeset
)

// stagedItem is one import_items row waiting for its product entry.
type stagedItem struct {
	Slug     string          `json:"slug"`
	Options  []importOption  `json:"options"`
	Variants []importVariant `json:"variants"`
}

// An item is applied only when its batch was offered to a run for a slug that
// named no entry then (queued), only after the owner published a changeset,
// and not after queueWindow. A staged item never touches a product, and
// neither does an entry that existed before the run.

// sqlImportQueue queues the staged items of batch $2 of import $1 whose slug
// is not in $3 (the slugs that name an entry now), and drops the staged
// items whose slug is. A queued item stays queued and keeps its window, so a
// batch that is read again is not offered for ever.
const sqlImportQueue = `WITH ex AS (SELECT jsonb_array_elements_text($3::jsonb) AS slug), drop_ AS (
  UPDATE import_items SET state = 'dropped' WHERE import_id = $1 AND batch = $2::int AND state = 'staged'
    AND slug IN (SELECT slug FROM ex) RETURNING 1
)
UPDATE import_items SET state = 'queued', queued_at = $4::timestamptz
WHERE import_id = $1 AND batch = $2::int AND state = 'staged' AND slug NOT IN (SELECT slug FROM ex)`

// sqlImportQueuedSlugs lists the slugs queued since $1, in import order.
const sqlImportQueuedSlugs = `SELECT COALESCE(jsonb_agg(slug ORDER BY created_at, position), '[]'::jsonb)
FROM import_items WHERE state = 'queued' AND queued_at >= $1::timestamptz`

// sqlImportSettle drops the queued items without an entry (slug not in $3) of
// every batch that has an item applied since $2. The publish that applied one
// is the changeset of that batch, and a changeset is final: an item it did not
// create was dropped in the review or skipped by the run, and will not appear.
// A batch with no item applied is left to the queue window, because the
// publish may be another changeset (the owner can publish others while the
// import's changeset is still in review).
const sqlImportSettle = `UPDATE import_items SET state = 'dropped'
WHERE state = 'queued' AND slug NOT IN (SELECT jsonb_array_elements_text($3::jsonb))
  AND (import_id, batch) IN (SELECT import_id, batch FROM import_items WHERE state = 'applied' AND applied_at >= $2::timestamptz)
  AND queued_at >= $1::timestamptz`

// sqlImportItem reads the item of slug $1 if it was queued since $2.
const sqlImportItem = `SELECT COALESCE((SELECT jsonb_build_object('slug', slug, 'options', options, 'variants', variants)
FROM import_items WHERE slug = $1 AND state = 'queued' AND queued_at >= $2::timestamptz), 'null'::jsonb)`

// queueBatch queues the items of a batch that are about to be run, except
// the ones that name a product that already exists.
func queueBatch(importID string, batch int, existing map[string]string) error {
	slugs := make([]string, 0, len(existing))
	for slug := range existing {
		slugs = append(slugs, slug)
	}
	b, err := json.Marshal(slugs)
	if err != nil {
		return err
	}
	_, err = dbExecN(sqlImportQueue, importID, batch, string(b), stamp(now()))
	return err
}

// queueCutoff is the oldest queued_at an item may have to be applied.
func queueCutoff() string { return stamp(now().Add(-queueWindow)) }

// sqlImportApply writes one staged item in one statement, and only while it
// is still queued, so a second apply changes nothing. $1 product id, $2 slug,
// $3 how many options, $4 the option rows, $5 the variant rows (key, options,
// prices, sku, weight, position), $6 the stock rows (key, tracked, qty), $7 now,
// $8 the oversell default of new rows. The variants that left the list are
// archived, never deleted (order lines point at them), and only when the
// import has options; a product without options gets stock rows only. Stock of
// a tracked row never drops below the units held in open checkouts, and a
// change of on_hand writes an import move.
const sqlImportApply = `WITH it AS (
  SELECT slug FROM import_items WHERE slug = $2 AND state = 'queued' FOR UPDATE
), go AS (SELECT EXISTS (SELECT 1 FROM it) AS ok),
old AS (SELECT variant_key, on_hand FROM stock WHERE product_id = $1),
odel AS (
  DELETE FROM product_options WHERE product_id = $1 AND position > $3::int AND $3::int > 0 AND (SELECT ok FROM go) RETURNING 1
), oup AS (
  INSERT INTO product_options (product_id, position, name, values)
  SELECT $1, x.position, x.name, x.values FROM jsonb_to_recordset($4::jsonb) AS x(position smallint, name text, values jsonb)
  WHERE $3::int > 0 AND (SELECT ok FROM go)
  ON CONFLICT (product_id, position) DO UPDATE SET name = EXCLUDED.name, values = EXCLUDED.values RETURNING 1
), vup AS (
  INSERT INTO variants (product_id, key, option1, option2, option3, price, compare_at, cost, sku, weight_g, oversell, position)
  SELECT $1, x.key, x.option1, x.option2, x.option3, x.price, x.compare_at, x.cost, x.sku, x.weight_g, $8::text, x.position
  FROM jsonb_to_recordset($5::jsonb) AS x(key text, option1 text, option2 text, option3 text, price bigint, compare_at bigint,
    cost bigint, sku text, weight_g integer, position integer)
  WHERE $3::int > 0 AND (SELECT ok FROM go)
  ON CONFLICT (product_id, key) DO UPDATE SET option1 = EXCLUDED.option1, option2 = EXCLUDED.option2, option3 = EXCLUDED.option3,
    price = EXCLUDED.price, compare_at = EXCLUDED.compare_at, cost = EXCLUDED.cost, sku = EXCLUDED.sku,
    weight_g = EXCLUDED.weight_g, position = EXCLUDED.position, archived_at = NULL
  RETURNING 1
), varc AS (
  UPDATE variants SET archived_at = $7::timestamptz
  WHERE product_id = $1 AND archived_at IS NULL AND $3::int > 0 AND (SELECT ok FROM go)
    AND key NOT IN (SELECT x.key FROM jsonb_to_recordset($5::jsonb) AS x(key text))
  RETURNING 1
), st AS (
  INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at)
  SELECT $1, x.key, CASE WHEN x.tracked THEN x.qty ELSE 0 END, 0, x.tracked, $7::timestamptz
  FROM jsonb_to_recordset($6::jsonb) AS x(key text, tracked boolean, qty integer)
  WHERE (SELECT ok FROM go)
  ON CONFLICT (product_id, variant_key) DO UPDATE SET
    on_hand = CASE WHEN EXCLUDED.tracked THEN GREATEST(EXCLUDED.on_hand, stock.reserved) ELSE stock.on_hand END,
    tracked = EXCLUDED.tracked, updated_at = EXCLUDED.updated_at
  RETURNING variant_key, on_hand, tracked
), mv AS (
  INSERT INTO stock_moves (product_id, variant_key, delta, reason, ref, actor, at)
  SELECT $1, st.variant_key, st.on_hand - COALESCE(old.on_hand, 0), 'import', '', 'import', $7::timestamptz
  FROM st LEFT JOIN old ON old.variant_key = st.variant_key
  WHERE st.tracked AND st.on_hand <> COALESCE(old.on_hand, 0)
  RETURNING 1
), mk AS (
  UPDATE import_items SET state = 'applied', product_id = $1, applied_at = $7::timestamptz
  WHERE slug = $2 AND state = 'queued' AND (SELECT ok FROM go) RETURNING 1
)
SELECT jsonb_build_object('applied', (SELECT count(*) FROM mk), 'variants', (SELECT count(*) FROM vup),
  'archived', (SELECT count(*) FROM varc), 'moves', (SELECT count(*) FROM mv))`

type applyVariantRow struct {
	Key       string `json:"key"`
	Option1   string `json:"option1"`
	Option2   string `json:"option2"`
	Option3   string `json:"option3"`
	Price     *int64 `json:"price"`
	CompareAt *int64 `json:"compare_at"`
	Cost      *int64 `json:"cost"`
	SKU       string `json:"sku"`
	WeightG   *int   `json:"weight_g"`
	Position  int    `json:"position"`
}

// tuple3 is the option values of a variant, padded to three.
func tuple3(vals []string) [3]string {
	var t [3]string
	for i := 0; i < len(vals) && i < 3; i++ {
		t[i] = vals[i]
	}
	return t
}

func foldTuple(t [3]string) [3]string {
	for i := range t {
		t[i] = strings.ToLower(strings.TrimSpace(t[i]))
	}
	return t
}

// resolveVariantKeys gives each imported variant the key of the stored row
// with the same option values (a live row wins over an archived one), else a
// new key that no stored row takes.
func resolveVariantKeys(vars []importVariant, have []existingRow) []applyVariantRow {
	byTuple := map[[3]string]existingRow{}
	taken := map[string]bool{}
	for _, r := range have {
		taken[r.Key] = true
		t := foldTuple([3]string{r.Option1, r.Option2, r.Option3})
		if cur, ok := byTuple[t]; !ok || cur.Archived && !r.Archived {
			byTuple[t] = r
		}
	}
	rows := make([]applyVariantRow, len(vars))
	for i, v := range vars {
		t := tuple3(v.Values)
		row := applyVariantRow{Option1: t[0], Option2: t[1], Option3: t[2], Price: v.Price, CompareAt: v.CompareAt,
			Cost: v.Cost, SKU: cutRunes(v.SKU, maxSKU), WeightG: v.WeightG, Position: i + 1}
		if r, ok := byTuple[foldTuple(t)]; ok {
			row.Key = r.Key
		} else {
			row.Key = variantSlug(v.Values, i+1, taken)
		}
		rows[i] = row
	}
	return rows
}

// applyItem writes one staged product by its entry id. It reports whether it
// wrote: false when another run applied the item first.
func applyItem(productID string, it stagedItem, oversell string, at time.Time) (bool, error) {
	if !validProductID(productID) {
		return false, nil
	}
	type optionRow struct {
		Position int      `json:"position"`
		Name     string   `json:"name"`
		Values   []string `json:"values"`
	}
	opts := make([]optionRow, len(it.Options))
	for i, o := range it.Options {
		opts[i] = optionRow{i + 1, o.Name, o.Values}
	}
	var rows []applyVariantRow
	stock := []map[string]any{}
	if len(it.Options) > 0 {
		var have []existingRow
		if err := dbJSON(sqlGridRows, &have, productID); err != nil {
			return false, err
		}
		rows = resolveVariantKeys(it.Variants, have)
		for i, r := range rows {
			v := it.Variants[i]
			stock = append(stock, map[string]any{"key": r.Key, "tracked": v.Tracked, "qty": v.Qty})
		}
	} else if len(it.Variants) > 0 {
		v := it.Variants[0]
		stock = append(stock, map[string]any{"key": "", "tracked": v.Tracked, "qty": v.Qty})
	}
	args := make([]string, 0, 3)
	for _, v := range []any{opts, rowsOrEmpty(rows), stock} {
		b, err := json.Marshal(v)
		if err != nil {
			return false, err
		}
		args = append(args, string(b))
	}
	var res struct {
		Applied int `json:"applied"`
	}
	if err := dbJSON(sqlImportApply, &res, productID, it.Slug, len(it.Options), args[0], args[1], args[2], stamp(at), oversell); err != nil {
		return false, err
	}
	if res.Applied > 0 {
		markStale("import apply")
	}
	return res.Applied > 0, nil
}

func rowsOrEmpty(r []applyVariantRow) []applyVariantRow {
	if r == nil {
		return []applyVariantRow{}
	}
	return r
}

// applySweep applies the queued items whose slug now names a product entry,
// until over(). Only a changeset publish runs it. One entities.list pass per call (it lists every status).
func applySweep(over func() bool) error {
	if over() {
		return nil
	}
	start := now()
	var slugs []string
	if err := dbJSON(sqlImportQueuedSlugs, &slugs, queueCutoff()); err != nil || len(slugs) == 0 {
		return err
	}
	ids, err := listProductSlugs()
	if err != nil {
		return err
	}
	s, err := readSettings()
	if err != nil {
		return err
	}
	for _, slug := range slugs {
		id, ok := ids[slug]
		if !ok {
			continue
		}
		if over() {
			return nil
		}
		var it *stagedItem
		if err := dbJSON(sqlImportItem, &it, slug, queueCutoff()); err != nil {
			return err
		}
		if it == nil {
			continue
		}
		if _, err := applyItem(id, *it, s.OversellDefault, now()); err != nil {
			logStep("import apply item", err) // one bad item must not stop the rest
		}
	}
	// A sweep that ran out of budget has not seen every item: settle nothing.
	if over() {
		return nil
	}
	known := make([]string, 0, len(ids))
	for slug := range ids {
		known = append(known, slug)
	}
	b, err := json.Marshal(known)
	if err != nil {
		return err
	}
	_, err = dbExecN(sqlImportSettle, queueCutoff(), stamp(start), string(b))
	return err
}

// sweepFor runs applySweep with the budget of one request or hook and logs a
// failure instead of returning it.
func sweepFor(step string) {
	deadline := now().Add(sweepBudget)
	if err := applySweep(func() bool { return !now().Before(deadline) }); err != nil {
		logStep(step, err)
	}
}

// sqlImportPrune deletes the items staged before $1.
const sqlImportPrune = `DELETE FROM import_items WHERE created_at < $1::timestamptz`

func pruneImportItems() error {
	_, err := dbExecN(sqlImportPrune, stamp(now().Add(-importRetention)))
	return err
}
