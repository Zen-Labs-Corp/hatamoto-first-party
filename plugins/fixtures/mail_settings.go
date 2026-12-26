package main

import (
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	defaultAfterHours = 2
	maxAfterHours     = 48
	defaultLinkDays   = 2
	maxLinkDays       = 14
)

// resultSettings is the part of the plugin settings the result mails use.
type resultSettings struct {
	Morning     *bool  `json:"result_mail_morning"`
	AfterHours  *int   `json:"result_mail_after_hours"`
	LinkDays    int    `json:"result_link_days"`
	OfficeEmail string `json:"office_email"`
}

// loadResultSettings never fails: a host error or a missing or out-of-range
// value gives the default (morning link on, second link after 2 hours, link
// lasts 2 days, no office mail).
func loadResultSettings() (morning bool, afterHours, linkDays int, office string) {
	var s resultSettings
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &s); err != nil {
		s = resultSettings{}
	}
	morning = s.Morning == nil || *s.Morning
	afterHours = defaultAfterHours
	if s.AfterHours != nil && *s.AfterHours >= 0 {
		afterHours = min(*s.AfterHours, maxAfterHours)
	}
	linkDays = defaultLinkDays
	if s.LinkDays >= 1 {
		linkDays = min(s.LinkDays, maxLinkDays)
	}
	office = strings.TrimSpace(s.OfficeEmail)
	if !strings.Contains(office, "@") || strings.ContainsFunc(office, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		office = ""
	}
	return morning, afterHours, linkDays, office
}
