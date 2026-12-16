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

func init() {
	adminRoute("GET /admin/exports/bookings.csv", serveDeskCSV)
}

const (
	deskCSVBOM      = "\xEF\xBB\xBF"
	deskCSVBatch    = 500
	deskCSVMaxRows  = 10000
	deskCSVMaxBytes = 700 << 10 // under the 1 MiB answer cap of a plugin route
	deskCSVMaxDays  = 366
	deskCSVDefault  = 30
)

// deskCSVHead is the header row, and the only columns the export has.
var deskCSVHead = []string{"reference", "date", "time", "service", "area", "tables", "covers", "status", "source",
	"name", "email", "phone", "occasion", "marketing_opt_in", "opt_in_date", "opt_in_wording", "created"}

// deskCSVSQL ($1 first instant, $2 end instant, $3 rows after this id, $4 the
// time zone) reads one batch. It selects no sealed or hashed column and no
// payment id: dietary and staff notes, tokens and card ids stay out of the
// file. Held and expired bookings are not exported.
const deskCSVSQL = `SELECT COALESCE(jsonb_agg(x ORDER BY x.id), '[]'::jsonb) FROM (
  SELECT b.id, COALESCE(b.ref, '') AS ref,
    to_char(b.starts_at AT TIME ZONE $4::text, 'YYYY-MM-DD') AS date, to_char(b.starts_at AT TIME ZONE $4::text, 'HH24:MI') AS time,
    b.service_name AS service, b.area_name AS area,
    COALESCE((SELECT string_agg(t.label, '+' ORDER BY t.label) FROM tb_tables t WHERE t.id = ANY (b.table_ids)), '') AS tables,
    b.party AS covers, b.status, b.source,
    CASE WHEN b.anonymised_at IS NULL THEN COALESCE(b.name, '') ELSE '' END AS name,
    CASE WHEN b.anonymised_at IS NULL THEN COALESCE(b.email, '') ELSE '' END AS email,
    CASE WHEN b.anonymised_at IS NULL THEN COALESCE(b.phone, '') ELSE '' END AS phone,
    CASE WHEN b.anonymised_at IS NULL THEN b.occasion ELSE '' END AS occasion,
    COALESCE(g.news_opt_in, false) AS opt_in,
    CASE WHEN g.news_opt_in THEN COALESCE(to_char(g.news_consent_at AT TIME ZONE $4::text, 'YYYY-MM-DD'), '') ELSE '' END AS opt_in_date,
    CASE WHEN g.news_opt_in THEN COALESCE(g.news_consent_text, '') ELSE '' END AS opt_in_wording,
    to_char(b.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') AS created
  FROM tb_bookings b LEFT JOIN tb_guests g ON g.id = b.guest_id
  WHERE b.status NOT IN ('held', 'expired') AND b.starts_at >= $1::timestamptz AND b.starts_at < $2::timestamptz AND b.id > $3::bigint
  ORDER BY b.id LIMIT 500) x`

type deskCSVRow struct {
	ID           int64  `json:"id"`
	Ref          string `json:"ref"`
	Date         string `json:"date"`
	Time         string `json:"time"`
	Service      string `json:"service"`
	Area         string `json:"area"`
	Tables       string `json:"tables"`
	Covers       int    `json:"covers"`
	Status       string `json:"status"`
	Source       string `json:"source"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Occasion     string `json:"occasion"`
	OptIn        bool   `json:"opt_in"`
	OptInDate    string `json:"opt_in_date"`
	OptInWording string `json:"opt_in_wording"`
	Created      string `json:"created"`
}

// deskCSVCell is csvCell plus a leading line feed, which some spreadsheets also
// read as the start of a formula.
func deskCSVCell(s string) string {
	if strings.HasPrefix(s, "\n") {
		return "'" + s
	}
	return csvCell(s)
}

// deskCSV renders the BOM, the header and the rows. It reports false when the
// file would pass maxBytes.
func deskCSV(rows []deskCSVRow, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(deskCSVBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(deskCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		optIn := "no"
		if r.OptIn {
			optIn = "yes"
		}
		rec := []string{deskCSVCell(r.Ref), r.Date, r.Time, deskCSVCell(r.Service), deskCSVCell(r.Area), deskCSVCell(r.Tables),
			strconv.Itoa(r.Covers), deskCSVCell(r.Status), deskCSVCell(r.Source), deskCSVCell(r.Name), deskCSVCell(r.Email), deskCSVCell(r.Phone),
			deskCSVCell(r.Occasion), optIn, r.OptInDate, deskCSVCell(r.OptInWording), r.Created}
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

// serveDeskCSV is GET /admin/exports/bookings.csv?from=&to= (owner only; the
// manifest names no role for it, so the check is here). The dates are local
// days, by default the last 30. A file that does not fit is refused with 413:
// a cut file would look complete.
func serveDeskCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("desk_csv", err)
		return unavailable()
	}
	to := today(s.Loc)
	from := to.addDays(1 - deskCSVDefault)
	if v := r.Query["to"]; len(v) > 0 {
		d, ok := parseDate(v[0])
		if !ok {
			return badRequest()
		}
		to = d
		from = to.addDays(1 - deskCSVDefault)
	}
	if v := r.Query["from"]; len(v) > 0 {
		d, ok := parseDate(v[0])
		if !ok {
			return badRequest()
		}
		from = d
	}
	if from.key() > to.key() || civilDays(from, to) > deskCSVMaxDays {
		return badRequest()
	}
	start := time.Date(from.Y, from.M, from.D, 0, 0, 0, 0, s.Loc)
	next := to.addDays(1)
	end := time.Date(next.Y, next.M, next.D, 0, 0, 0, 0, s.Loc)
	var rows []deskCSVRow
	for len(rows) <= deskCSVMaxRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []deskCSVRow
		if err := dbJSON(deskCSVSQL, &batch, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339), after, s.Loc.String()); err != nil {
			logStep("desk_csv", err)
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < deskCSVBatch {
			break
		}
	}
	if len(rows) > deskCSVMaxRows {
		return failReply(http.StatusRequestEntityTooLarge, "too large")
	}
	body, fits, err := deskCSV(rows, deskCSVMaxBytes)
	switch {
	case err != nil:
		logStep("desk_csv", err)
		return unavailable()
	case !fits:
		return failReply(http.StatusRequestEntityTooLarge, "too large")
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="bookings.csv"`,
		"Cache-Control":       "no-store",
	}}
}

// civilDays is the number of days from a to b, both included.
func civilDays(a, b civilDate) int {
	ta := time.Date(a.Y, a.M, a.D, 0, 0, 0, 0, time.UTC)
	tb := time.Date(b.Y, b.M, b.D, 0, 0, 0, 0, time.UTC)
	return int(tb.Sub(ta).Hours()/24) + 1
}
