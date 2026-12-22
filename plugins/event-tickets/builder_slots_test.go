package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestWeeklyText(t *testing.T) {
	at := func(a string, days ...int) struct {
		At       string `json:"at"`
		Weekdays []int  `json:"weekdays"`
	} {
		return struct {
			At       string `json:"at"`
			Weekdays []int  `json:"weekdays"`
		}{a, days}
	}
	type times = []struct {
		At       string `json:"at"`
		Weekdays []int  `json:"weekdays"`
	}
	all := []int{1, 2, 3, 4, 5, 6, 7}
	for _, c := range []struct {
		name string
		in   []weekly
		want string
	}{
		{"daily one time", []weekly{{Weekdays: all, Times: times{at("18:00")}}}, "Daily 18:00"},
		{"daily two times sorted", []weekly{{Weekdays: all, Times: times{at("18:00"), at("10:00")}}}, "Daily 10:00, 18:00"},
		{"mon to fri", []weekly{{Weekdays: []int{1, 2, 3, 4, 5}, Times: times{at("09:30")}}}, "Mon-Fri 09:30"},
		{"mon wed fri", []weekly{{Weekdays: []int{5, 1, 3}, Times: times{at("18:00")}}}, "Mon, Wed, Fri 18:00"},
		{"mockup line", []weekly{{Weekdays: all, Times: times{at("18:00"), at("10:00", 6)}}}, "Daily 18:00, Sat also 10:00"},
		{"two schedules", []weekly{
			{Weekdays: []int{1, 2}, Times: times{at("10:00")}},
			{Weekdays: []int{6}, Times: times{at("11:00")}},
		}, "Mon, Tue 10:00; Sat 11:00"},
		{"empty", nil, ""},
		{"no times", []weekly{{Weekdays: all}}, ""},
	} {
		if got := weeklyText(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

const (
	nextEntity = `{"id":"t1","schema_slug":"tour","name":"Old Harbour at Dusk","status":"published","url":"/tours/old-harbour","attributes":{}}`
	nextOne    = `[{"entity_id":"t1","starts_at":"2026-04-09T17:00:00Z","places_left":3,"tz":"Europe/Lisbon"},
{"entity_id":"t1","starts_at":"2026-04-10T19:30:00Z","places_left":0,"tz":"Europe/Lisbon"}]`
)

type nextHost struct {
	calls []call
	rows  map[string]string // SQL substring -> jsonb cell
	err   error
	list  string // entities.list answer
}

func newNextHost(t *testing.T, h *nextHost) *nextHost {
	t.Helper()
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(`{"currency":"EUR"}`, out)
		case sdk.FnEntitiesGet:
			h.calls = append(h.calls, call{fn, "", []any{a["id"]}})
			return jsonInto(nextEntity, out)
		case sdk.FnEntitiesList:
			h.calls = append(h.calls, call{fn, "", nil})
			if h.list == "" {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			return jsonInto(h.list, out)
		case sdk.FnDBQuery:
			h.calls = append(h.calls, call{fn, sql, ar})
			if h.err != nil {
				return h.err
			}
			if strings.HasPrefix(sql, "SELECT to_jsonb(EXISTS") {
				return jsonInto(`{"rows":[[true]]}`, out)
			}
			for k, v := range h.rows {
				if strings.Contains(sql, k) {
					return jsonInto(`{"rows":[[`+v+`]]}`, out)
				}
			}
		}
		t.Fatalf("unexpected host call %s %s", fn, sql)
		return nil
	}
	return h
}

func (h *nextHost) count(fn string) (n int) {
	for _, c := range h.calls {
		if c.fn == fn {
			n++
		}
	}
	return
}

func nextQuery(entity string, limit int) sdk.BuilderDataRequest {
	return sdk.BuilderDataRequest{EntityID: entity, Requests: []sdk.BuilderDataQuery{{ID: "n", Source: sourceNext, Limit: limit}}}
}

func TestNextItemsOfThePageEntry(t *testing.T) {
	h := newNextHost(t, &nextHost{rows: map[string]string{"LIMIT $4": nextOne}})
	got, _ := runBuilder(t, nextQuery("t1", 48))
	items := got.Results[0].Items
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	first := items[0]
	if first.Title != "Old Harbour at Dusk" || first.URL != "/tours/old-harbour" {
		t.Errorf("item = %+v", first)
	}
	want := map[string]string{"starts_at": "2026-04-09T18:00:00+01:00", "date": "2026-04-09", "time": "18:00", "left": "3", "full": "", "entry_id": "t1"}
	if len(first.Attrs) != len(want) {
		t.Errorf("attrs = %+v", first.Attrs)
	}
	for k, v := range want {
		if first.Attrs[k] != v {
			t.Errorf("attr %s = %q, want %q", k, first.Attrs[k], v)
		}
	}
	if a := items[1].Attrs; a["full"] != "1" || a["left"] != "0" || a["time"] != "20:30" {
		t.Errorf("full time attrs = %+v", a)
	}
	if n := h.count(sdk.FnEntitiesGet); n != 1 {
		t.Errorf("entities.get calls = %d, want 1", n)
	}
}

func TestNextItemsFallbackToTheSingleLaterTime(t *testing.T) {
	h := newNextHost(t, &nextHost{rows: map[string]string{
		"LIMIT $4": `[]`,
		"LIMIT 1":  `[{"entity_id":"t1","starts_at":"2026-06-01T09:00:00Z","places_left":8,"tz":""}]`,
	}})
	got, _ := runBuilder(t, nextQuery("t1", 48))
	items := got.Results[0].Items
	if len(items) != 1 || items[0].Attrs["date"] != "2026-06-01" || items[0].Attrs["time"] != "09:00" {
		t.Fatalf("items = %+v", items)
	}
	if h.count(sdk.FnDBQuery) < 3 { // rows, later, exists
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestNextItemsNothingSellable(t *testing.T) {
	newNextHost(t, &nextHost{rows: map[string]string{"LIMIT $4": `[]`, "LIMIT 1": `[]`}})
	got, _ := runBuilder(t, nextQuery("t1", 48))
	if len(got.Results) != 1 || len(got.Results[0].Items) != 0 {
		t.Errorf("results = %+v", got.Results)
	}
}

func TestNextItemsWithoutEntityResolveAtMostEightEntries(t *testing.T) {
	var rows []string
	for i := range 12 {
		rows = append(rows, `{"entity_id":"e`+itoa(int64(i))+`","starts_at":"2026-04-09T17:00:00Z","places_left":2,"tz":"Europe/Lisbon"}`)
	}
	h := newNextHost(t, &nextHost{rows: map[string]string{"s.entity_id <> $1": "[" + strings.Join(rows, ",") + "]"}})
	got, _ := runBuilder(t, nextQuery("", 48))
	if n := h.count(sdk.FnEntitiesGet); n != 8 {
		t.Errorf("entities.get calls = %d, want 8", n)
	}
	if n := len(got.Results[0].Items); n != 8 {
		t.Errorf("items = %d, want 8", n)
	}
}

func TestNextItemsDropUnresolvedEntries(t *testing.T) {
	newNextHost(t, &nextHost{rows: map[string]string{"s.entity_id <> $1": `[{"entity_id":"t1","starts_at":"2026-04-09T17:00:00Z","places_left":2,"tz":""}]`}})
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesGet {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return base(fn, args, out)
	}
	got, _ := runBuilder(t, nextQuery("", 48))
	if len(got.Results[0].Items) != 0 {
		t.Errorf("items = %+v", got.Results[0].Items)
	}
}

func TestNextDBErrorFailsTheFilter(t *testing.T) {
	newNextHost(t, &nextHost{err: errors.New("pq: boom secret")})
	out, err := answerBuilder(nextQuery("t1", 48))
	if !errors.Is(err, errTicketsUnavailable) || strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	if len(out.Results) != 1 || len(out.Results[0].Items) != 0 {
		t.Errorf("results = %+v", out.Results)
	}
}

func TestTimesValue(t *testing.T) {
	h := newNextHost(t, &nextHost{rows: map[string]string{
		"FROM schedules WHERE entity_id": `[{"weekdays":[1,2,3,4,5,6,7],"times":[{"at":"18:00"},{"at":"10:00","weekdays":[6]}]}]`,
	}})
	req := sdk.BuilderDataRequest{EntityID: "t1", Requests: []sdk.BuilderDataQuery{{ID: "w", Source: sourceTimes}}}
	got, _ := runBuilder(t, req)
	if v := got.Results[0].Value; v != "Daily 18:00, Sat also 10:00" {
		t.Errorf("value = %q", v)
	}
	if n := h.count(sdk.FnEntitiesGet); n != 0 {
		t.Errorf("entities.get calls = %d", n)
	}
}

func TestTimesWithoutEntityNoHostCall(t *testing.T) {
	h := newNextHost(t, &nextHost{})
	req := sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "w", Source: sourceTimes}}}
	got, _ := runBuilder(t, req)
	if len(h.calls) != 0 || len(got.Results) != 1 || got.Results[0].Value != "" {
		t.Errorf("calls = %+v results = %+v", h.calls, got.Results)
	}
}

func TestTimesDBErrorFailsTheFilter(t *testing.T) {
	newNextHost(t, &nextHost{err: errors.New("pq: boom")})
	req := sdk.BuilderDataRequest{EntityID: "t1", Requests: []sdk.BuilderDataQuery{{ID: "w", Source: sourceTimes}}}
	if _, err := answerBuilder(req); err == nil {
		t.Error("want an error")
	}
}

func entriesQuery(typ string) sdk.BuilderDataRequest {
	return sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "e", Source: sourceEntries, Limit: 48, Params: map[string]any{"type": typ}}}}
}

