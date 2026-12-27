package main

import (
	"bytes"
	"encoding/csv"
	"html"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// The trip sheet (a print page of emergency contacts and medical notes) and the
// people CSV. Both read sealed details, so both check sensitive_roles before
// any database call and log through sqlLoggedPeopleSealed. The CSV of a role
// outside sensitive_roles carries no sealed column and logs nothing.

// maxTripPeople bounds one sheet.
const maxTripPeople = 200

// peopleSelection reads the people the query names: tier=<slug> and
// group=<age group>.
func peopleSelection(r sdk.HTTPRequest, s settings) ([]peopleExportRow, func(peopleExportRow) string, *sdk.HTTPResponse) {
	group, tier := oneLine(first(r.Query["group"])), oneLine(first(r.Query["tier"]))
	if group != "" && !ageGroupNamed(s.ageGroups(), group) {
		res := badRequest("unknown group")
		return nil, nil, &res
	}
	rows, groupOf, ok, err := loadPeopleExport(s, tier, group)
	if err != nil {
		logWarn("admin: people export " + hostCode(err))
		res := unavailable()
		return nil, nil, &res
	}
	if !ok {
		res := failReply(http.StatusRequestEntityTooLarge, "too many people: narrow it by group or tier")
		return nil, nil, &res
	}
	return rows, groupOf, nil
}

func serveTripSheet(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logWarn("admin: people settings " + hostCode(err))
		return unavailable()
	}
	if !mayOpenSensitive(r.User, s) {
		return forbidden()
	}
	rows, groupOf, bad := peopleSelection(r, s)
	if bad != nil {
		return *bad
	}
	if len(rows) > maxTripPeople {
		return failReply(http.StatusRequestEntityTooLarge, "too many people for one sheet: narrow it by group or tier")
	}
	opened := map[int64]openedPerson{}
	if len(rows) > 0 {
		if opened, err = openPeople(personIDs(rows), r.User, "trip_sheet"); err != nil {
			logWarn("admin: trip sheet " + hostCode(err))
			return unavailable()
		}
	}
	sensitive := sensitiveFields(s)
	var b strings.Builder
	esc := html.EscapeString
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="robots" content="noindex"><title>Trip sheet</title><style>` +
		`body{font:14px/1.4 system-ui,sans-serif;margin:1.5rem}table{border-collapse:collapse;width:100%}th,td{border:1px solid #888;padding:.35rem .5rem;text-align:left;vertical-align:top}` +
		`th{background:#eee}h1{font-size:1.2rem}@media print{body{margin:0}a{display:none}}</style></head><body><h1>Trip sheet</h1>`)
	if g := oneLine(first(r.Query["group"])); g != "" {
		b.WriteString(`<p>Group: ` + esc(g) + `</p>`)
	}
	if t := oneLine(first(r.Query["tier"])); t != "" {
		b.WriteString(`<p>Membership: ` + esc(t) + `</p>`)
	}
	b.WriteString(`<table><thead><tr><th>Name</th><th>Age group</th><th>Emergency contact</th><th>Medical notes</th>`)
	for _, f := range sensitive {
		b.WriteString(`<th>` + esc(f.Label) + `</th>`)
	}
	b.WriteString(`<th>Paid by</th></tr></thead><tbody>`)
	for _, row := range rows {
		o := opened[row.ID]
		contact := strings.TrimSpace(o.EmergencyName + " " + o.EmergencyPhone)
		if contact == "" {
			contact = "none on file"
		}
		medical := o.Medical
		if medical == "" {
			medical = "none"
		}
		if o.Unreadable {
			medical = "cannot be opened"
		}
		b.WriteString(`<tr><td>` + esc(row.Name) + `</td><td>` + esc(groupOf(row)) + `</td><td>` + esc(contact) + `</td><td>` + esc(medical) + `</td>`)
		for _, f := range sensitive {
			b.WriteString(`<td>` + esc(o.Answers[f.Key]) + `</td>`)
		}
		b.WriteString(`<td>` + esc(row.PayerName) + `</td></tr>`)
	}
	b.WriteString(`</tbody></table></body></html>`)
	return sdk.HTTPResponse{Status: http.StatusOK, Body: b.String(), Headers: map[string]string{
		"Content-Type":  "text/html; charset=utf-8",
		"Cache-Control": "no-store",
	}}
}

// peopleCSVHead are the columns every role gets.
var peopleCSVHead = []string{"person", "date_of_birth", "age_group", "membership_tier", "payer", "payer_email", "paid", "photo_consent",
	"parental_consent", "conduct_version", "details"}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// servePeopleCSV answers GET /admin/members.csv?view=people (tier, group).
func servePeopleCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logWarn("csv: people settings " + hostCode(err))
		return unavailable()
	}
	rows, groupOf, bad := peopleSelection(r, s)
	if bad != nil {
		return *bad
	}
	withSealed := mayOpenSensitive(r.User, s)
	plain, sensitive := plainFields(s), sensitiveFields(s)
	opened := map[int64]openedPerson{}
	if withSealed && len(rows) > 0 {
		if opened, err = openPeople(personIDs(rows), r.User, "csv"); err != nil {
			logWarn("csv: people " + hostCode(err))
			return unavailable()
		}
	}
	head := append([]string{}, peopleCSVHead...)
	for _, f := range plain {
		head = append(head, f.Key)
	}
	if withSealed {
		head = append(head, "emergency_name", "emergency_phone", "medical_notes")
		for _, f := range sensitive {
			head = append(head, f.Key)
		}
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(head)
	for _, row := range rows {
		dob := ""
		if row.DOB != nil {
			dob = *row.DOB
		}
		rec := []string{csvCell(row.Name), dob, csvCell(groupOf(row)), csvCell(row.TierName), csvCell(row.PayerName), csvCell(row.PayerEmail),
			yesNo(row.Paid), yesNo(row.Photo), yesNo(row.Parental), strconv.Itoa(row.ConductOK), csvCell(strings.Join(peopleDetails(row.adminPersonRow, s.conductVersion()), "; "))}
		for _, f := range plain {
			rec = append(rec, csvCell(row.Answers[f.Key]))
		}
		if withSealed {
			o := opened[row.ID]
			rec = append(rec, csvCell(o.EmergencyName), csvCell(o.EmergencyPhone), csvCell(o.Medical))
			for _, f := range sensitive {
				rec = append(rec, csvCell(o.Answers[f.Key]))
			}
		}
		_ = w.Write(rec)
	}
	w.Flush()
	if buf.Len() > csvMaxBytes {
		return failReply(http.StatusRequestEntityTooLarge, "export too large")
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="people.csv"`,
		"Cache-Control":       "no-store",
	}}
}
