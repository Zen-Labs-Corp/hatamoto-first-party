package main

import (
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// joinNote is what the card says instead of a join link kept for ticket holders.
const joinNote = "Join link: sent to ticket holders"

// hasJoinLink reports whether the event has an online link to join it.
func hasJoinLink(e Event) bool {
	return e.AttendanceMode != "offline" && isAbsoluteURL(e.OnlineURL)
}

// answerEventCard answers the "this event" source: one item for the page's own
// event, with everything the details card shows. An empty answer (no entity
// page, another content type, an unpublished or broken event) is not an error.
// Reference lookups stop once builderBudget is used; the text fields of the
// event cover a reference that is missing.
func answerEventCard(q sdk.BuilderDataQuery, entityID string) sdk.BuilderDataResult {
	res := sdk.BuilderDataResult{ID: q.ID}
	if entityID == "" {
		return res
	}
	deadline := clock().Add(builderBudget)
	inBudget := func() bool { return clock().Before(deadline) }

	s := loadSettings()
	var raw entityDTO
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": entityID}, &raw); err != nil || !s.accepts(raw.SchemaSlug) {
		return res
	}
	ev, ok := eventFromEntity(raw, s)
	if !ok {
		return res
	}
	loc := dateLocation(ev, s.location())

	name, address, city := ev.Venue, ev.Address, ev.VenueCity
	var venue *Venue
	if inBudget() {
		name, address, city, venue = venueOrText(ev)
	}
	where := joinNonEmpty(name, address, city)

	attrs := map[string]string{}
	// An item holds at most sdk.MaxBuilderDataAttrs keys: a full card keeps
	// the first ones set and leaves the rest out.
	set := func(k, v string) {
		if v = capString(v); v != "" && len(attrs) < sdk.MaxBuilderDataAttrs {
			attrs[k] = v
		}
	}
	when := formatWhen(ev.Start, ev.End, ev.HasEnd, ev.AllDay, s.DateFormat, loc, now())
	if !ev.AllDay {
		when += " (" + loc.String() + ")"
	}
	set("when", when)
	set("status", statusLabel(ev.EventStatus))
	at := now()
	avail := effectiveAvailability(ev, at)
	if ev.EventStatus != "cancelled" {
		set("ticket_availability", avail)
		set("availability_label", availabilityLabel(ev, s, loc, at))
	}
	if !ev.OnSaleAt.IsZero() {
		set("on_sale_at", ev.OnSaleAt.In(loc).Format(time.RFC3339))
	}
	set("lineup", lineupText(ev))
	set("previous_when", previousWhen(ev, s, loc, at))
	set("venue", where)
	var venuePage, organizerPage, seriesPage string
	if venue != nil {
		set("venue_url", venue.URL)
		venuePage = pagePath(pageVenue, venue.Slug)
	}
	set("price", priceText(ev))
	if hasJoinLink(ev) {
		if ev.JoinPublic {
			set("online_url", ev.OnlineURL)
		} else {
			set("online_note", joinNote)
		}
	}
	if video, zoom := embedFor(ev.EmbedURL); video != "" {
		set("embed_url", video)
	} else if zoom != "" && ev.JoinPublic {
		set("zoom_url", zoom)
	} else if zoom != "" && !ev.JoinPublic && attrs["online_note"] == "" {
		set("online_note", joinNote)
	}
	cancelled := ev.EventStatus == "cancelled"
	if avail != "sold_out" && !cancelled {
		set("ticket_url", ev.TicketURL)
	}

	item := sdk.BuilderDataItem{
		Title:       capString(ev.Name),
		URL:         capString(raw.URL),
		Excerpt:     capString(ev.Description),
		Image:       capString(ev.Image),
		PublishedAt: ev.Start.UTC().Format(time.RFC3339),
	}
	if len(ev.OrganizerIDs) > 0 && inBudget() {
		if o, ok := loadOrganizer(ev.OrganizerIDs[0]); ok {
			item.Author, item.AuthorURL = capString(o.Name), capString(o.Website)
			if o.ShowContact {
				set("organizer_email", o.Email)
			}
			organizerPage = pagePath(pageOrganizer, o.Slug)
		}
	}
	if ev.SeriesID != "" && inBudget() {
		if sr, ok := loadSeries(ev.SeriesID); ok {
			set("series", sr.Name)
			set("series_url", sr.URL)
			seriesPage = pagePath(pageSeries, sr.Slug)
		}
	}
	if len(ev.CategoryIDs) > 0 && inBudget() {
		item.Category = capString(loadCategoryName(ev.CategoryIDs[0]))
	}

	if !cancelled {
		links := calendarLinks(ev, loc, where, ev.Description)
		set("ics_url", links.ICS)
		set("google_url", links.Google)
		set("outlook_url", links.Outlook)
		set("yahoo_url", links.Yahoo)
	}

	if s.ShowMap && inBudget() {
		set("map_url", mapURL(venue, ev))
	}
	// Links to this plugin's pages come last: on a card that is already full
	// the pages go, never an existing key.
	set("venue_page", venuePage)
	set("organizer_page", organizerPage)
	set("series_page", seriesPage)
	item.Attrs = attrs
	res.Items = []sdk.BuilderDataItem{item}
	return res
}

// loadCategoryName is the name of a published category entity, empty when it
// cannot be read.
func loadCategoryName(id string) string {
	raw, _, ok := loadRef(id)
	if !ok {
		return ""
	}
	return raw.Name
}

func statusLabel(status string) string {
	switch status {
	case "cancelled":
		return "Cancelled"
	case "postponed":
		return "Postponed"
	case "rescheduled":
		return "Rescheduled"
	}
	return "Scheduled"
}

// priceText is the price as the editor wrote it, else the amount and
// currency; "Free" for an amount of zero.
func priceText(e Event) string {
	switch {
	case e.Price != "":
		return e.Price
	case e.PriceAmount == nil:
		return ""
	case *e.PriceAmount == 0:
		return "Free"
	}
	return strings.TrimSpace(strconv.FormatFloat(*e.PriceAmount, 'f', -1, 64) + " " + e.Currency)
}

// mapURL is the OpenStreetMap link of the venue: its own coordinates, else the
// cached lookup of its address. Empty when the position is not known.
func mapURL(v *Venue, e Event) string {
	var lat, lon float64
	var ok bool
	var vv Venue
	if v != nil {
		vv = *v
		if v.Lat != nil && v.Lon != nil {
			lat, lon, ok = *v.Lat, *v.Lon, true
		}
	}
	if !ok {
		lat, lon, ok = cachedCoords(addressOf(vv, e))
	}
	if !ok {
		return ""
	}
	la, lo := strconv.FormatFloat(lat, 'f', 5, 64), strconv.FormatFloat(lon, 'f', 5, 64)
	return "https://www.openstreetmap.org/?mlat=" + la + "&mlon=" + lo + "#map=16/" + la + "/" + lo
}

// pagePath is the path of a venue, organizer or series page; empty when the
// entity has no usable slug.
func pagePath(kind, slug string) string {
	if !fileSlugRe.MatchString(slug) {
		return ""
	}
	return "/p/event-calendar/" + kind + "/" + slug
}
