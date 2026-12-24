package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const ldSettings = `{"time_zone":"Europe/London","main_event":"main","rooms":["Studio"]}`

// ldHost fakes settings.get, entities.get and db.query, counting the queries.
type ldHost struct {
	queries   int
	entityErr error
	dbErr     error
	rows      string
	entity    string // entities.get reply; the published main event when empty
}

func (h *ldHost) install() {
	callHost = func(fn string, _, out any) error {
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(ldSettings), out)
		case "entities.get":
			if h.entityErr != nil {
				return h.entityErr
			}
			if h.entity != "" {
				return json.Unmarshal([]byte(h.entity), out)
			}
			return json.Unmarshal([]byte(`{"id":"ev1","schema_slug":"event","slug":"main","name":"Main Event","url":"/events/main","status":"published",
				"attributes":{"venue_name":"Town Hall","venue_address":"1 High St"}}`), out)
		case "db.query":
			h.queries++
			if h.dbErr != nil {
				return h.dbErr
			}
			return json.Unmarshal([]byte(`{"rows":[[`+h.rows+`]]}`), out)
		}
		return errors.New("unexpected " + fn)
	}
}

const ldSession = `[{"entry_id":"` + testID + `","slug":"talk","title":"Talk","url":"/s/talk","day":"2026-06-04","start_min":630,"end_min":660,"room":"studio","kind":"session",
 "speakers":[{"name":"Ann","url":"/sp/ann"},{"name":"Bo","url":""}]}]`

func sessionDoc(extra map[string]any) sdk.JSONLDDoc {
	doc := map[string]any{"@type": "Article", "name": "Talk"}
	for k, v := range extra {
		doc[k] = v
	}
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: testID, SchemaSlug: "session", Slug: "talk"},
		BaseURL: "https://example.org",
		Doc:     doc,
	}
}

func TestEnrichSessionDates(t *testing.T) {
	(&ldHost{rows: ldSession}).install()
	out, err := enrich(sessionDoc(nil))
	if err != nil {
		t.Fatal(err)
	}
	if out.Doc["startDate"] != "2026-06-04T10:30:00+01:00" || out.Doc["endDate"] != "2026-06-04T11:00:00+01:00" || out.Doc["@type"] != "Event" {
		t.Errorf("doc = %v", out.Doc)
	}
	loc, _ := out.Doc["location"].([]any)
	if len(loc) != 2 || loc[0].(map[string]any)["name"] != "Studio" || loc[1].(map[string]any)["address"] != "1 High St" {
		t.Errorf("location = %v", out.Doc["location"])
	}
}

func TestEnrichSessionPerformers(t *testing.T) {
	(&ldHost{rows: ldSession}).install()
	out, _ := enrich(sessionDoc(nil))
	want := []any{
		map[string]any{"@type": "Person", "name": "Ann", "url": "https://example.org/sp/ann"},
		map[string]any{"@type": "Person", "name": "Bo"},
	}
	if !reflect.DeepEqual(out.Doc["performer"], want) {
		t.Errorf("performer = %v", out.Doc["performer"])
	}
}

func TestEnrichNoEmail(t *testing.T) {
	(&ldHost{rows: strings.Replace(ldSession, `"name":"Ann"`, `"name":"Ann","email":"ann@example.org"`, 1)}).install()
	out, _ := enrich(sessionDoc(nil))
	raw, _ := json.Marshal(out.Doc)
	s := strings.NewReplacer("@type", "", "@id", "", "@context", "").Replace(string(raw))
	if strings.Contains(s, "email") || strings.Contains(s, "@") {
		t.Errorf("doc leaks an email: %s", raw)
	}
}

func TestEnrichAddIfAbsent(t *testing.T) {
	(&ldHost{rows: ldSession}).install()
	out, _ := enrich(sessionDoc(map[string]any{"startDate": "keep", "@type": "MusicEvent", "performer": "keep"}))
	if out.Doc["startDate"] != "keep" || out.Doc["@type"] != "MusicEvent" || out.Doc["performer"] != "keep" {
		t.Errorf("doc = %v", out.Doc)
	}
	if out.Doc["endDate"] == nil {
		t.Error("missing keys were not added")
	}
}

