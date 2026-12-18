package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

const keyAlertsPage = "alerts_page_path"

// rememberAlertsPath keeps the path of a page holding listing_alerts, so the
// redirects and mail links find it when alerts_path is left at its default.
// It writes only when the path changes, and a failure is ignored.
func rememberAlertsPath(path string) {
	if !alertsPathRe.MatchString(path) || strings.Contains(path, "//") {
		return
	}
	var cur string
	if ok, _ := kvGet(keyAlertsPage, &cur); ok && cur == path {
		return
	}
	_ = kvSet(keyAlertsPage, path)
}

// alertsPathOf is the alerts page: the setting when the owner changed it, else
// the remembered page, else the default.
func alertsPathOf(s settings) string {
	if s.AlertsPath != defaultAlertsPath {
		return s.AlertsPath
	}
	var p string
	if ok, err := kvGet(keyAlertsPage, &p); err == nil && ok && alertsPathRe.MatchString(p) && !strings.Contains(p, "//") {
		return p
	}
	return s.AlertsPath
}

// siteOrigin is scheme and host of the public site, read from the url the host
// gives the first page that resolves: the alerts page, the remembered
// dashboard page, then "/". "" when none gives an address: mail links need an
// absolute address, so no alert mail is made then.
func siteOrigin(s settings) string {
	var dash string
	if ok, err := kvGet(keyReviewDash, &dash); err != nil || !ok {
		dash = ""
	}
	tried := map[string]bool{}
	for _, p := range []string{alertsPathOf(s), s.AlertsPath, dash, "/"} {
		if p == "" || tried[p] {
			continue
		}
		tried[p] = true
		var e struct {
			URL string `json:"url"`
		}
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": p}, &e); err != nil {
			continue
		}
		if o := originOf(e.URL); o != "" {
			return o
		}
	}
	return ""
}
