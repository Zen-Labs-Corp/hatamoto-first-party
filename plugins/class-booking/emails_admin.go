package main

import (
	"net/http"
	"slices"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/emails", serveEmails)
	adminRoute("POST /admin/emails", serveEmailSave)
}

// emailPlaceholders are the words a subject or an intro may use.
var emailPlaceholders = []string{"{name}", "{class}", "{when}", "{studio}", "{minutes}", "{product}"}

// maxIntro is the longest intro an owner saves, in runes.
const maxIntro = 2000

func owner(r sdk.HTTPRequest) bool { return r.User != nil && r.User.Role == "owner" }

// serveEmails is GET /admin/emails: each mail kind with the owner's text (empty
// when none) beside the default. Owner only.
func serveEmails(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	var rows map[string]struct {
		Subject string `json:"subject"`
		Intro   string `json:"intro"`
	}
	if err := dbJSON(templatesSQL, &rows); err != nil {
		logStep("emails", err)
		return unavailable()
	}
	kinds := make([]map[string]any, 0, len(mailKinds))
	for _, k := range mailKinds {
		kinds = append(kinds, map[string]any{
			"kind": k, "subject": rows[k].Subject, "intro": rows[k].Intro,
			"default_subject": mailDefaults[k].Subject, "default_intro": mailDefaults[k].Intro,
		})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "kinds": kinds, "placeholders": emailPlaceholders})
}

type emailRow struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Intro   string `json:"intro"`
}

// textOK reports a valid UTF-8 string of at most max runes without control
// characters (a line break only when newlines is set).
func textOK(s string, max int, newlines bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(newlines && r == '\n') {
			return false
		}
	}
	return true
}

const emailSaveSQL = `INSERT INTO cb_mail_templates (kind, subject, intro) VALUES ($1::text, $2::text, $3::text) ` +
	`ON CONFLICT ON CONSTRAINT cb_mail_templates_pkey DO UPDATE SET subject = EXCLUDED.subject, intro = EXCLUDED.intro, updated_at = now()`

// serveEmailSave is POST /admin/emails: the subject and intro of one kind. Both
// empty goes back to the default. Facts and links are never editable. Owner
// only.
func serveEmailSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	var in emailRow
	if !decodeBody(r, &in) || !slices.Contains(mailKinds, in.Kind) {
		return badRequest()
	}
	if !textOK(in.Subject, maxSubject, false) {
		return failReply(http.StatusBadRequest, "the subject is at most 200 characters on one line")
	}
	if !textOK(in.Intro, maxIntro, true) {
		return failReply(http.StatusBadRequest, "the text is at most 2000 characters")
	}
	var err error
	if in.Subject == "" && in.Intro == "" {
		err = dbExec(`DELETE FROM cb_mail_templates WHERE kind = $1::text`, in.Kind)
	} else {
		err = dbExec(emailSaveSQL, in.Kind, in.Subject, in.Intro)
	}
	if err != nil {
		return writeError(err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
