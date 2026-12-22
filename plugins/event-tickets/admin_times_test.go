package main

import (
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
	calls   []call
}

func newTimesHost(t *testing.T) *timesHost {
	h := &timesHost{entries: `["e1"]`, times: `[]`, detail: `null`, weekly: `[]`}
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
