package main

import (
	"fmt"
	"testing"

	"hatamoto.dev/sdk"
)

func pendingEnv(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	e.entities = func(fn string, args map[string]any) (any, error) {
		id, _ := args["id"].(string)
		if id == "live" {
			return map[string]any{"id": id, "schema_slug": "listing", "name": "Live", "attributes": map[string]any{"status": "closed", "valid_through": "2031-05-05"}}, nil
		}
		return map[string]any{"id": id, "schema_slug": "listing", "name": "Other", "attributes": map[string]any{"status": "open"}}, nil
	}
	return e
}

// seedExpiring adds an indexed entry with an expiry row.
func seedExpiring(t *testing.T, e *pgEnvT, id, status, endsAt string) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', $2)`, id, status)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, $2::date, 1, 30, 'open')`, id, endsAt)
}

func tick(t *testing.T) {
	t.Helper()
	if err := onPending(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
}

func TestPGPendingExpiryQueuesOnce(t *testing.T) {
	e := pendingEnv(t)
	seedExpiring(t, e, "due", "open", "2020-01-01")
	seedExpiring(t, e, "closed", "closed", "2020-01-01")
	seedExpiring(t, e, "filled", "filled", "2020-01-01")
	seedExpiring(t, e, "future", "open", "2999-01-01")
	seedExpiring(t, e, "busy", "open", "2020-01-01")
	seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state) VALUES ('update', 'x', 'busy', 'listing', '-', '{}', 'waiting_review')`)
	tick(t)
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE action = 'expire'`); n != 1 {
		t.Fatalf("expiry rows = %d, want 1", n)
	}
	var r struct{ Kind, State, Status string }
	if err := dbJSON(`SELECT jsonb_build_object('kind', kind, 'state', state, 'status', attrs->>'status') FROM lst_pending WHERE entity_id = 'due'`, &r); err != nil {
		t.Fatal(err)
	}
	if r.Kind != "update" || r.Status != "closed" || r.State != "ready" {
		t.Errorf("due row = %+v", r)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE contributor_id IS NOT NULL`); n != 0 {
		t.Error("expiry carries a contributor")
	}
}

func seedQueued(t *testing.T, e *pgEnvT, kind string, n int) {
	t.Helper()
	for i := range n {
		id := ""
		if kind == "update" {
			id = fmt.Sprintf("u%03d", i)
			seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, id)
			seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state) VALUES ('update', 'x', $1, 'listing', '-', '{"status":"closed"}', 'queued')`, id)
			continue
		}
		c := pgContributor(t, e, fmt.Sprintf("c%d@example.com", i))
		seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state) VALUES ($1, 'create', 'listing', 'n', '{}', 'queued')`, c)
	}
}

func TestPGPendingPromotion(t *testing.T) {
	e := pendingEnv(t)
	seedQueued(t, e, "update", 25)
	seedQueued(t, e, "create", 2)
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'ready' AND kind = 'update'`); n != 20 {
		t.Fatalf("ready updates = %d, want 20", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'ready' AND kind = 'create'`); n != 0 {
		t.Fatal("a create was made ready beside updates")
	}
	tick(t) // a ready row is open: nothing moves
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'ready'`); n != 20 {
		t.Fatalf("ready after second tick = %d", n)
	}
	seed(t, e, `UPDATE lst_pending SET state = 'published' WHERE state = 'ready'`)
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'ready' AND kind = 'update'`); n != 5 {
		t.Fatalf("second batch = %d, want 5", n)
	}
	seed(t, e, `UPDATE lst_pending SET state = 'published' WHERE state = 'ready'`)
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'ready' AND kind = 'create'`); n != 1 {
		t.Fatalf("ready creates = %d, want exactly 1", n)
	}
}

func TestPGPendingHourCaps(t *testing.T) {
	e := pendingEnv(t)
	seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state, ready_at)
 SELECT 'update', 'x', 'old' || g, 'listing', '-', '{}', 'published', now() - interval '10 minutes' FROM generate_series(1, 190) g`)
	c := pgContributor(t, e, "cap@example.com")
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, ready_at)
 SELECT $1, 'create', 'listing', 'n', '{}', 'published', now() - interval '10 minutes' FROM generate_series(1, 55) g`, c)
	seedQueued(t, e, "update", 1)
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state) VALUES ($1, 'create', 'listing', 'n', '{}', 'queued')`, c)
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'queued'`); n != 2 {
		t.Errorf("queued after capped tick = %d, want 2", n)
	}
	seed(t, e, `UPDATE lst_pending SET ready_at = now() - interval '2 hours' WHERE state = 'published'`)
	tick(t)
	if n := count(t, e, `SELECT count(*) FROM lst_pending WHERE state = 'ready' AND kind = 'update'`); n != 1 {
		t.Errorf("update after the hour passed: ready = %d", n)
	}
}

func TestPGPendingStaleReadyRows(t *testing.T) {
	e := pendingEnv(t)
	c := pgContributor(t, e, "s@example.com")
	seedExpiring(t, e, "live", "open", "2020-01-01")
	seedExpiring(t, e, "notlive", "open", "2020-01-01")
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, ready_at) VALUES ($1, 'create', 'listing', 'n', '{}', 'ready', now() - interval '200 seconds')`, c)
	seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state, ready_at) VALUES
 ('update', 'x', 'live', 'listing', '-', '{"status":"closed"}', 'ready', now() - interval '200 seconds'),
 ('update', 'x', 'notlive', 'listing', '-', '{"status":"closed"}', 'ready', now() - interval '200 seconds')`)
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, ready_at) VALUES ($1, 'create', 'listing', 'taken', '{}', 'ready', now() - interval '200 seconds')`, c)
	var tid int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM lst_pending WHERE name = 'taken'`, &tid); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, path) VALUES ('owner', 'listing', 'published', $1)`, "/listing/"+entrySlug("taken", tid))
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, ready_at) VALUES ($1, 'create', 'listing', 'fresh', '{}', 'ready', now() - interval '10 seconds')`, c)
	if err := demoteStale(); err != nil {
		t.Fatal(err)
	}
	check := func(where, state, reason string) {
		t.Helper()
		var r struct{ State, Reason string }
		if err := dbJSON(`SELECT jsonb_build_object('state', state, 'reason', reason) FROM lst_pending WHERE `+where, &r); err != nil {
			t.Fatal(err)
		}
		if r.State != state || r.Reason != reason {
			t.Errorf("%s = %+v, want %s/%s", where, r, state, reason)
		}
	}
	check(`kind = 'create' AND name = 'n'`, "waiting_review", "not_auto")
	check(`name = 'taken'`, "waiting_review", "not_staged")
	check(`entity_id = 'live'`, "published", "")
	check(`entity_id = 'notlive'`, "waiting_review", "not_auto")
	check(`name = 'fresh'`, "ready", "")
	var d string
	if err := dbJSON(`SELECT to_jsonb(ends_at::text) FROM lst_entry_expiry WHERE entity_id = 'live'`, &d); err != nil || d != "2031-05-05" {
		t.Errorf("ends_at = %q %v", d, err)
	}
}
