package main

import (
	"encoding/json"
	"errors"
	"reflect"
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

func serviceDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "svc-gloss", SchemaSlug: serviceSchema},
		BaseURL: "https://salon.example",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Thing", "name": "Gloss", "url": "https://salon.example/services/gloss"},
	}
}

const singleFacts = `{"active":true,"bookable":true,"from":3800,"lo":3800,"hi":3800}`

// serviceHost answers the price facts and the entry (price_to in whole units,
// 0 for none).
func serviceHost(t *testing.T, facts string, priceTo int) *fakeHost {
	h := newFakeHost(t)
	h.answer = answerWith(facts)
	h.entities = func(string, map[string]any) (string, error) {
		if priceTo == 0 {
			return `{"id":"svc-gloss","attributes":{}}`, nil
		}
		b, _ := json.Marshal(map[string]any{"id": "svc-gloss", "attributes": map[string]any{"price_to": priceTo}})
		return string(b), nil
	}
	return h
}

func TestEnrichServiceOffer(t *testing.T) {
	serviceHost(t, singleFacts, 0)
	got := enrich(t, serviceDoc()).Doc
	want := map[string]any{
		"@context": "https://schema.org", "@type": "Service", "name": "Gloss", "url": "https://salon.example/services/gloss",
		"provider": map[string]any{"@id": "https://salon.example#organization"},
		"offers": map[string]any{"@type": "Offer", "price": "38.00", "priceCurrency": "EUR",
			"url": "https://salon.example/appointments?service=svc-gloss"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("doc = %v\nwant %v", got, want)
	}
}

func TestEnrichServiceRange(t *testing.T) {
	h := serviceHost(t, `{"active":true,"bookable":true,"from":5200,"lo":5200,"hi":5200}`, 64)
	offers, _ := enrich(t, serviceDoc()).Doc["offers"].(map[string]any)
	wantSpec := map[string]any{"@type": "PriceSpecification", "minPrice": "52.00", "maxPrice": "64.00", "priceCurrency": "EUR"}
	if !reflect.DeepEqual(offers["priceSpecification"], wantSpec) || offers["price"] != nil {
		t.Errorf("range = %v", offers)
	}
	// People priced differently: from the lowest, no maximum.
	h.answer = answerWith(`{"active":true,"bookable":true,"from":5200,"lo":5200,"hi":6400}`)
	h.entities = func(string, map[string]any) (string, error) { return `{"id":"svc-gloss","attributes":{}}`, nil }
	offers, _ = enrich(t, serviceDoc()).Doc["offers"].(map[string]any)
	wantSpec = map[string]any{"@type": "PriceSpecification", "minPrice": "52.00", "priceCurrency": "EUR"}
	if !reflect.DeepEqual(offers["priceSpecification"], wantSpec) {
		t.Errorf("from = %v", offers)
	}
}

func TestEnrichServiceKeepsExisting(t *testing.T) {
	serviceHost(t, singleFacts, 0)
	d := serviceDoc()
	d.Doc["@type"] = "Product"
	d.Doc["offers"] = map[string]any{"@type": "Offer", "price": "1"}
	d.Doc["provider"] = "me"
	got := enrich(t, d).Doc
	if got["@type"] != "Product" || !reflect.DeepEqual(got["offers"], d.Doc["offers"]) || got["provider"] != "me" {
		t.Errorf("doc = %v", got)
	}
	for _, generic := range []string{"", "WebPage", "CreativeWork"} {
		d := serviceDoc()
		d.Doc["@type"] = generic
		if got := enrich(t, d).Doc["@type"]; got != "Service" {
			t.Errorf("@type %q became %v", generic, got)
		}
	}
}

func TestEnrichServiceNotBookable(t *testing.T) {
	h := serviceHost(t, `{"active":true,"bookable":false,"from":3800,"lo":3800,"hi":3800}`, 0)
	offers, _ := enrich(t, serviceDoc()).Doc["offers"].(map[string]any)
	if offers["price"] != "38.00" || offers["url"] != nil {
		t.Errorf("offers = %v", offers)
	}
	h.answer = answerWith(`{"active":false,"bookable":true,"from":3800,"lo":3800,"hi":3800}`)
	if got := enrich(t, serviceDoc()); !reflect.DeepEqual(got.Doc, serviceDoc().Doc) {
		t.Errorf("inactive changed the doc: %v", got.Doc)
	}
	h.answer = func(call) (string, error) { return "", errors.New("query returned no rows") }
	if got := enrich(t, serviceDoc()); !reflect.DeepEqual(got.Doc, serviceDoc().Doc) {
		t.Errorf("no row changed the doc: %v", got.Doc)
	}
	// Bookable without a price: the Offer is only the booking link.
	h.answer = answerWith(`{"active":true,"bookable":true,"from":null,"lo":null,"hi":null}`)
	offers, _ = enrich(t, serviceDoc()).Doc["offers"].(map[string]any)
	if !reflect.DeepEqual(offers, map[string]any{"@type": "Offer", "url": "https://salon.example/appointments?service=svc-gloss"}) {
		t.Errorf("no price = %v", offers)
	}
	// Neither a price nor a booking link: no offer.
	h.answer = answerWith(`{"active":true,"bookable":false,"from":null,"lo":null,"hi":null}`)
	if got := enrich(t, serviceDoc()).Doc; got["offers"] != nil || got["@type"] != "Service" {
		t.Errorf("nothing to offer = %v", got)
	}
}

func TestEnrichServiceFailsOpen(t *testing.T) {
	h := serviceHost(t, singleFacts, 0)
	page := sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "p1", SchemaSlug: "page"}, BaseURL: "https://salon.example",
		Doc: map[string]any{"@type": "WebPage", "url": "https://salon.example/"}}
	if got := enrich(t, page); !reflect.DeepEqual(got.Doc, page.Doc) {
		t.Errorf("a page changed: %v", got.Doc)
	}
	bad := serviceDoc()
	bad.Entity.ID = "a b"
	if got := enrich(t, bad); !reflect.DeepEqual(got.Doc, bad.Doc) {
		t.Errorf("a bad id changed the doc: %v", got.Doc)
	}
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if got := enrich(t, serviceDoc()); !reflect.DeepEqual(got.Doc, serviceDoc().Doc) {
		t.Errorf("db error: %v", got.Doc)
	}
	h.answer = func(call) (string, error) { panic("boom") }
	if got := enrich(t, serviceDoc()); !reflect.DeepEqual(got.Doc, serviceDoc().Doc) {
		t.Errorf("panic: %v", got.Doc)
	}
	// The entry cannot be read: the offer is built from the facts alone.
	h.answer = answerWith(`{"active":true,"bookable":true,"from":5200,"lo":5200,"hi":5200}`)
	h.entities = nil
	offers, _ := enrich(t, serviceDoc()).Doc["offers"].(map[string]any)
	if offers["price"] != "52.00" || offers["priceSpecification"] != nil {
		t.Errorf("entities down: %v", offers)
	}
	// A relative base URL: no provider and no booking link.
	rel := serviceDoc()
	rel.BaseURL = "/"
	got := enrich(t, rel).Doc
	offers, _ = got["offers"].(map[string]any)
	if got["provider"] != nil || offers["url"] != nil {
		t.Errorf("relative base: %v", got)
	}
}

