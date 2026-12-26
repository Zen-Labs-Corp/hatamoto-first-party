package main

import (
	"time"
)

// Every statement is one call. The queue holds no address: the manager email
// is read from fx_sides when the mail is sent.

const sqlMailCandidates = `SELECT coalesce(jsonb_agg(jsonb_build_object('match_id', q.id, 'kickoff', q.kickoff, ` +
	`'home_side_id', q.home_side_id, 'away_side_id', q.away_side_id, ` +
	`'home_mail', coalesce(q.home_email, '') <> '', 'away_mail', coalesce(q.away_email, '') <> '') ORDER BY q.kickoff, q.id), '[]'::jsonb) ` +
	`FROM (SELECT m.id, m.kickoff, m.home_side_id, m.away_side_id, h.manager_email AS home_email, a.manager_email AS away_email ` +
	`FROM fx_matches m JOIN fx_sides h ON h.id = m.home_side_id JOIN fx_sides a ON a.id = m.away_side_id ` +
	`WHERE m.state = 'scheduled' AND m.result_id IS NULL AND m.sync <> 'delete' ` +
	`AND m.kickoff BETWEEN now() - ($1::int + 1) * interval '1 day' AND now() + interval '1 day' ` +
	`ORDER BY m.kickoff, m.id LIMIT 500) q`

const sqlMailEnqueue = `INSERT INTO fx_mail_queue (match_id, side_id, kind, due_at) ` +
	`SELECT x.match_id, x.side_id, x.kind, x.due_at FROM jsonb_to_recordset($1::jsonb) ` +
	`AS x(match_id bigint, side_id bigint, kind text, due_at timestamptz) ON CONFLICT (match_id, side_id, kind) DO NOTHING`

const sqlMailClaim = `WITH c AS (SELECT id FROM fx_mail_queue WHERE status = 'queued' AND due_at <= now() ` +
	`AND (claimed_until IS NULL OR claimed_until < now()) ORDER BY due_at, id LIMIT $1::int FOR UPDATE SKIP LOCKED), ` +
	`u AS (UPDATE fx_mail_queue q SET claimed_until = now() + interval '2 minutes' FROM c WHERE q.id = c.id RETURNING q.*) ` +
	`SELECT coalesce(jsonb_agg(jsonb_build_object('id', u.id, 'match_id', u.match_id, 'side_id', u.side_id, 'kind', u.kind, ` +
	`'kickoff', m.kickoff, 'entity_id', m.entity_id, 'state', m.state, 'open', m.result_id IS NULL, ` +
	`'side', s.name, 'manager', s.manager_name, 'email', s.manager_email, ` +
	`'opponent', CASE WHEN s.id = m.home_side_id THEN a.name ELSE h.name END, 'home', h.name, 'away', a.name, ` +
	`'home_score', r.home_score, 'away_score', r.away_score, 'score_text', r.score_text, 'report_line', r.report_line) ` +
	`ORDER BY u.due_at, u.id), '[]'::jsonb) ` +
	`FROM u JOIN fx_matches m ON m.id = u.match_id JOIN fx_sides s ON s.id = u.side_id ` +
	`JOIN fx_sides h ON h.id = m.home_side_id JOIN fx_sides a ON a.id = m.away_side_id ` +
	`LEFT JOIN fx_results r ON r.id = m.result_id`

const (
	sqlMailSent = `UPDATE fx_mail_queue SET status = 'sent', sent_at = now(), claimed_until = NULL WHERE id = $1::bigint`
	sqlMailSkip = `UPDATE fx_mail_queue SET status = 'skipped', claimed_until = NULL WHERE id = $1::bigint`
	sqlMailFree = `UPDATE fx_mail_queue SET claimed_until = NULL WHERE id = $1::bigint`
	sqlMailFail = `UPDATE fx_mail_queue SET attempts = attempts + 1, ` +
		`status = CASE WHEN attempts + 1 >= 5 THEN 'failed' ELSE 'queued' END, claimed_until = NULL WHERE id = $1::bigint`

	sqlUpsertToken = `INSERT INTO fx_result_tokens (token_hash, match_id, side_id, expires_at) ` +
		`VALUES ($1::text, $2::bigint, $3::bigint, $4::timestamptz) ON CONFLICT (token_hash) DO NOTHING`

	sqlPruneTokens = `DELETE FROM fx_result_tokens WHERE expires_at < now()`
	sqlPruneMail   = `DELETE FROM fx_mail_queue WHERE created_at < now() - interval '30 days'`
)

// mailCandidate is a match that may need a result mail, with which sides have
// a manager address (never the address).
type mailCandidate struct {
	MatchID    int64     `json:"match_id"`
	Kickoff    time.Time `json:"kickoff"`
	HomeSideID int64     `json:"home_side_id"`
	AwaySideID int64     `json:"away_side_id"`
	HomeMail   bool      `json:"home_mail"`
	AwayMail   bool      `json:"away_mail"`
}

// mailRow is one claimed queue row with what the mail needs.
type mailRow struct {
	ID         int64     `json:"id"`
	MatchID    int64     `json:"match_id"`
	SideID     int64     `json:"side_id"`
	Kind       string    `json:"kind"`
	Kickoff    time.Time `json:"kickoff"`
	EntityID   string    `json:"entity_id"`
	State      string    `json:"state"`
	Open       bool      `json:"open"`
	Side       string    `json:"side"`
	Manager    string    `json:"manager"`
	Email      string    `json:"email"`
	Opponent   string    `json:"opponent"`
	Home       string    `json:"home"`
	Away       string    `json:"away"`
	HomeScore  *int      `json:"home_score"`
	AwayScore  *int      `json:"away_score"`
	ScoreText  string    `json:"score_text"`
	ReportLine string    `json:"report_line"`
}

func claimMail(max int) ([]mailRow, error) {
	var rows []mailRow
	err := dbJSON(sqlMailClaim, &rows, max)
	return rows, err
}

// pruneResults drops expired link tokens and mail rows older than 30 days. It
// never fails the run.
func pruneResults() {
	if err := dbExec(sqlPruneTokens); err != nil {
		logWarn("fixtures: result prune failed: " + hostCode(err))
	}
	if err := dbExec(sqlPruneMail); err != nil {
		logWarn("fixtures: result prune failed: " + hostCode(err))
	}
}
