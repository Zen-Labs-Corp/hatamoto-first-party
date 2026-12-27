package main

import (
	"errors"
	"time"
)

// syncBump marks a match entry for the next sync and bumps the version. It is
// the same expression as in sqlMatchUpdate.
const syncBump = `version = version + 1, ` +
	`sync = CASE WHEN sync IN ('create','error') AND entity_id IS NULL THEN 'create' ELSE 'update' END, ` +
	`attempts = 0, sync_error = NULL, updated_at = now()`

const (
	maxScore      = 999
	maxBonus      = 99
	maxScoreText  = 40
	maxReportLine = 120
	maxReason     = 200
)

// resultInput is one result as sent by a manager link or the office.
type resultInput struct {
	HomeScore, AwayScore *int
	ScoreText            string // free text, e.g. "3-1 aet"; counts as W/D/L only
	Outcome              string // home|draw|away
	ForfeitSide          string // home|away, office only
	ReportLine           string
	HomeBonus, AwayBonus int // office only
}

// validateResult checks and normalises one result. A non-empty second value is
// the message for the sender; the input is then unusable.
func validateResult(in resultInput, office bool) (resultInput, string) {
	if (in.HomeScore == nil) != (in.AwayScore == nil) {
		return in, "Enter both scores, or neither."
	}
	text, ok := cleanText(in.ScoreText, maxScoreText)
	if !ok {
		return in, "The score text is too long."
	}
	in.ScoreText = text
	report, ok := cleanText(in.ReportLine, maxReportLine)
	if !ok {
		return in, "The line for the website is too long."
	}
	in.ReportLine = report
	if !office && (in.ForfeitSide != "" || in.HomeBonus != 0 || in.AwayBonus != 0) {
		return in, "Bad request."
	}
	if in.ForfeitSide != "" && in.ForfeitSide != "home" && in.ForfeitSide != "away" {
		return in, "Bad request."
	}
	if in.HomeBonus < 0 || in.HomeBonus > maxBonus || in.AwayBonus < 0 || in.AwayBonus > maxBonus {
		return in, "Bonus points go from 0 to 99."
	}
	switch in.Outcome {
	case "", "home", "draw", "away":
	default:
		return in, "Choose who won."
	}
	switch {
	case in.HomeScore != nil:
		h, a := *in.HomeScore, *in.AwayScore
		if h < 0 || a < 0 || h > maxScore || a > maxScore {
			return in, "Scores go from 0 to 999."
		}
		switch {
		case h > a:
			in.Outcome = "home"
		case h < a:
			in.Outcome = "away"
		default:
			in.Outcome = "draw"
		}
	case in.ScoreText != "":
		if in.Outcome == "" {
			return in, "Say who won."
		}
	case in.ForfeitSide != "":
		in.Outcome = map[string]string{"home": "away", "away": "home"}[in.ForfeitSide]
	default:
		return in, "Enter the score."
	}
	return in, ""
}

// storedResult is the result a match points to.
type storedResult struct {
	HomeScore  *int   `json:"home_score"`
	AwayScore  *int   `json:"away_score"`
	ScoreText  string `json:"score_text"`
	Outcome    string `json:"outcome"`
	ReportLine string `json:"report_line"`
}

// linkMatch is the match behind a verified result link.
type linkMatch struct {
	MatchID    int64         `json:"match_id"`
	SideID     int64         `json:"side_id"`
	EntityID   string        `json:"entity_id"`
	Home       string        `json:"home"`
	Away       string        `json:"away"`
	HomeSideID int64         `json:"home_side_id"`
	AwaySideID int64         `json:"away_side_id"`
	Manager    string        `json:"manager_name"`
	Kickoff    time.Time     `json:"kickoff"`
	State      string        `json:"state"`
	HasResult  bool          `json:"has_result"`
	Result     *storedResult `json:"result"`
}

