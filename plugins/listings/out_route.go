package main

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	routeOut     = "/out/{entry}"
	outLinkAttr  = "apply_url"
	outClickSQL  = `INSERT INTO lst_out_clicks (entity_id, day, count) VALUES ($1, (now() AT TIME ZONE 'UTC')::date, 1) ON CONFLICT (entity_id, day) DO UPDATE SET count = lst_out_clicks.count + 1`
	outNotFound  = "not found"
	outPageStyle = `font:16px system-ui;margin:3em auto;max-width:34em`
)

// serveOut is GET /out/{entry}: it counts one click for the entry and sends the
// visitor to the entry's own stored link. The route is public and takes no
// target from the request: only the apply_url of a published entry of a
// configured type, and only when it is a plain https address (no user, no
// port). Core allows an absolute redirect only to hosts the manifest lists, so
// a link to another site is an interstitial page with a meta refresh and a
// link marked nofollow ugc; the page is noindex. A same-site path is a 303. Only GET counts; HEAD does not.
func serveOut(r sdk.HTTPRequest) sdk.HTTPResponse {
	id := r.PathValues["entry"]
	if !entryIDRe.MatchString(id) {
		return plain(http.StatusNotFound, outNotFound)
	}
	s := loadSettings()
	e := resolveEntryID(s, id)
	if e == nil {
		return plain(http.StatusNotFound, outNotFound)
	}
	raw := attrText(e.Attributes[outLinkAttr])
	count := func() {
		if r.Method != http.MethodGet {
			return
		}
		if err := dbExec(outClickSQL, id); err != nil {
			logID("listings: click count failed", id)
		}
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") && !strings.ContainsAny(raw, " \\\r\n\t") {
		count()
		return seeOther(raw)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Port() != "" || strings.ContainsAny(raw, " \r\n\t") {
		return plain(http.StatusNotFound, outNotFound)
	}
	if host := outSourceHost(s, e); host != "" {
		q := u.Query()
		q.Set("utm_source", host)
		u.RawQuery = q.Encode()
	}
	count()
	link := html.EscapeString(u.String())
	body := "<!doctype html><meta charset=utf-8><meta name=robots content=\"noindex, nofollow\"><title>Opening the link</title><body style=\"" + outPageStyle + "\">" +
		`<meta http-equiv="refresh" content="0;url=` + link + `"><p><a href="` + link + `" rel="nofollow ugc noopener noreferrer">Continue to ` + html.EscapeString(u.Host) + `</a></p>`
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow"}, Body: body}
}

// outSourceHost is the site host put in utm_source: the site_host setting, else
// the host of the entry's own address.
func outSourceHost(s settings, e *entryRef) string {
	if s.SiteHost != "" {
		return s.SiteHost
	}
	if u, err := url.Parse(e.URL); err == nil {
		return u.Hostname()
	}
	return ""
}
