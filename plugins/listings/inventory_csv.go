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
// leading quote. Prices and counts are written as they are.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

var inventoryCSVHead = []string{"id", "name", "content_type", "status", "market", "price", "previous_price", "currency",
	"price_changed_at", "listed_at", "days_listed", "updated_at"}

type csvEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	SchemaSlug     string `json:"schema_slug"`
	Status         string `json:"status"`
	Market         string `json:"market"`
	PriceMinor     *int64 `json:"price_minor"`
	PreviousMinor  *int64 `json:"previous_price_minor"`
	Currency       string `json:"currency"`
	PriceChangedAt string `json:"price_changed_at"`
	ListedAt       string `json:"listed_at"`
	DaysListed     int    `json:"days_listed"`
	UpdatedAt      string `json:"updated_at"`
}

// minorText writes a price kept in minor units (x 100) as whole units, with two
// decimals only when there are cents; nil is an empty cell.
func minorText(m *int64) string {
	if m == nil {
		return ""
	}
	if *m%100 == 0 {
		return strconv.FormatInt(*m/100, 10)
	}
	return strconv.FormatInt(*m/100, 10) + "." + string([]byte{byte('0' + *m%100/10), byte('0' + *m%10)})
}

// utcText normalises a timestamp to UTC RFC 3339; text that does not parse is
// kept as it is.
func utcText(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}

// inventoryCSV renders the BOM, the header and the rows. It reports false when
// the file would pass maxBytes.
func inventoryCSV(rows []csvEntry, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(inventoryCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		rec := []string{
			csvCell(r.ID), csvCell(r.Name), csvCell(r.SchemaSlug), csvCell(r.Status), csvCell(r.Market),
			minorText(r.PriceMinor), minorText(r.PreviousMinor), csvCell(r.Currency),
			utcText(r.PriceChangedAt), utcText(r.ListedAt), strconv.Itoa(r.DaysListed), utcText(r.UpdatedAt),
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

// inventoryCSVSQL: $1 pattern, $2 status, $3 market, $4 only entries after this id.
const inventoryCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.entity_id, 'name', x.name, 'schema_slug', x.schema_slug,
  'status', x.status, 'market', x.market, 'price_minor', x.price_minor, 'previous_price_minor', x.previous_price_minor,
  'currency', x.currency, 'price_changed_at', x.price_changed_at, 'listed_at', x.listed_at,
  'days_listed', floor(extract(epoch FROM now() - x.listed_at) / 86400)::int, 'updated_at', x.updated_at) ORDER BY x.entity_id), '[]'::jsonb)
FROM (SELECT * FROM lst_entries WHERE ` + invWhere + ` AND entity_id > $4::text ORDER BY entity_id LIMIT 500) x`

// serveInventoryCSV is GET /admin/inventory.csv, shown by the page as an
// address to copy. A list that does not fit is refused with 413: core passes
// no custom header, so a cut file would look complete.
func serveInventoryCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	f, msg := parseFilter(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var rows []csvEntry
	for len(rows) <= maxCSVRows {
		after := ""
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvEntry
		if err := dbJSON(inventoryCSVSQL, &batch, f.pattern, f.status, f.market, after); err != nil {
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
	body, fits, err := inventoryCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="inventory-` + now().UTC().Format("2006-01-02") + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many entries for one file: narrow the search or the status")
}
