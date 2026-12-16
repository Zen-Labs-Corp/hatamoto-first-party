package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

var enquiriesCSVHead = []string{"received_at", "entry_id", "entry", "kind", "status", "confirmed_at", "routed", "staff_mail",
	"reply_mail", "confirm_mail", "submission_id", "name", "email", "phone", "preferred_times", "position", "message"}

// csvEnquiry is one enquiry row as the export query returns it.
type csvEnquiry struct {
	ID           int64   `json:"id"`
	SubmissionID string  `json:"submission_id"`
	FormSlug     string  `json:"form_slug"`
	EntityID     *string `json:"entity_id"`
	Entry        *string `json:"entry"`
	Kind         string  `json:"kind"`
	Status       string  `json:"status"`
	ConfirmedAt  string  `json:"confirmed_at"`
	Routed       string  `json:"routed"`
	StaffMail    string  `json:"staff_mail"`
	ReplyMail    string  `json:"reply_mail"`
	ConfirmMail  string  `json:"confirm_mail"`
	CreatedAt    string  `json:"created_at"`
}

// enquiriesCSVListSQL: $1 status, $2 entry id, $3 only rows with a smaller id
// (0 = from the newest), and $4 kind when where is enquiryKindWhere.
func enquiriesCSVListSQL(where string) string {
	return `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'submission_id', x.submission_id, 'form_slug', x.form_slug,
  'entity_id', x.entity_id, 'entry', x.entry, 'kind', x.kind, 'status', x.status, 'confirmed_at', x.confirmed_at, 'routed', x.routed,
  'staff_mail', x.staff_mail, 'reply_mail', x.reply_mail, 'confirm_mail', x.confirm_mail, 'created_at', x.created_at) ORDER BY x.id DESC), '[]'::jsonb)
FROM (SELECT e.*, li.name AS entry FROM lst_enquiries e LEFT JOIN lst_entries li ON li.entity_id = e.entity_id
      WHERE ` + where + ` AND ($3::bigint = 0 OR e.id < $3::bigint) ORDER BY e.id DESC LIMIT 500) x`
}

var (
	enquiriesCSVSQL     = enquiriesCSVListSQL(enquiryWhere)
	enquiriesCSVKindSQL = enquiriesCSVListSQL(enquiryKindWhere)
)

func deref0(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// enquiriesCSV renders the BOM, the header and the rows. subs holds the
// submissions by form and id. It reports false when the file would pass
// maxBytes.
func enquiriesCSV(rows []csvEnquiry, subs map[string]map[string]submission, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(enquiriesCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		d := subs[r.FormSlug][r.SubmissionID].Data
		text := func(key string, max int) string { return csvCell(fieldText(d, key, false, max)) }
		conf := ""
		if r.ConfirmedAt != "" {
			conf = utcText(r.ConfirmedAt)
		}
		rec := []string{
			utcText(r.CreatedAt), csvCell(deref0(r.EntityID)), csvCell(deref0(r.Entry)), csvCell(r.Kind), csvCell(r.Status), conf,
			csvCell(r.Routed), csvCell(r.StaffMail), csvCell(r.ReplyMail), csvCell(r.ConfirmMail), csvCell(r.SubmissionID),
			text(fieldName, 120), text(fieldEmail, maxEmail), text(fieldPhone, 60), text(fieldTimes, maxFieldText),
			text(fieldPosition, maxFieldText), text(fieldMessage, maxMessage),
		}
		if err := w.Write(rec); err != nil {
			return "", false, err
		}
		w.Flush()
		if buf.Len() > maxBytes {
			return "", false, w.Error()
		}
	}
	w.Flush()
	return buf.String(), true, w.Error()
}

// serveEnquiriesCSV is GET /admin/enquiries.csv, owner only. A list that does
// not fit is refused with 413, and submissions that could not all be read in
// time with 503: a partial file would look complete.
func serveEnquiriesCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil || r.User.Role != "owner" {
		return forbidden()
	}
	f, msg := parseEnquiryFilter(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	start := now()
	var rows []csvEnquiry
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvEnquiry
		sql, args := enquiriesCSVSQL, []any{f.status, f.entry, after}
		if f.kind != "" {
			sql, args = enquiriesCSVKindSQL, append(args, f.kind)
		}
		if err := dbJSON(sql, &batch, args...); err != nil {
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	if len(rows) > maxCSVRows {
		return enquiriesCSVTooLarge()
	}
	byForm := map[string][]string{}
	for _, row := range rows {
		byForm[row.FormSlug] = append(byForm[row.FormSlug], row.SubmissionID)
	}
	deadline := start.Add(7 * time.Second)
	subs := map[string]map[string]submission{}
	for form, ids := range byForm {
		found, complete, err := findSubmissions(form, ids, len(ids)/subPageSize+50, deadline)
		if err != nil || !complete {
			if err != nil {
				logLine("listings export submissions read failed")
			}
			return failReply(http.StatusServiceUnavailable, "the submissions could not all be read in time: narrow the filter")
		}
		subs[form] = found
	}
	body, fits, err := enquiriesCSV(rows, subs, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return enquiriesCSVTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="enquiries-` + now().UTC().Format("2006-01-02") + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func enquiriesCSVTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many enquiries for one file: narrow the filter")
}
