package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func fakeSettings(t *testing.T, doc string) {
	t.Helper()
	callHost = func(fn string, _, out any) error {
		if fn != "settings.get" {
			t.Fatalf("unexpected host call %q", fn)
		}
		return json.Unmarshal([]byte(doc), out)
	}
}

func TestSettingsDefaults(t *testing.T) {
	fakeSettings(t, `{}`)
	s := loadSettings()
	if s.SessionType != "session" || s.SpeakerType != "speaker" || s.TimeZone != "UTC" || len(s.Rooms) != 0 {
		t.Errorf("defaults = %+v", s)
	}
}

func TestSettingsValues(t *testing.T) {
	fakeSettings(t, `{"session_type":"talk","speaker_type":"people","time_zone":"Europe/Berlin","extra":1}`)
	s := loadSettings()
	if s.SessionType != "talk" || s.SpeakerType != "people" || s.TimeZone != "Europe/Berlin" {
		t.Errorf("settings = %+v", s)
	}
	if k, ok := s.accepts("talk"); !ok || k != "session" {
		t.Errorf("accepts(talk) = %q, %v", k, ok)
	}
	if k, ok := s.accepts("people"); !ok || k != "speaker" {
		t.Errorf("accepts(people) = %q, %v", k, ok)
	}
	if _, ok := s.accepts("post"); ok {
		t.Error("accepts(post) = true")
	}
	if s.tzUnset() {
		t.Error("tzUnset for Europe/Berlin")
	}
	if s.location().String() != "Europe/Berlin" {
		t.Errorf("location = %v", s.location())
	}
}

func TestSettingsBadSlugKeepsDefault(t *testing.T) {
	fakeSettings(t, `{"session_type":"Bad Slug","speaker_type":"-x"}`)
	s := loadSettings()
	if s.SessionType != "session" || s.SpeakerType != "speaker" {
		t.Errorf("settings = %+v", s)
	}
}

func TestSettingsSameSlugForBoth(t *testing.T) {
	fakeSettings(t, `{"session_type":"talk","speaker_type":"talk"}`)
	s := loadSettings()
	if s.SessionType != "talk" || s.SpeakerType != "speaker" {
		t.Errorf("settings = %+v", s)
	}
}

func TestSettingsHostErrorGivesDefaults(t *testing.T) {
	callHost = func(string, any, any) error { return errors.New("down") }
	if s := loadSettings(); s.SessionType != "session" || s.TimeZone != "UTC" || !s.tzUnset() {
		t.Errorf("settings = %+v", s)
	}
}

func TestSettingsUnknownZoneIsUTC(t *testing.T) {
	fakeSettings(t, `{"time_zone":"Mars/Base"}`)
	s := loadSettings()
	if s.location() != time.UTC || !s.tzUnset() {
		t.Errorf("location = %v, tzUnset = %v", s.location(), s.tzUnset())
	}
}

func TestSettingsRooms(t *testing.T) {
	long := strings.Repeat("é", 60) // 120 bytes
	fakeSettings(t, `{"rooms":[" Room 1 ","room 1","","Main hall","`+long+`"]}`)
	s := loadSettings()
	if len(s.Rooms) != 3 || s.Rooms[0] != "Room 1" || s.Rooms[1] != "Main hall" || len(s.Rooms[2]) > 80 {
		t.Errorf("rooms = %q", s.Rooms)
	}

	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, "R"+strings.Repeat("x", i))
	}
	doc := `{"rooms":["` + strings.Join(many, `","`) + `"]}`
	fakeSettings(t, doc)
	if got := len(loadSettings().Rooms); got != 32 {
		t.Errorf("rooms = %d, want 32", got)
	}
}

func TestRoomIndex(t *testing.T) {
	s := settings{Rooms: []string{"Room 1", "Main hall"}}
	if c, ok := s.roomIndex(" main HALL "); !ok || c != "Main hall" {
		t.Errorf("roomIndex = %q, %v", c, ok)
	}
	if c, ok := s.roomIndex(" Attic "); ok || c != "Attic" {
		t.Errorf("roomIndex(unknown) = %q, %v", c, ok)
	}
}

func TestSettingsTracks(t *testing.T) {
	var many strings.Builder
	for i := 0; i < 40; i++ {
		many.WriteString(`{"name":"T` + string(rune('A'+i%26)) + string(rune('a'+i/26)) + `"},`)
	}
	fakeSettings(t, `{"tracks":[{"name":" Web ","colour":"#0a0"},{"name":"web","colour":"#fff"},{"name":"Data","colour":"red"},{"name":"","colour":"#000"},`+many.String()+`{"name":"Z"}]}`)
	s := loadSettings()
	if len(s.Tracks) != maxTracks {
		t.Fatalf("tracks = %d, want %d", len(s.Tracks), maxTracks)
	}
	if s.Tracks[0] != (track{"Web", "#0a0"}) || s.Tracks[1] != (track{"Data", ""}) {
		t.Errorf("tracks = %+v", s.Tracks[:2])
	}
	if name, colour, ok := s.trackIndex(" WEB"); !ok || name != "Web" || colour != "#0a0" {
		t.Errorf("trackIndex = %q %q %v", name, colour, ok)
	}
	if name, colour, ok := s.trackIndex("Other"); ok || name != "Other" || colour != "" {
		t.Errorf("trackIndex(unlisted) = %q %q %v", name, colour, ok)
	}
}

func TestSettingsMainEvent(t *testing.T) {
	for doc, want := range map[string]string{
		`{"main_event":"annual-event"}`: "annual-event",
		`{"main_event":"Bad Slug"}`:     "",
		`{}`:                            "",
	} {
		fakeSettings(t, doc)
		if got := loadSettings().MainEvent; got != want {
			t.Errorf("%s: MainEvent = %q, want %q", doc, got, want)
		}
	}
}
