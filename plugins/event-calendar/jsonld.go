package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichEvent) }

// enrichEvent turns the JSON-LD of an event entity into an Event: it sets
// @type (keeping a specific one such as MusicEvent) and adds the keys the
// document does not already carry. Any problem returns the document unchanged.
func enrichEvent(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	s := loadSettings()
	if !s.accepts(d.Entity.SchemaSlug) || d.Entity.ID == "" {
		return d, nil
	}
	var raw entityDTO
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &raw); err != nil {
		return d, nil
	}
	e, ok := eventFromEntity(raw, s)
	if !ok {
		return d, nil
	}
	loc := dateLocation(e, s.location())
	doc := make(map[string]any, len(d.Doc)+8)
	for k, v := range d.Doc {
		doc[k] = v
	}
	switch t, _ := doc["@type"].(string); {
	case t != "Event" && strings.HasSuffix(t, "Event"): // a specific type the page already carries wins
	case slices.Contains(eventTypes, s.EventType):
		doc["@type"] = s.EventType
	default:
		doc["@type"] = "Event"
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
	add("startDate", isoTime(e.Start, e.AllDay, loc))
	if e.HasEnd {
		add("endDate", isoTime(e.End, e.AllDay, loc))
	}
	add("eventStatus", eventStatusURL(e.EventStatus))
	add("eventAttendanceMode", attendanceModeURL(e.AttendanceMode))
	if e.EventStatus == "rescheduled" && !e.PreviousStart.IsZero() {
		add("previousStartDate", isoTime(e.PreviousStart, e.AllDay, loc))
	}
	pageURL, _ := doc["url"].(string)
	if loc := locationOf(e, absoluteURL(d.BaseURL, pageURL)); loc != nil {
		add("location", loc)
	}
	if o, ok := loadOrganizer(firstID(e.OrganizerIDs)); ok {
		org := map[string]any{"@type": "Organization", "name": o.Name}
		if isAbsoluteURL(o.Website) {
			org["url"] = o.Website
		}
		if o.ShowContact && o.Email != "" {
			org["email"] = o.Email
		}
		add("organizer", org)
	}
	if p := performerOf(e, s); p != nil {
		add("performer", p)
	}
	// The offer is built whole: add never merges into one the page carries.
	avail := effectiveAvailability(e, now())
	offerURL := e.TicketURL
	if !isAbsoluteURL(offerURL) && avail == "free" {
		offerURL = absoluteURL(d.BaseURL, pageURL)
	}
	if isAbsoluteURL(offerURL) && e.EventStatus != "cancelled" {
		offer := map[string]any{"@type": "Offer", "url": offerURL}
		if e.PriceAmount != nil {
			offer["price"] = strconv.FormatFloat(*e.PriceAmount, 'f', -1, 64)
		} else if avail == "free" {
			offer["price"] = "0"
		}
		if e.Currency != "" {
			offer["priceCurrency"] = e.Currency
		}
		if u := availabilityURL(avail); u != "" {
			offer["availability"] = u
		}
		if !e.OnSaleAt.IsZero() {
			offer["validFrom"] = isoTime(e.OnSaleAt, false, loc)
		}
		add("offers", offer)
	}
	if img := absoluteURL(d.BaseURL, e.Image); img != "" {
		add("image", img)
	}
	d.Doc = doc
	return d, nil
}

// isoTime is an ISO 8601 date (all-day) or an RFC 3339 time in loc.
func isoTime(t time.Time, allDay bool, loc *time.Location) string {
	if allDay {
		return t.In(loc).Format("2006-01-02")
	}
	return t.In(loc).Format(time.RFC3339)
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

func firstID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// performerOf is the performer of the event: the lineup, else the performer
// name, else the site title. It is only printed for a lineup, a performer
// name or a chosen event type, so a plain 0.8 setup prints none (and does not
// ask for the site title). Nil when no name is known.
func performerOf(e Event, s settings) any {
	if len(e.Lineup) == 0 && s.PerformerName == "" && (s.EventType == "" || s.EventType == "Event") {
		return nil
	}
	kind := s.PerformerType
	if kind == "" {
		kind = "PerformingGroup"
	}
	names := e.Lineup
	if len(names) == 0 {
		name := s.PerformerName
		if name == "" {
			var info sdk.SiteInfo
			if callHost(sdk.FnSiteInfo, struct{}{}, &info) == nil {
				name = strings.TrimSpace(info.Title)
			}
		}
		if name == "" {
			return nil
		}
		names = []string{name}
	}
	var out []any
	for _, n := range names {
		out = append(out, map[string]any{"@type": kind, "name": n})
	}
	if len(out) == 1 {
		return out[0]
	}
	return out
}

// availabilityURL is the schema.org availability of a ticket availability.
func availabilityURL(avail string) string {
	switch avail {
	case "on_sale", "free":
		return "https://schema.org/InStock"
	case "few_left":
		return "https://schema.org/LimitedAvailability"
	case "sold_out":
		return "https://schema.org/SoldOut"
	case "not_yet":
		return "https://schema.org/PreOrder"
	}
	return ""
}

func eventStatusURL(status string) string {
	switch status {
	case "cancelled":
		return "https://schema.org/EventCancelled"
	case "postponed":
		return "https://schema.org/EventPostponed"
	case "rescheduled":
		return "https://schema.org/EventRescheduled"
	}
	return "https://schema.org/EventScheduled"
}

func attendanceModeURL(mode string) string {
	switch mode {
	case "online":
		return "https://schema.org/OnlineEventAttendanceMode"
	case "hybrid":
		return "https://schema.org/MixedEventAttendanceMode"
	}
	return "https://schema.org/OfflineEventAttendanceMode"
}

// locationOf is the event's location: a Place for a venue (a postal address
// and coordinates when a venue entity resolves, else the text address) and a
// VirtualLocation for an online or hybrid event with a link. Nil when the event
// has neither. A private join link is never published: the VirtualLocation
// then carries pageURL (the event's own absolute page), or no url when empty.
func locationOf(e Event, pageURL string) any {
	var places []any
	name, address, city, v := venueOrText(e)
	if name != "" {
		place := map[string]any{"@type": "Place", "name": name}
		if v != nil {
			addr := map[string]any{"@type": "PostalAddress"}
			for k, val := range map[string]string{"streetAddress": v.Address, "addressLocality": v.City,
				"addressRegion": v.Region, "postalCode": v.Postcode, "addressCountry": v.Country} {
				if val != "" {
					addr[k] = val
				}
			}
			if len(addr) > 1 {
				place["address"] = addr
			}
			if v.Lat != nil && v.Lon != nil {
				place["geo"] = map[string]any{"@type": "GeoCoordinates", "latitude": *v.Lat, "longitude": *v.Lon}
			}
		} else if a := joinNonEmpty(address, city); a != "" {
			place["address"] = a
		}
		places = append(places, place)
	}
	if hasJoinLink(e) {
		vl := map[string]any{"@type": "VirtualLocation"}
		if e.JoinPublic {
			vl["url"] = e.OnlineURL
		} else if pageURL != "" {
			vl["url"] = pageURL
		}
		places = append(places, vl)
	}
	switch len(places) {
	case 0:
		return nil
	case 1:
		return places[0]
	}
	return places
}
