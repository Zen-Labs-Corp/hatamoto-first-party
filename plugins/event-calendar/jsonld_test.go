package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func enrich(t *testing.T, d sdk.JSONLDDoc) sdk.JSONLDDoc {
	t.Helper()
	in, _ := json.Marshal(d)
	out, err := guest.Handle(sdk.JSONLDEnrich.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.JSONLDDoc
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

const evJazz = `{"id":"3f2a","schema_slug":"event","slug":"jazz","name":"Winter jazz night","status":"published",
 "attributes":{"start_at":"2027-02-14T19:00:00Z","end_at":"2027-02-14T21:30:00Z","venue_name":"The Blue Room","venue_address":"12 High St",
 "ticket_url":"https://tickets.example.com/jazz","image":"/media/jazz.jpg"}}`

func baseDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "3f2a", SchemaSlug: "event"},
		BaseURL: "https://example.com",
		Doc: map[string]any{
			"@context": "https://schema.org", "@type": "Thing", "name": "Winter jazz night",
			"url": "https://example.com/events/winter-jazz-night",
		},
	}
}

func TestEnrichGolden(t *testing.T) {
	(&fakeHost{entities: []string{evJazz}}).install(t)
	got := enrich(t, baseDoc())
	want := map[string]any{
		"@context": "https://schema.org", "@type": "Event", "name": "Winter jazz night",
		"url":       "https://example.com/events/winter-jazz-night",
		"startDate": "2027-02-14T19:00:00Z", "endDate": "2027-02-14T21:30:00Z",
		"eventStatus":         "https://schema.org/EventScheduled",
		"eventAttendanceMode": "https://schema.org/OfflineEventAttendanceMode",
		"location":            map[string]any{"@type": "Place", "name": "The Blue Room", "address": "12 High St"},
		"offers":              map[string]any{"@type": "Offer", "url": "https://tickets.example.com/jazz"},
		"image":               "https://example.com/media/jazz.jpg",
	}
	if !reflect.DeepEqual(got.Doc, want) {
		t.Fatalf("doc = %v\nwant %v", got.Doc, want)
	}
	if got.Entity.ID != "3f2a" || got.BaseURL != "https://example.com" {
		t.Errorf("entity/base_url changed: %+v", got)
	}
}

func TestEnrichKeepsExistingKeys(t *testing.T) {
	(&fakeHost{entities: []string{evJazz}}).install(t)
	d := baseDoc()
	loc := map[string]any{"@type": "Place", "name": "Mine"}
	d.Doc["startDate"] = "2030-01-01"
	d.Doc["location"] = loc
	d.Doc["image"] = "https://cdn.example.com/x.jpg"
	got := enrich(t, d)
	if got.Doc["startDate"] != "2030-01-01" || got.Doc["image"] != "https://cdn.example.com/x.jpg" || !reflect.DeepEqual(got.Doc["location"], loc) {
		t.Fatalf("doc = %v", got.Doc)
	}
	if got.Doc["endDate"] != "2027-02-14T21:30:00Z" || got.Doc["@type"] != "Event" {
		t.Errorf("missing keys not added: %v", got.Doc)
	}
	if d.Doc["@type"] != "Thing" {
		t.Error("input doc mutated")
	}
}

func TestEnrichAllDayAndZone(t *testing.T) {
	h := &fakeHost{entities: []string{`{"id":"a","schema_slug":"event","slug":"m","name":"M","status":"published",
	 "attributes":{"start_at":"2027-03-07","end_at":"2027-03-08","all_day":true}}`}}
	h.install(t)
	d := baseDoc()
	d.Entity.ID = "a"
	got := enrich(t, d)
	if got.Doc["startDate"] != "2027-03-07" || got.Doc["endDate"] != "2027-03-08" {
		t.Fatalf("doc = %v", got.Doc)
	}
	if _, ok := got.Doc["location"]; ok {
		t.Error("location without a venue")
	}
	if _, ok := got.Doc["offers"]; ok {
		t.Error("offers without a ticket url")
	}
}

func TestEnrichLeavesOtherThingsAlone(t *testing.T) {
	h := &fakeHost{entities: []string{evJazz}}
	h.install(t)
	d := baseDoc()
	d.Entity.SchemaSlug = "post"
	if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) || len(h.getCalls) != 0 {
		t.Fatalf("doc = %v, get calls %d", got.Doc, len(h.getCalls))
	}
}

