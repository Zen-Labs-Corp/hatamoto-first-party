package main

import (
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

// reviewErrorWords turns an error key of readReviewForm into a sentence.
var reviewErrorWords = map[string]string{
	"entry":      "This entry is not available.",
	"stars":      "Choose a rating from 1 to 5 stars.",
	"text_short": "Your review is too short.",
	"text_long":  "Your review is too long.",
	"declare":    "Please tick the box to confirm that your review is honest.",
	"link":       "Please leave out web links.",
	"month":      "Choose the month of your visit.",
	"name":       "Enter the name to show with your review.",
	"email":      "Enter a valid email address.",
}

// reviewEntry is the published index row a review is about.
type reviewEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// entryByID reads the published entry. found is false when it is absent.
func entryByID(id string) (e reviewEntry, found bool, err error) {
	err = dbJSON(`SELECT jsonb_build_object('name', name, 'path', path) FROM lst_entries WHERE entity_id = $1::text AND published`, &e, id)
	if err == errNoRows {
		return e, false, nil
	}
	return e, err == nil, err
}

// entryOrigin is the site origin of the entry's page, "" when the host does
// not know it.
func entryOrigin(id string) string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// serveReviewNew is POST /r/new: it stores an unconfirmed review and mails the
// confirm and manage links. A second review for the same entry and address
// answers like success and sends nothing, so the form cannot be used to find
// out which addresses reviewed. Nothing is public until confirmed.
func serveReviewNew(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	s := loadSettings()
	key, err := hmacSecret()
	if err != nil {
		return reviewUnavailable()
	}
	id := form.Get("e")
	if !entryIDRe.MatchString(id) {
		return reviewPage(http.StatusNotFound, "Not found", []string{reviewErrorWords["entry"]}, "", "")
	}
	entry, found, err := entryByID(id)
	switch {
	case err != nil:
		return reviewUnavailable()
	case !found:
		return reviewPage(http.StatusNotFound, "Not found", []string{reviewErrorWords["entry"]}, "", "")
	}
	origin := entryOrigin(id)
	if origin == "" {
		return reviewUnavailable()
	}
	if !sameSite(r, origin) {
		return reviewPage(http.StatusForbidden, "Not allowed", []string{"This form can only be sent from this site."}, "", "")
	}
	back := sitePath(entry.Path)
	in, errs := readReviewForm(form, s)
	if len(errs) > 0 {
		lines := make([]string, 0, len(errs))
		for _, e := range errs {
			lines = append(lines, reviewErrorWords[e])
		}
		return reviewPage(http.StatusBadRequest, "Check your review", lines, back, "Back to "+plainText(entry.Name, false))
	}
	under, err := reviewLimits(key, r, in.Email, in.Entry, s)
	switch {
	case err != nil:
		return reviewUnavailable()
	case !under:
		return reviewPage(http.StatusTooManyRequests, "Too many reviews", []string{"Too many reviews today. Try again tomorrow."}, back, "Back to "+plainText(entry.Name, false))
	}
	confirmTok, err1 := newToken()
	manageTok, err2 := newToken()
	if err1 != nil || err2 != nil {
		return reviewUnavailable()
	}
	confirmHash := keyedHash(key, "review-confirm", confirmTok)
	n, err := dbExecN(`INSERT INTO lst_reviews (entity_id, stars, body, visit_month, public_name, email, declared, status, confirm_hash, confirm_expires_at, manage_hash)
 VALUES ($1, $2::smallint, $3, $4, $5, $6, true, 'unconfirmed', $7, now() + make_interval(hours => $8::int), $9)
 ON CONFLICT (entity_id, lower(email)) WHERE status <> 'removed' DO UPDATE SET stars = EXCLUDED.stars, body = EXCLUDED.body,
  visit_month = EXCLUDED.visit_month, public_name = EXCLUDED.public_name, confirm_hash = EXCLUDED.confirm_hash,
  confirm_expires_at = EXCLUDED.confirm_expires_at, manage_hash = EXCLUDED.manage_hash, created_at = now()
  WHERE lst_reviews.status = 'unconfirmed' AND lst_reviews.confirm_expires_at < now()`,
		in.Entry, in.Stars, in.Text, in.Month, in.Name, in.Email, confirmHash, s.ReviewConfirmHours, keyedHash(key, "review-manage", manageTok))
	if err != nil {
		logLine("listings reviews: insert failed")
		return reviewUnavailable()
	}
	if n > 0 {
		m := reviewConfirmMail(in.Email, entry.Name, origin+reviewConfirmBase+confirmTok, origin+reviewManageBase+manageTok, s.ReviewConfirmHours)
		if err := sendMail(m); err != nil {
			logLine("listings reviews: mail failed")
			// Free the address so the reviewer can try again.
			if dbExec(`DELETE FROM lst_reviews WHERE confirm_hash = $1`, confirmHash) != nil {
				logLine("listings reviews: cleanup failed")
			}
			return reviewUnavailable()
		}
	}
	return reviewPage(http.StatusOK, "Check your email", []string{
		"Check your email to confirm your review of " + plainText(entry.Name, false) + ". The link works for " + strconv.Itoa(s.ReviewConfirmHours) + " hours.",
	}, back, "Back to "+plainText(entry.Name, false))
}
