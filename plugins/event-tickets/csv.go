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
)

// csvCell neutralises a cell a spreadsheet would run as a formula: one that
// starts with = + - @ or a tab or carriage return gets a leading quote.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// csvRow is one ticket as the export reads it.
type csvRow struct {
	AttendeeID int64             `json:"attendee_id"`
	OrderID    int64             `json:"order_id"`
	TicketType string            `json:"ticket_type"`
	Name       string            `json:"name"`
	Email      string            `json:"email"`
	Status     string            `json:"status"`
	BookedAt   time.Time         `json:"booked_at"`
	Code       string            `json:"code"`
	Seat       string            `json:"seat"`
	SlotStarts *time.Time        `json:"slot_starts"`
	SlotTZ     string            `json:"slot_tz"`
	Answers    map[string]string `json:"answers"`

	// The invoice details of the order, empty when none were given.
	Company        string `json:"company"`
	CompanyAddress string `json:"company_address"`
	TaxID          string `json:"tax_id"`
}

// timeCell is the booked time in its own zone, empty for a plain event.
func (r csvRow) timeCell() string {
	if r.SlotStarts == nil {
		return ""
	}
	return r.SlotStarts.In(zoneOrUTC(r.SlotTZ)).Format("2006-01-02 15:04")
}

// attendeesCSV renders the header and rows, one column per custom field. It
// stops before the output would pass maxBytes and reports how many rows it
// wrote. Every text cell, field labels included, goes through csvCell.
func attendeesCSV(fields []field, rows []csvRow, maxBytes int) (string, int, error) {
	head := []string{"attendee_id", "order_id", "ticket_type", "name", "email", "status", "booked_at", "ticket_code", "seat", "time", "company", "company_address", "tax_id"}
	for _, f := range fields {
		head = append(head, csvCell(f.Label))
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(head); err != nil {
		return "", 0, err
	}
	for i, r := range rows {
		rec := []string{
			strconv.FormatInt(r.AttendeeID, 10), strconv.FormatInt(r.OrderID, 10), csvCell(r.TicketType), csvCell(r.Name), csvCell(r.Email),
			r.Status, r.BookedAt.UTC().Format(time.RFC3339), r.Code, csvCell(r.Seat), r.timeCell(),
			csvCell(r.Company), csvCell(r.CompanyAddress), csvCell(r.TaxID),
		}
		for _, f := range fields {
			rec = append(rec, csvCell(r.Answers[f.Key]))
		}
		w.Flush()
		before := buf.Len()
		if err := w.Write(rec); err != nil {
			return "", 0, err
		}
		w.Flush()
		if buf.Len() > maxBytes {
			buf.Truncate(before)
			return buf.String(), i, w.Error()
		}
	}
	w.Flush()
	return buf.String(), len(rows), w.Error()
}

// csvBatchRows reads the next rows after the given attendee id.
func csvBatchRows(eventID string, after, slot int64) ([]csvRow, error) {
	var rows []csvRow
	err := dbJSON(`SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.attendee_id), '[]'::jsonb) FROM (
SELECT a.id AS attendee_id, a.order_id, t.name AS ticket_type,
  CASE WHEN o.anonymised_at IS NULL THEN o.name ELSE '(removed)' END AS name, o.email, a.status,
  a.created_at AS booked_at, a.code, coalesce(a.seat_label, '') AS seat, o.answers,
  sl.starts_at AS slot_starts, coalesce(sc.time_zone, '') AS slot_tz,
  coalesce(o.company, '') AS company, coalesce(o.company_address, '') AS company_address, coalesce(o.tax_id, '') AS tax_id
FROM attendees a JOIN orders o ON o.id = a.order_id JOIN ticket_types t ON t.id = a.type_id
LEFT JOIN slots sl ON sl.id = a.slot_id
LEFT JOIN schedules sc ON sc.id = coalesce(sl.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = sl.entity_id))
WHERE a.event_id = $1 AND a.id > $2 AND ($4::bigint = 0 OR a.slot_id = $4) ORDER BY a.id LIMIT $3) x`, &rows, eventID, after, csvBatch, slot)
	return rows, err
}

// serveAttendeesCSV answers GET /admin/events/{id}/attendees.csv as a
// download: up to maxCSVRows tickets and about maxCSVBytes bytes. An event
// that does not fit is refused with 413 rather than cut short, because core
// passes no custom header and a partial file would look complete.
func serveAttendeesCSV(u *sdk.HTTPUser, eventID string, query map[string][]string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	if !idOK(eventID) {
		return failReply(http.StatusBadRequest, "bad id")
	}
	slot, ok := slotFilter(query)
	if !ok {
		return failReply(http.StatusBadRequest, "bad time")
	}
	fields, err := listFields(eventID)
	if err != nil {
		return unavailable()
	}
	var rows []csvRow
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].AttendeeID
		}
		batch, err := csvBatchRows(eventID, after, slot)
		if err != nil {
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
	body, n, err := attendeesCSV(fields, rows, maxCSVBytes)
	if err != nil {
		return unavailable()
	}
	if n < len(rows) {
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="attendees.csv"`,
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many tickets for one file: cancel old tickets or ask for a split export")
}
