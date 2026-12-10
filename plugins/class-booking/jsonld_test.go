package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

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
		t.Fatalf("invalid JSON %s: %v", out, err)
	}
	return got
}

func scheduleDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "p1", SchemaSlug: "class-booking-page", Slug: "schedule"},
		BaseURL: "https://studio.example/",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "WebPage", "name": "Schedule"},
	}
}

func classDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "c1", SchemaSlug: "class"},
		BaseURL: "https://studio.example",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Thing", "name": "Reformer"},
	}
}

// enrichHost is a fake host at Thu 10 Dec 2026, 06:00 Berlin.
func enrichHost(t *testing.T, rows []sessionRow) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Berlin","studio_name":"Studio North"}`
	noEntities(t, h)
	fixedNow(t, time.Date(2026, 12, 10, 6, 0, 0, 0, berlin(t)))
	answerRows(t, h, rows)
	return h
}

func twoRows(loc *time.Location) []sessionRow {
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, loc) }
	return []sessionRow{
		{ID: 1, ClassID: "c1", ClassName: "Reformer", RoomName: "Studio 1", StartsAt: at(10, 7), EndsAt: at(10, 8), Status: "scheduled", SpacesLeft: 0},
		{ID: 2, ClassID: "c1", ClassName: "Mat", RoomName: "Studio 2", StartsAt: at(11, 9), EndsAt: at(11, 10), Status: "cancelled", SpacesLeft: 5},
		{ID: 3, ClassID: "c1", ClassName: "Barre", RoomName: "Studio 1", StartsAt: at(11, 18), EndsAt: at(11, 19), Status: "scheduled", SpacesLeft: 5},
	}
}

func TestEnrichSchedule(t *testing.T) {
	enrichHost(t, twoRows(berlin(t)))
	in := scheduleDoc()
	got := enrich(t, in).Doc
	org := map[string]any{"@type": "Organization", "name": "Studio North"}
	event := func(name, room, start, end, status, avail, id string) map[string]any {
		return map[string]any{
			"@type": "Event", "name": name, "startDate": start, "endDate": end,
			"location":    map[string]any{"@type": "Place", "name": "Studio North, " + room},
			"organizer":   org,
			"eventStatus": status,
			"offers":      map[string]any{"@type": "Offer", "availability": avail, "url": "https://studio.example/book?session=" + id},
		}
	}
	want := map[string]any{
		"@context": "https://schema.org", "@type": "WebPage", "name": "Schedule",
		"subjectOf": []any{
			event("Reformer", "Studio 1", "2026-12-10T07:00:00+01:00", "2026-12-10T08:00:00+01:00", "https://schema.org/EventScheduled", "https://schema.org/SoldOut", "1"),
			event("Mat", "Studio 2", "2026-12-11T09:00:00+01:00", "2026-12-11T10:00:00+01:00", "https://schema.org/EventCancelled", "https://schema.org/SoldOut", "2"),
			event("Barre", "Studio 1", "2026-12-11T18:00:00+01:00", "2026-12-11T19:00:00+01:00", "https://schema.org/EventScheduled", "https://schema.org/InStock", "3"),
		},
	}
	if !reflect.DeepEqual(got, want) {
		gj, _ := json.MarshalIndent(got, "", " ")
		wj, _ := json.MarshalIndent(want, "", " ")
		t.Errorf("doc:\n%s\nwant:\n%s", gj, wj)
	}
	if _, has := in.Doc["subjectOf"]; has {
		t.Error("the input document was changed")
	}
}

func TestEnrichPlainPageAtSchedule(t *testing.T) {
	enrichHost(t, twoRows(berlin(t)))
	page := func(slug, u string) sdk.JSONLDDoc {
		return sdk.JSONLDDoc{
			Entity:  sdk.EntityRef{ID: "p9", SchemaSlug: "page", Slug: slug},
			BaseURL: "https://studio.example",
			Doc:     map[string]any{"@type": "WebPage", "url": u},
		}
	}
	for _, u := range []string{"https://studio.example/schedule", "/schedule/"} {
		if nodes, _ := enrich(t, page("schedule", u)).Doc["subjectOf"].([]any); len(nodes) != 3 {
			t.Errorf("%s: %d nodes, want 3", u, len(nodes))
		}
	}
	for name, d := range map[string]sdk.JSONLDDoc{
		"about":  page("about", "https://studio.example/about"),
		"locale": page("schedule", "https://studio.example/de/schedule"),
	} {
		if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) {
			t.Errorf("%s changed: %v", name, got.Doc)
		}
	}
}

func TestEnrichScheduleRelativeBase(t *testing.T) {
	enrichHost(t, twoRows(berlin(t)))
	d := scheduleDoc()
	d.BaseURL = ""
	nodes, _ := enrich(t, d).Doc["subjectOf"].([]any)
	if len(nodes) != 3 {
		t.Fatalf("nodes: %v", nodes)
	}
	offer := nodes[0].(map[string]any)["offers"].(map[string]any)
	if _, has := offer["url"]; has {
		t.Errorf("offer url without an absolute base: %v", offer)
	}
}

func TestEnrichScheduleCap50(t *testing.T) {
	loc := berlin(t)
	var rows []sessionRow
	for i := range 60 {
		st := time.Date(2026, 12, 11, 7, 0, 0, 0, loc).Add(time.Duration(i) * time.Minute)
		rows = append(rows, sessionRow{ID: int64(i + 1), ClassName: "C", RoomName: "R", StartsAt: st, EndsAt: st.Add(time.Hour), Status: "scheduled", SpacesLeft: 1})
	}
	enrichHost(t, rows)
	if nodes, _ := enrich(t, scheduleDoc()).Doc["subjectOf"].([]any); len(nodes) != 50 {
		t.Errorf("%d nodes, want 50", len(nodes))
	}
}

