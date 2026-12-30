package main

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// calRoomsList has the hotel room r1 and the published whole home h1.
const calRoomsList = `{"items":[
{"id":"r1","slug":"double","name":"Double","status":"published","attributes":{"max_adults":2}},
{"id":"h1","slug":"larch-cabin","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","max_adults":4}}],"next_cursor":null}`

// calCell is the calendar of h1: one unit, turnover 1, nights 10 and 11 gone.
const calCell = `{"found":true,"stay_kind":"entire_place","turnover_nights":1,"units":1,"live":["2027-01-10","2027-01-11"],
"closed":[],"unit_closed":[],"restrictions":[],"plans":[1]}`

// calPage renders /book with a query against a host whose calendar read answers cell.
func calPage(t *testing.T, cell string, query map[string]string) (sdk.PageContext, *fakeHost) {
	t.Helper()
	h := newFakeHost(t)
	h.settings = keysSettings
	h.entities = func(string, map[string]any) (string, error) { return calRoomsList, nil }
	h.answer = func(c call) (string, error) {
		if c.sql == guestCalendarSQL {
			return cell, nil
		}
		return `null`, nil
	}
	out, err := pageFilter(sdk.PageContext{Path: pathBook, Query: query, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out, h
}

// calCells are the non-blank day cells of every month of the block.
func calCells(t *testing.T, c map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	months, _ := c["months"].([]map[string]any)
	for _, m := range months {
		for _, w := range m["weeks"].([][]map[string]any) {
			if len(w) != 7 {
				t.Fatalf("a week of %d cells", len(w))
			}
			for _, cell := range w {
				if cell["day"] != nil {
					out = append(out, cell)
				}
			}
		}
	}
	return out
}

func TestCalendarPageArrivalStep(t *testing.T) {
	out, h := calPage(t, calCell, map[string]string{"room": "h1"})
	b := out.Blocks[0]
	if b.Type != "stay_calendar" {
		t.Fatalf("block = %+v", b)
	}
	c := b.Content
	if months, _ := c["months"].([]map[string]any); len(months) != 2 || months[0]["title"] != "January 2027" || months[1]["title"] != "February 2027" {
		t.Fatalf("months = %+v", c["months"])
	}
	if c["title"] != "Larch Cabin" || c["name"] != "checkin" || c["button"] != "Choose arrival" {
		t.Errorf("content = %+v", c)
	}
	label := regexp.MustCompile(`^\d{1,2} [A-Z][a-z]+, (free|taken|no arrival)$`)
	free := 0
	for _, cell := range calCells(t, c) {
		if !label.MatchString(cell["label"].(string)) {
			t.Errorf("label %q", cell["label"])
		}
		if pick := cell["pick"] == true; pick != (cell["state"] == "free") {
			t.Errorf("%v: pick=%v state=%v", cell["date"], pick, cell["state"])
		}
		if cell["pick"] == true {
			free++
		}
	}
	if len(calCells(t, c)) != 31+28 {
		t.Errorf("%d day cells", len(calCells(t, c)))
	}
	html := renderSection(t, "stay_calendar", c)
	if n := strings.Count(html, `type="radio" name="checkin"`); n != free || free == 0 {
		t.Errorf("%d checkin radios for %d free days", n, free)
	}
	for _, want := range []string{`<input type="hidden" name="room" value="h1">`, `<button type="submit">Choose arrival</button>`,
		`10 January, taken`, `9 January, no arrival`, `12 January, no arrival`, `13 January, free`, `1 January, free`, `method="get" action="/book"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{`name="checkout"`, `type="hidden" name="checkin"`} {
		if strings.Contains(html, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	// One statement for the calendar, none per day.
	if len(h.calls) != 1 {
		t.Errorf("%d db calls", len(h.calls))
	}
}

func TestCalendarPageDepartureStep(t *testing.T) {
	out, _ := calPage(t, calCell, map[string]string{"room": "h1", "checkin": "2027-01-05", "adults": "3", "children": "1"})
	c := out.Blocks[0].Content
	if out.Blocks[0].Type != "stay_calendar" || c["name"] != "checkout" || c["button"] != "Show price" || c["arrive_text"] != "Tue 5 Jan" {
		t.Fatalf("content = %+v", c)
	}
	html := renderSection(t, "stay_calendar", c)
	for _, want := range []string{`<input type="hidden" name="checkin" value="2027-01-05">`, `type="radio" name="checkout" value="2027-01-06"`,
		`type="radio" name="checkout" value="2027-01-09"`, `5 January, arrival`, `9 January, leave`, `<option value="3" selected>3</option>`,
		`<option value="1" selected>1</option>`, `href="/book?room=h1"`, `<button type="submit">Show price</button>`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	// Turnover: the night before the next stay is not a check-out; nothing is picked as an arrival.
	for _, bad := range []string{`name="checkout" value="2027-01-10"`, `name="checkout" value="2027-01-05"`, `type="radio" name="checkin"`} {
		if strings.Contains(html, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	if n := strings.Count(html, `name="checkout" value=`); n != 4 {
		t.Errorf("%d departures, want 4", n)
	}
	// The second month is the month after the arrival's.
	if m := c["months"].([]map[string]any); m[0]["title"] != "January 2027" || m[1]["title"] != "February 2027" {
		t.Errorf("months = %+v", m)
	}
	// An arrival that cannot start a stay falls back to the first step with a message.
	out, _ = calPage(t, calCell, map[string]string{"room": "h1", "checkin": "2027-01-10"})
	c = out.Blocks[0].Content
	if c["name"] != "checkin" || c["problem"] == nil || c["arrive"] != nil {
		t.Errorf("stale arrival: %+v", c)
	}
}

func TestCalendarPageRefusals(t *testing.T) {
	// A hotel room keeps the search form.
	out, h := calPage(t, calCell, map[string]string{"room": "r1"})
	if out.Blocks[0].Type != "stay_search" || len(otherCalls(h)) != 0 {
		t.Errorf("hotel room: %+v, %d calls", out.Blocks[0], len(h.calls))
	}
	// A check-in without a check-out only means something on a home.
	out, _ = calPage(t, calCell, map[string]string{"room": "r1", "checkin": "2027-01-05"})
	if c := out.Blocks[0].Content; out.Blocks[0].Type != "stay_search" || c["problem"] == nil || c["problem"] == "" {
		t.Errorf("hotel with arrival: %+v", out.Blocks[0])
	}
	out, _ = calPage(t, calCell, map[string]string{"checkin": "2027-01-05"})
	if c := out.Blocks[0].Content; out.Blocks[0].Type != "stay_search" || c["problem"] == nil {
		t.Errorf("no room: %+v", out.Blocks[0])
	}
	// A past arrival is a dates problem.
	out, h = calPage(t, calCell, map[string]string{"room": "h1", "checkin": "2026-12-30"})
	if c := out.Blocks[0].Content; out.Blocks[0].Type != "stay_search" || c["problem"] == nil || len(otherCalls(h)) != 0 {
		t.Errorf("past arrival: %+v", out.Blocks[0])
	}
	// An unknown or inactive type is a bad link, a failed read the error notice.
	out, _ = calPage(t, `{"found":false}`, map[string]string{"room": "h1"})
	if out.Blocks[0].Type != "stay_notice" || out.Blocks[0].Content["title"] != "This link does not work" {
		t.Errorf("unknown type: %+v", out.Blocks[0])
	}
	out, _ = calPage(t, `not json`, map[string]string{"room": "h1"})
	if out.Blocks[0].Type != "stay_notice" || out.Blocks[0].Content["title"] != "Something went wrong" {
		t.Errorf("read error: %+v", out.Blocks[0])
	}
}

func TestReadStateArrival(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	st, problem := readState(get(map[string]string{"room": "h1", "checkin": "2027-03-12"}), testToday, nil)
	if problem != "" || st.Arrive != "2027-03-12" || st.Room != "h1" || st.Q.CheckIn != "" || st.Q.Adults != 2 || st.Q.Children != 0 {
		t.Errorf("default guests: %+v %q", st, problem)
	}
	st, _ = readState(get(map[string]string{"room": "h1", "checkin": "2027-03-12", "adults": "3", "children": "2"}), testToday, nil)
	if st.Q.Adults != 3 || st.Q.Children != 2 {
		t.Errorf("guests: %+v", st)
	}
	if q := st.query(); q.Get("checkin") != "2027-03-12" || q.Get("room") != "h1" || q.Get("checkout") != "" || q.Get("adults") != "3" {
		t.Errorf("query = %v", q)
	}
	for name, m := range map[string]map[string]string{
		"past":      {"room": "h1", "checkin": "2026-12-31"},
		"not a day": {"room": "h1", "checkin": "2027-02-30"},
		"horizon":   {"room": "h1", "checkin": "2030-01-01"},
		"no room":   {"checkin": "2027-03-12"},
	} {
		if _, problem := readState(get(m), testToday, nil); problem != "dates" {
			t.Errorf("%s: problem %q", name, problem)
		}
	}
	for name, m := range map[string]map[string]string{
		"adults 0":   {"room": "h1", "checkin": "2027-03-12", "adults": "0"},
		"adults 9":   {"room": "h1", "checkin": "2027-03-12", "adults": "9"},
		"children x": {"room": "h1", "checkin": "2027-03-12", "children": "x"},
	} {
		if _, problem := readState(get(m), testToday, nil); problem != "guests" {
			t.Errorf("%s: problem %q", name, problem)
		}
	}
	// A full stay keeps today's reading.
	st, problem = readState(get(map[string]string{"room": "h1", "checkin": "2027-03-12", "checkout": "2027-03-14", "adults": "2"}), testToday, nil)
	if problem != "" || st.Arrive != "" || st.Q.CheckOut != "2027-03-14" {
		t.Errorf("full stay: %+v %q", st, problem)
	}
}
