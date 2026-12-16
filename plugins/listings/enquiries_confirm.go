package main

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// serveEnquiryConfirm is POST /admin/enquiries/{id}/confirm: book the
// appointment at the given time and mail the enquirer a confirmation with a
// calendar link. Confirming a booked row again is allowed: new time, new mail,
// new token.
func serveEnquiryConfirm(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !staff(r.User) {
		return forbidden()
	}
	id := r.PathValues["id"]
	n, perr := strconv.ParseInt(id, 10, 64)
	if !enquiryIDRe.MatchString(id) || perr != nil {
		return plain(http.StatusNotFound, "not found")
	}
	var body struct {
		At string `json:"at"`
	}
	if decodeBody(r, &body) != "" {
		return failReply(http.StatusBadRequest, "bad request")
	}
	at, err := time.Parse(time.RFC3339, body.At)
	if err != nil {
		return failReply(http.StatusBadRequest, "time must be a date and time with an offset")
	}
	if at.Before(now().Add(-24*time.Hour)) || at.After(now().Add(366*24*time.Hour)) {
		return failReply(http.StatusBadRequest, "time must be within a year from now")
	}
	// Find the address before the row changes: a search that did not cover the
	// submission must not book the row and mail nobody.
	var pre struct {
		SubmissionID string `json:"submission_id"`
		FormSlug     string `json:"form_slug"`
	}
	switch err := dbJSON(`SELECT jsonb_build_object('submission_id', submission_id, 'form_slug', form_slug) FROM lst_enquiries WHERE id = $1::bigint`, &pre, id); {
	case err == errNoRows:
		return plain(http.StatusNotFound, "not found")
	case err != nil:
		return unavailable()
	}
	to, ok := enquirerAddress(pre.FormSlug, pre.SubmissionID)
	if !ok {
		return failReply(http.StatusServiceUnavailable, "the submission could not be searched in time; nothing was changed, try again")
	}
	var row struct {
		SubmissionID string  `json:"submission_id"`
		FormSlug     string  `json:"form_slug"`
		EntityID     *string `json:"entity_id"`
		Kind         string  `json:"kind"`
	}
	err = dbJSON(`UPDATE lst_enquiries SET status = 'booked', confirmed_at = $2::timestamptz, updated_at = now() WHERE id = $1::bigint
 RETURNING jsonb_build_object('submission_id', submission_id, 'form_slug', form_slug, 'entity_id', entity_id, 'kind', kind)`,
		&row, id, at.UTC().Format(time.RFC3339))
	switch {
	case err == errNoRows:
		return plain(http.StatusNotFound, "not found")
	case err != nil:
		return unavailable()
	}
	s := loadSettings()
	status := confirmMail(s, to, row.EntityID, row.Kind, n, at)
	if err := dbExec(`UPDATE lst_enquiries SET confirm_mail = $2, updated_at = now() WHERE id = $1::bigint`, id, status.mail); err != nil {
		logLine("listings confirm status not saved")
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "confirmed_at": at.UTC().Format(time.RFC3339), "confirm_mail": status.mail, "ics_link": status.link,
	})
}

type confirmResult struct {
	mail string
	link bool
}

// enquirerAddress reads the address from the submission now, for one mail
// only. ok is false when the search did not cover the submission (cap hit,
// deadline or a host error); a submission core no longer keeps is ok with "".
func enquirerAddress(form, submissionID string) (string, bool) {
	found, complete, err := findSubmissions(form, []string{submissionID}, 20, now().Add(5*time.Second))
	if err != nil {
		logLine("listings confirm submission read failed")
		return "", false
	}
	sub, ok := found[submissionID]
	if !ok && !complete {
		return "", false
	}
	return fieldText(sub.Data, fieldEmail, false, maxEmail), true
}

// confirmMail mails the enquirer at to and reports the mail status and whether
// the mail carried a calendar link.
func confirmMail(s settings, to string, entityID *string, kind string, id int64, at time.Time) confirmResult {
	if !validEmail(to) {
		return confirmResult{mail: statusNone}
	}
	var e *entryRef
	if entityID != nil && *entityID != "" {
		var got entryRef
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": *entityID}, &got); err == nil {
			e = &got
		}
	}
	link := ""
	if e != nil {
		if origin := originOf(e.URL); origin != "" {
			if key, err := hmacSecret(); err != nil {
				logLine("listings confirm signing key unavailable")
			} else {
				link = origin + "/p/listings/ics/" + signICS(key, id, now().Add(icsLifetime))
			}
		}
	}
	word := strings.ToLower(s.VisitLabel)
	if kind != "" && kind != kindViewing {
		word = "appointment"
	}
	when := at.Format("Mon 2 Jan, 15:04")
	title := entryTitle(s, e)
	address := cardOf(s, e).Address
	var b strings.Builder
	b.WriteString("Your " + word + " is confirmed.\n\n" + title + "\n" + when + "\n")
	if address != "" {
		b.WriteString(address + "\n")
	}
	if link != "" {
		b.WriteString("\nAdd to calendar: " + link + "\n")
	}
	data := struct{ Label, Title, When, Address, Link string }{word, title, when, address, link}
	m := outMail{
		To:      to,
		Subject: "Your " + word + " is confirmed: " + when,
		Text:    b.String(),
		HTML:    render(confirmTmpl, data),
	}
	err := sendMail(m)
	if err != nil {
		logMailStep("confirm", err)
	}
	return confirmResult{mail: mailCode(err), link: link != ""}
}

var confirmTmpl = template.Must(template.New("confirm").Parse(
	`<p>Your {{.Label}} is confirmed.</p><p><strong>{{.Title}}</strong><br>{{.When}}{{if .Address}}<br>{{.Address}}{{end}}</p>` +
		`{{if .Link}}<p><a href="{{.Link}}">Add to calendar</a></p>{{end}}`))
