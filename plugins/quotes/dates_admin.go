package main

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The admin side of the dates: the calendar view and the routes that hold,
// extend, release, close, reopen and queue a date. All of them answer 404
// while resource_type is empty.

const (
	maxCloseLabel = 80
	maxExtendDays = 90
)

// notifyHoldPlaced mails the customer that a date is held for them (set up
// with the hold mails in holds_cron.go; a var so a route test can silence it).
var notifyHoldPlaced = func(requestID int64, resource, day string, expires time.Time) {}

// holdExpiresAt is the end of the day hold_days after today at the site: the
// first instant of the next day in the site time zone.
func holdExpiresAt(s settings, at time.Time, zone string) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	t := at.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day()+s.Dates.HoldDays+1, 0, 0, 0, 0, loc)
}

// datesRoute runs fn for a signed-in user with dates on; anything else is
// refused or 404, with no database call.
func datesRoute(r sdk.HTTPRequest, fn func(sdk.HTTPRequest, settings) sdk.HTTPResponse) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	if !datesOn(s) {
		return notFound()
	}
	return fn(r, s)
}

func takenReply() sdk.HTTPResponse {
	return failReply(http.StatusConflict, "taken")
}

// dateFailure maps a guard error to a reply.
func dateFailure(err error) sdk.HTTPResponse {
	if err == errBadDate {
		return failReply(http.StatusBadRequest, "Pick a date inside the booking window.")
	}
	return unavailable()
}

// knownResource reports whether slug names a cached resource.
func knownResource(rs []resource, slug string) bool {
	for _, r := range rs {
		if r.Slug == slug {
			return true
		}
	}
	return false
}

// calendarSQL reads one month of dates with the request behind each, the
// queue of the month, the holds ending within a week and the feed scopes that
// have a token. $1 and $2 are the first and last day, $3 is now.
const calendarSQL = `SELECT jsonb_build_object(
  'cells', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', d.id, 'resource', d.resource, 'date', d.date, 'state', d.state,
      'parent_id', d.parent_id, 'request_id', d.request_id, 'expires_at', d.expires_at,
      'ref', COALESCE(q.prefix || q.number, ''), 'name', COALESCE(c.name, ''),
      'queue', (SELECT count(*) FROM date_queue dq WHERE dq.resource = d.resource AND dq.date = d.date)) ORDER BY d.date, d.resource)
    FROM dates d LEFT JOIN requests r ON r.id = d.request_id LEFT JOIN customers c ON c.id = r.customer_id
      LEFT JOIN quotes q ON q.request_id = r.id
    WHERE d.date BETWEEN $1::date AND $2::date), '[]'::jsonb),
  'queue', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', dq.id, 'resource', dq.resource, 'date', dq.date, 'position', dq.position,
      'request_id', dq.request_id, 'ref', COALESCE(q.prefix || q.number, ''), 'name', COALESCE(c.name, '')) ORDER BY dq.date, dq.resource, dq.position)
    FROM date_queue dq JOIN requests r ON r.id = dq.request_id LEFT JOIN customers c ON c.id = r.customer_id
      LEFT JOIN quotes q ON q.request_id = r.id
    WHERE dq.date BETWEEN $1::date AND $2::date), '[]'::jsonb),
  'lost', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', p.id, 'ref', COALESCE(q.prefix || q.number, ''), 'name', COALESCE(c.name, ''),
      'amount_minor', p.amount_minor, 'currency', p.currency, 'resource', COALESCE(q.date_resource, ''), 'date', q.date_on,
      'refunded', p.refunded_at IS NOT NULL) ORDER BY p.id)
    FROM payments p JOIN acceptances a ON a.id = p.acceptance_id JOIN quotes q ON q.id = a.quote_id
      JOIN requests r ON r.id = q.request_id JOIN customers c ON c.id = r.customer_id
    WHERE p.status = 'paid' AND (p.lost_date_at IS NOT NULL OR EXISTS (SELECT 1 FROM webhook_events w WHERE w.session_id = p.session_id AND w.outcome = 'lost_date'))),
    '[]'::jsonb),
  'ending', (SELECT count(*) FROM dates WHERE state = 'held' AND parent_id IS NULL AND expires_at <= $3::timestamptz + interval '7 days'),
  'tokens', COALESCE((SELECT jsonb_agg(COALESCE(resource, '')) FROM cal_tokens), '[]'::jsonb))`