const sqlLoadLinkMatch = `SELECT jsonb_build_object('match_id', m.id, 'side_id', t.side_id, 'entity_id', m.entity_id, ` +
	`'home', h.name, 'away', a.name, 'home_side_id', m.home_side_id, 'away_side_id', m.away_side_id, ` +
	`'manager_name', s.manager_name, 'kickoff', m.kickoff, 'state', m.state, ` +
	`'has_result', m.result_id IS NOT NULL, ` +
	`'result', CASE WHEN r.id IS NULL THEN NULL ELSE jsonb_build_object('home_score', r.home_score, ` +
	`'away_score', r.away_score, 'score_text', r.score_text, 'outcome', r.outcome, 'report_line', r.report_line) END) ` +
	`FROM fx_result_tokens t JOIN fx_matches m ON m.id = t.match_id ` +
	`JOIN fx_sides h ON h.id = m.home_side_id JOIN fx_sides a ON a.id = m.away_side_id ` +
	`JOIN fx_sides s ON s.id = t.side_id LEFT JOIN fx_results r ON r.id = m.result_id ` +
	`WHERE t.token_hash = $1::text AND t.match_id = $2::bigint AND t.side_id = $3::bigint AND t.expires_at > now() ` +
	`AND $3::bigint IN (m.home_side_id, m.away_side_id) AND m.sync <> 'delete'`

// loadLinkMatch is the database half of link verification: the token row must
// exist, name this match and side, be unexpired, and the side must play in the
// match. found is false for anything else.
func loadLinkMatch(hash string, c tokenClaim) (lm linkMatch, found bool, err error) {
	err = dbJSON(sqlLoadLinkMatch, &lm, hash, c.MatchID, c.SideID)
	if errors.Is(err, errNoRows) {
		return linkMatch{}, false, nil
	}
	if err != nil {
		return linkMatch{}, false, err
	}
	return lm, true, nil
}

// sqlLinkResult stores a link result once. The match row is updated first: its
// row lock serialises senders, and a loser re-checks result_id IS NULL after
// the winner commits, updates nothing and so inserts no result row.
const sqlLinkResult = `WITH m AS (UPDATE fx_matches SET result_id = nextval('fx_results_id_seq'), state = 'played', ` +
	`state_reason = NULL, ` + syncBump + ` ` +
	`WHERE id = $1::bigint AND result_id IS NULL AND state = 'scheduled' AND sync <> 'delete' AND kickoff <= now() ` +
	`RETURNING id, result_id), ` +
	`r AS (INSERT INTO fx_results (id, match_id, home_score, away_score, score_text, outcome, report_line, source, side_id, entered_by) ` +
	`OVERRIDING SYSTEM VALUE ` +
	`SELECT m.result_id, m.id, $3::int, $4::int, NULLIF($5::text, ''), NULLIF($6::text, ''), NULLIF($7::text, ''), ` +
	`'link', $2::bigint, 'link' FROM m RETURNING id), ` +
	`t AS (UPDATE fx_result_tokens SET used_at = now() FROM m WHERE token_hash = $8::text), ` +
	`q AS (INSERT INTO fx_mail_queue (match_id, side_id, kind, due_at) SELECT m.id, $2::bigint, 'received', now() FROM m ` +
	`ON CONFLICT DO NOTHING), ` +
	`g AS (UPDATE fx_cache_gen SET gen = gen + 1 WHERE EXISTS (SELECT 1 FROM m)) ` +
	`SELECT jsonb_build_object('stored', EXISTS (SELECT 1 FROM r))`

// storeLinkResult writes the result of a verified link. stored is false when
// the match already has a result (or is no longer open): nothing was written.
func storeLinkResult(c tokenClaim, hash string, in resultInput) (stored bool, err error) {
	var out struct {
		Stored bool `json:"stored"`
	}
	err = dbJSON(sqlLinkResult, &out, c.MatchID, c.SideID, in.HomeScore, in.AwayScore, in.ScoreText, in.Outcome, in.ReportLine, hash)
	return out.Stored, err
}

// One off report per link: the token row is marked first; a second post (or a post after a result) finds
// nothing to mark and adds nothing. The row lock serialises concurrent posts.
const sqlOffReport = `WITH t AS (UPDATE fx_result_tokens tk SET off_at = now() FROM fx_matches m ` +
	`WHERE tk.token_hash = $3::text AND tk.match_id = $1::bigint AND tk.side_id = $2::bigint ` +
	`AND tk.off_at IS NULL AND tk.used_at IS NULL AND tk.expires_at > now() ` +
	`AND m.id = tk.match_id AND m.state = 'scheduled' AND m.result_id IS NULL AND m.sync <> 'delete' RETURNING tk.match_id), ` +
	`r AS (INSERT INTO fx_results (match_id, side_id, off_reason, source, entered_by) ` +
	`SELECT t.match_id, $2::bigint, $4::text, 'link', 'link' FROM t RETURNING id) ` +
	`SELECT jsonb_build_object('stored', EXISTS (SELECT 1 FROM r))`

