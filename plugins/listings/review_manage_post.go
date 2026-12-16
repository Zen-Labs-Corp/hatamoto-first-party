package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"hatamoto.dev/sdk"
)

// reviewBox is the view model of the edit form on the dashboard page. v is the
// signed view (kind rmanage) of the review; the same view is the {token} the
// form posts to, so the raw mail token never reaches a page. nil means the
// review could not be read.
func reviewBox(key []byte, v view, s settings, words map[string]string) map[string]any {
	id, err := strconv.ParseInt(v.L, 10, 64)
	if err != nil {
		return nil
	}
	var row struct {
		Stars  int    `json:"stars"`
		Body   string `json:"body"`
		Month  string `json:"month"`
		Name   string `json:"name"`
		Status string `json:"status"`
		Entry  string `json:"entry"`
	}
	err = dbJSON(`SELECT jsonb_build_object('stars', x.stars, 'body', x.body, 'month', x.visit_month, 'name', x.public_name, 'status', x.status, 'entry', COALESCE(e.name, ''))
FROM lst_reviews x LEFT JOIN lst_entries e ON e.entity_id = x.entity_id WHERE x.id = $1::bigint AND x.status <> 'removed'`, &row, id)
	switch {
	case err == errNoRows:
		return map[string]any{"gone": words["review_gone"]}
	case err != nil:
		return nil
	}
	stars := make([]map[string]any, 0, 5)
	for i := 1; i <= 5; i++ {
		stars = append(stars, map[string]any{"v": i, "l": fmt.Sprintf(words["stars_label"], i), "on": i == row.Stars})
	}
	months := []map[string]any{}
	found := false
	for _, m := range reviewMonths(now()) {
		found = found || m.V == row.Month
		months = append(months, map[string]any{"v": m.V, "l": m.L, "on": m.V == row.Month})
	}
	if !found {
		months = append(months, map[string]any{"v": row.Month, "l": row.Month, "on": true})
	}
	return map[string]any{
		"action": reviewManageBase + url.PathEscape(signView(key, v)),
		"title":  fmt.Sprintf(words["review_title"], plainText(row.Entry, false)),
		"status": words["review_status"] + ": " + words["review_"+row.Status],
		"legend": words["your_rating"], "stars": stars,
		"text_label": words["review_text"], "text": row.Body, "min": s.ReviewMinChars, "max": s.ReviewMaxChars,
		"month_label": words["review_month"], "months": months,
		"name_label": words["review_name"], "name": row.Name,
		"save": words["review_save"], "delete": words["review_delete"],
	}
}

// serveReviewManagePost is POST /r/manage/{token}: save or delete the review of
// a signed manage view. A raw mail token only deletes, with the signed field
// of the fallback page; otherwise only the view the dashboard page makes from
// it is accepted, and the post must come from the
// dashboard page's own site.
func serveReviewManagePost(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	key, err := hmacSecret()
	if err != nil {
		return reviewUnavailable()
	}
	if tok := r.PathValues["token"]; tokenRe.MatchString(tok) {
		return deleteByForm(key, tok, form.Get("go"))
	}
	v, ok := readView(key, r.PathValues["token"])
	id, perr := strconv.ParseInt(v.L, 10, 64)
	if !ok || v.K != "rmanage" || perr != nil {
		return reviewPage(http.StatusForbidden, "Not allowed", []string{"This link does not work. Open the link in your email again."}, "", "")
	}
	path, origin := dashLookup()
	if path == "" || !sameSite(r, origin) {
		return reviewPage(http.StatusForbidden, "Not allowed", []string{"This form can only be sent from this site."}, "", "")
	}
	b := back{P: path}
	s := loadSettings()
	switch form.Get("action") {
	case "save":
		return saveReview(key, b, id, form, s)
	case "delete":
		var gone struct {
			Entity string `json:"entity_id"`
		}
		err := dbJSON(`WITH d AS (DELETE FROM lst_reviews WHERE id = $1::bigint AND status <> 'removed' RETURNING entity_id)
SELECT jsonb_build_object('entity_id', entity_id) FROM d`, &gone, id)
		switch {
		case err == errNoRows:
			return msgBack(key, b, "review_gone")
		case err != nil:
			logLine("listings reviews: delete failed")
			return msgBack(key, b, "unavailable")
		}
		syncRating(gone.Entity)
		return msgBack(key, b, "review_deleted")
	}
	return plain(http.StatusBadRequest, "bad request")
}

// saveReview validates the form like a new review (entry, address and the
// declaration come from the stored row) and updates it in one statement. With
// review_hold "all" an edit of a published review sends it back to the queue.
func saveReview(key []byte, b back, id int64, form url.Values, s settings) sdk.HTTPResponse {
	var row struct {
		Entity string `json:"entity_id"`
		Email  string `json:"email"`
		Month  string `json:"month"`
	}
	err := dbJSON(`SELECT jsonb_build_object('entity_id', entity_id, 'email', email, 'month', visit_month) FROM lst_reviews WHERE id = $1::bigint AND status <> 'removed'`, &row, id)
	switch {
	case err == errNoRows:
		return msgBack(key, b, "review_gone")
	case err != nil:
		return msgBack(key, b, "unavailable")
	}
	f := url.Values{}
	for _, k := range []string{"stars", "text", "month", "name"} {
		f.Set(k, form.Get(k))
	}
	f.Set("e", row.Entity)
	f.Set("email", row.Email)
	f.Set("declare", "1")
	in, errs := readReviewForm(f, s)
	for _, e := range errs {
		// The month of the stored review stays valid even when it has aged out of the form's window.
		if e != "month" || in.Month != row.Month {
			return msgBack(key, b, "review_invalid")
		}
	}
	n, err := dbExecN(`UPDATE lst_reviews SET body = $2, stars = $3::smallint, visit_month = $4, public_name = $5, edited_at = now(),
 status = CASE WHEN status = 'published' AND $6 = 'all' THEN 'held' ELSE status END
 WHERE id = $1::bigint AND status <> 'removed'`, id, in.Text, in.Stars, in.Month, in.Name, s.ReviewHold)
	switch {
	case err != nil:
		logLine("listings reviews: save failed")
		return msgBack(key, b, "unavailable")
	case n == 0:
		return msgBack(key, b, "review_gone")
	}
	syncRating(row.Entity)
	return msgBack(key, b, "review_saved")
}
