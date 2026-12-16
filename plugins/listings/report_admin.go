package main

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// reportsAdminSQL answers one page of the reports of one tab as a jsonb
// document, newest first. Args: $1 tab (open, which also holds the asked, or
// decided), $2 offset. The reporter address is masked in Go; the reviewer
// address never leaves the database.
const reportsAdminSQL = `WITH k AS (SELECT * FROM lst_review_reports
  WHERE ($1::text = 'open' AND status IN ('open', 'asked')) OR ($1::text = 'decided' AND status IN ('kept', 'removed')))
SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', q.id, 'target', q.target, 'reason', q.reason, 'details', q.details,
    'from_manager', q.from_manager, 'reporter', q.reporter_email, 'status', q.status, 'reasons', q.reasons, 'created_at', q.created_at,
    'decided_at', q.decided_at, 'stars', x.stars, 'name', x.public_name, 'review_status', x.status, 'entry', COALESCE(e.name, ''),
    'text', CASE WHEN q.target = 'reply' THEN COALESCE(p.body, '') ELSE x.body END) ORDER BY q.created_at DESC, q.id DESC)
  FROM (SELECT * FROM k ORDER BY created_at DESC, id DESC LIMIT 20 OFFSET $2::int) q
  JOIN lst_reviews x ON x.id = q.review_id
  LEFT JOIN lst_review_replies p ON p.review_id = x.id
  LEFT JOIN lst_entries e ON e.entity_id = x.entity_id), '[]'::jsonb),
 'total', (SELECT count(*) FROM k),
 'counts', jsonb_build_object('open', (SELECT count(*) FROM lst_review_reports WHERE status IN ('open', 'asked')),
    'decided', (SELECT count(*) FROM lst_review_reports WHERE status IN ('kept', 'removed'))))`

// reportInfoSQL reads what a decision needs. Arg: $1 id.
const reportInfoSQL = `SELECT jsonb_build_object('status', r.status, 'target', r.target, 'review_id', r.review_id, 'entity_id', x.entity_id,
 'reporter', r.reporter_email, 'reviewer', x.email, 'entry', COALESCE(e.name, ''))
FROM lst_review_reports r JOIN lst_reviews x ON x.id = r.review_id LEFT JOIN lst_entries e ON e.entity_id = x.entity_id WHERE r.id = $1::bigint`

// decideReportSQL closes an open or asked report. Args: $1 id, $2 new status, $3 reasons, $4 decided by.
const decideReportSQL = `UPDATE lst_review_reports SET status = $2, reasons = $3, decided_by = $4, decided_at = now()
WHERE id = $1::bigint AND status IN ('open', 'asked')`

// askProofSQL marks an open report as asked. Arg: $1 id.
const askProofSQL = `UPDATE lst_review_reports SET status = 'asked' WHERE id = $1::bigint AND status = 'open'`

// removeReportedReviewSQL hides a published review. Args: $1 id, $2 reasons.
const removeReportedReviewSQL = `UPDATE lst_reviews SET status = 'removed', removed_at = now(), removed_reasons = $2 WHERE id = $1::bigint AND status = 'published'`

func reportChangedReply() sdk.HTTPResponse {
	return failReply(http.StatusConflict, "This report changed; reload.")
}

// serveReportsAdmin is GET /admin/reports, owner only: one page of the reports
// of a tab with the reporter address masked.
func serveReportsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	tab := queryValue(r, "status")
	switch tab {
	case "":
		tab = "open"
	case "open", "decided":
	default:
		return failReply(http.StatusBadRequest, "status must be open or decided")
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
	if err := dbJSON(reportsAdminSQL, &out, tab, (page-1)*reviewsAdminPerPage); err != nil {
		return unavailable()
	}
	for _, row := range out.Rows {
		email, _ := row["reporter"].(string)
		row["reporter"] = maskEmail(email)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "total": out.Total, "counts": out.Counts, "page": page, "per_page": reviewsAdminPerPage})
}

