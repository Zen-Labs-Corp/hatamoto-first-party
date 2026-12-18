package main

import (
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pgLiveEntity makes entities.get answer with the given schema and attributes.
func pgLiveEntity(e *pgEnvT, schema string, attrs map[string]any) {
	e.entities = func(fn string, args map[string]any) (any, error) {
		return map[string]any{"id": args["id"], "schema_slug": schema, "name": "Night Baker", "status": "published",
			"published_at": time.Now().UTC().Format(time.RFC3339Nano), "attributes": attrs}, nil
	}
}

func pgPost(t *testing.T, e *pgEnvT, cid int64, state, name string) int64 {
	t.Helper()
	var id int64
	err := dbJSON(`INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, days) VALUES ($1::bigint, 'create', 'listing', $2::text,
 '{"status":"open","valid_through":"2030-06-01"}', $3::text, 30) RETURNING to_jsonb(id)`, &id, cid, name, state)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func firePost(t *testing.T, entity, schema, slug string) {
	t.Helper()
	fire(t, sdk.EntityPublished, sdk.EntityEvent{ID: entity, SchemaSlug: schema, Slug: slug, Status: "published"})
}

func TestPGPostLinkedOnce(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	pgLiveEntity(e, "listing", map[string]any{"status": "open", "valid_through": "2030-06-01"})
	id := pgPost(t, e, c, "ready", "Night Baker")
	slug := entrySlug("Night Baker", id)
	firePost(t, "n1", "listing", slug)
	firePost(t, "n1", "listing", slug) // a second event changes nothing
	var r struct {
		State, Entity string
	}
	if err := dbJSON(`SELECT jsonb_build_object('state', state, 'entity', entity_id) FROM lst_pending WHERE id = $1::bigint`, &r, id); err != nil || r.State != "published" || r.Entity != "n1" {
		t.Fatalf("pending = %+v %v", r, err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry WHERE entity_id = 'n1' AND ends_at = '2030-06-01' AND reopen = 'open' AND pending_id = $1 AND days = 30`, id); n != 1 {
		t.Errorf("expiry rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'n1' AND contributor_id = $1 AND method = 'submission' AND status = 'approved' AND slot = 1`, c); n != 1 {
		t.Errorf("approved claims = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'n1'`); n != 1 {
		t.Errorf("claims = %d", n)
	}
	if _, err := managedEntry(c, "n1"); err != nil {
		t.Errorf("the contributor does not manage the entry: %v", err)
	}
	if has, _ := hasPublished(c); !has {
		t.Error("hasPublished is false after linking")
	}
}

func TestPGPostNotLinkedWhenTheSlugOrTypeDiffers(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	pgLiveEntity(e, "listing", map[string]any{"status": "open"})
	id := pgPost(t, e, c, "ready", "Night Baker")
	suffix := "-" + strconv.FormatInt(id, 10)
	firePost(t, "n2", "listing", "other-name"+suffix) // someone else's entry that ends in the id
	firePost(t, "n3", "listing", "night-baker-"+strconv.FormatInt(id+1, 10))
	pgLiveEntity(e, "offer", map[string]any{})
	e.settings = `{"schema_slugs":"listing,offer"}`
	firePost(t, "n4", "offer", entrySlug("Night Baker", id)) // wrong schema
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry`); n != 0 {
		t.Errorf("expiry rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 0 {
		t.Errorf("claims = %d", n)
	}
	if st, _, _ := (postEnv{}).state(t, id); st != "ready" {
		t.Errorf("state = %s", st)
	}
}

// A row the plugin never staged (schema guard, held for the owner) must not link
// when an entry with its slug is published later, say a republished one.
func TestPGPostNotLinkedFromAnUnstagedRow(t *testing.T) {
	for _, reason := range []string{"not_covered", "first_post"} {
		e := openPG(t)
		c := pgContributor(t, e, "a@example.com")
		pgLiveEntity(e, "listing", map[string]any{"status": "open"})
		id := pgPost(t, e, c, "waiting_review", "Christmas Market")
		seed(t, e, `UPDATE lst_pending SET reason = $2 WHERE id = $1`, id, reason)
		firePost(t, "n9", "listing", entrySlug("Christmas Market", id))
		if st, _, _ := (postEnv{}).state(t, id); st != "waiting_review" {
			t.Errorf("%s: state = %s", reason, st)
		}
		if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry`) + count(t, e, `SELECT count(*) FROM lst_claims`); n != 0 {
			t.Errorf("%s: expiry and claims = %d", reason, n)
		}
	}
}

func TestPGPostLateLinkFromAHeldRow(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	pgLiveEntity(e, "listing", map[string]any{"status": "open"})
	id := pgPost(t, e, c, "waiting_review", "Night Baker")
	seed(t, e, `UPDATE lst_pending SET reason = 'not_auto' WHERE id = $1`, id)
	firePost(t, "n5", "listing", entrySlug("Night Baker", id))
	if st, _, _ := (postEnv{}).state(t, id); st != "published" {
		t.Errorf("state = %s", st)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'n5' AND status = 'approved'`); n != 1 {
		t.Errorf("claims = %d", n)
	}
	// the end date comes from the post's valid_through
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry WHERE entity_id = 'n5' AND ends_at = '2030-06-01'`); n != 1 {
		t.Errorf("end date not taken from the post")
	}
}

func TestPGPostEndDateRefreshAndUpdateConfirm(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('n6', '2030-01-01', 1, 30, 'open')`)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ('n6', 'listing', 'open')`)
	var partial int64
	if err := dbJSON(`INSERT INTO lst_pending (contributor_id, kind, entity_id, schema_slug, name, attrs, state) VALUES ($1::bigint, 'edit', 'n6', 'listing', 'Night Baker', '{"status":"closed","summary":"New"}', 'ready') RETURNING to_jsonb(id)`, &partial, c); err != nil {
		t.Fatal(err)
	}
	pgLiveEntity(e, "listing", map[string]any{"status": "closed", "summary": "Old", "valid_through": "2031-02-02"})
	firePost(t, "n6", "listing", "something-without-id-x")
	if st, _, _ := (postEnv{}).state(t, partial); st != "ready" {
		t.Errorf("a partly matching row was confirmed: %s", st)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry WHERE entity_id = 'n6' AND ends_at = '2031-02-02'`); n != 1 {
		t.Error("end date not refreshed")
	}
	pgLiveEntity(e, "listing", map[string]any{"status": "closed", "summary": "New", "valid_through": "2031-02-02"})
	firePost(t, "n6", "listing", "something-without-id-x")
	if st, _, _ := (postEnv{}).state(t, partial); st != "published" {
		t.Errorf("a matching row is %s", st)
	}
}

func TestPGPostDeleteDropsExpiryAndClosesRows(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('n7', '2030-01-01', 1, 30, 'open')`)
	var open, done int64
	if err := dbJSON(`INSERT INTO lst_pending (contributor_id, kind, entity_id, schema_slug, name, attrs, state) VALUES ($1::bigint, 'edit', 'n7', 'listing', 'x', '{}', 'waiting_review') RETURNING to_jsonb(id)`, &open, c); err != nil {
		t.Fatal(err)
	}
	if err := dbJSON(`INSERT INTO lst_pending (contributor_id, kind, entity_id, schema_slug, name, attrs, state) VALUES ($1::bigint, 'edit', 'n7', 'listing', 'y', '{}', 'published') RETURNING to_jsonb(id)`, &done, c); err != nil {
		t.Fatal(err)
	}
	fire(t, sdk.EntityDeleted, sdk.EntityEvent{ID: "n7", SchemaSlug: "listing"})
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry WHERE entity_id = 'n7'`); n != 0 {
		t.Error("expiry row kept")
	}
	if st, _, _ := (postEnv{}).state(t, open); st != "rejected" {
		t.Errorf("open row is %s", st)
	}
	if st, _, _ := (postEnv{}).state(t, done); st != "published" {
		t.Errorf("finished row is %s", st)
	}
}

// A post nobody staged (held for the owner) or an entry that is already
// indexed or only updated never becomes the entry of a post, whatever its slug.
func TestPGPostNotLinkedFromHeldOrUpdatedEntry(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	pgLiveEntity(e, "listing", map[string]any{"status": "open"})

	held := pgPost(t, e, c, "waiting_review", "Joes Pizza")
	seed(t, e, `UPDATE lst_pending SET reason = 'first_post' WHERE id = $1`, held)
	firePost(t, "h1", "listing", entrySlug("Joes Pizza", held))

	ready := pgPost(t, e, c, "ready", "Night Baker")
	fire(t, sdk.EntityUpdated, sdk.EntityEvent{ID: "h2", SchemaSlug: "listing", Slug: entrySlug("Night Baker", ready), Status: "published"})

	indexed := pgPost(t, e, c, "ready", "Old Bakery")
	seedEntry(t, e, entrySeed{id: "h3"})
	firePost(t, "h3", "listing", entrySlug("Old Bakery", indexed))

	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry`); n != 0 {
		t.Errorf("expiry rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 0 {
		t.Errorf("claims = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state IN ('ready', 'waiting_review')`); n != 3 {
		t.Errorf("open posts = %d", n)
	}
}

// An edit that renames the entry is not confirmed while the live name is the
// old one, even when every attribute already matches.
func TestPGPostRenameNotConfirmedUntilLive(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('n8', '2030-01-01', 1, 30, 'open')`)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ('n8', 'listing', 'open')`)
	var id int64
	if err := dbJSON(`INSERT INTO lst_pending (contributor_id, kind, entity_id, schema_slug, name, attrs, state) VALUES ($1::bigint, 'edit', 'n8', 'listing', 'Night Bakery', '{"summary":"Same"}', 'staged') RETURNING to_jsonb(id)`, &id, c); err != nil {
		t.Fatal(err)
	}
	pgLiveEntity(e, "listing", map[string]any{"summary": "Same"}) // the live name is Night Baker
	firePost(t, "n8", "listing", "night-baker")
	if st, _, _ := (postEnv{}).state(t, id); st != "staged" {
		t.Errorf("a rename was confirmed with the old name live: %s", st)
	}
}

func TestPGPostLinksFromNotStaged(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	pgLiveEntity(e, "listing", map[string]any{"status": "open", "valid_through": "2030-06-01"})
	id := pgPost(t, e, c, "waiting_review", "Night Baker")
	seed(t, e, `UPDATE lst_pending SET reason = 'not_staged' WHERE id = $1`, id)
	held := pgPost(t, e, c, "waiting_review", "Day Baker")
	seed(t, e, `UPDATE lst_pending SET reason = 'first_post' WHERE id = $1`, held)
	firePost(t, "n1", "listing", entrySlug("Night Baker", id))
	firePost(t, "n1", "listing", entrySlug("Night Baker", id))
	firePost(t, "n2", "listing", entrySlug("Day Baker", held))
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE id = $1 AND state = 'published' AND entity_id = 'n1'`, id); n != 1 {
		t.Errorf("not_staged row not linked: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry WHERE entity_id = 'n1'`); n != 1 {
		t.Errorf("expiry rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'n1' AND method = 'submission' AND status = 'approved'`); n != 1 {
		t.Errorf("approved claims = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE id = $1 AND state = 'waiting_review'`, held); n != 1 {
		t.Error("a held post was linked")
	}
}