func TestEnrichClassStableOnly(t *testing.T) {
	h := enrichHost(t, twoRows(berlin(t))[:2])
	nodes, _ := enrich(t, classDoc()).Doc["subjectOf"].([]any)
	if len(nodes) != 2 {
		t.Fatalf("nodes: %v", nodes)
	}
	for _, n := range nodes {
		keys := map[string]bool{}
		for k := range n.(map[string]any) {
			keys[k] = true
		}
		if !reflect.DeepEqual(keys, map[string]bool{"@type": true, "name": true, "startDate": true, "location": true}) {
			t.Errorf("keys %v", keys)
		}
	}
	if len(h.calls) != 1 || h.calls[0].args[0] != "c1" || h.calls[0].args[1] != maxEventNodes {
		t.Errorf("calls %+v", h.calls)
	}
}

func TestEnrichNoStudioName(t *testing.T) {
	h := enrichHost(t, twoRows(berlin(t)))
	h.settings = `{"timezone":"Europe/Berlin"}`
	nodes, _ := enrich(t, scheduleDoc()).Doc["subjectOf"].([]any)
	first := nodes[0].(map[string]any)
	if first["location"].(map[string]any)["name"] != "Studio 1" {
		t.Errorf("location %v", first["location"])
	}
	if _, has := first["organizer"]; has {
		t.Error("organizer without a studio name")
	}
}

func TestEnrichKeepsExistingSubjectOf(t *testing.T) {
	h := enrichHost(t, twoRows(berlin(t)))
	d := scheduleDoc()
	d.Doc["subjectOf"] = []any{"mine"}
	if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) {
		t.Errorf("subjectOf replaced: %v", got.Doc)
	}
	if len(h.calls) != 0 {
		t.Error("db call although the document is taken")
	}
}

func TestEnrichUnrelatedNoHostCall(t *testing.T) {
	enrichHost(t, twoRows(berlin(t)))
	n := countHostCalls(t)
	for name, d := range map[string]sdk.JSONLDDoc{
		"post":       {Entity: sdk.EntityRef{ID: "p", SchemaSlug: "post", Slug: "schedule"}, Doc: map[string]any{"@type": "Article"}},
		"home":       {Entity: sdk.EntityRef{SchemaSlug: "page", Slug: "home"}, BaseURL: "https://studio.example", Doc: map[string]any{"url": "https://studio.example/"}},
		"other":      {Entity: sdk.EntityRef{ID: "p2", SchemaSlug: "class-booking-page", Slug: "pricing"}, Doc: map[string]any{"@type": "WebPage"}},
		"bad class":  {Entity: sdk.EntityRef{ID: "../x", SchemaSlug: "class"}, Doc: map[string]any{"@type": "Thing"}},
		"instructor": {Entity: sdk.EntityRef{ID: "i1", SchemaSlug: "instructor"}, Doc: map[string]any{"@type": "Person"}},
	} {
		if got := enrich(t, d); !reflect.DeepEqual(got.Doc, d.Doc) {
			t.Errorf("%s changed: %v", name, got.Doc)
		}
	}
	if *n != 0 {
		t.Errorf("%d host calls for unrelated documents", *n)
	}
}

func TestEnrichFailsOpen(t *testing.T) {
	cases := map[string]func(h *fakeHost){
		"panic":   func(h *fakeHost) { h.answer = func(call) (string, error) { panic("boom") } },
		"no rows": func(h *fakeHost) { answerRows(t, h, nil) },
	}
	for name, setup := range cases {
		for _, mk := range []func() sdk.JSONLDDoc{scheduleDoc, classDoc} {
			h := enrichHost(t, twoRows(berlin(t)))
			setup(h)
			in := mk()
			want := mk().Doc
			if got := enrich(t, in); !reflect.DeepEqual(got.Doc, want) {
				t.Errorf("%s: %v", name, got.Doc)
			}
			if !reflect.DeepEqual(in.Doc, want) {
				t.Errorf("%s: the input map was changed", name)
			}
		}
	}
}

func TestEnrichReportsHostFailure(t *testing.T) {
	cases := map[string]func(h *fakeHost){
		"settings error": func(h *fakeHost) { h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable} },
		"db error": func(h *fakeHost) {
			h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
		},
	}
	for name, setup := range cases {
		for _, mk := range []func() sdk.JSONLDDoc{scheduleDoc, classDoc} {
			h := enrichHost(t, twoRows(berlin(t)))
			setup(h)
			want := mk().Doc
			got, err := enrichEvents(mk())
			// The schedule is never cached: its failure is logged, not returned.
			isClass := mk().Entity.SchemaSlug == classSchema
			if (err != nil) != isClass || !reflect.DeepEqual(got.Doc, want) {
				t.Errorf("%s: doc %v err %v (class %v)", name, got.Doc, err, isClass)
			}
			if len(h.logs) != 1 {
				t.Errorf("%s: logs %v", name, h.logs)
			}
		}
	}
}

func TestEnrichNoGraph(t *testing.T) {
	enrichHost(t, twoRows(berlin(t)))
	got := enrich(t, scheduleDoc()).Doc
	if _, has := got["@graph"]; has {
		t.Error("@graph added")
	}
	if len(got) != 4 {
		t.Errorf("keys: %v", got)
	}
}
