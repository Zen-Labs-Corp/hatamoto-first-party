package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// timesHost fakes the host for the Times routes.
type timesHost struct {
	entries string // answer of the board entries read
	times   string // answer of the board times read
	detail  string // answer of the detail read
	weekly  string
	perms   string // answer of the permissions read; empty = the host fails
	calls   []call
}

func newTimesHost(t *testing.T) *timesHost {
	h := &timesHost{entries: `["e1"]`, times: `[]`, detail: `null`, weekly: `[]`,
		perms: `{"granted":["client.key"],"requested":["client.key"]}`}
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls = append(h.calls, call{fn, sql, ar})
		cell := func(v string) error { return jsonInto(`{"rows":[[`+v+`]]}`, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{"currency":"EUR"}`, out)
		case fn == sdk.FnEntitiesGet:
			if a["id"] == "gone" {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			return jsonInto(`{"id":"e1","schema_slug":"page","name":"Harbour walk","status":"published","url":"https://example.org/harbour"}`, out)
		case fn == "permissions":
			if h.perms == "" {
				return errors.New("down")
			}
			return jsonInto(h.perms, out)
		case sql == boardEntriesSQL:
			return cell(h.entries)
		case sql == boardTimesSQL:
			return cell(h.times)
		case sql == schedulesSQL:
			return cell(h.weekly)
		case sql == timeDetailSQL:
			return cell(h.detail)
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
	return h
}

func boardGet(t *testing.T, from string) map[string]any {
	t.Helper()
	code, body := get(t, "/admin/times", "", editor, map[string][]string{"from": {from}})
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	return body
}

func findTime(t *testing.T, body map[string]any, id float64) map[string]any {
	t.Helper()
	for _, x := range body["times"].([]any) {
		if m := x.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

func TestBoardGroupsByLocalDay(t *testing.T) {
	h := newTimesHost(t)
	h.weekly = `[{"weekdays":[1,2,3,4,5,6,7],"times":[{"at":"18:00"}]}]`
	// 23:30 UTC in a Lisbon summer is 00:30 of the next day; 22:00 UTC the day before the board is outside it.
	h.times = `[
 {"id":1,"entity_id":"e1","starts_at":"2037-06-08T23:30:00Z","capacity":10,"taken":2,"status":"open","tz":"Europe/Lisbon"},
 {"id":2,"entity_id":"e1","starts_at":"2037-06-07T22:30:00Z","capacity":10,"taken":0,"status":"open","tz":"Europe/Lisbon"},
 {"id":3,"entity_id":"e1","starts_at":"2037-06-14T22:30:00Z","capacity":10,"taken":0,"status":"open","tz":"Europe/Lisbon"},
 {"id":4,"entity_id":"e1","starts_at":"2037-06-14T23:30:00Z","capacity":10,"taken":0,"status":"open","tz":"Europe/Lisbon"}]`
	body := boardGet(t, "2037-06-08")
	one := findTime(t, body, 1)
	if one == nil || one["date"] != "2037-06-09" || one["time"] != "00:30" || one["booked"] != float64(2) {
		t.Errorf("time 1: %v", one)
	}
	if findTime(t, body, 2) != nil || findTime(t, body, 4) != nil {
		t.Errorf("times outside the week: %v", body["times"])
	}
	if three := findTime(t, body, 3); three == nil || three["date"] != "2037-06-14" {
		t.Errorf("time 3: %v", three)
	}
	days := body["days"].([]any)
	if len(days) != 7 || days[0].(map[string]any)["label"] != "Mon 8" || body["from"] != "2037-06-08" {
		t.Errorf("days %v", days)
	}
	ent := body["entries"].([]any)[0].(map[string]any)
	if ent["name"] != "Harbour walk" || ent["weekly"] != "Daily 18:00" {
		t.Errorf("entry %v", ent)
	}
}

func TestBoardFlags(t *testing.T) {
	h := newTimesHost(t)
	h.times = `[
 {"id":1,"entity_id":"e1","starts_at":"2037-06-09T10:00:00Z","capacity":4,"taken":4,"status":"open","tz":"UTC"},
 {"id":2,"entity_id":"e1","starts_at":"2037-06-09T11:00:00Z","capacity":10,"taken":1,"status":"open","tz":"UTC","min_guests":3},
 {"id":3,"entity_id":"e1","starts_at":"2037-06-09T12:00:00Z","capacity":10,"taken":1,"status":"closed","tz":"UTC","min_guests":3},
 {"id":4,"entity_id":"e1","starts_at":"2037-06-09T13:00:00Z","capacity":10,"taken":3,"status":"cancelled","cancel_reason":"storm","tz":"UTC","left":3},
 {"id":5,"entity_id":"e1","starts_at":"2037-06-09T14:00:00Z","capacity":10,"taken":3,"status":"open","tz":"UTC","min_guests":3},
 {"id":6,"entity_id":"e1","starts_at":"2020-06-09T14:00:00Z","capacity":10,"taken":1,"status":"open","tz":"UTC","min_guests":3}]`
	body := boardGet(t, "2037-06-08")
	want := map[float64]string{1: "full", 2: "below_min", 3: "closed", 4: "cancelled", 5: ""}
	for id, flag := range want {
		if m := findTime(t, body, id); m == nil || m["flag"] != flag {
			t.Errorf("time %v: %v", id, m)
		}
	}
	if m := findTime(t, body, 4); m["left"] != float64(3) {
		t.Errorf("a cancelled time shows what is left: %v", m)
	}
	if m := findTime(t, body, 4); m["reason"] != "storm" {
		t.Errorf("a cancelled time shows its reason: %v", m)
	}
	if m := findTime(t, body, 1); m["left"] != nil {
		t.Errorf("only a cancelled time has left: %v", m)
	}
}

func TestBoardFromAndEntry(t *testing.T) {
	h := newTimesHost(t)
	body := boardGet(t, "not a date")
	from := body["from"].(string)
	if len(from) != 10 {
		t.Fatal(from)
	}
	for _, c := range h.calls {
		if c.sql == boardTimesSQL && c.args[1] != from {
			t.Errorf("the week passed to the query: %v", c.args)
		}
	}
	if code, _ := get(t, "/admin/times", "", editor, map[string][]string{"entry": {"a b"}}); code != 400 {
		t.Errorf("bad entry: %d", code)
	}
	if code, _ := get(t, "/admin/times", "", nil, nil); code != 403 {
		t.Errorf("no user: %d", code)
	}
}

const detailJSON = `{"id":7,"entity_id":"e1","starts_at":"2037-06-09T17:00:00Z","capacity":12,"taken":5,"status":"open","tz":"Europe/Lisbon",
 "min_guests":6,"decide_hours":24,"bookings":2,"guests":5,"left":2,"refund_cents":4500,"providers":["stripe"],"cancel_reason":""}`

func TestTimeDetailMoneyIsOwnerOnly(t *testing.T) {
	h := newTimesHost(t)
	h.detail = detailJSON
	code, body := get(t, "/admin/times/{id}", "7", editor, nil)
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	if _, ok := body["refund_cents"]; ok {
		t.Errorf("an editor sees no money: %v", body)
	}
	if strings.Contains(jsonText(body), "stripe") || strings.Contains(jsonText(body), "EUR") {
		t.Errorf("an editor sees no providers: %v", body)
	}
	if body["label"] != "Tue 9 Jun 2037, 18:00" || body["zone_city"] != "Lisbon" || body["booked"] != float64(5) ||
		body["decide_at_label"] != "Mon 8 Jun 2037, 18:00" || body["bookings"] != float64(2) {
		t.Errorf("%v", body)
	}
	code, body = get(t, "/admin/times/{id}", "7", &sdk.HTTPUser{ID: "u2", Role: "owner"}, nil)
	if code != 200 || body["refund_cents"] != float64(4500) || body["currency"] != "EUR" || jsonText(body["providers"]) != `["stripe"]` {
		t.Errorf("owner: %d %v", code, body)
	}
}

func TestTimeDetailErrors(t *testing.T) {
	h := newTimesHost(t)
	if code, _ := get(t, "/admin/times/{id}", "7", editor, nil); code != 404 {
		t.Errorf("missing time: %d", code)
	}
	for _, id := range []string{"0", "x", "-1"} {
		if code, _ := get(t, "/admin/times/{id}", id, editor, nil); code != 400 {
			t.Errorf("%q: %d", id, code)
		}
	}
	if code, _ := get(t, "/admin/times/{id}", "7", nil, nil); code != 403 {
		t.Errorf("no user: %d", code)
	}
	h.detail = strings.Replace(detailJSON, `"entity_id":"e1"`, `"entity_id":"gone"`, 1)
	if code, body := get(t, "/admin/times/{id}", "7", editor, nil); code != 200 || body["entry"].(map[string]any)["name"] != "(not published)" {
		t.Errorf("an unpublished entry still shows its time: %d %v", code, body)
	}
}

// editHost fakes the host for the routes that change a time.
type editHost struct {
	scheduleTZ string // the entry's first schedule zone
	inserted   string // answer of the one-off insert: an id or null
	updated    int64  // rows the status update changes
	statusRead string // the status read after a refused update
	capacity   string // answer of the guarded size update
	calls      []call
}

func newEditHost(t *testing.T) *editHost {
	h := &editHost{scheduleTZ: `""`, inserted: `31`, updated: 1, statusRead: `null`, capacity: `null`}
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
			return jsonInto(`{"id":"e1","schema_slug":"page","name":"Harbour walk","status":"published","attributes":{"time_zone":"Europe/Paris"}}`, out)
		case strings.Contains(sql, "SELECT to_jsonb(time_zone) FROM schedules"):
			return cell(h.scheduleTZ)
		case strings.HasPrefix(sql, "WITH i AS (INSERT INTO slots"):
			return cell(h.inserted)
		case strings.HasPrefix(sql, "UPDATE slots SET status"):
			return jsonInto(`{"rows_affected":`+jsonText(h.updated)+`}`, out)
		case strings.Contains(sql, "SELECT to_jsonb(status) FROM slots"):
			return cell(h.statusRead)
		case strings.HasPrefix(sql, "WITH u AS (UPDATE slots SET capacity"):
			return cell(h.capacity)
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
	return h
}

func (h *editHost) sql(prefix string) *call {
	for i, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			return &h.calls[i]
		}
	}
	return nil
}

func TestTimeCapacity(t *testing.T) {
	h := newEditHost(t)
	h.capacity = `{"ok":false,"booked":6,"status":"open"}`
	code, body := post(t, "/admin/times/{id}", "7", editor, `{"capacity":5}`)
	if code != 409 || body["booked"] != float64(6) || !strings.Contains(body["error"].(string), "6 places are booked") {
		t.Errorf("below the booked places: %d %v", code, body)
	}
	c := h.sql("WITH u AS (UPDATE slots SET capacity")
	if c == nil || !strings.Contains(c.sql, "taken <= $2") || !strings.Contains(c.sql, "status <> 'cancelled'") {
		t.Fatalf("the guard sits in the update: %+v", c)
	}
	h.capacity = `{"ok":true,"capacity":6,"booked":6}`
	if code, body := post(t, "/admin/times/{id}", "7", editor, `{"capacity":6}`); code != 200 || body["capacity"] != float64(6) {
		t.Errorf("at the booked places: %d %v", code, body)
	}
	h.capacity = `{"ok":false,"booked":0,"status":"cancelled"}`
	if code, body := post(t, "/admin/times/{id}", "7", editor, `{"capacity":6}`); code != 409 || body["error"] != "this time is cancelled" {
		t.Errorf("cancelled: %d %v", code, body)
	}
	h.capacity = `null`
	if code, _ := post(t, "/admin/times/{id}", "7", editor, `{"capacity":6}`); code != 404 {
		t.Errorf("missing: %d", code)
	}
	for _, b := range []string{`{"capacity":0}`, `{"capacity":100001}`, `{"capacity":1,"x":1}`, `{}`, `{"capacity":3,"status":"closed"}`} {
		if code, _ := post(t, "/admin/times/{id}", "7", editor, b); code != 400 {
			t.Errorf("%s: %d", b, code)
		}
	}
	if code, _ := post(t, "/admin/times/{id}", "0", editor, `{"capacity":3}`); code != 400 {
		t.Errorf("bad id: %d", code)
	}
}

func TestTimeStatus(t *testing.T) {
	h := newEditHost(t)
	if code, body := post(t, "/admin/times/{id}", "7", editor, `{"status":"closed"}`); code != 200 || body["status"] != "closed" {
		t.Fatalf("%d %v", code, body)
	}
	c := h.sql("UPDATE slots SET status")
	if c == nil || !strings.Contains(c.sql, "status IN ('open','closed')") || !strings.Contains(c.sql, "ends_at > now()") {
		t.Errorf("only an open or closed, unfinished time changes: %+v", c)
	}
	h.updated, h.statusRead = 0, `"cancelled"`
	if code, body := post(t, "/admin/times/{id}", "7", editor, `{"status":"open"}`); code != 409 || body["error"] != "this time is cancelled or over" {
		t.Errorf("cancelled: %d %v", code, body)
	}
	h.statusRead = `null`
	if code, _ := post(t, "/admin/times/{id}", "7", editor, `{"status":"open"}`); code != 404 {
		t.Errorf("missing: %d", code)
	}
	for _, b := range []string{`{"status":"cancelled"}`, `{"status":""}`, `{}`, `{"status":"open","x":1}`} {
		if code, _ := post(t, "/admin/times/{id}", "7", editor, b); code != 400 {
			t.Errorf("%s: %d", b, code)
		}
	}
}

func TestAddTime(t *testing.T) {
	h := newEditHost(t)
	body := `{"entry":"e1","date":"2037-01-15","time":"18:00","duration_minutes":90,"capacity":8}`
	if code, b := post(t, "/admin/times", "", editor, body); code != 200 || b["id"] != float64(31) {
		t.Fatalf("%d %v", code, b)
	}
	// no schedule: the entry's own zone (Paris, UTC+1 in winter)
	c := h.sql("WITH i AS (INSERT INTO slots")
	if c.args[1] != "2037-01-15T17:00:00Z" || c.args[2] != "2037-01-15T18:30:00Z" || !strings.Contains(c.sql, "ON CONFLICT (entity_id, starts_at) DO NOTHING") {
		t.Errorf("one-off %v", c.args)
	}
	h.scheduleTZ = `"Europe/Lisbon"`
	h.calls = nil
	if code, _ := post(t, "/admin/times", "", editor, body); code != 200 {
		t.Fatal(code)
	}
	if got := h.sql("WITH i AS (INSERT INTO slots").args[1]; got != "2037-01-15T18:00:00Z" {
		t.Errorf("the first schedule's zone wins: %v", got)
	}
	h.scheduleTZ = `"Europe/Lisbon"`
	if code, _ := post(t, "/admin/times", "", editor, strings.Replace(body, "2037-01-15", "2037-07-15", 1)); code != 200 {
		t.Fatal(code)
	}
	h.calls = nil
	post(t, "/admin/times", "", editor, strings.Replace(body, "2037-01-15", "2037-07-15", 1))
	if got := h.sql("WITH i AS (INSERT INTO slots").args[1]; got != "2037-07-15T17:00:00Z" {
		t.Errorf("summer in Lisbon: %v", got)
	}
}

func TestAddTimeRefusals(t *testing.T) {
	h := newEditHost(t)
	h.inserted = `null`
	body := `{"entry":"e1","date":"2037-01-15","time":"18:00","duration_minutes":90,"capacity":8}`
	if code, b := post(t, "/admin/times", "", editor, body); code != 409 || b["error"] != "there is already a time then" {
		t.Errorf("duplicate: %d %v", code, b)
	}
	if code, b := post(t, "/admin/times", "", editor, strings.Replace(body, "2037", "2020", 1)); code != 422 || b["error"] != "pick a time in the future" {
		t.Errorf("past: %d %v", code, b)
	}
	for name, mut := range map[string][2]string{
		"bad date":      {"2037-01-15", "15/01/2037"},
		"24:00":         {"18:00", "24:00"},
		"length 0":      {`"duration_minutes":90`, `"duration_minutes":0`},
		"size 0":        {`"capacity":8`, `"capacity":0`},
		"bad entry":     {`"e1"`, `"a b"`},
		"unknown field": {`"capacity":8`, `"capacity":8,"x":1`},
	} {
		if code, _ := post(t, "/admin/times", "", editor, strings.Replace(body, mut[0], mut[1], 1)); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code, _ := post(t, "/admin/times", "", nil, body); code != 403 {
		t.Errorf("no user: %d", code)
	}
}

func TestBoardHoldKeys(t *testing.T) {
	for name, c := range map[string]struct {
		perms string
		want  bool
	}{
		"granted":     {`{"granted":["client.key"],"requested":["client.key"]}`, true},
		"not granted": {`{"granted":["db"],"requested":["db","client.key"]}`, false},
		"host error":  {``, true},
	} {
		h := newTimesHost(t)
		h.perms = c.perms
		if got := boardGet(t, "2030-06-03")["hold_keys"]; got != c.want {
			t.Errorf("%s: hold_keys %v, want %v", name, got, c.want)
		}
	}
}
