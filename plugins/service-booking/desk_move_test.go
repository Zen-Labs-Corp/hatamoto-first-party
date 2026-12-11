package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDeskMoveRefusals(t *testing.T) {
	h := newFakeHost(t)
	viewer := &sdk.HTTPUser{ID: "v", Role: "viewer"}
	for _, a := range []string{"move", "cancel"} {
		for _, u := range []*sdk.HTTPUser{viewer, nil} {
			if code, _ := deskPost(t, a, "1", u, `{"date":"2027-01-15","start":"10:00"}`); code != http.StatusForbidden {
				t.Errorf("%s as %v = %d, want 403", a, u, code)
			}
		}
	}
	if code, _ := deskPost(t, "move", "x", asOwner, `{"date":"2027-01-15","start":"10:00"}`); code != http.StatusNotFound {
		t.Errorf("bad id = %d, want 404", code)
	}
	for name, body := range map[string]string{
		"bad date":   `{"date":"15/01/2027","start":"10:00"}`,
		"bad clock":  `{"date":"2027-01-15","start":"10:07"}`,
		"midnight":   `{"date":"2027-01-15","start":"24:00"}`,
		"no start":   `{"date":"2027-01-15"}`,
		"unknown":    `{"date":"2027-01-15","start":"10:00","staff":2}`,
		"not a json": `x`,
	} {
		if code, _ := deskPost(t, "move", "1", asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestDeskMoveAndCancelUnknownBooking404(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `null`, nil }
	if code, _ := deskPost(t, "move", "5", asOwner, `{"date":"2027-01-15","start":"10:00"}`); code != http.StatusNotFound {
		t.Errorf("move = %d, want 404", code)
	}
	if code, _ := deskPost(t, "cancel", "5", asOwner, ``); code != http.StatusNotFound {
		t.Errorf("cancel = %d, want 404", code)
	}
}

func TestDeskMoveNeedsTimeZoneAndSettings(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Roma"}`
	if code, _ := deskPost(t, "move", "1", asOwner, `{"date":"2027-01-15","start":"10:00"}`); code != http.StatusBadRequest {
		t.Errorf("a bad zone = %d, want 400", code)
	}
	if code, _ := deskPost(t, "cancel", "1", asOwner, ``); code != http.StatusBadRequest {
		t.Errorf("cancel with a bad zone = %d, want 400", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("the database was reached")
	}
}
