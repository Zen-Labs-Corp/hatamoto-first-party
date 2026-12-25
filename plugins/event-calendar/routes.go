package main

import (
	"errors"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// feedFillBudget is how long the feed may spend reading event details the
// index does not keep.
const feedFillBudget = 2 * time.Second

var fileSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func init() { guest.OnHTTP(serve) }

// serve answers the public routes. It never returns a Go error and never
// puts host error text in a body.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	// Core mounts GET routes, which also match HEAD; it drops the body of a
	// HEAD answer itself.
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch r.Pattern {
		case "/events.ics":
			return serveFeed(r.Headers), nil
		case "/event/{file}":
			return serveEvent(r.PathValues["file"]), nil
		case "/api/events":
			return serveAPI(r.Query), nil
		case "/submit/token":
			return serveSubmitToken(), nil
		case "/admin/events":
			return serveEvents(r.User, r.Query), nil
		case "/admin/repeating":
			return serveRepeating(r.User, r.Query), nil
		case "/admin/submissions":
			return serveSubmissions(r.User, r.Query), nil
		case "/admin/imports":
			return serveImports(r.User, r.Query), nil
		case "/series/{slug}":
			return servePage(pageSeries, r.PathValues["slug"]), nil
		case "/venue/{slug}":
			return servePage(pageVenue, r.PathValues["slug"]), nil
		case "/organizer/{slug}":
			return servePage(pageOrganizer, r.PathValues["slug"]), nil
		}
	}
	if r.Method == http.MethodPost {
		switch r.Pattern {
		case "/submit":
			return serveSubmit(r), nil
		case "/admin/submissions/reject-all":
			return serveRejectAll(r.User), nil
		case "/admin/submissions/{id}/reject":
			return serveSubmissionAction(r.User, r.PathValues["id"], false), nil
		case "/admin/submissions/{id}/delete":
			return serveSubmissionAction(r.User, r.PathValues["id"], true), nil
		}
	}
	return plain(http.StatusNotFound, "not found"), nil
}

func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

func calendar(body, filename string) sdk.HTTPResponse {
	h := map[string]string{
		"Content-Type":  "text/calendar; charset=utf-8",
		"Cache-Control": "public, max-age=900",
	}
	if filename != "" {
		h["Content-Disposition"] = `inline; filename="` + filename + `"`
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: h, Body: body}
}

// feedHeaders are the headers every answer of the feed carries, a 304 too.
func feedHeaders(etag string, built time.Time) map[string]string {
	return map[string]string{
		"Cache-Control": "public, max-age=900",
		"ETag":          etag,
		"Last-Modified": built.UTC().Format(http.TimeFormat),
	}
}

// notModified reports whether the request's validators match the feed.
// If-None-Match wins (weak comparison: "*", a comma list, a W/ prefix is
// ignored); only without it, If-Modified-Since at or after the build time.
// h has lower-case keys.
func notModified(h map[string]string, etag string, built time.Time) bool {
	if inm, ok := h["if-none-match"]; ok {
		for _, t := range strings.Split(inm, ",") {
			t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
			if t == "*" || t == etag {
				return true
			}
		}
		return false
	}
	if ims, ok := h["if-modified-since"]; ok {
		if t, err := http.ParseTime(ims); err == nil && !built.Truncate(time.Second).After(t) {
			return true
		}
	}
	return false
}

// serveFeed is the upcoming events as one calendar, from the cache while it is
// fresh, with validators so a poller can be answered 304.
func serveFeed(h map[string]string) sdk.HTTPResponse {
	s := loadSettings()
	at := now()
	c, fresh, gen := readFeedCache(s, at)
	if !fresh {
		body, degraded, err := buildFeed(s, at)
		if err != nil {
			return plain(http.StatusServiceUnavailable, "unavailable")
		}
		c = cachedFeed{ETag: feedETag(body), Built: at.Unix(), Settings: settingsHash(s), Body: body}
		if !degraded { // a body that ran out of budget is never cached
			writeFeedCache(c, gen)
		}
	}
	built := time.Unix(c.Built, 0).UTC()
	if notModified(h, c.ETag, built) {
		return sdk.HTTPResponse{Status: http.StatusNotModified, Headers: feedHeaders(c.ETag, built)}
	}
	r := calendar(c.Body, "")
	maps.Copy(r.Headers, feedHeaders(c.ETag, built))
	return r
}

