package main

import (
	"errors"
	"html"
	"net/url"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

var errNoBase = errors.New("site address unknown")

// siteBase returns the origin (scheme and host) of the site. No host function
// gives it outside a run, so it is taken from the URL core fills in on the
// /signin entry.
func siteBase() (string, error) {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"path": "/signin"}, &e); err != nil {
		return "", errNoBase
	}
	u, err := url.Parse(e.URL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errNoBase
	}
	return u.Scheme + "://" + u.Host, nil
}

// foreignOrigin reports whether the request carries an Origin that is not the
// site's own origin. Browsers send Origin on every cross-origin form post, so
// this is the CSRF check of the forms that sit on cached pages and have no
// session to hold a token ("null" from a sandboxed frame is foreign too). A
// request with no Origin (a plain client, an older browser) passes.
func foreignOrigin(r sdk.HTTPRequest, origin string) bool {
	o := headerValue(r.Headers, "origin")
	return o != "" && !strings.EqualFold(o, origin)
}

// crossSite is foreignOrigin against the site's own address. When the address
// is unknown the callers refuse the request anyway, so it answers false then.
func crossSite(r sdk.HTTPRequest) bool {
	origin, err := siteBase()
	return err == nil && foreignOrigin(r, origin)
}

// oneLine trims s and turns control characters into spaces.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// linkHTML is the HTML part of the link mail: the same words as the text part,
// with every value escaped.
func linkHTML(lead, link string, s settings) string {
	var b strings.Builder
	b.WriteString("<p>" + html.EscapeString(lead) + "</p>\n")
	b.WriteString(`<p><a href="` + html.EscapeString(link) + `">` + html.EscapeString(link) + "</a></p>\n")
	b.WriteString("<p>The link works once, for 15 minutes.<br>\nIf you did not ask for it, you can ignore this mail.</p>\n")
	if name := oneLine(s.SenderName); name != "" {
		b.WriteString("<p>" + html.EscapeString(name))
		if rt := oneLine(s.ReplyTo); rt != "" {
			b.WriteString("<br>\nReply to: " + html.EscapeString(rt))
		}
		b.WriteString("</p>\n")
	} else if rt := oneLine(s.ReplyTo); rt != "" {
		b.WriteString("<p>Reply to: " + html.EscapeString(rt) + "</p>\n")
	}
	if addr := strings.TrimSpace(s.PostalAddress); addr != "" {
		b.WriteString("<p><small>" + strings.ReplaceAll(html.EscapeString(addr), "\n", "<br>\n") + "</small></p>\n")
	}
	return b.String()
}

// sendLink mails the confirm or sign-in link. It logs a step and a host error
// code on failure, never the address or the link, and returns the error so a
// caller can stop; callers still answer the visitor the same way.
func sendLink(to, purpose, raw string, s settings) error {
	base, err := siteBase()
	if err != nil {
		logWarn("signin: site address unknown")
		return err
	}
	link := base + "/p/members/verify?t=" + url.QueryEscape(raw)
	subject, lead := "Your sign-in link", "Open this link to sign in:"
	switch purpose {
	case "confirm":
		subject, lead = "Confirm your email", "Open this link to confirm your email address and sign in:"
	case "invoice":
		subject, lead = "Confirm your email to get your invoice", "Open this link to confirm your email address; we then send your membership invoice:"
	case "claim":
		subject, lead = "Start your plan", "Your payment went through. Open this link to sign in and start your plan:"
	}
	var b strings.Builder
	b.WriteString(lead + "\n\n" + link + "\n\n")
	b.WriteString("The link works once, for 15 minutes.\n")
	b.WriteString("If you did not ask for it, you can ignore this mail.\n")
	if name := oneLine(s.SenderName); name != "" {
		b.WriteString("\n" + name + "\n")
	}
	if rt := oneLine(s.ReplyTo); rt != "" {
		b.WriteString("Reply to: " + rt + "\n")
	}
	if addr := strings.TrimSpace(s.PostalAddress); addr != "" {
		b.WriteString("\n-- \n" + addr + "\n")
	}
	err = callHost(sdk.FnMailSend, map[string]any{
		"to":      []string{to},
		"subject": subject,
		"text":    b.String(),
		"html":    linkHTML(lead, link, s),
	}, nil)
	if err != nil {
		logWarn("signin: mail " + hostCode(err))
	}
	return err
}
