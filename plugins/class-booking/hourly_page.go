package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/class-booking/slots"
	"hatamoto.dev/sdk"
)

// The hourly rooms page, /meeting-rooms (the path is the kit page's): one
// section, room_availability, a GET form for the day and the length and, for
// every room with hourly rules, the free starts of that day as plain links to
// /book?step=room. No script. The page is declared in page_paths, so the host
// serves it private and uncached; it shows nothing personal and no arrival text.
//
// Content of the section room_availability (the contract with
// sections/room_availability.html):
//   empty (text only) when no room has hourly rules.
//   Otherwise day (YYYY-MM-DD), min_day, day_label, prev_href, next_href, room
//   (the filtered room key, hidden field), lengths [{value, label, selected}],
//   cancel_line, rooms [{name, href, meta, cancel, none, slots [{label, href,
//   state, words}]}].

const (
	pathRooms            = "/meeting-rooms"
	typeRoomAvailability = "room_availability"

	// roomsMaxAhead bounds the day the page reads; a room's own horizon limits what is bookable.
	roomsMaxAhead = 365
	// roomsDefaultLength is the length (minutes) shown when the query has none.
	roomsDefaultLength = 60
)

// roomLengths are the lengths the form offers, in minutes.
var roomLengths = []int{30, 60, 90, 120, 180, 240, 300, 360, 420, 480}

// roomsPageFilter fills the room_availability section of /meeting-rooms. It
// fails open: a settings or database error, or a panic, leaves the page as it was.
func roomsPageFilter(p sdk.PageContext) (out sdk.PageContext) {
	defer func() {
		if recover() != nil {
			out = p
		}
	}()
	s, err := loadSettings()
	if err != nil {
		logStep("page settings", err)
		return p
	}
	content, err := roomsContent(p.Query, s, now())
	if err != nil {
		logStep("page rooms", err)
		return p
	}
	return placeSection(p, typeRoomAvailability, content)
}

// roomsContent reads the rooms of the day (one statement for all of them) and
// the space entries they link to, and builds the section. An unknown ?room=
// shows no room.
func roomsContent(q map[string]string, s settings, at time.Time) (map[string]any, error) {
	day := roomsDay(q, s, at)
	var only int64
	if key := q["room"]; key != "" {
		id, ok, err := roomByKey(key)
		if err != nil {
			return nil, err
		}
		if !ok {
			return buildRooms(q, s, at, nil, nil), nil
		}
		only = id
	}
	end := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, s.Loc)
	rooms, err := loadRoomDay(day, end, only)
	if err != nil {
		return nil, err
	}
	var spaces map[string]spaceEntry
	for _, h := range rooms {
		if h.EntryID != nil {
			if spaces, err = listSpaces(); err != nil {
				logStep("page spaces", err) // the rooms still list, without the entry's facts
				spaces = nil
			}
			break
		}
	}
	return buildRooms(q, s, at, rooms, spaces), nil
}

// roomsDay is the local midnight of the day the query asks for: today for a
// missing, malformed or past day, and for one beyond a year.
func roomsDay(q map[string]string, s settings, at time.Time) time.Time {
	today := dayStart(at, s.Loc)
	d, err := time.Parse(dayLayout, q["day"])
	if err != nil || !dateRe.MatchString(q["day"]) {
		return today
	}
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, s.Loc)
	if day.Before(today) || day.After(today.AddDate(0, 0, roomsMaxAhead)) {
		return today
	}
	return day
}

// roomsLength is the length in minutes the query asks for, else the default.
func roomsLength(q map[string]string) int {
	n, err := strconv.Atoi(q["length"])
	if err != nil {
		return roomsDefaultLength
	}
	for _, c := range roomLengths {
		if c == n {
			return n
		}
	}
	return roomsDefaultLength
}

// lengthLabel is "30 min", "1 hour", "1.5 hours", "2 hours".
func lengthLabel(mins int) string {
	switch {
	case mins < 60:
		return strconv.Itoa(mins) + " min"
	case mins == 60:
		return "1 hour"
	case mins%60 == 0:
		return strconv.Itoa(mins/60) + " hours"
	}
	return strconv.FormatFloat(float64(mins)/60, 'f', 1, 64) + " hours"
}

