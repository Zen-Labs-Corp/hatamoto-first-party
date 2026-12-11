package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

const sqlMailTexts = `SELECT COALESCE(jsonb_object_agg(name, jsonb_build_object('subject', subject, 'intro', intro, 'footer', footer,
  'updated_by', updated_by, 'updated_at', updated_at)), '{}'::jsonb) FROM mail_texts`

const sqlSaveMailText = `INSERT INTO mail_texts (name, subject, intro, footer, updated_by, updated_at) VALUES ($1::text, $2::text, $3::text, $4::text, $5::text, $6::timestamptz)
  ON CONFLICT (name) DO UPDATE SET subject = EXCLUDED.subject, intro = EXCLUDED.intro, footer = EXCLUDED.footer, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`

const sqlResetMailText = `DELETE FROM mail_texts WHERE name = $1::text`

// emailRow is one stored mail_texts row as the list reads it.
type emailRow struct {
	Subject   string `json:"subject"`
	Intro     string `json:"intro"`
	Footer    string `json:"footer"`
	UpdatedBy string `json:"updated_by"`
	UpdatedAt string `json:"updated_at"`
}

// emailEntry is the listed shape of one email; row is nil when the owner has not edited it.
func emailEntry(i mailInfo, row *emailRow) map[string]any {
	e := map[string]any{"name": i.Name, "label": i.Label, "to": i.To,
		"subject": "", "intro": "", "footer": "", "edited_at": nil, "edited_by": ""}
	if row != nil {
		e["subject"], e["intro"], e["footer"] = row.Subject, row.Intro, row.Footer
		e["edited_at"], e["edited_by"] = row.UpdatedAt, row.UpdatedBy
	}
	return e
}

// serveEmails answers GET /admin/emails: the 14 emails of CONTRACT.md § 29 in order, with the owner's texts.
func serveEmails(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	rows := map[string]emailRow{}
	if err := dbJSON(sqlMailTexts, &rows); err != nil {
		return unavailable()
	}
	list := make([]map[string]any, 0, len(mailInfos))
	for _, i := range mailInfos {
		var row *emailRow
		if v, ok := rows[i.Name]; ok {
			row = &v
		}
		list = append(list, emailEntry(i, row))
	}
	return jsonReply(200, map[string]any{
		"ok": true, "owner_email": f.OwnerEmail,
		"placeholders": []string{"{order}", "{name}", "{shop}"},
		"max":          map[string]int{"subject": maxMailSubject, "intro": maxMailBlock, "footer": maxMailBlock},
		"emails":       list,
	})
}

type emailIn struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Intro   string `json:"intro"`
	Footer  string `json:"footer"`
}

// serveEmailsPost answers POST /admin/emails: it saves one email's text. Three empty fields delete the row,
// which is the built-in text again.
func serveEmailsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in emailIn
	if decodeBody(r, &in) != "" {
		return failReply(400, "bad request")
	}
	info, ok := mailInfoOf(in.Name)
	if !ok {
		return failReply(400, "Unknown email.")
	}
	// Validate what was typed (clean would turn a line break in the subject into a space), then clean.
	typed := mailText{Subject: strings.TrimSpace(in.Subject), Intro: in.Intro, Footer: in.Footer}
	if errs := typed.validate(); len(errs) > 0 {
		return jsonReply(400, map[string]any{"ok": false, "error": errs[0], "errors": errs})
	}
	t := typed.clean()
	if t == (mailText{}) {
		if err := dbExec(sqlResetMailText, info.Name); err != nil {
			return unavailable()
		}
		return jsonReply(200, map[string]any{"ok": true, "email": emailEntry(info, nil)})
	}
	by, at := capRunes(r.User.ID, 64), stamp(now())
	if err := dbExec(sqlSaveMailText, info.Name, t.Subject, t.Intro, t.Footer, by, at); err != nil {
		return unavailable()
	}
	row := &emailRow{Subject: t.Subject, Intro: t.Intro, Footer: t.Footer, UpdatedBy: by, UpdatedAt: at}
	return jsonReply(200, map[string]any{"ok": true, "email": emailEntry(info, row)})
}
