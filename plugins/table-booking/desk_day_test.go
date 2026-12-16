package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func epoch(h, m int) int64 { return time.Date(2027, 1, 15, h, m, 0, 0, time.UTC).Unix() }

// deskDocFor is what deskDaySQL answers for a day with a held garden.
func deskDocFor(bookings string) string {
	return fmt.Sprintf(`{"services":[
  {"id":1,"name":"Dinner","first_seating":"19:00","last_seating":"21:00","pacing_covers":6,"mode":"tables","covers_cap":null,"walkin":25,"closed":false,"closed_reason":""},
  {"id":2,"name":"Late","first_seating":"22:00","last_seating":"22:30","pacing_covers":0,"mode":"tables","covers_cap":null,"walkin":0,"closed":true,"closed_reason":"Private party"}],
 "tables":[{"id":11,"label":"T1","max_seats":4,"area_id":7,"area":"Inside","online":true,"held":false},
  {"id":12,"label":"T2","max_seats":4,"area_id":7,"area":"Inside","online":true,"held":false},
  {"id":13,"label":"G1","max_seats":6,"area_id":9,"area":"Garden","online":true,"held":true}],
 "blocks":[{"id":3,"table_id":12,"starts":%d,"ends":%d,"reason":"Repair"}],
 "held":[{"enquiry_id":5,"area_id":9,"all_areas":false,"area":"Garden","space_name":"Garden room","party":30,"at_time":"19:00"}],
 "bookings":[%s]}`, epoch(19, 0), epoch(20, 0), bookings)
}

func deskBookingJSON(id int, hh, mm int, party int, sealed, tables, extra string) string {
	return fmt.Sprintf(`{"id":%d,"ref":"TB-%d","service_id":1,"starts":%d,"ends":%d,"name":"Guest %d","phone":"+351 912 345 678","occasion":"",
 "staff_note":"","diet_sealed":%s,"party":%d,"status":"confirmed","source":"online","fee_cents":0,"tables":%s,"visits":2,"no_shows":0,
 "card_saved":false,"chargeable":false%s}`, id, 1000+id, epoch(hh, mm), epoch(hh+1, mm+30), id, sealed, party, tables, extra)
}

