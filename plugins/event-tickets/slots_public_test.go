package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// slotsHost fakes the host for GET /slots/{entry}.
type slotsHost struct {
	entity    string
	scheduled bool
	tz        string
	days      string // the jsonb cell of the days statement
	times     string // the jsonb cell of the times statement
	dbErr     error
	calls     []call
}

func (h *slotsHost) install(t *testing.T) {
	t.Helper()
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls = append(h.calls, call{fn, sql, ar})
		rows := func(cell string) error { return jsonInto(`{"rows":[[`+cell+`]]}`, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{}`, out)
		case fn == sdk.FnEntitiesGet:
			if h.entity == "" {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			return jsonInto(h.entity, out)
		case h.dbErr != nil:
			return h.dbErr
		case strings.HasPrefix(sql, "SELECT to_jsonb(EXISTS"):
			return rows(jsonText(h.scheduled))
		case strings.HasPrefix(sql, "SELECT to_jsonb(coalesce((SELECT time_zone"):
			return rows(jsonText(h.tz))
		case strings.Contains(sql, "jsonb_build_object('date'"):
			return rows(h.days)
		case strings.Contains(sql, "to_jsonb(t)"):
			return rows(h.times)
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
}

func (h *slotsHost) sql(marker string) *call {
	for i, c := range h.calls {
		if strings.Contains(c.sql, marker) {
			return &h.calls[i]
		}
	}
	return nil
}

func tourEntity(attrs string) string {
	return `{"id":"p1","schema_slug":"page","name":"Walk","status":"published","url":"https://example.org/walk","attributes":` + attrs + `}`
}

const slotDaysRows = `[{"date":"2027-04-09","places_left":0,"capacity":20},{"date":"2027-04-10","places_left":3,"capacity":20},{"date":"2027-04-11","places_left":15,"capacity":20}]`
const slotTimeRows = `[{"id":812,"starts_at":"2027-04-10T17:00:00+00:00","minutes":120,"places_left":3,"whole_ok":false,"min_party":1,"max_party":14,"types":[3,4],"notice_hours":2},
{"id":813,"starts_at":"2027-04-10T19:30:00+00:00","minutes":120,"places_left":0,"whole_ok":false,"min_party":1,"max_party":10,"types":null,"notice_hours":0}]`

func newSlotsHost(t *testing.T) *slotsHost {
	h := &slotsHost{entity: tourEntity(`{"meeting_point":{"name":"Lighthouse steps","address":"Quay Street 4"}}`), scheduled: true,
		tz: "Europe/Lisbon", days: slotDaysRows, times: slotTimeRows}
	h.install(t)
	fixedNow(t, time.Date(2027, 4, 1, 9, 0, 0, 0, time.UTC))
	return h
}

func slotsGet(t *testing.T, entry string, q map[string]string) sdk.HTTPResponse {
	t.Helper()
	query := map[string][]string{}
	for k, v := range q {
		query[k] = []string{v}
	}
	return publicGet(t, "/slots/{entry}", map[string]string{"entry": entry}, query)
}

func TestSlotsRefusals(t *testing.T) {
	cases := []struct {
		name  string
		setup func(h *slotsHost)
		entry string
		q     map[string]string
		code  int
	}{
		{"bad id", func(h *slotsHost) {}, "no way", nil, 404},
		{"not found", func(h *slotsHost) { h.entity = "" }, "p1", nil, 404},
		{"not scheduled", func(h *slotsHost) { h.scheduled = false }, "p1", nil, 404},
		{"a draft", func(h *slotsHost) { h.entity = strings.Replace(h.entity, "published", "draft", 1) }, "p1", nil, 404},
		{"database error", func(h *slotsHost) { h.dbErr = errors.New("pq: secret detail") }, "p1", nil, 503},
		{"from after to", func(h *slotsHost) {}, "p1", map[string]string{"from": "2027-05-01", "to": "2027-04-01"}, 400},
		{"empty span", func(h *slotsHost) {}, "p1", map[string]string{"from": "2027-05-01", "to": "2027-05-01"}, 400},
		{"63 days", func(h *slotsHost) {}, "p1", map[string]string{"from": "2027-04-01", "to": "2027-06-03"}, 400},
		{"month 13", func(h *slotsHost) {}, "p1", map[string]string{"from": "2027-13-01"}, 400},
		{"garbage", func(h *slotsHost) {}, "p1", map[string]string{"to": "tomorrow"}, 400},
		{"short date", func(h *slotsHost) {}, "p1", map[string]string{"from": "2027-4-1"}, 400},
		{"garbage day", func(h *slotsHost) {}, "p1", map[string]string{"day": "x"}, 400},
	}
	for _, c := range cases {
		h := newSlotsHost(t)
		c.setup(h)
		r := slotsGet(t, c.entry, c.q)
		if r.Status != c.code {
			t.Errorf("%s: status %d, want %d (%s)", c.name, r.Status, c.code, r.Body)
		}
		if r.Headers["Cache-Control"] != "no-store" {
			t.Errorf("%s: error cache = %q", c.name, r.Headers["Cache-Control"])
		}
		if strings.Contains(r.Body, "secret") {
			t.Errorf("%s: host text leaked: %s", c.name, r.Body)
		}
	}
	newSlotsHost(t)
	if r := slotsGet(t, "p1", map[string]string{"from": "2027-04-01", "to": "2027-06-02"}); r.Status != 200 {
		t.Errorf("62 days = %d %s", r.Status, r.Body)
	}
}

func TestSlotsReply(t *testing.T) {
	h := newSlotsHost(t)
	r := slotsGet(t, "p1", map[string]string{"from": "2027-04-01", "to": "2027-05-01"})
	if r.Status != 200 || r.Headers["Cache-Control"] != "public, max-age=30" {
		t.Fatalf("%d %v %s", r.Status, r.Headers, r.Body)
	}
	var b struct {
		Zone, City, From, To, Day string
		Days                      []map[string]any
		Times                     []map[string]any
		Meet                      map[string]any `json:"meeting_point"`
	}
	if err := json.Unmarshal([]byte(r.Body), &b); err != nil {
		t.Fatal(err)
	}
	if b.Zone != "Europe/Lisbon" || b.City != "Lisbon" || b.From != "2027-04-01" || b.To != "2027-05-01" {
		t.Errorf("head = %+v", b)
	}
	// the first day with places is selected: the full 9th is skipped
	if b.Day != "2027-04-10" || len(b.Days) != 3 || len(b.Times) != 2 {
		t.Fatalf("day %q days %d times %d", b.Day, len(b.Days), len(b.Times))
	}
	for i, want := range []string{"full", "few", "open"} {
		d := b.Days[i]
		if len(d) != 3 || d["status"] != want {
			t.Errorf("day %d = %v", i, d)
		}
	}
	wantKeys := "id,minutes,min_party,max_party,notice_hours,places_left,starts_at,status,time,types,whole_ok"
	var keys []string
	for k := range b.Times[0] {
		keys = append(keys, k)
	}
	if len(keys) != strings.Count(wantKeys, ",")+1 {
		t.Errorf("time keys = %v", keys)
	}
	for _, k := range keys {
		if !strings.Contains(","+wantKeys+",", ","+k+",") {
			t.Errorf("unexpected time key %q", k)
		}
	}
	tm := b.Times[0]
	if tm["time"] != "18:00" || tm["starts_at"] != "2027-04-10T18:00:00+01:00" || tm["status"] != "open" || tm["minutes"] != 120.0 {
		t.Errorf("time = %v", tm)
	}
	if b.Times[1]["status"] != "full" || b.Times[1]["types"] != nil {
		t.Errorf("full time = %v", b.Times[1])
	}
	if b.Meet["name"] != "Lighthouse steps" || !strings.HasPrefix(b.Meet["map_url"].(string), "https://") {
		t.Errorf("meeting point = %v", b.Meet)
	}
	for _, k := range keys {
		for _, banned := range []string{"name", "email", "order", "code"} {
			if strings.Contains(k, banned) {
				t.Errorf("key %q names %q", k, banned)
			}
		}
	}
	for _, c := range h.calls {
		for _, w := range []string{"orders", "attendees"} {
			if strings.Contains(c.sql, w) {
				t.Errorf("statement reads %s: %s", w, c.sql)
			}
		}
	}
}

func TestSlotsDaySelection(t *testing.T) {
	h := newSlotsHost(t)
	slotsGet(t, "p1", map[string]string{"from": "2027-04-01", "to": "2027-05-01", "day": "2027-04-11"})
	if c := h.sql("to_jsonb(t)"); c == nil || jsonText(c.args[1:3]) != `["2027-04-10T23:00:00Z","2027-04-11T23:00:00Z"]` {
		t.Errorf("times bounds = %+v", c)
	}
	// a day outside the span is ignored: the first day with places is used
	h = newSlotsHost(t)
	r := slotsGet(t, "p1", map[string]string{"from": "2027-04-01", "to": "2027-05-01", "day": "2027-06-01"})
	if !strings.Contains(r.Body, `"day":"2027-04-10"`) {
		t.Errorf("body = %s", r.Body)
	}
	// no day with places: no times statement
	h = newSlotsHost(t)
	h.days = `[{"date":"2027-04-09","places_left":0,"capacity":20}]`
	r = slotsGet(t, "p1", nil)
	if !strings.Contains(r.Body, `"day":""`) || !strings.Contains(r.Body, `"times":[]`) || h.sql("to_jsonb(t)") != nil {
		t.Errorf("body = %s", r.Body)
	}
}

func TestSlotsZoneFallback(t *testing.T) {
	for _, c := range []struct{ name, tz, attrs, want string }{
		{"schedule first", "Europe/Lisbon", `{"time_zone":"Asia/Tokyo"}`, "Europe/Lisbon"},
		{"entry attribute", "", `{"time_zone":"Asia/Tokyo"}`, "Asia/Tokyo"},
		{"UTC", "", `{}`, "UTC"},
		{"bad schedule zone", "Mars/Base", `{"time_zone":"Asia/Tokyo"}`, "Asia/Tokyo"},
	} {
		h := newSlotsHost(t)
		h.tz, h.entity = c.tz, tourEntity(c.attrs)
		r := slotsGet(t, "p1", nil)
		if !strings.Contains(r.Body, `"zone":"`+c.want+`"`) {
			t.Errorf("%s: %s", c.name, r.Body)
		}
	}
}

func TestSlotSpanDST(t *testing.T) {
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	at := time.Date(2027, 3, 27, 23, 30, 0, 0, time.UTC) // 23:30 local, still the 27th
	from, to, day, ok := slotSpan(map[string][]string{"to": {"2027-03-30"}, "day": {"2027-03-28"}}, lisbon, at)
	if !ok || day != "2027-03-28" || from.Format(dateLayout) != "2027-03-27" {
		t.Fatalf("%v %v %q %v", from, to, day, ok)
	}
	// clocks go forward on 28 March 2027: the local day is 23 hours long
	start, _ := time.ParseInLocation(dateLayout, "2027-03-28", lisbon)
	if got := start.AddDate(0, 0, 1).Sub(start); got != 23*time.Hour {
		t.Errorf("day length = %v", got)
	}
	h := newSlotsHost(t)
	slotsGet(t, "p1", map[string]string{"from": "2027-03-27", "to": "2027-03-30", "day": "2027-03-28"})
	if c := h.sql("to_jsonb(t)"); c == nil || jsonText(c.args[1:3]) != `["2027-03-28T00:00:00Z","2027-03-28T23:00:00Z"]` {
		t.Errorf("DST day bounds = %+v", c)
	}
	if c := h.sql("jsonb_build_object('date'"); c == nil || c.args[4] != "Europe/Lisbon" {
		t.Errorf("days args = %+v", c)
	}
}
