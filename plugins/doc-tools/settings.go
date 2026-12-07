package main

import "regexp"

// settings mirrors the settings_schema of plugin.json.
type settings struct {
	SchemaSlug    string `json:"schema_slug"`
	RetentionDays int    `json:"feedback_retention_days"`
	Comment       *bool  `json:"feedback_comment"`
}

// config is the owner's options, already clamped to their allowed range.
type config struct {
	slug      string
	retention int
	comment   bool
}

const (
	defaultSlug      = "doc"
	defaultRetention = 180
	maxRetention     = 730
)

// slugRe is the schema_slug pattern of plugin.json.
var slugRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

func defaultConfig() config {
	return config{slug: defaultSlug, retention: defaultRetention, comment: true}
}

// loadConfig never fails: a host error or an out of range value gives the
// default, so a route keeps working with a broken settings store.
func loadConfig() config {
	var s settings
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		logf("warn", "settings unavailable, using defaults: %v", err)
		return defaultConfig()
	}
	cfg := defaultConfig()
	if slugRe.MatchString(s.SchemaSlug) {
		cfg.slug = s.SchemaSlug
	}
	if s.RetentionDays >= 1 && s.RetentionDays <= maxRetention {
		cfg.retention = s.RetentionDays
	}
	if s.Comment != nil {
		cfg.comment = *s.Comment
	}
	return cfg
}
