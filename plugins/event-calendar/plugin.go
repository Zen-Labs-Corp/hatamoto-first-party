// Command event-calendar is a Hatamoto plugin. Events with dates, venue and
// ticket link: upcoming and past lists for the page builder, an iCal feed and
// Event structured data.
//
// The logic lives in plain Go files and the //go:wasmexport lines in
// exports_wasip1.go, so everything but the exports builds and tests on the
// host. Host calls go through the callHost seam.
package main

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // zone names work without a filesystem
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	legacySchemaSlug  = "event"
	defaultNewSlug    = "calendar-event"
	defaultTimeZone   = "UTC"
	defaultDateFormat = "short"
	defaultWeekStart  = "monday"
	maxContactBytes   = 200
)

var slugRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// settings are the plugin's own settings, always usable: every field falls
// back to its default. An empty SchemaSlug is auto mode: the calendar event
// type and the older event type are both read.
type settings struct {
	SchemaSlug     string
	TimeZone       string
	DateFormat     string
	WeekStartsOn   string // monday or sunday
	ShowMap        bool
	GeocodeContact string
	// PublicFilterFields are the field keys the public events route may filter
	// on and return; none unless the owner lists them.
	PublicFilterFields string // comma list
	// SubmissionsEnabled opens the public submission routes; off by default.
	SubmissionsEnabled bool
	// EventType is the schema.org type event pages print; PerformerName and
	// PerformerType describe the performer of events without a lineup.
	EventType, PerformerName, PerformerType string
}

// eventTypes are the schema.org types the event_type setting offers.
var eventTypes = []string{
	"Event", "MusicEvent", "TheaterEvent", "ComedyEvent", "DanceEvent", "Festival", "LiteraryEvent", "ScreeningEvent",
	"SportsEvent", "BusinessEvent", "EducationEvent", "SocialEvent", "ExhibitionEvent", "ChildrensEvent", "FoodEvent",
}

// performerTypes are the schema.org types the performer_type setting offers.
var performerTypes = []string{"PerformingGroup", "MusicGroup", "Person", "Organization"}

const maxPerformerName = 200

func defaultSettings() settings {
	return settings{TimeZone: defaultTimeZone, DateFormat: defaultDateFormat, WeekStartsOn: defaultWeekStart, EventType: "Event", PerformerType: "PerformingGroup"}
}

// slugs are the content types events are read from.
func (s settings) slugs() []string {
	if s.SchemaSlug != "" {
		return []string{s.SchemaSlug}
	}
	return []string{defaultNewSlug, legacySchemaSlug}
}

// exposes reports whether the owner opted the field key into the public events route.
func (s settings) exposes(key string) bool {
	return s.PublicFilterFields != "" && slices.Contains(strings.Split(s.PublicFilterFields, ","), key)
}

// accepts reports whether entities of the given content type are events.
func (s settings) accepts(slug string) bool { return slices.Contains(s.slugs(), slug) }

// loadSettings never fails: an unreadable or invalid setting yields its default.
func loadSettings() settings {
	s := defaultSettings()
	var raw struct {
		SchemaSlug string `json:"schema_slug"`
		TimeZone   string `json:"time_zone"`
		DateFormat string `json:"date_format"`
		WeekStarts string `json:"week_starts_on"`
		ShowMap    bool   `json:"show_map"`
		Contact    string `json:"geocode_contact"`
		Submit     bool   `json:"submissions_enabled"`
		Public     string `json:"public_filter_fields"`
		EventType  string `json:"event_type"`
		Performer  string `json:"performer_name"`
		PerfType   string `json:"performer_type"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s
	}
	if slug := strings.TrimSpace(raw.SchemaSlug); slugRe.MatchString(slug) {
		s.SchemaSlug = slug
	}
	if tz := strings.TrimSpace(raw.TimeZone); tz != "" {
		s.TimeZone = tz
	}
	s.ShowMap = raw.ShowMap
	if _, ok := requestedFields(map[string][]string{"fields": {raw.Public}}); ok {
		s.PublicFilterFields = raw.Public
	}
	s.SubmissionsEnabled = raw.Submit
	s.GeocodeContact = capBytes(strings.TrimSpace(raw.Contact), maxContactBytes)
	switch raw.DateFormat {
	case "short", "us", "iso":
		s.DateFormat = raw.DateFormat
	}
	if slices.Contains(eventTypes, raw.EventType) {
		s.EventType = raw.EventType
	}
	if slices.Contains(performerTypes, raw.PerfType) {
		s.PerformerType = raw.PerfType
	}
	s.PerformerName = capBytes(strings.TrimSpace(raw.Performer), maxPerformerName)
	if raw.WeekStarts == "sunday" {
		s.WeekStartsOn = "sunday"
	}
	return s
}

// capBytes shortens s to at most n bytes on a rune boundary.
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

var (
	locMu    sync.Mutex
	locCache = map[string]*time.Location{}
)

// location is the configured zone, UTC when the name is unknown. Loading a
// zone parses the embedded database, so each name is loaded once.
func (s settings) location() *time.Location {
	locMu.Lock()
	defer locMu.Unlock()
	if loc, ok := locCache[s.TimeZone]; ok {
		return loc
	}
	loc, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	locCache[s.TimeZone] = loc
	return loc
}
