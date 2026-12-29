package main

import (
	"errors"
	"html"
	"net/http"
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

// siteNotReady is the public answer while the site address is unknown: a clear
// 503 that says what is missing, where a plain "try again later" would hide it
// from the owner for weeks. It is logged so the owner finds it in the log.
func siteNotReady(step string) sdk.HTTPResponse {
	logWarn(step + ": site address unknown")
	return noticePage(http.StatusServiceUnavailable, "This site is not ready",
		"This site has no public address set yet, so it cannot send sign-in links or take orders. Please tell the site owner to set the Site address in Settings.", "")
}

// foreignOrigin reports whether the request carries an Origin whose host is
// not the site's own. Browsers send Origin on every cross-origin form post, so
// this is the CSRF check of the forms that sit on cached pages and have no
// session to hold a token. Only the host is compared (lowercased, default port
// dropped): the stored site address can say http while a CDN serves https.
// A request with no Origin (a plain client, an older browser) passes, and so
// does "null": browsers send it for privacy-redirected and some same-site
// posts, and refusing it locked out real sign-ins. A refusal is logged.
func foreignOrigin(r sdk.HTTPRequest, origin string) bool {
	o := headerValue(r.Headers, "origin")
	if o == "" || o == "null" {
		return false
	}
	got, want := originHost(o), originHost(origin)
	if got != "" && got == want {
		return false
	}
	logWarn("origin refused: got " + oneLine(o) + ", expected " + origin)
	return true
}

// originHost returns the lowercase punycode host of an origin without a
// default port, or "" when it cannot be read: a site address stored as
// bücher.example and the xn--bcher-kva.example a browser sends match.
func originHost(origin string) string {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" {
		return ""
	}
	host := asciiHost(u.Hostname())
	if host == "" {
		return ""
	}
	if port := u.Port(); port != "" && port != "80" && port != "443" {
		return host + ":" + port
	}
	return host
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
