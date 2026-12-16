package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const viewReviewConfirmTTL = 15 * time.Minute

// reviewConfirmRow is the review a confirm token belongs to, with its entry.
type reviewConfirmRow struct {
	ID     int64  `json:"id"`
	Entity string `json:"entity_id"`
	Status string `json:"status"`
	Name   string `json:"name"`
	Entry  string `json:"entry"`
	Path   string `json:"path"`
}

func reviewLinkSpent() sdk.HTTPResponse {
	return reviewPage(http.StatusGone, "Link expired", []string{"This link has expired or was used."}, "", "")
}

// firstQuery is the first value of a query parameter, "" when absent.
func firstQuery(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// serveReviewConfirm is GET /r/confirm/{token}. The mailed link only checks the
// token and offers a second link with a signed "go"; only that request
// confirms, so a mail scanner that fetches the mailed link changes nothing.
func serveReviewConfirm(r sdk.HTTPRequest) sdk.HTTPResponse {
	tok := r.PathValues["token"]
	if !tokenRe.MatchString(tok) {
		return reviewLinkSpent()
	}
	key, err := hmacSecret()
	if err != nil {
		return reviewUnavailable()
	}
	hash := keyedHash(key, "review-confirm", tok)
	if g := firstQuery(r, "go"); g != "" {
		return confirmReview(key, hash, g)
	}
	var row reviewConfirmRow
	err = dbJSON(`SELECT jsonb_build_object('id', x.id, 'entry', COALESCE(e.name, ''), 'path', COALESCE(e.path, ''))
FROM lst_reviews x LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
WHERE x.confirm_hash = $1 AND x.status = 'unconfirmed' AND x.confirm_expires_at > now()`, &row, hash)
	switch {
	case err == errNoRows:
		return reviewLinkSpent()
	case err != nil:
		return reviewUnavailable()
	}
	g := signView(key, view{K: "rconfirm", L: strconv.FormatInt(row.ID, 10), X: now().Add(viewReviewConfirmTTL).Unix()})
	return reviewPage(http.StatusOK, "Confirm your review of "+plainText(row.Entry, false),
		[]string{"Select the link below to publish your review."},
		reviewConfirmBase+tok+"?go="+url.QueryEscape(g), "Confirm my review")
}

// confirmReview is the second step: one statement sets the status by the hold
// rule and spends the token. Nothing changes unless the signed go matches the
// review of the token.
func confirmReview(key []byte, hash, g string) sdk.HTTPResponse {
	v, ok := readView(key, g)
	id, err := strconv.ParseInt(v.L, 10, 64)
	if !ok || v.K != "rconfirm" || err != nil {
		return reviewLinkSpent()
	}
	s := loadSettings()
	var row reviewConfirmRow
	err = dbJSON(`WITH r AS (SELECT x.id, x.entity_id,
  CASE WHEN $2 = 'none' THEN 'published' WHEN $2 = 'all' THEN 'held'
   WHEN EXISTS (SELECT 1 FROM lst_reviews o WHERE lower(o.email) = lower(x.email) AND o.status = 'published' AND o.id <> x.id) THEN 'published'
   ELSE 'held' END AS st
 FROM lst_reviews x WHERE x.confirm_hash = $1 AND x.id = $3::bigint AND x.status = 'unconfirmed' AND x.confirm_expires_at > now()),
u AS (UPDATE lst_reviews x SET status = r.st, confirm_hash = NULL, confirmed_at = now(), published_at = CASE WHEN r.st = 'published' THEN now() END
 FROM r WHERE x.id = r.id AND x.status = 'unconfirmed' RETURNING x.id, x.entity_id, x.status, x.public_name)
SELECT jsonb_build_object('id', u.id, 'entity_id', u.entity_id, 'status', u.status, 'name', u.public_name, 'entry', COALESCE(e.name, ''), 'path', COALESCE(e.path, ''))
FROM u LEFT JOIN lst_entries e ON e.entity_id = u.entity_id`, &row, hash, s.ReviewHold, id)
	switch {
	case err == errNoRows:
		return reviewLinkSpent()
	case err != nil:
		logLine("listings reviews: confirm failed")
		return reviewUnavailable()
	}
	entry := plainText(row.Entry, false)
	lead := "Thanks, " + plainText(row.Name, false) + ". "
	line := lead + "Your review is live. You can edit or delete it from the link in that email."
	if row.Status == "published" {
		syncRating(row.Entity)
	} else {
		who := "Your first review here"
		if s.ReviewHold == "all" {
			who = "Your review"
		}
		line = lead + who + " gets a quick check by a person before it appears. You can edit or delete it from the link in that email."
		if s.OwnerEmail != "" {
			if err := sendMail(ownerReviewMail(s.OwnerEmail, entry)); err != nil {
				logLine("listings reviews: owner mail failed")
			}
		}
	}
	return reviewPage(http.StatusOK, "Review confirmed", []string{line}, sitePath(row.Path), "Back to "+entry)
}
