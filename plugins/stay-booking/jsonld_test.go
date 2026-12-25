package main

import (
	"encoding/json"
	"errors"
	"reflect"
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
	if !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", out)
	}
	var got sdk.JSONLDDoc
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

const hotelSettings = `{"hotel_name":"Casa Albero","currency":"EUR","prices_include_tax":true,"checkin_from":"15:00","checkout_by":"11:00",` +
	`"address":"Via Roma 1, Lucca","phone":"+39 0583 000000","contact_email":"desk@hotel.example",` +
	`"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`

func homeDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "p1", SchemaSlug: "page"},
		BaseURL: "https://hotel.example",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "WebPage", "url": "https://hotel.example/"},
	}
}

func roomDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "r1", SchemaSlug: "room"},
		BaseURL: "https://hotel.example",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Thing", "name": "Double", "url": "https://hotel.example/rooms/double"},
	}
}

func enrichHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.settings = hotelSettings
	h.entities = func(string, map[string]any) (string, error) {
		return `{"id":"r1","name":"Double","status":"published","attributes":{"max_adults":3}}`, nil
	}
	h.answer = func(call) (string, error) { return `{"cents":13900}`, nil }
	return h
}

func TestEnrichHotelHome(t *testing.T) {
	enrichHost(t)
	in := homeDoc()
	got := enrich(t, in)
	want := map[string]any{
		"@context": "https://schema.org", "@type": "Hotel", "url": "https://hotel.example/",
		"name":      "Casa Albero",
		"address":   map[string]any{"@type": "PostalAddress", "streetAddress": "Via Roma 1, Lucca"},
		"telephone": "+39 0583 000000", "email": "desk@hotel.example",
		"checkinTime": "15:00", "checkoutTime": "11:00",
	}
	if !reflect.DeepEqual(got.Doc, want) {
		t.Errorf("got  %#v\nwant %#v", got.Doc, want)
	}
	if in.Doc["@type"] != "WebPage" || len(in.Doc) != 3 {
		t.Errorf("the input was changed: %v", in.Doc)
	}
	// The base URL itself and a document with an @id both count as home.
	alt := homeDoc()
	alt.Doc = map[string]any{"@id": "https://hotel.example"}
	if enrich(t, alt).Doc["@type"] != "Hotel" {
		t.Error("@id of the base URL is not the home page")
	}
}

func TestEnrichRoomOffer(t *testing.T) {
	enrichHost(t)
	got := enrich(t, roomDoc())
	want := map[string]any{
		"@context": "https://schema.org", "@type": "HotelRoom", "name": "Double", "url": "https://hotel.example/rooms/double",
		"occupancy": map[string]any{"@type": "QuantitativeValue", "maxValue": float64(3)},
		"offers": map[string]any{"@type": "Offer", "price": "139.00", "priceCurrency": "EUR",
			"availability": "https://schema.org/InStock", "url": "https://hotel.example/book?room=r1"},
	}
	if !reflect.DeepEqual(got.Doc, want) {
		t.Errorf("got  %#v\nwant %#v", got.Doc, want)
	}
}

func TestEnrichKeepsExistingKeys(t *testing.T) {
	enrichHost(t)
	d := homeDoc()
	d.Doc["@type"] = "Hotel"
	d.Doc["name"] = "Own name"
	d.Doc["telephone"] = "000"
	got := enrich(t, d).Doc
	if got["name"] != "Own name" || got["telephone"] != "000" || got["email"] != "desk@hotel.example" {
		t.Errorf("doc = %v", got)
	}
	r := roomDoc()
	r.Doc["@type"] = "HotelRoom"
	r.Doc["offers"] = "mine"
	r.Doc["occupancy"] = "mine"
	if got := enrich(t, r).Doc; got["offers"] != "mine" || got["occupancy"] != "mine" || got["@type"] != "HotelRoom" {
		t.Errorf("room doc = %v", got)
	}
	// A specific type of the home document is kept.
	d = homeDoc()
	d.Doc["@type"] = "LodgingBusiness"
	if got := enrich(t, d).Doc["@type"]; got != "LodgingBusiness" {
		t.Errorf("@type = %v", got)
	}
}

