package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/url"
	"strings"
)

// mailgun sends one call per recipient. Mailgun's batch sending
// (recipient-variables) documents %recipient.x% substitution for the subject
// and body, but not inside h: headers, and every message here needs its own
// List-Unsubscribe pair (D1). A shared header would point every recipient at
// one address, so batching is not used.
type mailgun struct{ s nlSettings }

func (p mailgun) name() string  { return "mailgun" }
func (p mailgun) maxClaim() int { return perRecipientClaim }

func (p mailgun) chunk(msgs []outMsg) [][]outMsg {
	out := make([][]outMsg, len(msgs))
	for i, m := range msgs {
		out[i] = []outMsg{m}
	}
	return out
}

func (p mailgun) endpoint() string {
	host := "api.mailgun.net"
	if p.s.MGRegion == "eu" {
		host = "api.eu.mailgun.net"
	}
	return "https://" + host + "/v3/" + url.PathEscape(p.s.MGDomain) + "/messages"
}

// form is the multipart body of one message and its content type.
func (p mailgun) form(m outMsg) (body, contentType string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	field := func(k, v string) { _ = w.WriteField(k, v) }
	field("from", fromAddress(p.s))
	field("to", m.To)
	if rt := oneLine(p.s.ReplyTo); rt != "" {
		field("h:Reply-To", rt)
	}
	field("subject", m.Subject)
	field("html", m.HTML)
	field("text", m.Text)
	for _, h := range m.Headers {
		field("h:"+h[0], h[1])
	}
	field("o:tracking", "no") // D19: the plugin does its own tracking
	field("v:hm_send", m.Code)
	_ = w.Close()
	return buf.String(), w.FormDataContentType()
}

func (p mailgun) send(batch []outMsg, b *budget) []sendResult {
	var out []sendResult
	for _, m := range batch {
		if !b.ok() {
			break
		}
		r := p.one(m, b)
		out = append(out, r)
		if r.Outcome == outRetry || r.Outcome == outBlocked {
			break
		}
	}
	return out
}

func (p mailgun) one(m outMsg, b *budget) sendResult {
	body, ct := p.form(m)
	resp := fetchFn(fetchReq{
		Method: "POST", URL: p.endpoint(), Body: body,
		Headers: map[string]string{
			"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("api:"+p.s.MGKey)),
			"Content-Type":  ct,
		},
	}, b)
	outcome, reason, ok := classify(resp)
	if !ok {
		if outcome == outFailed {
			if r := mgAccountReason(resp); r != "" {
				outcome, reason = outBlocked, r
			}
		}
		return sendResult{SendID: m.SendID, Outcome: outcome, Reason: reason}
	}
	var res struct{ ID string }
	_ = json.Unmarshal([]byte(resp.Body), &res)
	return sendResult{SendID: m.SendID, Outcome: outSent, MessageID: res.ID}
}

// mgAccountReason is the block reason of a 404 (domain not found) or a 400
// that says the domain is not verified or is a sandbox.
func mgAccountReason(r fetchResp) string {
	if r.Code != "" {
		return ""
	}
	if r.Status == 404 {
		return accountDenied
	}
	var e struct{ Message string }
	_ = json.Unmarshal([]byte(r.Body), &e)
	msg := strings.ToLower(e.Message)
	if r.Status == 400 && (strings.Contains(msg, "not verified") || strings.Contains(msg, "unverified") || strings.Contains(msg, "sandbox")) {
		return senderUnverified
	}
	return ""
}