// storeOffReport records "the match did not go ahead" from a link. It only adds
// a history row: the match, its result and its state stay as they are. stored
// is false when nothing was added (already reported, result in, link expired).
func storeOffReport(c tokenClaim, hash, reason string) (stored bool, err error) {
	var out struct {
		Stored bool `json:"stored"`
	}
	err = dbJSON(sqlOffReport, &out, c.MatchID, c.SideID, hash, reason)
	return out.Stored, err
}

const sqlOfficeResult = `WITH r AS (INSERT INTO fx_results (match_id, home_score, away_score, score_text, outcome, forfeit_side, ` +
	`home_bonus, away_bonus, report_line, source, entered_by) ` +
	`SELECT id, $3::int, $4::int, NULLIF($5::text, ''), NULLIF($6::text, ''), NULLIF($7::text, ''), ` +
	`CASE WHEN bonus_on THEN $8::int ELSE 0 END, CASE WHEN bonus_on THEN $9::int ELSE 0 END, ` +
	`NULLIF($10::text, ''), 'office', 'user:' || $2::text FROM fx_matches ` +
	`CROSS JOIN LATERAL (SELECT coalesce((SELECT bonus_enabled FROM fx_competitions WHERE id = fx_matches.competition_id), false) AS bonus_on) b ` +
	`WHERE id = $1::bigint AND sync <> 'delete' ` +
	`RETURNING id, match_id) ` +
	`UPDATE fx_matches SET result_id = r.id, state = 'played', state_reason = NULL, ` + syncBump + ` ` +
	`FROM r WHERE fx_matches.id = r.match_id`

// storeOfficeResult enters or corrects a result. A correction is a new history
// row the match is repointed to; older rows stay.
func storeOfficeResult(matchID int64, userID string, in resultInput) (found bool, err error) {
	n, err := dbExecN(sqlOfficeResult, matchID, userID, in.HomeScore, in.AwayScore, in.ScoreText, in.Outcome,
		in.ForfeitSide, in.HomeBonus, in.AwayBonus, in.ReportLine)
	return n > 0, err
}

// A new kick-off drops the match's morning and after mail rows, so the unique
// queue key does not swallow the mails for the new date.
const sqlMatchState = `WITH old AS (SELECT kickoff FROM fx_matches WHERE id = $1::bigint), ` +
	`d AS (DELETE FROM fx_mail_queue WHERE match_id = $1::bigint AND kind IN ('morning', 'after') ` +
	`AND $4::timestamptz IS NOT NULL AND $4::timestamptz IS DISTINCT FROM (SELECT kickoff FROM old)) ` +
	`UPDATE fx_matches SET state = $2::text, state_reason = NULLIF($3::text, ''), result_id = NULL, ` +
	`kickoff = coalesce($4::timestamptz, kickoff), ` + syncBump + ` WHERE id = $1::bigint AND sync <> 'delete'`

// storeMatchState sets a match that is not (or no longer) played: postponed,
// cancelled and abandoned need a reason; scheduled (rearranged) needs the new
// kick-off. The result the match pointed to is dropped from the match; its
// history rows stay.
func storeMatchState(matchID int64, state, reason string, kickoff *time.Time) (bool, error) {
	var ko any
	switch state {
	case "postponed", "cancelled", "abandoned":
		var ok bool
		if reason, ok = cleanText(reason, maxReason); !ok || reason == "" {
			return false, errors.New("reason required")
		}
		if kickoff != nil {
			ko = timeArg(*kickoff)
		}
	case "scheduled":
		if kickoff == nil {
			return false, errors.New("kick-off required")
		}
		reason, ko = "", timeArg(*kickoff)
	default:
		return false, errors.New("bad state")
	}
	n, err := dbExecN(sqlMatchState, matchID, state, reason, ko)
	return n > 0, err
}
