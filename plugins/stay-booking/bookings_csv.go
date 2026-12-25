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
// leading quote (a phone number's leading + is exported as '+34...). Money and
// counts are written as they are.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

var bookingsCSVHead = []string{"code", "status", "guest", "email", "phone", "room", "check_in", "check_out", "nights",
	"adults", "children", "currency", "total", "paid", "balance", "source", "created"}

type csvBooking struct {
	ID           int64  `json:"id"`
	Code         string `json:"code"`
	Status       string `json:"status"`
	Guest        string `json:"guest"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Room         string `json:"room"`
	CheckIn      string `json:"check_in"`
	CheckOut     string `json:"check_out"`
	Nights       int    `json:"nights"`
	Adults       int    `json:"adults"`
	Children     int    `json:"children"`
	Currency     string `json:"currency"`
	TotalCents   int64  `json:"total_cents"`
	PaidCents    int64  `json:"paid_cents"`
	BalanceCents int64  `json:"balance_cents"`
	Source       string `json:"source"`
	Created      string `json:"created"`
}

// bookingsCSV renders the BOM, the header and the rows. It reports false when
// the file would pass maxBytes. Text cells go through csvCell; money is written
// with the booking's currency exponent.
func bookingsCSV(rows []csvBooking, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(bookingsCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		created := r.Created
		if t, err := time.Parse(time.RFC3339, r.Created); err == nil {
			created = t.UTC().Format(time.RFC3339)
		}
		rec := []string{
			csvCell(r.Code), csvCell(r.Status), csvCell(r.Guest), csvCell(r.Email), csvCell(r.Phone), csvCell(r.Room),
			r.CheckIn, r.CheckOut, strconv.Itoa(r.Nights), strconv.Itoa(r.Adults), strconv.Itoa(r.Children), csvCell(r.Currency),
			decimalAmount(r.TotalCents, r.Currency), decimalAmount(r.PaidCents, r.Currency), decimalAmount(r.BalanceCents, r.Currency),
			csvCell(r.Source), created,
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

// bookingCSVSQL adds $6: only rows after this id.
const bookingCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'code', x.code, 'status', x.status,
  'guest', x.guest_name, 'email', x.guest_email, 'phone', x.guest_phone, 'room', trim(x.label || ' ' || x.room),
  'check_in', x.check_in, 'check_out', x.check_out, 'nights', x.check_out - x.check_in, 'adults', x.adults,
  'children', x.children, 'currency', x.currency, 'total_cents', x.total_cents, 'paid_cents', x.paid_cents,
  'balance_cents', x.balance_cents, 'source', x.source, 'created', x.created_at) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT b.*, COALESCE(u.label, '') AS label, COALESCE(rt.name, '') AS room FROM stay_bookings b
  LEFT JOIN stay_units u ON u.id = b.unit_id LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id
  WHERE ` + bookingWhere + ` AND b.id > $6::bigint ORDER BY b.id LIMIT 500) x`

// serveBookingsCSV is GET /admin/exports/bookings.csv (owner), shown by the
// page as a copyable link. A list that does not fit is refused with 413: core
// passes no custom header, so a cut file would look complete.
func serveBookingsCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	f, msg := parseBookingFilter(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var rows []csvBooking
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvBooking
		if err := dbJSON(bookingCSVSQL, &batch, f.pattern, f.status, f.source, f.from, f.to, after, f.balance); err != nil {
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
	body, fits, err := bookingsCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	s, _ := readFlowSettings()
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="bookings-` + hotelToday(s.Loc) + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many bookings for one file: narrow the dates or the status")
}
