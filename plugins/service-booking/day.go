package main

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const maxDayItems = 300

// dayItemsSQL is the jsonb array of what occupies one owner (kind staff or
// resource, id the SQL expression of its id) inside [$1, $2): bookings,
// blocks, time off (people only) and live holds. Instants are returned as
// they are; Go converts them to local times.
func dayItemsSQL(kind, id string) string {
	itemFilter, detail, travel := "bi.staff_id = "+id, `sv.name || COALESCE(' · ' || r.name, '')`, "bi.travel_minutes"
	timeOff := `UNION ALL SELECT 'time_off', o.id, o.starts_at, o.ends_at, 0, '', '', '', '', NULL, NULL, 0, ''
     FROM sbk_time_off o WHERE o.staff_id = ` + id + ` AND o.starts_at < $2::timestamptz AND o.ends_at > $1::timestamptz`
	if kind == "resource" {
		itemFilter, detail, timeOff, travel = "bi.resource_id = "+id, `sv.name || ' · ' || p.name`, "", "0"
	}
	return `COALESCE((SELECT jsonb_agg(to_jsonb(u) ORDER BY u.starts_at, u.kind, u.id) FROM (
   SELECT * FROM (
    SELECT 'booking' AS kind, b.id, bi.starts_at, bi.ends_at, bi.buffer_after_minutes, COALESCE(c.name, '') AS label,
        ` + detail + ` AS detail, b.status,
        b.postcode, b.window_starts_at, b.window_ends_at, ` + travel + ` AS travel_minutes,
        CASE WHEN b.mode = 'video' THEN 'video' ELSE '' END AS mode
      FROM sbk_booking_items bi JOIN sbk_bookings b ON b.id = bi.booking_id
        JOIN sbk_services sv ON sv.service_id = bi.service_id JOIN sbk_staff p ON p.id = bi.staff_id
        LEFT JOIN sbk_resources r ON r.id = bi.resource_id LEFT JOIN sbk_clients c ON c.id = b.client_id
      WHERE ` + itemFilter + ` AND b.status NOT IN ('cancelled', 'expired')
        AND bi.starts_at - make_interval(mins => ` + travel + `) < $2::timestamptz
          AND bi.ends_at + make_interval(mins => bi.buffer_after_minutes + ` + travel + `) > $1::timestamptz
    UNION ALL SELECT 'block', k.id, k.starts_at, k.ends_at, 0, k.note, '', '', '', NULL, NULL, 0, ''
      FROM sbk_blocks k WHERE k.owner_kind = '` + kind + `' AND k.owner_id = ` + id + ` AND k.starts_at < $2::timestamptz AND k.ends_at > $1::timestamptz
    ` + timeOff + `
    UNION ALL SELECT 'hold', x.hold_id, x.s, x.e, 0, '', '', '', '', NULL, NULL, 0, ''
      FROM (SELECT hold_id, min(cell_start) AS s, max(cell_start) + interval '5 minutes' AS e FROM sbk_cells
        WHERE owner_kind = '` + kind + `' AND owner_id = ` + id + ` AND hold_id IS NOT NULL AND booking_id IS NULL AND block_id IS NULL
          AND expires_at > now() AND cell_start >= $1::timestamptz AND cell_start < $2::timestamptz GROUP BY hold_id) x
   ) t ORDER BY starts_at LIMIT 300) u), '[]'::jsonb)`
}