func deskDayHost(t *testing.T, doc string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH sv AS") {
			return doc, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func TestDeskDayShowsHeldAreaAndTimeline(t *testing.T) {
	bookings := deskBookingJSON(7, 19, 0, 2, `"S(diet:7):no nuts"`, `["T1"]`, `,"staff_note":"window"`) + "," +
		deskBookingJSON(8, 19, 15, 6, `"garbage"`, `["T1","T2"]`, "")
	h := deskDayHost(t, deskDocFor(bookings))
	var args []any
	inner := h.answer
	h.answer = func(c call) (string, error) { args = c.args; return inner(c) }
	setNow(t, time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/desk", Pattern: "/admin/desk", User: asEditor,
		Query: map[string][]string{"date": {"2027-01-15"}}})
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("%v %+v", err, res)
	}
	if len(args) != 5 || args[0] != "2027-01-15" || args[1] != "2027-01-15T00:00:00Z" || args[2] != "2027-01-16T00:00:00Z" || args[3] != 5 {
		t.Errorf("args = %v", args)
	}
	var day deskDay
	if err := json.Unmarshal([]byte(res.Body), &day); err != nil {
		t.Fatal(err)
	}
	if len(day.Held) != 1 || day.Held[0].SpaceName != "Garden room" || day.Held[0].AreaID != 9 || day.Held[0].Party != 30 {
		t.Errorf("held = %+v", day.Held)
	}
	if len(day.Services) != 2 {
		t.Fatalf("services = %+v", day.Services)
	}
	dinner := day.Services[0]
	if dinner.SpacesHeld != 1 || dinner.Covers != 8 || dinner.Bookings != 2 || dinner.Notes != 2 || dinner.Pace != 6 {
		t.Errorf("KPIs = %+v", dinner)
	}
	if dinner.WalkinSeats != 2 { // T1 + T2 online and free, 8 seats, 25 percent; the held garden is not counted
		t.Errorf("walk-in seats = %d, want 2", dinner.WalkinSeats)
	}
	rows := map[string]deskRow{}
	for _, r := range dinner.Rows {
		rows[r.Label] = r
	}
	if g := rows["G1"]; !g.Held || g.Free || len(g.Bookings) != 0 {
		t.Errorf("held table row = %+v", g)
	}
	if r := rows["T1"]; len(r.Bookings) != 1 || r.Bookings[0].From != "19:00" || r.Free || len(r.Bookings[0].Flags) != 2 {
		t.Errorf("T1 row = %+v", r)
	}
	if r := rows["T1+T2"]; r.Seats != 8 || len(r.Bookings) != 1 || r.Bookings[0].Party != 6 {
		t.Errorf("combined row = %+v", r)
	}
	if r := rows["T2"]; len(r.Blocks) != 1 || r.Blocks[0].Reason != "Repair" || r.Free {
		t.Errorf("T2 row = %+v", r)
	}
	if len(day.Blocks) != 1 || day.Blocks[0].From != "19:00" || day.Blocks[0].To != "20:00" {
		t.Errorf("blocks = %+v", day.Blocks)
	}
	if len(dinner.Cells) != 9 || dinner.Cells[0].Time != "19:00" || dinner.Cells[0].Arrivals != 2 || dinner.Cells[1].Arrivals != 6 || dinner.Cells[1].Covers != 8 {
		t.Errorf("cells = %+v", dinner.Cells)
	}
	if late := day.Services[1]; !late.Closed || late.ClosedReason != "Private party" || len(late.Rows) != 0 {
		t.Errorf("closed service = %+v", late)
	}
	g, f := dinner.List[0], dinner.List[1]
	if g.Diet != "no nuts" || g.DietError || g.StaffNote != "window" || g.Phone == "" || g.Visits != 2 {
		t.Errorf("first booking = %+v", g)
	}
	if f.Diet != "" || !f.DietError {
		t.Errorf("a note that cannot be opened = %+v", f)
	}
	for _, leak := range []string{"email", "diet_sealed", "manage_hash", "ics_hash", "token_sealed", "stripe", "garbage", "S(diet", "enquirer@"} {
		if strings.Contains(strings.ToLower(res.Body), strings.ToLower(leak)) {
			t.Errorf("the answer holds %q", leak)
		}
	}
	for _, s := range h.seals {
		if !strings.HasPrefix(s.Context, "diet:") {
			t.Errorf("sealed context %q", s.Context)
		}
	}
	assertGuardWords(t, deskDaySQL)
}

