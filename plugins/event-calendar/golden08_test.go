package main

import (
	"reflect"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// golden08Event is a 0.8 event: a postponed show with a ticket link and a price, none of the 0.9 fields.
const golden08Event = `{"id":"g1","schema_slug":"calendar-event","slug":"harbour-night","name":"Harbour Night","status":"published","url":"https://example.org/events/harbour-night",
 "attributes":{"start_at":"2027-02-14T19:00:00Z","end_at":"2027-02-14T21:30:00Z","time_zone":"UTC","event_status":"postponed","image":"/media/harbour.jpg","description":"An evening by the water.",
 "venue_name":"Chapel Hall","venue_address":"1 Mill Street","venue_city":"Leeds",
 "ticket_url":"https://example.org/tickets","price_amount":18,"currency":"GBP"}}`

func freezeGolden08(t *testing.T) {
	t.Helper()
	old := now
	now = func() time.Time { return time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = old })
}

func TestToItemGolden08(t *testing.T) {
	freezeGolden08(t)
	(&fakeHost{entities: []string{golden08Event}}).install(t)
	got := runBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "u", Source: sourceUpcoming}}})
	want := []sdk.BuilderDataItem{{
		Title: "Harbour Night", URL: "https://example.org/events/harbour-night", Excerpt: "An evening by the water.",
		Image: "/media/harbour.jpg", PublishedAt: "2027-02-14T19:00:00Z",
		Attrs: map[string]string{
			"all_day": "false", "end_at": "2027-02-14T21:30:00Z", "ics_url": "/p/event-calendar/event/harbour-night.ics",
			"start_at": "2027-02-14T19:00:00Z", "ticket_url": "https://example.org/tickets", "time_zone": "UTC",
			"venue_address": "1 Mill Street", "venue_name": "Chapel Hall", "when": "Sun 14 Feb 2027, 7:00 to 9:30 pm",
		},
	}}
	if !reflect.DeepEqual(got.Results[0].Items, want) {
		t.Fatalf("items = %+v\nwant %+v", got.Results[0].Items, want)
	}
}

func TestEventCardGolden08(t *testing.T) {
	freezeGolden08(t)
	cardHost(t, `{}`, golden08Event)
	want := []sdk.BuilderDataItem{{
		Title: "Harbour Night", URL: "https://example.org/events/harbour-night", Excerpt: "An evening by the water.",
		Image: "/media/harbour.jpg", PublishedAt: "2027-02-14T19:00:00Z",
		Attrs: map[string]string{
			"google_url":  "https://calendar.google.com/calendar/render?action=TEMPLATE&dates=20270214T190000Z%2F20270214T213000Z&details=An%20evening%20by%20the%20water.&location=Chapel%20Hall%2C%201%20Mill%20Street%2C%20Leeds&text=Harbour%20Night",
			"ics_url":     "/p/event-calendar/event/harbour-night.ics",
			"outlook_url": "https://outlook.live.com/calendar/0/deeplink/compose?body=An%20evening%20by%20the%20water.&enddt=2027-02-14T21%3A30%3A00Z&location=Chapel%20Hall%2C%201%20Mill%20Street%2C%20Leeds&path=%2Fcalendar%2Faction%2Fcompose&rru=addevent&startdt=2027-02-14T19%3A00%3A00Z&subject=Harbour%20Night",
			"price":       "18 GBP",
			"status":      "Postponed",
			"ticket_url":  "https://example.org/tickets",
			"venue":       "Chapel Hall, 1 Mill Street, Leeds",
			"when":        "Sun 14 Feb 2027, 7:00 to 9:30 pm (UTC)",
			"yahoo_url":   "https://calendar.yahoo.com/?desc=An%20evening%20by%20the%20water.&et=20270214T213000Z&in_loc=Chapel%20Hall%2C%201%20Mill%20Street%2C%20Leeds&st=20270214T190000Z&title=Harbour%20Night&v=60",
		},
	}}
	if got := runCard(t, "g1").Items; !reflect.DeepEqual(got, want) {
		t.Fatalf("items = %+v\nwant %+v", got, want)
	}
}

func TestEnrichGolden08(t *testing.T) {
	freezeGolden08(t)
	(&fakeHost{entities: []string{golden08Event}}).install(t)
	d := baseDoc()
	d.Entity.ID = "g1"
	want := map[string]any{
		"@context": "https://schema.org", "@type": "Event", "name": "Winter jazz night",
		"url":       "https://example.com/events/winter-jazz-night",
		"startDate": "2027-02-14T19:00:00Z", "endDate": "2027-02-14T21:30:00Z",
		"eventStatus":         "https://schema.org/EventPostponed",
		"eventAttendanceMode": "https://schema.org/OfflineEventAttendanceMode",
		"location":            map[string]any{"@type": "Place", "name": "Chapel Hall", "address": "1 Mill Street, Leeds"},
		"offers":              map[string]any{"@type": "Offer", "url": "https://example.org/tickets", "price": "18", "priceCurrency": "GBP"},
		"image":               "https://example.com/media/harbour.jpg",
	}
	if got := enrich(t, d).Doc; !reflect.DeepEqual(got, want) {
		t.Fatalf("doc = %v\nwant %v", got, want)
	}
}
