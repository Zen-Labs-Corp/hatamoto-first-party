package main

import (
	"testing"
)

// featuredSpend seeds a spend of a plan with featuredDays; entity is set for a
// renew or feature spend, empty for a post that maps through its pending id.
func featuredSpend(t *testing.T, e *pgEnvT, cid int64, pending int64, entity string, featuredDays int) int64 {
	t.Helper()
	reason := "feature"
	if entity == "" {
		reason = "entry"
	}
	seed(t, e, `INSERT INTO lst_credits (contributor_id, delta, reason, kind, entity_id, pending_id, featured_days, status, created_at, updated_at)
 VALUES ($1, -1, $2, 'entry', $3, NULLIF($4::bigint, 0), $5, 'done', $6::timestamptz, $6::timestamptz)`, cid, reason, entity, pending, featuredDays, stamp(now()))
	return count(t, e, "SELECT max(id) FROM lst_credits")
}

func featuredEntry(t *testing.T, e *pgEnvT, entity string, pending int64) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, entity)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2999-01-01', $2, 30, 'open')`, entity, pending)
}

func dayOf(offset int) string { return now().UTC().AddDate(0, 0, offset).Format("2006-01-02") }

func queuedFeature(t *testing.T, e *pgEnvT, entity, action string) (feat, until string, rows int64) {
	t.Helper()
	rows = count(t, e, `SELECT count(*) FROM lst_pending WHERE entity_id = $1 AND action = $2`, entity, action)
	if rows == 0 {
		return
	}
	var r struct {
		Feat  string `json:"feat"`
		Until string `json:"until"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('feat', attrs->>'featured', 'until', coalesce(attrs->>'featured_until', ''))
FROM lst_pending WHERE entity_id = $1 AND action = $2 ORDER BY id DESC LIMIT 1`, &r, entity, action); err != nil {
		t.Fatal(err)
	}
	return r.Feat, r.Until, rows
}

// finishPending clears the open row, as the run does once it published it.
func finishPending(t *testing.T, e *pgEnvT, entity string) {
	t.Helper()
	seed(t, e, `UPDATE lst_pending SET state = 'published' WHERE entity_id = $1`, entity)
}

func TestPGLedgerFeaturedAppliesOnce(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	featuredEntry(t, e, "ent1", 41)
	spend := featuredSpend(t, e, cid, 41, "", 7)
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	feat, until, rows := queuedFeature(t, e, "ent1", "feature")
	if feat != "true" || until != dayOf(7) || rows != 1 {
		t.Fatalf("queued = %s %s rows %d, want true %s 1", feat, until, rows, dayOf(7))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE entity_id = 'ent1' AND contributor_id IS NULL AND kind = 'update' AND state = 'queued'
 AND (SELECT count(*) FROM jsonb_object_keys(attrs)) = 2`); n != 1 {
		t.Error("the update carries more than the two rule fields")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_credits WHERE id = $1 AND applied_at IS NOT NULL AND entity_id = 'ent1' AND featured_until = $2::date`, spend, dayOf(7)); n != 1 {
		t.Error("the spend is not marked applied")
	}
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, _, rows := queuedFeature(t, e, "ent1", "feature"); rows != 1 {
		t.Errorf("a second run queued again: %d rows", rows)
	}
}

func TestPGLedgerFeaturedWaitsForTheEntry(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	spend := featuredSpend(t, e, cid, 42, "", 7) // the post is not indexed yet
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending`); n != 0 {
		t.Fatalf("queued %d rows for an entry that is not live", n)
	}
	featuredEntry(t, e, "ent2", 42)
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, until, rows := queuedFeature(t, e, "ent2", "feature"); rows != 1 || until != dayOf(7) {
		t.Errorf("later run: %s rows %d", until, rows)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_credits WHERE id = $1 AND applied_at IS NOT NULL`, spend); n != 1 {
		t.Error("not applied")
	}
}

