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

const (
	// maxCSVBytes keeps the file well under the 1 MiB answer cap of a plugin
	// call, leaving room for the JSON escaping of the body.
	maxCSVBytes = 700 << 10
	maxCSVRows  = 10000
	csvBatch    = 500
	csvBOM      = "\xEF\xBB\xBF"
)

// csvCell neutralises a text cell a spreadsheet would run as a formula: one
// that starts with = + - @ or a tab, carriage return or line feed gets a
// leading quote. Counts are written as they are.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

var customersCSVHead = []string{"Name", "Email", "Phone", "Postcode", "Address", "Requests", "Quotes accepted", "Last activity", "Opted out"}

// customersCSVSQL adds $1: only customers after this id. No notes, messages
// or unmapped answers leave the plugin in the export.
const customersCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', x.id, 'name', x.name, 'email', x.email, 'phone', x.phone, 'postcode', x.postcode, 'address', x.address,
  'requests', x.requests, 'accepted', x.accepted, 'last', x.last, 'opted_out', x.opted_out) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT c.id, c.name, c.email, c.phone, c.postcode,
  (SELECT r2.address FROM requests r2 WHERE r2.customer_id = c.id AND r2.address <> '' ORDER BY r2.id DESC LIMIT 1) AS address,
  count(r.id) AS requests, count(r.id) FILTER (WHERE r.status IN ('accepted','done')) AS accepted,
  max(r.updated_at) AS last, c.opted_out_at IS NOT NULL AS opted_out
  FROM customers c JOIN requests r ON r.customer_id = c.id
  WHERE c.id > $1::bigint
  GROUP BY c.id ORDER BY c.id LIMIT 500) x`

// customersCSV renders the BOM, the header and the rows. It reports false
// when the file would pass maxBytes.
func customersCSV(rows []customerRow, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(customersCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		last := r.Last
		if t, err := time.Parse(time.RFC3339, r.Last); err == nil {
			last = t.UTC().Format("2006-01-02")
		}
		optedOut := ""
		if r.OptedOut {
			optedOut = "yes"
		}
		rec := []string{csvCell(r.Name), csvCell(r.Email), csvCell(r.Phone), csvCell(r.Postcode), csvCell(r.Address),
			strconv.FormatInt(r.Requests, 10), strconv.FormatInt(r.Accepted, 10), last, optedOut}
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

// serveCustomersCSV is GET /admin/exports/customers.csv (owner only), shown
// by the page as a download button. A list that does not fit is refused with
// 413: core passes no custom header, so a cut file would look complete.
func serveCustomersCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var rows []customerRow
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []customerRow
		if err := dbJSON(customersCSVSQL, &batch, after); err != nil {
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	if len(rows) > maxCSVRows {
		return csvTooLarge()
	}
	body, fits, err := customersCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="customers-` + now().UTC().Format("2006-01-02") + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many customers for one file")
}
