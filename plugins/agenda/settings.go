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
	maxTracks          = 32
	maxFormats         = 32
	maxLevels          = 16
	maxCriteria        = 4
	maxCriterionBytes  = 60
	maxConsentBytes    = 500
	maxSenderBytes     = 80
	maxMailText        = 4000 // runes of a mail_* setting
	defaultConsent     = "If accepted, my name, photo, bio and talk are published, and the talk is recorded."
	dateTimeLayout     = "2006-01-02T15:04"
)

var siteURLRe = regexp.MustCompile(`^https?://[^\s]+$`)

// format is a listed talk format with its length.
type format struct {
	Name    string
	Minutes int
}

var colourRe = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

// track is a listed track; Colour is empty when the setting's colour is invalid.
type track struct{ Name, Colour string }

var slugRe = regexp.MustCompile(`^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`)

// settings are the plugin's own settings that the index and the admin pages
// use. Every field always holds a usable value.
type settings struct {
	SessionType, SpeakerType string    // content type slugs
	TimeZone                 string    // IANA name
	Rooms                    []string  // in the order they are shown
	Tracks                   []track   // in the order they are shown
	MainEvent                string    // slug of the main event entry, or ""
	Formats                  []format  // proposal formats, in the order they are shown
	Levels                   []string  // proposal levels, in the order they are shown
	CFPOpens, CFPCloses      time.Time // call window in TimeZone; zero = no date
	PerEmail                 int       // proposals per email, 1..10
	Consent                  string    // consent line of the form
	Criteria                 []string  // review criteria, 2..4
	Anonymous                bool      // hide speakers from reviewers
	RetentionMonths          int       // 1..120
	SenderName               string    // from name of mails, or ""
	SiteURL                  string    // origin fallback for mail links, or ""
	MailAccepted             string    // plain text of the acceptance mail, "" = built-in text
	MailWaitlisted           string    // same for the waitlist mail
	MailDeclined             string    // same for the decline mail
	MailReminder             string    // same for the answer reminder
	AnswerDays               int       // days to answer an acceptance, 1..90
	NotifyEmail              string    // address of the owner notice, or ""
	unread                   bool      // the settings could not be read: the values are defaults
}

func defaultSettings() settings {
	return settings{
		SessionType: defaultSessionType, SpeakerType: defaultSpeakerType, TimeZone: "UTC",
		PerEmail: 3, Consent: defaultConsent, Criteria: defaultCriteria(), Anonymous: true, RetentionMonths: 6, AnswerDays: 14,
	}
}

func defaultCriteria() []string { return []string{"Relevance", "Clarity"} }

