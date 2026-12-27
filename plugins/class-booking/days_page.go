package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The desk-day page, /day-pass: one section, day_picker, with a strip of dates
// the visitor ticks. The page is declared in page_paths, so the host serves it
// private and uncached; it still never prints arrival text (arrival.go).
//
// Content of the section day_picker (the contract with sections/day_picker.html):
//   empty (text only, nothing else) when no day rule is open.
//   Otherwise title, hours, room, price_line, notice, days [{iso, label, cls,
//   text, checked, disabled, waitlist_href}], summary (count and total, only
//   when a date is ticked), cancel_line, ft, csrf, guest (email field and
//   honeypot), can_hold, off_sale (text when no day pass is on sale).

const (
	pathDayPass = "/day-pass"
	typeDayPick = "day_picker"

	// maxDatesQuery bounds the dates query value that is read at all.
	maxDatesQuery = 256
)

// dayPassFilter fills the day_picker section of /day-pass. It fails open: a
// settings, session or database error, or a panic, leaves the page as it was.
func dayPassFilter(p sdk.PageContext) (out sdk.PageContext) {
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
	sess, cookies, err := currentCustomer(p.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("page session", err)
		return p
	}
	key, err := signingKey()
	if err != nil {
		logStep("page key", err)
		return p
	}
	content, err := dayPickerContent(p.Query, sess, s, key, now())
	if err != nil {
		logStep("page days", err)
		return p
	}
	out = placeSection(p, typeDayPick, content)
	if len(cookies) > 0 {
		out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	}
	return out
}

// dayRuleSQL is the day rule the strip sells: the lowest-id active one, with its
// room (the room dayRoom answers).
const dayRuleSQL = `SELECT (SELECT jsonb_build_object('title', COALESCE(NULLIF(r.title, ''), NULLIF(r.class_name, ''), 'Desk day'), 'room', rm.name,
    'start', r.start_local, 'minutes', r.duration_minutes, 'cancel_hours', r.cancel_hours)
  FROM cb_rules r JOIN cb_rooms rm ON rm.id = r.room_id WHERE r.kind = 'day' AND r.active ORDER BY r.id LIMIT 1)`

// daysStripSQL is the day sessions of room $1 from date $2 up to, not
// including, date $3, one row each, with the spaces left and whether customer
// $4 (0 for none) holds or has booked it.
const daysStripSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', s.id, 'on', s.occurs_on, 'starts_at', s.starts_at, 'ends_at', s.ends_at,
    'left', ` + spacesLeftExpr + `,
    'mine', EXISTS (SELECT 1 FROM cb_bookings b WHERE b.session_id = s.id AND b.customer_id = $4::bigint
        AND (b.status = 'booked' OR (b.status = 'held' AND b.hold_expires_at > now())))) ORDER BY s.occurs_on), '[]'::jsonb)
  FROM cb_sessions s WHERE s.kind = 'day' AND s.room_id = $1::bigint AND s.status = 'scheduled' AND s.occurs_on >= $2::date AND s.occurs_on < $3::date`

// dayRule is what dayRuleSQL answers.
type dayRule struct {
	Title       string `json:"title"`
	Room        string `json:"room"`
	Start       string `json:"start"`
	Minutes     int    `json:"minutes"`
	CancelHours int    `json:"cancel_hours"`
}

// dayStripRow is one day session of daysStripSQL.
type dayStripRow struct {
	ID       int64     `json:"id"`
	On       string    `json:"on"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Left     int       `json:"left"`
	Mine     bool      `json:"mine"`
}

// dayPrice is the day pass on sale.
type dayPrice struct {
	Name       string `json:"name"`
	PriceCents int    `json:"price_cents"`
	Currency   string `json:"currency"`
}

// dayPickerNotices are the lines a refused hold sends the visitor back with
// (the e query key).
var dayPickerNotices = map[string]string{
	"dates":   "Pick between 1 and 14 days.",
	"closed":  "One of those days is not open any more. Pick again.",
	"product": "Day passes are not on sale yet.",
	"busy":    "Too many people are booking right now. Please try again in a moment.",
	"again":   "Please try again.",
	"email":   "Please check your email address.",
	"terms":   "Please accept the house rules to continue.",
}

// dayPickerContent reads the rule, the price and the strip and builds the
// section. A visitor sees the strip of s.DayStripDays days from today.
func dayPickerContent(q map[string]string, sess *customerSession, s settings, key []byte, at time.Time) (map[string]any, error) {
	var rule *dayRule
	if err := dbJSON(dayRuleSQL, &rule); err != nil {
		return nil, err
	}
	if rule == nil {
		return map[string]any{"empty": "No desk days are open yet."}, nil
	}
	room, err := dayRoom()
	if err != nil {
		return nil, err
	}
	product, err := dayProduct()
	if err != nil {
		return nil, err
	}
	var price *dayPrice
	if product != 0 {
		if err := dbJSON(`SELECT to_jsonb(x) FROM (SELECT name, price_cents, currency FROM cb_products WHERE id = $1::bigint) x`, &price, product); err != nil {
			return nil, err
		}
	}
	var customer int64
	if sess != nil {
		customer = sess.CustomerID
	}
	first := dayStart(at, s.Loc)
	end := first.AddDate(0, 0, s.DayStripDays)
	var rows []dayStripRow
	if err := dbJSON(daysStripSQL, &rows, room, first.Format(dayLayout), end.Format(dayLayout), customer); err != nil {
		return nil, err
	}
	return buildDayPicker(q, sess, s, key, at, *rule, price, rows), nil
}

