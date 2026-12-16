package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// reportReasons are the reasons the report form offers.
var reportReasons = []string{"fake", "conflict", "offensive", "personal_data", "illegal", "other"}

const maxReportDetails = 1000

// reportInput is one report form, normalised.
type reportInput struct {
	Review  int64
	Target  string
	Reason  string
	Details string
	Email   string // lower case, public path only
}

// readReportForm parses review, target, reason and details. ok is false for a
// value outside the form's own choices or a details text that is too long.
func readReportForm(form url.Values) (in reportInput, ok bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(form.Get("review")), 10, 64)
	in = reportInput{
		Review:  id,
		Target:  form.Get("target"),
		Reason:  form.Get("reason"),
		Details: plainText(form.Get("details"), true),
		Email:   strings.ToLower(strings.TrimSpace(form.Get("email"))),
	}
	ok = err == nil && id > 0 && (in.Target == "review" || in.Target == "reply") &&
		slices.Contains(reportReasons, in.Reason) && utf8.RuneCountInString(in.Details) <= maxReportDetails
	return in, ok
}

// reportedReview is the published review a report is about.
type reportedReview struct {
	Entity string `json:"entity_id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
}

// loadReported reads the review when it is published and, for a report about
// the reply, has one. found is false otherwise.
func loadReported(in reportInput) (rv reportedReview, found bool, err error) {
	err = dbJSON(`SELECT jsonb_build_object('entity_id', x.entity_id, 'name', COALESCE(e.name, ''), 'path', COALESCE(e.path, ''))
FROM lst_reviews x LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
WHERE x.id = $1::bigint AND x.status = 'published' AND ($2::text = 'review' OR EXISTS (SELECT 1 FROM lst_review_replies p WHERE p.review_id = x.id))`, &rv, in.Review, in.Target)
	if err == errNoRows {
		return rv, false, nil
	}
	return rv, err == nil, err
}

// managerOf returns the signed-in contributor with the signed back field when
// the form carries a valid back field, a live session, a matching CSRF field
// and an approved claim on the entry. Anything less is the public path.
func managerOf(r sdk.HTTPRequest, key []byte, form url.Values, entity string) (*contributor, back, bool) {
	b, ok := readBack(key, form.Get("b"))
	if !ok {
		return nil, back{}, false
	}
	c := sessionOf(r.Cookies)
	if c == nil || !csrfOK(key, c.SidHash, form.Get("c")) {
		return nil, back{}, false
	}
	var held bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1 AND contributor_id = $2::bigint AND status = 'approved'))`, &held, entity, c.ID)
	if err != nil || !held {
		return nil, back{}, false
	}
	return c, b, true
}

// serveReport is POST /r/report: a visitor, or a manager of the entry, reports
// a published review or its reply. A report never changes the review: only the
// site owner decides. A repeat of an open report answers like success and
// sends nothing.
func serveReport(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	in, ok := readReportForm(form)
	if !ok {
		return reviewPage(http.StatusBadRequest, "Check your report", []string{"Choose a reason and keep the details short."}, "", "")
	}
	key, err := hmacSecret()
	if err != nil {
		return reviewUnavailable()
	}
	rv, found, err := loadReported(in)
	switch {
	case err != nil:
		return reviewUnavailable()
	case !found:
		return reviewPage(http.StatusNotFound, "Not found", []string{"This review is not available."}, "", "")
	}
	name := plainText(rv.Name, false)
	backHref, backText := sitePath(rv.Path), "Back to "+name
	mgr, b, manager := managerOf(r, key, form, rv.Entity)
	if manager {
		in.Email = strings.ToLower(mgr.Email)
	} else {
		if !sameSite(r, entryOrigin(rv.Entity)) {
			return reviewPage(http.StatusForbidden, "Not allowed", []string{"This form can only be sent from this site."}, "", "")
		}
		if !reviewEmailOK(in.Email) {
			return reviewPage(http.StatusBadRequest, "Check your report", []string{reviewErrorWords["email"]}, backHref, backText)
		}
	}
	under, err := reportLimits(key, r, in.Email)
	switch {
	case err != nil:
		return reviewUnavailable()
	case !under && manager:
		return msgBack(key, b, "limit")
	case !under:
		return reviewPage(http.StatusTooManyRequests, "Too many reports", []string{"Too many reports today. Try again tomorrow."}, backHref, backText)
	}
	n, err := dbExecN(`INSERT INTO lst_review_reports (review_id, target, reporter_email, from_manager, reason, details)
 VALUES ($1::bigint, $2, $3, $4::boolean, $5, $6)
 ON CONFLICT (review_id, target, lower(reporter_email)) WHERE status IN ('open', 'asked') DO NOTHING`,
		in.Review, in.Target, in.Email, manager, in.Reason, in.Details)
	if err != nil {
		logLine("listings reviews: report insert failed")
		return reviewUnavailable()
	}
	if n > 0 {
		sendReportMails(loadSettings(), in.Email, rv.Name)
	}
	if manager {
		return msgBack(key, b, "report_sent")
	}
	return reviewPage(http.StatusOK, "Report received", []string{"Thanks. We received your report."}, backHref, backText)
}

// sendReportMails acknowledges the reporter and tells the site owner. A mail
// failure is logged by step and never fails the report.
func sendReportMails(s settings, reporter, entryName string) {
	if err := sendMail(reportAckMail(reporter, entryName)); err != nil {
		logLine("listings reviews: report ack mail failed")
	}
	if s.OwnerEmail != "" {
		if err := sendMail(ownerReportMail(s.OwnerEmail)); err != nil {
			logLine("listings reviews: owner mail failed")
		}
	}
}
