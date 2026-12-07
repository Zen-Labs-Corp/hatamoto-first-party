package main

import "hatamoto.dev/sdk"

// settings are the plugin's own settings (plugin.json settings_schema).
type settings struct {
	SenderName      string `json:"sender_name"`
	SenderEmail     string `json:"sender_email"`
	ReplyTo         string `json:"reply_to"`
	PostalAddress   string `json:"postal_address"`
	WelcomeText     string `json:"welcome_text"`
	DoubleOptIn     *bool  `json:"double_opt_in"`
	RetentionMonths int    `json:"retention_months"`
}

func loadSettings() (settings, error) {
	var s settings
	err := callHost(sdk.FnSettingsGet, struct{}{}, &s)
	return s, err
}

// doubleOptIn is on unless the owner switched it off.
func (s settings) doubleOptIn() bool { return s.DoubleOptIn == nil || *s.DoubleOptIn }

// retention is the number of months an inactive unsubscribed member is kept:
// 1 to 24, 24 when unset.
func (s settings) retention() int {
	switch {
	case s.RetentionMonths < 1:
		return 24
	case s.RetentionMonths > 24:
		return 24
	}
	return s.RetentionMonths
}
