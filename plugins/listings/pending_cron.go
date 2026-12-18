package main

import (
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron("pending", onPending)
}

// Plugin caps per rolling hour, under the rule's 200 updates and 60 creates.
const (
	updatesPerHour = 190
	createsPerHour = 55
	promoteUpdates = 20 // updates made ready in one tick
	demoteBatch    = 20
)

// expireSQL queues a close for each entry past its end date whose status still
// equals the value it reopens to ($1 is the status attribute). An entry marked
// filled or closed is not touched. It has no contributor: the entry expires
// even after the contributor is gone.
const expireSQL = `INSERT INTO lst_pending (contributor_id, kind, action, entity_id, schema_slug, name, attrs, state)
SELECT NULL, 'update', 'expire', x.entity_id, e.schema_slug, '-', jsonb_build_object($1::text, 'closed'), 'queued'
FROM lst_entry_expiry x JOIN lst_entries e ON e.entity_id = x.entity_id
WHERE x.ends_at < (now() AT TIME ZONE 'UTC')::date AND x.reopen <> '' AND e.status = x.reopen
 AND NOT EXISTS (SELECT 1 FROM lst_pending p WHERE p.entity_id = x.entity_id AND p.state IN ('waiting_review', 'queued', 'ready', 'staged'))
ORDER BY x.ends_at LIMIT 20 ON CONFLICT DO NOTHING`

// promoteSQL makes queued rows of one kind ready: only when no row is ready
// (a batch never mixes a create with updates) and under the hourly cap. %s
// placeholders are filled by the two constants below; $1 limit, $2 cap.
const promoteSQL = `UPDATE lst_pending SET state = 'ready', ready_at = now(), updated_at = now()
WHERE id IN (SELECT id FROM lst_pending WHERE state = 'queued' AND kind = $3::text ORDER BY updated_at, id LIMIT $1::int)
 AND NOT EXISTS (SELECT 1 FROM lst_pending WHERE state = 'ready')
 AND (SELECT count(*) FROM lst_pending WHERE kind = $3::text AND ready_at > now() - interval '1 hour') < $2::int`

// staleSQL lists ready rows the run did not publish within the window.
const staleSQL = `SELECT coalesce(jsonb_agg(` + pendingCols + `), '[]'::jsonb)
FROM (SELECT * FROM lst_pending WHERE state = 'ready' AND ready_at < now() - make_interval(secs => $1::int) ORDER BY ready_at, id LIMIT $2::int) q`

// onPending runs every minute: queue expiries, turn stale ready rows into
// "waiting for the owner" (or published, when the update is live), then make
// the next rows ready for the publish run. A step that fails is logged by its
// number; the job never fails. The run only reads, every state change is here.
func onPending(sdk.CronEvent) error {
	s, ok := readSettings()
	if !ok {
		return nil
	}
	start := now()
	steps := []func() error{
		func() error { return dbExec(expireSQL, s.attr("status_attr")) },
		demoteStale,
		func() error { return dbExec(promoteSQL, promoteUpdates, updatesPerHour, "update") },
		func() error { return dbExec(promoteSQL, 1, createsPerHour, "create") },
		func() error { return relinkPosts(s) },
	}
	for i, step := range steps {
		if now().Sub(start) > sweepBudget {
			return nil
		}
		if err := step(); err != nil {
			logLine("listings pending step failed: " + strconv.Itoa(i))
		}
	}
	return nil
}

// demoteStale handles each ready row older than the ready window. A create the
// run did not publish waits for the owner. When its slug is free a held
// changeset may still publish it, so a late event links (not_auto); when the
// slug is taken the run never staged it (stageCreate refuses a taken slug), so
// it is not_staged; it still links when an entry of its exact slug turns up
// (the slug carries the row id, linkPost checks it).
// An update whose values are live is confirmed; any other waits.
func demoteStale() error {
	var rows []pendingRow
	if err := dbJSON(staleSQL, &rows, readyWindow, demoteBatch); err != nil {
		return err
	}
	var firstErr error
	for _, r := range rows {
		var err error
		if r.Kind == "update" && updateIsLive(r) {
			err = confirmUpdate(r)
		} else {
			err = dbExec(`UPDATE lst_pending SET state = 'waiting_review', reason = $2::text, updated_at = now() WHERE id = $1::bigint AND state = 'ready'`, r.ID, staleReason(r))
		}
		if err != nil {
			logID("listings pending demote failed", strconv.FormatInt(r.ID, 10))
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// slugIndexedSQL is true when a published entry of the schema is indexed under
// the slug: its public path ends in it. $1 schema, $2 slug.
const slugIndexedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_entries WHERE schema_slug = $1::text AND (path = $2::text OR right(path, length($2::text) + 1) = '/' || $2::text)))`

// staleReason is the reason of a ready row the run did not publish: not_staged
// for a create whose slug is taken by a published entry, or when that cannot be
// told; not_auto otherwise. The hook cannot call entities.slug_taken (runs
// only), so the index of published entries answers.
func staleReason(r pendingRow) string {
	if r.Kind != "create" {
		return "not_auto"
	}
	var taken bool
	if err := dbJSON(slugIndexedSQL, &taken, r.Schema, entrySlug(r.Name, r.ID)); err != nil || taken {
		return "not_staged"
	}
	return "not_auto"
}

// updateIsLive reports whether every attribute of the update equals the live
// entry's. Any doubt (host error, missing entry) is false.
func updateIsLive(r pendingRow) bool {
	var e entryRef
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": r.EntityID}, &e); err != nil || e.ID == "" {
		return false
	}
	for k, v := range r.Attrs {
		if !sameValue(v, e.Attributes[k]) {
			return false
		}
	}
	return true
}

// confirmUpdate marks a live update published and refreshes the end date of
// the entry from its live valid_through.
func confirmUpdate(r pendingRow) error {
	var e entryRef
	_ = callHost(sdk.FnEntitiesGet, map[string]any{"id": r.EntityID}, &e)
	if d, _ := e.Attributes[validThroughAttr].(string); d != "" {
		if _, err := time.Parse("2006-01-02", d); err == nil {
			if err := dbExec(`UPDATE lst_entry_expiry SET ends_at = $2::date, updated_at = now() WHERE entity_id = $1::text`, r.EntityID, d); err != nil {
				return err
			}
		}
	}
	return dbExec(`UPDATE lst_pending SET state = 'published', decided_at = now(), updated_at = now() WHERE id = $1::bigint AND state = 'ready'`, r.ID)
}
