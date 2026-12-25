package main

import (
	"html/template"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// orgNameAttr is the entry attribute that names the organisation in the
// applicant's auto-reply (D12).
const orgNameAttr = "company_name"

const maxOrgName = 80

const (
	linkDateLayout = "2 Jan 2006"
	dashboardLine  = "Open the response in your dashboard to download the file."
	ownerFileLine  = "The file is in the admin under Forms."
	freshLinkLine  = "After that, open the response in your dashboard to get a fresh one."
)

// responseLink is one minted file link as shown in a mail. The label holds the
// field title, the kind and the size, never the file name.
type responseLink struct{ Label, URL, Until string }

// responseLinkFor builds the mail line of a minted link.
func responseLinkFor(a fileAnswer, l fileLink) responseLink {
	detail := fileKind(a.Type)
	if size := fileSizeText(a.Size); size != "" {
		detail += ", " + size
	}
	word := strings.ToLower(kindTitle(a.Field))
	if len(a.Field) <= 3 {
		word = strings.ToUpper(a.Field)
	}
	return responseLink{
		Label: "Download " + word + " (" + detail + ")",
		URL:   l.URL,
		Until: l.Expires.UTC().Format(linkDateLayout),
	}
}

// responseSection is one response as a block of a mail.
type responseSection struct {
	Title, Link, Message, Reply string
	Rows                        []labelled
	Links                       []responseLink
	Until, LinkNote             string
	Failed, Owner               bool
}

// digestItem is one response in a digest mail.
type digestItem struct {
	Entry  *entryRef
	Fields map[string]any
	Links  []responseLink
	Failed int // file answers that got no link
}

func sectionOf(s settings, it digestItem) responseSection {
	var rows []labelled
	add := func(label, key string) string {
		v := fieldText(it.Fields, key, false, maxFieldText)
		if v != "" {
			rows = append(rows, labelled{label, v})
		}
		return v
	}
	add("Name", fieldName)
	email := add("Email", fieldEmail)
	add("Phone", fieldPhone)
	message, shown := fieldText(it.Fields, fieldMessage, true, maxMessage), ""
	if message == "" {
		message, shown = fieldText(it.Fields, "note", true, maxMessage), "note"
	}
	for _, r := range extraRows(it.Fields, shown) {
		if r.Label == "Files" && strings.HasSuffix(r.Value, " attached") {
			continue
		}
		rows = append(rows, r)
	}
	sec := responseSection{
		Title:   entryTitle(s, it.Entry),
		Link:    cardOf(s, it.Entry).Link,
		Rows:    rows,
		Message: message,
		Links:   it.Links,
		Failed:  it.Failed > 0,
	}
	if validEmail(email) {
		name := fieldText(it.Fields, fieldName, false, maxFieldText)
		if name == "" {
			name = "the applicant"
		}
		sec.Reply = "Reply to " + email + " to write to " + name + "."
	}
	if len(it.Links) > 0 {
		sec.Until = it.Links[0].Until
		sec.LinkNote = "This link works until " + sec.Until + " (UTC). " + freshLinkLine
		if len(it.Links) > 1 {
			sec.LinkNote = "These links work until " + sec.Until + " (UTC). " + freshLinkLine
		}
	}
	return sec
}

// failedLine says where the file is when the mail holds no link to it. The
// owner copy goes to the site owner, who has no contributor dashboard.
func (sec responseSection) failedLine() string {
	if sec.Owner {
		return ownerFileLine
	}
	return dashboardLine
}

// FailedLine is failedLine for the templates.
func (sec responseSection) FailedLine() string { return sec.failedLine() }

func (sec responseSection) text() string {
	var b strings.Builder
	b.WriteString(sec.Title + "\n")
	if sec.Link != "" {
		b.WriteString(sec.Link + "\n")
	}
	b.WriteString("\n")
	for _, r := range sec.Rows {
		b.WriteString(r.Label + ": " + r.Value + "\n")
	}
	if sec.Message != "" {
		b.WriteString("\nMessage:\n" + sec.Message + "\n")
	}
	if len(sec.Links) > 0 {
		b.WriteString("\n")
		for _, l := range sec.Links {
			b.WriteString(l.Label + ": " + l.URL + "\n")
		}
		b.WriteString(sec.LinkNote + "\n")
	}
	if sec.Failed {
		b.WriteString("\n" + sec.failedLine() + "\n")
	}
	if sec.Reply != "" {
		b.WriteString("\n" + sec.Reply + "\n")
	}
	return b.String()
}

const sectionTmpl = `{{define "section"}}<p><strong>{{if .Link}}<a href="{{.Link}}">{{.Title}}</a>{{else}}{{.Title}}{{end}}</strong></p>` +
	`<table>{{range .Rows}}<tr><td>{{.Label}}</td><td>{{.Value}}</td></tr>{{end}}</table>` +
	`{{if .Message}}<p>Message:</p><p style="white-space:pre-wrap">{{.Message}}</p>{{end}}` +
	`{{if .Links}}<p>{{range .Links}}<a href="{{.URL}}">{{.Label}}</a><br>{{end}}{{.LinkNote}}</p>{{end}}` +
	`{{if .Failed}}<p>{{.FailedLine}}</p>{{end}}` +
	`{{if .Reply}}<p>{{.Reply}}</p>{{end}}{{end}}`

var responseTmpl = template.Must(template.Must(template.New("response").Parse(sectionTmpl)).Parse(
	`{{template "section" .Section}}{{if .Dash}}<p><a href="{{.Dash}}">Open your dashboard</a></p>{{end}}`))

var digestTmpl = template.Must(template.Must(template.New("digest").Parse(sectionTmpl)).Parse(
	`{{range .Sections}}{{template "section" .}}<hr>{{end}}{{if .Dash}}<p><a href="{{.Dash}}">Open your dashboard</a></p>{{end}}`))

// responseBody is the mail to the submitter for one response: the answers, one
// link per file answer with the day it stops working, and where to answer.
// mail.send has no reply-to, so the body names the applicant's address (D5).
// failed counts the file answers that got no link; dash is the dashboard URL
// or "".
func responseBody(s settings, e *entryRef, ev sdk.FormSubmittedEvent, links []responseLink, failed int, dash string) (subject, text, html string) {
	return responseBodyOf(sectionOf(s, digestItem{Entry: e, Fields: ev.Fields, Links: links, Failed: failed}), s, e, dash)
}

// ownerCopyBody is the owner copy: no file link and no dashboard link, only a
// line saying the file is in the admin.
func ownerCopyBody(s settings, e *entryRef, ev sdk.FormSubmittedEvent, failed int) (subject, text, html string) {
	sec := sectionOf(s, digestItem{Entry: e, Fields: ev.Fields, Failed: failed})
	sec.Owner = true
	return responseBodyOf(sec, s, e, "")
}

func responseBodyOf(sec responseSection, s settings, e *entryRef, dash string) (subject, text, html string) {
	text = sec.text()
	if dash != "" {
		text += "\nDashboard: " + dash + "\n"
	}
	html = render(responseTmpl, struct {
		Section responseSection
		Dash    string
	}{sec, safeURL(dash)})
	return "New response: " + entryTitle(s, e), text, html
}

// digestBody is one mail with a section per response, in the order given.
func digestBody(s settings, items []digestItem, dash string) (subject, text, html string) {
	secs := make([]responseSection, 0, len(items))
	var b strings.Builder
	for i, it := range items {
		sec := sectionOf(s, it)
		secs = append(secs, sec)
		if i > 0 {
			b.WriteString("\n----\n\n")
		}
		b.WriteString(sec.text())
	}
	if dash != "" {
		b.WriteString("\nDashboard: " + dash + "\n")
	}
	html = render(digestTmpl, struct {
		Sections []responseSection
		Dash     string
	}{secs, safeURL(dash)})
	subject = strconv.Itoa(len(items)) + " new responses"
	if len(items) == 1 {
		subject = "1 new response"
	}
	return subject, b.String(), html
}

// safeURL keeps an http(s) URL and drops anything else.
func safeURL(u string) string {
	if originOf(u) == "" {
		return ""
	}
	return u
}

// orgName is the organisation named in the auto-reply: the entry's
// company_name attribute when set, else the entry title.
func orgName(s settings, e *entryRef) string {
	if e != nil {
		if v := capRunes(plainText(attrText(e.Attributes[orgNameAttr]), false), maxOrgName); v != "" {
			return v
		}
	}
	return entryTitle(s, e)
}

var responseReplyTmpl = template.Must(template.New("response-reply").Parse(
	`<p>{{.Intro}}</p><p>{{.Body}}</p>` +
		`<div>{{if .Photo}}<p><img src="{{.Photo}}" alt="" width="320"></p>{{end}}` +
		`<p><strong>{{if .Link}}<a href="{{.Link}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</strong>` +
		`{{if .Price}}<br>{{.Price}}{{end}}{{if .Address}}<br>{{.Address}}{{end}}</p></div>`))

// responseReply is the applicant's auto-reply. It names the organisation and
// the entry and echoes nothing the sender typed.
func responseReply(s settings, e *entryRef, kind string) (subject, text, html string) {
	c := cardOf(s, e)
	subject = "Your message was sent"
	intro := "Your message about " + entryTitle(s, e) + " was sent to " + orgName(s, e) + "."
	if kind == kindApplication {
		subject = "Your application was sent"
		intro = "Your application for " + entryTitle(s, e) + " was sent to " + orgName(s, e) + "."
	}
	body := s.replyText(kind)
	var b strings.Builder
	b.WriteString(intro + "\n\n" + body + "\n\n" + c.Name + "\n")
	for _, v := range []string{c.Price, c.Address, c.Link} {
		if v != "" {
			b.WriteString(v + "\n")
		}
	}
	data := struct {
		card
		Intro, Body string
	}{c, intro, body}
	return subject, b.String(), render(responseReplyTmpl, data)
}

// mintResponseLinks mints a link for each of the first maxLinksPerMail file
// answers. failed counts the file answers left without one.
func mintResponseLinks(e *entryRef, ev sdk.FormSubmittedEvent) (links []responseLink, failed int) {
	all := fileAnswers(ev.Fields, maxFileAnswers)
	origin := ""
	if e != nil {
		origin = originOf(e.URL)
	}
	for i, a := range all {
		if i >= maxLinksPerMail {
			failed++
			continue
		}
		l, err := mintFileLink(ev.SubmissionID, a.Field, origin)
		if err != nil {
			logMailStep("file link", err)
			failed++
			continue
		}
		links = append(links, responseLinkFor(a, l))
	}
	return links, failed
}

// maxFileAnswers bounds the file answers counted for the "no link" line.
const maxFileAnswers = 30

// dashboardURL is the link to the contributor dashboard, "" when unknown.
func dashboardURL() string {
	path, origin := dashLookup()
	if path == "" || origin == "" {
		return ""
	}
	return origin + path
}

// sendSubmitterMails sends the mail of a response routed to a submitter: the
// submitter's own mail (instant only), the other managers' staff mail and the
// owner copy. The owner copy is instant whatever the submitter's mode (D15). It carries no
// file link: the owner copy goes to an inbox the submitter does not control, so
// it says the file is in the admin instead of holding a live link to the file, and has no dashboard link: the owner is not a contributor. Links
// are minted only for the submitter's own instant mail.
func sendSubmitterMails(s settings, rt route, e *entryRef, kind string, ev sdk.FormSubmittedEvent, instant bool, st *mailStatus, staff func(outMail, string)) {
	copyTo := ""
	if s.OwnerCopy && s.OwnerEmail != "" && !strings.EqualFold(s.OwnerEmail, rt.To) {
		copyTo = s.OwnerEmail
	}
	var links []responseLink
	failed, dash := 0, dashboardURL()
	if instant {
		links, failed = mintResponseLinks(e, ev)
		subject, text, html := responseBody(s, e, ev, links, failed, dash)
		err := sendMail(outMail{To: rt.To, Subject: subject, Text: text, HTML: html})
		if err != nil {
			logMailStep("submitter", err)
		}
		st.Submitter = mailCode(err)
		st.Staff = worse(st.Staff, st.Submitter)
	}
	if len(rt.Managers) > 0 {
		text, html := staffBody(s, e, kind, ev, "")
		subject := staffSubject(s, kind, e, "")
		for _, to := range rt.Managers {
			staff(outMail{To: to, Subject: subject, Text: text, HTML: html}, "manager")
		}
	}
	if copyTo != "" {
		subject, text, html := ownerCopyBody(s, e, ev, len(fileAnswers(ev.Fields, maxFileAnswers)))
		staff(outMail{To: copyTo, Subject: "Copy: " + subject, Text: text, HTML: html}, "owner copy")
	}
}
