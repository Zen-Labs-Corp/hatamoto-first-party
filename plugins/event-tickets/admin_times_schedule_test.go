package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func goodSchedule() scheduleBody {
	return scheduleBody{
		Entry: "e1", StartsOn: "2027-03-01", EndsOn: "2027-12-31", Weekdays: []int{6, 2, 2},
		Times:    []schedTime{{At: "18:00"}, {At: "10:00", Weekdays: []int{6}}},
		Duration: 90, Capacity: 12, TimeZone: "Europe/Lisbon",
	}
}

func TestValidScheduleDefaults(t *testing.T) {
	b := goodSchedule()
	if msg := validSchedule(&b); msg != "" {
		t.Fatal(msg)
	}
	if b.MinParty != 1 || b.DecideHours != nil || len(b.Weekdays) != 2 || b.Weekdays[0] != 2 {
		t.Errorf("defaults %+v", b)
	}
	three := 3
	b = goodSchedule()
	b.MinGuests = &three
	if msg := validSchedule(&b); msg != "" || b.DecideHours == nil || *b.DecideHours != 24 {
		t.Errorf("decision time defaults to 24 hours: %q %v", msg, b.DecideHours)
	}
}

func TestValidScheduleRefusals(t *testing.T) {
	n := func(v int) *int { return &v }
	for name, mut := range map[string]func(*scheduleBody){
		"bad entry":       func(b *scheduleBody) { b.Entry = "a b" },
		"no start":        func(b *scheduleBody) { b.StartsOn = "" },
		"bad start":       func(b *scheduleBody) { b.StartsOn = "2027-13-01" },
		"bad end":         func(b *scheduleBody) { b.EndsOn = "soon" },
		"end before":      func(b *scheduleBody) { b.EndsOn = "2027-02-28" },
		"no weekdays":     func(b *scheduleBody) { b.Weekdays = nil },
		"weekday 0":       func(b *scheduleBody) { b.Weekdays = []int{0} },
		"weekday 8":       func(b *scheduleBody) { b.Weekdays = []int{8} },
		"no times":        func(b *scheduleBody) { b.Times = nil },
		"49 times":        func(b *scheduleBody) { b.Times = make([]schedTime, 49) },
		"24:00":           func(b *scheduleBody) { b.Times[0].At = "24:00" },
		"1800":            func(b *scheduleBody) { b.Times[0].At = "1800" },
		"time twice":      func(b *scheduleBody) { b.Times[1].At = "18:00" },
		"time weekday 9":  func(b *scheduleBody) { b.Times[1].Weekdays = []int{9} },
		"time weekdays 0": func(b *scheduleBody) { b.Times[1].Weekdays = []int{} },
		"length 0":        func(b *scheduleBody) { b.Duration = 0 },
		"length 1441":     func(b *scheduleBody) { b.Duration = 1441 },
		"size 0":          func(b *scheduleBody) { b.Capacity = 0 },
		"size big":        func(b *scheduleBody) { b.Capacity = 100001 },
		"closed bad":      func(b *scheduleBody) { b.Closed = []string{"x"} },
		"closed many":     func(b *scheduleBody) { b.Closed = make([]string, 367) },
		"no zone":         func(b *scheduleBody) { b.TimeZone = "" },
		"zone Local":      func(b *scheduleBody) { b.TimeZone = "Local" },
		"zone unknown":    func(b *scheduleBody) { b.TimeZone = "Mars/Base" },
		"zone long":       func(b *scheduleBody) { b.TimeZone = string(make([]byte, 65)) },
		"notice neg":      func(b *scheduleBody) { b.Notice = -1 },
		"notice big":      func(b *scheduleBody) { b.Notice = 721 },
		"min party neg":   func(b *scheduleBody) { b.MinParty = -1 },
		"max party 0":     func(b *scheduleBody) { b.MaxParty = n(0) },
		"max party 101":   func(b *scheduleBody) { b.MaxParty = n(101) },
		"max below min":   func(b *scheduleBody) { b.MinParty = 3; b.MaxParty = n(2) },
		"min guests 0":    func(b *scheduleBody) { b.MinGuests = n(0) },
		"min over size":   func(b *scheduleBody) { b.MinGuests = n(13) },
		"decide neg":      func(b *scheduleBody) { b.DecideHours = n(-1) },
		"decide big":      func(b *scheduleBody) { b.DecideHours = n(721) },
		"negative id":     func(b *scheduleBody) { b.ID = -1 },
	} {
		b := goodSchedule()
		mut(&b)
		if validSchedule(&b) == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFitsSchedule(t *testing.T) {
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	b := goodSchedule()
	b.Closed = []string{"2027-06-05"}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, lisbon)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for name, c := range map[string]struct {
		when string
		want bool
	}{
		"Saturday evening":           {"2027-04-10 18:00", true},
		"Saturday also 10:00":        {"2027-04-10 10:00", true},
		"Tuesday has no 10:00":       {"2027-04-13 10:00", false},
		"Tuesday evening":            {"2027-04-13 18:00", true},
		"Wednesday":                  {"2027-04-14 18:00", false},
		"another time of day":        {"2027-04-10 18:30", false},
		"closed day":                 {"2027-06-05 18:00", false},
		"before the season":          {"2027-02-27 18:00", false},
		"after the season":           {"2028-01-04 18:00", false},
		"last day":                   {"2027-12-31 18:00", false}, // a Friday
		"clock change day":           {"2027-03-28 18:00", false}, // a Sunday
		"clock change day, Saturday": {"2027-03-27 18:00", true},
	} {
		if got := fitsSchedule(b, lisbon, at(c.when)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	b.Weekdays = []int{7}
	if !fitsSchedule(b, lisbon, at("2027-03-28 18:00")) {
		t.Error("18:00 local still fits on the day the clocks change")
	}
}

func TestTimeLabel(t *testing.T) {
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	utc := time.Date(2027, 4, 8, 17, 0, 0, 0, time.UTC)
	if got := timeLabel(utc, lisbon); got != "Thu 8 Apr 2027, 18:00" {
		t.Error(got)
	}
}

// schedHost fakes the host for the schedule routes and records every call.
type schedHost struct {
	schedules string // answer of the schedules read
	booked    string // answer of the booked times read
	updated   int64
	calls     []call
	list      map[string]string
}

func newSchedHost(t *testing.T) *schedHost {
	h := &schedHost{schedules: `[]`, booked: `[]`, updated: 1}
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls = append(h.calls, call{fn, sql, ar})
		cell := func(v string) error { return jsonInto(`{"rows":[[`+v+`]]}`, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{}`, out)
		case fn == sdk.FnEntitiesGet:
			return jsonInto(gigEntity, out)
		case fn == sdk.FnEntitiesList:
			page, ok := h.list[a["schema_slug"].(string)]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			return jsonInto(page, out)
		case strings.HasPrefix(sql, "SELECT coalesce(jsonb_agg(jsonb_build_object('id', id,"):
			return cell(h.schedules)
		case strings.HasPrefix(sql, "SELECT coalesce(jsonb_agg(jsonb_build_object('id', s.id,"):
			return cell(h.booked)
		case strings.HasPrefix(sql, "WITH i AS (INSERT INTO schedules"):
			return cell(`9`)
		case strings.HasPrefix(sql, "UPDATE schedules SET"):
			return jsonInto(`{"rows_affected":`+jsonText(h.updated)+`}`, out)
		case strings.HasPrefix(sql, "DELETE FROM slots"):
			return nil
		case strings.HasPrefix(sql, "WITH sc AS"):
			return cell(`{"inserted":4,"done":1}`)
		case strings.Contains(sql, "jsonb_array_elements_text($1::jsonb) AS id"):
			return cell(`["p1"]`)
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
	return h
}

func (h *schedHost) index(prefix string) int {
	for i, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			return i
		}
	}
	return -1
}

const schedGoodJSON = `{"entry":"e1","starts_on":"2027-03-01","weekdays":[6],"times":[{"at":"18:00"}],"duration_minutes":90,"capacity":12,"time_zone":"Europe/Lisbon"}`

func TestSaveScheduleRefusals(t *testing.T) {
	h := newSchedHost(t)
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"bad zone":    {strings.Replace(schedGoodJSON, "Europe/Lisbon", "Mars/Base", 1), 422},
		"unknown key": {strings.Replace(schedGoodJSON, `"entry"`, `"x":1,"entry"`, 1), 400},
		"not json":    {`nope`, 400},
	} {
		if code, _ := post(t, "/admin/schedules", "", editor, c.body); code != c.want {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code, _ := post(t, "/admin/schedules", "", nil, schedGoodJSON); code != 403 {
		t.Errorf("no user: %d", code)
	}
	if h.index("WITH i AS") >= 0 || h.index("DELETE") >= 0 {
		t.Errorf("a refused schedule must write nothing: %v", h.calls)
	}
}

func TestSaveScheduleKeepsBookedTimes(t *testing.T) {
	h := newSchedHost(t)
	code, body := post(t, "/admin/schedules", "", editor, schedGoodJSON)
	if code != 200 || body["ok"] != true || body["id"] != float64(9) {
		t.Fatalf("%d %v", code, body)
	}
	ins, del, mat := h.index("WITH i AS"), h.index("DELETE FROM slots"), h.index("WITH sc AS")
	if ins < 0 || del < ins || mat < del {
		t.Fatalf("insert, delete, materialise in this order: %d %d %d", ins, del, mat)
	}
	if !strings.Contains(h.calls[ins].sql, "filled_until) ") && !strings.Contains(h.calls[ins].sql, "NULL) RETURNING id") {
		t.Error("a saved schedule is filled again")
	}
	for _, want := range []string{"s.taken = 0", "NOT EXISTS (SELECT 1 FROM orders", "NOT EXISTS (SELECT 1 FROM attendees", "s.status = 'open'", "s.starts_at > now()"} {
		if !strings.Contains(h.calls[del].sql, want) {
			t.Errorf("the delete must hold %q: %s", want, h.calls[del].sql)
		}
	}
	if got := h.calls[del].args[0]; got != float64(9) && got != int64(9) {
		t.Errorf("delete is for the new schedule: %v", got)
	}
}

func TestSaveScheduleUpdate(t *testing.T) {
	h := newSchedHost(t)
	body := strings.Replace(schedGoodJSON, `{"entry"`, `{"id":4,"entry"`, 1)
	if code, b := post(t, "/admin/schedules", "", editor, body); code != 200 {
		t.Fatalf("%d %v", code, b)
	}
	u := h.index("UPDATE schedules SET")
	if u < 0 || !strings.Contains(h.calls[u].sql, "filled_until = NULL") || !strings.Contains(h.calls[u].sql, "WHERE id = $1 AND entity_id = $2") {
		t.Fatalf("update %v", h.calls)
	}
	h.updated = 0
	if code, _ := post(t, "/admin/schedules", "", editor, body); code != 404 {
		t.Errorf("unknown schedule: %d", code)
	}
}

func TestSchedulesNeedsYou(t *testing.T) {
	h := newSchedHost(t)
	// The schedule now runs at 18:00 only; a booked 10:00 time (09:00Z in winter) remains.
	h.schedules = `[{"id":4,"entry":"e1","starts_on":"2027-01-01","ends_on":"","weekdays":[6],"times":[{"at":"18:00"}],"duration_minutes":90,"capacity":12,"closed_dates":[],"time_zone":"Europe/Lisbon","notice_hours":0,"min_party":1}]`
	h.booked = `[{"id":31,"schedule_id":4,"starts_at":"2027-02-06T10:00:00Z","booked":3},{"id":32,"schedule_id":4,"starts_at":"2027-02-06T18:00:00Z","booked":1}]`
	code, body := get(t, "/admin/schedules", "", editor, map[string][]string{"entry": {"e1"}})
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	need := body["needs_you"].([]any)
	if len(need) != 1 || need[0].(map[string]any)["id"] != float64(31) || need[0].(map[string]any)["label"] != "Sat 6 Feb 2027, 10:00" {
		t.Errorf("needs_you %v", need)
	}
	if body["window_days"] != float64(180) || len(body["schedules"].([]any)) != 1 {
		t.Errorf("%v", body)
	}
	if code, _ := get(t, "/admin/schedules", "", editor, map[string][]string{"entry": {"a b"}}); code != 400 {
		t.Errorf("bad entry: %d", code)
	}
}

func TestEntryChoices(t *testing.T) {
	h := newSchedHost(t)
	h.list = map[string]string{"page": `{"items":[{"id":"p1","name":"Harbour walk","status":"published"},{"id":"p2","name":"Draft","status":"draft"}]}`}
	code, body := get(t, "/admin/schedules", "", editor, map[string][]string{"type": {"page"}, "q": {"har"}})
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	if got := jsonText(body["entries"]); got != `[{"id":"p1","name":"Harbour walk","scheduled":true}]` {
		t.Errorf("%s", got)
	}
	if code, body := get(t, "/admin/schedules", "", editor, map[string][]string{"type": {"nope"}}); code != 200 || len(body["entries"].([]any)) != 0 {
		t.Errorf("unknown type: %d %v", code, body)
	}
	if code, body := get(t, "/admin/schedules", "", editor, map[string][]string{"type": {"Bad Type"}}); code != 200 || len(body["entries"].([]any)) != 0 {
		t.Errorf("bad type: %d %v", code, body)
	}
}
