package main

import (
	"encoding/json"
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

// slotEntry is a published entry that has times to book, of any schema.
type slotEntry struct {
	ID         string
	Name       string
	URL        string
	SchemaSlug string
	TimeZone   string // attrs.time_zone when it is a known zone, else empty
	Meet       meetPoint
}

// readSlotEntry reads an entity that sells timed slots. It reports false, with
// no error, when the entity is gone, is not published or has neither a
// schedule nor a slot. The schema slug is not checked: a page or any
// other content type passes as well as an event.
func readSlotEntry(id string) (slotEntry, bool, error) {
	e, ok, err := readAnyEntry(id)
	if err != nil || !ok {
		return slotEntry{}, false, err
	}
	var scheduled bool
	if err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM schedules WHERE entity_id = $1) OR EXISTS (SELECT 1 FROM slots WHERE entity_id = $1))`, &scheduled, id); err != nil {
		return slotEntry{}, false, err
	}
	if !scheduled {
		return slotEntry{}, false, nil
	}
	return e, true, nil
}

// readAnyEntry reads a published entity of any content type, scheduled or not.
// It reports false, with no error, when the entity is gone or not published.
func readAnyEntry(id string) (slotEntry, bool, error) {
	var raw entityDTO
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &raw); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
			return slotEntry{}, false, nil
		}
		return slotEntry{}, false, err
	}
	if raw.ID == "" || raw.Status != "published" {
		return slotEntry{}, false, nil
	}
	var attrs map[string]any
	if len(raw.Attributes) > 0 && json.Unmarshal(raw.Attributes, &attrs) != nil {
		attrs = nil
	}
	e := slotEntry{ID: raw.ID, Name: raw.Name, URL: raw.URL, SchemaSlug: raw.SchemaSlug}
	if tz := attrString(attrs, "time_zone"); tz != "" {
		if _, err := time.LoadLocation(tz); err == nil {
			e.TimeZone = tz
		}
	}
	e.Meet = meetingPoint(attrs)
	return e, true, nil
}
