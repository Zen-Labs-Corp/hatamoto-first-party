package main

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The public schedule: one query for a window of days, then everything else
// (filters, options, rows) is worked out in Go so a render costs one host call.

// entryIDRe is the shape of a content entry id; anything else is refused
// before it reaches a filter or a query.
var entryIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

const (
	maxWindowRows = 500
	maxTodayRows  = 6
	timeMorning   = "morning"
	timeMidday    = "midday"
	timeEvening   = "evening"
)

// scheduleQuery is the visitor's choice, every field already checked.
type scheduleQuery struct {
	Week       int
	Day        string // "" or YYYY-MM-DD inside the window of Week
	Class      string
	Instructor string
	Time       string
}

func (q scheduleQuery) filtered() bool { return q.Class != "" || q.Instructor != "" || q.Time != "" }

// calendarDays is the number of calendar days from a to b, whatever the
// clock changes in between.
func calendarDays(a, b time.Time) int {
	ua := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	ub := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(ub.Sub(ua).Hours() / 24)
}

// parseScheduleQuery reads the page query. today is local midnight; lastWeek is
// the last week that can be shown (settings.pagedWeek). A value
// that does not parse or is out of range falls back to the default and is
// never echoed.
func parseScheduleQuery(q map[string]string, today time.Time, lastWeek int) scheduleQuery {
	var out scheduleQuery
	if w, err := strconv.Atoi(q["week"]); err == nil && w >= 0 && w <= lastWeek {
		out.Week = w
	}
	if v := q["day"]; v != "" {
		if d, err := time.ParseInLocation(dayLayout, v, today.Location()); err == nil {
			if n := calendarDays(today, d); n >= 0 && n <= lastWeek*7+6 {
				out.Day = d.Format(dayLayout)
				if n < out.Week*7 || n >= out.Week*7+7 {
					out.Week = n / 7
				}
			}
		}
	}
	if entryIDRe.MatchString(q["class"]) {
		out.Class = q["class"]
	}
	if entryIDRe.MatchString(q["instructor"]) {
		out.Instructor = q["instructor"]
	}
	switch q["time"] {
	case timeMorning, timeMidday, timeEvening:
		out.Time = q["time"]
	}
	return out
}

// windowStart is local midnight of the first day of the week-th window.
func windowStart(today time.Time, week int) time.Time {
	return time.Date(today.Year(), today.Month(), today.Day()+7*week, 0, 0, 0, 0, today.Location())
}

