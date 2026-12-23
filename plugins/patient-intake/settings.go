package main

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// settings is the subset of the plugin settings this part reads.
type settings struct {
	NotifyEmail  string `json:"notify_email"`  // one address or "" (= the site admin email)
	GuardianAge  int64  `json:"guardian_age"`  // 12-21
	ContactPhone string `json:"contact_phone"` // up to 40 runes
	DemoBanner   bool   `json:"demo_banner"`
}

func defaultSettings() settings {
	return settings{GuardianAge: 16}
}

// UnmarshalJSON starts from the defaults so a missing key keeps its default,
// then normalizes what was read.
func (s *settings) UnmarshalJSON(b []byte) error {
	type plain settings
	p := plain(defaultSettings())
	err := json.Unmarshal(b, &p)
	*s = settings(p)
	s.normalize()
	return err
}

// normalize replaces an out-of-range or malformed value by its default. It
// never fails.
func (s *settings) normalize() {
	s.NotifyEmail = strings.TrimSpace(s.NotifyEmail)
	if len(s.NotifyEmail) > 254 || !strings.Contains(s.NotifyEmail, "@") || !plainText(s.NotifyEmail, 254) {
		s.NotifyEmail = ""
	}
	s.GuardianAge = clamp(s.GuardianAge, 12, 21, defaultSettings().GuardianAge)
	s.ContactPhone = truncatePlain(strings.TrimSpace(s.ContactPhone), 40)
}

// loadSettings is for admin routes: a host error gives the defaults (fail
// open) and nothing is logged.
func loadSettings() settings {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		return defaultSettings()
	}
	return s
}

// clamp returns def when v is outside lo..hi.
func clamp(v, lo, hi, def int64) int64 {
	if v < lo || v > hi {
		return def
	}
	return v
}

// plainText is valid UTF-8 of at most max runes with no control character.
func plainText(v string, max int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= max && !hasControl(v)
}

func hasControl(v string) bool {
	return strings.IndexFunc(v, unicode.IsControl) >= 0
}

// truncatePlain cuts v to max runes; text that is not valid UTF-8 or holds a
// control character becomes "".
func truncatePlain(v string, max int) string {
	if !utf8.ValidString(v) || hasControl(v) {
		return ""
	}
	if r := []rune(v); len(r) > max {
		return string(r[:max])
	}
	return v
}
