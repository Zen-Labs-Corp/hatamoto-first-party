package main

import (
	"context"
	"encoding/json"
	"errors"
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

// stageFixture stages the Shopify fixture and queues every item, as a run of
// the import does; drop lists CSV lines to leave out.
func stageFixture(t *testing.T, id string, drop ...int) {
	t.Helper()
	stageOnly(t, id, drop...)
	if _, err := dbExecN(`UPDATE import_items SET state = 'queued', queued_at = $2::timestamptz WHERE import_id = $1`, id, stamp(now())); err != nil {
		t.Fatal(err)
	}
}

// stageOnly stages the Shopify fixture and leaves the items staged.
func stageOnly(t *testing.T, id string, drop ...int) {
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
	if err := dbJSON(sqlImportItem, &it, slug, queueCutoff()); err != nil || it == nil {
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
	if _, err := e.pool.Exec(context.Background(), "UPDATE "+e.schema+".import_items SET state = 'queued', queued_at = $1 WHERE slug = 'canvas-tote'", now()); err != nil {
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
	staged := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'queued'`)
	if err := applySweep(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`); n != 2 {
		t.Errorf("%d applied, want the 2 whose slug names an entry", n)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'dropped'`); n != staged-2 {
		t.Errorf("%d dropped, want the %d whose slug the publish did not make", n, staged-2)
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

func TestImportApplyNotOnProductPublish(t *testing.T) {
	e := openApply(t)
	e.listSlugs("wool-socks")
	stageFixture(t, testImportID)
	if err := onProductChange(sdk.EntityEvent{ID: "e5", SchemaSlug: "product", Slug: "wool-socks", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`) + scalar(t, `SELECT count(*) FROM variants`); n != 0 {
		t.Fatalf("a product publish applied an import: %d", n)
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

// Reading the page offers the batch to a run: it writes no product, drops the
// item of a slug that already names one and queues the rest.
func TestImportGetQueuesWithoutWritingProducts(t *testing.T) {
	e := openApply(t)
	e.listSlugs("canvas-tote")
	stageOnly(t, testImportID)
	m := importGet(t)
	if m["applied"] != float64(0) || m["total"] != float64(6) || m["state"] != "running" || m["next"] == nil {
		t.Fatalf("%v", m)
	}
	if n := scalar(t, `SELECT count(*) FROM variants`) + scalar(t, `SELECT count(*) FROM stock`); n != 0 {
		t.Fatalf("a page read wrote %d product rows", n)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'dropped' AND slug = 'canvas-tote'`); n != 1 {
		t.Error("the existing product's item is not dropped")
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'queued'`); n != 5 {
		t.Errorf("%d queued, want 5", n)
	}
	if m := importGet(t); m["applied"] != float64(1) {
		t.Errorf("a dropped item counts as done: %v", m)
	}
}

// A staged import never touches a product: not on a page read, not on a
// changeset publish, not on a product publish.
func TestImportApplyNeedsAQueuedItem(t *testing.T) {
	e := openApply(t)
	e.listSlugs("canvas-tote", "beeswax-candle")
	stageOnly(t, testImportID)
	for _, step := range []func(){
		func() { sweepFor("import sweep") },
		func() {
			_ = onProductChange(sdk.EntityEvent{ID: "e1", SchemaSlug: "product", Slug: "canvas-tote", Status: "published"})
		},
		func() { _ = onImportCompleted(sdk.ImportEvent{Source: "changeset"}) },
	} {
		step()
		if n := scalar(t, `SELECT count(*) FROM import_items WHERE state <> 'staged'`); n != 0 {
			t.Fatalf("%d items left the staged state", n)
		}
		if n := scalar(t, `SELECT count(*) FROM variants`) + scalar(t, `SELECT count(*) FROM stock`); n != 0 {
			t.Fatalf("a product was written: %d rows", n)
		}
	}
}

// Offering a batch to a run queues the slugs that name no product and drops the
// ones that do: an existing product is never overwritten, before or after the publish.
func TestImportApplyNeverOverwritesAnExistingProduct(t *testing.T) {
	e := openApply(t)
	stageOnly(t, testImportID)
	// canvas-tote existed before the run; the candle did not.
	e.listSlugs("canvas-tote")
	existing, err := listProductSlugs()
	if err != nil {
		t.Fatal(err)
	}
	for _, batch := range []int{1} {
		if err := queueBatch(testImportID, batch, existing); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE slug = 'canvas-tote' AND state = 'dropped'`); n != 1 {
		t.Fatal("the existing product's item is not dropped")
	}
	// The run publishes: the candle now names an entry too.
	e.listSlugs("canvas-tote", "beeswax-candle")
	if err := onImportCompleted(sdk.ImportEvent{Source: "changeset", Created: 1}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1'`) + scalar(t, `SELECT count(*) FROM stock WHERE product_id = 'e1'`); n != 0 {
		t.Errorf("the product that existed before the run got %d rows", n)
	}
	if n := scalar(t, `SELECT count(*) FROM stock WHERE product_id = 'e2' AND variant_key = ''`); n != 1 {
		t.Error("the product the run made did not get its stock")
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE state = 'applied'`); n != 1 {
		t.Errorf("%d applied, want only the candle", n)
	}
}

// A changeset that is never published expires: a product made by hand later
// with the same slug is left alone.
func TestImportApplyQueuedItemExpires(t *testing.T) {
	e := openApply(t)
	e.listSlugs("canvas-tote")
	stageFixture(t, testImportID)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return orig().Add(queueWindow + time.Hour) }
	if err := onImportCompleted(sdk.ImportEvent{Source: "changeset", Created: 1}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM variants WHERE product_id = 'e1'`); n != 0 {
		t.Errorf("an expired import wrote %d variants to a later product", n)
	}
}

// An item the run skipped, or the owner dropped in the changeset review, stays
// queued for ever. Once its window is over it must not block the later batches,
// and reading the page again must not restart that window.
func TestImportGetSettledBatchDoesNotBlockTheNext(t *testing.T) {
	e := openApply(t)
	e.listSlugs()
	stageOnly(t, testImportID)
	if _, err := dbExecN(`UPDATE import_items SET batch = CASE WHEN slug IN ('canvas-tote', 'wool-socks') THEN 1 ELSE 2 END WHERE import_id = $1`, testImportID); err != nil {
		t.Fatal(err)
	}
	batchOf := func(m map[string]any) float64 {
		n, _ := m["next"].(map[string]any)
		b, _ := n["batch"].(float64)
		return b
	}
	if b := batchOf(importGet(t)); b != 1 {
		t.Fatalf("offered batch %v, want 1", b)
	}
	if b := batchOf(importGet(t)); b != 1 {
		t.Fatalf("a batch inside its window was replaced by batch %v", b)
	}
	old := stamp(now().Add(-queueWindow - time.Hour))
	if _, err := dbExecN(`UPDATE import_items SET queued_at = $2::timestamptz WHERE import_id = $1 AND batch = 1 AND state = 'queued'`, testImportID, old); err != nil {
		t.Fatal(err)
	}
	if b := batchOf(importGet(t)); b != 2 {
		t.Fatalf("offered batch %v after batch 1 settled, want 2", b)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE batch = 1 AND queued_at > $1::timestamptz`, old); n != 0 {
		t.Errorf("reading the page restarted the window of %d expired items", n)
	}
}

// The owner drops an entry in the changeset review. The publish settles it, so
// the next batch is offered at once and not after the queue window.
func TestImportGetDroppedInReviewDoesNotBlockTheNext(t *testing.T) {
	e := openApply(t)
	e.listSlugs()
	stageOnly(t, testImportID)
	if _, err := dbExecN(`UPDATE import_items SET batch = CASE WHEN slug IN ('canvas-tote', 'wool-socks') THEN 1 ELSE 2 END WHERE import_id = $1`, testImportID); err != nil {
		t.Fatal(err)
	}
	batchOf := func(m map[string]any) float64 {
		n, _ := m["next"].(map[string]any)
		b, _ := n["batch"].(float64)
		return b
	}
	if b := batchOf(importGet(t)); b != 1 {
		t.Fatalf("offered batch %v, want 1", b)
	}
	// An unrelated changeset publishes first: batch 1 stays as it is.
	e.listSlugs("unrelated")
	if err := onImportCompleted(sdk.ImportEvent{Source: "changeset", Created: 1}); err != nil {
		t.Fatal(err)
	}
	if b := batchOf(importGet(t)); b != 1 {
		t.Fatalf("an unrelated publish moved the offer to batch %v", b)
	}
	// The import's changeset publishes canvas-tote; wool-socks was dropped in the review.
	e.listSlugs("canvas-tote")
	if err := onImportCompleted(sdk.ImportEvent{Source: "changeset", Created: 1}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, `SELECT count(*) FROM import_items WHERE slug = 'wool-socks' AND state = 'dropped'`); n != 1 {
		t.Fatal("the entry dropped in the review is not settled")
	}
	if b := batchOf(importGet(t)); b != 2 {
		t.Fatalf("offered batch %v after batch 1 was published, want 2", b)
	}
}

// A catalogue longer than the pages that are read is refused, not read short.
func TestImportRefusesATruncatedProductList(t *testing.T) {
	e := openApply(t)
	e.listSlugs()
	next := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return next(fn, args, out)
		}
		return json.Unmarshal([]byte(`{"items":[],"next_cursor":"more"}`), out)
	}
	if _, err := listProductSlugs(); !errors.Is(err, errTooManyProducts) {
		t.Fatalf("err = %v", err)
	}
	stageOnly(t, testImportID)
	resp, err := serve(importRequest("GET", "owner", "", false))
	if err != nil || resp.Status != 413 {
		t.Fatalf("GET = %d %v %s", resp.Status, err, resp.Body)
	}
	if n := e.count(t, "state = 'queued'"); n != 0 {
		t.Errorf("%d items queued from a cut list", n)
	}
	p := fixturePart(t, "import_shopify.csv", sourceShopify)
	p.Import = testImportID
	req := importRequest("POST", "owner", importBody(t, p), false)
	req.Query = map[string][]string{"dry": {"1"}}
	if resp, err := serve(req); err != nil || resp.Status != 413 {
		t.Fatalf("dry run = %d %v %s", resp.Status, err, resp.Body)
	}
}
