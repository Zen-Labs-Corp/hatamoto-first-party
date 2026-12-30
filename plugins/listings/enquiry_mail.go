package main

import (
	"bytes"
	"errors"
	"html/template"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxSubject    = 200
	maxMessage    = 2000
	maxFieldText  = 200
	fallbackTitle = "your site"
)

// Field names of the kit's enquiry form (decision 15); other fields are ignored.
const (
	fieldName     = "name"
	fieldEmail    = "email"
	fieldPhone    = "phone"
	fieldMessage  = "message"
	fieldKind     = "kind"
	fieldTimes    = "preferred_times"
	fieldPosition = "position"

	kindViewing = "viewing"
	kindInfo    = "info"
	kindOffer   = "offer"
)

// Mail statuses kept on the row.
const (
	statusSent     = "sent"
	statusNone     = "none"
	statusFailed   = "failed"
	statusLimited  = "rate_limited"
	statusNoMailer = "unavailable"
)

// outMail is one message, ready for mail.send.
// capBytes trims s to at most n bytes on a rune boundary; core counts the
// subject in bytes.
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

type outMail struct {
	To, Subject, Text, HTML string
	Headers                 map[string]string // List-Unsubscribe and List-Unsubscribe-Post (the mail.send allowlist)
}

// sendMail sends one message to one recipient. The subject is one line. The
// host takes to, subject, text and html, and headers only when there are any:
// no reply-to, no from. Every message is private: a host on SDK 0.36+ keeps the
// body out of its email log and masks the recipients. The subject stays in the
// log, so it never carries what a visitor typed.
func sendMail(m outMail) error {
	args := map[string]any{
		"to":      []string{m.To},
		"subject": capBytes(plainText(m.Subject, false), maxSubject),
		"text":    m.Text,
		"html":    m.HTML,
		"private": true,
	}
	if len(m.Headers) > 0 {
		args["headers"] = m.Headers
	}
	return callHost(sdk.FnMailSend, args, nil)
}

// mailCode maps a mail.send result to the status kept on the row.
func mailCode(err error) string {
	switch {
	case err == nil:
		return statusSent
	case hostCode(err, sdk.ErrUnavailable):
		return statusNoMailer
	case hostCode(err, sdk.ErrRateLimited):
		return statusLimited
	}
	return statusFailed
}

// logMailStep writes one warning with the step and the host error code only.
func logMailStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	logLine("listings mail " + step + " failed: " + code)
}

// mailStatus is what the hook reports for the row.
// Submitter is the status of the mail to the submitter alone ("" when none was
// sent); Staff also covers it.
type mailStatus struct{ Staff, Reply, Submitter string }

