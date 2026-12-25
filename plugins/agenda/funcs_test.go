package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strconv"
	"testing"
	"time"
)

const testID = "11111111-2222-3333-4444-555555555555"

// funcHost fakes settings.get and db.query for the funcs.
func funcHost(t *testing.T, cell string, dbErr error) *int {
	t.Helper()
	queries := 0
	resetScheduleCache()
	t.Cleanup(resetScheduleCache)
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(`{"rooms":["Main","Studio"]}`), out)
		case "db.query":
			if !isVersionQuery(args) {
				queries++
			}
			if dbErr != nil {
				return dbErr
			}
			return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return &queries
}

func idArgN(id string, n int) []jsontext.Value {
	return append(idArg(id), jsontext.Value(strconv.Itoa(n)))
}

func idArg(id string) []jsontext.Value {
	b, _ := json.Marshal(id)
	return []jsontext.Value{b}
}

const oneSession = `[{"entry_id":"` + testID + `","slug":"talk","title":"Talk","url":"/s/talk","day":"2026-06-04","start_min":630,"end_min":660,
 "room":"studio","track":"web","format":"talk","kind":"session",
 "speakers":[{"name":"Ann","url":"/sp/ann"},{"name":"Bo","url":""}]}]`

func TestSessionWhenFunc(t *testing.T) {
	n := funcHost(t, oneSession, nil)
	got, err := sessionWhenFunc(idArg(testID))
	if err != nil || got != "Thu 4 June, 10:30-11:00" || *n != 1 {
		t.Errorf("got %q, %v, queries %d", got, err, *n)
	}
	funcHost(t, `[]`, nil)
	if got, err := sessionWhenFunc(idArg(testID)); got != "" || err != nil {
		t.Errorf("not found: %q, %v", got, err)
	}
}

func TestSessionSpeakersFunc(t *testing.T) {
	funcHost(t, oneSession, nil)
	got, err := sessionSpeakersFunc(idArg(testID))
	if err != nil || got != "Ann, Bo" {
		t.Errorf("got %q, %v", got, err)
	}
	funcHost(t, `[]`, nil)
	if got, _ := sessionSpeakersFunc(idArg(testID)); got != "" {
		t.Errorf("not found: %q", got)
	}
}

func TestSpeakerSessionsFunc(t *testing.T) {
	n := funcHost(t, oneSession, nil)
	got, err := speakerSessionsFunc(idArgN(testID, 0))
	if err != nil || got != "Talk, Thu 4 June, 10:30-11:00, studio" || *n != 1 {
		t.Errorf("got %q, %v, queries %d", got, err, *n)
	}
	url, err := speakerSessionURLFunc(idArgN(testID, 0))
	if err != nil || url != "/s/talk" {
		t.Errorf("url %q, %v", url, err)
	}
	for _, f := range []func([]jsontext.Value) (string, error){speakerSessionsFunc, speakerSessionURLFunc} {
		if got, err := f(idArgN(testID, 1)); got != "" || err != nil {
			t.Errorf("past the last: %q, %v", got, err)
		}
	}
}

func TestSessionInfoFunc(t *testing.T) {
	funcHost(t, oneSession, nil)
	got, err := sessionInfoFunc(idArg(testID))
	if err != nil || got != "Studio · web" {
		t.Errorf("got %q, %v", got, err)
	}
	ics, err := sessionICSFunc(idArg(testID))
	if err != nil || ics != "/p/agenda/session/talk.ics" {
		t.Errorf("ics %q, %v", ics, err)
	}
}

func TestFuncsBadArgument(t *testing.T) {
	callHost = func(fn string, _, _ any) error { t.Errorf("host called: %s", fn); return nil }
	bad := [][]jsontext.Value{nil, idArg("x"), idArg("1' OR 1=1"), {jsontext.Value(`5`)}, {jsontext.Value(`"a"`), jsontext.Value(`"b"`)}}
	for _, f := range []func([]jsontext.Value) (string, error){sessionWhenFunc, sessionSpeakersFunc, sessionInfoFunc, sessionICSFunc} {
		for _, a := range bad {
			if got, err := f(a); got != "" || err != nil {
				t.Errorf("args %s: %q, %v", a, got, err)
			}
		}
	}
}

