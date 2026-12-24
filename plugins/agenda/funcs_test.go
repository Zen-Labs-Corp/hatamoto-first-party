package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
)

const testID = "11111111-2222-3333-4444-555555555555"

// funcHost fakes settings.get and db.query for the funcs.
func funcHost(t *testing.T, cell string, dbErr error) *int {
	t.Helper()
	queries := 0
	callHost = func(fn string, _, out any) error {
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(`{"rooms":["Main","Studio"]}`), out)
		case "db.query":
			queries++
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
	if err != nil || got != `[{"name":"Ann","url":"/sp/ann"},{"name":"Bo","url":""}]` {
		t.Errorf("got %q, %v", got, err)
	}
	funcHost(t, `[]`, nil)
	if got, _ := sessionSpeakersFunc(idArg(testID)); got != "[]" {
		t.Errorf("not found: %q", got)
	}
}

func TestSpeakerSessionsFunc(t *testing.T) {
	n := funcHost(t, oneSession, nil)
	got, err := speakerSessionsFunc(idArg(testID))
	want := `[{"title":"Talk","url":"/s/talk","when":"Thu 4 June, 10:30-11:00","room":"studio"}]`
	if err != nil || got != want || *n != 1 {
		t.Errorf("got %q, %v, queries %d", got, err, *n)
	}
}

func TestSessionInfoFunc(t *testing.T) {
	funcHost(t, oneSession, nil)
	got, err := sessionInfoFunc(idArg(testID))
	want := `{"format":"talk","ics":"/p/agenda/session/talk.ics","room":"Studio","track":"web"}`
	if err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestFuncsBadArgument(t *testing.T) {
	callHost = func(fn string, _, _ any) error { t.Errorf("host called: %s", fn); return nil }
	bad := [][]jsontext.Value{nil, idArg("x"), idArg("1' OR 1=1"), {jsontext.Value(`5`)}, {jsontext.Value(`"a"`), jsontext.Value(`"b"`)}}
	for _, f := range []func([]jsontext.Value) (string, error){sessionWhenFunc, sessionSpeakersFunc, speakerSessionsFunc, sessionInfoFunc} {
		for _, a := range bad {
			if got, err := f(a); got != "" || err != nil {
				t.Errorf("args %s: %q, %v", a, got, err)
			}
		}
	}
}

func TestFuncsHostError(t *testing.T) {
	funcHost(t, "", errors.New("secret host text"))
	for _, f := range []func([]jsontext.Value) (string, error){sessionWhenFunc, sessionSpeakersFunc, speakerSessionsFunc, sessionInfoFunc} {
		if got, err := f(idArg(testID)); got != "" || err == nil {
			t.Errorf("got %q, %v; want empty and an error", got, err)
		}
	}
}

func TestSpeakerJSONOnlyNameURL(t *testing.T) {
	funcHost(t, `[{"entry_id":"`+testID+`","slug":"talk","day":"2026-06-04","start_min":630,"end_min":660,"speakers":[{"name":"Ann","url":"/a","email":"ann@example.org"}]}]`, nil)
	got, _ := sessionSpeakersFunc(idArg(testID))
	if strings.Contains(got, "email") || strings.Contains(got, "@") {
		t.Errorf("speaker JSON leaks a field: %s", got)
	}
}
