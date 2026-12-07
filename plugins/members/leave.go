package main

import (
	"bytes"
	"html/template"
	"net/http"

	"hatamoto.dev/sdk"
)

// leaveData is a page the member lands on when the plugin sends them to
// Stripe or cannot. The route CSP is a sandbox without script, so a page has
// no form and no script; the action is a link.
type leaveData struct {
	Title, Line, Label string
	Href               string
}

var leaveTmpl = template.Must(template.New("leave").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;margin:0;padding:24px;background:#f6f6f7;color:#1b1b1f}
main{max-width:440px;margin:0 auto;background:#fff;border-radius:12px;padding:24px;box-shadow:0 1px 4px rgba(0,0,0,.12)}
h1{font-size:1.4rem;margin:0 0 12px}
a{color:#0b5fff}.btn{display:inline-block;margin:8px 8px 0 0;padding:8px 14px;border-radius:8px;background:#0b5fff;color:#fff;text-decoration:none}
</style></head><body><main>
<h1>{{.Title}}</h1>
<p>{{.Line}}</p>
{{if .Href}}<a class="btn" href="{{.Href}}">{{.Label}}</a>
{{end}}</main></body></html>
`))

// leavePage answers 200 with one link. The caller has already validated href
// (checkoutURLOK, portalURLOK or a same-site path).
func leavePage(title, line, href, label string) sdk.HTTPResponse {
	return leaveReply(http.StatusOK, leaveData{Title: title, Line: line, Href: href, Label: label})
}

// noticePage answers with a heading and a line, and a way back when backHref
// is set (a same-site path).
func noticePage(status int, title, line, backHref string) sdk.HTTPResponse {
	return leaveReply(status, leaveData{Title: title, Line: line, Href: backHref, Label: "Go back"})
}

// leaveReply renders a page. It is never cached or shared.
func leaveReply(status int, d leaveData) sdk.HTTPResponse {
	var buf bytes.Buffer
	if err := leaveTmpl.Execute(&buf, d); err != nil {
		return plain(http.StatusInternalServerError, "unavailable")
	}
	return sdk.HTTPResponse{
		Status: status,
		Headers: map[string]string{
			"Content-Type":  "text/html; charset=utf-8",
			"Cache-Control": "no-store, private",
		},
		Body: buf.String(),
	}
}
