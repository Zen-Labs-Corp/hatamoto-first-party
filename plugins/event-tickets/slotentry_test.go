package main

import (
	"errors"
	"testing"
)

func TestReadSlotEntry(t *testing.T) {
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	page := func(status, attrs string) string {
		return `{"id":"p1","schema_slug":"page","name":"Walk","status":"` + status + `","url":"https://example.org/walk","attributes":` + attrs + `}`
	}
	cases := []struct {
		name      string
		entity    string
		scheduled bool
		getErr    error
		found     bool
		tz        string
	}{
		{"a page with a schedule", page("published", `{}`), true, nil, true, ""},
		{"a draft", page("draft", `{}`), true, nil, false, ""},
		{"no schedule and no slot", page("published", `{}`), false, nil, false, ""},
		{"not found", "", false, nil, false, ""},
		{"a known zone is kept", page("published", `{"time_zone":"Europe/Lisbon"}`), true, nil, true, "Europe/Lisbon"},
		{"an unknown zone is dropped", page("published", `{"time_zone":"Mars/Base"}`), true, nil, true, ""},
	}
	for _, c := range cases {
		h := &eventHost{entity: c.entity, hasTypes: c.scheduled}
		h.install(t)
		e, ok, err := readSlotEntry("p1")
		if err != nil || ok != c.found || e.TimeZone != c.tz {
			t.Errorf("%s: %+v %v %v", c.name, e, ok, err)
		}
		if ok && (e.ID != "p1" || e.Name != "Walk" || e.URL != "https://example.org/walk" || e.SchemaSlug != "page") {
			t.Errorf("%s: %+v", c.name, e)
		}
		if c.name == "a draft" && h.used("SELECT to_jsonb(EXISTS") != nil {
			t.Error("a draft is refused before the database is asked")
		}
	}
	h := &eventHost{entity: page("published", `{"meeting_point":{"name":"Lighthouse steps","address":"Quay Street 4"}}`), hasTypes: true}
	h.install(t)
	if e, ok, err := readSlotEntry("p1"); err != nil || !ok || e.Meet.Name != "Lighthouse steps" || e.Meet.Address != "Quay Street 4" {
		t.Errorf("meeting point: %+v %v %v", e, ok, err)
	}
	h = &eventHost{getErr: errors.New("boom")}
	h.install(t)
	if _, ok, err := readSlotEntry("p1"); ok || err == nil {
		t.Errorf("a host failure is an error: %v %v", ok, err)
	}
}
