package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// maxCSVBytes keeps the file well under the 1 MiB answer cap of a plugin
	// call, leaving room for the JSON escaping of the body.
	maxCSVBytes = 700 << 10
	maxCSVRows  = 10000
	csvBatch    = 200
)

// csvCell neutralises a cell a spreadsheet would run as a formula: one that
// starts with = + - @ or a tab, carriage return or line feed gets a leading
// quote. A phone number's leading + is therefore exported as '+34...; the
// README says so.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

// regRow is one guest of an arriving booking as the export reads it.
type regRow struct {
	ID          int64  `json:"id"`
	BookingID   int64  `json:"booking_id"`
	No          int    `json:"no"`
	Code        string `json:"code"`
	Room        string `json:"room"`
	CheckIn     string `json:"check_in"`
	CheckOut    string `json:"check_out"`
	FirstName   string `json:"first_name"`
	Surname     string `json:"surname"`
	Nationality string `json:"nationality"`
	BirthDate   string `json:"birth_date"`
	Sealed      string `json:"sealed"`
	Deleted     bool   `json:"deleted"`
}

// regBatch reads up to csvBatch guests of the bookings arriving on date, after
// guest row id `after`.
func regBatch(date string, after int64) ([]regRow, error) {
	var rows []regRow
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', g.id, 'booking_id', b.id, 'no', g.guest_no, 'code', b.code,
    'room', rt.name, 'check_in', b.check_in, 'check_out', b.check_out, 'first_name', g.first_name, 'surname', g.surname,
    'nationality', g.nationality, 'birth_date', g.birth_date, 'sealed', g.fields_sealed, 'deleted', g.deleted_at IS NOT NULL)
    ORDER BY g.id), '[]'::jsonb)
FROM (SELECT g.* FROM stay_checkin_guests g JOIN stay_bookings b ON b.id = g.booking_id
  WHERE b.check_in = $1::date AND b.status IN ('confirmed', 'arrived', 'departed') AND g.id > $2::bigint
  ORDER BY g.id LIMIT $3::int) g
JOIN stay_bookings b ON b.id = g.booking_id
LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id`, &rows, date, after, csvBatch)
	return rows, err
}

// cells is the row's values by column key. Sealed columns hold the opened
// value, "unavailable" when the data was deleted or does not open, and are
// empty when the guest was never asked for them.
func (r regRow) cells(pr preset) map[string]string {
	out := map[string]string{"code": r.Code, "room": r.Room, "check_in": r.CheckIn, "check_out": r.CheckOut,
		"first_name": r.FirstName, "surname": r.Surname, "nationality": r.Nationality, "birth_date": r.BirthDate}
	var opened map[string]string
	ok := false
	if r.Sealed != "" && !r.Deleted {
		opened, ok = openGuest(r.BookingID, r.No, r.Sealed)
	}
	for _, f := range pr.Fields {
		if !f.Sealed {
			continue
		}
		switch {
		case r.Deleted || (r.Sealed != "" && !ok):
			out[f.Key] = "unavailable"
		default:
			out[f.Key] = opened[f.Key]
		}
	}
	return out
}

// serveCheckinCSV is GET /admin/exports/checkin.csv?preset=&date=: one row
// per guest arriving on the date, the preset's fields in the order the local
// rules list them. Owner only (the route has no roles in the manifest, and
// the code checks again). A file that does not fit is refused with 413 rather
// than cut short, because core passes no custom header and a partial file
// would look complete.
func serveCheckinCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil || r.User.Role != "owner" {
		return forbidden()
	}
	s, _ := loadCheckinSettings()
	code := queryValue(r, "preset")
	if p, ok := presetFor(code); !ok || len(p.Fields) == 0 {
		code = s.Preset
	}
	pr, ok := presetFor(code)
	if !ok || len(pr.Fields) == 0 {
		return failReply(http.StatusBadRequest, "choose a preset")
	}
	date := queryValue(r, "date")
	if _, err := time.Parse(dateLayout, date); err != nil || !dateRe.MatchString(date) {
		date = hotelToday(s.Flow.Loc)
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(append([]string{"code", "room", "check_in", "check_out"}, pr.CSV...))
	var after int64
	total := 0
	bookings := map[int64]bool{}
	for {
		rows, err := regBatch(date, after)
		if err != nil {
			return unavailable()
		}
		for _, row := range rows {
			if total++; total > maxCSVRows {
				return csvTooLarge()
			}
			bookings[row.BookingID] = true
			cells := row.cells(pr)
			rec := []string{csvCell(cells["code"]), csvCell(cells["room"]), cells["check_in"], cells["check_out"]}
			for _, k := range pr.CSV {
				rec = append(rec, csvCell(cells[k]))
			}
			if err := w.Write(rec); err != nil {
				return unavailable()
			}
			w.Flush()
			if buf.Len() > maxCSVBytes {
				return csvTooLarge()
			}
			after = row.ID
		}
		if len(rows) < csvBatch {
			break
		}
	}
	w.Flush()
	if w.Error() != nil {
		return unavailable()
	}
	checkinExportLog(code, date, len(bookings))
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="registration-` + code + `-` + date + `.csv"`,
		"Cache-Control":       "no-store, private",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many guests for one file: choose another date")
}
