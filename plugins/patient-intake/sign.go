package main

import (
	"fmt"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// serveSign is POST /sign: the last visible step. It saves that step like
// /step does; on submit it checks every visible step, records the consents,
// marks the response done and queues the mail in one statement.
func serveSign(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readPublicPost(r, true)
	if res != nil {
		return *res
	}
	a, res := p.saveAnswers()
	if res != nil {
		return *res
	}
	s := loadSettings()
	guardian := p.guardian(a, s)
	visible := visibleSteps(p.Flow.Def, guardian)
	switch formValue(p.Form, pGo) {
	case goSave:
		return p.back("s")
	case goBack:
		if prev := neighbour(visible, p.Step, -1); prev > 0 {
			return see303(pathIntake, intakeQuery(p.Tok, "", prev, ""))
		}
		return p.back("")
	}
	if len(visible) == 0 || visible[len(visible)-1] != p.Step {
		return p.back("")
	}
	return p.submit(a, s, guardian, visible)
}

// consentRow is one row of pti_consents, as the insert reads it.
type consentRow struct {
	TextKey      string `json:"text_key"`
	Version      int    `json:"version"`
	TypedName    string `json:"typed_name"`
	Signer       string `json:"signer"`
	GuardianName string `json:"guardian_name"`
	Marketing    bool   `json:"marketing"`
}

// mailRow is one row of pti_mail_queue, as the insert reads it.
type mailRow struct {
	Kind    string `json:"kind"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// $1 response, $2 person, $3 JSON list of consentRow. A consent already
// recorded for the response stays as it was.
const sqlInsertConsents = `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, guardian_name, marketing)
SELECT $1::bigint, $2::bigint, c.text_key, c.version, c.typed_name, c.signer, c.guardian_name, c.marketing
FROM jsonb_to_recordset($3::jsonb) AS c(text_key text, version int, typed_name text, signer text, guardian_name text, marketing boolean)
ON CONFLICT (response, text_key) DO NOTHING`

// $1 response, $2 now, $3 flags, $4 retention months, $5 JSON list of mailRow.
// The response is marked done only while it is started, and the mail is
// queued only from that update: a second submit queues nothing. Returns the
// ids of the queued mail, a JSON list.
const sqlSubmit = `WITH d AS (
  UPDATE pti_responses SET status = 'done', submitted_at = $2::timestamptz, flags = $3::int, draft_until = NULL,
    keep_until = greatest($2::timestamptz, coalesce(appointment_at, $2::timestamptz)) + make_interval(months => $4::int)
  WHERE id = $1::bigint AND status = 'started' RETURNING id),
m AS (INSERT INTO pti_mail_queue (kind, "to", subject, body)
  SELECT m.kind, m."to", m.subject, m.body
  FROM d, jsonb_to_recordset($5::jsonb) AS m(kind text, "to" text, subject text, body text) RETURNING id)
SELECT coalesce(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM m`

// submit sends the form: it opens every visible step, checks them, records
// the consents and marks the response done. a holds the answers of the step
// just posted (p.Step, the last visible one).
func (p *publicPost) submit(a answers, s settings, guardian bool, visible []int) sdk.HTTPResponse {
	f := p.Flow
	all := map[int]answers{}
	for _, n := range visible {
		if n == p.Step {
			all[n] = a
			continue
		}
		sealed, ok := f.Saved[n]
		if !ok {
			all[n] = answers{}
			continue
		}
		plain, opened := openValue(responseStepContext(f.Response, n), sealed)
		got, err := unmarshalAnswers([]byte(plain))
		if !opened || err != nil {
			logLine(fmt.Sprintf("step open failed response=%d step=%d", f.Response, n))
			return p.back("")
		}
		all[n] = got
	}
	for _, n := range visible {
		if len(validateStep(f.Def.Steps[n-1], all[n], guardian)) > 0 {
			return see303(pathIntake, intakeQuery(p.Tok, "", n, "e"))
		}
	}
	signature := signatureOf(f.Def.Steps[p.Step-1], a)
	if signature == "" {
		signature = strings.TrimSpace(p.Form.Get(pSign))
	}
	if signature == "" || !plainText(signature, 200) {
		return p.back("e")
	}

	if rows := consentRows(f.Def, visible, all, signature, guardian); len(rows) > 0 {
		if err := dbExec(sqlInsertConsents, f.Response, f.Person, rows); err != nil {
			logLine(fmt.Sprintf("consents failed response=%d code=%s", f.Response, hostCode(err)))
			return p.back("")
		}
	}
	at := now()
	months := max(f.RetentionMonths, 1)
	var ids []int64
	if err := dbJSON(sqlSubmit, &ids, f.Response, at.UTC().Format(time.RFC3339), flagsOf(f.Def, all), months, p.mailRows(all, visible, s)); err != nil {
		logLine(fmt.Sprintf("submit failed response=%d code=%s", f.Response, hostCode(err)))
		return p.back("")
	}
	logLine(fmt.Sprintf("form sent response=%d", f.Response))
	sendNow(ids)
	return see303(pathDone, intakeQuery(p.Tok, "", 0, ""))
}

// signatureOf is the typed name of the signature field of a step, "".
func signatureOf(st formStep, a answers) string {
	for _, fd := range st.Fields {
		if fd.Type == typeSignature {
			return first(a[fd.Key])
		}
	}
	return ""
}

// consentRows lists one row per consent field of the visible steps, at the
// text version pinned when the form went live. The optional news consent is
// always recorded, with marketing set only when it was ticked.
func consentRows(d definition, visible []int, all map[int]answers, signature string, guardian bool) []consentRow {
	var rows []consentRow
	for _, n := range visible {
		for _, fd := range d.Steps[n-1].Fields {
			if fd.Type != typeConsent || fd.TextVersion < 1 {
				continue
			}
			ticked := first(all[n][fd.Key]) == "yes"
			if !ticked && fd.Text != consentNews {
				continue
			}
			row := consentRow{TextKey: fd.Text, Version: fd.TextVersion, TypedName: signature, Signer: "self", Marketing: ticked && fd.Text == consentNews}
			if guardian {
				row.Signer, row.GuardianName = "guardian", signature
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// mailRows composes the mail of a submit: the receipt when an email address
// is known, the staff notice when notify_email is set (else one log line).
func (p *publicPost) mailRows(all map[int]answers, visible []int, s settings) []mailRow {
	f := p.Flow
	rows := []mailRow{}
	email := f.PersonEmail
	for _, n := range visible {
		if email != "" {
			break
		}
		email, _ = personFromAnswers(f.Def.Steps[n-1], all[n])
	}
	if emailShapeRe.MatchString(email) {
		subject, body := receiptMail(siteTitle(), s.ContactPhone)
		rows = append(rows, mailRow{Kind: "receipt", To: email, Subject: subject, Body: body})
	}
	if s.NotifyEmail == "" {
		logLine(fmt.Sprintf("staff notice skipped response=%d", f.Response))
		return rows
	}
	subject, body := staffNotice(f.PersonName, f.AppointmentAt, siteLocation())
	return append(rows, mailRow{Kind: "staff_notice", To: s.NotifyEmail, Subject: subject, Body: body})
}
