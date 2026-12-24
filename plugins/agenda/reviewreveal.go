package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

type revealIn struct {
	ProposalID int64 `json:"proposal_id"`
}

// revealSQL records who showed the speaker and when. The first reveal is kept;
// it never touches outcome, decided_by or decided_at, and reads no speaker data.
const revealSQL = `WITH r AS (
  INSERT INTO decisions (proposal_id, revealed_by, revealed_at)
  SELECT id, $2, $3::timestamptz FROM proposals WHERE id = $1 AND status <> 'withdrawn'
  ON CONFLICT (proposal_id) DO UPDATE
    SET revealed_by = COALESCE(decisions.revealed_by, EXCLUDED.revealed_by),
        revealed_at = COALESCE(decisions.revealed_at, EXCLUDED.revealed_at)
  RETURNING revealed_by, revealed_at)
SELECT (SELECT jsonb_build_object('revealed_by', revealed_by, 'revealed_at', revealed_at) FROM r)`

// serveReveal lets the owner show one proposal's speaker to the reviewers. The
// answer carries no speaker data: the detail route decides what is visible.
func serveReveal(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil || r.User.ID == "" || r.User.Role != "owner" {
		return failJSON(http.StatusForbidden, "Only the owner can show a speaker.")
	}
	var in revealIn
	if !decodeBody(r, &in, maxReviewBody) || in.ProposalID < 1 || in.ProposalID > maxProposalID {
		return failJSON(http.StatusBadRequest, "Bad request.")
	}
	var res *struct {
		By string `json:"revealed_by"`
		At string `json:"revealed_at"`
	}
	if dbJSON(revealSQL, &res, in.ProposalID, r.User.ID, stamp(clock())) != nil {
		return failJSON(http.StatusServiceUnavailable, "The speaker cannot be shown yet.")
	}
	if res == nil {
		return failJSON(http.StatusNotFound, "not found")
	}
	return writeOK(map[string]any{"ok": true, "revealed_by": res.By, "revealed_at": res.At})
}
