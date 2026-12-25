package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"regexp"
	"time"

	"hatamoto.dev/sdk"
)

// routeICalExport is GET /ical/{room_type}?token=: the reserved nights of one
// room type for the channels to read (contract section 7).
const routeICalExport = "/ical/{room_type}"

// roomTypeIDRe is what a room entry id looks like; anything else is a 404.
var roomTypeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// dummyHash is compared against when a room type has no link, so a missing
// room and a wrong token take the same path.
const dummyHash = "0000000000000000000000000000000000000000000000000000000000000000"

// exportDaysBack and exportDaysAhead bound the calendar around today.
const (
	exportDaysBack  = 1
	exportDaysAhead = 365
)

// tokenHash is the SHA-256 of an export token as lowercase hex; only the hash
// is stored.
func tokenHash(tok string) string {
	s := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(s[:])
}

// newExportToken replaces the export link of a room type with a new random
// token and returns the token, which is shown once. ok is false when the room
// type does not exist.
func newExportToken(roomTypeID string) (token string, ok bool, err error) {
	tok, err := newCode()
	if err != nil {
		return "", false, err
	}
	n, err := dbExecN(`UPDATE stay_room_types SET ical_token_sha256 = $2, ical_token_created_at = now() WHERE id = $1`,
		roomTypeID, tokenHash(tok))
	if err != nil || n == 0 {
		return "", false, err
	}
	return tok, true, nil
}

func serveICalExport(r sdk.HTTPRequest) sdk.HTTPResponse {
	notFound := plain(http.StatusNotFound, "not found")
	id := r.PathValues["room_type"]
	if !roomTypeIDRe.MatchString(id) {
		return notFound
	}
	var row struct {
		Hash string `json:"hash"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('hash', coalesce((SELECT ical_token_sha256 FROM stay_room_types WHERE id = $1), ''))`, &row, id); err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	stored, linked := row.Hash, row.Hash != ""
	if !linked {
		stored = dummyHash
	}
	var tok string
	if v := r.Query["token"]; len(v) > 0 {
		tok = v[0]
	}
	match := subtle.ConstantTimeCompare([]byte(tokenHash(tok)), []byte(stored)) == 1
	if !match || !linked {
		return notFound
	}
	loc := loadFlowSettings().Loc
	from, to := exportWindow(hotelToday(loc))
	ranges, err := exportRanges(id, from, to, true)
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `inline; filename="` + id + `.ics"`,
		"Cache-Control":       "private, no-store",
	}, Body: writeNightsCalendar(id, ranges, now())}
}

// exportWindow is the first night and the end (exclusive) of the exported
// calendar around today (YYYY-MM-DD).
func exportWindow(today string) (from, to string) {
	d, err := time.Parse(dateLayout, today)
	if err != nil {
		d = now().UTC()
	}
	return d.AddDate(0, 0, -exportDaysBack).Format(dateLayout), d.AddDate(0, 0, exportDaysAhead).Format(dateLayout)
}

// exportRangesSQL lists the runs of nights [from, to) on which every active
// unit of the room type is taken by a live night that was not imported, or is
// closed. Imported nights are left out so a channel never reads its own
// reservations back. $4 says whether live holds count (the export: yes; the
// import's echo set: no, a hold is not a booking a channel has read).
const exportRangesSQL = `WITH act AS (
  SELECT id FROM stay_units WHERE room_type_id = $1 AND active
), days AS (
  SELECT g::date AS d FROM generate_series($2::date, $3::date - 1, interval '1 day') AS s(g)
), reserved AS (
  SELECT days.d FROM days
  WHERE (SELECT count(*) FROM act) > 0
    AND (SELECT count(*) FROM act a WHERE
      EXISTS (SELECT 1 FROM stay_nights n WHERE n.unit_id = a.id AND n.night = days.d
              AND n.ical_event_id IS NULL AND (n.booking_id IS NOT NULL OR ($4::bool AND n.expires_at > now())))
      OR EXISTS (SELECT 1 FROM stay_closed_dates c WHERE c.first_night <= days.d AND c.last_night >= days.d
              AND (c.unit_id = a.id OR (c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = $1))))
    ) = (SELECT count(*) FROM act)
), islands AS (
  SELECT d, d - (row_number() OVER (ORDER BY d))::int AS grp FROM reserved
)
SELECT coalesce(jsonb_agg(jsonb_build_object('first', f, 'end', e) ORDER BY f), '[]'::jsonb)
FROM (SELECT min(d) AS f, max(d) + 1 AS e FROM islands GROUP BY grp) runs`

// exportRanges runs exportRangesSQL and returns the runs as night ranges.
func exportRanges(roomTypeID, from, to string, withHolds bool) ([]nightRange, error) {
	var rows []struct {
		First string `json:"first"`
		End   string `json:"end"`
	}
	if err := dbJSON(exportRangesSQL, &rows, roomTypeID, from, to, withHolds); err != nil {
		return nil, err
	}
	out := make([]nightRange, 0, len(rows))
	for _, r := range rows {
		f, err1 := time.Parse(dateLayout, r.First)
		e, err2 := time.Parse(dateLayout, r.End)
		if err1 != nil || err2 != nil || !e.After(f) {
			continue
		}
		out = append(out, nightRange{First: f, End: e})
	}
	return out, nil
}
