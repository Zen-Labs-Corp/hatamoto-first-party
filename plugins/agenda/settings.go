package main

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	defaultSessionType = "session"
	defaultSpeakerType = "speaker"
	maxRooms           = 32
	maxRoomBytes       = 80
)

var slugRe = regexp.MustCompile(`^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`)

// settings are the plugin's own settings that the index and the admin pages
// use. Every field always holds a usable value.
type settings struct {
	SessionType, SpeakerType string   // content type slugs
	TimeZone                 string   // IANA name
	Rooms                    []string // in the order they are shown
	unread                   bool     // the settings could not be read: the values are defaults
}

func defaultSettings() settings {
	return settings{SessionType: defaultSessionType, SpeakerType: defaultSpeakerType, TimeZone: "UTC"}
}

// loadSettings never fails: an unreadable or invalid setting yields its default.
// When the read itself fails, unread is set; a caller that would delete data
// on the strength of the type slugs must check it.
func loadSettings() settings {
	s := defaultSettings()
	var raw struct {
		SessionType string   `json:"session_type"`
		SpeakerType string   `json:"speaker_type"`
		TimeZone    string   `json:"time_zone"`
		Rooms       []string `json:"rooms"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		s.unread = true
		return s
	}
	if v := strings.TrimSpace(raw.SessionType); slugRe.MatchString(v) {
		s.SessionType = v
	}
	if v := strings.TrimSpace(raw.SpeakerType); slugRe.MatchString(v) && v != s.SessionType {
		s.SpeakerType = v
	}
	if v := strings.TrimSpace(raw.TimeZone); v != "" {
		s.TimeZone = v
	}
	seen := map[string]bool{}
	for _, r := range raw.Rooms {
		r = capBytes(strings.TrimSpace(r), maxRoomBytes)
		key := strings.ToLower(r)
		if r == "" || seen[key] || len(s.Rooms) >= maxRooms {
			continue
		}
		seen[key] = true
		s.Rooms = append(s.Rooms, r)
	}
	return s
}

// accepts reports whether entries of the content type are sessions or speakers.
func (s settings) accepts(slug string) (kind string, ok bool) {
	switch slug {
	case s.SessionType:
		return "session", true
	case s.SpeakerType:
		return "speaker", true
	}
	return "", false
}

var (
	locMu    sync.Mutex
	locCache = map[string]*time.Location{}
)

// location is the configured zone, UTC when the name is unknown.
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

// tzUnset reports that session times are read as UTC: the zone is unset,
// "UTC" or unknown.
func (s settings) tzUnset() bool { return s.location() == time.UTC }

// roomIndex finds a room in the setting, ignoring case and outer spaces. A
// room that is not listed keeps its own spelling.
func (s settings) roomIndex(name string) (canonical string, listed bool) {
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(s.Rooms, func(r string) bool { return strings.EqualFold(r, name) })
	if i < 0 {
		return name, false
	}
	return s.Rooms[i], true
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
