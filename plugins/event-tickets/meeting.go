package main

import (
	"net/url"
	"strings"
)

// meetPoint is attrs.meeting_point of an entry (CONTRACT §11); every field plain text.
type meetPoint struct {
	Name, Address, Directions, MapQuery string
}

const meetMaxRunes = 300

func (m meetPoint) empty() bool { return m.Name == "" && m.Address == "" && m.Directions == "" }

// meetingPoint reads attrs.meeting_point; a non-object, a missing or a non-string member is ignored.
func meetingPoint(attrs map[string]any) meetPoint {
	obj, _ := attrs["meeting_point"].(map[string]any)
	get := func(k string) string {
		s, _ := obj[k].(string)
		return capRunes(plainText(s, false), meetMaxRunes)
	}
	return meetPoint{Name: get("name"), Address: get("address"), Directions: get("directions"), MapQuery: get("map_query")}
}

// mapURL is an https map search for the point: map_query, else the address, else empty.
func (m meetPoint) mapURL() string {
	q := m.MapQuery
	if q == "" {
		q = m.Address
	}
	if q == "" {
		return ""
	}
	return "https://www.openstreetmap.org/search?query=" + url.QueryEscape(q)
}

// text is "Name, Address" for mails and pages.
func (m meetPoint) text() string {
	var parts []string
	for _, p := range []string{m.Name, m.Address} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}