func TestEnrichFailsOpen(t *testing.T) {
	d := baseDoc()
	(&fakeHost{getErr: errors.New("boom")}).install(t)
	if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) {
		t.Errorf("host error: doc = %v", got.Doc)
	}
	(&fakeHost{entities: []string{`{"id":"3f2a","schema_slug":"event","slug":"j","name":"J","status":"draft","attributes":{"start_at":"2027-01-01"}}`}}).install(t)
	if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) {
		t.Errorf("draft: doc = %v", got.Doc)
	}
	(&fakeHost{entities: []string{`{"id":"3f2a","schema_slug":"event","slug":"j","name":"J","status":"published","attributes":{"start_at":"soon"}}`}}).install(t)
	if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) {
		t.Errorf("bad start: doc = %v", got.Doc)
	}
}

func TestEnrichNilDoc(t *testing.T) {
	(&fakeHost{entities: []string{evJazz}}).install(t)
	d := baseDoc()
	d.Doc = nil
	got := enrich(t, d)
	if got.Doc["@type"] != "Event" || got.Doc["startDate"] != "2027-02-14T19:00:00Z" {
		t.Fatalf("doc = %v", got.Doc)
	}
}

func TestEnrichKeepsSpecificEventType(t *testing.T) {
	(&fakeHost{entities: []string{evJazz}}).install(t)
	d := baseDoc()
	d.Doc["@type"] = "MusicEvent"
	if got := enrich(t, d); got.Doc["@type"] != "MusicEvent" {
		t.Errorf("@type = %v", got.Doc["@type"])
	}
}

const (
	evHybrid = `{"id":"h1","schema_slug":"calendar-event","slug":"h","name":"Hybrid","status":"published",
 "attributes":{"start_at":"2027-02-14T19:00:00Z","event_status":"cancelled","attendance_mode":"hybrid","online_url":"https://example.org/join",
 "venue":["v1"],"organizers":["o1"],"ticket_url":"https://example.org/t","price_amount":12.5,"currency":"GBP"}}`
	venueDoc = `{"id":"v1","schema_slug":"calendar-venue","name":"Old Mill","status":"published",
 "attributes":{"address":"12 High St","city":"Leeds","postcode":"LS1","latitude":53.8,"longitude":-1.55}}`
	orgDoc = `{"id":"o1","schema_slug":"calendar-organizer","name":"Jazz Society","status":"published",
 "attributes":{"email":"hi@example.org","website":"https://example.org"}}`
)

func TestEnrichStatusVenueOrganizerOffers(t *testing.T) {
	(&fakeHost{entities: []string{evHybrid, venueDoc, orgDoc}}).install(t)
	d := baseDoc()
	d.Entity = sdk.EntityRef{ID: "h1", SchemaSlug: "calendar-event"}
	doc := enrich(t, d).Doc
	if doc["eventStatus"] != "https://schema.org/EventCancelled" {
		t.Errorf("eventStatus = %v", doc["eventStatus"])
	}
	if doc["eventAttendanceMode"] != "https://schema.org/MixedEventAttendanceMode" {
		t.Errorf("mode = %v", doc["eventAttendanceMode"])
	}
	wantLoc := []any{
		map[string]any{"@type": "Place", "name": "Old Mill",
			"address": map[string]any{"@type": "PostalAddress", "streetAddress": "12 High St", "addressLocality": "Leeds", "postalCode": "LS1"},
			"geo":     map[string]any{"@type": "GeoCoordinates", "latitude": 53.8, "longitude": -1.55}},
		map[string]any{"@type": "VirtualLocation", "url": "https://example.org/join"},
	}
	if !reflect.DeepEqual(doc["location"], wantLoc) {
		t.Errorf("location = %v", doc["location"])
	}
	wantOrg := map[string]any{"@type": "Organization", "name": "Jazz Society", "url": "https://example.org"}
	if !reflect.DeepEqual(doc["organizer"], wantOrg) {
		t.Errorf("organizer = %v", doc["organizer"])
	}
	wantOffer := map[string]any{"@type": "Offer", "url": "https://example.org/t", "price": "12.5", "priceCurrency": "GBP"}
	if !reflect.DeepEqual(doc["offers"], wantOffer) {
		t.Errorf("offers = %v", doc["offers"])
	}
}

