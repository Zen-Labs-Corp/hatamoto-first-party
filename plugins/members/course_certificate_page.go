package main

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// certData is the printable certificate. Like the leave pages it is plain
// HTML: the route CSP is a sandbox without script, so printing is the
// browser's own command and sharing is a mailto link.
type certData struct {
	Issuer, Name, Title, Facts, Check, Share string
	New                                      bool
}

var certTmpl = template.Must(template.New("certificate").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>Certificate: {{.Title}}</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;margin:0;padding:24px;background:#f6f6f7;color:#1b1b1f}
main{max-width:640px;margin:0 auto}
.box{background:#fff;border:2px solid #1b1b1f;border-radius:12px;padding:32px;text-align:center}
h1{font-size:1.4rem;margin:0 0 12px}
.big{font-size:1.5rem;font-weight:600;margin:8px 0}
.muted{color:#55555c;font-size:.9rem}
a{color:#0b5fff}
@media print{body{background:#fff;padding:0}.hint{display:none}.box{border-width:1px}}
</style></head><body><main>
{{if .New}}<div class="hint"><h1>Course complete</h1><p>You finished it, {{.Name}}.</p></div>{{end}}
<div class="box">
<p>{{.Issuer}} certifies that</p>
<p class="big">{{.Name}}</p>
<p>completed</p>
<p class="big">{{.Title}}</p>
<p>{{.Facts}}</p>
<p class="muted">Check: {{.Check}}</p>
</div>
<p class="hint muted">Use your browser's Print command to print it or save it as a PDF.
<a href="mailto:?subject={{.Title}}&amp;body={{.Share}}">Share</a></p>
</main></body></html>
`))

// serveCertificate shows the certificate with the code in ?c=, to anyone who
// has it. An unknown or malformed code, and a site with courses off, answer 404; a
// certificate withdrawn after a refund or an EU withdrawal answers 410 and says so.
func serveCertificate(r sdk.HTTPRequest) sdk.HTTPResponse {
	cfg, bad := coursesGuard()
	if bad != nil {
		return *bad
	}
	notFound := func() sdk.HTTPResponse {
		return noticePage(http.StatusNotFound, "Certificate not found", "No certificate has this code.", "")
	}
	code, ok := normCode(first(r.Query["c"]))
	if !ok {
		return notFound()
	}
	var c *struct {
		Name     string     `json:"name"`
		Title    string     `json:"title"`
		Lessons  int        `json:"lessons"`
		Minutes  int        `json:"minutes"`
		IssuedAt time.Time  `json:"issued_at"`
		Revoked  *time.Time `json:"revoked_at"`
	}
	if err := dbJSON(sqlCertByCode, &c, code); err != nil {
		logWarn("certificate: lookup " + hostCode(err))
		return unavailable()
	}
	if c == nil {
		return notFound()
	}
	if c.Revoked != nil {
		return noticePage(http.StatusGone, "Certificate no longer valid",
			"This certificate was withdrawn because the course order behind it was refunded.", "")
	}
	base, _ := siteBase()
	d := certData{
		Issuer: certIssuer(cfg, siteTitle, base),
		Name:   oneLine(c.Name),
		Title:  oneLine(c.Title),
		Check:  base + "/p/members/verify?c=" + showCode(code),
		New:    first(r.Query["new"]) == "1",
	}
	if d.Name == "" {
		d.Name = "this student"
	}
	d.Share = d.Check
	d.Facts = certFacts(c.Lessons, c.Minutes, c.IssuedAt)
	var buf bytes.Buffer
	if err := certTmpl.Execute(&buf, d); err != nil {
		return plain(http.StatusInternalServerError, "unavailable")
	}
	return sdk.HTTPResponse{
		Status: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":  "text/html; charset=utf-8",
			"Cache-Control": "no-store, private",
		},
		Body: buf.String(),
	}
}

// siteTitle is the site name from site.info, "" when the host cannot say (an
// older host answers phase_denied outside a run).
func siteTitle() string {
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err != nil {
		logWarn("certificate: site " + hostCode(err))
		return ""
	}
	return info.Title
}

// certIssuer names who issues the certificate: the sender name (the owner's
// override), else the site name, else the site host, else a neutral word. It
// is read at view time, not stored.
func certIssuer(cfg settings, title func() string, base string) string {
	if n := oneLine(cfg.SenderName); n != "" {
		return n
	}
	if n := oneLine(title()); n != "" {
		return n
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return u.Host
	}
	return "This site"
}

// certFacts is "12 lessons · 3 h 40 min · 2 January 2006"; no minutes part
// when none are known.
func certFacts(lessons, minutes int, at time.Time) string {
	s := strconv.Itoa(lessons) + " lesson"
	if lessons != 1 {
		s += "s"
	}
	if minutes > 0 {
		if h := minutes / 60; h > 0 {
			s += fmt.Sprintf(" · %d h %d min", h, minutes%60)
		} else {
			s += fmt.Sprintf(" · %d min", minutes)
		}
	}
	return s + " · " + at.UTC().Format(courseDateLayout)
}
