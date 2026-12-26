package main

import (
	"encoding/json"
	"errors"
)

// sqlStore is the production syncStore. Every method is one statement per host
// call (the SQL guard takes one), arguments only.
type sqlStore struct{}

const sqlClaim = `WITH c AS (` +
	`SELECT id FROM fx_matches ` +
	`WHERE sync IN ('create','update','delete') AND (claimed_until IS NULL OR claimed_until < now()) ` +
	`ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED), ` +
	`u AS (` +
	`UPDATE fx_matches m SET claimed_until = now() + interval '2 minutes' ` +
	`FROM c WHERE m.id = c.id RETURNING m.*) ` +
	`SELECT coalesce(jsonb_agg(jsonb_build_object(` +
	`'id', u.id, 'op', u.sync, 'entity_id', u.entity_id, 'slug', u.slug, 'version', u.version, ` +
	`'tried', u.create_tried_at IS NOT NULL, 'kickoff', u.kickoff, 'round', u.round, ` +
	`'home_name', h.name, 'away_name', a.name, 'home_team', h.team_slug, 'away_team', a.team_slug, ` +
	`'competition', c2.name, 'division', d.name, 'venue', u.venue_slug, 'venue_text', u.venue_text, ` +
	`'state', u.state, 'state_reason', u.state_reason, ` +
	`'home_score', r.home_score, 'away_score', r.away_score, 'score_text', r.score_text) ORDER BY u.id), '[]'::jsonb) ` +
	`FROM u JOIN fx_sides h ON h.id = u.home_side_id JOIN fx_sides a ON a.id = u.away_side_id ` +
	`LEFT JOIN fx_competitions c2 ON c2.id = u.competition_id LEFT JOIN fx_divisions d ON d.id = u.division_id ` +
	`LEFT JOIN fx_results r ON r.id = u.result_id`

func (sqlStore) claim(max int) ([]syncRow, error) {
	var claimed []struct {
		syncRow
		matchView
	}
	if err := dbJSON(sqlClaim, &claimed, max); err != nil {
		return nil, err
	}
	rows := make([]syncRow, len(claimed))
	for i, c := range claimed {
		rows[i] = c.syncRow
		rows[i].View = c.matchView
	}
	return rows, nil
}

func (sqlStore) markTrying(id int64) error {
	return rowChanged(dbExecN(`UPDATE fx_matches SET create_tried_at = now() WHERE id = $1`, id))
}

// errRowGone is a write to a row that no longer exists.
var errRowGone = errors.New("row gone")

func rowChanged(n int64, err error) error {
	if err == nil && n == 0 {
		return errRowGone
	}
	return err
}

func (sqlStore) held(entityID string) (bool, error) {
	var held bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM fx_matches WHERE entity_id = $1))`, &held, entityID)
	return held, err
}

func (sqlStore) recordCreated(id int64, entityID string, version int) error {
	return rowChanged(dbExecN(`UPDATE fx_matches SET entity_id = $2, claimed_until = NULL, attempts = 0, sync_error = NULL, `+
		`sync = CASE WHEN sync = 'delete' THEN 'delete' WHEN version = $3 THEN 'none' ELSE 'update' END, updated_at = now() WHERE id = $1`,
		id, entityID, version))
}

// markSynced settles a row only when it was not edited meanwhile; an edited
// row keeps its pending update and just loses the lease.
func (sqlStore) markSynced(id int64, version int) error {
	n, err := dbExecN(`UPDATE fx_matches SET sync = 'none', claimed_until = NULL, attempts = 0, sync_error = NULL `+
		`WHERE id = $1 AND version = $2 AND sync = 'update'`, id, version)
	if err != nil || n > 0 {
		return err
	}
	return dbExec(`UPDATE fx_matches SET claimed_until = NULL WHERE id = $1`, id)
}

func (sqlStore) removeRow(id int64) error {
	return dbExec(`DELETE FROM fx_matches WHERE id = $1 AND sync = 'delete'`, id)
}

func (sqlStore) release(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return errors.New("encode ids")
	}
	return dbExec(`UPDATE fx_matches SET claimed_until = NULL `+
		`WHERE id IN (SELECT jsonb_array_elements_text($1::jsonb)::bigint)`, string(list))
}

func (sqlStore) failRow(id int64, code string) error {
	return dbExec(`UPDATE fx_matches SET attempts = attempts + 1, sync_error = left($2, 80), claimed_until = NULL, `+
		`sync = CASE WHEN attempts + 1 >= 5 THEN 'error' ELSE sync END WHERE id = $1`, id, code)
}