type calendarCell struct {
	ID        int64      `json:"id"`
	Resource  string     `json:"resource"`
	Date      string     `json:"date"`
	State     string     `json:"state"`
	ParentID  *int64     `json:"parent_id"`
	RequestID *int64     `json:"request_id"`
	ExpiresAt *time.Time `json:"expires_at"`
	Ref       string     `json:"ref"`
	Name      string     `json:"name"`
	Queue     int        `json:"queue"`
}

// serveCalendar is GET /admin/calendar?month=YYYY-MM.
func serveCalendar(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		rs, err := ensureResources(s)
		if err != nil {
			return unavailable()
		}
		first := time.Date(siteDay(siteZone()).Year(), siteDay(siteZone()).Month(), 1, 0, 0, 0, 0, time.UTC)
		if v := queryValue(r, "month"); v != "" {
			m, ok := parseMonth(v)
			if !ok {
				return failReply(http.StatusBadRequest, "Check the month.")
			}
			first = m
		}
		last := first.AddDate(0, 1, -1)
		var raw struct {
			Cells  []calendarCell   `json:"cells"`
			Queue  []map[string]any `json:"queue"`
			Lost   []map[string]any `json:"lost"`
			Ending int              `json:"ending"`
			Tokens []string         `json:"tokens"`
		}
		at := now()
		if err := dbJSON(calendarSQL, &raw, first.Format(dateLayout), last.Format(dateLayout), at.UTC().Format(time.RFC3339Nano)); err != nil {
			return unavailable()
		}
		type cellOut struct {
			calendarCell
			DaysLeft *int `json:"days_left"`
		}
		cells := make([]cellOut, 0, len(raw.Cells))
		for _, c := range raw.Cells {
			o := cellOut{calendarCell: c}
			if c.State == "held" && c.ExpiresAt != nil {
				d := int(c.ExpiresAt.Sub(at).Hours()/24 + 0.999)
				if d < 0 {
					d = 0
				}
				o.DaysLeft = &d
			}
			cells = append(cells, o)
		}
		has := map[string]bool{}
		for _, t := range raw.Tokens {
			has[t] = true
		}
		feeds := []map[string]any{{"resource": "", "has_token": has[""]}}
		resources := make([]map[string]any, 0, len(rs))
		for _, res := range rs {
			covers := res.Covers
			if covers == nil {
				covers = []string{}
			}
			resources = append(resources, map[string]any{"slug": res.Slug, "name": res.Name, "capacity": res.Capacity,
				"exclusive": res.Exclusive, "covers": covers})
			feeds = append(feeds, map[string]any{"resource": res.Slug, "has_token": has[res.Slug]})
		}
		if raw.Queue == nil {
			raw.Queue = []map[string]any{}
		}
		if raw.Lost == nil {
			raw.Lost = []map[string]any{}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "month": first.Format(monthLayout), "resources": resources,
			"cells": cells, "queue": raw.Queue, "lost_dates": raw.Lost, "ending_this_week": raw.Ending, "feeds": feeds})
	})
}

type holdIn struct {
	Resource  string `json:"resource"`
	Date      string `json:"date"`
	RequestID int64  `json:"request_id"`
}

// holdContextSQL tells whether the request exists and the latest version
// sent for it (0 when none).
const holdContextSQL = `SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM requests WHERE id = $1::bigint),
  'version', COALESCE((SELECT max(v.version) FROM quote_versions v JOIN quotes q ON q.id = v.quote_id
    WHERE q.request_id = $1::bigint AND v.sent_at IS NOT NULL), 0))`

// serveDateHold is POST /admin/dates/hold.
func serveDateHold(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		var in holdIn
		if msg := decodeBody(r, &in); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
		rs, err := ensureResources(s)
		if err != nil {
			return unavailable()
		}
		if !knownResource(rs, in.Resource) || in.RequestID < 1 {
			return failReply(http.StatusBadRequest, "Pick a resource and a request.")
		}
		var ctx struct {
			Found   bool `json:"found"`
			Version int  `json:"version"`
		}
		if err := dbJSON(holdContextSQL, &ctx, in.RequestID); err != nil {
			return unavailable()
		}
		if !ctx.Found {
			return notFound()
		}
		expires := holdExpiresAt(s, now(), siteZone())
		ok, err := placeHold(s, in.Resource, in.Date, in.RequestID, ctx.Version, expires)
		if err != nil {
			return dateFailure(err)
		}
		if !ok {
			return takenReply()
		}
		notifyHoldPlaced(in.RequestID, in.Resource, in.Date, expires)
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "expires_at": expires.UTC().Format(time.RFC3339)})
	})
}