func TestPGLedgerFeaturedBusyEntryRetries(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	featuredEntry(t, e, "ent3", 43)
	seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state) VALUES ('update', 'renew', 'ent3', 'listing', '-', '{}', 'queued')`)
	featuredSpend(t, e, cid, 0, "ent3", 5)
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, _, rows := queuedFeature(t, e, "ent3", "feature"); rows != 0 {
		t.Fatal("queued over an open change")
	}
	finishPending(t, e, "ent3")
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, until, rows := queuedFeature(t, e, "ent3", "feature"); rows != 1 || until != dayOf(5) {
		t.Errorf("retry: %s rows %d", until, rows)
	}
}

func TestPGLedgerFeaturedStacks(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	featuredEntry(t, e, "ent4", 44)
	featuredSpend(t, e, cid, 0, "ent4", 7)
	featuredSpend(t, e, cid, 0, "ent4", 7)
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, until, rows := queuedFeature(t, e, "ent4", "feature"); rows != 1 || until != dayOf(7) {
		t.Fatalf("first tick: %s rows %d", until, rows)
	}
	finishPending(t, e, "ent4")
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, until, rows := queuedFeature(t, e, "ent4", "feature"); rows != 2 || until != dayOf(14) {
		t.Errorf("second tick: %s rows %d, want %s 2", until, rows, dayOf(14))
	}
}

func TestPGLedgerFeaturedEnds(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	featuredEntry(t, e, "ent5", 45)
	spend := featuredSpend(t, e, cid, 0, "ent5", 7)
	seed(t, e, `UPDATE lst_credits SET applied_at = $2::timestamptz, featured_until = $3::date WHERE id = $1`, spend, stamp(now()), dayOf(-1))
	// Still featured through its last day: nothing ends it.
	seed(t, e, `UPDATE lst_credits SET featured_until = $2::date WHERE id = $1`, spend, dayOf(0))
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, _, rows := queuedFeature(t, e, "ent5", "unfeature"); rows != 0 {
		t.Fatal("ended on the last day")
	}
	seed(t, e, `UPDATE lst_credits SET featured_until = $2::date WHERE id = $1`, spend, dayOf(-1))
	for i := 0; i < 2; i++ {
		if err := ledgerFeatured(now()); err != nil {
			t.Fatal(err)
		}
	}
	feat, _, rows := queuedFeature(t, e, "ent5", "unfeature")
	if feat != "false" || rows != 1 {
		t.Fatalf("unfeature = %s rows %d", feat, rows)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_credits WHERE id = $1 AND unfeatured_at IS NOT NULL`, spend); n != 1 {
		t.Error("the spend is not marked ended")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE entity_id = 'ent5' AND attrs ? 'featured_until'`); n != 0 {
		t.Error("the end update carries a date")
	}
}

func TestPGLedgerFeaturedRenewKeepsIt(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	featuredEntry(t, e, "ent6", 46)
	featuredSpend(t, e, cid, 0, "ent6", 7)
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	finishPending(t, e, "ent6")
	// A renew is a status and date update: the sweep queues nothing more while the window runs.
	seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state) VALUES ('update', 'renew', 'ent6', 'listing', '-', '{"status":"open"}', 'published')`)
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE entity_id = 'ent6' AND action IN ('feature', 'unfeature')`); n != 1 {
		t.Errorf("feature rows = %d, want only the first", n)
	}
}

func TestPGLedgerFeaturedSkipsReturnedSpend(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 1, "cs_featret")
	featuredEntry(t, e, "ent7", 47)
	sp, err := ledgerSpend(cid, "renew", "ent7", nil, now())
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE lst_credits SET featured_days = 7 WHERE id = $1`, sp.ID)
	if ok, err := ledgerReturn(sp.ID, now()); err != nil || !ok {
		t.Fatalf("return = %v, %v", ok, err)
	}
	if err := ledgerFeatured(now()); err != nil {
		t.Fatal(err)
	}
	if _, _, rows := queuedFeature(t, e, "ent7", "feature"); rows != 0 {
		t.Errorf("a returned spend queued %d feature updates", rows)
	}
}
