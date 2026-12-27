package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichEvents) }

const (
	maxEventNodes = 50
	schedulePage  = "class-booking-page"
	scheduleSlug  = "schedule"
)

// enrichEvents is the one jsonld.enrich filter. Space and location entries go
// to enrichRoomEntry (jsonld_rooms.go). Otherwise it adds Event nodes under subjectOf of the document of the
// schedule page (every listed session of the default week) and of a class
// entry (name, start and place of the next seven days: the page is cached, so
// nothing that changes with a booking). The document is copied, never
// changed; a document that has subjectOf, an unrelated document or a panic returns
// the input as it came. A host error returns it too and is logged; on a class
// entry it is also returned, so the host does not cache the page without the
// events. The schedule is never cached, so there it is only logged.
func enrichEvents(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	if d.Entity.SchemaSlug == spaceSchema || d.Entity.SchemaSlug == locationSchema {
		return enrichRoomEntry(d)
	}
	isSchedule := d.Entity.SchemaSlug == schedulePage && d.Entity.Slug == scheduleSlug || plainSchedulePage(d)
	isClass := d.Entity.SchemaSlug == classSchema && entryIDRe.MatchString(d.Entity.ID)
	if !isSchedule && !isClass {
		return d, nil
	}
	if _, has := d.Doc["subjectOf"]; has {
		return d, nil
	}
	s, err := loadSettings()
	if err != nil {
		logStep("jsonld settings", err)
		return d, classOnly(isClass, err)
	}
	var nodes []any
	if isSchedule {
		nowT := now().In(s.Loc)
		start := time.Date(nowT.Year(), nowT.Month(), nowT.Day(), 0, 0, 0, 0, s.Loc)
		rows, _, err := loadWindow(start, start.AddDate(0, 0, 7))
		if err != nil {
			logStep("jsonld sessions", err)
			return d, nil
		}
		base := strings.TrimRight(d.BaseURL, "/")
		for _, r := range rows {
			if len(nodes) == maxEventNodes {
				break
			}
			nodes = append(nodes, scheduleEvent(r, s, base, nowT))
		}
	} else {
		rows, err := loadUpcoming("class_id", d.Entity.ID, maxEventNodes)
		if err != nil {
			logStep("jsonld sessions", err)
			return d, err
		}
		for _, r := range rows {
			nodes = append(nodes, classEvent(r, s))
		}
	}
	if len(nodes) == 0 {
		return d, nil
	}
	doc := make(map[string]any, len(d.Doc)+1)
	for k, v := range d.Doc {
		doc[k] = v
	}
	doc["subjectOf"] = nodes
	d.Doc = doc
	return d, nil
}

// plainSchedulePage reports a plain page served at /schedule. The path of the
// document url decides; without one the slug does. A locale-prefixed
// /xx/schedule never matches, the schedule is not rendered there.
func plainSchedulePage(d sdk.JSONLDDoc) bool {
	if d.Entity.SchemaSlug != "page" {
		return false
	}
	if raw, ok := d.Doc["url"].(string); ok && raw != "" {
		u, err := url.Parse(raw)
		return err == nil && strings.TrimRight(u.Path, "/") == "/"+scheduleSlug
	}
	return d.Entity.Slug == scheduleSlug
}

// place is where a class takes place: the studio and the room, no address.
func place(s settings, room string) map[string]any {
	name := room
	if s.StudioName != "" {
		name = s.StudioName + ", " + room
	}
	return map[string]any{"@type": "Place", "name": name}
}

// classEvent is the Event of a class page: only what stays true while the
// page is cached.
func classEvent(r sessionRow, s settings) map[string]any {
	return map[string]any{
		"@type":     "Event",
		"name":      r.ClassName,
		"startDate": r.StartsAt.In(s.Loc).Format(time.RFC3339),
		"location":  place(s, r.RoomName),
	}
}

// scheduleEvent is the Event of one listed session. base is the site address
// without a trailing slash; the offer gets a link only when it is absolute.
func scheduleEvent(r sessionRow, s settings, base string, nowT time.Time) map[string]any {
	e := classEvent(r, s)
	e["endDate"] = r.EndsAt.In(s.Loc).Format(time.RFC3339)
	status, availability := "https://schema.org/EventScheduled", "https://schema.org/SoldOut"
	if r.Status == "cancelled" {
		status = "https://schema.org/EventCancelled"
	} else if r.SpacesLeft > 0 && r.StartsAt.After(nowT) {
		availability = "https://schema.org/InStock"
	}
	e["eventStatus"] = status
	if s.StudioName != "" {
		e["organizer"] = map[string]any{"@type": "Organization", "name": s.StudioName}
	}
	offer := map[string]any{"@type": "Offer", "availability": availability}
	if isAbsoluteURL(base) {
		offer["url"] = base + "/book?" + url.Values{"session": {strconv.FormatInt(r.ID, 10)}}.Encode()
	}
	e["offers"] = offer
	return e
}

// isAbsoluteURL reports an http or https URL with a host.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}

// classOnly keeps a host failure for the page-cached class pages. The schedule
// is never cached, so an error there only counts as degraded in the host.
func classOnly(isClass bool, err error) error {
	if isClass {
		return err
	}
	return nil
}