// serveDateExtend is POST /admin/dates/{id}/extend; the body {"days":n} is
// optional and defaults to hold_days.
func serveDateExtend(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		id, ok := pathID(r)
		if !ok {
			return notFound()
		}
		var in struct {
			Days int `json:"days"`
		}
		if strings.TrimSpace(r.Body) != "" {
			if msg := decodeBody(r, &in); msg != "" {
				return failReply(http.StatusBadRequest, msg)
			}
		}
		if in.Days == 0 {
			in.Days = s.Dates.HoldDays
		}
		if in.Days < 1 || in.Days > maxExtendDays {
			return failReply(http.StatusBadRequest, "Extend by 1 to 90 days.")
		}
		done, err := extendHold(id, in.Days)
		if err != nil {
			return unavailable()
		}
		if !done {
			return notFound()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

// heldRowSQL reads the resource and day of a main hold row.
const heldRowSQL = `SELECT COALESCE((SELECT jsonb_build_object('resource', resource, 'date', date) FROM dates
  WHERE id = $1::bigint AND state = 'held' AND parent_id IS NULL), 'null'::jsonb)`

// serveDateRelease is POST /admin/dates/{id}/release. The freed date goes to
// the next request in the queue.
func serveDateRelease(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		id, ok := pathID(r)
		if !ok {
			return notFound()
		}
		var row *struct {
			Resource string `json:"resource"`
			Date     string `json:"date"`
		}
		if err := dbJSON(heldRowSQL, &row, id); err != nil {
			return unavailable()
		}
		if row == nil {
			return notFound()
		}
		sessions := pendingSessions(id)
		done, err := releaseHold(id)
		if err != nil {
			return unavailable()
		}
		if !done {
			return notFound()
		}
		expireSessions(s, sessions, newDeadline(checkoutBudget))
		handOver(s, row.Resource, row.Date)
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

// serveDateClose is POST /admin/dates/close. An empty resource closes every
// resource that is free that day. The label is accepted for the screen and is
// not stored.
func serveDateClose(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		var in struct {
			Resource string `json:"resource"`
			Date     string `json:"date"`
			Label    string `json:"label"`
		}
		if msg := decodeBody(r, &in); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
		if utf8.RuneCountInString(in.Label) > maxCloseLabel {
			return failReply(http.StatusBadRequest, "The label is too long.")
		}
		rs, err := ensureResources(s)
		if err != nil {
			return unavailable()
		}
		if in.Resource != "" && !knownResource(rs, in.Resource) {
			return failReply(http.StatusBadRequest, "Pick a resource.")
		}
		done, err := closeDate(s, in.Resource, in.Date)
		if err != nil {
			return dateFailure(err)
		}
		if !done {
			return takenReply()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

// serveDateReopen is POST /admin/dates/{id}/reopen.
func serveDateReopen(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		id, ok := pathID(r)
		if !ok {
			return notFound()
		}
		done, err := reopenDate(id)
		if err != nil {
			return unavailable()
		}
		if !done {
			return notFound()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

// serveQueueAdd is POST /admin/queue.
func serveQueueAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		var in holdIn
		if msg := decodeBody(r, &in); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
		if !s.Dates.Queue {
			return failReply(http.StatusBadRequest, "The queue is off.")
		}
		rs, err := ensureResources(s)
		if err != nil {
			return unavailable()
		}
		if !knownResource(rs, in.Resource) || in.RequestID < 1 {
			return failReply(http.StatusBadRequest, "Pick a resource and a request.")
		}
		if err := checkDay(s, in.Date); err != nil {
			return dateFailure(err)
		}
		var ctx struct {
			Found bool `json:"found"`
		}
		if err := dbJSON(holdContextSQL, &ctx, in.RequestID); err != nil {
			return unavailable()
		}
		if !ctx.Found {
			return notFound()
		}
		done, err := queueAdd(in.Resource, in.Date, in.RequestID)
		if err != nil {
			return unavailable()
		}
		if !done {
			return takenReply()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

// serveQueueRemove is POST /admin/queue/{id}/remove.
func serveQueueRemove(r sdk.HTTPRequest) sdk.HTTPResponse {
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		id, ok := pathID(r)
		if !ok {
			return notFound()
		}
		done, err := queueRemove(id)
		if err != nil {
			return unavailable()
		}
		if !done {
			return notFound()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}
