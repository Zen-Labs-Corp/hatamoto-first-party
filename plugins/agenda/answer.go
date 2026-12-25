package main

import (
	"net/url"

	"hatamoto.dev/sdk"
)

// answerSQL records a speaker's answer in one statement. The token must be a
// live answer token of an accepted, unanswered proposal; it is marked used in
// the same statement, so two answers cannot both win. A confirmation makes the
// proposal confirmed, a decline withdraws it (the slot is free again), and the
// owner notice is queued. It gives back whether an answer was recorded.
// $1 token hash as hex, $2 now, $3 'confirmed' or 'declined'.
const answerSQL = `WITH t AS (
  UPDATE tokens t SET used_at = $2::timestamptz FROM proposals p, decisions d
  WHERE t.hash = decode($1, 'hex') AND t.purpose = 'answer' AND t.expires_at > $2::timestamptz AND t.used_at IS NULL
    AND p.id = t.proposal_id AND p.status = 'accepted'
    AND d.proposal_id = p.id AND d.outcome = 'accepted' AND d.answer IS NULL
  RETURNING t.proposal_id),
d AS (
  UPDATE decisions SET answer = $3::text, answered_at = $2::timestamptz
  WHERE proposal_id IN (SELECT proposal_id FROM t) AND outcome = 'accepted' AND answer IS NULL
  RETURNING proposal_id),
p AS (
  UPDATE proposals SET status = CASE WHEN $3::text = 'confirmed' THEN 'confirmed' ELSE 'withdrawn' END, updated_at = $2::timestamptz
  WHERE id IN (SELECT proposal_id FROM d) RETURNING id),
m AS (
  INSERT INTO outbox (mail, proposal_id, ref, created_at)
  SELECT 'answer-received', id, $3::text, $2::timestamptz FROM p
  ON CONFLICT DO NOTHING RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM p))`

// answerStateSQL tells whether the token's proposal already has an answer, so
// a refused answer can say "answered" rather than "expired". $1 token hash as hex.
const answerStateSQL = `SELECT to_jsonb(COALESCE((SELECT d.answer IS NOT NULL FROM tokens t JOIN decisions d ON d.proposal_id = t.proposal_id
  WHERE t.hash = decode($1, 'hex') AND t.purpose = 'answer'), false))`

// answerActions maps the form's action to the answer it records.
var answerActions = map[string]string{"confirm": "confirmed", "decline": "declined"}

// serveCFPAnswer takes a speaker's answer to an acceptance, made with the
// answer link. It works after the call closed. A second answer, an expired or
// an unknown token leaves everything as it was and says so politely.
func serveCFPAnswer(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, true, false)
	if res != nil {
		return *res
	}
	tok := p.v.Get("token")
	if !editTokenRe.MatchString(tok) {
		return back(pathCFPConfirm, "expired", nil)
	}
	q := url.Values{"token": {tok}}
	answer, ok := answerActions[p.v.Get("action")]
	if !ok {
		return formError(400)
	}
	if res := p.spend(); res != nil {
		return *res
	}
	hash := tokenHashHex(tok)
	var done bool
	if err := dbJSON(answerSQL, &done, hash, stamp(clock()), answer); err != nil {
		p.refund()
		return back(pathCFPConfirm, "error", q)
	}
	if done {
		return back(pathCFPConfirm, answer, q)
	}
	var answered bool
	if err := dbJSON(answerStateSQL, &answered, hash); err == nil && answered {
		return back(pathCFPConfirm, "answered", q)
	}
	return back(pathCFPConfirm, "expired", q)
}
