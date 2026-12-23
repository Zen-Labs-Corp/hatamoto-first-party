package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// settings is what the plugin settings hold. Defaults equal the manifest's.
type settings struct {
	DefaultAccess      string `json:"default_access"`       // password|email|both|link
	DefaultPinFull     bool   `json:"default_pin_full"`     // PIN for full-size downloads
	DefaultCloseMonths int    `json:"default_close_months"` // 0..60, 0 = never
	DefaultPickLimit   int    `json:"default_pick_limit"`   // 0..10000, 0 = no limit
	RetentionMonths    int    `json:"retention_months"`     // 1..120
	ReminderDays       []int  `json:"reminder_days"`        // each 1..60, at most 4, sorted descending
	DownloadsPerDay    int    `json:"downloads_per_day"`    // 1..50
	OwnerEmail         string `json:"owner_email"`          // empty or an address
}

// defaultSettings returns the values of the manifest's settings_schema.
func defaultSettings() settings {
	return settings{
		DefaultAccess: "password", DefaultPinFull: true, DefaultCloseMonths: 12,
		RetentionMonths: 12, ReminderDays: []int{7, 1}, DownloadsPerDay: 5,
	}
}

// UnmarshalJSON starts from the defaults so a missing key keeps its default
// (default_pin_full is true unless set), ignores a value of the wrong type
// and clamps what was read.
func (s *settings) UnmarshalJSON(b []byte) error {
	type plain settings
	p := plain(defaultSettings())
	err := json.Unmarshal(b, &p)
	*s = settings(p)
	s.normalize()
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return nil
	}
	return err
}

// loadSettings reads the plugin settings and fails open: a host error gives
// the defaults. The error text is not logged.
func loadSettings() settings {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		return defaultSettings()
	}
	return s
}

// normalize replaces an out-of-range or malformed value by its default. It
// never fails.
func (s *settings) normalize() {
	d := defaultSettings()
	if !slices.Contains([]string{"password", "email", "both", "link"}, s.DefaultAccess) {
		s.DefaultAccess = d.DefaultAccess
	}
	s.DefaultCloseMonths = clampInt(s.DefaultCloseMonths, 0, 60, d.DefaultCloseMonths)
	s.DefaultPickLimit = clampInt(s.DefaultPickLimit, 0, 10000, d.DefaultPickLimit)
	s.RetentionMonths = clampInt(s.RetentionMonths, 1, 120, d.RetentionMonths)
	s.DownloadsPerDay = clampInt(s.DownloadsPerDay, 1, 50, d.DownloadsPerDay)
	s.ReminderDays = normalizeReminders(s.ReminderDays, d.ReminderDays)
	s.OwnerEmail = strings.TrimSpace(s.OwnerEmail)
	if s.OwnerEmail != "" && !looksLikeEmail(s.OwnerEmail) {
		s.OwnerEmail = d.OwnerEmail
	}
}

// clampInt returns def when v is outside lo..hi.
func clampInt(v, lo, hi, def int) int {
	if v < lo || v > hi {
		return def
	}
	return v
}

// normalizeReminders returns days deduplicated and sorted descending, or def
// when it is missing, longer than 4 or holds a value outside 1..60.
func normalizeReminders(days, def []int) []int {
	if days == nil || len(days) > 4 {
		return def
	}
	out := slices.Clone(days)
	for _, d := range out {
		if d < 1 || d > 60 {
			return def
		}
	}
	slices.SortFunc(out, func(a, b int) int { return b - a })
	return slices.Compact(out)
}

// looksLikeEmail reports whether v is at most 254 bytes of one local part, an
// @ and a domain with a dot, without spaces.
func looksLikeEmail(v string) bool {
	local, domain, ok := strings.Cut(v, "@")
	return ok && len(v) <= 254 && local != "" && !strings.ContainsAny(v, " \t\r\n") &&
		!strings.Contains(domain, "@") && strings.Contains(domain, ".") &&
		!strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}

// closesOn returns the default closing date for a gallery date: date plus
// months, clamped to the last day of the month. It returns nil for 0 months.
func closesOn(date time.Time, months int) *time.Time {
	if months == 0 {
		return nil
	}
	y, m, d := date.Date()
	first := time.Date(y, m+time.Month(months), 1, 0, 0, 0, 0, date.Location())
	last := first.AddDate(0, 1, -1).Day()
	out := time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, date.Location())
	return &out
}
