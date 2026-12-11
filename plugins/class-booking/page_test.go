package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// fixedNow pins the clock to one instant for a test.
func fixedNow(t *testing.T, at time.Time) {
	t.Helper()
	orig := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = orig })
}

// countHostCalls counts every host call made after it is installed; call it
// after newFakeHost.
func countHostCalls(t *testing.T) *int {
	t.Helper()
	inner := callHost
	n := 0
	callHost = func(fn string, a, o any) error {
		n++
		return inner(fn, a, o)
	}
	return &n
}

// noEntities fails the test on any entities call.
func noEntities(t *testing.T, h *fakeHost) {
	t.Helper()
	h.entities = func(fn string, _ map[string]any) (string, error) {
		t.Errorf("entities call %s", fn)
		return "{}", nil
	}
}

// answerRows makes every db call return the rows as the jsonb cell (see answerWindow).
func answerRows(t *testing.T, h *fakeHost, rows []sessionRow) {
	t.Helper()
	answerWindow(t, h, rows, nil)
}

// answerWindow is answerRows with the start of the latest scheduled session.
func answerWindow(t *testing.T, h *fakeHost, rows []sessionRow, latest *time.Time) {
	t.Helper()
	win, err := json.Marshal(map[string]any{"rows": rows, "latest": latest})
	if err != nil {
		t.Fatal(err)
	}
	list, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	// The window query answers an object, every other query a list.
	h.answer = func(c call) (string, error) {
		if c.sql == windowSQL {
			return string(win), nil
		}
		return string(list), nil
	}
}

const pageSettings = `{"timezone":"Europe/Berlin","booking_opens_days":14,"studio_name":"Studio"}`

// pageHost is a fake host at Thu 10 Dec 2026, 06:00 local, with the fixture
// window answered.
func pageHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = pageSettings
	noEntities(t, h)
	loc := berlin(t)
	fixedNow(t, time.Date(2026, 12, 10, 6, 0, 0, 0, loc))
	answerRows(t, h, windowFixture(loc))
	return h
}

func TestPageOtherPathUntouched(t *testing.T) {
	newFakeHost(t)
	n := countHostCalls(t)
	for _, path := range []string{"/about", "/booking", "/schedule/x", "/classes/reformer"} {
		in := sdk.PageContext{Path: path, Blocks: []sdk.Block{{ID: "b1", Type: "class_today"}}}
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("%s: changed %+v err %v", path, out, err)
		}
	}
	if *n != 0 {
		t.Errorf("%d host calls on other paths", *n)
	}
}

func TestPageHomeWithoutBlockNoHostCall(t *testing.T) {
	newFakeHost(t)
	n := countHostCalls(t)
	in := sdk.PageContext{Path: "/", Blocks: []sdk.Block{{ID: "b1", Type: "hero"}}}
	out, err := pageFilter(in)
	if err != nil || !reflect.DeepEqual(out, in) || *n != 0 {
		t.Errorf("home without a block: %d host calls, out %+v err %v", *n, out, err)
	}
}

func TestPageHomeNeverAppends(t *testing.T) {
	pageHost(t)
	in := sdk.PageContext{Path: "/", Blocks: []sdk.Block{{ID: "b1", Type: "hero"}, {ID: "b2", Type: "class_today"}}}
	out, _ := pageFilter(in)
	if len(out.Blocks) != 2 {
		t.Errorf("home got %d blocks, want 2", len(out.Blocks))
	}
	if out.Blocks[0].Content != nil {
		t.Error("an unrelated block was filled")
	}
}

func TestPageHomeFillsToday(t *testing.T) {
	pageHost(t)
	in := sdk.PageContext{Path: "/", Blocks: []sdk.Block{{ID: "b1", Type: "class_today", Title: "Today"}}}
	out, err := pageFilter(in)
	if err != nil {
		t.Fatal(err)
	}
	b := out.Blocks[0]
	rows, _ := b.Content["rows"].([]map[string]any)
	if b.ID != "b1" || b.Type != "class_today" || b.Title != "Today" || len(rows) != 3 {
		t.Errorf("block %+v", b)
	}
	if in.Blocks[0].Content != nil {
		t.Error("the input block was changed")
	}
}

func TestPageScheduleFillsPlaceholder(t *testing.T) {
	pageHost(t)
	for name, b := range map[string]sdk.Block{
		"type":   {ID: "s1", Type: "class_schedule", Title: "Week"},
		"anchor": {ID: "s1", Type: "text", Title: "Week", Fields: map[string]any{"anchor": "class-booking"}},
	} {
		in := sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "h", Type: "hero"}, b}}
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 2 {
			t.Fatalf("%s: %+v err %v", name, out.Blocks, err)
		}
		got := out.Blocks[1]
		if got.ID != "s1" || got.Type != "class_schedule" || got.Title != "Week" || got.Content["days"] == nil {
			t.Errorf("%s: %+v", name, got)
		}
		if out.Blocks[0].Content != nil {
			t.Errorf("%s: the hero was filled", name)
		}
	}
}

func TestPageScheduleAppends(t *testing.T) {
	pageHost(t)
	in := sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "h", Type: "hero"}}}
	out, _ := pageFilter(in)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != "class-booking-main" || out.Blocks[1].Type != "class_schedule" {
		t.Errorf("blocks %+v", out.Blocks)
	}
	if len(in.Blocks) != 1 {
		t.Error("the input blocks were changed")
	}
}

