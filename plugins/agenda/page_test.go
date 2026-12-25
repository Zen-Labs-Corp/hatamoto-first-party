package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
)

// pageHost fakes settings.get and the schedule query, recording the calls.
type pageHost struct {
	calls []string
	args  []any
	err   error
	rows  []publicRow // replaces the default two sessions when set
}

func (h *pageHost) install() {
	resetScheduleCache()
	callHost = func(fn string, args, out any) error {
		h.calls = append(h.calls, fn)
		h.args = append(h.args, args)
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(`{"rooms":["Main","Studio"]}`), out)
		case "db.query":
			if h.err != nil {
				return h.err
			}
			list := h.rows
			if list == nil {
				list = []publicRow{
					{EntryID: "a", Slug: "a", Title: "Opening", Day: "2026-06-03", StartMin: 600, EndMin: 660, Room: "Main", Kind: "session", Track: "Web"},
					{EntryID: "b", Slug: "b", Title: "Later", Day: "2026-06-04", StartMin: 600, EndMin: 660, Room: "Main", Kind: "session", Track: "Data"},
				}
			}
			rows, _ := json.Marshal(list)
			return json.Unmarshal([]byte(`{"rows":[[`+string(rows)+`]]}`), out)
		}
		return errors.New("unexpected " + fn)
	}
}

// count counts the calls of fn; the schedule version reads are not counted.
func (h *pageHost) count(fn string) int {
	n := 0
	for i, c := range h.calls {
		if c == fn && !isVersionQuery(h.args[i]) {
			n++
		}
	}
	return n
}

func gridPage(path string, q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{{ID: "g", Type: "agenda_grid", Title: "Agenda"}, {ID: "x", Type: "text"}}}
}

