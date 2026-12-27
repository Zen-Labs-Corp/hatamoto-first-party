package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// roomEntryHost answers the room link query with linked and the entity reads
// with attrs by entry id; a missing id is not found.
func roomEntryHost(t *testing.T, linked bool, attrs map[string]string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == roomLinkedSQL {
			return map[bool]string{true: "true", false: "false"}[linked], nil
		}
		return "null", nil
	}
	h.entities = func(fn string, a map[string]any) (string, error) {
		id, _ := a["id"].(string)
		if cell, ok := attrs[id]; ok {
			return cell, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	return h
}

func spaceDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "space-canal", SchemaSlug: "space", Slug: "canal"},
		BaseURL: "https://studio.example",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Thing", "name": "Canal Room"},
	}
}

func locationDoc(base string) sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "loc-main", SchemaSlug: "location", Slug: "main"},
		BaseURL: base,
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Thing", "name": "Main House"},
	}
}

const spaceCell = `{"id":"space-canal","name":"Canal Room","schema_slug":"space","attributes":{"capacity":10,"size_m2":24,"equipment":["Screen","Whiteboard"]}}`

const locationCell = `{"id":"loc-main","name":"Main House","schema_slug":"location","attributes":{"address":"1 Canal Street, Sampletown",
 "public_hours":[{"days":"Mon-Fri","opens":"08:00","closes":"18:00"},{"days":"Sat","opens":"10:00","closes":"14:00"},{"days":"Never","opens":"01:00","closes":"02:00"},{"days":"Sun","opens":"25:00","closes":"26:00"}]}}`

func TestEnrichLinkedSpaceIsMeetingRoom(t *testing.T) {
	roomEntryHost(t, true, map[string]string{"space-canal": spaceCell})
	in := spaceDoc()
	got := enrich(t, in).Doc
	if got["@type"] != "MeetingRoom" || got["maximumAttendeeCapacity"] != 10.0 || got["name"] != "Canal Room" {
		t.Fatalf("doc %v", got)
	}
	want := map[string]any{"@type": "QuantitativeValue", "value": 24.0, "unitCode": "MTK"}
	if !reflect.DeepEqual(got["floorSize"], want) {
		t.Errorf("floorSize %v", got["floorSize"])
	}
	feats, _ := got["amenityFeature"].([]any)
	if len(feats) != 2 || feats[1].(map[string]any)["name"] != "Whiteboard" || feats[0].(map[string]any)["@type"] != "LocationFeatureSpecification" || feats[0].(map[string]any)["value"] != true {
		t.Errorf("amenityFeature %v", got["amenityFeature"])
	}
	for k := range got {
		if strings.Contains(strings.ToLower(k), "offer") || strings.Contains(strings.ToLower(k), "price") {
			t.Errorf("unstable field %s", k)
		}
	}
	if !reflect.DeepEqual(in.Doc, spaceDoc().Doc) {
		t.Error("the input map was changed")
	}
	// No size, no floorSize.
	roomEntryHost(t, true, map[string]string{"space-canal": `{"id":"space-canal","schema_slug":"space","attributes":{"capacity":4}}`})
	if got := enrich(t, spaceDoc()).Doc; got["floorSize"] != nil || got["amenityFeature"] != nil || got["maximumAttendeeCapacity"] != 4.0 {
		t.Errorf("sparse doc %v", got)
	}
}

func TestEnrichUnlinkedSpaceUnchanged(t *testing.T) {
	roomEntryHost(t, false, map[string]string{"space-canal": spaceCell})
	if got := enrich(t, spaceDoc()).Doc; !reflect.DeepEqual(got, spaceDoc().Doc) {
		t.Errorf("unlinked: %v", got)
	}
}

