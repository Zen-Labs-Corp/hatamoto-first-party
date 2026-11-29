package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// regChunk is how many guests one read of the register export takes. The
// size and row limits (maxCSVBytes, maxCSVRows) and csvCell are shared with
// the bookings CSV.
const regChunk = 200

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

// regBatch reads up to regChunk guests of the bookings arriving on date, after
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
LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id`, &rows, date, after, regChunk)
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
				return registerTooLarge()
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
				return registerTooLarge()
			}
			after = row.ID
		}
		if len(rows) < regChunk {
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

func registerTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many guests for one file: choose another date")
}
