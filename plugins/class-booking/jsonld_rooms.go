package main

import (
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

const locationSchema = "location"

// enrichRoomEntry describes the entry pages of the site's own content in
// structured data. A space entry an hourly room is linked to becomes a
// MeetingRoom with its capacity, size and equipment; a location entry with
// public hours becomes a LocalBusiness with opening hours, its address and the
// site's organization as parent. Only stable facts go in: the page is cached,
// so no price and no availability. The input document is copied, never
// changed. An entry that does not qualify is returned as it came. A host error
// is returned with it (these pages are cached, so the host must not keep the
// page without the facts).
func enrichRoomEntry(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	if d.Entity.SchemaSlug == locationSchema {
		return enrichLocation(d)
	}
	return enrichSpace(d)
}

// roomLinkedSQL says an active hourly room is linked to the space entry $1.
const roomLinkedSQL = `SELECT EXISTS (SELECT 1 FROM cb_room_hours h JOIN cb_rooms r ON r.id = h.room_id WHERE h.entry_id = $1 AND r.active)`

// copyDoc is a shallow copy of the document, safe to add keys to.
func copyDoc(d sdk.JSONLDDoc) map[string]any {
	doc := make(map[string]any, len(d.Doc)+4)
	for k, v := range d.Doc {
		doc[k] = v
	}
	return doc
}

func enrichSpace(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	if !entryIDRe.MatchString(d.Entity.ID) {
		return d, nil
	}
	var linked bool
	if err := dbJSON(roomLinkedSQL, &linked, d.Entity.ID); err != nil {
		logStep("jsonld room link", err)
		return d, err
	}
	if !linked {
		return d, nil
	}
	e, err := getSpace(d.Entity.ID)
	if err != nil {
		logStep("jsonld space", err)
		return d, err
	}
	if e == nil {
		return d, nil
	}
	doc := copyDoc(d)
	doc["@type"] = "MeetingRoom"
	if n := e.Attributes.Capacity; n > 0 {
		doc["maximumAttendeeCapacity"] = n
	}
	if m := e.Attributes.SizeM2; m > 0 {
		doc["floorSize"] = map[string]any{"@type": "QuantitativeValue", "value": m, "unitCode": "MTK"}
	}
	var features []any
	for _, name := range e.Attributes.Equipment {
		if name = plainText(name, false); name != "" {
			features = append(features, map[string]any{"@type": "LocationFeatureSpecification", "name": name, "value": true})
		}
	}
	if len(features) > 0 {
		doc["amenityFeature"] = features
	}
	d.Doc = doc
	return d, nil
}

// publicDays are the values of a public hours row's days and the days they
// mean, in schema.org's names.
var publicDays = map[string][]string{
	"mon-fri":   {"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"},
	"sat":       {"Saturday"},
	"sun":       {"Sunday"},
	"every day": {"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"},
}

var clockRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func enrichLocation(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	if !entryIDRe.MatchString(d.Entity.ID) {
		return d, nil
	}
	var e struct {
		Attributes struct {
			Address     string `json:"address"`
			PublicHours []struct {
				Days   string `json:"days"`
				Opens  string `json:"opens"`
				Closes string `json:"closes"`
			} `json:"public_hours"`
		} `json:"attributes"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e); err != nil {
		logStep("jsonld location", err)
		return d, err
	}
	var hours []any
	for _, h := range e.Attributes.PublicHours {
		days, ok := publicDays[strings.ToLower(strings.TrimSpace(h.Days))]
		if !ok || !clockRe.MatchString(h.Opens) || !clockRe.MatchString(h.Closes) {
			continue
		}
		list := make([]any, len(days))
		for i, day := range days {
			list[i] = day
		}
		hours = append(hours, map[string]any{"@type": "OpeningHoursSpecification", "dayOfWeek": list, "opens": h.Opens, "closes": h.Closes})
	}
	if len(hours) == 0 {
		return d, nil
	}
	doc := copyDoc(d)
	doc["@type"] = "LocalBusiness"
	doc["openingHoursSpecification"] = hours
	if a := plainText(e.Attributes.Address, false); a != "" {
		doc["address"] = a
	}
	if base := strings.TrimRight(d.BaseURL, "/"); isAbsoluteURL(base) {
		doc["parentOrganization"] = map[string]any{"@id": base + "#organization"}
	}
	d.Doc = doc
	return d, nil
}