func TestEnrichLocationIsLocalBusiness(t *testing.T) {
	roomEntryHost(t, false, map[string]string{"loc-main": locationCell})
	got := enrich(t, locationDoc("https://studio.example/")).Doc
	if got["@type"] != "LocalBusiness" || got["address"] != "1 Canal Street, Sampletown" {
		t.Fatalf("doc %v", got)
	}
	var days [][]string
	hours, _ := got["openingHoursSpecification"].([]any)
	if len(hours) != 2 {
		t.Fatalf("hours %v, want the two valid rows", hours)
	}
	for _, h := range hours {
		m := h.(map[string]any)
		if m["@type"] != "OpeningHoursSpecification" {
			t.Errorf("row %v", m)
		}
		var ds []string
		for _, d := range m["dayOfWeek"].([]any) {
			ds = append(ds, d.(string))
		}
		days = append(days, ds)
	}
	first := hours[0].(map[string]any)
	if first["opens"] != "08:00" || first["closes"] != "18:00" || len(days[0]) != 5 || days[0][0] != "Monday" || days[0][4] != "Friday" ||
		hours[1].(map[string]any)["opens"] != "10:00" || !reflect.DeepEqual(days[1], []string{"Saturday"}) {
		t.Errorf("hours %v", hours)
	}
	if n := len(days[0]) + len(days[1]); n != 6 {
		t.Errorf("%d day entries, want 6", n)
	}
	if org, _ := got["parentOrganization"].(map[string]any); org["@id"] != "https://studio.example#organization" {
		t.Errorf("parentOrganization %v", got["parentOrganization"])
	}
	// A relative site address gives no parent organization.
	if got := enrich(t, locationDoc("/")).Doc; got["parentOrganization"] != nil || got["@type"] != "LocalBusiness" {
		t.Errorf("relative base: %v", got)
	}
}

func TestEnrichLocationEveryDayAndNoHours(t *testing.T) {
	roomEntryHost(t, false, map[string]string{"loc-main": `{"id":"loc-main","schema_slug":"location","attributes":{"public_hours":[{"days":"Every day","opens":"09:00","closes":"17:00"}]}}`})
	got := enrich(t, locationDoc("https://studio.example")).Doc
	hours, _ := got["openingHoursSpecification"].([]any)
	if len(hours) != 1 || len(hours[0].(map[string]any)["dayOfWeek"].([]any)) != 7 || got["address"] != nil {
		t.Errorf("every day: %v", got)
	}
	roomEntryHost(t, false, map[string]string{"loc-main": `{"id":"loc-main","schema_slug":"location","attributes":{"address":"1 Canal Street"}}`})
	if got := enrich(t, locationDoc("https://studio.example")).Doc; !reflect.DeepEqual(got, locationDoc("").Doc) {
		t.Errorf("no hours: %v", got)
	}
}

func TestEnrichRoomEntriesReportHostFailure(t *testing.T) {
	for name, d := range map[string]sdk.JSONLDDoc{"space": spaceDoc(), "location": locationDoc("https://studio.example")} {
		h := roomEntryHost(t, true, nil)
		h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
		want := d.Doc
		got, err := enrichEvents(d)
		if err == nil || !reflect.DeepEqual(got.Doc, want) {
			t.Errorf("%s entities: doc %v err %v", name, got.Doc, err)
		}
		h = roomEntryHost(t, true, map[string]string{"space-canal": spaceCell})
		h.answer = func(call) (string, error) { return "", errors.New("down") }
		if name == "space" {
			if got, err := enrichEvents(d); err == nil || !reflect.DeepEqual(got.Doc, want) {
				t.Errorf("%s db: doc %v err %v", name, got.Doc, err)
			}
		}
	}
}

func TestEnrichRoomEntriesFailOpen(t *testing.T) {
	h := roomEntryHost(t, true, nil)
	h.answer = func(call) (string, error) { panic("boom") }
	in := spaceDoc()
	if got, err := enrichEvents(in); err != nil || !reflect.DeepEqual(got.Doc, spaceDoc().Doc) {
		t.Errorf("panic: %v %v", got.Doc, err)
	}
	// A bad entry id makes no host call.
	h = roomEntryHost(t, true, nil)
	bad := spaceDoc()
	bad.Entity.ID = "../x"
	if got := enrich(t, bad).Doc; !reflect.DeepEqual(got, spaceDoc().Doc) || len(h.calls) != 0 {
		t.Errorf("bad id: %v %v", got, h.calls)
	}
}