func TestPageFilterFillsAgendaGrid(t *testing.T) {
	h := &pageHost{}
	h.install()
	out, err := pageFilter(gridPage("/agenda", nil))
	if err != nil {
		t.Fatal(err)
	}
	c := out.Blocks[0].Content
	if c == nil || c["caption"] != "Agenda for Wed 3 June" || c["capped"] != false {
		t.Fatalf("content = %+v", c)
	}
	if out.Blocks[0].ID != "g" || out.Blocks[0].Title != "Agenda" || out.Blocks[1].Content != nil {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestPageFilterOneQuery(t *testing.T) {
	h := &pageHost{}
	h.install()
	if _, err := pageFilter(gridPage("/agenda", nil)); err != nil {
		t.Fatal(err)
	}
	if h.count("db.query") != 1 || h.count("settings.get") != 1 || len(h.calls) != 3 {
		t.Errorf("calls = %v", h.calls)
	}
}

func mineRows() []publicRow {
	return []publicRow{
		{EntryID: idA, Slug: "a", Title: "Opening", Day: "2026-06-03", StartMin: 600, EndMin: 660, Room: "Main", Kind: "session", Track: "Web", Locale: "en"},
		{EntryID: idB, Slug: "b", Title: "Later", Day: "2026-06-04", StartMin: 600, EndMin: 660, Room: "Main", Kind: "session", Track: "Data", Locale: "fr"},
		{EntryID: idC, Title: "Lunch", Day: "2026-06-03", StartMin: 700, EndMin: 760, Kind: "break"},
	}
}

func TestPageFilterMyAgendaMine(t *testing.T) {
	h := &pageHost{rows: mineRows()}
	h.install()
	out, err := pageFilter(gridPage("/my-agenda", nil))
	if err != nil {
		t.Fatal(err)
	}
	c := out.Blocks[0].Content
	if c == nil || c["mine"] != true || c["complete"] != "true" {
		t.Fatalf("content = %+v", c)
	}
	if days := c["days"].([]map[string]any); len(days) != 2 {
		t.Errorf("want both days and locales, no break: %+v", days)
	}
	if h.count("db.query") != 1 || h.count("settings.get") != 1 || len(h.calls) != 3 {
		t.Errorf("calls = %v", h.calls)
	}
	if out.Blocks[1].Content != nil {
		t.Errorf("other block filled: %+v", out.Blocks[1])
	}
	h2 := &pageHost{rows: mineRows()}
	h2.install()
	out2, _ := pageFilter(gridPage("/my-agenda", map[string]string{"day": "2026-06-04", "track": "x"}))
	if !reflect.DeepEqual(c, out2.Blocks[0].Content) {
		t.Errorf("query changed the mine content: %+v", out2.Blocks[0].Content)
	}
}

func TestPageFilterModeMineField(t *testing.T) {
	h := &pageHost{rows: mineRows()}
	h.install()
	in := sdk.PageContext{Path: "/elsewhere", Blocks: []sdk.Block{{ID: "g", Type: "agenda_grid", Fields: map[string]any{"mode": "mine"}}}}
	out, _ := pageFilter(in)
	if c := out.Blocks[0].Content; c == nil || c["mine"] != true {
		t.Errorf("content = %+v", c)
	}
}

func TestPageFilterMyAgendaHostError(t *testing.T) {
	h := &pageHost{err: errors.New("down")}
	h.install()
	in := gridPage("/my-agenda", nil)
	out, err := pageFilter(in)
	if err != nil {
		t.Fatalf("a load failure must not be a filter error: %v", err)
	}
	if want := map[string]any{"unavailable": true}; !reflect.DeepEqual(out.Blocks[0].Content, want) {
		t.Errorf("grid block = %+v", out.Blocks[0].Content)
	}
	if out.Blocks[1].Content != nil || in.Blocks[0].Content != nil {
		t.Errorf("other block or the input changed: %+v", out.Blocks[1])
	}
}

func TestPageFilterAgendaHostError(t *testing.T) {
	h := &pageHost{err: errors.New("down")}
	h.install()
	in := sdk.PageContext{Path: "/elsewhere", Blocks: []sdk.Block{
		{ID: "a", Type: "agenda_grid", Fields: map[string]any{"mode": "all"}},
		{ID: "m", Type: "agenda_grid", Fields: map[string]any{"mode": "mine"}},
		{ID: "o", Type: "agenda_grid"},
	}}
	out, err := pageFilter(in)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"unavailable": true}
	if !reflect.DeepEqual(out.Blocks[0].Content, want) || !reflect.DeepEqual(out.Blocks[1].Content, want) || out.Blocks[2].Content != nil {
		t.Errorf("blocks = %+v", out.Blocks)
	}
	out, _ = pageFilter(gridPage("/agenda", nil))
	if !reflect.DeepEqual(out.Blocks[0].Content, want) {
		t.Errorf("/agenda block = %+v", out.Blocks[0].Content)
	}
}

func TestPageFilterNoBlockNoHostCall(t *testing.T) {
	h := &pageHost{}
	h.install()
	in := sdk.PageContext{Path: "/agenda", Blocks: []sdk.Block{{ID: "x", Type: "text"}}}
	out, _ := pageFilter(in)
	if !reflect.DeepEqual(in, out) || len(h.calls) != 0 {
		t.Errorf("calls = %v", h.calls)
	}
}

func TestPageFilterFailOpen(t *testing.T) {
	h := &pageHost{err: errors.New("db down: secret")}
	h.install()
	in := gridPage("/agenda", nil)
	out, err := pageFilter(in)
	if err != nil || out.Blocks[0].Content["unavailable"] != true {
		t.Errorf("a host error shows the notice: out=%+v err=%v", out, err)
	}
	callHost = func(string, any, any) error { panic("boom") }
	if out, err := pageFilter(in); err != nil || !reflect.DeepEqual(in, out) {
		t.Errorf("panic: out=%+v err=%v", out, err)
	}
}

func TestPageFilterQueryParams(t *testing.T) {
	h := &pageHost{}
	h.install()
	out, _ := pageFilter(gridPage("/agenda", map[string]string{"day": "2026-06-04", "track": "data"}))
	c := out.Blocks[0].Content
	if c["caption"] != "Agenda for Thu 4 June" {
		t.Errorf("caption = %v", c["caption"])
	}
	tr := c["tracks"].([]map[string]any)
	if len(tr) != 3 || tr[2]["label"] != "Data" || tr[2]["current"] != "true" {
		t.Errorf("tracks = %+v", tr)
	}
}
