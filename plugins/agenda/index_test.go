package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type dbCall struct {
	fn, sql string
	args    []any
}

// recordHost records db calls and answers db.query with one cell.
func recordHost(t *testing.T, cell string, fail error) *[]dbCall {
	t.Helper()
	var calls []dbCall
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		c := dbCall{fn: fn}
		c.sql, _ = a["sql"].(string)
		c.args, _ = a["args"].([]any)
		calls = append(calls, c)
		if fail != nil {
			return fail
		}
		if fn == "db.query" {
			return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
		}
		return nil
	}
	return &calls
}

func entity(id, name string, attrs string) entityDTO {
	e := entityDTO{ID: id, SchemaSlug: "session", Slug: id, Name: name, Status: "published", URL: "/s/" + id}
	_ = json.Unmarshal([]byte(attrs), &e.Attributes)
	return e
}

func ptrEq[T comparable](p *T, want T) bool { return p != nil && *p == want }

func TestSessionFrom(t *testing.T) {
	good := sessionFrom(entity("s1", " Opening ", `{"day":"2026-06-03","start":"10:30","end":"11:15","room":"Room 2","track":"Web","kind":"session","speakers":["p1","p2"]}`))
	if !ptrEq(good.Day, "2026-06-03") || !ptrEq(good.StartMin, 630) || !ptrEq(good.EndMin, 675) ||
		good.Title != "Opening" || good.Room != "Room 2" || good.Kind != "session" || len(good.SpeakerIDs) != 2 || good.URL != "/s/s1" {
		t.Errorf("good = %+v", good)
	}

	unscheduled := map[string]string{
		"missing day": `{"start":"10:00","end":"11:00"}`,
		"bad time":    `{"day":"2026-06-03","start":"9:5","end":"11:00"}`,
		"bad day":     `{"day":"2026-13-03","start":"10:00","end":"11:00"}`,
		"end==start":  `{"day":"2026-06-03","start":"10:00","end":"10:00"}`,
		"end<start":   `{"day":"2026-06-03","start":"11:00","end":"10:00"}`,
	}
	for name, attrs := range unscheduled {
		r := sessionFrom(entity("s", "T", attrs))
		if r.Day != nil || r.StartMin != nil || r.EndMin != nil {
			t.Errorf("%s: row is scheduled: %+v", name, r)
		}
	}

	if r := sessionFrom(entity("b", "Lunch", `{"kind":"break"}`)); r.Kind != "break" {
		t.Errorf("kind = %q", r.Kind)
	}
	if r := sessionFrom(entity("b", "Lunch", `{"kind":"other"}`)); r.Kind != "session" {
		t.Errorf("kind = %q", r.Kind)
	}
	if r := sessionFrom(entity("s", "T", `{"speakers":"p9"}`)); len(r.SpeakerIDs) != 1 || r.SpeakerIDs[0] != "p9" {
		t.Errorf("speakers = %v", r.SpeakerIDs)
	}
	if r := sessionFrom(entity("s", "T", `{}`)); r.SpeakerIDs == nil {
		t.Error("speaker ids must be an empty list, not null")
	}
	long := strings.Repeat("é", 150)
	if r := sessionFrom(entity("s", long, `{"room":"`+long+`"}`)); len(r.Title) > 200 || len(r.Room) > 200 || strings.ContainsRune(r.Title, '\ufffd') {
		t.Errorf("name %d bytes, room %d bytes", len(r.Title), len(r.Room))
	}
}

func TestUpsertSessionsOneExec(t *testing.T) {
	calls := recordHost(t, "", nil)
	rows := []sessionRow{sessionFrom(entity("s1", "A", `{}`)), sessionFrom(entity("s2", "B", `{}`)), sessionFrom(entity("s3", "C", `{}`))}
	if err := upsertSessions(rows); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].fn != "db.exec" || !strings.Contains((*calls)[0].sql, "ON CONFLICT (entry_id)") {
		t.Fatalf("calls = %+v", *calls)
	}
	var back []map[string]any
	if err := json.Unmarshal([]byte((*calls)[0].args[0].(string)), &back); err != nil || len(back) != 3 || back[0]["entry_id"] != "s1" {
		t.Errorf("args[0] = %v, %v", (*calls)[0].args[0], err)
	}
	if _, ok := back[0]["source_uid"]; ok {
		t.Error("source_uid reached the index document")
	}
	*calls = nil
	if err := upsertSessions(nil); err != nil || len(*calls) != 0 {
		t.Errorf("empty upsert called the host: %v", *calls)
	}
}

