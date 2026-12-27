package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk/guest"
)

// weekHost is the fake host of one week_times render: settings and one
// index answer. It counts every call and fails on an entity read.
type weekHost struct {
	calls  map[string]int
	dbArgs []any
}

// installWeek freezes the clock and serves the index with rows (a JSON array;
// "null" means the index is not ready; empty means the query fails).
func installWeek(t *testing.T, at time.Time, rows string) *weekHost {
	t.Helper()
	h := &weekHost{calls: map[string]int{}}
	oldHost, oldNow := callHost, now
	t.Cleanup(func() { callHost, now = oldHost, oldNow })
	now = func() time.Time { return at }
	callHost = func(fn string, args, out any) error {
		h.calls[fn]++
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(`{"time_zone":"Europe/London","date_format":"short"}`), out)
		case "db.query":
			h.dbArgs = args.(map[string]any)["args"].([]any)
			if rows == "" {
				return errors.New("db down")
			}
			return json.Unmarshal([]byte(`{"rows":[[`+rows+`]]}`), out)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return h
}

func weekCall(t *testing.T, args string) string {
	t.Helper()
	out, err := guest.Handle(guest.FuncExport("week_times"), []byte(args))
	if err != nil {
		t.Fatalf("week_times returned an error: %v", err)
	}
	return string(out)
}

func weekDecode(t *testing.T, raw string) weekOut {
	t.Helper()
	var out weekOut
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, raw)
	}
	return out
}

// wrow is one index row; start and base are UTC, occ the occurrence day.
type wrow map[string]any

func wev(id, name, start, base, occ string, more wrow) wrow {
	r := wrow{
		"id": id, "schema_slug": "calendar-event", "name": name, "slug": id, "url": "/events/" + id,
		"starts_at": start, "ends_at": start, "base_starts_at": base, "occ_day": occ,
	}
	for k, v := range r {
		if v == "" {
			delete(r, k)
		}
	}
	for k, v := range more {
		r[k] = v
	}
	return r
}