// worse picks the more serious of two mail statuses.
func worse(a, b string) string {
	rank := map[string]int{"": 0, statusSent: 1, statusNoMailer: 2, statusLimited: 3, statusFailed: 4}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// sendEnquiryMails sends the staff mail, the owner copy and the auto-reply. The
// staff recipient comes from routeFor only; the enquirer's own address is used
// for the reply and nothing else. instant is false only for a submitter in
// daily mode: the cron mails that response later.
func sendEnquiryMails(s settings, rt route, e *entryRef, kind string, ev sdk.FormSubmittedEvent, instant bool) mailStatus {
	var st mailStatus
	// site names the site in a staff mail about no entry; read only when one is built.
	site := func() string {
		if e == nil {
			return siteName("")
		}
		return ""
	}
	staff := func(m outMail, step string) {
		err := sendMail(m)
		if err != nil {
			logMailStep(step, err)
		}
		st.Staff = worse(st.Staff, mailCode(err))
	}
	switch {
	case rt.Kind == "submitter":
		sendSubmitterMails(s, rt, e, kind, ev, instant, &st, staff)
	case rt.Kind == "contributors":
		name := site()
		text, html := staffBody(s, e, kind, ev, name)
		subject := staffSubject(s, kind, e, name)
		for _, to := range rt.Managers {
			staff(outMail{To: to, Subject: subject, Text: text, HTML: html}, "manager")
		}
	case rt.To == "":
		st.Staff = statusNone
	default:
		name := site()
		text, html := staffBody(s, e, kind, ev, name)
		m := outMail{To: rt.To, Subject: staffSubject(s, kind, e, name), Text: text, HTML: html}
		staff(m, "staff")
		if rt.Kind == "contact" && s.OwnerCopy && s.OwnerEmail != "" && !strings.EqualFold(s.OwnerEmail, rt.To) {
			m.To, m.Subject = s.OwnerEmail, "Copy: "+m.Subject
			staff(m, "owner copy")
		}
	}
	to := fieldText(ev.Fields, fieldEmail, false, maxEmail)
	if !validEmail(to) {
		st.Reply = statusNone
		return st
	}
	if rt.Kind != "submitter" && !replyAllowed(to) {
		st.Reply = statusLimited
		return st
	}
	subject, text, html := replyBodyFor(s, e, kind)
	if rt.Kind == "submitter" {
		subject, text, html = responseReply(s, e, kind)
	}
	err := sendMail(outMail{To: to, Subject: subject, Text: text, HTML: html})
	if err != nil {
		logMailStep("reply", err)
	}
	st.Reply = mailCode(err)
	return st
}

const (
	replyCapPerDay = 3
	replyCapPrefix = "reply:"
	replyCapTTL    = 2 * 24 * 3600
)

// replyAllowed counts one auto-reply to addr's mailbox today (plus-aliases
// count as one) and reports false once the cap is reached. Only the buyer
// reply is capped: a submitter's confirmation is not, since applying to
// several posts in a day is normal. A secret or kv error allows the reply (fail open). The count
// is read then written, so a burst across instances can pass the cap by a few.
func replyAllowed(addr string) bool {
	k, err := hmacSecret()
	if err != nil {
		return true
	}
	key := replyCapPrefix + now().UTC().Format("2006-01-02") + ":" + keyedHash(k, "reply", mailboxForm(addr))
	var n int
	if _, err := kvGet(key, &n); err != nil {
		return true
	}
	if n >= replyCapPerDay {
		return false
	}
	_ = kvSetTTL(key, n+1, replyCapTTL)
	return true
}

// entryTitle is the entry name, with the town when the entry has one
// and the name does not already contain it.
func entryTitle(s settings, e *entryRef) string {
	if e == nil || plainText(e.Name, false) == "" {
		return fallbackTitle
	}
	t := capRunes(plainText(e.Name, false), maxFieldText)
	town := plainText(attrText(e.Attributes[s.attr("town_attr")]), false)
	if town != "" && !strings.Contains(strings.ToLower(t), strings.ToLower(strings.TrimSpace(town))) {
		t += ", " + town
	}
	return t
}

// subjectLabel is the kind word of a staff subject. Only kinds the plugin knows
// (its own and replyKinds) are named; any other kind can come from a visitor and
// the subject stays in the host log, so it reads "Enquiry".
func subjectLabel(s settings, kind string) string {
	switch kind {
	case kindViewing:
		return s.VisitLabel + " request"
	case kindInfo:
		return "Question"
	case kindOffer:
		return "Offer"
	}
	if slices.Contains(replyKinds, kind) {
		return kindTitle(kind)
	}
	return "Enquiry"
}

// leadTitle is what a staff mail is about: the entry, else the site name, else "".
func leadTitle(s settings, e *entryRef, site string) string {
	if e != nil && plainText(e.Name, false) != "" {
		return entryTitle(s, e)
	}
	return site
}

func staffSubject(s settings, kind string, e *entryRef, site string) string {
	l := subjectLabel(s, kind)
	if t := leadTitle(s, e, site); t != "" {
		return l + ": " + t
	}
	return l
}

func kindLabel(s settings, kind string) string {
	switch kind {
	case kindViewing:
		return s.VisitLabel
	case kindInfo:
		return "Question"
	case kindOffer:
		return "Offer"
	}
	return kindTitle(kind)
}

const maxExtraFields = 30

var fieldKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// mailedElsewhere are the answers staffBody shows on their own or never mails.
var mailedElsewhere = map[string]bool{
	fieldName: true, fieldEmail: true, fieldPhone: true, fieldMessage: true,
	fieldKind: true, fieldTimes: true, fieldPosition: true, "consent": true,
}

// extraRows is every other text answer, sorted by key, at most 30, each capped
// at maxFieldText; file answers are only counted. The keys in skip are left
// out (the answer already shown as the message).
func extraRows(fields map[string]any, skip ...string) []labelled {
	var rows []labelled
	files := 0
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if mailedElsewhere[k] || slices.Contains(skip, k) || !fieldKeyRe.MatchString(k) {
			continue
		}
		files += fileCount(fields[k])
		if len(rows) >= maxExtraFields {
			continue
		}
		if v := fieldText(fields, k, false, maxFieldText); v != "" {
			rows = append(rows, labelled{kindTitle(k), v})
		}
	}
	if files > 0 {
		rows = append(rows, labelled{"Files", strconv.Itoa(files) + " attached"})
	}
	return rows
}

