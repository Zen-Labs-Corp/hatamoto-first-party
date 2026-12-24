package main

import (
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrich) }

const maxSubEvents = 200

// enrich adds schedule data to the JSON-LD of a session (dates, performers,
// room, the main event as superEvent) and lists the sessions on the main
// event (subEvent). Keys the document already has are kept. It never fails:
// any problem returns the document unchanged.
func enrich(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	s := loadSettings()
	kind, ok := s.accepts(d.Entity.SchemaSlug)
	switch {
	case ok && kind == "session":
		return enrichSession(d, s), nil
	case !ok && s.MainEvent != "" && d.Entity.Slug == s.MainEvent:
		return enrichMainEvent(d, s), nil
	}
	return d, nil
}

// copyDoc returns a copy of the document with add, which sets a key only when
// the document has none.
func copyDoc(d sdk.JSONLDDoc) (doc map[string]any, add func(string, any)) {
	doc = make(map[string]any, len(d.Doc)+6)
	for k, v := range d.Doc {
		doc[k] = v
	}
	return doc, func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
}

func enrichSession(d sdk.JSONLDDoc, s settings) sdk.JSONLDDoc {
	if !entryIDRe.MatchString(d.Entity.ID) {
		return d
	}
	r, found, err := loadSession(d.Entity.ID)
	if err != nil || !found {
		return d
	}
	start, ok1 := localTime(r.Day, r.StartMin, s.location())
	end, ok2 := localTime(r.Day, r.EndMin, s.location())
	if !ok1 || !ok2 {
		return d
	}
	doc, add := copyDoc(d)
	if t, _ := doc["@type"].(string); !strings.HasSuffix(t, "Event") {
		doc["@type"] = "Event"
	}
	add("startDate", start.Format(time.RFC3339))
	add("endDate", end.Format(time.RFC3339))
	var people []any
	for _, sp := range r.Speakers {
		p := map[string]any{"@type": "Person", "name": sp.Name}
		if u := absoluteURL(d.BaseURL, sp.URL); u != "" {
			p["url"] = u
		}
		people = append(people, p)
	}
	if len(people) > 0 {
		add("performer", people)
	}
	var venue *entityDTO
	if s.MainEvent != "" {
		var e entityDTO
		if callHost(sdk.FnEntitiesGet, map[string]any{"slug": s.MainEvent}, &e) == nil && e.ID != "" && e.Status == "published" && e.ID != d.Entity.ID {
			if _, isOurs := s.accepts(e.SchemaSlug); !isOurs {
				venue = &e
			}
		}
	}
	var places []any
	if r.Room != "" {
		room, _ := s.roomIndex(r.Room)
		places = append(places, map[string]any{"@type": "Place", "name": room})
	}
	if venue != nil {
		name, _ := venue.Attributes["venue_name"].(string)
		address, _ := venue.Attributes["venue_address"].(string)
		if name = strings.TrimSpace(name); name != "" {
			place := map[string]any{"@type": "Place", "name": name}
			if address = strings.TrimSpace(address); address != "" {
				place["address"] = address
			}
			places = append(places, place)
		}
		sup := map[string]any{"@type": "Event", "name": venue.Name}
		if u := absoluteURL(d.BaseURL, venue.URL); u != "" {
			sup["url"] = u
		}
		add("superEvent", sup)
	}
	switch len(places) {
	case 0:
	case 1:
		add("location", places[0])
	default:
		add("location", places)
	}
	d.Doc = doc
	return d
}

func enrichMainEvent(d sdk.JSONLDDoc, s settings) sdk.JSONLDDoc {
	var rows []publicRow
	err := dbJSON(scheduleQuery(` AND s.kind = 'session'`, ` ORDER BY s.day, s.start_min, s.entry_id LIMIT 200`), &rows)
	if err != nil {
		return d
	}
	rows = pickLocale(rows, d.Entity.Locale)
	var subs []any
	for _, r := range rows {
		start, ok := localTime(r.Day, r.StartMin, s.location())
		if !ok || len(subs) >= maxSubEvents {
			continue
		}
		e := map[string]any{"@type": "Event", "name": r.Title, "startDate": start.Format(time.RFC3339)}
		if u := absoluteURL(d.BaseURL, r.URL); u != "" {
			e["url"] = u
		}
		subs = append(subs, e)
	}
	if len(subs) == 0 {
		return d
	}
	doc, add := copyDoc(d)
	add("subEvent", subs)
	d.Doc = doc
	return d
}

// absoluteURL resolves a site-relative path against base; empty when the
// result would not be an absolute http(s) URL.
func absoluteURL(base, ref string) string {
	switch {
	case ref == "":
		return ""
	case isAbsoluteURL(ref):
		return ref
	case strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//") && isAbsoluteURL(base):
		return strings.TrimRight(base, "/") + ref
	}
	return ""
}
