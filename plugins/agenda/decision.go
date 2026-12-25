package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// refFmt formats a timestamp as an outbox ref: UTC, microseconds. A decision
// mail's ref is its decision's decided_at in this format.
const refFmt = `'YYYY-MM-DD"T"HH24:MI:SS.US'`

// decisionOutcomes are the outcomes an owner can record.
var decisionOutcomes = map[string]bool{"accepted": true, "waitlisted": true, "declined": true}

type decisionIn struct {
	ProposalID int64  `json:"proposal_id"`
	Outcome    string `json:"outcome"`
	Confirm    bool   `json:"confirm"`
}

// decideSQL records an outcome in one statement: the decision row, the
// proposal status and the mail to send. The same outcome again writes nothing.
// A change drops the unsent decision and reminder mails and the answer tokens;
// once a decision mail went out the change needs $5 (confirm). $1 proposal id,
// $2 outcome, $3 user id, $4 now, $5 confirm.
const decideSQL = `WITH cur AS (
  SELECT p.id, d.outcome,
    EXISTS (SELECT 1 FROM outbox o WHERE o.proposal_id = p.id AND o.mail LIKE 'decision-%' AND o.sent_at IS NOT NULL) AS sent
  FROM proposals p LEFT JOIN decisions d ON d.proposal_id = p.id
  WHERE p.id = $1::bigint AND p.status IN ('submitted', 'accepted', 'waitlisted', 'declined') FOR UPDATE OF p),
ok AS (SELECT id FROM cur WHERE outcome IS DISTINCT FROM $2::text AND (NOT sent OR $5::bool)),
d AS (
  INSERT INTO decisions (proposal_id, outcome, decided_by, decided_at)
  SELECT id, $2::text, $3::text, $4::timestamptz FROM ok
  ON CONFLICT (proposal_id) DO UPDATE
    SET outcome = EXCLUDED.outcome, decided_by = EXCLUDED.decided_by, decided_at = EXCLUDED.decided_at,
        answer = NULL, answered_at = NULL
  RETURNING proposal_id, decided_at),
p AS (
  UPDATE proposals SET status = $2::text, answer_by = NULL, updated_at = $4::timestamptz
  WHERE id IN (SELECT proposal_id FROM d) RETURNING id),
x AS (
  DELETE FROM outbox WHERE proposal_id IN (SELECT proposal_id FROM d) AND sent_at IS NULL
    AND (mail LIKE 'decision-%' OR mail = 'answer-reminder') RETURNING 1),
t AS (DELETE FROM tokens WHERE proposal_id IN (SELECT proposal_id FROM d) AND purpose = 'answer' RETURNING 1),
m AS (
  INSERT INTO outbox (mail, proposal_id, ref, created_at)
  SELECT 'decision-' || $2::text, proposal_id, to_char(decided_at AT TIME ZONE 'UTC', ` + refFmt + `), $4::timestamptz FROM d
  ON CONFLICT DO NOTHING RETURNING 1)
SELECT jsonb_build_object(
  'found', EXISTS (SELECT 1 FROM cur),
  'changed', EXISTS (SELECT 1 FROM d),
  'needs_confirm', EXISTS (SELECT 1 FROM cur WHERE outcome IS DISTINCT FROM $2::text AND sent AND NOT $5::bool))`

// serveDecision lets the owner accept, waitlist or decline a proposal. It sends
// no mail: the mail cron sends what the statement queued.
func serveDecision(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil || r.User.ID == "" || r.User.Role != "owner" {
		return failJSON(http.StatusForbidden, "Only the owner can decide.")
	}
	var in decisionIn
	if !decodeBody(r, &in, maxReviewBody) || in.ProposalID < 1 || in.ProposalID > maxProposalID || !decisionOutcomes[in.Outcome] {
		return failJSON(http.StatusBadRequest, "Bad request.")
	}
	var res struct {
		Found        bool `json:"found"`
		Changed      bool `json:"changed"`
		NeedsConfirm bool `json:"needs_confirm"`
	}
	if dbJSON(decideSQL, &res, in.ProposalID, in.Outcome, r.User.ID, stamp(clock()), in.Confirm) != nil {
		return failJSON(http.StatusServiceUnavailable, "The decision cannot be saved yet.")
	}
	if !res.Found {
		return failJSON(http.StatusNotFound, "This proposal can no longer be decided.")
	}
	if res.NeedsConfirm {
		return writeOK(map[string]any{"ok": false, "needs_confirm": true})
	}
	return writeOK(map[string]any{
		"ok": true, "changed": res.Changed, "outcome": in.Outcome,
		"no_origin": siteOrigin(loadSettings()) == "",
	})
}