func TestEnrichPostponedOnlineAndBrokenRefs(t *testing.T) {
	(&fakeHost{entities: []string{`{"id":"x","schema_slug":"calendar-event","slug":"x","name":"X","status":"published",
 "attributes":{"start_at":"2027-02-14T19:00:00Z","event_status":"postponed","attendance_mode":"online","online_url":"https://example.org/join","venue":["gone"],"organizers":["gone"]}}`}}).install(t)
	d := baseDoc()
	d.Entity = sdk.EntityRef{ID: "x", SchemaSlug: "calendar-event"}
	doc := enrich(t, d).Doc
	if doc["eventStatus"] != "https://schema.org/EventPostponed" || doc["eventAttendanceMode"] != "https://schema.org/OnlineEventAttendanceMode" {
		t.Errorf("doc = %v", doc)
	}
	if !reflect.DeepEqual(doc["location"], map[string]any{"@type": "VirtualLocation", "url": "https://example.org/join"}) {
		t.Errorf("location = %v", doc["location"])
	}
	if _, ok := doc["organizer"]; ok {
		t.Error("organizer from a missing ref")
	}
}

func TestEnrichGate(t *testing.T) {
	h := &fakeHost{entities: []string{evJazz, evHybrid, venueDoc, orgDoc}}
	h.install(t)
	d := baseDoc()
	d.Entity.SchemaSlug = "page"
	if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) || len(h.getCalls) != 0 {
		t.Fatalf("page was enriched: %v", got.Doc)
	}
	for _, c := range []struct{ id, slug string }{{"3f2a", "event"}, {"h1", "calendar-event"}} {
		d.Entity = sdk.EntityRef{ID: c.id, SchemaSlug: c.slug}
		if got := enrich(t, d); got.Doc["@type"] != "Event" {
			t.Errorf("%s not enriched: %v", c.slug, got.Doc)
		}
	}
}

// A timed event with its own zone carries that zone's offset (BST here), not Z.
func TestEnrichUsesTheEventZoneOffset(t *testing.T) {
	doc := `{"id":"3f2a","schema_slug":"event","slug":"summer","name":"Summer","status":"published",
 "attributes":{"start_at":"2027-07-10T18:00:00Z","end_at":"2027-07-10T20:30:00Z","time_zone":"Europe/London"}}`
	(&fakeHost{entities: []string{doc}}).install(t)
	got := enrich(t, baseDoc())
	if got.Doc["startDate"] != "2027-07-10T19:00:00+01:00" || got.Doc["endDate"] != "2027-07-10T21:30:00+01:00" {
		t.Errorf("dates = %v, %v", got.Doc["startDate"], got.Doc["endDate"])
	}
}

func TestLocationOfTextVenueKeepsTheCity(t *testing.T) {
	(&fakeHost{}).install(t)
	got := locationOf(Event{Venue: "Town hall", Address: "1 High St", VenueCity: "Leeds"}, "")
	want := map[string]any{"@type": "Place", "name": "Town hall", "address": "1 High St, Leeds"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("location = %v", got)
	}
}

func TestEnrichOrganizerEmailNeedsShowContact(t *testing.T) {
	for name, c := range map[string]struct {
		attr string
		want bool
	}{"missing": {"", false}, "false": {`"show_contact":false,`, false}, "true": {`"show_contact":true,`, true}} {
		org := strings.Replace(orgDoc, `"attributes":{`, `"attributes":{`+c.attr, 1)
		(&fakeHost{entities: []string{evHybrid, venueDoc, org}}).install(t)
		d := baseDoc()
		d.Entity = sdk.EntityRef{ID: "h1", SchemaSlug: "calendar-event"}
		o, _ := enrich(t, d).Doc["organizer"].(map[string]any)
		if _, has := o["email"]; has != c.want {
			t.Errorf("%s: email present = %v, want %v (%v)", name, has, c.want, o)
		}
	}
}

func TestEnrichJoinLinkPrivate(t *testing.T) {
	const page = "https://example.com/events/winter-jazz-night"
	for name, c := range map[string]struct {
		attr    string
		docURL  any // nil keeps baseDoc's absolute page URL
		wantURL string
	}{
		"missing":          {"", nil, "https://example.org/join"},
		"public":           {`"join_link_public":true,`, nil, "https://example.org/join"},
		"private":          {`"join_link_public":false,`, nil, page},
		"private relative": {`"join_link_public":false,`, "/events/winter-jazz-night", page},
		"private no url":   {`"join_link_public":false,`, "", ""},
		"private junk":     {`"join_link_public":"no",`, nil, page},
	} {
		ev := `{"id":"x","schema_slug":"calendar-event","slug":"x","name":"X","status":"published",
 "attributes":{` + c.attr + `"start_at":"2027-02-14T19:00:00Z","attendance_mode":"online","online_url":"https://example.org/join"}}`
		(&fakeHost{entities: []string{ev}}).install(t)
		d := baseDoc()
		d.Entity = sdk.EntityRef{ID: "x", SchemaSlug: "calendar-event"}
		if c.docURL != nil {
			d.Doc["url"] = c.docURL
		}
		want := map[string]any{"@type": "VirtualLocation"}
		if c.wantURL != "" {
			want["url"] = c.wantURL
		}
		got := enrich(t, d).Doc["location"]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: location = %v, want %v", name, got, want)
		}
	}
}