func rowsJSON(t *testing.T, rows ...wrow) string {
	t.Helper()
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// weekFixture is a weekly Sunday 9:00 and 11:00, a changed date, a moved date and an extra date,
// all in Europe/London around the 2027-03-28 clock change. The skipped date is simply not in the index.
func weekFixture(t *testing.T) string {
	return rowsJSON(t,
		wev("quiz", "Quiz night", "2027-03-25T19:30:00Z", "2027-03-18T19:00:00Z", "2027-03-25", nil),
		wev("concert", "Concert", "2027-03-26T10:00:00Z", "2027-03-18T10:00:00Z", "2027-03-25", nil),
		wev("am", "Morning session", "2027-03-28T08:00:00Z", "2027-03-21T09:00:00Z", "2027-03-28", wrow{"tags": []string{"PT", "EN", "FR"}}),
		wev("late", "Late session", "2027-03-28T10:00:00Z", "2027-03-21T11:00:00Z", "2027-03-28", nil),
		wev("extra", "Open morning", "2027-03-30T09:00:00Z", "2027-03-02T10:00:00Z", "2027-03-30", nil),
	)
}

var weekNow = time.Date(2027, 3, 24, 8, 0, 0, 0, time.UTC)

func TestWeekTimesSevenDaysGolden(t *testing.T) {
	installWeek(t, weekNow, weekFixture(t))
	got := weekCall(t, `["This week","services",7,"","",""]`)
	want := `{"heading":"This week","days":[` +
		`{"label":"Thu 25 Mar","rows":[{"time":"19:30","title":"Quiz night","url":"/events/quiz","changed":true}]},` +
		`{"label":"Fri 26 Mar","rows":[{"time":"10:00","title":"Concert","url":"/events/concert","changed":true}]},` +
		`{"label":"Sun 28 Mar","rows":[{"time":"9:00","title":"Morning session","url":"/events/am","badges":["PT","EN"]},` +
		`{"time":"11:00","title":"Late session","url":"/events/late"}]},` +
		`{"label":"Tue 30 Mar","rows":[{"time":"10:00","title":"Open morning","url":"/events/extra"}]}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestWeekTimesTwentyEightDays(t *testing.T) {
	more := rowsJSON(t,
		wev("quiz", "Quiz night", "2027-03-25T19:30:00Z", "2027-03-18T19:00:00Z", "2027-03-25", nil),
		wev("am", "Morning session", "2027-03-28T08:00:00Z", "2027-03-21T09:00:00Z", "2027-03-28", nil),
		wev("am2", "Morning session", "2027-04-04T08:00:00Z", "2027-03-21T09:00:00Z", "2027-04-04", nil),
		wev("am3", "Morning session", "2027-04-11T08:00:00Z", "2027-03-21T09:00:00Z", "2027-04-11", nil),
		wev("am4", "Morning session", "2027-04-18T08:00:00Z", "2027-03-21T09:00:00Z", "2027-04-18", nil),
	)
	installWeek(t, weekNow, more)
	raw := weekCall(t, `["Times","services",28,"","",""]`)
	out := weekDecode(t, raw)
	var labels []string
	for _, d := range out.Days {
		labels = append(labels, d.Label)
		if len(d.Rows) != 1 {
			t.Errorf("%s: rows = %d", d.Label, len(d.Rows))
		}
	}
	if want := []string{"Thu 25 Mar", "Sun 28 Mar", "Sun 4 Apr", "Sun 11 Apr", "Sun 18 Apr"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("labels = %v", labels)
	}
	if out.More != nil {
		t.Errorf("more = %+v", out.More)
	}
	// the window reaches 28 days from the site's midnight
	h := installWeek(t, weekNow, more)
	weekCall(t, `["Times","services",28,"","",""]`)
	if h.dbArgs[0] != "2027-03-24T00:00:00Z" || h.dbArgs[1] != "2027-04-20T23:00:00Z" {
		t.Errorf("window = %v .. %v", h.dbArgs[0], h.dbArgs[1])
	}
}

func TestWeekTimesDaylightSavingReadsTheSameClock(t *testing.T) {
	rows := rowsJSON(t,
		wev("a", "Morning session", "2027-03-21T09:00:00Z", "2027-03-21T09:00:00Z", "2027-03-21", nil),
		wev("b", "Morning session", "2027-03-28T08:00:00Z", "2027-03-21T09:00:00Z", "2027-03-28", nil),
	)
	installWeek(t, time.Date(2027, 3, 19, 8, 0, 0, 0, time.UTC), rows)
	out := weekDecode(t, weekCall(t, `["","services",14,"","",""]`))
	if len(out.Days) != 2 || out.Days[0].Rows[0].Time != "9:00" || out.Days[1].Rows[0].Time != "9:00" {
		t.Fatalf("days = %+v", out.Days)
	}
	if out.Days[0].Rows[0].Changed || out.Days[1].Rows[0].Changed {
		t.Errorf("a clock change is not a changed time: %+v", out.Days)
	}
}

func TestWeekTimesStatus(t *testing.T) {
	rows := rowsJSON(t,
		wev("a", "Cancelled one", "2027-03-25T10:00:00Z", "", "", wrow{"event_status": "cancelled"}),
		wev("b", "Postponed one", "2027-03-25T11:00:00Z", "", "", wrow{"event_status": "postponed"}),
		wev("c", "Going ahead", "2027-03-25T12:00:00Z", "", "", wrow{"event_status": "scheduled"}),
	)
	installWeek(t, weekNow, rows)
	raw := weekCall(t, `["","services",7,"","",""]`)
	r := weekDecode(t, raw).Days[0].Rows
	if r[0].Status != "Cancelled" || r[1].Status != "Postponed" || r[2].Status != "" {
		t.Errorf("rows = %+v", r)
	}
	if strings.Count(raw, `"status"`) != 2 {
		t.Errorf("status keys in %s", raw)
	}
}

func TestWeekTimesBadgesAndVenues(t *testing.T) {
	one := rowsJSON(t,
		wev("a", "A", "2027-03-25T10:00:00Z", "", "", wrow{"venue_name": "Main", "tags": []string{" PT ", "", "EN", "FR"}}),
		wev("b", "B", "2027-03-25T11:00:00Z", "", "", wrow{"venue_name": " main "}),
	)
	installWeek(t, weekNow, one)
	raw := weekCall(t, `["","services",7,"","",""]`)
	if strings.Contains(raw, `"venue"`) {
		t.Errorf("one venue shows no badge: %s", raw)
	}
	if r := weekDecode(t, raw).Days[0].Rows[0]; !reflect.DeepEqual(r.Badges, []string{"PT", "EN"}) {
		t.Errorf("badges = %v", r.Badges)
	}
	two := rowsJSON(t,
		wev("a", "A", "2027-03-25T10:00:00Z", "", "", wrow{"venue_name": "Main"}),
		wev("b", "B", "2027-03-25T11:00:00Z", "", "", wrow{"venue_name": "Hall"}),
		wev("c", "C", "2027-03-25T12:00:00Z", "", "", nil),
	)
	installWeek(t, weekNow, two)
	r := weekDecode(t, weekCall(t, `["","services",7,"","",""]`)).Days[0].Rows
	if r[0].Venue != "Main" || r[1].Venue != "Hall" || r[2].Venue != "" {
		t.Errorf("rows = %+v", r)
	}
}

func TestWeekTimesFiltersReachTheQuery(t *testing.T) {
	for _, c := range []struct{ args, category, venue string }{
		{`["x","Main",7,"Hall","",""]`, "Main", "Hall"},
		{`[]`, "services", ""},
		{`["x","",7]`, "", ""},
		{`[null,null,null,null,null,null]`, "services", ""},
	} {
		h := installWeek(t, weekNow, "[]")
		weekCall(t, c.args)
		if h.dbArgs[3] != c.category || h.dbArgs[4] != c.venue || h.dbArgs[11] != true {
			t.Errorf("%s: category %q venue %q startsAfter %v", c.args, h.dbArgs[3], h.dbArgs[4], h.dbArgs[11])
		}
	}
}

func TestWeekTimesOneQueryNoEntityReads(t *testing.T) {
	h := installWeek(t, weekNow, weekFixture(t))
	weekCall(t, `["","services",7,"","",""]`)
	if !reflect.DeepEqual(h.calls, map[string]int{"db.query": 1, "settings.get": 1}) {
		t.Errorf("host calls = %v", h.calls)
	}
}

func TestWeekTimesTodayRows(t *testing.T) {
	rows := rowsJSON(t,
		wev("past", "Earlier", "2027-03-24T07:00:00Z", "", "", nil),
		wev("later", "Later", "2027-03-24T17:00:00Z", "", "", nil),
		wev("allday", "Fair", "2027-03-24T00:00:00Z", "", "", wrow{"all_day": true, "ends_at": "2027-03-25T00:00:00Z"}),
	)
	installWeek(t, weekNow, rows)
	r := weekDecode(t, weekCall(t, `["","services",7,"","",""]`)).Days[0].Rows
	if len(r) != 2 || r[0].Title != "Fair" || r[0].Time != "All day" || r[1].Title != "Later" || r[1].Time != "17:00" {
		t.Errorf("rows = %+v", r)
	}
}

func manyRows(t *testing.T, n int, title string) string {
	rows := make([]wrow, n)
	for i := range rows {
		day := time.Date(2027, 3, 25, 10, 0, 0, 0, time.UTC).AddDate(0, 0, i%27)
		rows[i] = wev(fmt.Sprint("e", i), fmt.Sprintf("%s %d", title, i), day.Format(time.RFC3339), "", "", nil)
	}
	return rowsJSON(t, rows...)
}

func TestWeekTimesRowCap(t *testing.T) {
	// 70 rows on one Thursday-to-Wednesday week
	rows := make([]wrow, 70)
	for i := range rows {
		rows[i] = wev(fmt.Sprint("e", i), fmt.Sprintf("Session %02d", i), time.Date(2027, 3, 25, 9, i%50, 0, 0, time.UTC).Format(time.RFC3339), "", "", nil)
	}
	js := rowsJSON(t, rows...)
	count := func(o weekOut) (n int) {
		for _, d := range o.Days {
			n += len(d.Rows)
		}
		return
	}
	for _, c := range []struct {
		args string
		rows int
		more bool
	}{
		{`["","services",7,"","/times",""]`, 60, true},
		{`["","services",28,"","",""]`, 70, false},
		{`["","services",7,"","",""]`, 60, false},
		{`["","services",28,"","/times","All times"]`, 60, true},
	} {
		installWeek(t, weekNow, js)
		o := weekDecode(t, weekCall(t, c.args))
		if count(o) != c.rows || (o.More != nil) != c.more {
			t.Errorf("%s: rows %d more %+v", c.args, count(o), o.More)
		}
		if c.more && o.More.URL != "/times" {
			t.Errorf("more = %+v", o.More)
		}
	}
	installWeek(t, weekNow, js)
	if o := weekDecode(t, weekCall(t, `["","services",7,"","/times",""]`)); o.More.Label != "More" {
		t.Errorf("label = %q", o.More.Label)
	}
}

func TestWeekTimesSizeGuardDropsWholeDays(t *testing.T) {
	installWeek(t, weekNow, manyRows(t, 500, strings.Repeat("long title ", 20)))
	raw := weekCall(t, `["","services",28,"","",""]`)
	if len(raw) == 0 || len(raw) > 64<<10 {
		t.Fatalf("output is %d bytes", len(raw))
	}
	out := weekDecode(t, raw)
	// the days kept are the first days, and each keeps all of its rows
	for i, d := range out.Days {
		want := 500 / 27
		if i < 500%27 {
			want++
		}
		if len(d.Rows) != want {
			t.Errorf("day %d has %d rows, want %d", i, len(d.Rows), want)
		}
	}
}

func TestWeekTimesFailsOpen(t *testing.T) {
	installWeek(t, weekNow, "null")
	if got := weekCall(t, `["x"]`); got != "" {
		t.Errorf("index not ready: %q", got)
	}
	installWeek(t, weekNow, "")
	if out, err := guest.Handle(guest.FuncExport("week_times"), []byte(`["x"]`)); err == nil || len(out) != 0 {
		t.Errorf("db error: out %q err %v", out, err)
	}
	installWeek(t, weekNow, "[]")
	if got := weekCall(t, `["x"]`); got != "" {
		t.Errorf("no rows: %q", got)
	}

	one := rowsJSON(t, wev("a", "A", "2027-03-25T10:00:00Z", "", "", nil))
	for _, c := range []struct {
		args    string
		heading string
		days    int
		more    bool
	}{
		{`["x","",3]`, "x", 7, false},
		{`[null]`, "This week", 7, false},
		{`[""]`, "", 7, false},
		{`["x","",14]`, "x", 14, false},
		{`["x","","28"]`, "x", 28, false},
		{`["x","",7.5]`, "x", 7, false},
		{`["x","",{"a":1}]`, "x", 7, false},
		{`["x","",7,"","javascript:x",""]`, "x", 7, false},
		{`["x","",7,"","//evil.example",""]`, "x", 7, false},
	} {
		h := installWeek(t, weekNow, one)
		o := weekDecode(t, weekCall(t, c.args))
		if o.Heading != c.heading || o.More != nil {
			t.Errorf("%s: heading %q more %+v", c.args, o.Heading, o.More)
		}
		from, _ := time.Parse(time.RFC3339, h.dbArgs[0].(string))
		to, _ := time.Parse(time.RFC3339, h.dbArgs[1].(string))
		if d := int(to.Sub(from).Round(24*time.Hour) / (24 * time.Hour)); d != c.days {
			t.Errorf("%s: days = %d, want %d", c.args, d, c.days)
		}
	}
}

func TestWeekTimesSkipsOtherSchemas(t *testing.T) {
	rows := rowsJSON(t,
		wev("a", "Event", "2027-03-25T10:00:00Z", "", "", nil),
		wev("b", "A page", "2027-03-25T11:00:00Z", "", "", wrow{"schema_slug": "page"}),
	)
	installWeek(t, weekNow, rows)
	r := weekDecode(t, weekCall(t, `["","services",7,"","",""]`)).Days[0].Rows
	if len(r) != 1 || r[0].Title != "Event" {
		t.Errorf("rows = %+v", r)
	}
}

func TestWeekClockText(t *testing.T) {
	at := time.Date(2027, 3, 24, 17, 30, 0, 0, time.UTC)
	for format, want := range map[string]string{"short": "17:30", "iso": "17:30", "us": "5:30 pm"} {
		if got := clockText(at, format); got != want {
			t.Errorf("%s: %q, want %q", format, got, want)
		}
	}
	if got := clockText(time.Date(2027, 3, 24, 9, 0, 0, 0, time.UTC), "us"); got != "9:00 am" {
		t.Errorf("us morning = %q", got)
	}
}

// nineADay is 9 times on each of 7 days from weekNow's day.
func nineADay(t *testing.T) string {
	rows := make([]wrow, 0, 63)
	for d := 0; d < 7; d++ {
		for k := 0; k < 9; k++ {
			at := time.Date(2027, 3, 25+d, 8+k, 0, 0, 0, time.UTC)
			rows = append(rows, wev(fmt.Sprint("e", d, k), fmt.Sprint("Session ", d, k), at.Format(time.RFC3339), "", "", nil))
		}
	}
	return rowsJSON(t, rows...)
}

func TestWeekTimesCapNeverCutsADay(t *testing.T) {
	for _, c := range []struct {
		name, args, rows string
		days, perDay     int
		more             bool
	}{
		{"cap, no link", `["","services",7,"","",""]`, nineADay(t), 6, 9, false},
		{"cap, link", `["","services",7,"","/times",""]`, nineADay(t), 6, 9, true},
		{"query limit", `["","services",28,"","",""]`, manyRows(t, 500, "Show"), 26, 0, false},
		{"query limit, link", `["","services",28,"","/times",""]`, manyRows(t, 500, "Show"), 2, 0, true},
	} {
		installWeek(t, weekNow, c.rows)
		o := weekDecode(t, weekCall(t, c.args))
		if len(o.Days) != c.days || (o.More != nil) != c.more {
			t.Errorf("%s: %d days, more %+v", c.name, len(o.Days), o.More)
		}
		for i, d := range o.Days {
			if c.perDay > 0 && len(d.Rows) != c.perDay {
				t.Errorf("%s: day %d has %d rows, want %d", c.name, i, len(d.Rows), c.perDay)
			}
		}
	}
}

func TestWeekTimesLinkURLRejectsBackslash(t *testing.T) {
	for _, c := range []struct {
		url  string
		more bool
	}{
		{"/times", true},
		{`/\evil.example/times`, false},
		{`/a\b`, false},
		{`https://a.example/\b`, false},
	} {
		installWeek(t, weekNow, nineADay(t))
		args, _ := json.Marshal([]any{"", "services", 7, "", c.url, ""})
		if o := weekDecode(t, weekCall(t, string(args))); (o.More != nil) != c.more {
			t.Errorf("%q: more %+v", c.url, o.More)
		}
	}
}

