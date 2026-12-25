package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// adminHost fakes the host for the admin routes.
type adminHost struct {
	settings string
	sessions string // jsonb cell of the sessions query
	names    string
	empty    bool // the index is empty
	dbErr    error
	calls    []string
}

func (h *adminHost) install(t *testing.T) {
	t.Helper()
	callHost = func(fn string, args, out any) error {
		h.calls = append(h.calls, fn)
		a, _ := args.(map[string]any)
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(h.settings), out)
		case "entities.list":
			return json.Unmarshal([]byte(`{"items":[],"next_cursor":""}`), out)
		case "db.exec":
			return h.dbErr
		case "db.query":
			if h.dbErr != nil {
				return h.dbErr
			}
			q := a["sql"].(string)
			cell := "{}"
			switch {
			case strings.Contains(q, "NOT EXISTS"):
				cell = fmt.Sprint(h.empty)
			case strings.Contains(q, "LIMIT 2001"):
				cell = h.sessions
			case strings.Contains(q, "jsonb_object_agg(entry_id, name)"):
				cell = h.names
			}
			return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func get(path string, u *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Path: path, Pattern: path, User: u}
}

var editor = &sdk.HTTPUser{ID: "u1", Role: "editor"}

const twoSessions = `[
 {"entry_id":"s1","title":"Keynote","url":"/s/1","day":"2026-06-03","start_min":570,"end_min":630,"room":"main HALL","track":"","kind":"session","speaker_ids":["p1"]},
 {"entry_id":"s2","title":"Workshop","url":"/s/2","day":"2026-06-03","start_min":600,"end_min":660,"room":"Attic","track":"","kind":"session","speaker_ids":["p1"]},
 {"entry_id":"s3","title":"Later","url":"/s/3","day":"2026-06-04","start_min":600,"end_min":660,"room":"Room 1","track":"","kind":"session","speaker_ids":[]},
 {"entry_id":"s4","title":"Undated","url":"/s/4","day":null,"start_min":null,"end_min":null,"room":"","track":"","kind":"session","speaker_ids":[]}
]`

func call(t *testing.T, req sdk.HTTPRequest) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(req)
	if err != nil {
		t.Fatalf("serve returned an error: %v", err)
	}
	return res
}

