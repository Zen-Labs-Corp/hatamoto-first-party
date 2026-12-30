package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// bookPage renders /book with a query against a host that has the two plan
// availability of the adapter tests and the rooms list.
func bookPage(t *testing.T, cell string, query map[string]string) (sdk.PageContext, *fakeHost) {
	t.Helper()
	return bookPageHint(t, cell, hintCell, query)
}

// bookPageHint is bookPage with its own answer to the free-from query.
func bookPageHint(t *testing.T, cell, hint string, query map[string]string) (sdk.PageContext, *fakeHost) {
	t.Helper()
	h := roomsHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "generate_series(1, 60)") {
			return hint, nil
		}
		return cell, nil
	}
	out, err := pageFilter(sdk.PageContext{Path: pathBook, Query: query, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out, h
}

// hintCell answers the free-from query of the sold-out room r2.
const hintCell = `{"r2":"2027-05-20"}`

var searchQuery = map[string]string{"checkin": "2027-05-10", "checkout": "2027-05-13", "adults": "2", "children": "0"}

func TestBookNoDatesShowsSearch(t *testing.T) {
	out, h := bookPage(t, twoPlanCell, map[string]string{"rate": "summer-deal"})
	b := out.Blocks[0]
	if b.ID != "ph" || b.Type != "stay_search" {
		t.Fatalf("block = %+v", b)
	}
	c := b.Content
	if c["checkin"] != testToday || c["checkout"] != "2027-01-02" || c["rate"] != "summer-deal" || c["problem"] != nil {
		t.Errorf("content = %+v", c)
	}
	html := renderSection(t, "stay_search", c)
	for _, want := range []string{`method="get" action="/book"`, `name="checkin" value="2027-01-01" min="2027-01-01"`,
		`name="checkout" value="2027-01-02"`, `<option value="2" selected>2</option>`, `<option value="0" selected>0</option>`,
		`<input type="hidden" name="rate" value="summer-deal">`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	// Only the offer of the rate link is read.
	if n := len(otherCalls(h)); n != 0 || len(h.entityCalls) != 1 {
		t.Errorf("%d db calls, %d entity calls", n, len(h.entityCalls))
	}
}

func TestBookBadDatesProblem(t *testing.T) {
	for name, q := range map[string]map[string]string{
		"past":   {"checkin": "2026-12-30", "checkout": "2027-01-03", "adults": "2"},
		"order":  {"checkin": "2027-05-13", "checkout": "2027-05-10", "adults": "2"},
		"guests": {"checkin": "2027-05-10", "checkout": "2027-05-13", "adults": "0"},
	} {
		out, h := bookPage(t, twoPlanCell, q)
		c := out.Blocks[0].Content
		if out.Blocks[0].Type != "stay_search" || c["problem"] == nil || c["problem"] == "" {
			t.Errorf("%s: %+v", name, out.Blocks[0])
		}
		if len(otherCalls(h)) != 0 {
			t.Errorf("%s: queried the database", name)
		}
		if h := renderSection(t, "stay_search", c); !strings.Contains(h, `role="alert"`) {
			t.Errorf("%s: problem not shown: %s", name, h)
		}
	}
}

// A search over 30 nights on a hotel site (no whole home, no setting) is the
// 0.2.1 "dates" problem, and the home site asks for up to 90.
func TestBookLongStaySearch(t *testing.T) {
	long := map[string]string{"checkin": "2027-05-10", "checkout": "2027-06-24", "adults": "2", "children": "0"} // 45 nights
	stubSiteMax(t, 30)
	out, _ := bookPage(t, twoPlanCell, long)
	if c := out.Blocks[0].Content; out.Blocks[0].Type != "stay_search" || c["problem"] != problemText["dates"] {
		t.Errorf("hotel, 45 nights: %+v", out.Blocks[0])
	}
	stubSiteMax(t, 90)
	homes := strings.ReplaceAll(twoPlanCell, `"closed":false`, `"closed":false,"stay_kind":"entire_place"`)
	if out, _ = bookPage(t, homes, long); out.Blocks[0].Type != "stay_results" {
		t.Errorf("home site, 45 nights: %+v", out.Blocks[0])
	}
	long["checkout"] = "2027-08-09" // 91 nights
	out, _ = bookPage(t, twoPlanCell, long)
	if c := out.Blocks[0].Content; out.Blocks[0].Type != "stay_search" || c["problem"] != "Please choose a check-in date from today and a stay of 1 to 90 nights." {
		t.Errorf("home site, 91 nights: %+v", out.Blocks[0])
	}
}

func TestProblemMessageNamesTheLimit(t *testing.T) {
	if got := problemMessage("dates", nil); got != problemText["dates"] {
		t.Errorf("no limit: %q", got)
	}
	if got := problemMessage("dates", &nightLimit{setting: 20}); got != problemText["dates"] {
		t.Errorf("setting 20: %q", got)
	}
	if got := problemMessage("dates", &nightLimit{setting: 60}); got != "Please choose a check-in date from today and a stay of 1 to 60 nights." {
		t.Errorf("setting 60: %q", got)
	}
	if got := problemMessage("guests", &nightLimit{setting: 60}); got != problemText["guests"] {
		t.Errorf("guests: %q", got)
	}
}

func TestBookResultsCards(t *testing.T) {
	q := map[string]string{"rate": "saver"}
	for k, v := range searchQuery {
		q[k] = v
	}
	out, h := bookPage(t, twoPlanCell, q)
	b := out.Blocks[0]
	if b.Type != "stay_results" {
		t.Fatalf("block = %+v", b)
	}
	c := b.Content
	if c["summary"] != "3 nights · 2 adults" || c["note"] != "Prices for the whole stay, taxes included." ||
		c["change_href"] != "/book?rate=saver" {
		t.Errorf("content = %+v", c)
	}
	rooms := c["rooms"].([]map[string]any)
	if len(rooms) != 2 {
		t.Fatalf("rooms = %+v", rooms)
	}
	r1 := rooms[0]
	// Plan 2 (saver) is the cheapest: 3 x 8000.
	if r1["name"] != "Double" || r1["facts"] != "18 m² · queen bed · courtyard" || r1["from"] != "from EUR 240" ||
		r1["left"] != "2 left" || r1["available"] != true || r1["photo"] != "https://img.example.com/a.jpg" {
		t.Errorf("r1 = %+v", r1)
	}
	href := r1["href"].(string)
	for _, want := range []string{"/book?", "checkin=2027-05-10", "checkout=2027-05-13", "adults=2", "children=0", "room=r1", "rate=saver"} {
		if !strings.Contains(href, want) {
			t.Errorf("href %q lacks %q", href, want)
		}
	}
	if r2 := rooms[1]; r2["available"] != false || r2["reason_text"] != "Not available for these dates." || r2["href"] != nil {
		t.Errorf("r2 = %+v", r2)
	}
	html := renderSection(t, "stay_results", c)
	for _, want := range []string{"<h3>Double</h3>", "from EUR 240", "2 left", "Select this room", "Not available for these dates.", "Change search"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if n := len(h.calls); n != 2 {
		t.Errorf("%d db calls, want the availability read and the free-from hint", n)
	}
	if n := len(h.entityCalls); n != 2 {
		t.Errorf("%d entity calls, want the rooms and the offers of the rate link", n)
	}
}

func TestBookUnpublishedRoomNotShown(t *testing.T) {
	cell := strings.Replace(twoPlanCell, `{"id":"r2","name":"Suite"`, `{"id":"r3","name":"Draft"`, 1)
	out, _ := bookPage(t, cell, searchQuery)
	rooms := out.Blocks[0].Content["rooms"].([]map[string]any)
	if len(rooms) != 1 || rooms[0]["name"] != "Double" {
		t.Errorf("rooms = %+v", rooms)
	}
}

func TestBookNoneAvailableNotice(t *testing.T) {
	cell := strings.Replace(twoPlanCell, `"free_units":[11,12]`, `"free_units":[]`, 1)
	// Nothing free and no later date either: the notice.
	out, _ := bookPageHint(t, cell, `{}`, searchQuery)
	b := out.Blocks[0]
	if b.Type != "stay_notice" || b.Content["title"] != "No rooms available" || b.Content["back"] != "/book" {
		t.Errorf("block = %+v", b)
	}
	// A later free date is worth showing: the cards carry it.
	out, _ = bookPage(t, cell, searchQuery)
	if out.Blocks[0].Type != "stay_results" {
		t.Errorf("with a free-from hint: %+v", out.Blocks[0])
	}
}

func TestBookHostErrorsShowNotice(t *testing.T) {
	h := roomsHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	out, _ := pageFilter(sdk.PageContext{Path: pathBook, Query: searchQuery})
	if len(out.Blocks) != 1 || out.Blocks[0].Content["title"] != "Something went wrong" {
		t.Errorf("out = %+v", out.Blocks)
	}
}

func TestStepsHaveNoScript(t *testing.T) {
	out, _ := bookPage(t, twoPlanCell, searchQuery)
	html := renderSection(t, "stay_results", out.Blocks[0].Content)
	search := searchForm(sdk.PageContext{}, stepState{}, testToday, "x")
	html += renderSection(t, "stay_search", search.Blocks[0].Content)
	forms := 1
	for _, q := range []map[string]string{{"room": "h1"}, {"room": "h1", "checkin": "2027-01-05"}} {
		cal, _ := calPage(t, calCell, q)
		html += renderSection(t, "stay_calendar", cal.Blocks[0].Content)
		forms++
	}
	for _, bad := range []string{"<script", "javascript:", "<textarea", "formaction"} {
		if strings.Contains(strings.ToLower(html), bad) {
			t.Errorf("html contains %q", bad)
		}
	}
	for _, bad := range []string{" onclick=", " onchange=", " onload=", " onerror=", " onfocus=", " oninput="} {
		if strings.Contains(strings.ToLower(html), bad) {
			t.Errorf("html contains %q", bad)
		}
	}
	if strings.Count(html, "<form") != forms || strings.Count(html, `<form method="get" action="/book">`) != forms {
		t.Errorf("want only GET forms to /book, one per section (%d):\n%s", forms, html)
	}
}

func keylessResults(t *testing.T, plans string) (map[string]any, *flowHostT) {
	t.Helper()
	h := flowHost(t)
	h.settings = keylessSettings
	h.plans = plans
	hotelPlanAnswer(h.fakeHost, "true")
	out, err := pageFilter(sdk.PageContext{Path: pathBook, Query: searchQuery, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	rooms, _ := out.Blocks[0].Content["rooms"].([]map[string]any)
	if len(rooms) == 0 { // nothing bookable and no hint: the notice
		return out.Blocks[0].Content, h
	}
	return rooms[0], h
}

func TestResultsKeylessIgnoresCardPlans(t *testing.T) {
	// r1 is 3 x 100 on the card plan and 3 x 80 on the hotel plan: from = the hotel plan.
	r, _ := keylessResults(t, keylessPlans)
	if r["available"] != true || r["from"] != "from EUR 240" {
		t.Errorf("room = %+v", r)
	}
	// Every plan is a card plan: the room is not bookable.
	r, _ = keylessResults(t, strings.ReplaceAll(keylessPlans, "pay_at_hotel", "full"))
	if r["title"] != "No rooms available" || r["from"] != nil || r["href"] != nil {
		t.Errorf("card-only room = %+v", r)
	}
}

func TestResultsWithKeysUnchanged(t *testing.T) {
	h := flowHost(t)
	h.plans = keylessPlans
	out, _ := pageFilter(sdk.PageContext{Path: pathBook, Query: searchQuery, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	rooms := out.Blocks[0].Content["rooms"].([]map[string]any)
	if rooms[0]["from"] != "from EUR 240" || len(h.statements("'cancel_days_before'")) != 0 {
		t.Errorf("room = %+v, plan reads %d", rooms[0], len(h.statements("'cancel_days_before'")))
	}
}

// ruleCell is twoPlanCell with room type r1 extended by rt (extra JSON keys)
// and the given restriction rows.
func ruleCell(rt, restrictions string) string {
	c := strings.Replace(twoPlanCell, `"id":"r1","name":"Double",`, `"id":"r1","name":"Double",`+rt+`,`, 1)
	return strings.TrimSuffix(c, "}") + `,"restrictions":[` + restrictions + `]}`
}

func TestRuleTextSentences(t *testing.T) {
	q := stayQuery{CheckIn: "2027-02-16", CheckOut: "2027-02-19", Adults: 2}
	const today = "2027-01-01"
	for _, c := range []struct {
		name, reason, kind, want string
		rule                     ruleInfo
	}{
		{"arrival", "arrival_day", kindHome, "This home takes arrivals on Monday and Friday.", ruleInfo{Days: 17}},
		{"arrival three", "arrival_day", kindHome, "This home takes arrivals on Monday, Wednesday and Friday.", ruleInfo{Days: 21}},
		{"arrival one", "arrival_day", kindHome, "This home takes arrivals on Sunday.", ruleInfo{Days: 64}},
		{"departure", "departure_day", kindHome, "This home takes departures on Saturday and Sunday.", ruleInfo{Days: 96}},
		{"room arrival", "arrival_day", "room", "This room takes arrivals on Friday.", ruleInfo{Days: 16}},
		{"min stay", "min_stay", kindHome, "Stays here are at least 3 nights.", ruleInfo{Nights: 3}},
		{"min stay room keeps 0.2.1 text", "min_stay", "room", "", ruleInfo{Nights: 3}},
		{"max stay", "max_stay", kindHome, "Stays here are at most 90 nights.", ruleInfo{Nights: 90}},
		{"one-night gap", "gap", kindHome, "These dates leave a one-night gap: choose 17–19 Feb or 17–20 Feb.", ruleInfo{GapBefore: "2027-02-14", Turnover: 2}},
		{"no night", "gap", kindHome, "These dates leave no night between stays: choose 18–19 Feb or 18–21 Feb.", ruleInfo{GapBefore: "2027-02-15", Turnover: 2}},
		{"turnover 1 no night", "gap", kindHome, "These dates leave no night between stays: choose 17–19 Feb or 17–20 Feb.", ruleInfo{GapBefore: "2027-02-15", Turnover: 1}},
		{"gap after", "gap", kindHome, "These dates leave a one-night gap: choose 16–18 Feb or 15–18 Feb.", ruleInfo{GapAfter: "2027-02-20", Turnover: 2}},
		{"both sides shorten only", "gap", kindHome, "These dates leave no night between stays: choose 17–18 Feb.", ruleInfo{GapBefore: "2027-02-15", GapAfter: "2027-02-19", Turnover: 1}},
		{"sold out is no rule", "sold_out", kindHome, "", ruleInfo{}},
	} {
		if got := ruleText(c.reason, &c.rule, c.kind, q, today); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// Nothing before today is offered.
	if got := ruleText("gap", &ruleInfo{GapAfter: "2027-02-20", Turnover: 2}, kindHome, q, "2027-02-16"); got != "These dates leave a one-night gap: choose 16–18 Feb." {
		t.Errorf("past alternative: %q", got)
	}
	if got := ruleText("arrival_day", nil, kindHome, q, today); got != "" {
		t.Errorf("no rule detail: %q", got)
	}
}

func TestResultsShowRuleText(t *testing.T) {
	// 2027-05-10 is a Monday: arrivals on Tuesday and Friday only.
	restr := `{"room_type_id":"r1","first_night":"2027-05-01","last_night":"2027-05-31","arrival_days":18}`
	// The Suite stays bookable so the page lists rooms.
	open := func(c string) string { return strings.Replace(c, `"free_units":[]`, `"free_units":[13]`, 1) }
	out, _ := bookPage(t, open(ruleCell(`"stay_kind":"entire_place"`, restr)), searchQuery)
	r1 := out.Blocks[0].Content["rooms"].([]map[string]any)[0]
	if r1["available"] != false || r1["reason_text"] != "This home takes arrivals on Tuesday and Friday." {
		t.Errorf("home: %+v", r1)
	}
	out, _ = bookPage(t, open(ruleCell(`"closed":false`, restr)), searchQuery)
	if r1 := out.Blocks[0].Content["rooms"].([]map[string]any)[0]; r1["reason_text"] != "This room takes arrivals on Tuesday and Friday." {
		t.Errorf("room: %+v", r1)
	}
}

// otherCalls are the database calls of a page except the one that words the
// search heading (all homes or not).
func otherCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if c.sql != allHomesSQL {
			out = append(out, c)
		}
	}
	return out
}
