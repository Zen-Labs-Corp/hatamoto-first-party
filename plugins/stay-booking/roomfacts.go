package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// roomFact is what a guest page shows of a published room entry.
type roomFact struct {
	ID, Name, Slug, Photo, Facts string
	MaxAdults, MaxChildren       int
	Kind                         string // room or entire_place (stayKind)
	Registration                 string // registration_number: control characters dropped, trimmed, capped at 64 runes; "" = none
	Location, Beds               string // trimmed, capped at 120 and 60 runes
	CheckInFrom, CheckOutBy      string // HH:MM when valid, else ""
	Bedrooms                     int
	Bathrooms                    float64     // halves allowed; 0 = unknown
	Guide                        []guidePart // house_guide, home only; nil = none
}

// home reports a whole-home entry.
func (f roomFact) home() bool { return f.Kind == kindHome }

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
		out[e.ID] = factOf(e)
	}
	return out, nil
}

// factOf is what a guest page shows of one room entry.
func factOf(e roomEntry) roomFact {
	f := roomFact{ID: e.ID, Name: e.Name, Slug: e.Slug, Photo: roomPhoto(e.Attributes["gallery"])}
	f.MaxAdults, _ = attrInt(e.Attributes["max_adults"], 1, 20)
	f.MaxChildren, _ = attrInt(e.Attributes["max_children"], 0, 20)
	f.Facts = factsLine(e.Attributes)
	f.Kind = stayKind(e.Attributes)
	if f.home() { // hotel entries keep every home field empty
		f.Registration = capRunes(cleanLine(e.Attributes["registration_number"]), 64)
		f.Location = capRunes(cleanLine(e.Attributes["location"]), 120)
		f.Beds = capRunes(cleanLine(e.Attributes["beds"]), 60)
		f.CheckInFrom = attrClock(e.Attributes["check_in_from"])
		f.CheckOutBy = attrClock(e.Attributes["check_out_by"])
		f.Bedrooms, _ = attrInt(e.Attributes["bedrooms"], 0, 50)
		f.Bathrooms = attrHalves(e.Attributes["bathrooms"], 50)
		guide, _ := e.Attributes["house_guide"].(string)
		f.Guide = guideParts(guide)
	}
	return f
}

// cleanLine is a text attribute without control characters, trimmed.
func cleanLine(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// attrClock is an HH:MM attribute, or "" when it is not one.
func attrClock(v any) string {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	if arrivalRe.MatchString(s) {
		return s
	}
	return ""
}

// attrHalves reads a number the host may send as a float or a string, rounds it
// to the nearest half and clamps it to 0..hi; 0 when missing or not a number.
func attrHalves(v any, hi float64) float64 {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		p, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0
		}
		f = p
	}
	if math.IsNaN(f) || f < 0 {
		return 0
	}
	return min(hi, math.Round(f*2)/2)
}

// factFor is the published entry of one room type; the zero fact when the
// entry is gone, unpublished or the host fails (callers then keep the room
// wording: no page fails because of it).
func factFor(roomTypeID string) roomFact {
	facts, err := roomFacts([]string{roomTypeID})
	if err != nil {
		return roomFact{}
	}
	return facts[roomTypeID]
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