func TestIndexFuncsBadArgument(t *testing.T) {
	callHost = func(fn string, _, _ any) error { t.Errorf("host called: %s", fn); return nil }
	bad := [][]jsontext.Value{nil, idArg(testID), idArgN("x", 0), idArgN(testID, -1), idArgN(testID, speakerSessionsLimit),
		{jsontext.Value(`"` + testID + `"`), jsontext.Value(`"0"`)}}
	for _, f := range []func([]jsontext.Value) (string, error){speakerSessionsFunc, speakerSessionURLFunc} {
		for _, a := range bad {
			if got, err := f(a); got != "" || err != nil {
				t.Errorf("args %s: %q, %v", a, got, err)
			}
		}
	}
}

func TestFuncsHostError(t *testing.T) {
	funcHost(t, "", errors.New("secret host text"))
	for _, f := range []func([]jsontext.Value) (string, error){sessionWhenFunc, sessionSpeakersFunc, sessionInfoFunc, sessionICSFunc} {
		if got, err := f(idArg(testID)); got != "" || err == nil {
			t.Errorf("got %q, %v; want empty and an error", got, err)
		}
	}
	for _, f := range []func([]jsontext.Value) (string, error){speakerSessionsFunc, speakerSessionURLFunc} {
		if got, err := f(idArgN(testID, 0)); got != "" || err == nil {
			t.Errorf("got %q, %v; want empty and an error", got, err)
		}
	}
}

func TestSpeakerTextOnlyNames(t *testing.T) {
	funcHost(t, `[{"entry_id":"`+testID+`","slug":"talk","day":"2026-06-04","start_min":630,"end_min":660,"speakers":[{"name":"Ann","url":"/a","email":"ann@example.org"}]}]`, nil)
	got, _ := sessionSpeakersFunc(idArg(testID))
	if got != "Ann" {
		t.Errorf("speaker text = %q", got)
	}
}

func TestCFPOpenFunc(t *testing.T) {
	old := clock
	t.Cleanup(func() { clock = old })
	clock = func() time.Time { return time.Date(2027, 2, 10, 12, 0, 0, 0, time.UTC) }
	for _, c := range []struct{ settings, want string }{
		{`{"cfp_opens_at":"2027-03-01T09:00"}`, "soon"},
		{`{"cfp_opens_at":"2027-02-01T09:00","cfp_closes_at":"2027-03-01T09:00"}`, "open"},
		{`{"cfp_opens_at":"2027-02-20T09:00","cfp_closes_at":"2027-03-01T09:00"}`, "soon"},
		{`{"cfp_opens_at":"2027-01-01T09:00","cfp_closes_at":"2027-02-01T09:00"}`, "closed"},
		{`{}`, "closed"},
	} {
		fakeSettings(t, c.settings)
		if got, err := cfpOpenFunc(nil); err != nil || got != c.want {
			t.Errorf("cfp_open(%s) = %q, %v, want %q", c.settings, got, err, c.want)
		}
	}
}

func TestCFPOpenFuncFailsOpen(t *testing.T) {
	callHost = func(string, any, any) error { return errors.New("host down") }
	if got, err := cfpOpenFunc(nil); err != nil || got != "" {
		t.Errorf("unreadable settings = %q, %v, want blank", got, err)
	}
	fakeSettings(t, `{}`)
	if got, err := cfpOpenFunc([]jsontext.Value{jsontext.Value(`"x"`)}); err != nil || got != "" {
		t.Errorf("bad argument = %q, %v, want blank", got, err)
	}
}