// dayBusySQL is true when the owner (kind, id expression) has a booking, a
// block or time off in [$1, $2). Such an owner keeps its column even when it
// is no longer active or bookable, so its appointments stay reachable.
func dayBusySQL(kind, id string) string {
	itemFilter, travel, timeOff := "bi.staff_id = "+id, "bi.travel_minutes", ` OR EXISTS (SELECT 1 FROM sbk_time_off o WHERE o.staff_id = `+id+
		` AND o.starts_at < $2::timestamptz AND o.ends_at > $1::timestamptz)`
	if kind == "resource" {
		itemFilter, travel, timeOff = "bi.resource_id = "+id, "0", ""
	}
	return `(EXISTS (SELECT 1 FROM sbk_booking_items bi JOIN sbk_bookings b ON b.id = bi.booking_id
      WHERE ` + itemFilter + ` AND b.status NOT IN ('cancelled', 'expired')
        AND bi.starts_at - make_interval(mins => ` + travel + `) < $2::timestamptz
          AND bi.ends_at + make_interval(mins => bi.buffer_after_minutes + ` + travel + `) > $1::timestamptz)
    OR EXISTS (SELECT 1 FROM sbk_blocks k WHERE k.owner_kind = '` + kind + `' AND k.owner_id = ` + id + `
      AND k.starts_at < $2::timestamptz AND k.ends_at > $1::timestamptz)` + timeOff + `)`
}

var daySQL = `SELECT jsonb_build_object(
 'staff', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', st.id, 'name', st.name, 'inactive', NOT (st.active AND st.bookable),
     'hours', COALESCE((SELECT jsonb_agg(jsonb_build_object('start', h.start_minute, 'end', h.end_minute) ORDER BY h.start_minute)
        FROM sbk_hours h WHERE h.staff_id = st.id AND h.weekday = $3::int), '[]'::jsonb),
     'items', ` + dayItemsSQL("staff", "st.id") + `) ORDER BY st.sort, st.name, st.id)
   FROM (SELECT * FROM sbk_staff WHERE (active AND bookable) OR ` + dayBusySQL("staff", "sbk_staff.id") + ` ORDER BY sort, name, id LIMIT 100) st), '[]'::jsonb),
 'resources', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', rs.id, 'name', rs.name, 'inactive', NOT rs.active,
     'items', ` + dayItemsSQL("resource", "rs.id") + `) ORDER BY rs.sort, rs.name, rs.id)
   FROM (SELECT * FROM sbk_resources WHERE active OR ` + dayBusySQL("resource", "sbk_resources.id") + ` ORDER BY sort, name, id LIMIT 100) rs), '[]'::jsonb))`

type dayItemIn struct {
	Kind     string `json:"kind"`
	ID       int64  `json:"id"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	Buffer   int    `json:"buffer_after_minutes"`
	Label    string `json:"label"`
	Detail   string `json:"detail"`
	Status   string `json:"status"`
	Postcode string `json:"postcode"`
	// WindowStartsAt and WindowEndsAt are the arrival window promised to the
	// customer, empty when the booking has none.
	WindowStartsAt string `json:"window_starts_at"`
	WindowEndsAt   string `json:"window_ends_at"`
	Travel         int    `json:"travel_minutes"`
	Mode           string `json:"mode"` // video, else ""
}

type dayOwnerIn struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Inactive bool        `json:"inactive"`
	Hours    []dayHour   `json:"hours"`
	Items    []dayItemIn `json:"items"`
}

type dayHour struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type dayHourOut struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type dayItem struct {
	Kind   string `json:"kind"`
	ID     int64  `json:"id"`
	Start  string `json:"start"`
	End    string `json:"end"`
	Buffer int    `json:"buffer_after_minutes"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Status string `json:"status,omitempty"`
	// Window is the short local arrival window ("8-12"), Postcode the visit's
	// and Travel the minutes kept free before and after it; all empty for a
	// visit at the business.
	Window    string `json:"window,omitempty"`
	Postcode  string `json:"postcode,omitempty"`
	Travel    int    `json:"travel_minutes,omitempty"`
	Mode      string `json:"mode,omitempty"` // video only; never the link
	BookingID *int64 `json:"booking_id,omitempty"`
	BlockID   *int64 `json:"block_id,omitempty"`
	TimeOffID *int64 `json:"time_off_id,omitempty"`
}

type dayOwner struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Inactive marks a column kept only because it has something that day.
	Inactive bool         `json:"inactive,omitempty"`
	Hours    []dayHourOut `json:"hours,omitempty"`
	Items    []dayItem    `json:"items"`
}

