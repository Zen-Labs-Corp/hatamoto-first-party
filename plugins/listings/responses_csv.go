package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	responsesCSVRows     = 1000
	responsesCSVDeadline = 7 * time.Second
)

var responsesCSVHead = []string{"received_utc", "stage", "name", "email", "phone", "message", "files", "note"}

// responsesCSVSQL lists up to 1000 responses to entry $2, newest first, for the
// holder $1 of an approved submission claim on it; null for anyone else.
const responsesCSVSQL = `SELECT CASE WHEN EXISTS (SELECT 1 FROM lst_claims k WHERE k.entity_id = $2::text AND k.contributor_id = $1::bigint AND k.method = 'submission' AND k.status = 'approved')
 THEN COALESCE((SELECT jsonb_agg(jsonb_build_object('id', q.enquiry_id, 'submission_id', q.submission_id, 'form_slug', q.form_slug, 'stage', q.stage,
   'note', q.note, 'file_field', q.file_field, 'received_at', q.received_at, 'declined', q.declined_at IS NOT NULL) ORDER BY q.received_at DESC, q.enquiry_id DESC)
  FROM (SELECT r.*, n.submission_id, n.form_slug FROM lst_responses r JOIN lst_enquiries n ON n.id = r.enquiry_id
   WHERE r.entity_id = $2::text ORDER BY r.received_at DESC, r.enquiry_id DESC LIMIT 1000) q), '[]'::jsonb)
 ELSE 'null'::jsonb END`

// responsesCSV renders the BOM, the header and one record per response. subs
// holds the submissions by form and id; a response without one is gone (the
// caller reads every form completely) and is left out. Every cell goes through csvCell.
func responsesCSV(rows []responseRow, subs map[string]map[string]submission) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(responsesCSVHead); err != nil {
		return "", err
	}
	for _, r := range rows {
		sub, ok := subs[r.FormSlug][r.SubmissionID]
		if !ok {
			continue
		}
		d := sub.Data
		text := func(key string, max int) string { return csvCell(fieldText(d, key, false, max)) }
		stage := r.Stage
		if stage == "" {
			stage = "new"
		}
		msg := text(fieldMessage, maxMessage)
		if msg == "" {
			msg = text("note", maxMessage)
		}
		var names []string
		for _, f := range fileAnswers(d, maxFileAnswers) {
			names = append(names, plainText(f.Name, false))
		}
		rec := []string{
			utcText(r.ReceivedAt), csvCell(stage), text(fieldName, 120), text(fieldEmail, maxEmail), text(fieldPhone, 60),
			msg, csvCell(capRunes(strings.Join(names, ", "), maxFieldText)), csvCell(r.Note),
		}
		if err := w.Write(rec); err != nil {
			return "", err
		}
	}
	w.Flush()
	return buf.String(), w.Error()
}

// serveResponsesCSV is GET /c/responses.csv?e=<entry>: the responses to one
// entry, only for a session that holds the entry's submission claim. Anything
// else is 404. It changes nothing. Submissions that could not all be read in
// time give 503: a partial file would look complete.
func serveResponsesCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	c := sessionOf(r.Cookies)
	var entry string
	if q := r.Query["e"]; len(q) > 0 {
		entry = q[0]
	}
	if c == nil || !entryIDRe.MatchString(entry) {
		return plain(http.StatusNotFound, "not found")
	}
	var rows *[]responseRow
	if err := dbJSON(responsesCSVSQL, &rows, c.ID, entry); err != nil && err != errNoRows {
		return unavailable()
	}
	if rows == nil {
		return plain(http.StatusNotFound, "not found")
	}
	byForm := map[string][]string{}
	for _, row := range *rows {
		byForm[row.FormSlug] = append(byForm[row.FormSlug], row.SubmissionID)
	}
	deadline := now().Add(responsesCSVDeadline)
	subs := map[string]map[string]submission{}
	for form, ids := range byForm {
		found, complete, err := findSubmissions(form, ids, len(ids)/subPageSize+50, deadline)
		if err != nil || !complete {
			if err != nil {
				logLine("listings responses export submissions read failed")
			}
			return failReply(http.StatusServiceUnavailable, "the submissions could not all be read in time")
		}
		subs[form] = found
	}
	body, err := responsesCSV(*rows, subs)
	if err != nil {
		return unavailable()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="responses-` + now().UTC().Format("2006-01-02") + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}