// dayStart is local midnight of the day of t.
func dayStart(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

// pickedDates reads the dates query key: a comma list of at most
// maxHoldDates distinct valid dates, else none.
func pickedDates(q map[string]string) map[string]bool {
	raw := q["dates"]
	if raw == "" || len(raw) > maxDatesQuery {
		return nil
	}
	dates, ok := parseDates(url.Values{"dates": {raw}})
	if !ok {
		return nil
	}
	out := make(map[string]bool, len(dates))
	for _, d := range dates {
		out[d] = true
	}
	return out
}

// hoursLine is "08:00 to 19:00" for a rule's start and length.
func hoursLine(start string, minutes int) string {
	t, err := time.Parse("15:04", start)
	if err != nil {
		return ""
	}
	return start + " to " + t.Add(time.Duration(minutes)*time.Minute).Format("15:04")
}

// buildDayPicker builds the content of day_picker from what was read. It does
// no I/O. A date is ticked only when it can be held: a full, shut, past or
// already booked date is never submitted.
func buildDayPicker(q map[string]string, sess *customerSession, s settings, key []byte, at time.Time, rule dayRule, price *dayPrice, rows []dayStripRow) map[string]any {
	byDay := make(map[string]dayStripRow, len(rows))
	for _, r := range rows {
		byDay[r.On] = r
	}
	want := pickedDates(q)
	first := dayStart(at, s.Loc)
	days := make([]map[string]any, 0, s.DayStripDays)
	var picked []dayStripRow
	var fullDays []string
	for i := range s.DayStripDays {
		d := first.AddDate(0, 0, i)
		iso := d.Format(dayLayout)
		day := map[string]any{"iso": iso, "label": d.Format("Mon 2"), "checked": false, "disabled": true}
		r, ok := byDay[iso]
		var cls, text string
		switch {
		case !ok:
			cls, text = "is-shut", "Shut"
		case r.Mine:
			cls, text = "is-booked", "Booked"
		case !r.StartsAt.After(at):
			cls, text = "is-past", "Past"
		case r.Left <= 0:
			cls, text = "is-full", spacesText(r.Left)
			day["waitlist_href"] = bookPath(r.ID, "")
			if want[iso] {
				fullDays = append(fullDays, d.Format("Mon 2"))
			}
		default:
			cls, text = "is-free", spacesText(r.Left)
			day["disabled"] = false
			if want[iso] {
				cls += " is-picked"
				day["checked"] = true
				picked = append(picked, r)
			}
		}
		day["cls"], day["text"] = cls, text
		days = append(days, day)
	}
	c := map[string]any{
		"title": rule.Title, "hours": hoursLine(rule.Start, rule.Minutes), "room": rule.Room,
		"days": days, "ft": formToken(key), "can_hold": price != nil,
	}
	if price != nil {
		c["price_line"] = money(price.PriceCents, price.Currency) + " a day"
		if len(picked) > 0 {
			c["summary"] = strconv.Itoa(len(picked)) + " " + dayWord(len(picked)) + ", " + money(price.PriceCents*len(picked), price.Currency)
		}
	} else {
		c["off_sale"] = "Day passes are not on sale yet."
	}
	c["cancel_line"] = dayCancelLine(rule.CancelHours, picked, s)
	if sess != nil {
		c["csrf"] = sess.CSRF
	} else if !s.siteSignin() {
		c["guest"] = true
	}
	switch {
	case q["e"] == "full" && len(fullDays) > 0:
		c["notice"] = strings.Join(fullDays, ", ") + " is full."
		if len(fullDays) > 1 {
			c["notice"] = strings.Join(fullDays, ", ") + " are full."
		}
	case q["e"] == "full":
		c["notice"] = "One of those days is full."
	case dayPickerNotices[q["e"]] != "":
		c["notice"] = dayPickerNotices[q["e"]]
	}
	return c
}

func dayWord(n int) string {
	if n == 1 {
		return "day"
	}
	return "days"
}

// dayCancelLine says until when a day can be cancelled for free: for the
// first ticked date, "until 18:00 the day before" when that is the day before,
// else with the weekday; with nothing ticked, the rule's hours.
func dayCancelLine(hours int, picked []dayStripRow, s settings) string {
	if len(picked) == 0 {
		return "Free to cancel until " + hoursText(hours) + " before the day starts."
	}
	start := picked[0].StartsAt.In(s.Loc)
	deadline := start.Add(-time.Duration(hours) * time.Hour)
	when := deadline.Format("Mon 15:04")
	if dayStart(deadline, s.Loc).AddDate(0, 0, 1).Equal(dayStart(start, s.Loc)) {
		when = deadline.Format("15:04") + " the day before"
	} else if dayStart(deadline, s.Loc).Equal(dayStart(start, s.Loc)) {
		when = deadline.Format("15:04") + " that day"
	}
	return "Free to cancel until " + when + "."
}
