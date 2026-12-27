package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func args(vs ...any) []jsontext.Value {
	out := make([]jsontext.Value, len(vs))
	for i, v := range vs {
		b, _ := json.Marshal(v)
		out[i] = b
	}
	return out
}

const (
	futureRow = `{"entity_id":"e1","slug":"home-fc-v-away-town-2026-12-13","kickoff":"2026-12-13T14:00:00Z","state":"scheduled",` +
		`"home":{"name":"Home FC","team_slug":"first-team"},"away":{"name":"Away Town","team_slug":""},"competition":"County League 2","venue_text":"Millfield"}`
	awayRow = `{"entity_id":"e2","slug":"away-town-v-home-fc","kickoff":"2026-12-20T09:30:00Z","state":"scheduled",` +
		`"home":{"name":"Away Town","team_slug":""},"away":{"name":"Home FC","team_slug":"first-team"}}`
	playedRow = `{"entity_id":"e3","slug":"p1","kickoff":"2026-12-06T14:00:00Z","state":"played",` +
		`"home":{"name":"Home FC","team_slug":"first-team"},"away":{"name":"Away Town","team_slug":""},"home_score":3,"away_score":1}`
	textRow = `{"entity_id":"e4","slug":"p2","kickoff":"2026-11-29T11:00:00Z","state":"played",` +
		`"home":{"name":"Away Town","team_slug":""},"away":{"name":"Home FC","team_slug":"first-team"},"score_text":"245/7 v 198 all out"}`
)

// rowsHost answers every match query with rows and fails when asked to.
func rowsHost(rows string, fail bool) *[]hostCall {
	resetFuncMemo()
	return fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnLog:
			return nil
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/London"}`), out)
		case strings.Contains(sql, "FROM fx_matches"):
			if fail {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db down, secret detail"}
			}
			return jsonRow(out, "["+rows+"]")
		}
		return nil
	})
}

func TestNextMatchFields(t *testing.T) {
	rowsHost(futureRow, false)
	for field, want := range map[string]string{
		"date": "Sun 13 Dec", "time": "14:00", "opponent": "Away Town", "venue": "Millfield", "home_away": "Home",
		"competition": "County League 2", "url": "/matches/home-fc-v-away-town-2026-12-13", "nope": "",
	} {
		for _, team := range []string{"first-team", ""} {
			got, err := nextMatchFunc(args(team, field))
			if err != nil || got != want {
				t.Errorf("next_match %q %s = %q, %v; want %q", team, field, got, err, want)
			}
		}
	}
	rowsHost(awayRow, false)
	if got, _ := nextMatchFunc(args("", "home_away")); got != "Away" {
		t.Errorf("home_away of an away match = %q", got)
	}
	if got, _ := nextMatchFunc(args("", "opponent")); got != "Away Town" {
		t.Errorf("opponent of an away match = %q", got)
	}
	if got, _ := nextMatchFunc(args("", "time")); got != "09:30" {
		t.Errorf("time = %q", got)
	}
	rowsHost("", false)
	if got, err := nextMatchFunc(args("", "date")); got != "" || err != nil {
		t.Errorf("no match: %q, %v", got, err)
	}
}

func TestLastResultAndUpcomingFields(t *testing.T) {
	rowsHost(playedRow, false)
	for field, want := range map[string]string{"score": "3-1", "outcome": "W", "opponent": "Away Town", "date": "Sun 6 Dec"} {
		if got, err := lastResultFunc(args("first-team", 1, field)); err != nil || got != want {
			t.Errorf("last_result %s = %q, %v; want %q", field, got, err, want)
		}
	}
	// A numeric string index works too (the fake host answers with the same rows at every offset).
	rowsHost(playedRow+","+playedRow, false)
	if got, _ := lastResultFunc(args("first-team", "2", "score")); got != "3-1" {
		t.Errorf("string index = %q", got)
	}
	rowsHost(textRow, false)
	if got, _ := lastResultFunc(args("first-team", 1, "score")); got != "245/7 v 198 all out" {
		t.Errorf("free text score = %q", got)
	}
	if got, _ := lastResultFunc(args("first-team", 1, "outcome")); got != "" {
		t.Errorf("free text outcome = %q", got)
	}
	rowsHost(awayRow+","+awayRow, false)
	if got, _ := upcomingFunc(args("first-team", 2, "opponent")); got != "Away Town" {
		t.Errorf("upcoming = %q", got)
	}
}