// roomsHref is the page for a day, keeping the length and the room filter.
func roomsHref(q map[string]string, day time.Time, length int) string {
	v := url.Values{"day": {day.Format(dayLayout)}, "length": {strconv.Itoa(length)}}
	if q["room"] != "" {
		v.Set("room", q["room"])
	}
	return pathRooms + "?" + v.Encode()
}

// buildRooms builds the content of room_availability from what was read. It
// does no I/O. spaces may be nil. A start is a link only when it is free.
func buildRooms(q map[string]string, s settings, at time.Time, rooms []roomHours, spaces map[string]spaceEntry) map[string]any {
	if len(rooms) == 0 && q["room"] == "" {
		return map[string]any{"empty": "No rooms can be booked by the hour yet."}
	}
	day := roomsDay(q, s, at)
	length := roomsLength(q)
	today := dayStart(at, s.Loc)
	c := map[string]any{"day": day.Format(dayLayout), "min_day": today.Format(dayLayout), "day_label": day.Format("Mon 2 Jan")}
	if day.After(today) {
		c["prev_href"] = roomsHref(q, day.AddDate(0, 0, -1), length)
	}
	if day.Before(today.AddDate(0, 0, roomsMaxAhead)) {
		c["next_href"] = roomsHref(q, day.AddDate(0, 0, 1), length)
	}
	if q["room"] != "" {
		c["room"] = q["room"]
	}
	lengths := make([]map[string]any, 0, len(roomLengths))
	for _, l := range roomLengths {
		lengths = append(lengths, map[string]any{"value": strconv.Itoa(l), "label": lengthLabel(l), "selected": l == length})
	}
	c["lengths"] = lengths

	same := true
	for _, h := range rooms {
		same = same && h.cancelWindow(s) == rooms[0].cancelWindow(s)
	}
	if same && len(rooms) > 0 {
		c["cancel_line"] = roomCancelLine(rooms[0].cancelWindow(s))
	}
	views := make([]map[string]any, 0, len(rooms))
	for _, h := range rooms {
		views = append(views, roomView(h, s, at, day, length, spaces, same))
	}
	c["rooms"] = views
	if len(views) == 0 {
		c["none"] = "That room cannot be booked by the hour."
	}
	return c
}

// roomCancelLine says how long before the start a room booking is free to cancel.
func roomCancelLine(d time.Duration) string {
	if d <= 0 {
		return "Cancelling is not free once the booking is made."
	}
	return "Free to cancel up to " + hoursText(int(d/time.Hour)) + " before."
}

// roomView is one room row: its name, facts and the starts of the day.
func roomView(h roomHours, s settings, at, day time.Time, length int, spaces map[string]spaceEntry, sameCancel bool) map[string]any {
	name, href, capacity := h.Name, "", h.Capacity
	if h.EntryID != nil {
		if e, ok := spaces[*h.EntryID]; ok {
			href = e.Path
			if e.Attributes.Capacity > 0 {
				capacity = e.Attributes.Capacity
			}
		}
	}
	meta := strconv.Itoa(capacity) + " people, " + money(int(h.HourPrice), s.Currency) + " an hour"
	if capacity == 1 {
		meta = "1 person, " + money(int(h.HourPrice), s.Currency) + " an hour"
	}
	v := map[string]any{"name": name, "meta": meta}
	if href != "" {
		v["href"] = href
	}
	if !sameCancel {
		v["cancel"] = roomCancelLine(h.cancelWindow(s))
	}
	starts := slots.Starts(day.Year(), day.Month(), day.Day(), s.Loc, h.rules(s), h.busy(), time.Duration(length)*time.Minute, at)
	cells := make([]map[string]any, 0, len(starts))
	for _, st := range starts {
		cell := map[string]any{"label": st.Label}
		switch {
		case st.Free:
			cell["state"], cell["words"] = "is-free", "free"
			cell["href"] = "/book?step=room&room=" + strconv.FormatInt(h.RoomID, 10) + "&day=" + day.Format(dayLayout) + "&time=" + st.Label + "&length=" + strconv.Itoa(length)
		case st.Why == "taken":
			cell["state"], cell["words"] = "is-booked", "taken"
		default:
			cell["state"], cell["words"] = "is-past", "past"
		}
		cells = append(cells, cell)
	}
	v["slots"] = cells
	if len(cells) == 0 {
		v["none"] = "No start times for " + strings.ToLower(lengthLabel(length)) + " on this day."
	}
	return v
}
