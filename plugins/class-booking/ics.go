package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("GET /ics/{token}", serveICS) }

const (
	icsProdID    = "-//Hatamoto//class-booking//EN"
	icsMaxOctets = 75
	icsUTC       = "20060102T150405Z"
	icsLocal     = "20060102T150405"
)

// escapeText escapes an iCalendar TEXT value: backslash, semicolon, comma and
// newlines; carriage returns are dropped.
func escapeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\n", `\n`)
	return r.Replace(s)
}

// fold splits a content line into physical lines of at most 75 octets joined
// by CRLF and a space, never inside a UTF-8 sequence.
func fold(line string) string {
	if len(line) <= icsMaxOctets {
		return line
	}
	var b strings.Builder
	limit := icsMaxOctets
	size := 0
	for _, r := range line {
		n := utf8.RuneLen(r)
		if size+n > limit {
			b.WriteString("\r\n ")
			size = 0
			limit = icsMaxOctets - 1 // the leading space counts
		}
		b.WriteRune(r)
		size += n
	}
	return b.String()
}

// icsBooking is what the file says about one booking.
type icsBooking struct {
	ID                              int64
	Status                          string
	Class, Room, Instructor, Studio string
	Start, End                      time.Time
	// RoomBooking is an hourly room: the event is the room, located at Address
	// (may be empty), with no instructor and no arrival text.
	RoomBooking bool
	Address     string
}

// writeClassICS renders one booking as a calendar with one event, CRLF line
// ends. The file carries no link to the account: a calendar file is shared and
// synced. A cancelled booking is the same event (same UID) with
// STATUS:CANCELLED and a higher SEQUENCE, so a calendar that fetched it before
// drops it. In the UTC zone the times are UTC; in any other the file carries
// the zone's offsets in a VTIMEZONE.
func writeClassICS(b icsBooking, loc *time.Location, stamp time.Time) string {
	var out strings.Builder
	line := func(s string) {
		out.WriteString(fold(s))
		out.WriteString("\r\n")
	}
	utc := loc == nil || loc.String() == "UTC" || loc.String() == ""
	at := func(prop string, t time.Time) string {
		if utc {
			return prop + ":" + t.UTC().Format(icsUTC)
		}
		return prop + ";TZID=" + loc.String() + ":" + t.In(loc).Format(icsLocal)
	}
	summary := plainText(b.Class, false)
	if summary == "" {
		summary = "Class"
	}
	places := []string{b.Studio, b.Room}
	if b.RoomBooking {
		summary, places, b.Instructor = plainText(b.Room, false), []string{b.Address}, ""
	}
	var where []string
	for _, p := range places {
		if p = plainText(p, false); p != "" {
			where = append(where, p)
		}
	}
	status, seq := "CONFIRMED", "0"
	if b.Status != "booked" && b.Status != "attended" && b.Status != "no_show" {
		status, seq = "CANCELLED", "1"
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	if !utc {
		for _, l := range vtimezone(loc, b.Start.In(loc).Year()) {
			line(l)
		}
	}
	line("BEGIN:VEVENT")
	line("UID:cb-" + strconv.FormatInt(b.ID, 10) + "@class-booking")
	line("DTSTAMP:" + stamp.UTC().Format(icsUTC))
	line(at("DTSTART", b.Start))
	line(at("DTEND", b.End))
	line("SUMMARY:" + escapeText(summary))
	if len(where) > 0 {
		line("LOCATION:" + escapeText(strings.Join(where, ", ")))
	}
	if who := plainText(b.Instructor, false); who != "" {
		line("DESCRIPTION:" + escapeText("With "+who))
	}
	line("STATUS:" + status)
	line("SEQUENCE:" + seq)
	line("END:VEVENT")
	line("END:VCALENDAR")
	return out.String()
}

// offsetText is a UTC offset as iCalendar writes it: +hhmm or -hhmm.
func offsetText(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign, seconds = "-", -seconds
	}
	return fmt.Sprintf("%s%02d%02d", sign, seconds/3600, seconds%3600/60)
}

