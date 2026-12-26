package main

import (
	"encoding/json"
	"strings"

	"hatamoto.dev/sdk"
)

// jsonldFilter adds the towns and the site organisation to the JSON-LD node of
// a service area, and marks an entry of the resource type as an EventVenue
// while dates are on. Every other node is returned as it came; it costs one
// settings read. It never fails a render.
func jsonldFilter(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = d, nil
		}
	}()
	if d.Entity.SchemaSlug == "" || d.Entity.ID == "" || d.Doc == nil {
		return d, nil
	}
	if d.Entity.SchemaSlug != areaSchema {
		return resourceNode(d), nil
	}
	var e struct {
		Attributes struct {
			Towns json.RawMessage `json:"towns"`
		} `json:"attributes"`
	}
	if callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e) != nil {
		return d, nil
	}
	if towns := stringList(e.Attributes.Towns); len(towns) > 0 {
		places := make([]any, 0, len(towns))
		for _, t := range towns {
			places = append(places, map[string]any{"@type": "Place", "name": t})
		}
		d.Doc["areaServed"] = places
	}
	if base := strings.TrimRight(d.BaseURL, "/"); base != "" {
		d.Doc["provider"] = map[string]any{"@id": base + "#organization"}
	}
	return d, nil
}

// resourceNode makes the node of a resource entry an EventVenue with its
// capacity, contained in the site organisation. Any other node, dates off or a
// host failure returns d as it came.
func resourceNode(d sdk.JSONLDDoc) sdk.JSONLDDoc {
	s, err := publicSettings()
	if err != nil || !datesOn(s) || d.Entity.SchemaSlug != s.Dates.ResourceType {
		return d
	}
	var e struct {
		Attributes map[string]json.RawMessage `json:"attributes"`
	}
	if callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e) != nil {
		return d
	}
	d.Doc["@type"] = "EventVenue"
	var capacity float64
	if json.Unmarshal(e.Attributes[s.Dates.CapacityField], &capacity) == nil && capacity >= 1 && capacity <= 1000000 {
		d.Doc["maximumAttendeeCapacity"] = int(capacity)
	}
	if base := strings.TrimRight(d.BaseURL, "/"); base != "" {
		d.Doc["containedInPlace"] = map[string]any{"@id": base + "#organization"}
	}
	return d
}
