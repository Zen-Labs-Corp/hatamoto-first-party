package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func jsonldHost(state string, failDB bool) *[]hostCall {
	row := strings.Replace(futureRow, `"state":"scheduled"`, `"state":"`+state+`"`, 1)
	row = strings.Replace(row, `"venue_text":"Millfield"`, `"venue_text":"Millfield","venue_entity_id":"v1"`, 1)
	return fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnLog:
			return nil
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/London","default_duration_minutes":90}`), out)
		case fn == sdk.FnEntitiesGet:
			return json.Unmarshal([]byte(`{"name":"Millfield Park","attributes":{"map_url":"https://maps.example.com/p"}}`), out)
		case strings.Contains(sql, "FROM fx_matches"):
			if failDB {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db down"}
			}
			return jsonRow(out, "["+row+"]")
		}
		return nil
	})
}

func matchDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "e1", SchemaSlug: "match", Slug: "m"},
		BaseURL: "https://club.example.com",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "WebPage", "name": "Home FC v Away Town", "url": "https://club.example.com/matches/m"},
	}
}

// TestJSONLD: the SportsEvent of a match entry and its status mapping.
func TestJSONLD(t *testing.T) {
	for state, want := range map[string]string{
		"scheduled": "https://schema.org/EventScheduled", "played": "https://schema.org/EventScheduled",
		"postponed": "https://schema.org/EventPostponed", "cancelled": "https://schema.org/EventCancelled",
		"abandoned": "https://schema.org/EventCancelled",
	} {
		jsonldHost(state, false)
		in := matchDoc()
		out, err := enrichMatch(in)
		if err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		if out.Doc["eventStatus"] != want {
			t.Errorf("%s: eventStatus %v, want %v", state, out.Doc["eventStatus"], want)
		}
		if in.Doc["@type"] != "WebPage" || in.Doc["eventStatus"] != nil {
			t.Fatalf("%s: the input document was changed: %v", state, in.Doc)
		}
	}
	jsonldHost("scheduled", false)
	out, _ := enrichMatch(matchDoc())
	d := out.Doc
	if d["@type"] != "SportsEvent" || d["name"] != "Home FC v Away Town" || d["url"] != "https://club.example.com/matches/m" {
		t.Fatalf("doc %v", d)
	}
	if d["startDate"] != "2026-12-13T14:00:00Z" || d["endDate"] != "2026-12-13T15:30:00Z" {
		t.Fatalf("dates %v %v", d["startDate"], d["endDate"])
	}
	if h := d["homeTeam"].(map[string]any); h["@type"] != "SportsTeam" || h["name"] != "Home FC" {
		t.Fatalf("homeTeam %v", h)
	}
	if a := d["awayTeam"].(map[string]any); a["name"] != "Away Town" {
		t.Fatalf("awayTeam %v", a)
	}
	loc := d["location"].(map[string]any)
	if loc["@type"] != "Place" || loc["name"] != "Millfield Park" || loc["hasMap"] != "https://maps.example.com/p" {
		t.Fatalf("location %v", loc)
	}
}

func TestJSONLDOtherDocumentsUntouched(t *testing.T) {
	calls := jsonldHost("scheduled", false)
	for _, e := range []sdk.EntityRef{{ID: "x", SchemaSlug: "team"}, {ID: "x", SchemaSlug: "page"}, {SchemaSlug: "match"}} {
		in := matchDoc()
		in.Entity = e
		out, err := enrichMatch(in)
		if err != nil || !reflect.DeepEqual(out, matchDoc2(e)) {
			t.Errorf("%+v changed: %v %v", e, out, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("%d host calls for documents that are not matches", len(*calls))
	}
}

func matchDoc2(e sdk.EntityRef) sdk.JSONLDDoc {
	d := matchDoc()
	d.Entity = e
	return d
}

func TestJSONLDHostErrorKeepsInputAndReports(t *testing.T) {
	jsonldHost("scheduled", true)
	in := matchDoc()
	out, err := enrichMatch(in)
	if err == nil || !reflect.DeepEqual(out, matchDoc()) {
		t.Fatalf("db error: %v, %v", out.Doc, err)
	}
	// A venue entry that cannot be read is an error too: the page is not cached without it.
	fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnLog:
			return nil
		case fn == sdk.FnEntitiesGet:
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		}
		return jsonRow(out, "["+strings.Replace(futureRow, `"venue_text"`, `"venue_entity_id":"v1","venue_text"`, 1)+"]")
	})
	if _, err := enrichMatch(matchDoc()); err == nil {
		t.Fatal("venue error not returned")
	}
}

func TestJSONLDPanicReturnsInput(t *testing.T) {
	callHost = func(string, any, any) error { panic("boom") }
	out, err := enrichMatch(matchDoc())
	if err != nil || !reflect.DeepEqual(out, matchDoc()) {
		t.Fatalf("panic: %v, %v", out, err)
	}
}

func TestJSONLDNoVenue(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		switch fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		case sdk.FnLog:
			return nil
		}
		return jsonRow(out, `[{"entity_id":"e1","slug":"m","kickoff":"2026-12-13T14:00:00Z","state":"scheduled","home":{"name":"A"},"away":{"name":"B"}}]`)
	})
	out, err := enrichMatch(matchDoc())
	if err != nil || out.Doc["location"] != nil || out.Doc["@type"] != "SportsEvent" {
		t.Fatalf("%v %v", out.Doc, err)
	}
}
