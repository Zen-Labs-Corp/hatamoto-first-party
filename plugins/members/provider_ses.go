package main

import (
	"encoding/json"
	"slices"
	"strings"
)

// sesRegions are the regions the plugin may call (plugin.json allowed_hosts).
var sesRegions = []string{"us-east-1", "us-west-2", "eu-west-1", "eu-central-1"}

type sesHeader struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

type sesData struct {
	Data string `json:"Data"`
}

type sesTag struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

type sesMsg struct {
	FromEmailAddress string   `json:"FromEmailAddress"`
	ReplyToAddresses []string `json:"ReplyToAddresses,omitempty"`
	Destination      struct {
		ToAddresses []string `json:"ToAddresses"`
	} `json:"Destination"`
	Content struct {
		Simple struct {
			Subject sesData `json:"Subject"`
			Body    struct {
				HTML sesData `json:"Html"`
				Text sesData `json:"Text"`
			} `json:"Body"`
			Headers []sesHeader `json:"Headers"`
		} `json:"Simple"`
	} `json:"Content"`
	EmailTags []sesTag `json:"EmailTags"`
}

type ses struct{ s nlSettings }

func (p ses) name() string { return "ses" }

func (p ses) maxClaim() int { return perRecipientClaim }

// chunk gives one message per batch: SES v2 SendEmail takes one message.
func (p ses) chunk(msgs []outMsg) [][]outMsg {
	out := make([][]outMsg, len(msgs))
	for i, m := range msgs {
		out[i] = []outMsg{m}
	}
	return out
}

func (p ses) wire(m outMsg) sesMsg {
	var w sesMsg
	w.FromEmailAddress = fromAddress(p.s)
	if rt := oneLine(p.s.ReplyTo); rt != "" {
		w.ReplyToAddresses = []string{rt}
	}
	w.Destination.ToAddresses = []string{m.To}
	w.Content.Simple.Subject.Data = m.Subject
	w.Content.Simple.Body.HTML.Data = m.HTML
	w.Content.Simple.Body.Text.Data = m.Text
	w.Content.Simple.Headers = []sesHeader{}
	for _, h := range m.Headers {
		w.Content.Simple.Headers = append(w.Content.Simple.Headers, sesHeader{Name: h[0], Value: h[1]})
	}
	w.EmailTags = []sesTag{{Name: "hm_send", Value: m.Code}}
	return w
}

// send makes one signed call per message and stops when the budget cannot
// cover another call or a call came back retryable. Messages after the stop get
// no result: the queue releases them.
func (p ses) send(batch []outMsg, b *budget) []sendResult {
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

func (p ses) one(m outMsg, b *budget) sendResult {
	body, err := json.Marshal(p.wire(m))
	if err != nil {
		return sendResult{SendID: m.SendID, Outcome: outFailed, Reason: "encode"}
	}
	url := "https://email." + p.s.SESRegion + ".amazonaws.com/v2/email/outbound-emails"
	h := map[string]string{"Content-Type": "application/json", "Accept": "application/json"}
	c := awsCreds{KeyID: p.s.SESKey, Secret: p.s.SESSecret, Region: p.s.SESRegion, Service: "ses"}
	if err := signV4(c, "POST", url, h, string(body), now()); err != nil {
		return sendResult{SendID: m.SendID, Outcome: outFailed, Reason: "sign"}
	}
	resp := fetchFn(fetchReq{Method: "POST", URL: url, Headers: h, Body: string(body)}, b)
	outcome, reason, ok := classify(resp)
	if !ok {
		if outcome == outFailed && resp.Code == "" && resp.Status == 400 {
			if throttled(resp.Body) {
				outcome, reason = outRetry, "throttled"
			} else if r := sesAccountReason(resp.Body); r != "" {
				outcome, reason = outBlocked, r
			}
		}
		return sendResult{SendID: m.SendID, Outcome: outcome, Reason: reason}
	}
	var res struct{ MessageId string }
	_ = json.Unmarshal([]byte(resp.Body), &res)
	return sendResult{SendID: m.SendID, Outcome: outSent, MessageID: res.MessageId}
}

// throttled reports a throttling answer (SES may give it as a 400).
func throttled(body string) bool {
	var e struct {
		Type    string `json:"__type"`
		Code    string `json:"Code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal([]byte(body), &e)
	return slices.ContainsFunc([]string{e.Type, e.Code}, func(s string) bool {
		return s == "ThrottlingException" || s == "TooManyRequestsException" || s == "Throttling"
	})
}

// sesAccountReason is the block reason of a 400 that is about the account or
// the sender (an unverified From address, a paused, suspended or sandboxed
// account). The host gives the plugin the body only, not the x-amzn-ErrorType
// header, and a REST-JSON body is often just {"message": "..."}: the error
// type is used when the body has one, and the message otherwise.
func sesAccountReason(body string) string {
	var e struct {
		Type    string `json:"__type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal([]byte(body), &e)
	for _, t := range []string{e.Type, e.Code} {
		switch t {
		case "MailFromDomainNotVerifiedException":
			return senderUnverified
		case "AccountSuspendedException", "SendingPausedException":
			return accountDenied
		}
	}
	msg := strings.ToLower(e.Message)
	switch {
	case strings.Contains(msg, "sandbox"):
		return sesSandbox
	case strings.Contains(msg, "not verified"):
		return senderUnverified
	case strings.Contains(msg, "suspended"), strings.Contains(msg, "paused"):
		return accountDenied
	}
	return ""
}