// fileCount counts file answers: objects with a string "id", or lists of them.
func fileCount(v any) int {
	switch x := v.(type) {
	case map[string]any:
		if id, ok := x["id"].(string); ok && id != "" {
			return 1
		}
	case []any:
		n := 0
		for _, e := range x {
			n += fileCount(e)
		}
		return n
	}
	return 0
}

type labelled struct{ Label, Value string }

// staffBody lists what the enquirer sent. mail.send has no reply-to, so the
// body says where to answer.
func staffBody(s settings, e *entryRef, kind string, ev sdk.FormSubmittedEvent, site string) (text, html string) {
	c := cardOf(s, e)
	title := leadTitle(s, e, site)
	if title == "" {
		title = subjectLabel(s, kind)
	}
	var rows []labelled
	add := func(label, key string) string {
		v := fieldText(ev.Fields, key, false, maxFieldText)
		if v != "" {
			rows = append(rows, labelled{label, v})
		}
		return v
	}
	if k := kindLabel(s, kind); k != "" {
		rows = append(rows, labelled{"Type", k})
	}
	add("Name", fieldName)
	email := add("Email", fieldEmail)
	add("Phone", fieldPhone)
	add("Preferred times", fieldTimes)
	add("Position", fieldPosition)
	rows = append(rows, extraRows(ev.Fields)...)
	message := fieldText(ev.Fields, fieldMessage, true, maxMessage)
	reply := ""
	if validEmail(email) {
		reply = "Reply to the enquirer at " + email + " (this message has no reply-to)."
	}
	id := capRunes(plainText(ev.SubmissionID, false), maxRefID)

	var b strings.Builder
	b.WriteString(title + "\n")
	if c.Link != "" {
		b.WriteString(c.Link + "\n")
	}
	b.WriteString("\n")
	for _, r := range rows {
		b.WriteString(r.Label + ": " + r.Value + "\n")
	}
	if message != "" {
		b.WriteString("\nMessage:\n" + message + "\n")
	}
	if reply != "" {
		b.WriteString("\n" + reply + "\n")
	}
	b.WriteString("Submission id: " + id + "\n")

	data := struct {
		Title, Link, Message, Reply, ID string
		Rows                            []labelled
	}{title, c.Link, message, reply, id, rows}
	return b.String(), render(staffTmpl, data)
}

var staffTmpl = template.Must(template.New("staff").Parse(
	`<p><strong>{{if .Link}}<a href="{{.Link}}">{{.Title}}</a>{{else}}{{.Title}}{{end}}</strong></p>` +
		`<table>{{range .Rows}}<tr><td>{{.Label}}</td><td>{{.Value}}</td></tr>{{end}}</table>` +
		`{{if .Message}}<p>Message:</p><p style="white-space:pre-wrap">{{.Message}}</p>{{end}}` +
		`{{if .Reply}}<p>{{.Reply}}</p>{{end}}<p>Submission id: {{.ID}}</p>`))

