package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

// nlSettings are the scaffold settings plus the newsletter's own (plugin.json
// settings_schema). Secrets are never logged or returned.
type nlSettings struct {
	settings
	Provider       string `json:"email_provider"`
	PostmarkToken  string `json:"postmark_token"`
	PostmarkStream string `json:"postmark_stream"`
	PostmarkHook   string `json:"postmark_webhook_secret"`
	SESKey         string `json:"ses_access_key_id"`
	SESSecret      string `json:"ses_secret_key"`
	SESRegion      string `json:"ses_region"`
	SESTopic       string `json:"ses_topic_arn"`
	MGKey          string `json:"mailgun_key"`
	MGDomain       string `json:"mailgun_domain"`
	MGRegion       string `json:"mailgun_region"`
	MGHook         string `json:"mailgun_webhook_signing_key"`
	WelcomeOn      *bool  `json:"welcome_enabled"`
	WelcomeSubject string `json:"welcome_subject"`
	Footer         string `json:"footer_text"`
	TrackOpens     *bool  `json:"track_opens"`
}

func loadNL() (nlSettings, error) {
	var s nlSettings
	err := callHost(sdk.FnSettingsGet, struct{}{}, &s)
	return s, err
}

// provider is the chosen provider name; site mail unless set.
func (s nlSettings) provider() string {
	if s.Provider == "" {
		return "site"
	}
	return s.Provider
}

// welcomeOn and trackOpens are on unless the owner switched them off.
func (s nlSettings) welcomeOn() bool  { return s.WelcomeOn == nil || *s.WelcomeOn }
func (s nlSettings) trackOpens() bool { return s.TrackOpens == nil || *s.TrackOpens }

// blockReason is "" when an issue can be sent, else the sentence to show the
// owner. It names the missing field, never a value.
func (s nlSettings) blockReason(entityURL string) string {
	if strings.TrimSpace(s.PostalAddress) == "" {
		return "Set a postal address in Settings first."
	}
	if _, err := originOf(entityURL); err != nil {
		return "The site address is unknown: open the sign-in page once, or check that the post has a public address."
	}
	var missing string
	switch s.provider() {
	case "site":
	case "postmark":
		missing = firstEmpty(map[string]string{"Postmark server token": s.PostmarkToken, "Postmark message stream": s.PostmarkStream})
	case "ses":
		missing = firstEmpty(map[string]string{"Amazon SES access key id": s.SESKey, "Amazon SES secret key": s.SESSecret, "Amazon SES region": s.SESRegion})
	case "mailgun":
		missing = firstEmpty(map[string]string{"Mailgun API key": s.MGKey, "Mailgun sending domain": s.MGDomain, "Mailgun region": s.MGRegion})
	default:
		return "Choose a newsletter provider in Settings."
	}
	if missing != "" {
		return "Set the " + missing + " in Settings first."
	}
	if s.provider() != "site" && strings.TrimSpace(s.SenderEmail) == "" {
		return "Set a sender email in Settings first."
	}
	return ""
}

// firstEmpty returns the first label (in name order) whose value is blank.
func firstEmpty(fields map[string]string) string {
	var pick string
	for label, v := range fields {
		if strings.TrimSpace(v) == "" && (pick == "" || label < pick) {
			pick = label
		}
	}
	return pick
}

// originOf is the origin of an absolute entities.get url, else the site's.
func originOf(entityURL string) (string, error) {
	if u, err := url.Parse(entityURL); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		return u.Scheme + "://" + u.Host, nil
	}
	return siteBase()
}
