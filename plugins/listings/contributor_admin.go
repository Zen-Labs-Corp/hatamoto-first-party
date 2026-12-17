package main

import (
	"net/http"
	"slices"
	"strconv"

	"hatamoto.dev/sdk"
)

// claimsAdminSQL answers one page of the claims of one tab as a jsonb
// document. Args: $1 tab (waiting, approved or rejected, which also holds the
// revoked), $2 offset. The address is masked in Go; the note is the evidence
// the owner decides on; no code hash or session leaves the database.
const claimsAdminSQL = `WITH k AS (SELECT k.*, c.email, coalesce(e.name, '') AS entry, n.note
  FROM lst_claims k JOIN lst_contributors c ON c.id = k.contributor_id
  LEFT JOIN lst_entries e ON e.entity_id = k.entity_id
  LEFT JOIN lst_claim_notes n ON n.claim_id = k.id
  WHERE (($1::text = 'waiting' AND k.status = 'waiting') OR ($1::text = 'approved' AND k.status = 'approved')
    OR ($1::text = 'rejected' AND k.status IN ('rejected', 'revoked'))))
SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'entity_id', x.entity_id, 'entry', x.entry, 'email', x.email,
    'method', x.method, 'status', x.status, 'note', coalesce(x.note, ''), 'auto', (x.status = 'approved' AND x.decided_by = ''),
    'attempts', x.attempts, 'created_at', x.created_at, 'decided_at', x.decided_at) ORDER BY x.created_at DESC, x.id DESC)
  FROM (SELECT * FROM k ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET $2::int) x), '[]'::jsonb),
 'total', (SELECT count(*) FROM k),
 'counts', jsonb_build_object('waiting', (SELECT count(*) FROM lst_claims WHERE status = 'waiting'),
    'approved', (SELECT count(*) FROM lst_claims WHERE status = 'approved'),
    'rejected', (SELECT count(*) FROM lst_claims WHERE status IN ('rejected', 'revoked'))))`

// pageArg reads ?page=, 1 when absent. The message is empty when it is fine.
func pageArg(r sdk.HTTPRequest) (int, string) {
	p := queryValue(r, "page")
	if p == "" {
		return 1, ""
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > maxPage {
		return 0, "page must be a number from 1 to " + strconv.Itoa(maxPage)
	}
	return n, ""
}

// serveClaimsAdmin is GET /admin/claims, owner only: one page of the claims of
// a tab with the address masked.
func serveClaimsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	tab := queryValue(r, "status")
	switch tab {
	case "":
		tab = "waiting"
	case "waiting", "approved", "rejected":
	default:
		return failReply(http.StatusBadRequest, "status must be waiting, approved or rejected")
	}
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Rows   []map[string]any `json:"rows"`
		Total  int              `json:"total"`
		Counts map[string]int   `json:"counts"`
	}
	if err := dbJSON(claimsAdminSQL, &out, tab, (page-1)*perPage); err != nil {
		return unavailable()
	}
	for _, row := range out.Rows {
		email, _ := row["email"].(string)
		row["email"] = maskAddr(email)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "total": out.Total, "counts": out.Counts, "page": page, "per_page": perPage})
}

const claimInfoSQL = `SELECT jsonb_build_object('entity_id', k.entity_id, 'status', k.status, 'email', c.email, 'entry', coalesce(e.name, ''))
FROM lst_claims k JOIN lst_contributors c ON c.id = k.contributor_id LEFT JOIN lst_entries e ON e.entity_id = k.entity_id
WHERE k.id = $1::bigint`

const rejectSQL = `UPDATE lst_claims SET status = 'rejected', slot = NULL, decided_by = $2::text, decided_at = now(), updated_at = now()
WHERE id = $1::bigint AND status IN ('pending', 'waiting')`

const revokeOneSQL = `UPDATE lst_claims SET status = 'revoked', slot = NULL, decided_by = $2::text, decided_at = now(), updated_at = now()
WHERE id = $1::bigint AND status = 'approved'`

var changedReply = func() sdk.HTTPResponse {
	return failReply(http.StatusConflict, "This claim changed; reload.")
}