// uniqueNames trims, caps and drops empty and repeated (case-insensitive) names, keeping at most max.
func uniqueNames(in []string, maxBytes, max int) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		v = capBytes(strings.TrimSpace(v), maxBytes)
		key := strings.ToLower(v)
		if v == "" || seen[key] || len(out) >= max {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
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
		Tracks      []struct {
			Name   string `json:"name"`
			Colour string `json:"colour"`
		} `json:"tracks"`
		MainEvent string `json:"main_event"`
		Formats   []struct {
			Name    string `json:"name"`
			Minutes int    `json:"minutes"`
		} `json:"formats"`
		Levels          []string `json:"levels"`
		CFPOpensAt      string   `json:"cfp_opens_at"`
		CFPClosesAt     string   `json:"cfp_closes_at"`
		PerEmail        int      `json:"cfp_per_email"`
		Consent         string   `json:"cfp_consent"`
		ReviewCriteria  []string `json:"review_criteria"`
		AnonymousReview *bool    `json:"anonymous_review"`
		RetentionMonths int      `json:"retention_months"`
		SenderName      string   `json:"sender_name"`
		SiteURL         string   `json:"site_url"`
		MailAccepted    string   `json:"mail_accepted"`
		MailWaitlisted  string   `json:"mail_waitlisted"`
		MailDeclined    string   `json:"mail_declined"`
		MailReminder    string   `json:"mail_reminder"`
		AnswerDays      int      `json:"answer_days"`
		NotifyEmail     string   `json:"notify_email"`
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
	seenTrack := map[string]bool{}
	for _, t := range raw.Tracks {
		name := capBytes(strings.TrimSpace(t.Name), maxRoomBytes)
		key := strings.ToLower(name)
		if name == "" || seenTrack[key] || len(s.Tracks) >= maxTracks {
			continue
		}
		seenTrack[key] = true
		colour := strings.TrimSpace(t.Colour)
		if !colourRe.MatchString(colour) {
			colour = ""
		}
		s.Tracks = append(s.Tracks, track{Name: name, Colour: colour})
	}
	if v := strings.TrimSpace(raw.MainEvent); slugRe.MatchString(v) {
		s.MainEvent = v
	}
	seenFormat := map[string]bool{}
	for _, f := range raw.Formats {
		name := capBytes(strings.TrimSpace(f.Name), maxRoomBytes)
		key := strings.ToLower(name)
		if name == "" || seenFormat[key] || len(s.Formats) >= maxFormats {
			continue
		}
		seenFormat[key] = true
		s.Formats = append(s.Formats, format{Name: name, Minutes: max(f.Minutes, 0)})
	}
	s.Levels = uniqueNames(raw.Levels, maxRoomBytes, maxLevels)
	loc := s.location()
	s.CFPOpens = parseLocal(raw.CFPOpensAt, loc)
	s.CFPCloses = parseLocal(raw.CFPClosesAt, loc)
	if raw.PerEmail >= 1 && raw.PerEmail <= 10 {
		s.PerEmail = raw.PerEmail
	}
	if v := capBytes(strings.TrimSpace(raw.Consent), maxConsentBytes); v != "" {
		s.Consent = v
	}
	if c := uniqueNames(raw.ReviewCriteria, maxCriterionBytes, maxCriteria); len(c) >= 2 {
		s.Criteria = c
	}
	if raw.AnonymousReview != nil {
		s.Anonymous = *raw.AnonymousReview
	}
	if raw.RetentionMonths >= 1 && raw.RetentionMonths <= 120 {
		s.RetentionMonths = raw.RetentionMonths
	}
	s.SenderName = capBytes(strings.TrimSpace(raw.SenderName), maxSenderBytes)
	if v := strings.TrimSpace(raw.SiteURL); siteURLRe.MatchString(v) {
		s.SiteURL = v
	}
	s.MailAccepted = capRunes(strings.TrimSpace(raw.MailAccepted), maxMailText)
	s.MailWaitlisted = capRunes(strings.TrimSpace(raw.MailWaitlisted), maxMailText)
	s.MailDeclined = capRunes(strings.TrimSpace(raw.MailDeclined), maxMailText)
	s.MailReminder = capRunes(strings.TrimSpace(raw.MailReminder), maxMailText)
	if raw.AnswerDays >= 1 && raw.AnswerDays <= 90 {
		s.AnswerDays = raw.AnswerDays
	}
	if v := strings.ToLower(strings.TrimSpace(raw.NotifyEmail)); len(v) <= maxEmail && plainEmail(v) {
		s.NotifyEmail = v
	}
	return s
}

// parseLocal reads a "YYYY-MM-DDTHH:MM" value in loc; an empty or invalid value is the zero time.
func parseLocal(v string, loc *time.Location) time.Time {
	t, err := time.ParseInLocation(dateTimeLayout, strings.TrimSpace(v), loc)
	if err != nil {
		return time.Time{}
	}
	return t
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

// trackIndex finds a track in the setting, ignoring case and outer spaces. A
// track that is not listed keeps its own spelling and has no colour.
func (s settings) trackIndex(name string) (canonical, colour string, listed bool) {
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(s.Tracks, func(t track) bool { return strings.EqualFold(t.Name, name) })
	if i < 0 {
		return name, "", false
	}
	return s.Tracks[i].Name, s.Tracks[i].Colour, true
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
