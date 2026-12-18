package main

import (
	"testing"
	"time"
)

// slugEntities answers entities.get by slug from a map of slug -> status and
// counts the calls.
func slugEntities(e *pgEnvT, live map[string]string, calls *int) {
	e.entities = func(fn string, args map[string]any) (any, error) {
		slug, _ := args["slug"].(string)
		*calls++
		st, ok := live[slug]
		if !ok {
			return map[string]any{}, nil
		}
		return map[string]any{"id": "e-" + slug, "schema_slug": "listing", "name": "Night Baker", "status": st,
			"published_at": time.Now().UTC().Format(time.RFC3339Nano), "attributes": map[string]any{"status": "open", "valid_through": "2030-06-01"}}, nil
	}
}

func TestPGPendingTickLinksRunPublishedPosts(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	live := map[string]string{}
	ids := map[string]int64{}
	for _, st := range []struct{ name, state, reason string }{
		{"Baker One", "ready", ""}, {"Baker Two", "staged", ""},
		{"Baker Three", "waiting_review", "not_auto"},
	} {
		id := pgPost(t, e, c, st.state, st.name)
		if st.reason != "" {
			seed(t, e, `UPDATE lst_pending SET reason = $2 WHERE id = $1`, id, st.reason)
		}
		ids[st.name] = id
		live[entrySlug(st.name, id)] = "published"
	}
	var calls int
	slugEntities(e, live, &calls)
	tick(t)
	tick(t) // a second tick changes nothing
	for name, id := range ids {
		if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE id = $1 AND state = 'published' AND entity_id = $2`, id, "e-"+entrySlug(name, id)); n != 1 {
			t.Errorf("%s: not linked", name)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry`); n != 3 {
		t.Errorf("expiry rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE method = 'submission' AND status = 'approved'`); n != 3 {
		t.Errorf("approved claims = %d", n)
	}
}

func TestPGPendingTickSkipsDraftOldAndHeldPosts(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	draft := pgPost(t, e, c, "staged", "Draft Baker")
	old := pgPost(t, e, c, "staged", "Old Baker")
	seed(t, e, `UPDATE lst_pending SET updated_at = now() - interval '4 days' WHERE id = $1`, old)
	held := pgPost(t, e, c, "waiting_review", "Held Baker")
	seed(t, e, `UPDATE lst_pending SET reason = 'first_post' WHERE id = $1`, held)
	var calls int
	slugEntities(e, map[string]string{entrySlug("Draft Baker", draft): "draft"}, &calls)
	tick(t)
	if calls != 1 {
		t.Errorf("entities.get calls = %d, want 1 (the draft only)", calls)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'published'`); n != 0 {
		t.Errorf("published rows = %d", n)
	}
}

// A published entity that already sits at entrySlug(name, id), made by someone
// else, is not the result of a not_staged or not_auto post: no link, no claim,
// no expiry row.
func TestPGPendingTickIgnoresForeignEntityAtTheSlug(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	for _, st := range []struct{ name, reason string }{{"Barista", "not_staged"}, {"Cashier", "not_auto"}} {
		id := pgPost(t, e, c, "waiting_review", st.name)
		seed(t, e, `UPDATE lst_pending SET reason = $2, created_at = now() WHERE id = $1`, id, st.reason)
	}
	e.entities = func(fn string, args map[string]any) (any, error) {
		slug, _ := args["slug"].(string)
		return map[string]any{"id": "e-" + slug, "schema_slug": "listing", "name": "Barista", "status": "published",
			"published_at": time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339Nano), "attributes": map[string]any{"status": "open"}}, nil
	}
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'waiting_review' AND coalesce(entity_id, '') = ''`); n != 2 {
		t.Errorf("waiting rows = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entry_expiry`); n != 0 {
		t.Errorf("expiry rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 0 {
		t.Errorf("claims = %d", n)
	}
}

// An entry that already has an expiry row leaves the pending row untouched.
func TestPGLinkPostSQLKeepsTheRowOnAnExpiryConflict(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "a@example.com")
	id := pgPost(t, e, c, "ready", "Night Baker")
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('n9', '2030-01-01', 1, 30, 'open')`)
	var cid int64
	if err := dbJSON(linkPostSQL, &cid, "n9", id, "status", validThroughAttr); err != errNoRows {
		t.Errorf("err = %v, cid = %d", err, cid)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE id = $1 AND state = 'ready' AND coalesce(entity_id, '') = ''`, id); n != 1 {
		t.Error("the pending row was changed")
	}
}
