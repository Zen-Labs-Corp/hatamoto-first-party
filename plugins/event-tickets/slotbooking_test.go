package main

import (
	"strings"
	"testing"
)

const (
	walkEntity = `{"id":"p1","schema_slug":"page","name":"Old Harbour Walk","status":"published","url":"https://example.org/walk","attributes":{"meeting_point":{"name":"Lighthouse steps","address":"Quay Street 4, Old Town","directions":"Look for the green flag.","map_query":"Quay Street 4 Lisbon"}}}`
	// 18:00 to 20:00 Lisbon time in summer, so 17:00 UTC.
	walkFacts = `{"starts_at":"2027-07-09T17:00:00Z","ends_at":"2027-07-09T19:00:00Z","status":"open","taken":2,"min_guests":0,"tz":"Europe/Lisbon"}`
)

// slotFake answers the slot reads on top of any host: the slot facts, and
// whether the entry has times. facts "null" is a slot that is gone.
type slotFake struct{ facts string }

func fakeSlots(facts string) *slotFake {
	f := &slotFake{facts: facts}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		switch {
		case strings.Contains(sql, "FROM slots sl LEFT JOIN schedules"):
			return jsonInto(`{"rows":[[`+f.facts+`]]}`, out)
		case strings.HasPrefix(sql, "SELECT to_jsonb(EXISTS"):
			return jsonInto(`{"rows":[[true]]}`, out)
		}
		return inner(fn, args, out)
	}
	return f
}

func TestReadSlotBookingTellsTheTimeInTheZone(t *testing.T) {
	h := newMailHost(t)
	h.entity = walkEntity
	fakeSlots(walkFacts)
	b, ok, err := readSlotBooking("p1", 5, "")
	if err != nil || !ok || !b.Found {
		t.Fatalf("%+v %v %v", b, ok, err)
	}
	if b.When != "Fri 9 Jul 2027, 18:00 to 20:00" || b.ZoneLine != "All times are in Lisbon time." {
		t.Errorf("%q %q", b.When, b.ZoneLine)
	}
	if b.Entry.Name != "Old Harbour Walk" || b.Origin != "https://example.org" || b.Entry.Meet.Name != "Lighthouse steps" {
		t.Errorf("%+v", b)
	}
}

func TestReadSlotBookingWithTheEntryGone(t *testing.T) {
	h := newMailHost(t)
	h.entity = strings.Replace(walkEntity, `"published"`, `"draft"`, 1)
	fakeSlots(walkFacts)
	b, ok, err := readSlotBooking("p1", 5, "https://site.example.com")
	if err != nil || !ok || b.Found || b.Entry.Name != "" {
		t.Fatalf("%+v %v %v", b, ok, err)
	}
	if b.When != "Fri 9 Jul 2027, 18:00 to 20:00" || b.Origin != "https://site.example.com" {
		t.Errorf("the time still comes from the slot: %q %q", b.When, b.Origin)
	}
	// no schedule zone and no entry: UTC
	fakeSlots(strings.Replace(walkFacts, `"Europe/Lisbon"`, `""`, 1))
	if b, _, _ := readSlotBooking("p1", 5, ""); b.When != "Fri 9 Jul 2027, 17:00 to 19:00" || b.ZoneLine != "All times are in UTC time." {
		t.Errorf("%q %q", b.When, b.ZoneLine)
	}
}

func TestReadSlotBookingWithTheSlotGone(t *testing.T) {
	h := newMailHost(t)
	h.entity = walkEntity
	fakeSlots("null")
	if b, ok, err := readSlotBooking("p1", 5, ""); ok || err != nil || b.Found {
		t.Errorf("%+v %v %v", b, ok, err)
	}
}