const entriesList = `{"items":[
{"id":"t1","schema_slug":"tour","name":"Old Harbour at Dusk","status":"published","url":"/tours/old-harbour","attributes":{"gallery":[{"url":"/media/a.jpg"},"/media/b.jpg"],"summary":"A walk"}},
{"id":"t2","schema_slug":"tour","name":"Market Morning","status":"published","url":"/tours/market","attributes":{"image":"/media/m.jpg","gallery":["/media/x.jpg"],"excerpt":"Taste","summary":"ignored"}},
{"id":"t3","schema_slug":"tour","name":"No Times","status":"published","url":"/tours/none","attributes":{}}]}`

func TestEntriesItems(t *testing.T) {
	h := newNextHost(t, &nextHost{list: entriesList, rows: map[string]string{"jsonb_array_elements_text": `[
{"entity_id":"t2","schedules":[{"weekdays":[1,2,3,4,5,6,7],"times":[{"at":"09:00"}]}],"min_price":null,"next_at":"2026-04-10T08:00:00Z","next_tz":"Europe/Lisbon"},
{"entity_id":"t1","schedules":[{"weekdays":[1,2,3,4,5,6,7],"times":[{"at":"18:00"},{"at":"10:00","weekdays":[6]}]}],"min_price":2900,"next_at":"2026-04-09T17:00:00Z","next_tz":"Europe/Lisbon"},
{"entity_id":"t3","schedules":[],"min_price":null,"next_at":null,"next_tz":null},
{"entity_id":"t4","schedules":[],"min_price":null,"next_at":null,"next_tz":null}]`}})
	got, _ := runBuilder(t, entriesQuery("tour"))
	items := got.Results[0].Items
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	// ascending by next time; t4 is not in the list and is dropped; none without next goes last
	if items[0].Title != "Old Harbour at Dusk" || items[1].Title != "Market Morning" {
		t.Errorf("order = %q, %q", items[0].Title, items[1].Title)
	}
	a := items[0].Attrs
	want := map[string]string{"next": "Thu 9 Apr, 18:00", "times": "Daily 18:00, Sat also 10:00", "price_from": "29.00", "currency": "EUR"}
	if len(a) != len(want) {
		t.Errorf("attrs = %+v", a)
	}
	for k, v := range want {
		if a[k] != v {
			t.Errorf("attr %s = %q, want %q", k, a[k], v)
		}
	}
	if items[0].Image != "/media/a.jpg" || items[0].Excerpt != "A walk" || items[0].URL != "/tours/old-harbour" {
		t.Errorf("first = %+v", items[0])
	}
	m := items[1]
	if m.Image != "/media/m.jpg" || m.Excerpt != "Taste" || m.Attrs["price_from"] != "" {
		t.Errorf("second = %+v", m)
	}
	if items[2].Title != "No Times" || items[2].Attrs["next"] != "" {
		t.Errorf("third = %+v", items[2])
	}
	if h.count(sdk.FnEntitiesList) != 1 || h.count(sdk.FnDBQuery) != 1 || len(h.calls) != 2 {
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestEntriesGalleryStringAndSummaryFallback(t *testing.T) {
	newNextHost(t, &nextHost{list: entriesList, rows: map[string]string{"jsonb_array_elements_text": `[
{"entity_id":"t1","schedules":[],"min_price":null,"next_at":null,"next_tz":null}]`}})
	items, err := entriesItems("tour", 48)
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v, err %v", items, err)
	}
	if items[0].Excerpt != "A walk" || items[0].Image != "/media/a.jpg" {
		t.Errorf("item = %+v", items[0])
	}
	if got := entryImage(map[string]any{"gallery": []any{"/media/b.jpg"}}); got != "/media/b.jpg" {
		t.Errorf("gallery string = %q", got)
	}
}

func TestEntriesUnscheduledDropped(t *testing.T) {
	newNextHost(t, &nextHost{list: entriesList, rows: map[string]string{"jsonb_array_elements_text": `[]`}})
	items, err := entriesItems("tour", 48)
	if err != nil || len(items) != 0 {
		t.Errorf("items = %+v, err %v", items, err)
	}
}

func TestEntriesLimitAndPriceFormat(t *testing.T) {
	newNextHost(t, &nextHost{list: entriesList, rows: map[string]string{"jsonb_array_elements_text": `[
{"entity_id":"t1","schedules":[],"min_price":2900,"next_at":"2026-04-09T17:00:00Z","next_tz":""},
{"entity_id":"t2","schedules":[],"min_price":100,"next_at":"2026-04-10T17:00:00Z","next_tz":""}]`}})
	items, _ := entriesItems("tour", 1)
	if len(items) != 1 || items[0].Attrs["price_from"] != "29.00" || items[0].Attrs["next"] != "Thu 9 Apr, 17:00" {
		t.Errorf("items = %+v", items)
	}
}

func TestEntriesTypeMissingOrInvalidNoHostCall(t *testing.T) {
	h := newNextHost(t, &nextHost{list: entriesList})
	for _, typ := range []string{"", "Bad Type", "x;drop", "1tour"} {
		got, _ := runBuilder(t, entriesQuery(typ))
		if len(got.Results) != 1 || len(got.Results[0].Items) != 0 {
			t.Errorf("type %q: results = %+v", typ, got.Results)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls = %+v", h.calls)
	}
}

func TestEntriesListNotFoundIsEmpty(t *testing.T) {
	h := newNextHost(t, &nextHost{})
	items, err := entriesItems("tour", 48)
	if err != nil || len(items) != 0 || h.count(sdk.FnDBQuery) != 0 {
		t.Errorf("items = %+v, err %v, calls %+v", items, err, h.calls)
	}
}

func TestEntriesDBErrorFailsTheFilter(t *testing.T) {
	newNextHost(t, &nextHost{list: entriesList, err: errors.New("pq: boom secret")})
	_, err := answerBuilder(entriesQuery("tour"))
	if !errors.Is(err, errTicketsUnavailable) || strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

// The entries list asks for a small page, and a page the host refuses as too
// large is no items rather than a failed filter.
func TestEntriesSmallPageAndInvalidArgumentIsNoItems(t *testing.T) {
	var limit any
	newNextHost(t, &nextHost{})
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(`{"currency":"EUR"}`, out)
		case sdk.FnEntitiesList:
			limit = args.(map[string]any)["limit"]
			return &sdk.HostError{Code: sdk.ErrInvalidArgument}
		}
		t.Fatalf("unexpected host call %s", fn)
		return nil
	}
	items, err := entriesItems("tour", 48)
	if err != nil || len(items) != 0 {
		t.Errorf("items = %+v, err %v", items, err)
	}
	if limit != 50 {
		t.Errorf("limit = %v, want 50", limit)
	}
}
