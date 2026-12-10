package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

// defaultMailQuota is the site's mail recipients per hour when the host does
// not say.
const defaultMailQuota = 360

// mailQuota is the plugin's mail recipients per hour.
func mailQuota() int {
	var res sdk.PermissionsResult
	if err := callHost("permissions", map[string]any{}, &res); err != nil || res.Mail == nil || res.Mail.RecipientsPerHour < 1 {
		return defaultMailQuota
	}
	return res.Mail.RecipientsPerHour
}

// siteBudget is the newsletter's share per one-minute tick: half the quota
// (D26). The scaffold keeps the rest for sign-in mail.
func siteBudget(quota int) int { return max(1, quota/2/60) }

// noMailHeaders is set once this host has refused mail.send headers and taken
// the same message without them: later sends skip them until the plugin instance
// is recycled (a host upgrade restarts it). A host before mail.send headers
// refuses the unknown argument with invalid_argument before it takes any quota,
// and the flag is never kept in storage.
var noMailHeaders bool

// siteMail sends through the site's own mail.send: one recipient per call, with
// the one-click List-Unsubscribe headers (RFC 8058) when the host takes them,
// else the body link only (the body carries the postal address too).
type siteMail struct {
	limit   int  // sends allowed this tick, set on first use
	sent    int  // mail.send calls made this tick
	stopped bool // the host refused for now: no more calls this tick
}

func (p *siteMail) name() string { return "site" }

func (p *siteMail) maxClaim() int {
	if p.limit == 0 {
		p.limit = siteBudget(mailQuota())
	}
	return p.limit
}

// chunk gives one message per batch: several recipients in one mail.send are
// one visible message.
func (p *siteMail) chunk(msgs []outMsg) [][]outMsg {
	out := make([][]outMsg, len(msgs))
	for i, m := range msgs {
		out[i] = []outMsg{m}
	}
	return out
}

// send mails each message, at most the tick budget in all. Messages it does not
// attempt get no result: the queue leaves them queued.
func (p *siteMail) send(batch []outMsg, b *budget) []sendResult {
	var out []sendResult
	used := 0
	if b != nil {
		used = b.siteUsed
	}
	for _, m := range batch {
		if p.stopped || used+p.sent >= p.maxClaim() {
			break
		}
		p.sent++
		hdrs := siteHeaders(m)
		withH := hdrs != nil && !noMailHeaders
		err := callHost(sdk.FnMailSend, mailArgs(m, hdrs, withH), nil)
		if withH && hostCode(err) == sdk.ErrInvalidArgument {
			// An older host refuses the unknown argument. Only a resend that
			// succeeds shows the headers were the cause; a failed resend is
			// classified as it is.
			err = callHost(sdk.FnMailSend, mailArgs(m, nil, false), nil)
			if err == nil {
				noMailHeaders = true
			}
		}
		r := sendResult{SendID: m.SendID, Outcome: outSent}
		if err != nil {
			code := hostCode(err)
			r.Reason = code
			switch code {
			case sdk.ErrRateLimited, sdk.ErrUnavailable:
				r.Outcome = outRetry
				p.stopped = true
			case sdk.ErrInternal, sdk.ErrTimeout:
				// The site's mail server failed (refused, DNS, a timeout, an SMTP
				// error). Core reports all of them as these two codes and cannot
				// say whether the server took the message, so the row is retried
				// with backoff: a rare duplicate is better than a lost row. The
				// tick stops, as the next call would most likely fail the same way.
				r.Outcome = outRetry
				p.stopped = true
			case sdk.ErrInvalidArgument, sdk.ErrBlocked, sdk.ErrCapabilityDenied:
				r.Outcome = outFailed
			default:
				r.Outcome = outUnknown
			}
		}
		out = append(out, r)
	}
	return out
}

// siteHeaders are the headers mail.send may carry: the one-click https
// List-Unsubscribe pair, nil when the message has no https address (the host
// refuses any other for the pair).
func siteHeaders(m outMsg) map[string]string {
	h := map[string]string{}
	for _, kv := range m.Headers {
		h[kv[0]] = kv[1]
	}
	if !strings.HasPrefix(h["List-Unsubscribe"], "<https://") || h["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		return nil
	}
	return map[string]string{"List-Unsubscribe": h["List-Unsubscribe"], "List-Unsubscribe-Post": h["List-Unsubscribe-Post"]}
}

// mailArgs are the mail.send arguments as an untyped map, so the plugin still
// loads on a host whose SDK has no headers field.
func mailArgs(m outMsg, hdrs map[string]string, withHeaders bool) map[string]any {
	a := map[string]any{
		"to": []string{m.To}, "subject": truncateBytes(m.Subject, maxSubjectBytes), "text": m.Text, "html": m.HTML,
	}
	if withHeaders {
		a["headers"] = hdrs
	}
	return a
}