// vtimezone is the VTIMEZONE of loc around a year: one observance for each
// change of the UTC offset from 1 January of the year before to 1 January of
// the year after, without a recurrence rule, found from Go's zone data. A zone
// without a change in that time has one STANDARD observance.
func vtimezone(loc *time.Location, year int) []string {
	offsetAt := func(t time.Time) int { _, o := t.In(loc).Zone(); return o }
	from := time.Date(year-1, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(year+2, 1, 1, 0, 0, 0, 0, time.UTC)
	lines := []string{"BEGIN:VTIMEZONE", "TZID:" + loc.String()}
	changes := 0
	for t := from; t.Before(to); t = t.Add(24 * time.Hour) {
		before, after := offsetAt(t), offsetAt(t.Add(24*time.Hour))
		if before == after {
			continue
		}
		// The first minute with the new offset.
		lo, hi := 0, 24*60
		for hi-lo > 1 {
			mid := (lo + hi) / 2
			if offsetAt(t.Add(time.Duration(mid)*time.Minute)) == before {
				lo = mid
			} else {
				hi = mid
			}
		}
		at := t.Add(time.Duration(hi) * time.Minute)
		kind := "STANDARD"
		if at.In(loc).IsDST() {
			kind = "DAYLIGHT"
		}
		name, _ := at.In(loc).Zone()
		lines = append(lines, "BEGIN:"+kind,
			"DTSTART:"+at.In(time.FixedZone("", before)).Format(icsLocal),
			"TZOFFSETFROM:"+offsetText(before), "TZOFFSETTO:"+offsetText(after),
			"TZNAME:"+escapeText(name), "END:"+kind)
		changes++
	}
	if changes == 0 {
		o := offsetText(offsetAt(from))
		name, _ := from.In(loc).Zone()
		lines = append(lines, "BEGIN:STANDARD", "DTSTART:19700101T000000", "TZOFFSETFROM:"+o, "TZOFFSETTO:"+o,
			"TZNAME:"+escapeText(name), "END:STANDARD")
	}
	return append(lines, "END:VTIMEZONE")
}

// icsSQL is the booking behind a calendar link, null when there is none or its
// customer is anonymised. $1 booking id.
const icsSQL = `SELECT (SELECT jsonb_build_object('id', b.id, 'status', b.status, 'class', COALESCE(s.class_name, ''), 'room', r.name, 'instructor', COALESCE(s.instructor_name, ''),
    'starts_at', COALESCE(s.starts_at, b.starts_at), 'ends_at', COALESCE(s.ends_at, b.ends_at), 'updated_at', b.updated_at,
    'room_booking', b.room_id IS NOT NULL, 'entry_id', h.entry_id)
  FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id JOIN cb_rooms r ON r.id = COALESCE(s.room_id, b.room_id)
    LEFT JOIN cb_room_hours h ON h.room_id = b.room_id JOIN cb_customers c ON c.id = b.customer_id
  WHERE b.id = $1::bigint AND c.anonymised_at IS NULL
    AND b.status IN ('booked', 'attended', 'no_show', 'cancelled', 'late_cancelled', 'cancelled_by_studio'))`

// serveICS is GET /ics/{token}: the calendar file of one booking. The token
// only opens the file, never the account. A token that is wrong, a booking
// that is not there and an anonymised customer answer the same 404.
func serveICS(r sdk.HTTPRequest) sdk.HTTPResponse {
	notFound := privateNoStore(plain(http.StatusNotFound, "not found"))
	key, err := signingKey()
	if err != nil {
		logStep("ics key", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	id, ok := verifyID(key, "ics", r.PathValues["token"])
	if !ok {
		return notFound
	}
	var row *struct {
		ID          int64     `json:"id"`
		Status      string    `json:"status"`
		Class       string    `json:"class"`
		Room        string    `json:"room"`
		Instructor  string    `json:"instructor"`
		StartsAt    time.Time `json:"starts_at"`
		EndsAt      time.Time `json:"ends_at"`
		UpdatedAt   time.Time `json:"updated_at"`
		RoomBooking bool      `json:"room_booking"`
		EntryID     *string   `json:"entry_id"`
	}
	if err := dbJSON(icsSQL, &row, id); err != nil {
		logStep("ics", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if row == nil {
		return notFound
	}
	st, err := loadSettings() // the defaults (UTC) when the read fails
	if err != nil {
		logStep("ics settings", err)
	}
	ib := icsBooking{
		ID: row.ID, Status: row.Status, Class: row.Class, Room: row.Room, Instructor: row.Instructor, Studio: st.StudioName,
		Start: row.StartsAt, End: row.EndsAt, RoomBooking: row.RoomBooking,
	}
	file := "class-"
	if row.RoomBooking {
		file = "room-"
		if row.EntryID != nil {
			ib.Address = spaceAddress(*row.EntryID)
		}
	}
	body := writeClassICS(ib, st.Loc, row.UpdatedAt)
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="` + file + strconv.FormatInt(row.ID, 10) + `.ics"`,
		"Cache-Control":       "private, no-store",
	}, Body: body}
}

// spaceAddress is the address of the location entry a space entry names, best
// effort: "" on any host error or when there is none.
func spaceAddress(entryID string) string {
	space, err := getSpace(entryID)
	if err != nil || space == nil || space.Attributes.Location == "" {
		return ""
	}
	var loc struct {
		Attributes struct {
			Address string `json:"address"`
		} `json:"attributes"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": space.Attributes.Location}, &loc); err != nil {
		return ""
	}
	return loc.Attributes.Address
}
