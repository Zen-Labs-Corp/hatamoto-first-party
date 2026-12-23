package main

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func scalar(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := dbJSON("SELECT to_jsonb(("+sql+")::int)", &n, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// stageFixture stages the Shopify fixture as an import; drop lists CSV lines to leave out.
func stageFixture(t *testing.T, id string, drop ...int) {
	t.Helper()
	p := fixturePart(t, "import_shopify.csv", sourceShopify)
	p.Import = id
	var rows [][]string
	var lines []int
	for i, l := range p.Lines {
		skip := false
		for _, d := range drop {
			skip = skip || d == l
		}
		if !skip {
			rows, lines = append(rows, p.Rows[i]), append(lines, l)
		}
	}
	p.Rows, p.Lines, p.Total = rows, lines, len(rows)
	importPost(t, p)
}

func openApply(t *testing.T) *pgEnvT {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	return e
}

func TestImportApplyOptionsVariantsAndStock(t *testing.T) {
	openApply(t)
	stageFixture(t, testImportID)
	ok, err := applyOne(t, "canvas-tote", "e1")
	if err != nil || !ok {
		t.Fatalf("apply = %v %v", ok, err)
	}
	if n := scalar(t, `SELECT count(*) FROM product_options WHERE product_id = 'e1'`); n != 2 {
		t.Errorf("%d option rows, want 2", n)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND archived_at IS NULL`); n != 6 {
		t.Errorf("%d live variants, want 6", n)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND key = 'small-natural' AND option1 = 'Small' AND option2 = 'Natural'
	  AND price = 2400 AND compare_at = 3000 AND cost = 950 AND sku = 'TOTE-S-N' AND weight_g = 300 AND oversell = 'deny'`); n != 1 {
		t.Errorf("variant small-natural is not as imported")
	}
	if n := scalar(t, `SELECT sum(on_hand) FROM stock WHERE product_id = 'e1' AND tracked`); n != 25 {
		t.Errorf("stock %d, want 25", n)
	}
	moves := scalar(t, `SELECT count(*) FROM stock_moves WHERE product_id = 'e1' AND reason = 'import'`)
	if moves != 5 { // the variant with 0 units writes no move
		t.Errorf("%d moves, want 5", moves)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE slug = 'canvas-tote' AND state = 'applied' AND product_id = 'e1' AND applied_at IS NOT NULL`); n != 1 {
		t.Errorf("item not marked applied")
	}
	// A second apply changes nothing.
	if ok, err := applyOne(t, "canvas-tote", "e1"); err != nil || ok {
		t.Fatalf("second apply = %v %v", ok, err)
	}
	if n := scalar(t, `SELECT count(*) FROM stock_moves WHERE product_id = 'e1'`); n != moves {
		t.Errorf("moves %d after the second apply, want %d", n, moves)
	}
}

// applyOne applies the staged item of slug to the entry id.
func applyOne(t *testing.T, slug, id string) (bool, error) {
	t.Helper()
	var it *stagedItem
	if err := dbJSON(sqlImportItem, &it, slug); err != nil || it == nil {
		return false, err
	}
	return applyItem(id, *it, oversellDeny, now())
}

func TestImportApplyReimportArchivesARemovedVariant(t *testing.T) {
	openApply(t)
	stageFixture(t, testImportID)
	if _, err := applyOne(t, "canvas-tote", "e1"); err != nil {
		t.Fatal(err)
	}
	// Large Black (line 7) is gone from the second file; Medium Black stock changes.
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return orig().Add(time.Minute) }
	stageFixture(t, "fedcba9876543210fedcba9876543210", 7)
	if ok, err := applyOne(t, "canvas-tote", "e1"); err != nil || !ok {
		t.Fatalf("reapply = %v %v", ok, err)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND archived_at IS NULL`); n != 5 {
		t.Errorf("%d live variants, want 5", n)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND archived_at IS NOT NULL AND key = 'large-black'`); n != 1 {
		t.Errorf("large-black is not archived")
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1'`); n != 6 {
		t.Errorf("%d rows, a removed variant is archived, never deleted", n)
	}
}

func TestImportApplyKeepsReservedUnits(t *testing.T) {
	e := openApply(t)
	if _, err := e.pool.Exec(context.Background(), "INSERT INTO "+e.schema+".stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('e1', 'small-natural', 8, 8, true, now())"); err != nil {
		t.Fatal(err)
	}
	stageFixture(t, testImportID)
	if _, err := applyOne(t, "canvas-tote", "e1"); err != nil {
		t.Fatal(err)
	}
	// The file says 10 units: 10 > 8 reserved, so 10. A file that says fewer than reserved keeps reserved.
	if n := scalar(t, `SELECT on_hand FROM stock WHERE product_id = 'e1' AND variant_key = 'small-natural'`); n != 10 {
		t.Errorf("on_hand %d, want 10", n)
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE "+e.schema+".stock SET on_hand = 20, reserved = 15 WHERE product_id = 'e1' AND variant_key = 'small-natural'"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE "+e.schema+".import_items SET state = 'staged' WHERE slug = 'canvas-tote'"); err != nil {
		t.Fatal(err)
	}
	if _, err := applyOne(t, "canvas-tote", "e1"); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT on_hand FROM stock WHERE product_id = 'e1' AND variant_key = 'small-natural'`); n != 15 {
		t.Errorf("on_hand %d, want the 15 reserved units kept", n)
	}
}

func TestImportApplyProductWithoutOptionsWritesStockOnly(t *testing.T) {
	openApply(t)
	stageFixture(t, testImportID)
	if ok, err := applyOne(t, "beeswax-candle", "e2"); err != nil || !ok {
		t.Fatalf("apply = %v %v", ok, err)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e2'`) + scalar(t, `SELECT count(*) FROM product_options WHERE product_id = 'e2'`); n != 0 {
		t.Errorf("%d option or variant rows, want none", n)
	}
	if n := scalar(t, `SELECT on_hand FROM stock WHERE product_id = 'e2' AND variant_key = '' AND tracked`); n != 40 {
		t.Errorf("stock %d, want 40", n)
	}
	// An untracked row is stored as untracked.
	if ok, err := applyOne(t, "linen-apron", "e3"); err != nil || !ok {
		t.Fatalf("apply = %v %v", ok, err)
	}
	if n := scalar(t, `SELECT count(*) FROM stock WHERE product_id = 'e3' AND variant_key = '' AND NOT tracked`); n != 1 {
		t.Errorf("the apron stock row is not untracked")
	}
}

func TestImportApplyKeepsKeysOfExistingValues(t *testing.T) {
	e := openApply(t)
	ctx := context.Background()
	for _, q := range []string{
		"INSERT INTO " + e.schema + ".product_options (product_id, position, name, values) VALUES ('e1', 1, 'Size', '[\"small\"]'), ('e1', 2, 'Color', '[\"natural\"]')",
		"INSERT INTO " + e.schema + ".variants (product_id, key, option1, option2, position) VALUES ('e1', 'legacy-key', 'small', 'natural', 1), ('e1', 'old-gone', 'XL', 'Red', 2)",
	} {
		if _, err := e.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	stageFixture(t, testImportID)
	if _, err := applyOne(t, "canvas-tote", "e1"); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND key = 'legacy-key' AND option1 = 'Small' AND archived_at IS NULL AND price = 2400`); n != 1 {
		t.Error("the stored key for the same values was not reused")
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND key = 'small-natural'`); n != 0 {
		t.Error("a second key was made for the same values")
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1' AND key = 'old-gone' AND archived_at IS NOT NULL`); n != 1 {
		t.Error("a variant that is not in the file stays live")
	}
}

func TestImportApplySweepMatchesBySlug(t *testing.T) {
	e := openApply(t)
	e.listSlugs("canvas-tote", "beeswax-candle", "unrelated")
	stageFixture(t, testImportID)
	staged := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'staged'`)
	if err := applySweep(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`); n != 2 {
		t.Errorf("%d applied, want the 2 whose slug names an entry", n)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'staged'`); n != staged-2 {
		t.Errorf("%d still staged, want %d", n, staged-2)
	}
	// product ids come from the listing: e1 is canvas-tote, e2 the candle
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1'`); n != 6 {
		t.Errorf("tote variants on e1 = %d", n)
	}
	if n := scalar(t, `SELECT count(*) FROM stock WHERE product_id = 'e2' AND variant_key = ''`); n != 1 {
		t.Error("candle stock not on e2")
	}
	// over() stops the sweep before it reads or lists anything.
	e.listSlugs("wool-socks")
	if err := applySweep(func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`); n != 2 {
		t.Errorf("a sweep over its budget applied %d", n)
	}
}

func TestImportApplyOnPublishedEntity(t *testing.T) {
	openApply(t)
	stageFixture(t, testImportID)
	for _, ev := range []sdk.EntityEvent{
		{ID: "e5", SchemaSlug: "page", Slug: "wool-socks", Status: "published"},
		{ID: "e5", SchemaSlug: "product", Slug: "wool-socks", Status: "draft"},
		{ID: "e5", SchemaSlug: "product", Slug: "nothing-staged", Status: "published"},
	} {
		if err := onProductChange(ev); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`); n != 0 {
		t.Fatalf("%d applied by events that must not apply", n)
	}
	if err := onProductChange(sdk.EntityEvent{ID: "e5", SchemaSlug: "product", Slug: "wool-socks", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e5'`); n != 6 {
		t.Errorf("socks variants = %d, want 6", n)
	}
	if n := scalar(t, `SELECT count(*) FROM product_options WHERE product_id = 'e5'`); n != 3 {
		t.Errorf("socks options = %d, want 3", n)
	}
}

func TestImportApplyChangesetCompletionSweeps(t *testing.T) {
	e := openApply(t)
	e.listSlugs("beeswax-candle")
	stageFixture(t, testImportID)
	if err := onImportCompleted(sdk.ImportEvent{Source: "csv"}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`); n != 0 {
		t.Fatalf("another source applied %d", n)
	}
	if err := onImportCompleted(sdk.ImportEvent{Source: "changeset", Created: 1}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied' AND slug = 'beeswax-candle'`); n != 1 {
		t.Errorf("the changeset completion did not apply the candle")
	}
}

func TestImportApplyRetentionDeletesOldRows(t *testing.T) {
	e := openApply(t)
	stageFixture(t, testImportID)
	if _, err := e.pool.Exec(context.Background(), "UPDATE "+e.schema+".import_items SET created_at = $1 WHERE slug IN ('canvas-tote', 'wool-socks')",
		now().Add(-importRetention-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := pruneImportItems(); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE slug IN ('canvas-tote', 'wool-socks')`); n != 0 {
		t.Errorf("%d old rows remain", n)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items`); n != 4 {
		t.Errorf("%d rows left, want the 4 recent ones", n)
	}
}

func TestImportGetSweepsBeforeAnswering(t *testing.T) {
	e := openApply(t)
	e.listSlugs("canvas-tote")
	stageFixture(t, testImportID)
	m := importGet(t)
	if m["applied"] != float64(1) || m["total"] != float64(6) || m["state"] != "running" {
		t.Fatalf("%v", m)
	}
}
