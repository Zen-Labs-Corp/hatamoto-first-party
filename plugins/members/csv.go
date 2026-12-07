package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// membersCSVHead is the header of GET /admin/members.csv. The README lists
// the same columns.
var membersCSVHead = []string{"id", "email", "name", "note", "subscribed_to_emails", "complimentary_plan", "stripe_customer_id",
	"created_at", "deleted_at", "labels", "tiers"}

const (
	csvPage     = 500       // the host caps a result at 1000 rows and 1 MiB
	csvMaxBytes = 900 << 10 // the response output cap is 1 MiB
)

const sqlMembersCSV = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'name', x.name, 'note', x.note, 'status', x.status, ` +
	`'created_at', x.created_at, 'comp_until', x.comp_until, 'lists_on', x.lists_on, 'labels', x.labels) ORDER BY x.id), '[]'::jsonb) ` +
	`FROM (SELECT m.id, m.email, m.name, m.note, m.status, m.created_at, m.comp_until, ` +
	`(SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE ms.member_id = m.id AND g.kind = 'list') AS lists_on, ` +
	`coalesce((SELECT jsonb_agg(g.name ORDER BY g.name) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id ` +
	`WHERE ms.member_id = m.id AND g.kind = 'label'), '[]'::jsonb) AS labels ` +
	`FROM members m WHERE m.id > $1::bigint ORDER BY m.id LIMIT 500) x`

// csvMember is one row of the export query.
type csvMember struct {
	ID        int64      `json:"id"`
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	Note      string     `json:"note"`
	Status    string     `json:"status"`
	Created   time.Time  `json:"created_at"`
	CompUntil *time.Time `json:"comp_until"`
	ListsOn   int        `json:"lists_on"`
	Labels    []string   `json:"labels"`
}

// csvCell neutralises a text cell a spreadsheet would run as a formula: one
// that starts with = + - @ or a tab, carriage return or line feed gets a
// leading quote.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (m csvMember) record(at time.Time) []string {
	comp := m.CompUntil != nil && m.CompUntil.After(at)
	return []string{
		strconv.FormatInt(m.ID, 10), csvCell(m.Email), csvCell(m.Name), csvCell(m.Note),
		strconv.FormatBool(m.Status == "active" && m.ListsOn > 0), strconv.FormatBool(comp), "",
		m.Created.UTC().Format(time.RFC3339), "", csvCell(strings.Join(m.Labels, ",")), "",
	}
}

// serveMembersCSV answers GET /admin/members.csv. The list is read page by
// page by id; a file past csvMaxBytes is refused with 413 because a cut file
// would look complete.
func serveMembersCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(sdk.HTTPRequest) sdk.HTTPResponse {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write(membersCSVHead)
		at := now()
		var after int64
		for {
			var rows []csvMember
			if err := dbJSON(sqlMembersCSV, &rows, after); err != nil {
				logWarn("csv: members " + hostCode(err))
				return unavailable()
			}
			for _, m := range rows {
				_ = w.Write(m.record(at))
				after = m.ID
			}
			w.Flush()
			if buf.Len() > csvMaxBytes {
				return failReply(http.StatusRequestEntityTooLarge, "export too large")
			}
			if len(rows) < csvPage {
				break
			}
		}
		return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
			"Content-Type":        "text/csv; charset=utf-8",
			"Content-Disposition": `attachment; filename="members.csv"`,
			"Cache-Control":       "no-store",
		}}
	})
}