func TestPageScheduleOmitsHeading(t *testing.T) {
	pageHost(t)
	for name, blocks := range map[string][]sdk.Block{
		"type":     {{ID: "s1", Type: "class_schedule"}},
		"anchor":   {{ID: "s1", Type: "text", Fields: map[string]any{"anchor": "class-booking"}}},
		"appended": {{ID: "h", Type: "hero"}},
	} {
		out, err := pageFilter(sdk.PageContext{Path: "/schedule", Blocks: blocks})
		if err != nil {
			t.Fatal(err)
		}
		got := out.Blocks[len(out.Blocks)-1]
		if got.Type != "class_schedule" || got.Content["days"] == nil {
			t.Fatalf("%s: %+v", name, got)
		}
		if _, has := got.Content["title"]; has {
			t.Errorf("%s: the schedule has a heading %v", name, got.Content["title"])
		}
	}
}

func TestPageScheduleTitledVariant(t *testing.T) {
	pageHost(t)
	in := sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule", Fields: map[string]any{"variant": "titled"}}}}
	out, _ := pageFilter(in)
	if got := out.Blocks[0].Content["title"]; got != "Schedule" {
		t.Errorf("title %v", got)
	}
}

func TestPageHomeScheduleKeepsHeading(t *testing.T) {
	pageHost(t)
	out, _ := pageFilter(sdk.PageContext{Path: "/", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule"}}})
	if got := out.Blocks[0].Content["title"]; got != "Schedule" {
		t.Errorf("title %v", got)
	}
}

func TestPageOneQuery(t *testing.T) {
	h := pageHost(t)
	n := countHostCalls(t)
	_, _ = pageFilter(sdk.PageContext{Path: "/schedule", Query: map[string]string{"class": "c1", "time": "evening"}})
	if len(h.calls) != 1 || h.calls[0].fn != sdk.FnDBQuery {
		t.Fatalf("db calls: %+v", h.calls)
	}
	if *n != 2 { // settings.get and the one query
		t.Errorf("%d host calls, want 2", *n)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestPageUsesQuery(t *testing.T) {
	h := pageHost(t)
	out, _ := pageFilter(sdk.PageContext{Path: "/schedule", Query: map[string]string{"week": "2"}})
	if len(h.calls) != 1 || h.calls[0].args[0] != "2026-12-23T23:00:00Z" {
		t.Errorf("window args %v", h.calls[0].args)
	}
	if out.Blocks[0].Content["week"] != 2 {
		t.Errorf("week %v", out.Blocks[0].Content["week"])
	}
}

func TestPageFailsOpen(t *testing.T) {
	in := sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule"}}}
	cases := map[string]func(h *fakeHost){
		"panic": func(h *fakeHost) { h.answer = func(call) (string, error) { panic("boom") } },
	}
	for name, setup := range cases {
		h := pageHost(t)
		setup(h)
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("%s: out %+v err %v", name, out, err)
		}
	}
}

func TestPageReportsHostFailure(t *testing.T) {
	in := sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule"}}}
	cases := map[string]func(h *fakeHost){
		"settings error": func(h *fakeHost) { h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable} },
		"db error": func(h *fakeHost) {
			h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
		},
	}
	for name, setup := range cases {
		h := pageHost(t)
		setup(h)
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("%s: out %+v err %v, want the input and no error", name, out, err)
		}
		if len(h.logs) != 1 {
			t.Errorf("%s: logs %v", name, h.logs)
		}
	}
}

func TestPageSchedulePagesToLatestSession(t *testing.T) {
	loc := berlin(t)
	in := sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule"}}}
	oneOff := time.Date(2027, 1, 14, 18, 0, 0, 0, loc) // five weeks after the fixture's Thu 10 Dec
	cases := []struct {
		name   string
		latest *time.Time
		query  map[string]string
		week   int
		day    any
		next   bool
		calls  int
	}{
		{"one-off week", &oneOff, map[string]string{"week": "5"}, 5, "", false, 1},
		{"before the one-off", &oneOff, map[string]string{"week": "4"}, 4, "", true, 1},
		{"one-off day", &oneOff, map[string]string{"day": "2027-01-14"}, 5, "2027-01-14", false, 1},
		{"past the one-off", &oneOff, map[string]string{"week": "6"}, 0, "", true, 2},
		{"default stops at the horizon", nil, map[string]string{"week": "2"}, 2, "", false, 1},
		{"nothing beyond the horizon", nil, map[string]string{"week": "3"}, 0, "", true, 2},
		{"moved inside the horizon", &oneOff, map[string]string{"week": "2"}, 2, "", true, 1},
	}
	for _, c := range cases {
		h := pageHost(t)
		answerWindow(t, h, windowFixture(loc), c.latest)
		out, err := pageFilter(sdk.PageContext{Path: in.Path, Blocks: in.Blocks, Query: c.query})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := out.Blocks[0].Content
		if got["week"] != c.week || got["day"] != c.day || (got["next_href"] != nil) != c.next || len(h.calls) != c.calls {
			t.Errorf("%s: week %v day %v next %v, %d db calls", c.name, got["week"], got["day"], got["next_href"], len(h.calls))
		}
	}
}

func TestPageFilterRegistered(t *testing.T) {
	pageHost(t)
	in, _ := json.Marshal(sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule"}}})
	out, err := guest.Handle(sdk.RenderPage.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	var got sdk.PageContext
	if err := json.Unmarshal(out, &got); err != nil || len(got.Blocks) != 1 || got.Blocks[0].Content["days"] == nil {
		t.Errorf("round trip: %s err %v", out, err)
	}
}
