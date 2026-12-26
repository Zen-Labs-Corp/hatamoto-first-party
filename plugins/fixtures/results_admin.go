package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/results", false, listResults)
	handle("POST /admin/matches/{id}/result", false, saveResult)
	handle("POST /admin/matches/{id}/resend", false, resendLink)
}

const maxResultRows = 200

// sqlResultsToAdd lists the matches that wait for a result (kicked off, still
// scheduled, no result) and the postponed ones. Manager emails stay in the
// database: the list only says whether a side has one.
const sqlResultsToAdd = `SELECT jsonb_build_object('count', count(*), 'rows', coalesce(jsonb_agg(q.x ORDER BY q.k, q.id), '[]'::jsonb)) FROM (` +
	`SELECT m.kickoff AS k, m.id, jsonb_build_object('id', m.id, 'kickoff', m.kickoff, 'home', h.name, 'away', a.name, ` +
	`'state', m.state, 'state_reason', m.state_reason, 'competition', c.name, 'division', d.name, ` +
	`'bonus', coalesce(c.bonus_enabled, false), ` +
	`'home_email', coalesce(h.manager_email, '') <> '', 'away_email', coalesce(a.manager_email, '') <> '', ` +
	`'off_reason', (SELECT r.off_reason FROM fx_results r WHERE r.match_id = m.id AND r.off_reason IS NOT NULL ORDER BY r.id DESC LIMIT 1), ` +
	`'last_mail_at', (SELECT max(q.sent_at) FROM fx_mail_queue q WHERE q.match_id = m.id AND q.status = 'sent')) AS x ` +
	`FROM fx_matches m JOIN fx_sides h ON h.id = m.home_side_id JOIN fx_sides a ON a.id = m.away_side_id ` +
	`LEFT JOIN fx_competitions c ON c.id = m.competition_id LEFT JOIN fx_divisions d ON d.id = m.division_id ` +
	`WHERE m.sync <> 'delete' AND ($1::bigint IS NULL OR m.season_id = $1::bigint) ` +
	`AND ((m.state = 'scheduled' AND m.result_id IS NULL AND m.kickoff <= now()) OR m.state = 'postponed') ` +
	`ORDER BY m.kickoff, m.id LIMIT 200) q`

func listResults(r sdk.HTTPRequest) sdk.HTTPResponse {
	var season any
	if id, ok := queryID(r, "season"); ok {
		season = id
	}
	var out struct {
		Count int `json:"count"`
		Rows  any `json:"rows"`
	}
	if err := dbJSON(sqlResultsToAdd, &out, season); err != nil {
		logWarn("fixtures: results list failed: " + hostCode(err))
		return unavailable()
	}
	_, tz := siteLocation(loadSettings())
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "count": out.Count, "timezone": tz})
}

// resultBody is one office entry or state change.
type resultBody struct {
	State      string `json:"state"`
	HomeScore  *int   `json:"home_score"`
	AwayScore  *int   `json:"away_score"`
	ScoreText  string `json:"score_text"`
	Outcome    string `json:"outcome"`
	Forfeit    string `json:"forfeit"`
	HomeBonus  int    `json:"home_bonus"`
	AwayBonus  int    `json:"away_bonus"`
	ReportLine string `json:"report_line"`
	Reason     string `json:"reason"`
	Kickoff    string `json:"kickoff"`
}

func saveResult(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var b resultBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	var found bool
	var err error
	switch b.State {
	case "played":
		in, msg := validateResult(resultInput{HomeScore: b.HomeScore, AwayScore: b.AwayScore, ScoreText: b.ScoreText,
			Outcome: b.Outcome, ForfeitSide: b.Forfeit, ReportLine: b.ReportLine,
			HomeBonus: b.HomeBonus, AwayBonus: b.AwayBonus}, true)
		if msg != "" {
			return badRequest(msg)
		}
		found, err = storeOfficeResult(id, r.User.ID, in)
	case "postponed", "cancelled", "abandoned", "scheduled":
		var ko *time.Time
		if b.Kickoff != "" {
			t, perr := time.Parse(time.RFC3339, b.Kickoff)
			if perr != nil {
				return badRequest("Give the kick-off as a date and time.")
			}
			ko = &t
		}
		if b.State == "scheduled" {
			if ko == nil {
				return badRequest("Give the new kick-off.")
			}
		} else if reason, ok := cleanText(b.Reason, maxReason); !ok || reason == "" {
			return badRequest("Give a reason of up to 200 characters.")
		}
		found, err = storeMatchState(id, b.State, b.Reason, ko)
	default:
		return badRequest("Pick what happened to the match.")
	}
	if err != nil {
		logWarn("fixtures: result save failed: " + hostCode(err))
		return unavailable()
	}
	if !found {
		return notFound()
	}
	loc, _ := siteLocation(loadSettings())
	runInlineSync(loc)
	return matchSyncReply(id)
}

// sqlResendInfo says whether the match has a result and how many sides have an email.
const sqlResendInfo = `SELECT jsonb_build_object('has_result', m.result_id IS NOT NULL, ` +
	`'emails', (SELECT count(*) FROM fx_sides s WHERE s.id IN (m.home_side_id, m.away_side_id) AND coalesce(s.manager_email, '') <> '')) ` +
	`FROM fx_matches m WHERE m.id = $1::bigint AND m.sync <> 'delete'`

const sqlResendQueue = `INSERT INTO fx_mail_queue (match_id, side_id, kind, due_at) ` +
	`SELECT m.id, s.id, 'resend', now() FROM fx_matches m JOIN fx_sides s ON s.id IN (m.home_side_id, m.away_side_id) ` +
	`WHERE m.id = $1::bigint AND m.result_id IS NULL AND coalesce(s.manager_email, '') <> '' ` +
	`ON CONFLICT (match_id, side_id, kind) DO UPDATE SET status = 'queued', due_at = now(), attempts = 0, ` +
	`claimed_until = NULL, sent_at = NULL`

func resendLink(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var info struct {
		HasResult bool `json:"has_result"`
		Emails    int  `json:"emails"`
	}
	switch err := dbJSON(sqlResendInfo, &info, id); {
	case err == errNoRows:
		return notFound()
	case err != nil:
		logWarn("fixtures: resend lookup failed: " + hostCode(err))
		return unavailable()
	}
	if info.HasResult {
		return failReply(http.StatusConflict, "This match has a result.")
	}
	if info.Emails == 0 {
		return badRequest("No side of this match has a manager email.")
	}
	n, err := dbExecN(sqlResendQueue, id)
	if err != nil {
		logWarn("fixtures: resend queue failed: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"queued": n})
}
