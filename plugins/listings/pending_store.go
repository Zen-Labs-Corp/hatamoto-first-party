package main

import (
	"encoding/json"
	"errors"
	"strings"
)

// Storage of contributor posts (lst_pending) and the ownership checks behind
// them. Every contributor-facing statement filters by contributor_id in SQL, so
// an id from a request path never reaches a row of someone else.

const maxPendingAttrsBytes = 12000

var (
	errBusy    = errors.New("another change for this entry is open")
	errTooLong = errors.New("post too long")
)

// pendingRow is one lst_pending row.
type pendingRow struct {
	ID            int64          `json:"id"`
	ContributorID *int64         `json:"contributor_id"`
	Kind          string         `json:"kind"`
	Action        string         `json:"action"`
	EntityID      string         `json:"entity_id"`
	Schema        string         `json:"schema_slug"`
	Name          string         `json:"name"`
	State         string         `json:"state"`
	Reason        string         `json:"reason"`
	Attrs         map[string]any `json:"attrs"`
	Days          int            `json:"days"`
	CreatedAt     string         `json:"created_at"`
}

// expiryRow is an lst_entry_expiry row with the live status and schema of its
// entry (empty when the entry is not indexed).
type expiryRow struct {
	EntityID  string `json:"entity_id"`
	EndsAt    string `json:"ends_at"`
	PendingID int64  `json:"pending_id"`
	Days      int    `json:"days"`
	Reopen    string `json:"reopen"`
	Status    string `json:"status"`
	Schema    string `json:"schema_slug"`
}

const pendingCols = `jsonb_build_object('id', id, 'contributor_id', contributor_id, 'kind', kind, 'action', action,
 'entity_id', coalesce(entity_id, ''), 'schema_slug', schema_slug, 'name', name, 'state', state, 'reason', reason,
 'attrs', attrs, 'days', days, 'created_at', created_at)`

const insertDraftSQL = `WITH r AS (
INSERT INTO lst_pending (contributor_id, kind, entity_id, schema_slug, name, attrs, days)
VALUES ($1::bigint, $2::text, nullif($3::text, ''), $4::text, $5::text, $6::jsonb, $7::int) RETURNING id)
SELECT to_jsonb(id) FROM r`

// updateDraftSQL rewrites the contributor's own unsent post (draft, or held
// and taken back for editing).
const updateDraftSQL = `WITH r AS (
UPDATE lst_pending SET kind = $3::text, entity_id = nullif($4::text, ''), schema_slug = $5::text, name = $6::text,
 attrs = $7::jsonb, days = $8::int, state = 'draft', reason = '', updated_at = now()
WHERE id = $1::bigint AND contributor_id = $2::bigint AND state IN ('draft', 'waiting_review') RETURNING id)
SELECT to_jsonb(id) FROM r`

// saveDraft stores a draft: a new row when id is 0, else the contributor's own
// row. errNoRows means the row is not theirs or not editable (the caller
// answers "gone").
func saveDraft(cid, id int64, kind, entityID, schema, name string, attrs map[string]any, days int) (int64, error) {
	raw, err := json.Marshal(attrs)
	if err != nil {
		return 0, err
	}
	if len(raw) > maxPendingAttrsBytes {
		return 0, errTooLong
	}
	var out int64
	if id == 0 {
		err = dbJSON(insertDraftSQL, &out, cid, kind, entityID, schema, name, string(raw), days)
	} else {
		err = dbJSON(updateDraftSQL, &out, id, cid, kind, entityID, schema, name, string(raw), days)
	}
	return out, err
}

// ownPending reads one row of the contributor.
func ownPending(cid, id int64) (pendingRow, error) {
	var row pendingRow
	err := dbJSON(`SELECT `+pendingCols+` FROM lst_pending WHERE id = $1::bigint AND contributor_id = $2::bigint`, &row, id, cid)
	if err == nil && row.ID == 0 {
		return row, errNoRows
	}
	return row, err
}

// sendPending moves the contributor's draft to state (waiting_review or
// queued) with the reason, sets its kind (an edit that is predicted clean
// becomes an update) and marks the contributor active, in one statement.
// errNoRows means the draft is not theirs or was sent already; errBusy that
// another change for the entry is open.
func sendPending(cid, id int64, kind, state, reason string) error {
	var n int64
	err := dbJSON(`WITH p AS (
UPDATE lst_pending SET kind = $3::text, state = $4::text, reason = $5::text, updated_at = now()
WHERE id = $1::bigint AND contributor_id = $2::bigint AND state = 'draft' RETURNING id),
t AS (UPDATE lst_contributors SET last_active_at = now() WHERE id = $2::bigint AND EXISTS (SELECT 1 FROM p))
SELECT to_jsonb(count(*)) FROM p`, &n, id, cid, kind, state, reason)
	switch {
	case isOpenConflict(err):
		return errBusy
	case err != nil:
		return err
	case n == 0:
		return errNoRows
	}
	return nil
}

// isOpenConflict recognises the unique violation of lst_pending_open_idx; the
// host reports a database error as invalid_argument with the message only.
func isOpenConflict(err error) bool {
	return err != nil && isInvalid(err) && strings.Contains(err.Error(), "lst_pending_open_idx")
}

// managedEntry returns the expiry row of an entry the contributor manages: an
// approved claim of theirs AND an lst_entry_expiry row (only entries the
// plugin made get one). errNoRows otherwise.
func managedEntry(cid int64, entityID string) (expiryRow, error) {
	var row expiryRow
	err := dbJSON(`SELECT jsonb_build_object('entity_id', x.entity_id, 'ends_at', x.ends_at::text, 'pending_id', x.pending_id,
 'days', x.days, 'reopen', x.reopen, 'status', coalesce(e.status, ''), 'schema_slug', coalesce(e.schema_slug, ''))
FROM lst_entry_expiry x
JOIN lst_claims c ON c.entity_id = x.entity_id AND c.contributor_id = $1::bigint AND c.status = 'approved'
LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
WHERE x.entity_id = $2::text`, &row, cid, entityID)
	if err == nil && row.EntityID == "" {
		return row, errNoRows
	}
	return row, err
}

// hasPublished reports whether one of the contributor's posts is live: an
// approved claim of method submission on an entry that has an expiry row.
func hasPublished(cid int64) (bool, error) {
	var has bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims c JOIN lst_entry_expiry x ON x.entity_id = c.entity_id
WHERE c.contributor_id = $1::bigint AND c.method = 'submission' AND c.status = 'approved'))`, &has, cid)
	return has, err
}

// queueUpdate queues a rule-field update of an entry for the run. cid is nil
// for a system update (expiry). errBusy when another change for the entry is
// open.
func queueUpdate(cid *int64, entityID, schema, name, action string, attrs map[string]any) error {
	raw, err := json.Marshal(attrs)
	if err != nil {
		return err
	}
	if len(raw) > maxPendingAttrsBytes {
		return errTooLong
	}
	var id int64
	err = dbJSON(`INSERT INTO lst_pending (contributor_id, kind, action, entity_id, schema_slug, name, attrs, state)
VALUES ($1::bigint, 'update', $2::text, $3::text, $4::text, $5::text, $6::jsonb, 'queued')
ON CONFLICT (entity_id) WHERE entity_id IS NOT NULL AND state IN ('waiting_review', 'queued', 'ready', 'staged') DO NOTHING
RETURNING to_jsonb(id)`, &id, cid, action, entityID, schema, name, string(raw))
	if err == errNoRows {
		return errBusy
	}
	return err
}