// buildFeed renders the upcoming events as one calendar. degraded is true
// when the fill budget ran out, so some details were left unread.
func buildFeed(s settings, at time.Time) (body string, degraded bool, err error) {
	upcoming, _, err := eventsFor(s, "", at, true, false, maxIndexRows, time.Time{})
	if err != nil {
		return "", false, err
	}
	deadline := clock().Add(feedFillBudget)
	var kept []Event
	venues, details := venueMemo{}, detailMemo{}
	prefillDetails(upcoming, s, deadline, details)
	prefillVenues(upcoming, deadline, venues)
	for _, e := range upcoming {
		if e, keep := fillDetails(e, s, deadline, venues, details); keep {
			kept = append(kept, e)
		}
	}
	degraded = !clock().Before(deadline)
	return writeCalendarWith(kept, at, s.location(), venues), degraded, nil
}

// serveEvent is one published event as a calendar, past ones included.
func serveEvent(file string) sdk.HTTPResponse {
	slug, ok := strings.CutSuffix(file, ".ics")
	if !ok || !fileSlugRe.MatchString(slug) {
		return notFound()
	}
	s := loadSettings()
	e, found, hostFailed := findEvent(s, slug)
	switch {
	case found:
		at := now()
		return calendar(writeCalendar(nextDates(e, s, at), at, s.location()), slug+".ics")
	case hostFailed:
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	return notFound()
}

// maxEventICSDates is how many upcoming dates a repeating event's own calendar
// file lists.
const maxEventICSDates = 12

// nextDates is the events to list in the calendar file of e: the event itself
// when it does not repeat or has no date left, else its next dates, each with
// the event's start as BaseStart so the UIDs match the feed. It works from the
// rule, so it needs no index.
func nextDates(e Event, s settings, at time.Time) []Event {
	if e.Repeat.Kind == "" || e.Repeat.Kind == "none" {
		return []Event{e}
	}
	loc := eventLocation(e, s)
	_, to := windowFor(at)
	occs := expand(e, loc, at, to, maxEventICSDates)
	if len(occs) == 0 {
		return []Event{e}
	}
	out := make([]Event, 0, len(occs))
	for _, o := range occs {
		d := e
		d.Start, d.End, d.HasEnd = indexTimes(o.Start.UTC(), o.End.UTC(), e.AllDay, e.TimeZone, loc)
		d.BaseStart = e.Start
		d.OccDay = o.Day
		out = append(out, d)
	}
	return out
}

// notFound is a 404 that may be cached briefly, so repeated probes of a
// missing event are absorbed in front of the plugin.
func notFound() sdk.HTTPResponse {
	r := plain(http.StatusNotFound, "not found")
	r.Headers["Cache-Control"] = "public, max-age=60"
	return r
}

// findEvent looks a root-level event up by slug. Only when the host has no
// such root-level event does it scan the list, which is how translated or
// nested events are reached; the scan stops at the first match. hostFailed is
// set when no answer could be had because the host failed.
func findEvent(s settings, slug string) (e Event, found, hostFailed bool) {
	if evs, err := queryEvents(indexQuery{Upcoming: true, Slug: slug, Limit: 1, Loc: s.location()}); err == nil && len(evs) > 0 && s.accepts(evs[0].SchemaSlug) {
		// the index finds the event; the entity gives its full details
		var raw entityDTO
		if callHost(sdk.FnEntitiesGet, map[string]any{"id": evs[0].ID}, &raw) == nil {
			if e, found = eventFromEntity(raw, s); found {
				return e, true, false
			}
		}
	}
	for _, slugType := range s.slugs() {
		var raw entityDTO
		err := callHost(sdk.FnEntitiesGet, map[string]any{
			"slug": slug, "parent_id": nil, "schema_slug": slugType,
		}, &raw)
		var he *sdk.HostError
		switch {
		case err == nil && raw.ID != "":
			if raw.SchemaSlug != "" && !s.accepts(raw.SchemaSlug) {
				return Event{}, false, false
			}
			e, found = eventFromEntity(raw, s)
			return e, found, false
		case err != nil && !(errors.As(err, &he) && he.Code == sdk.ErrNotFound):
			return Event{}, false, true
		}
	}
	lerr := eachEvent(s, time.Time{}, func(c Event) bool {
		if c.Slug == slug {
			e, found = c, true
		}
		return found
	})
	return e, found, lerr != nil
}