func TestUpsertSpeakersOneExec(t *testing.T) {
	calls := recordHost(t, "", nil)
	rows := []speakerRow{speakerFrom(entity("p1", "Ann", `{"source_uid":"speaker-7"}`)), speakerFrom(entity("p2", "Bo", `{}`))}
	if err := upsertSpeakers(rows); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || !strings.Contains((*calls)[0].sql, "INSERT INTO idx_speakers") {
		t.Fatalf("calls = %+v", *calls)
	}
	if strings.Contains((*calls)[0].args[0].(string), "speaker-7") {
		t.Error("source_uid was stored")
	}
}

func TestDeleteIndexed(t *testing.T) {
	calls := recordHost(t, "", nil)
	_ = deleteIndexed("idx_sessions", "s1")
	_ = deleteIndexed("idx_speakers", "p1")
	// a speaker delete first clears the speakers_map link to the entry
	if len(*calls) != 3 || (*calls)[0].sql != `DELETE FROM idx_sessions WHERE entry_id = $1` ||
		(*calls)[1].sql != `UPDATE speakers_map SET entry_id = NULL WHERE entry_id = $1` || (*calls)[1].args[0] != "p1" ||
		(*calls)[2].sql != `DELETE FROM idx_speakers WHERE entry_id = $1` || (*calls)[2].args[0] != "p1" {
		t.Errorf("calls = %+v", *calls)
	}
	if err := deleteIndexed("users; DROP", "x"); err == nil || len(*calls) != 3 {
		t.Error("unknown table accepted")
	}
}

func TestIndexedIDs(t *testing.T) {
	recordHost(t, `{"s1":"2026-06-01T10:00:00Z"}`, nil)
	m, err := indexedIDs("idx_sessions")
	if err != nil || m["s1"] != "2026-06-01T10:00:00Z" {
		t.Errorf("indexedIDs = %v, %v", m, err)
	}
	if _, err := indexedIDs("nope"); err == nil {
		t.Error("unknown table accepted")
	}
}

func TestIndexEmpty(t *testing.T) {
	recordHost(t, `true`, nil)
	if empty, err := indexEmpty(); err != nil || !empty {
		t.Errorf("indexEmpty = %v, %v", empty, err)
	}
}

func TestLinkSpeaker(t *testing.T) {
	calls := recordHost(t, "", nil)
	_ = linkSpeaker(speakerRow{EntryID: "p1", SourceUID: "speaker-7"})
	if len(*calls) != 1 || !strings.HasPrefix((*calls)[0].sql, "UPDATE speakers_map SET entry_id") ||
		(*calls)[0].args[0] != "p1" || (*calls)[0].args[1] != int64(7) {
		t.Fatalf("calls = %+v", *calls)
	}
	for _, uid := range []string{"speaker-x", "session-3", "speaker-", "", "speaker-1234567890123456789"} {
		_ = linkSpeaker(speakerRow{EntryID: "p1", SourceUID: uid})
	}
	if len(*calls) != 1 {
		t.Errorf("linked a bad source_uid: %+v", *calls)
	}
}

func TestHostErrorIsReturned(t *testing.T) {
	recordHost(t, "", errors.New("down"))
	if upsertSessions([]sessionRow{{EntryID: "s"}}) == nil || upsertSpeakers([]speakerRow{{EntryID: "p"}}) == nil ||
		deleteIndexed("idx_sessions", "s") == nil {
		t.Error("a host error was swallowed")
	}
	if _, err := indexedIDs("idx_sessions"); err == nil {
		t.Error("indexedIDs swallowed a host error")
	}
}
