package main

import (
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	keyReviewDash = "review_dash_path"
	viewManageTTL = 30 * time.Minute
	viewDeleteTTL = 15 * time.Minute
)

// rememberDashPath keeps the path of a page holding contributor_dashboard, so
// the manage link of a review can lead there. It writes only when the path
// changes, and a failure is ignored.
func rememberDashPath(path string) {
	if !alertsPathRe.MatchString(path) || strings.Contains(path, "//") {
		return
	}
	var cur string
	if ok, _ := kvGet(keyReviewDash, &cur); ok && cur == path {
		return
	}
	_ = kvSet(keyReviewDash, path)
}

// dashLookup returns the remembered dashboard path and the site origin of
// the page there, both "" unless entities.get still finds a page at the path.
func dashLookup() (path, origin string) {
	var p string
	if ok, err := kvGet(keyReviewDash, &p); err != nil || !ok || !alertsPathRe.MatchString(p) || strings.Contains(p, "//") {
		return "", ""
	}
	var e struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": p}, &e); err != nil || e.ID == "" {
		return "", ""
	}
	return p, originOf(e.URL)
}

// dashPath returns the remembered path if entities.get still finds a page
// there, else "".
func dashPath() string {
	p, _ := dashLookup()
	return p
}

// reviewManageRow is the review of a manage token, with its entry.
type reviewManageRow struct {
	ID     int64  `json:"id"`
	Stars  int    `json:"stars"`
	Body   string `json:"body"`
	Status string `json:"status"`
	Entry  string `json:"entry"`
	Path   string `json:"path"`
}

var reviewStatusWords = map[string]string{
	"unconfirmed": "waiting for your confirmation",
	"held":        "waiting for a check by a person",
	"published":   "published",
}

func reviewGone() sdk.HTTPResponse {
	return reviewPage(http.StatusGone, "Link expired", []string{"This review is no longer here."}, "", "")
}

// reviewByManageHash reads the live review of a manage token hash.
func reviewByManageHash(hash string) (reviewManageRow, error) {
	var row reviewManageRow
	err := dbJSON(`SELECT jsonb_build_object('id', x.id, 'stars', x.stars, 'body', x.body, 'status', x.status, 'entry', COALESCE(e.name, ''), 'path', COALESCE(e.path, ''))
FROM lst_reviews x LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
WHERE x.manage_hash = $1 AND x.status <> 'removed'`, &row, hash)
	return row, err
}

// serveReviewManage is GET /r/manage/{token}. It only reads: mail scanners
// fetch links. With a dashboard page known the visitor is sent there with a
// signed view of the review, so the raw token stays in the mail. Without one
// the page shows the review and a form whose POST (signed "rdelete" field)
// deletes it.
func serveReviewManage(r sdk.HTTPRequest) sdk.HTTPResponse {
	tok := r.PathValues["token"]
	if !tokenRe.MatchString(tok) {
		return reviewGone()
	}
	key, err := hmacSecret()
	if err != nil {
		return reviewUnavailable()
	}
	row, err := reviewByManageHash(keyedHash(key, "review-manage", tok))
	switch {
	case err == errNoRows:
		return reviewGone()
	case err != nil:
		return reviewUnavailable()
	}
	id := strconv.FormatInt(row.ID, 10)
	if p := dashPath(); p != "" {
		t := signView(key, view{K: "rmanage", L: id, X: now().Add(viewManageTTL).Unix()})
		return seeOther(p + "?t=" + url.QueryEscape(t))
	}
	g := signView(key, view{K: "rdelete", L: id, X: now().Add(viewDeleteTTL).Unix()})
	resp := reviewPage(http.StatusOK, "Your review of "+plainText(row.Entry, false), []string{
		starsText(float64(row.Stars)) + " " + strconv.Itoa(row.Stars) + " of 5",
		row.Body,
		"Status: " + reviewStatusWords[row.Status] + ".",
	}, "", "")
	resp.Body = strings.Replace(resp.Body, "</body>", `<form method="post" action="`+html.EscapeString(reviewManageBase+tok)+`"><input type="hidden" name="go" value="`+html.EscapeString(g)+`"><button type="submit">Delete my review</button></form>
</body>`, 1)
	return resp
}

// deleteByForm is the POST of the fallback page: a raw manage token and a
// signed rdelete field for that review delete the review.
func deleteByForm(key []byte, tok, g string) sdk.HTTPResponse {
	hash := keyedHash(key, "review-manage", tok)
	row, err := reviewByManageHash(hash)
	switch {
	case err == errNoRows:
		return reviewGone()
	case err != nil:
		return reviewUnavailable()
	}
	if v, ok := readView(key, g); !ok || v.K != "rdelete" || v.L != strconv.FormatInt(row.ID, 10) {
		return reviewGone()
	}
	return deleteByLink(row.ID, hash, row.Path)
}

// deleteByLink removes the review of a manage token and re-derives the rating.
func deleteByLink(id int64, hash, path string) sdk.HTTPResponse {
	var gone struct {
		Entity string `json:"entity_id"`
	}
	err := dbJSON(`WITH d AS (DELETE FROM lst_reviews WHERE id = $1::bigint AND manage_hash = $2 RETURNING entity_id)
SELECT jsonb_build_object('entity_id', entity_id) FROM d`, &gone, id, hash)
	switch {
	case err == errNoRows:
		return reviewGone()
	case err != nil:
		logLine("listings reviews: delete failed")
		return reviewUnavailable()
	}
	syncRating(gone.Entity)
	return reviewPage(http.StatusOK, "Review deleted", []string{"Your review was deleted."}, sitePath(path), "Back to the entry")
}
