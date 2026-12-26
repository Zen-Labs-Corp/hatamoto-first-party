package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func calendarReq(file string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: "/calendar/{file}", PathValues: map[string]string{"file": file}}
}

// calendarHost answers the team lookup, the rows and the settings.
func calendarHost(sides int, settingsJSON string, failDB bool) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnLog:
			return nil
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(settingsJSON), out)
		case failDB:
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "relation fx_sides: secret detail"}
		case strings.Contains(sql, "count(*)"):
			return jsonRow(out, `{"sides":`+string(rune('0'+sides))+`,"name":"First team"}`)
		case strings.Contains(sql, "FROM fx_matches"):
			return jsonRow(out, "["+futureRow+"]")
		}
		return nil
	})
}

func TestCalendarTeamFeed(t *testing.T) {
	calendarHost(1, `{"default_duration_minutes":90}`, false)
	resp, err := serve(calendarReq("first-team.ics"))
	if err != nil || resp.Status != 200 {
		t.Fatalf("status %d, %v", resp.Status, err)
	}
	if resp.Headers["Content-Type"] != "text/calendar; charset=utf-8" || resp.Headers["Cache-Control"] != "public, max-age=900" ||
		resp.Headers["Content-Disposition"] != `inline; filename="first-team.ics"` {
		t.Fatalf("headers %v", resp.Headers)
	}
	if len(resp.SetCookies) != 0 {
		t.Fatalf("cookies %v", resp.SetCookies)
	}
	for _, want := range []string{"X-WR-CALNAME:First team", "UID:e1@fixtures.hatamoto", "DTEND:20261213T153000Z"} {
		if !hasLine(resp.Body, want) {
			t.Errorf("missing %q in\n%s", want, resp.Body)
		}
	}
}

func TestCalendarAllFeed(t *testing.T) {
	for settings, want := range map[string]int{`{}`: 200, `{"all_feed":true}`: 200, `{"all_feed":false}`: 404} {
		calendarHost(0, settings, false)
		if resp, _ := serve(calendarReq("all.ics")); resp.Status != want {
			t.Errorf("all.ics with %s: %d, want %d", settings, resp.Status, want)
		}
	}
	// A team feed does not depend on the setting.
	calendarHost(1, `{"all_feed":false}`, false)
	if resp, _ := serve(calendarReq("first-team.ics")); resp.Status != 200 {
		t.Errorf("team feed with all_feed off: %d", resp.Status)
	}
}

func TestCalendarNotFound(t *testing.T) {
	calendarHost(0, `{}`, false)
	if resp, _ := serve(calendarReq("opponent.ics")); resp.Status != 404 {
		t.Errorf("a side that is not ours: %d", resp.Status)
	}
	calls := calendarHost(1, `{}`, false)
	for _, file := range []string{"first-team.txt", "first-team", "../a.ics", "a b.ics", "First.ics", ".ics", strings.Repeat("a", 101) + ".ics", "all.ics.ics"} {
		if resp, _ := serve(calendarReq(file)); resp.Status != 404 {
			t.Errorf("%q: %d", file, resp.Status)
		}
	}
	for _, c := range *calls {
		if c.fn == sdk.FnDBQuery {
			t.Fatalf("an invalid file name reached the database: %v", c.args["sql"])
		}
	}
}

func TestCalendarDatabaseError(t *testing.T) {
	calendarHost(1, `{}`, true)
	for _, file := range []string{"first-team.ics", "all.ics"} {
		resp, _ := serve(calendarReq(file))
		if resp.Status != 503 || strings.Contains(resp.Body, "secret") || strings.Contains(resp.Body, "fx_") {
			t.Errorf("%s: %d %q", file, resp.Status, resp.Body)
		}
	}
}

func TestCalendarIsPublicAndReadOnly(t *testing.T) {
	calendarHost(1, `{}`, false)
	r := calendarReq("first-team.ics") // no user, as a public request
	if resp, _ := serve(r); resp.Status != 200 {
		t.Fatalf("anonymous request: %d", resp.Status)
	}
	r.Method = "POST"
	if resp, _ := serve(r); resp.Status != 404 {
		t.Fatalf("POST: %d", resp.Status)
	}
	if _, ok := routeTable["GET /calendar/{file}"]; ok {
		t.Fatal("the calendar is in the admin table")
	}
	// An admin pattern is still refused without a user.
	if resp, _ := serve(adminReq("GET", "/admin/status", "")); resp.Status != 403 {
		t.Fatalf("admin without user: %d", resp.Status)
	}
}
