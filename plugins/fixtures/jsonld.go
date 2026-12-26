package main

import (
	"maps"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichMatch) }

const matchSchema = "match"

// eventStatusURL maps a match state to the schema.org EventStatusType.
func eventStatusURL(state string) string {
	switch state {
	case "postponed":
		return "https://schema.org/EventPostponed"
	case "cancelled", "abandoned":
		return "https://schema.org/EventCancelled"
	}
	return "https://schema.org/EventScheduled"
}

// enrichMatch turns the document of a match entry into a SportsEvent. Any
// other document returns at once, before a host call. The input is never
// changed. A panic returns the input. A database failure returns the input
// with the error: match pages are cached, and the host then keeps the page out
// of the cache instead of freezing it without its data.
func enrichMatch(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	if d.Entity.SchemaSlug != matchSchema || d.Entity.ID == "" || len(d.Entity.ID) > 64 {
		return d, nil
	}
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	rows, _, err := loadMatches(matchFilter{EntityID: d.Entity.ID, Mode: modeAny, Limit: 1})
	if err != nil {
		logWarn("fixtures: jsonld match: " + hostCode(err))
		return d, err
	}
	if len(rows) == 0 {
		return d, nil
	}
	r := rows[0]
	venue, err := loadVenue(r.VenueEntityID)
	if err != nil {
		logWarn("fixtures: jsonld venue: " + hostCode(err))
		return d, err
	}
	s := loadSettings()
	loc, _ := siteLocation(s)
	start := r.Kickoff.In(loc)
	doc := maps.Clone(d.Doc)
	if doc == nil {
		doc = map[string]any{}
	}
	doc["@type"] = "SportsEvent"
	doc["startDate"] = start.Format(time.RFC3339)
	doc["endDate"] = start.Add(time.Duration(s.DefaultDurationMinutes) * time.Minute).Format(time.RFC3339)
	doc["eventStatus"] = eventStatusURL(r.State)
	doc["homeTeam"] = map[string]any{"@type": "SportsTeam", "name": r.Home.Name}
	doc["awayTeam"] = map[string]any{"@type": "SportsTeam", "name": r.Away.Name}
	if name := firstNonEmpty(venue.Name, r.VenueText, r.VenueName); name != "" {
		place := map[string]any{"@type": "Place", "name": name}
		if isHTTPURL(venue.Attributes.MapURL) {
			place["hasMap"] = venue.Attributes.MapURL
		}
		doc["location"] = place
	}
	d.Doc = doc
	return d, nil
}