// A plugin template has no fromJSON, so it reads the list one value at a time
// from the JSON the list call gave. Parts read nothing from the host.
func TestWeekTimesParts(t *testing.T) {
	h := installWeek(t, weekNow, weekFixture(t))
	list := weekCall(t, `["This week","services",7,"","","All times"]`)
	arg, _ := json.Marshal(list)
	for _, c := range []struct{ rest, want string }{
		{`"days"`, "xxxx"}, {`"heading"`, "This week"}, {`"more_url"`, ""},
		{`"label",2`, "Sun 28 Mar"}, {`"rows",2`, "xx"}, {`"rows",9`, ""},
		{`"time",2,0`, "9:00"}, {`"title",2,1`, "Late session"}, {`"url",2,1`, "/events/late"},
		{`"changed",0,0`, "x"}, {`"changed",2,0`, ""},
		{`"badge",2,0,1`, "EN"}, {`"badge",2,0,2`, ""}, {`"nope"`, ""}, {`"title",2,-1`, ""},
	} {
		if got := weekCall(t, "["+string(arg)+","+c.rest+"]"); got != c.want {
			t.Errorf("%s = %q, want %q", c.rest, got, c.want)
		}
	}
	if !reflect.DeepEqual(h.calls, map[string]int{"db.query": 1, "settings.get": 1}) {
		t.Errorf("host calls = %v, want the one list read only", h.calls)
	}
}

func TestWeekTimesPartsRejectBadLists(t *testing.T) {
	h := installWeek(t, weekNow, weekFixture(t))
	big, _ := json.Marshal(`{"days":[],"heading":"` + strings.Repeat("a", weekMaxBytes) + `"}`)
	for name, list := range map[string]string{
		"truncated":  `"{\"days\":[{\"label\":"`,
		"oversized":  string(big),
		"not a list": `"{\"days\":7}"`,
	} {
		if got := weekCall(t, "["+list+`,"days"]`); got != "" {
			t.Errorf("%s: days = %q, want empty", name, got)
		}
		if got := weekCall(t, "["+list+`,"heading"]`); got != "" {
			t.Errorf("%s: heading = %q, want empty", name, got)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad list reached the host: %v", h.calls)
	}
}
