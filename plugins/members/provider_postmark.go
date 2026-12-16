package main

import (
	"bytes"
	"encoding/json"
	"strconv"
)

const (
	pmURL = "https://api.postmarkapp.com/email/batch"
	// pmTplURL sends messages that fill a stored template (the batch of at most
	// 500 messages is documented by Postmark).
	pmTplURL  = "https://api.postmarkapp.com/email/batchWithTemplates"
	pmMaxMsgs = 500
	// pmMaxBytes bounds one request body: far below the ~700 KB at which a 16 MiB
	// guest trapped (the body is copied ~4 times on its way to http.fetch).
	pmMaxBytes = 192 << 10
	// pmMaxOne is the largest single message sent alone; above it, too_large.
	pmMaxOne = 384 << 10
)

type pmHeader struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

type pmMsg struct {
	From          string            `json:"From"`
	To            string            `json:"To"`
	ReplyTo       string            `json:"ReplyTo,omitempty"`
	Subject       string            `json:"Subject"`
	HTMLBody      string            `json:"HtmlBody"`
	TextBody      string            `json:"TextBody"`
	MessageStream string            `json:"MessageStream"`
	Headers       []pmHeader        `json:"Headers"`
	Metadata      map[string]string `json:"Metadata"`
	TrackOpens    bool              `json:"TrackOpens"`
	TrackLinks    string            `json:"TrackLinks"`
}

// pmTplMsg is one message of /email/batchWithTemplates: the reader's tokens
// instead of the bodies.
type pmTplMsg struct {
	From          string            `json:"From"`
	To            string            `json:"To"`
	ReplyTo       string            `json:"ReplyTo,omitempty"`
	TemplateAlias string            `json:"TemplateAlias"`
	TemplateModel map[string]string `json:"TemplateModel"`
	InlineCss     bool              `json:"InlineCss"`
	MessageStream string            `json:"MessageStream"`
	Headers       []pmHeader        `json:"Headers"`
	Metadata      map[string]string `json:"Metadata"`
	TrackOpens    bool              `json:"TrackOpens"`
	TrackLinks    string            `json:"TrackLinks"`
}

type postmark struct{ s nlSettings }

func (p postmark) name() string  { return "postmark" }
func (p postmark) maxClaim() int { return pmMaxMsgs }

func (p postmark) wire(m outMsg) pmMsg {
	stream := p.s.PostmarkStream
	if stream == "" {
		stream = "broadcast"
	}
	w := pmMsg{
		From:          fromAddress(p.s),
		To:            m.To,
		ReplyTo:       oneLine(p.s.ReplyTo),
		Subject:       m.Subject,
		HTMLBody:      m.HTML,
		TextBody:      m.Text,
		MessageStream: stream,
		Headers:       []pmHeader{},
		Metadata:      map[string]string{"hm_send": m.Code},
		TrackLinks:    "None",
	}
	for _, h := range m.Headers {
		w.Headers = append(w.Headers, pmHeader{Name: h[0], Value: h[1]})
	}
	return w
}

// tplWire is the template form of wire: same sender, recipient, headers and
// metadata, no bodies.
func (p postmark) tplWire(m outMsg) pmTplMsg {
	w := p.wire(m)
	return pmTplMsg{
		From: w.From, To: w.To, ReplyTo: w.ReplyTo,
		TemplateAlias: m.Shared, TemplateModel: m.Model,
		MessageStream: w.MessageStream, Headers: w.Headers, Metadata: w.Metadata,
		TrackLinks: w.TrackLinks,
	}
}

// pmWrap is the bytes a request adds around its messages: "[" and "]" for a
// plain batch, {"Messages":[ and ]} for a template batch.
func pmWrap(shared bool) (open, end string) {
	if shared {
		return `{"Messages":[`, `]}`
	}
	return "[", "]"
}

// fromAddress is "name <email>" (D39: sender_email is the From).
func fromAddress(s nlSettings) string {
	if name := oneLine(s.SenderName); name != "" {
		return name + " <" + oneLine(s.SenderEmail) + ">"
	}
	return oneLine(s.SenderEmail)
}