func TestEnrichFailsOpen(t *testing.T) {
	h := enrichHost(t)
	other := sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "x", SchemaSlug: "event"}, BaseURL: "https://hotel.example",
		Doc: map[string]any{"@type": "Event", "url": "https://hotel.example/e"}}
	if got := enrich(t, other); !reflect.DeepEqual(got.Doc, other.Doc) {
		t.Errorf("an unrelated entity changed: %v", got.Doc)
	}
	notHome := homeDoc()
	notHome.Doc["url"] = "https://hotel.example/about"
	if got := enrich(t, notHome); !reflect.DeepEqual(got.Doc, notHome.Doc) {
		t.Errorf("another page changed: %v", got.Doc)
	}
	// No price and no entity: the room still gets its type, never an offer.
	h.answer = func(call) (string, error) { return `{"cents":null}`, nil }
	h.entities = nil
	got := enrich(t, roomDoc()).Doc
	if got["offers"] != nil || got["occupancy"] != nil || got["@type"] != "HotelRoom" {
		t.Errorf("doc = %v", got)
	}
	// A database panic returns the document as it came.
	h.answer = func(call) (string, error) { panic("boom") }
	if got := enrich(t, roomDoc()); !reflect.DeepEqual(got.Doc, roomDoc().Doc) {
		t.Errorf("panic: %v", got.Doc)
	}
	// A settings failure returns it untouched.
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(string, any, any) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	if got := enrich(t, homeDoc()); !reflect.DeepEqual(got.Doc, homeDoc().Doc) {
		t.Errorf("settings error: %v", got.Doc)
	}
}

func TestEnrichNeverReplacesSiteGraph(t *testing.T) {
	m := loadManifest(t)
	for _, p := range m.Permissions {
		if p == "site.graph" {
			t.Error("the plugin must not ask to replace the site graph")
		}
	}
	if strings.Contains(readFile(t, "plugin.json"), "replace_site_graph") {
		t.Error("replace_site_graph is set")
	}
}

func TestJSONLDKeylessNoCardOffer(t *testing.T) {
	h := enrichHost(t)
	h.settings = strings.Replace(hotelSettings, `"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"`, `"allow_pay_at_hotel":false`, 1)
	if got := enrich(t, roomDoc()).Doc; got["offers"] != nil || len(h.dbCalls()) != 0 {
		t.Errorf("setting off: offers %v, db %+v", got["offers"], h.dbCalls())
	}
	h.settings = strings.Replace(h.settings, `"allow_pay_at_hotel":false`, `"allow_pay_at_hotel":true`, 1)
	if got := enrich(t, roomDoc()).Doc; got["offers"] == nil {
		t.Errorf("setting on: no offer, doc %v", got)
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[1] != true {
		t.Errorf("the lowest price must count pay at hotel plans only: %+v", c)
	}
}

const homeEntry = `{"id":"r1","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","max_adults":4,"max_children":2,` +
	`"bedrooms":2,"bathrooms":1.5,"beds":"1 double, 2 singles","location":"Near the lake","check_in_from":"16:00","check_out_by":"10:00",` +
	`"registration_number":"ESFCTU00001234567"}}`

func TestEnrichVacationRental(t *testing.T) {
	h := enrichHost(t)
	h.entities = func(string, map[string]any) (string, error) { return homeEntry, nil }
	got := enrich(t, roomDoc()).Doc
	want := map[string]any{
		"@context": "https://schema.org", "@type": []any{"VacationRental"}, "name": "Double", "url": "https://hotel.example/rooms/double",
		"identifier": "r1",
		"containsPlace": map[string]any{"@type": "Accommodation", "additionalType": "EntirePlace",
			"occupancy":        map[string]any{"@type": "QuantitativeValue", "maxValue": float64(6)},
			"numberOfBedrooms": float64(2), "numberOfBathroomsTotal": 1.5, "bed": "1 double, 2 singles"},
		"checkinTime": "16:00", "checkoutTime": "10:00",
		"address":            map[string]any{"@type": "PostalAddress", "addressLocality": "Near the lake"},
		"additionalProperty": []any{map[string]any{"@type": "PropertyValue", "name": "licenseNum", "value": "ESFCTU00001234567"}},
		"offers": map[string]any{"@type": "Offer", "price": "139.00", "priceCurrency": "EUR",
			"availability": "https://schema.org/InStock", "url": "https://hotel.example/book?room=r1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
	if _, has := got["knowsLanguage"]; has {
		t.Error("knowsLanguage is set")
	}

	// Minimal home: the site times, no registration, address or counts.
	h.entities = func(string, map[string]any) (string, error) {
		return `{"id":"r1","name":"Cabin","status":"published","attributes":{"stay_kind":"entire_place"}}`, nil
	}
	got = enrich(t, roomDoc()).Doc
	if got["checkinTime"] != "15:00" || got["checkoutTime"] != "11:00" || got["additionalProperty"] != nil || got["address"] != nil {
		t.Errorf("minimal home = %v", got)
	}
	if place := got["containsPlace"].(map[string]any); len(place) != 2 {
		t.Errorf("place = %v", place)
	}
}

func TestEnrichAllHomesSiteIsLodgingBusiness(t *testing.T) {
	h := enrichHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "all_homes") {
			return `{"all_homes":true}`, nil
		}
		return `{"cents":13900}`, nil
	}
	if got := enrich(t, homeDoc()).Doc["@type"]; got != "LodgingBusiness" {
		t.Errorf("all homes: @type = %v", got)
	}
	h.answer = func(c call) (string, error) { return "", errors.New("db down") }
	if got := enrich(t, homeDoc()).Doc["@type"]; got != "Hotel" {
		t.Errorf("db error: @type = %v", got)
	}
}
