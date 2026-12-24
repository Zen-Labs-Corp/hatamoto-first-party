package main

import (
	"fmt"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// $1 response, $2 now, $3 retention months, $4 JSON list of mailRow. The
// response is marked as an unchanged answer only while it is started and has
// no saved step, and the mail is queued only from that update. Returns the
// ids of the queued mail, a JSON list.
const sqlUnchanged = `WITH d AS (
  UPDATE pti_responses SET kind = 'unchanged', status = 'done', submitted_at = $2::timestamptz, draft_until = NULL,
    keep_until = greatest($2::timestamptz, coalesce(appointment_at, $2::timestamptz)) + make_interval(months => $3::int)
  WHERE id = $1::bigint AND status = 'started'
   AND NOT EXISTS (SELECT 1 FROM pti_response_steps WHERE response = $1::bigint) RETURNING id),
m AS (INSERT INTO pti_mail_queue (kind, "to", subject, body)
  SELECT m.kind, m."to", m.subject, m.body
  FROM d, jsonb_to_recordset($4::jsonb) AS m(kind text, "to" text, subject text, body text) RETURNING id)
SELECT coalesce(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM m`

// serveUnchanged is POST /unchanged: the answer to "anything changed?". The
// eligibility is checked again here, whatever the page showed. "No changes"
// finishes the response without a copy of the earlier answers; anything else
// shows the short form again.
func serveUnchanged(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, status := parsePublicForm(r)
	if status != 0 {
		return friendlyPage(status, loadSettings())
	}
	tok := formValue(form, qToken)
	f, err := flowByToken(tok)
	if err != nil {
		return see303(pathIntake, intakeQuery(tok, "", 0, ""))
	}
	at := now()
	switch {
	case f == nil:
		return friendlyPage(http.StatusNotFound, loadSettings())
	case f.Status != "started":
		return see303(pathDone, intakeQuery(tok, "", 0, ""))
	case past(f.DraftUntil, at) || past(f.LinkExpires, at):
		return see303(pathIntake, intakeQuery(tok, "", 0, ""))
	}
	prior, err := priorValid(f, at)
	if err != nil {
		return see303(pathIntake, intakeQuery(tok, "", 0, ""))
	}
	if prior == nil {
		return see303(pathIntake, intakeQuery(tok, "", 1, ""))
	}
	switch formValue(form, pGo) {
	case goSame:
		return markUnchanged(f, tok, at)
	case goChanged:
		// Only a link staff sent may carry earlier answers into the form: a
		// booking link is held by whoever booked, whatever they typed.
		if f.Source == "sent" {
			if err := copyPrior(f, prior, at); err != nil {
				logLine(fmt.Sprintf("prefill failed response=%d code=%s", f.Response, hostCode(err)))
			}
		}
		return see303(pathIntake, intakeQuery(tok, "", 1, ""))
	}
	return see303(pathIntake, intakeQuery(tok, "", 0, ""))
}

// markUnchanged finishes the response as "no changes" and queues the mail of
// a sent form in the same statement, then sends that mail at once.
func markUnchanged(f *flow, tok string, at time.Time) sdk.HTTPResponse {
	p := &publicPost{Flow: f, Tok: tok}
	rows := p.mailRows(map[int]answers{}, nil, loadSettings())
	months := max(f.RetentionMonths, 1)
	var ids []int64
	if err := dbJSON(sqlUnchanged, &ids, f.Response, at.UTC().Format(time.RFC3339), months, rows); err != nil {
		logLine(fmt.Sprintf("unchanged failed response=%d code=%s", f.Response, hostCode(err)))
		return see303(pathIntake, intakeQuery(tok, "", 0, ""))
	}
	logLine(fmt.Sprintf("form unchanged response=%d", f.Response))
	sendNow(ids)
	return see303(pathDone, intakeQuery(tok, "", 0, ""))
}
