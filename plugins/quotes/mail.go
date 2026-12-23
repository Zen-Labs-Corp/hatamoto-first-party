package main

import (
	"errors"
	"html"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// siteOrigin is the origin visitors reach the site at: the origin of the
// /quote page's url, which the host provides. It is empty when that is not
// known. It is never read from the request: a header the sender controls must
// not decide where a link in a mail points.
func siteOrigin() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": "/quote"}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// quoteMail composes the quote_sent mail. The subject holds no personal data
// and never the token; business may be empty.
func quoteMail(ref, customerName, origin, token string, validUntil time.Time, business string) (subject, text, htmlBody string) {
	subject = "Your quote " + ref
	if business = oneLine(business); business != "" {
		subject += " from " + business
	}
	link := origin + "/quote?t=" + token
	until := validUntil.Format("2 January 2006")
	greeting := "Hello,"
	if first, _, _ := strings.Cut(strings.TrimSpace(customerName), " "); first != "" {
		greeting = "Hi " + oneLine(first) + ","
	}
	text = greeting + "\n\nYour quote " + ref + " is ready: " + link + "\n\nValid until " + until + ".\n"
	htmlBody = "<p>" + html.EscapeString(greeting) + "</p>" +
		"<p>Your quote " + html.EscapeString(ref) + ` is ready: <a href="` + html.EscapeString(link) + `">` +
		html.EscapeString(link) + "</a></p><p>Valid until " + html.EscapeString(until) + ".</p>"
	return subject, text, htmlBody
}

// oneLine collapses whitespace and control characters so a value fits a
// subject or greeting.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)), " ")
}

// sendQuoteMail sends the quote mail to one recipient. The sdk range has no
// private flag, so the mail is logged by the site like any other.
func sendQuoteMail(to, subject, text, htmlBody string) error {
	return sendMail(to, subject, text, htmlBody, "")
}

// sendMail sends one mail. A non-empty https unsubscribe URL adds the one-click
// List-Unsubscribe headers (RFC 8058); core accepts https URIs only, so any
// other value sends no headers.
func sendMail(to, subject, text, htmlBody, unsubscribe string) error {
	args := map[string]any{
		"to":      []string{to},
		"subject": subject,
		"text":    text,
		"html":    htmlBody,
	}
	if strings.HasPrefix(unsubscribe, "https://") {
		args["headers"] = map[string]string{
			sdk.HeaderListUnsubscribe:     "<" + unsubscribe + ">",
			sdk.HeaderListUnsubscribePost: sdk.ListUnsubscribeOneClick,
		}
	}
	return callHost(sdk.FnMailSend, args, nil)
}

// mailErrorText is a plain reason for a failed mail.send.
func mailErrorText(err error) string {
	var he *sdk.HostError
	if errors.As(err, &he) {
		switch he.Code {
		case sdk.ErrRateLimited:
			return "the hourly mail limit is reached"
		case sdk.ErrUnavailable:
			return "mail is not set up on this site"
		}
	}
	return "the mail service failed"
}

// mailRetryable is true when mail.send refused the mail before sending it:
// mail is unavailable or the hourly limit is reached.
func mailRetryable(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable)
}
