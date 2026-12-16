package main

import (
	"html"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// reviewPage renders a small status page of the review routes. The host
// sandbox allows inline style but no script and no form; every value is
// escaped. backHref is a site path or "".
func reviewPage(status int, title string, lines []string, backHref, backText string) sdk.HTTPResponse {
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="robots" content="noindex">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + html.EscapeString(title) + `</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:3rem auto;padding:0 1rem}h1{font-size:1.5rem}</style>
</head>
<body>
<h1>` + html.EscapeString(title) + "</h1>\n")
	for _, l := range lines {
		b.WriteString("<p>" + html.EscapeString(l) + "</p>\n")
	}
	if backHref != "" {
		b.WriteString(`<p><a href="` + html.EscapeString(backHref) + `">` + html.EscapeString(backText) + "</a></p>\n")
	}
	b.WriteString("</body>\n</html>\n")
	return sdk.HTTPResponse{
		Status:  status,
		Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"},
		Body:    b.String(),
	}
}

// reviewUnavailable is the page of a host failure.
func reviewUnavailable() sdk.HTTPResponse {
	return reviewPage(http.StatusServiceUnavailable, "Not available", []string{"This is not available right now. Try again later."}, "", "")
}
