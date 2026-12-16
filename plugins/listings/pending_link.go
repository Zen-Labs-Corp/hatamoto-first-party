package main

import (
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// Linking a published entry to the post it came from. The create is staged
// with the slug "<name>-<pending id>" (entrySlug); the entity event carries the
// slug, so the id is read from it and the slug is checked again against the
// stored name. There is no matching by name, phone or postcode. Ownership is an
// approved claim of method submission; lst_entry_expiry holds no contributor.

// openCreateStates are the states a create can be linked from: a late event of
// a post the hook cron already moved to waiting_review still links.
const openCreateStates = `('waiting_review', 'queued', 'ready', 'staged')`

// linkPostSQL marks the create published and writes its expiry row in one
// statement. $1 entity id, $2 pending id, $3 status attribute, $4 end date
// attribute. It returns the contributor id of the row it linked, nothing when
// the post was linked already.
const linkPostSQL = `WITH p AS (
UPDATE lst_pending SET state = 'published', entity_id = $1::text, decided_at = now(), updated_at = now()
WHERE id = $2::bigint AND kind = 'create' AND state IN ` + openCreateStates + ` RETURNING id, contributor_id, days, attrs)
INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen)
SELECT $1::text, CASE WHEN attrs->>$4::text ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$' THEN (attrs->>$4::text)::date ELSE current_date + days END,
 id, days, coalesce(attrs->>$3::text, '') FROM p
ON CONFLICT (entity_id) DO NOTHING
RETURNING to_jsonb((SELECT contributor_id FROM p))`

const openUpdatesSQL = `SELECT coalesce(jsonb_agg(` + pendingCols + `), '[]'::jsonb) FROM lst_pending
WHERE entity_id = $1::text AND kind IN ('update', 'edit') AND state IN ('ready', 'staged')`

// notePostOutcome links a create by its slug, then refreshes the end date and
// confirms open updates. It fails open and logs by id only. linked is true
// when this event linked a post.
func notePostOutcome(ev sdk.EntityEvent, e entityDTO, s settings) (linked bool) {
	if id, ok := slugPendingID(ev.Slug); ok {
		linked = linkPost(ev.Slug, id, e, s)
	}
	if d := attrText(e.Attributes[validThroughAttr]); validDate(d) {
		if err := dbExec(`UPDATE lst_entry_expiry SET ends_at = $2::date, updated_at = now() WHERE entity_id = $1::text AND ends_at <> $2::date`, e.ID, d); err != nil {
			logID("listings: end date refresh failed", e.ID)
		}
	}
	confirmOpenUpdates(e)
	return linked
}

func linkPost(slug string, id int64, e entityDTO, s settings) bool {
	var row pendingRow
	err := dbJSON(`SELECT `+pendingCols+` FROM lst_pending WHERE id = $1::bigint AND kind = 'create' AND state IN `+openCreateStates, &row, id)
	if err != nil || row.ID == 0 || row.Schema != e.SchemaSlug || entrySlug(row.Name, row.ID) != slug {
		return false
	}
	var cid int64
	err = dbJSON(linkPostSQL, &cid, e.ID, id, s.attr("status_attr"), validThroughAttr)
	switch {
	case err == errNoRows:
		return false // linked already
	case err != nil || cid == 0:
		logID("listings: post link failed", e.ID)
		return false
	}
	var claim int64
	if err := dbJSON(submissionClaimSQL, &claim, e.ID, cid); err != nil || claim == 0 {
		logID("listings: post claim failed", e.ID)
		return true
	}
	ok, full, err := approveClaim(claim, s.ClaimMaxManagers, "submission")
	switch {
	case err != nil:
		logID("listings: post approve failed", e.ID)
	case full:
		logID("listings: post entry has max managers", e.ID)
	case !ok:
		logID("listings: post claim not approved", e.ID)
	}
	return true
}

// confirmOpenUpdates marks the open updates and edits of the entry published
// when every attribute they carry equals the live one.
func confirmOpenUpdates(e entityDTO) {
	var rows []pendingRow
	err := dbJSON(openUpdatesSQL, &rows, e.ID)
	if err != nil {
		logID("listings: update check failed", e.ID)
		return
	}
	for _, r := range rows {
		if len(r.Attrs) == 0 || !attrsLive(r.Attrs, e.Attributes) {
			continue
		}
		if err := dbExec(`UPDATE lst_pending SET state = 'published', decided_at = now(), updated_at = now() WHERE id = $1::bigint AND state IN ('ready', 'staged')`, r.ID); err != nil {
			logID("listings: update confirm failed", strconv.FormatInt(r.ID, 10))
		}
	}
}

func attrsLive(want, live map[string]any) bool {
	for k, v := range want {
		if !sameValue(v, live[k]) {
			return false
		}
	}
	return true
}

const dropExpirySQL = `WITH d AS (DELETE FROM lst_entry_expiry WHERE entity_id = $1::text)
UPDATE lst_pending SET state = 'rejected', decided_by = 'deleted', decided_at = now(), updated_at = now()
WHERE entity_id = $1::text AND state IN ('draft', 'waiting_review', 'queued', 'ready', 'staged')`

// dropExpiry removes the expiry row of a deleted entry and closes the open
// posts for it, in one statement.
func dropExpiry(id string) {
	if err := dbExec(dropExpirySQL, id); err != nil {
		logID("listings: expiry delete failed", id)
	}
}

// validDate reports whether d is a YYYY-MM-DD date.
func validDate(d string) bool {
	_, err := time.Parse("2006-01-02", d)
	return err == nil
}