// reportInfo is what the decision of one report needs.
type reportInfo struct {
	Status   string `json:"status"`
	Target   string `json:"target"`
	ReviewID int64  `json:"review_id"`
	Entity   string `json:"entity_id"`
	Reporter string `json:"reporter"`
	Reviewer string `json:"reviewer"`
	Entry    string `json:"entry"`
}

// serveReportAction is POST /admin/reports/{id}/{action}, owner only: keep or
// remove the reported text (both mail the reporter and the reviewer the
// reasons), or ask the reviewer for proof. Each action is one conditional
// update; a report that is not open any more answers 409.
func serveReportAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || !slices.Contains([]string{"keep", "remove", "ask-proof"}, action) {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	by := r.User.ID
	if by == "" {
		by = "owner"
	}
	var text string
	if action == "ask-proof" {
		var msg string
		if text, msg = proofMessage(r); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
	} else {
		var msg string
		if text, msg = reasonsBody(r); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
	}
	var info reportInfo
	switch err := dbJSON(reportInfoSQL, &info, id); {
	case err == errNoRows:
		return reportChangedReply()
	case err != nil:
		return unavailable()
	}
	if action == "ask-proof" {
		return askProof(id, info, text)
	}
	status := map[string]string{"keep": "kept", "remove": "removed"}[action]
	n, err := dbExecN(decideReportSQL, id, status, text, by)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return reportChangedReply()
	}
	if action == "remove" && !removeReported(info, text) {
		return unavailable()
	}
	for _, to := range reportMailTargets(info) {
		if err := sendMail(reportDecisionMail(to, info.Entry, status, text)); err != nil {
			logLine("listings reviews: decision mail failed")
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": status})
}

// proofMessage reads the optional {"message": "..."} of ask-proof, at most
// 2000 characters. An empty body is no message.
func proofMessage(r sdk.HTTPRequest) (msg, bad string) {
	if strings.TrimSpace(r.Body) == "" {
		return "", ""
	}
	var body struct {
		Message string `json:"message"`
	}
	if m := decodeBody(r, &body); m != "" {
		return "", m
	}
	msg = plainText(body.Message, true)
	if utf8.RuneCountInString(msg) > maxReasons {
		return "", "message must be at most " + strconv.Itoa(maxReasons) + " characters"
	}
	return msg, ""
}

// askProof marks the report asked and mails the reviewer. Only the reviewer is
// mailed: the reporter has been answered already.
func askProof(id int64, info reportInfo, message string) sdk.HTTPResponse {
	n, err := dbExecN(askProofSQL, id)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return reportChangedReply()
	}
	if err := sendMail(proofRequestMail(info.Reviewer, info.Entry, message, loadSettings().OwnerEmail)); err != nil {
		logLine("listings reviews: proof mail failed")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "asked"})
}

// removeReported applies a removal to the reported text after the report is
// closed: a reply is deleted, a review is set to removed and the rating
// follows. false means the second step failed; it is logged.
func removeReported(info reportInfo, reasons string) bool {
	if info.Target == "reply" {
		if err := dbExec(`DELETE FROM lst_review_replies WHERE review_id = $1::bigint`, info.ReviewID); err != nil {
			logLine("listings reviews: reply removal failed")
			return false
		}
		return true
	}
	n, err := dbExecN(removeReportedReviewSQL, info.ReviewID, reasons)
	if err != nil {
		logLine("listings reviews: review removal failed")
		return false
	}
	if n > 0 {
		syncRating(info.Entity)
	}
	return true
}

// reportMailTargets is the reporter and the reviewer, once each.
func reportMailTargets(info reportInfo) []string {
	if strings.EqualFold(info.Reporter, info.Reviewer) {
		return []string{info.Reporter}
	}
	return []string{info.Reporter, info.Reviewer}
}