// encode marshals one message once. HTML is left unescaped so the bytes
// counted against the cap are the bytes sent.
func (p postmark) encode(m outMsg) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	var v any = p.wire(m)
	if m.Shared != "" {
		v = p.tplWire(m)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// chunk is greedy: a batch grows while it holds fewer than 500 messages and its
// marshalled JSON stays within 192 KiB. Template and plain messages never share
// a batch (they go to different endpoints). Each message is encoded here once and
// the bytes are kept on Wire for send. An oversize message is its own batch.
func (p postmark) chunk(msgs []outMsg) [][]outMsg {
	var out [][]outMsg
	var cur []outMsg
	size := 0
	for _, m := range msgs {
		w, err := p.encode(m)
		if err != nil {
			w = nil // send reports the encode failure
		}
		m.Wire = w
		n := len(w)
		if len(cur) > 0 && ((cur[0].Shared != "") != (m.Shared != "") || len(cur) >= pmMaxMsgs || size+n+1 > pmMaxBytes) {
			out = append(out, cur)
			cur = nil
		}
		if len(cur) == 0 {
			o, e := pmWrap(m.Shared != "")
			size = len(o) + len(e)
		}
		cur = append(cur, m)
		size += n + 1
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

func (p postmark) send(batch []outMsg, b *budget) []sendResult {
	wires := make([][]byte, len(batch))
	shared := batch[0].Shared != ""
	open, end := pmWrap(shared)
	size := len(open) + len(end)
	for i, m := range batch {
		w := m.Wire
		if w == nil {
			var err error
			if w, err = p.encode(m); err != nil {
				return all(batch, outFailed, "encode")
			}
		}
		wires[i] = w
		size += len(w) + 1
	}
	body := make([]byte, 0, size)
	body = append(body, open...)
	for i, w := range wires {
		if i > 0 {
			body = append(body, ',')
		}
		body = append(body, w...)
	}
	body = append(body, end...)
	if (len(batch) == 1 && len(body) > pmMaxOne) || (len(batch) > 1 && len(body) > pmMaxBytes) {
		return all(batch, outFailed, "too_large")
	}
	url := pmURL
	if shared {
		url = pmTplURL
	}
	resp := fetchFn(fetchReq{
		Method: "POST", URL: url, Body: string(body),
		Headers: map[string]string{
			"Accept": "application/json", "Content-Type": "application/json",
			"X-Postmark-Server-Token": p.s.PostmarkToken,
		},
	}, b)
	if resp.Code == "" && resp.Status == 422 {
		var e struct{ ErrorCode int }
		_ = json.Unmarshal([]byte(resp.Body), &e)
		if reason := pmAccountReason(e.ErrorCode); reason != "" {
			return all(batch, outBlocked, reason)
		}
		if shared && pmTemplateCode(e.ErrorCode) {
			return all(batch, outRetry, "postmark_template")
		}
		return all(batch, outFailed, "postmark_422")
	}
	outcome, reason, ok := classify(resp)
	if !ok {
		return all(batch, outcome, reason)
	}
	var rows []struct {
		ErrorCode int
		MessageID string
	}
	if json.Unmarshal([]byte(resp.Body), &rows) != nil {
		// Accepted, but the answer is unreadable: never retried.
		return all(batch, outUnknown, "unreadable")
	}
	out := make([]sendResult, len(batch))
	for i, m := range batch {
		r := sendResult{SendID: m.SendID, Outcome: outUnknown, Reason: "truncated"}
		if i < len(rows) {
			r = pmRow(m.SendID, rows[i].ErrorCode, rows[i].MessageID)
			if shared && pmTemplateCode(rows[i].ErrorCode) {
				r = sendResult{SendID: m.SendID, Outcome: outRetry, Reason: "postmark_template"}
			}
		}
		out[i] = r
	}
	return out
}

// pmAccountReason is the block reason of an error code that is about the
// account or the sender, not the recipient: 10 bad token, 400 sender not found,
// 401 sender not confirmed, 405 not allowed to send, 412 account pending
// approval.
func pmAccountReason(code int) string {
	switch code {
	case 10:
		return accountDenied
	case 412:
		return accountPending
	case 400, 401, 405:
		return senderUnverified
	}
	return ""
}

// pmTemplateCode is an error code about the template (1100 to 1199: not found,
// a limit, a refused model), not about the message or the account.
func pmTemplateCode(code int) bool { return code >= 1100 && code < 1200 }

func pmRow(id int64, code int, msgID string) sendResult {
	if reason := pmAccountReason(code); reason != "" {
		return sendResult{SendID: id, Outcome: outBlocked, Reason: reason}
	}
	switch code {
	case 0:
		return sendResult{SendID: id, Outcome: outSent, MessageID: msgID}
	case 406: // inactive recipient
		return sendResult{SendID: id, Outcome: outFailed, Reason: "inactive", Suppress: "bounce"}
	case 300:
		return sendResult{SendID: id, Outcome: outFailed, Reason: "invalid_address"}
	}
	return sendResult{SendID: id, Outcome: outFailed, Reason: "postmark_" + strconv.Itoa(code)}
}
