package main

import (
	"net/url"

	"hatamoto.dev/sdk"
)

// siteOrigin is the origin people reach the form at: the origin of the
// /intake page url the host gives; "" when unknown. It is never read from the
// request: a header the sender controls must not decide where a mail link
// points.
var siteOrigin = func() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": pathIntake}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
