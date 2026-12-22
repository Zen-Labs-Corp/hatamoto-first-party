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
			if strings.Contains(sql, "EXISTS (SELECT 1 FROM schedules") {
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
