package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// csvBase adds the per-criterion means to the list statement's CTE ($1 criteria).
const csvBase = aggSQL + `, cm AS (
  SELECT proposal_id, jsonb_object_agg(criterion, m) AS means FROM (
    SELECT proposal_id, criterion, avg(score)::float8 AS m FROM scores
    WHERE criterion = ANY(ARRAY(SELECT jsonb_array_elements_text($1::jsonb))) GROUP BY proposal_id, criterion) t
  GROUP BY proposal_id)
`

// csvSQLAnon reads no speaker column: there is no join at all.
const csvSQLAnon = csvBase + `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT a.id, a.title, a.format, a.level, a.track, a.status, a.mean, a.reviews, COALESCE(cm.means, '{}'::jsonb) AS means
  FROM agg a LEFT JOIN cm ON cm.proposal_id = a.id ORDER BY a.id LIMIT 1000) t`

// csvSQLNamed adds the speaker columns; it runs only with anonymous review off.
const csvSQLNamed = csvBase + `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT a.id, a.title, a.format, a.level, a.track, a.status, a.mean, a.reviews, COALESCE(cm.means, '{}'::jsonb) AS means,
    COALESCE(s.name, '') AS name, COALESCE(s.email, '') AS email, COALESCE(s.bio, '') AS bio, COALESCE(s.links, '[]'::jsonb) AS links
  FROM agg a LEFT JOIN cm ON cm.proposal_id = a.id LEFT JOIN speakers_map s ON s.id = a.speaker_id
  ORDER BY a.id LIMIT 1000) t`

type csvRow struct {
	listRow
	Means map[string]float64 `json:"means"`
	Email string             `json:"email"`
	Bio   string             `json:"bio"`
	Links []string           `json:"links"`
}

// csvCell neutralises a spreadsheet formula by quoting a leading = + - @ tab or CR.
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func csvScore(m *float64) string {
	if m == nil {
		return ""
	}
	return strconv.FormatFloat(*m, 'f', 2, 64)
}

// serveProposalsCSV exports the proposals with mean scores and status. Speaker
// columns exist only while anonymous review is off; a reveal never adds them.
func serveProposalsCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return plain(http.StatusForbidden, "forbidden")
	}
	s := loadSettings()
	sql := csvSQLNamed
	if s.Anonymous {
		sql = csvSQLAnon
	}
	var rows []csvRow
	if dbJSON(sql, &rows, criteriaJSON(s)) != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	head := []string{"id", "title", "format", "level", "track", "status", "mean", "reviews"}
	for _, c := range s.Criteria {
		head = append(head, c+" mean")
	}
	if !s.Anonymous {
		head = append(head, "name", "email", "bio", "links")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	write := func(cells []string) {
		for i := range cells {
			cells[i] = csvCell(cells[i])
		}
		_ = w.Write(cells)
	}
	write(head)
	for _, row := range rows {
		cells := []string{strconv.FormatInt(row.ID, 10), row.Title, row.Format, row.Level, row.Track, row.Status,
			csvScore(row.Mean), strconv.Itoa(row.Reviews)}
		for _, c := range s.Criteria {
			var m *float64
			if v, ok := row.Means[c]; ok {
				m = &v
			}
			cells = append(cells, csvScore(m))
		}
		if !s.Anonymous {
			cells = append(cells, row.Name, row.Email, row.Bio, strings.Join(row.Links, " "))
		}
		write(cells)
	}
	w.Flush()
	return sdk.HTTPResponse{
		Status: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":        "text/csv; charset=utf-8",
			"Content-Disposition": `attachment; filename="proposals.csv"`,
			"Cache-Control":       "no-store",
		},
		Body: buf.String(),
	}
}
