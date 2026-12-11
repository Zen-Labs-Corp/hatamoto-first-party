package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDeskListRoles(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	for name, tc := range map[string]struct {
		user *sdk.HTTPUser
		want int
	}{
		"owner": {asOwner, http.StatusOK}, "editor": {asEditor, http.StatusOK},
		"viewer": {&sdk.HTTPUser{ID: "v", Role: "viewer"}, http.StatusForbidden}, "nobody": {nil, http.StatusForbidden},
	} {
		if code, _ := adminGet(t, "/admin/desk", tc.user, nil); code != tc.want {
			t.Errorf("%s: GET /admin/desk = %d, want %d", name, code, tc.want)
		}
	}
}

func TestDeskListBadDate(t *testing.T) {
	h := newFakeHost(t)
	for _, d := range []string{"2027-13-01", "tomorrow", "1999-01-01", "2027-1-5"} {
		if code, _ := adminGet(t, "/admin/desk", asOwner, map[string][]string{"date": {d}}); code != http.StatusBadRequest {
			t.Errorf("date %q = %d, want 400", d, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a bad date reached the database")
	}
}

func TestDeskListEmptyIsAnArrayAndNeverOpens(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `null`, nil }
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/desk", Pattern: "/admin/desk", User: asEditor})
	if err != nil || res.Status != http.StatusOK || !strings.Contains(res.Body, `"rows":[]`) {
		t.Fatalf("empty desk = %d %q %v", res.Status, res.Body, err)
	}
	if h.seal.openCalls() != 0 {
		t.Error("the desk list opened a sealed value")
	}
	c := h.dbCalls()
	if len(c) != 1 {
		t.Fatalf("%d db calls, want 1", len(c))
	}
	assertGuardWords(t, c[0].sql)
	// The default day is today on the site clock: the fixed clock is 2027-01-01 12:00 UTC.
	if c[0].args[0] != "2027-01-01T00:00:00Z" || c[0].args[1] != "2027-01-02T00:00:00Z" {
		t.Errorf("day bounds = %v", c[0].args)
	}
}

func TestDeskListDayBoundsSiteLocal(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/London"}`
	h.answer = func(call) (string, error) { return `[]`, nil }
	adminGet(t, "/admin/desk", asOwner, map[string][]string{"date": {"2027-07-10"}})
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[0] != "2027-07-09T23:00:00Z" || c[0].args[1] != "2027-07-10T23:00:00Z" {
		t.Errorf("calls = %+v", c)
	}
}

func TestDeskListLocalTimes(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `[{"id":4,"ref":"R","status":"confirmed","starts_at":"2027-01-15T09:00:00+00:00","ends_at":"2027-01-15T10:30:00+00:00","client":{"id":null,"name":"Ana"},"fee":null}]`, nil
	}
	_, body := adminGet(t, "/admin/desk", asOwner, map[string][]string{"date": {"2027-01-15"}})
	rows := body["rows"].([]any)
	row := rows[0].(map[string]any)
	if row["start"] != "10:00" || row["end"] != "11:30" || row["fee"] != nil {
		t.Errorf("row = %v", row)
	}
	if _, has := row["ends_at"]; has {
		t.Error("ends_at should not be repeated")
	}
	if row["services"] == nil || row["paid"] == nil {
		t.Errorf("services and paid must be arrays: %v", row)
	}
}
