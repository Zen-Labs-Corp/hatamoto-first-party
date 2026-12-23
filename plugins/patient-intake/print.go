package main

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// printTmpl is the standalone print page. The admin page fetches it through
// the bridge and keeps only the children of <main>: headings, paragraphs,
// divs, strong and span.
var printTmpl = template.Must(template.New("print").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="robots" content="noindex"><title>Form {{.ID}}</title>
<style>body{font:14px/1.5 system-ui,sans-serif;margin:0;padding:24px;color:#1b1b1f;background:#fff}main{max-width:720px;margin:0 auto}
h1{font-size:1.2rem;margin:0 0 4px}h2{font-size:1rem;margin:16px 0 4px}p{margin:2px 0}.note{color:#666}@media print{body{padding:0}}</style>
</head><body><main>
<h1>{{.Name}}</h1>
<p>{{with .Born}}born {{.}} · {{end}}{{.When}}{{with .BookingRef}} · booking {{.}}{{end}} · {{.Form}}</p>
{{range .Steps}}<h2>{{.Title}}</h2>{{range .Answers}}<p><strong>{{.Label}}</strong> {{.Value}}{{if .Flagged}} <span class="flag">(flag)</span>{{end}}</p>{{end}}{{end}}
{{with .Consents}}<p>Consents {{.}}</p>{{end}}
<p class="note">Printed {{.PrintedAt}}. Every open is logged; the log never holds answers.</p>
</main></body></html>`))

// printView is what printTmpl shows.
type printView struct {
	ID         int64
	Name       string
	Born       string
	When       string
	BookingRef string
	Form       string
	Steps      []stepView
	Consents   string
	PrintedAt  string
}

// birthText formats a YYYY-MM-DD date as DD/MM/YYYY; anything else is kept.
func birthText(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return t.Format("02/01/2006")
}

// consentsText lists the consents as "Treatment v3, Privacy v2 · typed "Sam"
// 9 Jan 19:42" (the first typed name and its time).
func consentsText(list []consentView, loc *time.Location) string {
	if len(list) == 0 {
		return ""
	}
	titles := make([]string, len(list))
	for i, c := range list {
		titles[i] = fmt.Sprintf("%s v%d", c.Title, c.Version)
	}
	s := strings.Join(titles, ", ")
	if c := list[0]; c.TypedName != "" {
		s += fmt.Sprintf(" · typed %q %s", c.TypedName, c.SignedAt.In(loc).Format("2 Jan 15:04"))
		if c.Signer == "guardian" && c.GuardianName != "" {
			s += fmt.Sprintf(" · guardian %q", c.GuardianName)
		}
	}
	return s
}

// servePrint answers the print page of one submitted response for a reader.
// The log row is written before any answer is opened.
func servePrint(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res, ok := readerGate(r.User); !ok {
		return res
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	rec, err := loadLogged(id, r.User, "print")
	if err != nil {
		logLine("print failed code=" + hostCode(err))
		return unavailable()
	}
	if rec == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	opened, _ := openSteps(rec.ID, rec.Saved)
	loc := siteLocation()
	v := printView{
		ID: rec.ID, Name: rec.Name, Born: birthText(birthDateOf(rec.Def, opened)), BookingRef: rec.BookingRef, Form: rec.Form,
		Steps: answerSteps(rec.Def, opened), Consents: consentsText(rec.Consents, loc), PrintedAt: whenText(rec.OpenedAt, loc),
	}
	switch {
	case rec.AppointmentAt != nil:
		v.When = whenText(*rec.AppointmentAt, loc)
	case rec.SubmittedAt != nil:
		v.When = "submitted " + whenText(*rec.SubmittedAt, loc) + " · no appointment"
	}
	return printPage(v)
}

// printPage renders v as a standalone HTML document that no browser or proxy
// keeps.
func printPage(v printView) sdk.HTTPResponse {
	var buf bytes.Buffer
	if err := printTmpl.Execute(&buf, v); err != nil {
		return unavailable()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store, private"}}
}