func TestFormOrder(t *testing.T) {
	// The query returns the newest first: the text reads oldest to newest.
	newest := `{"entity_id":"a","slug":"a","state":"played","kickoff":"2026-12-06T14:00:00Z","home":{"name":"H","team_slug":"first-team"},"away":{"name":"A"},"home_score":0,"away_score":1}`
	mid := `{"entity_id":"b","slug":"b","state":"played","kickoff":"2026-11-29T14:00:00Z","home":{"name":"H","team_slug":"first-team"},"away":{"name":"A"},"home_score":2,"away_score":2}`
	oldest := `{"entity_id":"c","slug":"c","state":"played","kickoff":"2026-11-22T14:00:00Z","home":{"name":"A"},"away":{"name":"H","team_slug":"first-team"},"home_score":0,"away_score":4}`
	rowsHost(newest+","+mid+","+oldest, false)
	if got, err := formFunc(args("first-team")); err != nil || got != "W D L" {
		t.Fatalf("form = %q, %v", got, err)
	}
	rowsHost("", false)
	if got, _ := formFunc(args("first-team")); got != "" {
		t.Fatalf("no results: %q", got)
	}
}

func TestFuncsBadArgs(t *testing.T) {
	calls := rowsHost(futureRow, false)
	cases := map[string][]jsontext.Value{
		"next team markup": args("<x>", "date"),
		"next team number": args(5, "date"),
		"next no args":     nil,
		"next one arg":     args("first-team"),
		"next field type":  args("first-team", 3),
		"last blank team":  args("", 1, "score"),
		"last index 0":     args("first-team", 0, "score"),
		"last index 99":    args("first-team", 99, "score"),
		"last index text":  args("first-team", "x", "score"),
		"last index obj":   args("first-team", map[string]int{}, "score"),
		"last 2 args":      args("first-team", "score"),
		"upcoming caps":    args("First", 1, "date"),
		"form blank":       args(""),
		"form long":        args(strings.Repeat("a", 300)),
		"form extra":       args("first-team", "x"),
		"match bad slug":   args("A B", "venue"),
		"match one arg":    args("slug"),
		"match number":     args(1, "venue"),
	}
	run := map[string]func([]jsontext.Value) (string, error){
		"next": nextMatchFunc, "last": lastResultFunc, "upcoming": upcomingFunc, "form": formFunc, "match": matchFunc,
	}
	for name, a := range cases {
		fn := run[strings.Fields(name)[0]]
		if got, err := fn(a); got != "" || err != nil {
			t.Errorf("%s = %q, %v; want \"\", nil", name, got, err)
		}
	}
	for _, c := range *calls {
		if c.fn == sdk.FnDBQuery {
			t.Fatalf("a bad argument reached the database: %v", c.args["sql"])
		}
	}
}

func TestFuncsHostFailure(t *testing.T) {
	rowsHost(futureRow, true)
	for name, fn := range map[string]func() (string, error){
		"next":  func() (string, error) { return nextMatchFunc(args("", "date")) },
		"last":  func() (string, error) { return lastResultFunc(args("first-team", 1, "date")) },
		"form":  func() (string, error) { return formFunc(args("first-team")) },
		"match": func() (string, error) { return matchFunc(args("some-match", "state")) },
	} {
		got, err := fn()
		if got != "" || err == nil {
			t.Errorf("%s = %q, %v; want \"\" and an error", name, got, err)
		}
	}
}

func TestFuncsPanicGivesEmpty(t *testing.T) {
	callHost = func(string, any, any) error { panic("boom") }
	if got, err := nextMatchFunc(args("", "date")); got != "" || err != nil {
		t.Fatalf("panic: %q, %v", got, err)
	}
}

func TestMatchFunc(t *testing.T) {
	row := strings.Replace(futureRow, `"venue_text":"Millfield"`, `"venue_text":"Millfield","venue_entity_id":"v1"`, 1)
	calls := fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnLog:
			return nil
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/London"}`), out)
		case fn == sdk.FnEntitiesGet:
			return json.Unmarshal([]byte(`{"name":"Millfield Park","attributes":{"map_url":"https://maps.example.com/p?q=1"}}`), out)
		case strings.Contains(sql, "m.slug = $11") && strings.Contains(sql, "$12"):
			// The same query serves the slug and the pair lookups.
			return jsonRow(out, "["+row+"]")
		}
		return nil
	})
	for field, want := range map[string]string{
		"venue": "Millfield Park", "directions_url": "https://maps.example.com/p?q=1",
		"calendar_url": "/p/fixtures/calendar/first-team.ics", "state": "", "nope": "",
	} {
		if got, err := matchFunc(args("home-fc-v-away-town-2026-12-13", field)); err != nil || got != want {
			t.Errorf("match %s = %q, %v; want %q", field, got, err, want)
		}
	}
	// The meeting lookup reads the same fake row (played in the past is not checked here).
	got, err := matchFunc(args("home-fc-v-away-town-2026-12-13", "last_meeting"))
	if err != nil || !strings.HasPrefix(got, "Home FC v Away Town (Dec 2026)") {
		t.Errorf("last_meeting = %q, %v", got, err)
	}
	n := 0
	for _, c := range *calls {
		if c.fn == sdk.FnEntitiesGet {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d entities.get calls, want one per venue field", n)
	}
}