// serveClaimAction is POST /admin/claims/{id}/{action}, owner only: approve,
// reject, revoke or transfer. The claimant gets one neutral mail per decision.
func serveClaimAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || !slices.Contains([]string{"approve", "reject", "revoke", "transfer"}, action) {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	by := r.User.ID
	if by == "" {
		by = "owner"
	}
	var info struct {
		EntityID string `json:"entity_id"`
		Status   string `json:"status"`
		Email    string `json:"email"`
		Entry    string `json:"entry"`
	}
	switch err := dbJSON(claimInfoSQL, &info, id); {
	case err == errNoRows:
		return changedReply()
	case err != nil:
		return unavailable()
	}
	status, resp := decideClaim(action, id, by, info.EntityID, info.Status)
	if resp != nil {
		return *resp
	}
	if err := sendMail(decisionMail(info.Email, info.Entry, status)); err != nil {
		logMailStep("claim decision", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": status})
}

// decideClaim runs the action and returns the new status, or the reply that
// refuses it.
func decideClaim(action string, id int64, by, entityID, status string) (string, *sdk.HTTPResponse) {
	refuse := func(resp sdk.HTTPResponse) (string, *sdk.HTTPResponse) { return "", &resp }
	switch action {
	case "approve":
		return approveOrRefuse(id, by)
	case "reject":
		n, err := dbExecN(rejectSQL, id, by)
		if err != nil {
			return refuse(unavailable())
		}
		if n == 0 {
			return refuse(changedReply())
		}
		if err := dbExec(`DELETE FROM lst_claim_codes WHERE claim_id = $1::bigint`, id); err != nil {
			logID("listings claim code cleanup failed", strconv.FormatInt(id, 10))
		}
		return "rejected", nil
	case "revoke":
		n, err := dbExecN(revokeOneSQL, id, by)
		if err != nil {
			return refuse(unavailable())
		}
		if n == 0 {
			return refuse(changedReply())
		}
		if err := resyncClaimed(entityID); err != nil {
			return refuse(unavailable())
		}
		return "revoked", nil
	}
	// transfer: this claim becomes the entry's only manager. A failure between
	// the two statements leaves the entry with fewer managers, never more.
	if status != "pending" && status != "waiting" && status != "approved" {
		return refuse(changedReply())
	}
	if err := revokeClaims(entityID, id, by); err != nil {
		return refuse(unavailable())
	}
	if status == "approved" {
		return "approved", nil
	}
	return approveOrRefuse(id, by)
}

func approveOrRefuse(id int64, by string) (string, *sdk.HTTPResponse) {
	ok, full, err := approveClaim(id, loadSettings().ClaimMaxManagers, by)
	switch {
	case err != nil:
		resp := unavailable()
		return "", &resp
	case full:
		resp := failReply(http.StatusConflict, "Every manager place of this entry is taken. Revoke one first.")
		return "", &resp
	case !ok:
		resp := changedReply()
		return "", &resp
	}
	return "approved", nil
}

// contributorsAdminSQL answers one page of the contributors. Args: $1 offset,
// $2 the clock (credits left are the unexpired remaining ones).
const contributorsAdminSQL = `SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'created_at', x.created_at,
    'last_signin_at', x.last_signin_at, 'claims', x.claims, 'credits', x.credits) ORDER BY x.created_at DESC, x.id DESC)
  FROM (SELECT c.*, (SELECT count(*) FROM lst_claims k WHERE k.contributor_id = c.id AND k.status IN ('pending', 'waiting', 'approved')) AS claims,
    (SELECT coalesce(sum(g.remaining), 0) FROM lst_credits g WHERE g.contributor_id = c.id AND g.remaining > 0 AND g.expires_at > $2::timestamptz) AS credits
    FROM lst_contributors c ORDER BY c.created_at DESC, c.id DESC LIMIT 50 OFFSET $1::int) x), '[]'::jsonb),
 'total', (SELECT count(*) FROM lst_contributors))`

// serveContributorsAdmin is GET /admin/contributors, owner only.
func serveContributorsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Rows  []map[string]any `json:"rows"`
		Total int              `json:"total"`
	}
	if err := dbJSON(contributorsAdminSQL, &out, (page-1)*perPage, stamp(now())); err != nil {
		return unavailable()
	}
	for _, row := range out.Rows {
		email, _ := row["email"].(string)
		row["email"] = maskAddr(email)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "total": out.Total, "page": page, "per_page": perPage})
}

// serveContributorAction is POST /admin/contributors/{id}/{action}, owner
// only. delete removes the account with its sessions and claims;
// remove_credits takes back the credits it has left (ledger_owner.go).
func serveContributorAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || (action != "delete" && action != "remove_credits") {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if resp, ok := ledgerOwnerAction(id, action); ok {
		return resp
	}
	if err := deleteContributor(id); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