func TestEnrichSuperEvent(t *testing.T) {
	(&ldHost{rows: ldSession}).install()
	out, _ := enrich(sessionDoc(nil))
	want := map[string]any{"@type": "Event", "name": "Main Event", "url": "https://example.org/events/main"}
	if !reflect.DeepEqual(out.Doc["superEvent"], want) {
		t.Errorf("superEvent = %v", out.Doc["superEvent"])
	}
}

func TestEnrichSuperEventLookupError(t *testing.T) {
	(&ldHost{rows: ldSession, entityErr: errors.New("invalid_argument")}).install()
	out, _ := enrich(sessionDoc(nil))
	if out.Doc["superEvent"] != nil || out.Doc["startDate"] == nil || out.Doc["performer"] == nil {
		t.Errorf("doc = %v", out.Doc)
	}
	if loc, _ := out.Doc["location"].(map[string]any); loc["name"] != "Studio" {
		t.Errorf("location = %v", out.Doc["location"])
	}
}

func TestEnrichMainEventSubEvent(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("[")
	for i := 0; i < 250; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"entry_id":"e%d","title":"S%d","url":"/s/%d","day":"2026-06-04","start_min":600,"end_min":660}`, i, i, i)
	}
	sb.WriteString("]")
	h := &ldHost{rows: sb.String()}
	h.install()
	d := sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "ev1", SchemaSlug: "event", Slug: "main"}, BaseURL: "https://example.org", Doc: map[string]any{"@type": "Event"}}
	out, _ := enrich(d)
	subs, _ := out.Doc["subEvent"].([]any)
	if len(subs) != maxSubEvents || h.queries != 1 {
		t.Errorf("subEvents = %d, queries = %d", len(subs), h.queries)
	}
	if first := subs[0].(map[string]any); first["url"] != "https://example.org/s/0" || first["startDate"] != "2026-06-04T10:00:00+01:00" {
		t.Errorf("first = %v", first)
	}
}

func TestEnrichOtherUnchanged(t *testing.T) {
	h := &ldHost{rows: ldSession}
	h.install()
	other := sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "x", SchemaSlug: "page", Slug: "about"}, Doc: map[string]any{"@type": "WebPage"}}
	unknown := sessionDoc(nil)
	h.rows = `[]`
	h.install()
	for name, d := range map[string]sdk.JSONLDDoc{"other": other, "unknown": unknown} {
		if out, _ := enrich(d); !reflect.DeepEqual(out.Doc, d.Doc) {
			t.Errorf("%s changed: %v", name, out.Doc)
		}
	}
	(&ldHost{dbErr: errors.New("boom")}).install()
	if out, err := enrich(unknown); err != nil || !reflect.DeepEqual(out.Doc, unknown.Doc) {
		t.Errorf("db error: %v, %v", out.Doc, err)
	}
}

func TestEnrichSuperEventPublishedOnly(t *testing.T) {
	draft := `{"id":"ev1","schema_slug":"event","slug":"main","name":"Secret","url":"/events/main","status":"draft","attributes":{"venue_name":"Hall"}}`
	(&ldHost{rows: ldSession, entity: draft}).install()
	out, _ := enrich(sessionDoc(nil))
	if out.Doc["superEvent"] != nil || strings.Contains(fmt.Sprint(out.Doc), "Secret") || strings.Contains(fmt.Sprint(out.Doc), "Hall") {
		t.Errorf("draft leaked: %v", out.Doc)
	}
	if out.Doc["startDate"] == nil {
		t.Error("session data was dropped")
	}
}

func TestEnrichSuperEventNeverSelf(t *testing.T) {
	self := `{"id":"` + testID + `","schema_slug":"event","slug":"main","name":"Itself","url":"/events/main","status":"published"}`
	(&ldHost{rows: ldSession, entity: self}).install()
	out, _ := enrich(sessionDoc(nil))
	if out.Doc["superEvent"] != nil {
		t.Errorf("superEvent = %v", out.Doc["superEvent"])
	}
}