func TestMatchFuncUnsafeMapURL(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnEntitiesGet:
			return json.Unmarshal([]byte(`{"name":"X","attributes":{"map_url":"javascript:alert(1)"}}`), out)
		case strings.Contains(sql, "FROM fx_matches"):
			return jsonRow(out, `[`+strings.Replace(futureRow, `"venue_text"`, `"venue_entity_id":"v1","venue_text"`, 1)+`]`)
		}
		return nil
	})
	if got, _ := matchFunc(args("m", "directions_url")); got != "" {
		t.Fatalf("directions_url = %q", got)
	}
}

func TestFuncMemoSharesOneRenderOfNextMatch(t *testing.T) {
	calls := rowsHost(futureRow, false)
	for _, field := range []string{"date", "time", "opponent", "venue", "home_away", "competition", "url"} {
		if got, _ := nextMatchFunc(args("first-team", field)); got == "" {
			t.Errorf("field %s is empty", field)
		}
	}
	if q, s := sqlCalls(*calls, sdk.FnDBQuery, ""), len(callsOf(*calls, sdk.FnSettingsGet)); q != 1 || s != 1 {
		t.Fatalf("7 fields cost %d queries and %d settings reads, want 1 and 1", q, s)
	}
}

func callsOf(calls []hostCall, fn string) []hostCall {
	var out []hostCall
	for _, c := range calls {
		if c.fn == fn {
			out = append(out, c)
		}
	}
	return out
}

func TestFuncMemoNthMatchesTheRowOffset(t *testing.T) {
	rowsHost(playedRow+","+textRow, false)
	for n, want := range map[int]string{1: "p1", 2: "p2"} {
		r, ok, err := nth("first-team", n, modeResults)
		if err != nil || !ok || r.Slug != want {
			t.Errorf("nth(%d) = %q, %v, %v; want %s", n, r.Slug, ok, err, want)
		}
	}
	if _, ok, _ := nth("first-team", 3, modeResults); ok {
		t.Error("nth(3) found a row beyond the rows read")
	}
}

func TestFuncMemoExpiresAndSkipsErrors(t *testing.T) {
	clock := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	orig := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = orig })

	calls := rowsHost(futureRow, true)
	if _, err := nextMatchFunc(args("first-team", "date")); err == nil {
		t.Fatal("a database error must reach the caller")
	}
	if _, err := nextMatchFunc(args("first-team", "date")); err == nil {
		t.Fatal("an error was memoised")
	}
	if n := sqlCalls(*calls, sdk.FnDBQuery, ""); n != 2 {
		t.Fatalf("%d queries after two failures, want 2", n)
	}

	calls = rowsHost(futureRow, false)
	_, _ = nextMatchFunc(args("first-team", "date"))
	clock = clock.Add(time.Second)
	_, _ = nextMatchFunc(args("first-team", "time"))
	if n := sqlCalls(*calls, sdk.FnDBQuery, ""); n != 1 {
		t.Fatalf("%d queries inside the window, want 1", n)
	}
	clock = clock.Add(2 * time.Second)
	_, _ = nextMatchFunc(args("first-team", "time"))
	if n := sqlCalls(*calls, sdk.FnDBQuery, ""); n != 2 {
		t.Fatalf("%d queries after the window, want 2", n)
	}
}

func TestFuncMemoIsBounded(t *testing.T) {
	rowsHost(futureRow, false)
	for i := 0; i < 3*funcMemoMax; i++ {
		_, _ = nextMatchFunc(args(fmt.Sprintf("team-%d", i), "date"))
		if len(funcMemo.rows) > funcMemoMax {
			t.Fatalf("memo holds %d keys", len(funcMemo.rows))
		}
	}
}

func TestMatchFuncScorePending(t *testing.T) {
	synced := strings.Replace(playedRow, `"slug":"p1"`, `"slug":"p1","pending":false`, 1)
	pending := strings.Replace(playedRow, `"slug":"p1"`, `"slug":"p1","pending":true`, 1)
	for _, c := range []struct{ row, want string }{{synced, ""}, {pending, "3-1"}, {strings.Replace(pending, `"home_score":3,"away_score":1`, `"home_score":null`, 1), ""}} {
		rowsHost(c.row, false)
		if got, err := matchFunc(args("p1", "score_pending")); err != nil || got != c.want {
			t.Errorf("score_pending = %q, %v; want %q", got, err, c.want)
		}
	}
}
