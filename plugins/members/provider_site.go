package main

import (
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

// siteMail sends through the site's own mail.send: one recipient per call, no
// headers (the body carries the unsubscribe link and the postal address).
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
		err := callHost(sdk.FnMailSend, map[string]any{
			"to": []string{m.To}, "subject": truncateBytes(m.Subject, maxSubjectBytes), "text": m.Text, "html": m.HTML,
		}, nil)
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
