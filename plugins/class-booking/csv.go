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

func init() { adminRoute("GET /admin/exports/customers.csv", serveCustomersCSV) }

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
// leading quote (a phone number's leading + is exported as '+34...).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

var csvHeader = []string{"Name", "Email", "Phone", "Created", "Last visit", "Credits", "Membership"}

// customersCSVSQL is one batch of customers after the id $1, at most $2, in id
// order. Anonymised customers are not exported.
const customersCSVSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.id), '[]'::jsonb) FROM (
 SELECT c.id, c.name, c.email, c.phone, c.created_at, ` + lastVisitExpr + ` AS last_visit, ` + creditsLeftExpr + ` AS credits, ` + membershipExpr + ` AS membership
 FROM cb_customers c WHERE c.anonymised_at IS NULL AND c.id > $1::bigint ORDER BY c.id LIMIT $2::int) x`

// csvCustomer is one exported customer.
type csvCustomer struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Email      string         `json:"email"`
	Phone      *string        `json:"phone"`
	Created    time.Time      `json:"created_at"`
	LastVisit  *time.Time     `json:"last_visit"`
	Credits    int64          `json:"credits"`
	Membership map[string]any `json:"membership"`
}

// customersCSV renders the BOM, the header and the rows, dates as local days.
// It reports false when the file would pass maxBytes.
func customersCSV(rows []csvCustomer, loc *time.Location, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(csvHeader); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		phone, visit, member := "", "", ""
		if r.Phone != nil {
			phone = *r.Phone
		}
		if r.LastVisit != nil {
			visit = r.LastVisit.In(loc).Format(dayLayout)
		}
		if p, ok := r.Membership["product"].(string); ok {
			member = p
			if r.Membership["status"] == "past_due" {
				member += " (past due)"
			}
		}
		rec := []string{csvCell(r.Name), csvCell(r.Email), csvCell(phone), r.Created.In(loc).Format(dayLayout), visit,
			strconv.FormatInt(r.Credits, 10), csvCell(member)}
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

// serveCustomersCSV is GET /admin/exports/customers.csv (owner only), shown by
// the page as a copyable link. A list that does not fit is refused with 413:
// core passes no custom header, so a cut file would look complete.
func serveCustomersCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("customers csv settings", err)
		return unavailable()
	}
	var rows []csvCustomer
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvCustomer
		if err := dbJSON(customersCSVSQL, &batch, after, csvBatch); err != nil {
			logStep("customers csv", err)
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
	body, fits, err := customersCSV(rows, s.Loc, maxCSVBytes)
	switch {
	case err != nil:
		logStep("customers csv", err)
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="customers.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "Too many customers for one file.")
}
