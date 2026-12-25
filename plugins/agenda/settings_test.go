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

func TestSettingsCFPDefaults(t *testing.T) {
	fakeSettings(t, `{}`)
	s := loadSettings()
	if s.PerEmail != 3 || s.RetentionMonths != 6 || !s.Anonymous || s.Consent != defaultConsent ||
		len(s.Criteria) != 2 || s.Criteria[0] != "Relevance" || !s.CFPOpens.IsZero() || !s.CFPCloses.IsZero() {
		t.Errorf("defaults = %+v", s)
	}
}

func TestSettingsCFPValues(t *testing.T) {
	fakeSettings(t, `{"time_zone":"Asia/Kolkata","cfp_opens_at":"2027-02-01T09:00","cfp_closes_at":"nonsense",
		"cfp_per_email":5,"cfp_consent":"  I agree  ","review_criteria":["Fit"," fit ","Depth","Voice"],
		"anonymous_review":false,"retention_months":12,"sender_name":" Ada Example ","site_url":"https://example.org",
		"formats":[{"name":"Talk","minutes":30},{"name":"talk","minutes":5},{"name":"","minutes":1}],
		"levels":["Beginner","beginner","Expert"]}`)
	s := loadSettings()
	if s.PerEmail != 5 || s.Consent != "I agree" || s.Anonymous || s.RetentionMonths != 12 ||
		s.SenderName != "Ada Example" || s.SiteURL != "https://example.org" {
		t.Errorf("settings = %+v", s)
	}
	if len(s.Criteria) != 3 || s.Criteria[0] != "Fit" || s.Criteria[2] != "Voice" {
		t.Errorf("criteria = %v", s.Criteria)
	}
	if len(s.Formats) != 1 || s.Formats[0] != (format{Name: "Talk", Minutes: 30}) {
		t.Errorf("formats = %v", s.Formats)
	}
	if len(s.Levels) != 2 {
		t.Errorf("levels = %v", s.Levels)
	}
	if want := time.Date(2027, 2, 1, 9, 0, 0, 0, s.location()); !s.CFPOpens.Equal(want) {
		t.Errorf("opens = %v, want %v", s.CFPOpens, want)
	}
	if !s.CFPCloses.IsZero() {
		t.Errorf("bad close date = %v, want zero", s.CFPCloses)
	}
}

func TestSettingsCFPInvalidFallBack(t *testing.T) {
	fakeSettings(t, `{"cfp_per_email":11,"retention_months":0,"review_criteria":["Only"],"site_url":"ftp://x",
		"cfp_consent":"   ","anonymous_review":null}`)
	s := loadSettings()
	if s.PerEmail != 3 || s.RetentionMonths != 6 || len(s.Criteria) != 2 || s.Criteria[1] != "Clarity" ||
		s.SiteURL != "" || s.Consent != defaultConsent || !s.Anonymous {
		t.Errorf("settings = %+v", s)
	}
}

func TestSettingsCFPCaps(t *testing.T) {
	long := strings.Repeat("x", 600)
	fakeSettings(t, `{"cfp_consent":"`+long+`","sender_name":"`+long+`","review_criteria":["`+long+`","B"]}`)
	s := loadSettings()
	if len(s.Consent) != maxConsentBytes || len(s.SenderName) != maxSenderBytes || len(s.Criteria[0]) != maxCriterionBytes {
		t.Errorf("caps: %d %d %d", len(s.Consent), len(s.SenderName), len(s.Criteria[0]))
	}
}

func TestSettingsDecisionDefaults(t *testing.T) {
	fakeSettings(t, `{}`)
	s := loadSettings()
	if s.AnswerDays != 14 || s.MailAccepted != "" || s.MailWaitlisted != "" || s.MailDeclined != "" ||
		s.MailReminder != "" || s.NotifyEmail != "" {
		t.Errorf("defaults = %+v", s)
	}
}

func TestSettingsAnswerDaysClamped(t *testing.T) {
	for doc, want := range map[string]int{`{"answer_days":0}`: 14, `{"answer_days":91}`: 14, `{"answer_days":1}`: 1, `{"answer_days":90}`: 90} {
		fakeSettings(t, doc)
		if got := loadSettings().AnswerDays; got != want {
			t.Errorf("%s: AnswerDays = %d, want %d", doc, got, want)
		}
	}
}

func TestSettingsMailTextCapped(t *testing.T) {
	long := strings.Repeat("é", maxMailText+10)
	fakeSettings(t, `{"mail_accepted":" `+long+` ","mail_reminder":"  hi {name} "}`)
	s := loadSettings()
	if n := len([]rune(s.MailAccepted)); n != maxMailText {
		t.Errorf("mail_accepted runes = %d, want %d", n, maxMailText)
	}
	if s.MailReminder != "hi {name}" {
		t.Errorf("mail_reminder = %q", s.MailReminder)
	}
}

func TestSettingsNotifyEmailInvalidDropped(t *testing.T) {
	fakeSettings(t, `{"notify_email":" Owner@Example.org "}`)
	if got := loadSettings().NotifyEmail; got != "owner@example.org" {
		t.Errorf("NotifyEmail = %q", got)
	}
	for _, bad := range []string{`Owner <o@example.org>`, `not an address`, ``, strings.Repeat("a", 250) + `@example.org`} {
		fakeSettings(t, `{"notify_email":"`+bad+`"}`)
		if got := loadSettings().NotifyEmail; got != "" {
			t.Errorf("%q kept as %q", bad, got)
		}
	}
}