func TestDeskDayStaffOnlyAndBadDate(t *testing.T) {
	h := deskDayHost(t, deskDocFor(""))
	if code, _ := adminGet(t, "/admin/desk", &sdk.HTTPUser{ID: "u", Role: "viewer"}, nil); code != http.StatusForbidden {
		t.Errorf("viewer got %d", code)
	}
	for _, d := range []string{"x", "2027-02-30", "20270115"} {
		if code, _ := adminGet(t, "/admin/desk", asOwner, map[string][]string{"date": {d}}); code != http.StatusBadRequest {
			t.Errorf("date %q got %d", d, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused requests", len(h.calls))
	}
	if code, body := adminGet(t, "/admin/desk", asEditor, nil); code != http.StatusOK || body["ok"] != true {
		t.Errorf("empty day got %d %v", code, body)
	}
}

func TestDeskDayCapsRowsAndOpenCalls(t *testing.T) {
	var rows []string
	for i := 1; i <= 301; i++ {
		rows = append(rows, deskBookingJSON(i, 19, 0, 2, fmt.Sprintf(`"S(diet:%d):x"`, i), `["T1"]`, ""))
	}
	deskDayHost(t, deskDocFor(strings.Join(rows, ",")))
	opens := 0
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDataOpen {
			opens++
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	code, body := adminGet(t, "/admin/desk", asEditor, map[string][]string{"date": {"2027-01-15"}})
	if code != http.StatusOK || body["truncated"] != true {
		t.Fatalf("got %d truncated=%v", code, body["truncated"])
	}
	svc := body["services"].([]any)[0].(map[string]any)
	if n := len(svc["list"].([]any)); n != 300 {
		t.Errorf("list has %d bookings, want 300", n)
	}
	if opens != 300 {
		t.Errorf("%d notes opened, want 300", opens)
	}
}

func TestDeskDayDatabaseDownFailsClosed(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db down"} }
	if code, _ := adminGet(t, "/admin/desk", asEditor, nil); code != http.StatusServiceUnavailable {
		t.Errorf("got %d", code)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "db down") {
			t.Errorf("log holds the error text: %q", l)
		}
	}
}

const blockBody = `{"table_ids":[11,12],"date":"2027-01-15","from":"19:00","to":"23:00","reason":"Repair"}`

func TestBlockCreateRules(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.answer = func(c call) (string, error) { return `{"wanted":2,"known":2,"created":2,"conflicts":[]}`, nil }
	for name, body := range map[string]string{
		"no tables":      `{"table_ids":[],"date":"2027-01-15","from":"19:00","to":"23:00"}`,
		"bad id":         `{"table_ids":[0],"date":"2027-01-15","from":"19:00","to":"23:00"}`,
		"bad date":       `{"table_ids":[11],"date":"15/01","from":"19:00","to":"23:00"}`,
		"bad time":       `{"table_ids":[11],"date":"2027-01-15","from":"7pm","to":"23:00"}`,
		"empty span":     `{"table_ids":[11],"date":"2027-01-15","from":"19:00","to":"19:00"}`,
		"to before from": `{"table_ids":[11],"date":"2027-01-15","from":"19:00","to":"09:00"}`,
		"long reason":    `{"table_ids":[11],"date":"2027-01-15","from":"19:00","to":"23:00","reason":"` + strings.Repeat("x", 81) + `"}`,
		"unknown key":    `{"table_ids":[11],"date":"2027-01-15","from":"19:00","to":"23:00","booking":1}`,
	} {
		if code, _ := adminPost(t, "/admin/blocks", nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s got %d", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused bodies", len(h.calls))
	}
	if code, _ := adminPost(t, "/admin/blocks", nil, &sdk.HTTPUser{ID: "u", Role: "viewer"}, blockBody); code != http.StatusForbidden {
		t.Errorf("viewer got %d", code)
	}
	if code, body := adminPost(t, "/admin/blocks", nil, asEditor, blockBody); code != http.StatusOK || body["created"] != float64(2) {
		t.Fatalf("got %d %v", code, body)
	}
	a := h.calls[len(h.calls)-1].args
	if a[0] != "[11,12]" || a[1] != "2027-01-15T19:00:00Z" || a[2] != "2027-01-15T23:00:00Z" || a[3] != "Repair" {
		t.Errorf("args = %v", a)
	}
	// An evening past midnight, until 01:00.
	adminPost(t, "/admin/blocks", nil, asEditor, `{"table_ids":[11],"date":"2027-01-15","from":"22:00","to":"01:00"}`)
	if a := h.calls[len(h.calls)-1].args; a[1] != "2027-01-15T22:00:00Z" || a[2] != "2027-01-16T01:00:00Z" {
		t.Errorf("past midnight args = %v", a)
	}
}

func TestBlockConflictIs409AndUnknownTable(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"wanted":2,"known":2,"created":0,"conflicts":["T2"]}`, nil }
	code, body := adminPost(t, "/admin/blocks", nil, asEditor, blockBody)
	if code != http.StatusConflict || fmt.Sprint(body["conflicts"]) != "[T2]" {
		t.Errorf("conflict got %d %v", code, body)
	}
	h.answer = func(c call) (string, error) { return `{"wanted":2,"known":1,"created":0,"conflicts":[]}`, nil }
	if code, _ := adminPost(t, "/admin/blocks", nil, asEditor, blockBody); code != http.StatusBadRequest {
		t.Errorf("unknown table got %d", code)
	}
	assertGuardWords(t, insertBlocksSQL)
	assertGuardWords(t, deleteBlockSQL)
}

func TestBlockDelete(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"deleted":0}`, nil }
	if code, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "3"}, asEditor, `{}`); code != http.StatusNotFound {
		t.Errorf("unknown block got %d", code)
	}
	h.answer = func(c call) (string, error) { return `{"deleted":1}`, nil }
	if code, body := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "3"}, asEditor, ``); code != http.StatusOK || body["ok"] != true {
		t.Errorf("got %d %v", code, body)
	}
	if code, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "x"}, asEditor, `{}`); code != http.StatusNotFound {
		t.Errorf("bad id got %d", code)
	}
}

