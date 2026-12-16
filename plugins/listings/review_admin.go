package main

import (
	"net/http"
	"slices"
	"strconv"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	reviewsAdminPerPage = 20
	minReasons          = 10
	maxReasons          = 2000
)

// reviewsAdminSQL answers one page of the held reviews, oldest first, as a
// jsonb document. Arg: $1 offset. The address is masked in Go.
const reviewsAdminSQL = `SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'entity_id', x.entity_id, 'entry', COALESCE(e.name, ''), 'stars', x.stars,
    'body', x.body, 'month', x.visit_month, 'name', x.public_name, 'email', x.email, 'created_at', x.created_at) ORDER BY x.created_at, x.id)
  FROM (SELECT * FROM lst_reviews WHERE status = 'held' ORDER BY created_at, id LIMIT 20 OFFSET $1::int) x
  LEFT JOIN lst_entries e ON e.entity_id = x.entity_id), '[]'::jsonb),
 'total', (SELECT count(*) FROM lst_reviews WHERE status = 'held'))`

// publishReviewSQL publishes a held review. Arg: $1 id.
const publishReviewSQL = `WITH u AS (UPDATE lst_reviews SET status = 'published', published_at = now() WHERE id = $1::bigint AND status = 'held' RETURNING entity_id)
SELECT jsonb_build_object('entity_id', entity_id) FROM u`

// removeReviewSQL removes a held review and returns what the mail needs. Args: $1 id, $2 reasons.
const removeReviewSQL = `WITH u AS (UPDATE lst_reviews SET status = 'removed', removed_at = now(), removed_reasons = $2 WHERE id = $1::bigint AND status = 'held' RETURNING entity_id, email)
SELECT jsonb_build_object('entity_id', u.entity_id, 'email', u.email, 'entry', COALESCE(e.name, '')) FROM u LEFT JOIN lst_entries e ON e.entity_id = u.entity_id`

func reviewChangedReply() sdk.HTTPResponse {
	return failReply(http.StatusConflict, "This review changed; reload.")
}

// reasonsBody reads {"reasons": "..."} of 10 to 2000 characters. The message
// is empty when it is fine.
func reasonsBody(r sdk.HTTPRequest) (reasons, msg string) {
	var body struct {
		Reasons string `json:"reasons"`
	}
	if m := decodeBody(r, &body); m != "" {
		return "", m
	}
	reasons = plainText(body.Reasons, true)
	if n := utf8.RuneCountInString(reasons); n < minReasons || n > maxReasons {
		return "", "reasons must be " + strconv.Itoa(minReasons) + " to " + strconv.Itoa(maxReasons) + " characters"
	}
	return reasons, ""
}

// serveReviewsAdmin is GET /admin/reviews, owner only: one page of the held
// reviews with the address masked.
func serveReviewsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	if s := queryValue(r, "status"); s != "" && s != "held" {
		return failReply(http.StatusBadRequest, "status must be held")
	}
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Rows  []map[string]any `json:"rows"`
		Total int              `json:"total"`
	}
	if err := dbJSON(reviewsAdminSQL, &out, (page-1)*reviewsAdminPerPage); err != nil {
		return unavailable()
	}
	for _, row := range out.Rows {
		email, _ := row["email"].(string)
		row["email"] = maskEmail(email)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "total": out.Total, "page": page, "per_page": reviewsAdminPerPage})
}

// serveReviewAction is POST /admin/reviews/{id}/{action}, owner only: publish
// a held review, or remove it with the reasons, which go to the reviewer.
func serveReviewAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || !slices.Contains([]string{"publish", "remove"}, action) {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if action == "publish" {
		var row struct {
			Entity string `json:"entity_id"`
		}
		switch err := dbJSON(publishReviewSQL, &row, id); {
		case err == errNoRows:
			return reviewChangedReply()
		case err != nil:
			return unavailable()
		}
		syncRating(row.Entity)
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "published"})
	}
	reasons, msg := reasonsBody(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var row struct {
		Email string `json:"email"`
		Entry string `json:"entry"`
	}
	switch err := dbJSON(removeReviewSQL, &row, id, reasons); {
	case err == errNoRows:
		return reviewChangedReply()
	case err != nil:
		return unavailable()
	}
	if err := sendMail(reviewRemovedMail(row.Email, row.Entry, reasons)); err != nil {
		logLine("listings reviews: removal mail failed")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "removed"})
}