// ldHost installs a fake host with the given settings JSON and site title (an
// empty title makes site.info fail) and returns the host functions it saw.
func ldHost(t *testing.T, settingsJSON, siteTitle string, entities ...string) *[]string {
	t.Helper()
	(&fakeHost{entities: entities}).install(t)
	var seen []string
	inner := callHost
	callHost = func(fn string, args, out any) error {
		seen = append(seen, fn)
		switch fn {
		case "settings.get":
			return jsonInto(settingsJSON, out)
		case "site.info":
			if siteTitle == "" {
				return errors.New("phase denied")
			}
			return jsonInto(`{"title":"`+siteTitle+`"}`, out)
		}
		return inner(fn, args, out)
	}
	return &seen
}

func showDoc(t *testing.T, id string) sdk.JSONLDDoc {
	t.Helper()
	d := baseDoc()
	d.Entity = sdk.EntityRef{ID: id, SchemaSlug: "calendar-event"}
	return d
}

const evShow = `{"id":"s1","schema_slug":"calendar-event","slug":"show","name":"Show","status":"published",
 "attributes":{"start_at":"2099-02-14T19:00:00Z","event_status":"rescheduled","previous_start_at":"2099-02-07T19:00:00Z",
 "ticket_url":"https://tickets.example.com/show","price_amount":18,"currency":"GBP","ticket_availability":"few_left","on_sale_at":"2098-12-01T10:00:00Z",
 "lineup":["Pale Harbour Club","Tin Moth"]}}`

func TestEnrichMusicEventShow(t *testing.T) {
	ldHost(t, `{"event_type":"MusicEvent","performer_type":"MusicGroup"}`, "Site", evShow)
	doc := enrich(t, showDoc(t, "s1")).Doc
	want := map[string]any{
		"@context": "https://schema.org", "@type": "MusicEvent", "name": "Winter jazz night",
		"url":       "https://example.com/events/winter-jazz-night",
		"startDate": "2099-02-14T19:00:00Z", "previousStartDate": "2099-02-07T19:00:00Z",
		"eventStatus":         "https://schema.org/EventRescheduled",
		"eventAttendanceMode": "https://schema.org/OfflineEventAttendanceMode",
		"performer": []any{
			map[string]any{"@type": "MusicGroup", "name": "Pale Harbour Club"},
			map[string]any{"@type": "MusicGroup", "name": "Tin Moth"},
		},
		"offers": map[string]any{
			"@type": "Offer", "url": "https://tickets.example.com/show", "price": "18", "priceCurrency": "GBP",
			"availability": "https://schema.org/LimitedAvailability", "validFrom": "2098-12-01T10:00:00Z",
		},
	}
	if !reflect.DeepEqual(doc, want) {
		t.Fatalf("doc = %v\nwant %v", doc, want)
	}
}

func TestEnrichAvailabilityValues(t *testing.T) {
	for value, want := range map[string]string{
		"on_sale": "InStock", "few_left": "LimitedAvailability", "sold_out": "SoldOut", "not_yet": "PreOrder", "free": "InStock",
	} {
		ent := `{"id":"a1","schema_slug":"calendar-event","slug":"a","name":"A","status":"published","attributes":{"start_at":"2099-02-14T19:00:00Z","ticket_url":"https://tickets.example.com/a","ticket_availability":"` + value + `"}}`
		ldHost(t, `{}`, "", ent)
		offer, _ := enrich(t, showDoc(t, "a1")).Doc["offers"].(map[string]any)
		if offer["availability"] != "https://schema.org/"+want || offer["url"] != "https://tickets.example.com/a" {
			t.Errorf("%s: offer = %v", value, offer)
		}
	}
}