// localMinutes is the wall clock minutes after the local midnight that starts
// the window [from, to): 0 before it, 1440 from its end.
func localMinutes(t, from, to time.Time, loc *time.Location) int {
	switch {
	case !t.After(from):
		return 0
	case !t.Before(to):
		return 1440
	}
	l := t.In(loc)
	return l.Hour()*60 + l.Minute()
}

// dayItems turns the stored items into local clock times, clipped to the day,
// and labels them for the grid. Items with an unreadable instant are dropped.
func dayItems(in []dayItemIn, from, to time.Time, loc *time.Location) []dayItem {
	out := make([]dayItem, 0, len(in))
	for _, it := range in {
		s, err1 := time.Parse(time.RFC3339, it.StartsAt)
		e, err2 := time.Parse(time.RFC3339, it.EndsAt)
		if err1 != nil || err2 != nil {
			continue
		}
		d := dayItem{Kind: it.Kind, ID: it.ID, Start: clockText(localMinutes(s, from, to, loc)),
			End: clockText(localMinutes(e, from, to, loc)), Buffer: it.Buffer, Label: it.Label, Detail: it.Detail, Status: it.Status}
		id := it.ID
		switch it.Kind {
		case "booking":
			d.BookingID = &id
			d.Postcode, d.Travel = it.Postcode, it.Travel
			d.Mode = it.Mode
			d.Window = shortWindow(it.WindowStartsAt, it.WindowEndsAt, loc)
		case "block":
			d.BlockID = &id
			if d.Label == "" {
				d.Label = "Blocked"
			}
		case "time_off":
			d.TimeOffID = &id
			d.Label = "Off"
		case "hold":
			d.Label = "Held"
		}
		out = append(out, d)
	}
	return out
}

// shortWindow is the local arrival window as "8-12" or "8:30-12"; "" when
// either instant is missing or unreadable.
func shortWindow(from, to string, loc *time.Location) string {
	s, err1 := time.Parse(time.RFC3339, from)
	e, err2 := time.Parse(time.RFC3339, to)
	if err1 != nil || err2 != nil {
		return ""
	}
	clock := func(t time.Time) string {
		l := t.In(loc)
		if l.Minute() == 0 {
			return strconv.Itoa(l.Hour())
		}
		return fmt.Sprintf("%d:%02d", l.Hour(), l.Minute())
	}
	return clock(s) + "-" + clock(e)
}

func dayOwners(in []dayOwnerIn, from, to time.Time, loc *time.Location) []dayOwner {
	out := make([]dayOwner, 0, len(in))
	for _, o := range in {
		c := dayOwner{ID: o.ID, Name: o.Name, Inactive: o.Inactive, Items: dayItems(o.Items, from, to, loc)}
		for _, h := range o.Hours {
			c.Hours = append(c.Hours, dayHourOut{clockText(h.Start), clockText(h.End)})
		}
		out = append(out, c)
	}
	return out
}

// serveDay is GET /admin/day?date= for owner and editor: one column per
// bookable person and per room, with what occupies it on that local day.
func serveDay(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	set := loadSettings()
	date := now().In(set.Loc).Format(dateLayout)
	if v := r.Query["date"]; len(v) > 0 && v[0] != "" {
		date = v[0]
	}
	day, ok := parseDate(date)
	if !ok {
		return failReply(http.StatusBadRequest, "date is YYYY-MM-DD")
	}
	from, to := localInstant(day, 0, set.Loc), localInstant(day, 1440, set.Loc)
	var res struct {
		Staff     []dayOwnerIn `json:"staff"`
		Resources []dayOwnerIn `json:"resources"`
	}
	if err := dbJSON(daySQL, &res, from.UTC().Format(instantLayout), to.UTC().Format(instantLayout), isoWeekday(day)); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "date": date, "weekday": isoWeekday(day), "timezone": set.Timezone,
		"staff": dayOwners(res.Staff, from, to, set.Loc), "resources": dayOwners(res.Resources, from, to, set.Loc)})
}