func TestEnrichServiceInputNotMutated(t *testing.T) {
	serviceHost(t, singleFacts, 0)
	d := serviceDoc()
	if _, err := enrichService(d); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Doc, serviceDoc().Doc) {
		t.Errorf("input changed: %v", d.Doc)
	}
}

func TestEnrichServiceNoHostCalls(t *testing.T) {
	h := serviceHost(t, singleFacts, 0)
	other := sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "t1", SchemaSlug: "page"}, BaseURL: "https://salon.example", Doc: map[string]any{"@type": "WebPage"}}
	enrich(t, other)
	if len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("a non-service entity made host calls: %v %v", h.calls, h.entityCalls)
	}
	enrich(t, serviceDoc())
	if len(h.calls) != 1 {
		t.Errorf("a service made %d db calls", len(h.calls))
	}
}

func TestEnrichServiceNoBusinessType(t *testing.T) {
	serviceHost(t, singleFacts, 64)
	for _, typ := range []string{"", "Thing", "WebPage", "CreativeWork", "Product"} {
		d := serviceDoc()
		d.Doc["@type"] = typ
		got, _ := enrich(t, d).Doc["@type"].(string)
		switch got {
		case "LocalBusiness", "HairSalon", "BeautySalon", "DaySpa":
			t.Errorf("@type %q became %s", typ, got)
		}
	}
}

func teamDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "tm-ana", SchemaSlug: staffSchema},
		BaseURL: "https://salon.example",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Person", "@id": "https://salon.example/team/ana#person", "name": "Ana"},
	}
}

// teamHost answers the team entry with these attributes.
func teamHost(t *testing.T, attrs map[string]any) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		b, _ := json.Marshal(map[string]any{"id": "tm-ana", "attributes": attrs})
		return string(b), nil
	}
	return h
}

func TestEnrichTeamCredential(t *testing.T) {
	teamHost(t, map[string]any{
		"profession": " Physiotherapist ", "regulator": "Board of Examiners", "registration_number": "R-1042",
		"register_url": "https://register.example/r/1042", "languages": []any{"English", "Spanish", ""},
	})
	got := enrich(t, teamDoc()).Doc
	cred, _ := got["hasCredential"].(map[string]any)
	by, _ := cred["recognizedBy"].(map[string]any)
	if got["jobTitle"] != "Physiotherapist" || !reflect.DeepEqual(got["knowsLanguage"], []any{"English", "Spanish"}) ||
		cred["@type"] != "EducationalOccupationalCredential" || cred["credentialCategory"] != "license" ||
		cred["identifier"] != "R-1042" || cred["url"] != "https://register.example/r/1042" || by["name"] != "Board of Examiners" {
		t.Errorf("team doc = %v", got)
	}
	if got["@type"] != "Person" || got["@id"] != "https://salon.example/team/ana#person" {
		t.Errorf("@type or @id changed: %v", got)
	}
}

func TestEnrichTeamGapFillingOnly(t *testing.T) {
	teamHost(t, map[string]any{"profession": "Physiotherapist", "regulator": "Board", "languages": []any{"English"}})
	d := teamDoc()
	d.Doc["jobTitle"] = "Lead"
	got := enrich(t, d).Doc
	if got["jobTitle"] != "Lead" {
		t.Errorf("jobTitle overwritten: %v", got["jobTitle"])
	}
	if got["hasCredential"] != nil {
		t.Errorf("a credential without a registration number: %v", got["hasCredential"])
	}
	if got["knowsLanguage"] == nil {
		t.Error("languages missing")
	}
}

func TestEnrichTeamFailsOpen(t *testing.T) {
	h := teamHost(t, nil)
	if got := enrich(t, teamDoc()); !reflect.DeepEqual(got.Doc, teamDoc().Doc) {
		t.Errorf("empty attributes changed the doc: %v", got.Doc)
	}
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("host down") }
	if got := enrich(t, teamDoc()); !reflect.DeepEqual(got.Doc, teamDoc().Doc) {
		t.Errorf("host error: %v", got.Doc)
	}
	h.entities = func(string, map[string]any) (string, error) { panic("boom") }
	if got := enrich(t, teamDoc()); !reflect.DeepEqual(got.Doc, teamDoc().Doc) {
		t.Errorf("panic: %v", got.Doc)
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"attributes":{"profession":"x"}}`, nil }
	bad := teamDoc()
	bad.Entity.ID = "a b"
	if got := enrich(t, bad); !reflect.DeepEqual(got.Doc, bad.Doc) {
		t.Errorf("bad id: %v", got.Doc)
	}
}