var replyTmpl = template.Must(template.New("reply").Parse(
	`<p>{{.Intro}}</p>` +
		`<div>{{if .Photo}}<p><img src="{{.Photo}}" alt="" width="320"></p>{{end}}` +
		`<p><strong>{{if .Link}}<a href="{{.Link}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</strong>` +
		`{{if .Price}}<br>{{.Price}}{{end}}{{if .Address}}<br>{{.Address}}{{end}}</p></div>`))

func render(t *template.Template, data any) string {
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return ""
	}
	return buf.String()
}

// replyBody is the auto-reply of the default text.
func replyBody(s settings, e *entryRef) (subject, text, html string) {
	return replyBodyFor(s, e, "")
}

// replyBodyFor is the auto-reply of one kind: the owner's text for the kind,
// then the entry card. Nothing the enquirer typed is echoed, so the form
// cannot be used to relay text.
func replyBodyFor(s settings, e *entryRef, kind string) (subject, text, html string) {
	c := cardOf(s, e)
	intro := s.replyText(kind)
	var b strings.Builder
	b.WriteString(intro + "\n\n")
	b.WriteString(c.Name + "\n")
	for _, v := range []string{c.Price, c.Address, c.Link} {
		if v != "" {
			b.WriteString(v + "\n")
		}
	}
	data := struct {
		card
		Intro string
	}{c, intro}
	return "Thanks, we have your request", b.String(), render(replyTmpl, data)
}

// card is the entry as shown in the auto-reply.
type card struct{ Photo, Name, Company, Price, Address, Link string }

func cardOf(s settings, e *entryRef) card {
	if e == nil {
		return card{Name: fallbackTitle}
	}
	c := card{Name: capRunes(plainText(e.Name, false), maxFieldText)}
	if c.Name == "" {
		c.Name = fallbackTitle
	}
	if m := priceMinor(e.Attributes[s.attr("price_attr")]); m != nil {
		c.Price = formatPrice(*m, s.Currency)
	}
	// The mail may go to an address nobody verified: an entry that keeps its
	// location at area precision shows the town only.
	keys := []string{"town_attr"}
	if precisionOf(e.Attributes, s) == "exact" {
		keys = []string{"address_line_attr", "town_attr", "postcode_attr"}
	}
	var parts []string
	for _, k := range keys {
		if v := plainText(attrText(e.Attributes[s.attr(k)]), false); v != "" {
			parts = append(parts, v)
		}
	}
	c.Address = strings.Join(parts, ", ")
	if strings.HasPrefix(e.URL, "https://") || strings.HasPrefix(e.URL, "http://") {
		c.Link = e.URL
	}
	if g, ok := e.Attributes["gallery"].([]any); ok && len(g) > 0 {
		if p, ok := g[0].(string); ok {
			c.Photo = photoURL(p, e.URL)
		}
	}
	return c
}

// photoURL accepts an https URL as is and a site path made absolute with the
// entry's origin; anything else (a media id) gives no photo.
func photoURL(p, entryURL string) string {
	p = strings.TrimSpace(p)
	switch {
	case strings.HasPrefix(p, "https://"):
		if u, err := url.Parse(p); err == nil && u.Host != "" {
			return p
		}
	case strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//"):
		if o := originOf(entryURL); o != "" {
			return o + p
		}
	}
	return ""
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// formatPrice shows minor units with thousands grouping, a symbol for GBP, EUR
// and USD and the code as prefix otherwise. Cents appear only when not zero.
func formatPrice(minor int64, currency string) string {
	units := strconv.FormatInt(minor/100, 10)
	var grouped []byte
	for i := range units {
		if i > 0 && (len(units)-i)%3 == 0 {
			grouped = append(grouped, ',')
		}
		grouped = append(grouped, units[i])
	}
	out := string(grouped)
	if c := minor % 100; c != 0 {
		out += "." + (strconv.FormatInt(100+c, 10))[1:]
	}
	return priceSymbol(currency) + out
}

// priceSymbol is the sign of GBP, EUR and USD, else the code and a space.
func priceSymbol(currency string) string {
	switch currency {
	case "GBP":
		return "£"
	case "EUR":
		return "€"
	case "USD":
		return "$"
	}
	return currency + " "
}
