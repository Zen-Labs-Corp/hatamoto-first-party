package main

import (
	"fmt"
	"strings"
)

// roomFact is what a guest page shows of a published room entry.
type roomFact struct {
	ID, Name, Slug, Photo, Facts string
	MaxAdults, MaxChildren       int
}

// roomFacts reads the room entries (the inventory's listRooms, one entities.list
// per page) and returns the published ones among ids, by id. A room type whose
// entry is gone or unpublished is not in the map: it is not shown to guests.
func roomFacts(ids []string) (map[string]roomFact, error) {
	entries, err := listRooms()
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := map[string]roomFact{}
	for _, e := range entries {
		if !want[e.ID] || e.Status != "published" {
			continue
		}
		f := roomFact{ID: e.ID, Name: e.Name, Slug: e.Slug, Photo: roomPhoto(e.Attributes["gallery"])}
		f.MaxAdults, _ = attrInt(e.Attributes["max_adults"], 1, 20)
		f.MaxChildren, _ = attrInt(e.Attributes["max_children"], 0, 20)
		f.Facts = factsLine(e.Attributes)
		out[e.ID] = f
	}
	return out, nil
}

// roomPhoto is the first gallery image when it is an https URL or a path on
// this site; the plugin cannot read media, so anything else is no photo.
func roomPhoto(gallery any) string {
	list, _ := gallery.([]any)
	if len(list) == 0 {
		return ""
	}
	u, _ := list[0].(string)
	switch {
	case len(u) > 2000 || strings.ContainsAny(u, " \"'<>\\\r\n"):
		return ""
	case strings.HasPrefix(u, "https://") && len(u) > len("https://"):
		return u
	case strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//"):
		return u
	}
	return ""
}

// factsLine is "18 m² · queen bed · courtyard" from the size, beds and view.
func factsLine(attrs map[string]any) string {
	var parts []string
	if n, ok := attrInt(attrs["size_m2"], 0, 10000); ok && n > 0 {
		parts = append(parts, fmt.Sprintf("%d m²", n))
	}
	for _, k := range []string{"beds", "view"} {
		if v, _ := attrs[k].(string); strings.TrimSpace(v) != "" {
			parts = append(parts, capRunes(strings.TrimSpace(v), 60))
		}
	}
	return strings.Join(parts, " · ")
}
