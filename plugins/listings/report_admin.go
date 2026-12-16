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
 'reporter', r.reporter_email, 'reviewer', x.email, 'entry', COALESCE(e.name, ''),
 'manager', COALESCE((SELECT c.email FROM lst_review_replies p JOIN lst_contributors c ON c.id = p.contributor_id WHERE p.review_id = x.id), ''))
FROM lst_review_reports r JOIN lst_reviews x ON x.id = r.review_id LEFT JOIN lst_entries e ON e.entity_id = x.entity_id WHERE r.id = $1::bigint`

// decideReportSQL closes an open or asked report. Args: $1 id, $2 new status, $3 reasons, $4 decided by.
const decideReportSQL = `UPDATE lst_review_reports SET status = $2, reasons = $3, decided_by = $4, decided_at = now()
WHERE id = $1::bigint AND status IN ('open', 'asked')`

// askProofSQL marks an open report as asked. Arg: $1 id.
const askProofSQL = `UPDATE lst_review_reports SET status = 'asked' WHERE id = $1::bigint AND status = 'open'`

// removeReviewReportSQL closes a report and removes the reported review in one
// statement, so neither half can happen alone. The review may be published or
// held. Args: $1 id, $2 new status, $3 reasons, $4 decided by, $5 review id.
// Rows affected: the reviews removed.
const removeReviewReportSQL = `WITH d AS (UPDATE lst_review_reports SET status = $2, reasons = $3, decided_by = $4, decided_at = now()
  WHERE id = $1::bigint AND status IN ('open', 'asked')
  AND EXISTS (SELECT 1 FROM lst_reviews WHERE id = $5::bigint AND status IN ('published', 'held')) RETURNING id)
UPDATE lst_reviews SET status = 'removed', removed_at = now(), removed_reasons = $3
WHERE id = $5::bigint AND status IN ('published', 'held') AND EXISTS (SELECT 1 FROM d)`

// removeReplyReportSQL is removeReviewReportSQL for a reported reply: the
// reply is deleted. Same args; rows affected: the replies deleted.
const removeReplyReportSQL = `WITH d AS (UPDATE lst_review_reports SET status = $2, reasons = $3, decided_by = $4, decided_at = now()
  WHERE id = $1::bigint AND status IN ('open', 'asked')
  AND EXISTS (SELECT 1 FROM lst_review_replies WHERE review_id = $5::bigint) RETURNING id)
DELETE FROM lst_review_replies WHERE review_id = $5::bigint AND EXISTS (SELECT 1 FROM d)`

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
	Manager  string `json:"manager"`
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
	if action == "remove" {
		removed, ok := removeReported(id, info, status, text, by)
		if !ok {
			return unavailable()
		}
		if !removed {
			// Nothing left to remove: close the report quietly, no mail.
			n, err := dbExecN(decideReportSQL, id, status, text, by)
			switch {
			case err != nil:
				return unavailable()
			case n == 0:
				return reportChangedReply()
			}
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": status})
		}
	} else {
		n, err := dbExecN(decideReportSQL, id, status, text, by)
		switch {
		case err != nil:
			return unavailable()
		case n == 0:
			return reportChangedReply()
		}
	}
	for _, to := range reportMailTargets(info) {
		if err := sendMail(reportDecisionMail(to, info.Entry, status, text, info.Target)); err != nil {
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

// askProof marks the report asked and mails the author of the reported text
// (the reviewer, or the reply's manager). Only the author is mailed: the reporter has been answered already.
func askProof(id int64, info reportInfo, message string) sdk.HTTPResponse {
	n, err := dbExecN(askProofSQL, id)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return reportChangedReply()
	}
	to := info.Reviewer
	if info.Target == "reply" {
		to = info.Manager
	}
	if to == "" {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "asked"})
	}
	if err := sendMail(proofRequestMail(to, info.Entry, message, loadSettings().OwnerEmail, info.Target)); err != nil {
		logLine("listings reviews: proof mail failed")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "asked"})
}

// removeReported closes the report and removes the reported text in one
// statement. removed is false when there was nothing to remove (the report
// stays open); ok is false on a database error. A removed review moves the
// rating.
func removeReported(id int64, info reportInfo, status, reasons, by string) (removed, ok bool) {
	q := removeReviewReportSQL
	if info.Target == "reply" {
		q = removeReplyReportSQL
	}
	n, err := dbExecN(q, id, status, reasons, by, info.ReviewID)
	if err != nil {
		logLine("listings reviews: report removal failed")
		return false, false
	}
	if n > 0 && info.Target != "reply" {
		syncRating(info.Entity)
	}
	return n > 0, true
}

// reportMailTargets is the reporter and the author of the reported text, once
// each: the reviewer for a review, the manager who wrote the reply for a reply
// (nobody when that manager is gone).
func reportMailTargets(info reportInfo) []string {
	author := info.Reviewer
	if info.Target == "reply" {
		author = info.Manager
	}
	if author == "" || strings.EqualFold(info.Reporter, author) {
		return []string{info.Reporter}
	}
	return []string{info.Reporter, author}
}
