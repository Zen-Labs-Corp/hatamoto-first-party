package main

import (
	"encoding/json"
	"strings"

	"hatamoto.dev/sdk"
)

// jsonldFilter adds the towns and the site organisation to the JSON-LD node of
// a service area. Every other node is returned as it came, without a host
// call. It never fails a render.
func jsonldFilter(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = d, nil
		}
	}()
	if d.Entity.SchemaSlug != areaSchema || d.Entity.ID == "" || d.Doc == nil {
		return d, nil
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