func overviewOf(t *testing.T, res sdk.HTTPResponse) overview {
	t.Helper()
	if res.Status != 200 || !strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		t.Fatalf("status %d, headers %v, body %s", res.Status, res.Headers, res.Body)
	}
	var o overview
	if err := json.Unmarshal([]byte(res.Body), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestOverviewGroupsByDayAndRoom(t *testing.T) {
	h := &adminHost{settings: `{"time_zone":"Europe/Berlin","rooms":["Main hall","Room 1","Studio"]}`, sessions: twoSessions, names: `{"p1":"Priya Sood"}`}
	h.install(t)
	o := overviewOf(t, call(t, get("/admin/overview", editor)))
	if o.Role != "editor" || o.TimeZone != "Europe/Berlin" || o.TZWarning {
		t.Errorf("header = %+v", o)
	}
	if len(o.Days) != 2 || o.Days[0].Day != "2026-06-03" || o.Days[0].Count != 2 || o.Days[0].Label != "Wed 3 Jun" {
		t.Errorf("days = %+v", o.Days)
	}
	want := []roomInfo{{"Main hall", true}, {"Room 1", true}, {"Studio", true}, {"Attic", false}}
	if fmt.Sprint(o.Rooms) != fmt.Sprint(want) {
		t.Errorf("rooms = %+v, want %+v", o.Rooms, want)
	}
	if len(o.Sessions) != 4 || o.Sessions[0].Room != "Main hall" || o.Sessions[0].Start != "09:30" || o.Sessions[0].Speakers[0] != "Priya Sood" {
		t.Errorf("sessions = %+v", o.Sessions)
	}
	if o.Unscheduled != 1 || o.Capped {
		t.Errorf("unscheduled = %d, capped = %v", o.Unscheduled, o.Capped)
	}
	if len(o.Clashes) != 1 || o.Clashes[0].Kind != "speaker" || o.Clashes[0].Speaker != "Priya Sood" {
		t.Errorf("clashes = %+v", o.Clashes)
	}
	if strings.Contains(strings.Join(h.calls, ","), "entities.list") {
		t.Error("a filled index triggered a reconcile")
	}
}

func TestOverviewTimeZoneWarning(t *testing.T) {
	for _, c := range []struct {
		name, settings, sessions string
		want                     bool
	}{
		{"UTC with sessions", `{}`, twoSessions, true},
		{"UTC without sessions", `{}`, `[]`, false},
		{"Berlin with sessions", `{"time_zone":"Europe/Berlin"}`, twoSessions, false},
	} {
		(&adminHost{settings: c.settings, sessions: c.sessions}).install(t)
		if o := overviewOf(t, call(t, get("/admin/overview", editor))); o.TZWarning != c.want {
			t.Errorf("%s: tz_warning = %v", c.name, o.TZWarning)
		}
	}
}

func TestOverviewCapped(t *testing.T) {
	var rows []string
	for i := 0; i < 2001; i++ {
		rows = append(rows, fmt.Sprintf(`{"entry_id":"s%d","title":"T","day":null,"start_min":null,"end_min":null,"room":"","kind":"session","speaker_ids":[]}`, i))
	}
	(&adminHost{settings: `{}`, sessions: "[" + strings.Join(rows, ",") + "]"}).install(t)
	o := overviewOf(t, call(t, get("/admin/overview", editor)))
	if !o.Capped || len(o.Sessions) != 2000 {
		t.Errorf("capped = %v, sessions = %d", o.Capped, len(o.Sessions))
	}
}

func TestAdminRoutesNeedAUser(t *testing.T) {
	(&adminHost{settings: `{}`, sessions: `[]`}).install(t)
	for _, p := range []string{"/admin/overview", "/admin/clashes"} {
		if res := call(t, get(p, nil)); res.Status != 403 {
			t.Errorf("%s without user: status %d", p, res.Status)
		}
	}
}

func TestOverviewFillsAnEmptyIndexOnce(t *testing.T) {
	h := &adminHost{settings: `{}`, sessions: `[]`, empty: true}
	h.install(t)
	overviewOf(t, call(t, get("/admin/overview", editor)))
	n := 0
	for _, c := range h.calls {
		if c == "entities.list" {
			n++
		}
	}
	if n != 2 { // one listing per type
		t.Errorf("entities.list calls = %d, want 2", n)
	}
}

func TestOverviewDBErrorHidesHostText(t *testing.T) {
	h := &adminHost{settings: `{"rooms":["Hall"]}`, dbErr: errors.New("pq: secret relation detail")}
	h.install(t)
	for _, p := range []string{"/admin/overview", "/admin/clashes"} {
		res := call(t, get(p, editor))
		if res.Status != 200 || strings.Contains(res.Body, "secret") || !strings.Contains(res.Body, indexUnreadable) {
			t.Errorf("%s: status %d body %s", p, res.Status, res.Body)
		}
	}
	o := overviewOf(t, call(t, get("/admin/overview", editor)))
	if o.Error == "" || len(o.Sessions) != 0 || len(o.Rooms) != 1 {
		t.Errorf("overview = %+v", o)
	}
}

func TestClashesRoute(t *testing.T) {
	(&adminHost{settings: `{}`, sessions: twoSessions, names: `{"p1":"Priya Sood"}`}).install(t)
	res := call(t, get("/admin/clashes", editor))
	var out struct {
		Clashes []clash `json:"clashes"`
	}
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil || len(out.Clashes) != 1 {
		t.Errorf("body %s, err %v", res.Body, err)
	}
	(&adminHost{settings: `{}`, sessions: `[]`}).install(t)
	if res := call(t, get("/admin/clashes", editor)); !strings.Contains(res.Body, `"clashes":[]`) {
		t.Errorf("empty body = %s", res.Body)
	}
}

func TestOtherRoutesAnswer404(t *testing.T) {
	(&adminHost{settings: `{}`, sessions: `[]`}).install(t)
	for _, r := range []sdk.HTTPRequest{
		{Method: "GET", Path: "/cfp", Pattern: "/cfp"},
		{Method: "GET", Path: "/mine.ics", Pattern: "/mine.ics"},
		{Method: "POST", Path: "/cfp/answer", Pattern: "/cfp/answer"},
		{Method: "POST", Path: "/admin/decision", Pattern: "/admin/decision", User: editor},
		{Method: "GET", Path: "/admin/drafts", Pattern: "/admin/drafts", User: editor},
		{Method: "POST", Path: "/admin/overview", Pattern: "/admin/overview", User: editor},
	} {
		if res := call(t, r); res.Status != http.StatusNotFound || res.Body != "not found" {
			t.Errorf("%s %s: status %d body %q", r.Method, r.Path, res.Status, res.Body)
		}
	}
}

func TestHeadWorks(t *testing.T) {
	(&adminHost{settings: `{}`, sessions: `[]`}).install(t)
	req := get("/admin/overview", editor)
	req.Method = "HEAD"
	if res := call(t, req); res.Status != 200 {
		t.Errorf("HEAD status = %d", res.Status)
	}
}
