package main

import (
	"encoding/json"
	"strconv"
)

const (
	pmURL      = "https://api.postmarkapp.com/email/batch"
	pmMaxMsgs  = 500
	pmMaxBytes = 900 << 10 // http.fetch caps a request at 1 MiB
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

// fromAddress is "name <email>" (D39: sender_email is the From).
func fromAddress(s nlSettings) string {
	if name := oneLine(s.SenderName); name != "" {
		return name + " <" + oneLine(s.SenderEmail) + ">"
	}
	return oneLine(s.SenderEmail)
}

func (p postmark) size(m outMsg) int {
	b, _ := json.Marshal(p.wire(m))
	return len(b)
}

// chunk is greedy: a batch grows while it holds fewer than 500 messages and its
// marshalled JSON stays within 900 KiB. An oversize message is its own batch.
func (p postmark) chunk(msgs []outMsg) [][]outMsg {
	var out [][]outMsg
	var cur []outMsg
	size := 2
	for _, m := range msgs {
		n := p.size(m)
		if len(cur) > 0 && (len(cur) >= pmMaxMsgs || size+n+1 > pmMaxBytes) {
			out = append(out, cur)
			cur, size = nil, 2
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
	wire := make([]pmMsg, len(batch))
	for i, m := range batch {
		wire[i] = p.wire(m)
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return all(batch, outFailed, "encode")
	}
	if len(body) > pmMaxBytes {
		return all(batch, outFailed, "too_large")
	}
	resp := fetchFn(fetchReq{
		Method: "POST", URL: pmURL, Body: string(body),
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