func TestEnrichSoldOutKeepsOfferURL(t *testing.T) {
	ent := `{"id":"a1","schema_slug":"calendar-event","slug":"a","name":"A","status":"published","attributes":{"start_at":"2099-02-14T19:00:00Z","ticket_url":"https://tickets.example.com/a","ticket_availability":"sold_out"}}`
	ldHost(t, `{}`, "", ent)
	offer, _ := enrich(t, showDoc(t, "a1")).Doc["offers"].(map[string]any)
	if offer["url"] != "https://tickets.example.com/a" || offer["availability"] != "https://schema.org/SoldOut" {
		t.Errorf("offer = %v", offer)
	}
}

func TestEnrichFreeWithoutTicketLink(t *testing.T) {
	ent := `{"id":"f1","schema_slug":"calendar-event","slug":"f","name":"F","status":"published","attributes":{"start_at":"2099-02-14T19:00:00Z","ticket_availability":"free"}}`
	ldHost(t, `{}`, "", ent)
	offer, _ := enrich(t, showDoc(t, "f1")).Doc["offers"].(map[string]any)
	want := map[string]any{"@type": "Offer", "url": "https://example.com/events/winter-jazz-night", "price": "0", "availability": "https://schema.org/InStock"}
	if !reflect.DeepEqual(offer, want) {
		t.Errorf("offer = %v", offer)
	}
}

func TestEnrichPassedOnSaleTimeIsInStock(t *testing.T) {
	ent := `{"id":"n1","schema_slug":"calendar-event","slug":"n","name":"N","status":"published","attributes":{"start_at":"2099-02-14T19:00:00Z","ticket_url":"https://tickets.example.com/n","ticket_availability":"not_yet","on_sale_at":"2001-01-01T10:00:00Z"}}`
	ldHost(t, `{}`, "", ent)
	offer, _ := enrich(t, showDoc(t, "n1")).Doc["offers"].(map[string]any)
	if offer["availability"] != "https://schema.org/InStock" || offer["validFrom"] != "2001-01-01T10:00:00Z" {
		t.Errorf("offer = %v", offer)
	}
}

const evPlain = `{"id":"p1","schema_slug":"calendar-event","slug":"p","name":"P","status":"published","attributes":{"start_at":"2099-02-14T19:00:00Z"}}`

func TestEnrichPerformerFallsBackToSiteTitle(t *testing.T) {
	ldHost(t, `{"event_type":"MusicEvent"}`, "Pale Harbour Club", evPlain)
	doc := enrich(t, showDoc(t, "p1")).Doc
	if want := map[string]any{"@type": "PerformingGroup", "name": "Pale Harbour Club"}; !reflect.DeepEqual(doc["performer"], want) {
		t.Errorf("performer = %v", doc["performer"])
	}
	ldHost(t, `{"performer_name":"Tin Moth","performer_type":"Person"}`, "Site", evPlain)
	doc = enrich(t, showDoc(t, "p1")).Doc
	if want := map[string]any{"@type": "Person", "name": "Tin Moth"}; !reflect.DeepEqual(doc["performer"], want) || doc["@type"] != "Event" {
		t.Errorf("doc = %v", doc)
	}
}

func TestEnrichPerformerWhenSiteInfoFails(t *testing.T) {
	ldHost(t, `{"event_type":"MusicEvent"}`, "", evPlain)
	doc := enrich(t, showDoc(t, "p1")).Doc
	if _, ok := doc["performer"]; ok || doc["@type"] != "MusicEvent" {
		t.Errorf("doc = %v", doc)
	}
}

func TestEnrichDefaultsDoNotAskForTheSiteTitle(t *testing.T) {
	seen := ldHost(t, `{}`, "Site", evPlain)
	doc := enrich(t, showDoc(t, "p1")).Doc
	if _, ok := doc["performer"]; ok || slices.Contains(*seen, "site.info") {
		t.Errorf("performer = %v, host calls = %v", doc["performer"], *seen)
	}
}

func TestEnrichSettingDoesNotOverrideSpecificPageType(t *testing.T) {
	ldHost(t, `{"event_type":"MusicEvent"}`, "Site", evPlain)
	d := showDoc(t, "p1")
	d.Doc["@type"] = "TheaterEvent"
	if got := enrich(t, d).Doc["@type"]; got != "TheaterEvent" {
		t.Errorf("@type = %v", got)
	}
	d.Doc["@type"] = "Event"
	if got := enrich(t, d).Doc["@type"]; got != "MusicEvent" {
		t.Errorf("a plain page type gives way to the setting: @type = %v", got)
	}
}