// sessionRow is one listed session with its places left.
type sessionRow struct {
	ID             int64     `json:"id"`
	ClassID        string    `json:"class_id"`
	ClassName      string    `json:"class_name"`
	InstructorID   *string   `json:"instructor_id"`
	InstructorName string    `json:"instructor_name"`
	RoomName       string    `json:"room_name"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Status         string    `json:"status"`
	SpacesLeft     int       `json:"spaces_left"`
	// Booking is the class's rule: "none" lists the class without booking.
	Booking string `json:"booking"`
}

// windowSQL answers one object: the sessions starting in [$1, $2) and the
// start of the latest scheduled session still to come, which bounds paging.
const windowSQL = `SELECT jsonb_build_object('rows', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at, x.id) FROM (SELECT s.id, s.class_id, s.class_name, s.instructor_id, s.instructor_name, r.name AS room_name, s.starts_at, s.ends_at, s.status, ` + spacesLeftExpr + ` AS spaces_left, COALESCE((SELECT k.booking FROM cb_class_rules k WHERE k.class_id = s.class_id), 'open') AS booking FROM cb_sessions s JOIN cb_rooms r ON r.id = s.room_id WHERE s.kind = 'class' AND s.starts_at >= $1::timestamptz AND s.starts_at < $2::timestamptz ORDER BY s.starts_at, s.id LIMIT 500) x), '[]'::jsonb), 'latest', (SELECT max(starts_at) FROM cb_sessions WHERE status = 'scheduled' AND kind = 'class' AND starts_at >= now()))`

// loadWindow reads the sessions starting in [from, to) with one query. latest
// is the start of the last scheduled session still to come, nil when none.
func loadWindow(from, to time.Time) (rows []sessionRow, latest *time.Time, err error) {
	var w struct {
		Rows   []sessionRow `json:"rows"`
		Latest *time.Time   `json:"latest"`
	}
	err = dbJSON(windowSQL, &w, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	return w.Rows, w.Latest, err
}

// timeOfDay buckets a local start time: before 12:00 morning, before 17:00
// midday, else evening.
func timeOfDay(t time.Time) string {
	switch h := t.Hour(); {
	case h < 12:
		return timeMorning
	case h < 17:
		return timeMidday
	}
	return timeEvening
}

// rowContent is the content of one row. The state classes are built here, so
// the section needs no condition inside a tag.
func rowContent(r sessionRow, s settings, nowT time.Time) map[string]any {
	start := r.StartsAt.In(s.Loc)
	today := time.Date(nowT.Year(), nowT.Month(), nowT.Day(), 0, 0, 0, 0, s.Loc)
	startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, s.Loc)
	id := strconv.FormatInt(r.ID, 10)

	var meta []string
	if mins := int(r.EndsAt.Sub(r.StartsAt).Minutes()); mins > 0 {
		meta = append(meta, strconv.Itoa(mins)+" min")
	}
	for _, p := range []string{r.InstructorName, r.RoomName} {
		if p != "" {
			meta = append(meta, p)
		}
	}

	c := map[string]any{
		"id":           id,
		"time":         start.Format("15:04"),
		"datetime":     start.Format(time.RFC3339),
		"name":         r.ClassName,
		"meta":         strings.Join(meta, " · "),
		"spaces":       "",
		"spaces_cls":   "cb-spaces",
		"cls":          "cb-row",
		"action_href":  "",
		"action_label": "",
		"note":         "",
	}
	full := r.SpacesLeft <= 0
	switch {
	case r.Status == "cancelled":
		c["spaces"] = "Cancelled"
		c["cls"] = "cb-row is-cancelled"
		return c
	case !r.StartsAt.After(nowT):
		return c
	}
	if r.Booking == "none" {
		c["note"] = "No booking needed"
		return c
	}
	c["spaces"] = spacesText(r.SpacesLeft)
	if full {
		c["spaces_cls"] = "cb-spaces cb-full"
		c["cls"] = "cb-row is-full"
	}
	if calendarDays(today, startDay) >= s.BookingOpensDays {
		opens := startDay.AddDate(0, 0, -(s.BookingOpensDays - 1))
		c["note"] = "Booking opens " + opens.Format("Mon 2 Jan")
		return c
	}
	href := "/book?" + url.Values{"session": {id}}.Encode()
	if full {
		c["cls"] = "cb-row is-full is-waitlist"
		c["action_href"] = "/book?" + url.Values{"session": {id}, "step": {"waitlist"}}.Encode()
		c["action_label"] = "Waitlist"
		return c
	}
	c["action_href"] = href
	c["action_label"] = "Book"
	return c
}

// matches reports whether a row passes the visitor's filters.
func (q scheduleQuery) matches(r sessionRow, loc *time.Location) bool {
	if q.Class != "" && r.ClassID != q.Class {
		return false
	}
	if q.Instructor != "" && (r.InstructorID == nil || *r.InstructorID != q.Instructor) {
		return false
	}
	return q.Time == "" || timeOfDay(r.StartsAt.In(loc)) == q.Time
}

// filterRows keeps the rows that pass the filters.
func filterRows(rows []sessionRow, q scheduleQuery, loc *time.Location) []sessionRow {
	var out []sessionRow
	for _, r := range rows {
		if q.matches(r, loc) {
			out = append(out, r)
		}
	}
	return out
}

// option is one entry of a select, selected when sel.
type option struct {
	V     string `json:"v"`
	Label string `json:"label"`
	Sel   bool   `json:"sel"`
}

// options builds a select: "all" first, then the distinct id and name pairs.
func options(all string, names map[string]string, chosen string) []option {
	out := make([]option, 0, len(names)+1)
	for id, name := range names {
		out = append(out, option{V: id, Label: name, Sel: id == chosen})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].V < out[j].V
	})
	return append([]option{{V: "", Label: all, Sel: chosen == ""}}, out...)
}

// queryString is the filters as a query; day and week are added when set.
func queryString(q scheduleQuery, day string, week int) string {
	v := url.Values{}
	if day != "" {
		v.Set("day", day)
	}
	if week > 0 {
		v.Set("week", strconv.Itoa(week))
	}
	if q.Class != "" {
		v.Set("class", q.Class)
	}
	if q.Instructor != "" {
		v.Set("instructor", q.Instructor)
	}
	if q.Time != "" {
		v.Set("time", q.Time)
	}
	if len(v) == 0 {
		return "/schedule"
	}
	return "/schedule?" + v.Encode()
}

// buildSchedule is the content of the class_schedule section for the window
// of q.Week. rows are the whole unfiltered window; lastWeek is the last page.
func buildSchedule(rows []sessionRow, q scheduleQuery, s settings, lastWeek int, today, nowT time.Time) map[string]any {
	start := windowStart(today, q.Week)
	classes, instructors := map[string]string{}, map[string]string{}
	for _, r := range rows {
		classes[r.ClassID] = r.ClassName
		if r.InstructorID != nil && *r.InstructorID != "" {
			instructors[*r.InstructorID] = r.InstructorName
		}
	}
	kept := filterRows(rows, q, s.Loc)
	byDay := map[string][]map[string]any{}
	for _, r := range kept {
		d := r.StartsAt.In(s.Loc).Format(dayLayout)
		byDay[d] = append(byDay[d], rowContent(r, s, nowT))
	}

	tabs := []map[string]any{}
	days := []map[string]any{}
	for i := range 7 {
		d := start.AddDate(0, 0, i)
		date := d.Format(dayLayout)
		tabs = append(tabs, map[string]any{
			"label": d.Format("Mon 2"),
			"href":  queryString(q, date, 0),
			"on":    q.Day == date,
		})
		if q.Day != "" && q.Day != date {
			continue
		}
		dayRows := byDay[date]
		if dayRows == nil {
			dayRows = []map[string]any{}
		}
		days = append(days, map[string]any{
			"heading": d.Format("Monday 2 January"),
			"date":    date,
			"rows":    dayRows,
			"empty":   "Nothing scheduled",
		})
	}

	c := map[string]any{
		"title":           "Schedule",
		"tabs":            tabs,
		"days":            days,
		"class_opts":      options("All", classes, q.Class),
		"instructor_opts": options("All", instructors, q.Instructor),
		"time_opts": []option{
			{V: "", Label: "Any", Sel: q.Time == ""},
			{V: timeMorning, Label: "Morning", Sel: q.Time == timeMorning},
			{V: timeMidday, Label: "Midday", Sel: q.Time == timeMidday},
			{V: timeEvening, Label: "Evening", Sel: q.Time == timeEvening},
		},
		"week": q.Week,
		"day":  q.Day,
	}
	if q.Week > 0 {
		c["prev_href"] = queryString(q, "", q.Week-1)
	}
	if q.Week < lastWeek {
		c["next_href"] = queryString(q, "", q.Week+1)
	}
	if q.Day != "" {
		c["all_href"] = queryString(q, "", q.Week)
		c["all_label"] = "Whole week"
	}
	if len(kept) == 0 && q.filtered() {
		c["empty"] = "Nothing matches these filters."
		c["reset_href"] = "/schedule"
		c["reset_label"] = "Show all"
	}
	return c
}

// buildToday is the content of the class_today section: the classes still to
// come today, at most six.
func buildToday(rows []sessionRow, s settings, nowT time.Time) map[string]any {
	today := nowT.In(s.Loc).Format(dayLayout)
	list := []map[string]any{}
	for _, r := range rows {
		if len(list) == maxTodayRows {
			break
		}
		if r.StartsAt.After(nowT) && r.StartsAt.In(s.Loc).Format(dayLayout) == today {
			list = append(list, rowContent(r, s, nowT))
		}
	}
	return map[string]any{
		"title":      "Today",
		"rows":       list,
		"more_href":  "/schedule",
		"more_label": "Full schedule",
		"empty":      "No more classes today",
	}
}