// TestDeskDayPG runs deskDaySQL on a real database: a held area and its
// tables, a block, a booking with a sealed note, and the block route's refusal
// over a live claim.
func TestDeskDayPG(t *testing.T) {
	e := openPG(t)
	deskDayVenue(t, e)
	seed(t, e, `INSERT INTO tb_areas (name, code) VALUES ('Garden', 'garden')`)
	seed(t, e, `INSERT INTO tb_tables (label, area_id, min_seats, max_seats) SELECT 'G1', id, 1, 8 FROM tb_areas WHERE code = 'garden'`)
	e.settings = `{"timezone":"UTC"}`
	day := time.Now().UTC().Format("2006-01-02")
	seed(t, e, `INSERT INTO tb_enquiries (day, at_time, party, space_name, area_code, name, email, phone, notes, status)
		SELECT $1::date, '19:00', 30, 'Garden room', 'garden', 'Hidden Name', 'enquirer@example.com', '555 0100', 'secret ask', 'booked'`, day)
	seed(t, e, `INSERT INTO tb_area_holds (enquiry_id, day, area_id) SELECT e.id, e.day, a.id FROM tb_enquiries e, tb_areas a WHERE a.code = 'garden'`)
	code, body := adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2,"notes":"no nuts","staff_note":"corner"}`)
	if code != http.StatusOK {
		t.Fatalf("walk-in got %d %v", code, body)
	}
	code, body = adminGet(t, "/admin/desk", asEditor, map[string][]string{"date": {day}})
	if code != http.StatusOK {
		t.Fatalf("desk got %d %v", code, body)
	}
	raw, _ := json.Marshal(body)
	for _, leak := range []string{"enquirer@example.com", "555 0100", "secret ask", "Hidden Name", "diet_sealed", "manage_hash"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the answer leaks %q", leak)
		}
	}
	var out deskDay
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Held) != 1 || out.Held[0].SpaceName != "Garden room" || out.Held[0].Area != "Garden" {
		t.Errorf("held = %+v", out.Held)
	}
	svc := out.Services[0]
	if len(svc.List) != 1 || svc.List[0].Diet != "no nuts" || svc.List[0].StaffNote != "corner" || svc.List[0].Status != "seated" || svc.SpacesHeld != 1 {
		t.Fatalf("service = %+v", svc)
	}
	for _, r := range svc.Rows {
		if r.Label == "G1" && (!r.Held || r.Free) {
			t.Errorf("held garden table offered as free: %+v", r)
		}
	}
	// A block over the live claim is refused; over free time it is created and listed.
	tid := pgCount(t, e, `SELECT min(table_id) FROM tb_table_claims`)
	conflict := fmt.Sprintf(`{"table_ids":[%d],"date":"%s","from":"00:00","to":"23:45"}`, tid, day)
	if code, body = adminPost(t, "/admin/blocks", nil, asEditor, conflict); code != http.StatusConflict {
		t.Errorf("block over a booking got %d %v", code, body)
	}
	if n := pgCount(t, e, `SELECT count(*) FROM tb_table_blocks`); n != 0 {
		t.Errorf("%d blocks created over a claim", n)
	}
	free := pgCount(t, e, `SELECT min(id) FROM tb_tables WHERE id <> $1`, tid)
	if code, body = adminPost(t, "/admin/blocks", nil, asEditor, fmt.Sprintf(`{"table_ids":[%d,99999],"date":"%s","from":"00:00","to":"01:00"}`, free, day)); code != http.StatusBadRequest {
		t.Errorf("block with an unknown table got %d %v", code, body)
	}
	if code, body = adminPost(t, "/admin/blocks", nil, asEditor, fmt.Sprintf(`{"table_ids":[%d],"date":"%s","from":"00:00","to":"01:00","reason":"Repair"}`, free, day)); code != http.StatusOK {
		t.Fatalf("block got %d %v", code, body)
	}
	code, body = adminGet(t, "/admin/desk", asEditor, map[string][]string{"date": {day}})
	raw, _ = json.Marshal(body)
	if !strings.Contains(string(raw), `"reason":"Repair"`) {
		t.Errorf("the block is not listed: %s", raw)
	}
	id := pgCount(t, e, `SELECT min(id) FROM tb_table_blocks`)
	if code, _ = adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": fmt.Sprint(id)}, asEditor, `{}`); code != http.StatusOK {
		t.Errorf("delete got %d", code)
	}
	if n := pgCount(t, e, `SELECT count(*) FROM tb_table_blocks`); n != 0 {
		t.Errorf("%d blocks left", n)
	}
}
