package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// mailHost wraps the fake host with a recording mail.send. Every other host
// function goes to the wrapped fake.
type mailHost struct {
	*fakeHost
	sent []outMail
	// sendErr returns the error of the n-th send (1-based); nil sends.
	sendErr func(n int) error
}

func newMailHost(t *testing.T) *mailHost {
	h := &mailHost{fakeHost: newFakeHost(t)}
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnMailSend {
			return inner(fn, args, out)
		}
		a, _ := args.(map[string]any)
		for k := range a {
			if k != "to" && k != "subject" && k != "text" && k != "html" && k != "headers" && k != "private" {
				t.Errorf("mail.send got the key %q", k)
			}
		}
		if p, ok := a["private"].(bool); !ok || !p {
			t.Errorf("mail.send to %v without private: %v", a["to"], a["private"])
		}
		to, ok := a["to"].([]string)
		if !ok || len(to) != 1 {
			t.Errorf("mail.send to = %v", a["to"])
			return &sdk.HostError{Code: sdk.ErrInvalidArgument}
		}
		subject, _ := a["subject"].(string)
		text, _ := a["text"].(string)
		html, _ := a["html"].(string)
		headers, _ := a["headers"].(map[string]string)
		if _, ok := a["headers"]; ok && len(headers) == 0 {
			t.Errorf("mail.send got empty headers: %v", a["headers"])
		}
		h.sent = append(h.sent, outMail{To: to[0], Subject: subject, Text: text, HTML: html, Headers: headers})
		if h.sendErr != nil {
			return h.sendErr(len(h.sent))
		}
		return nil
	}
	return h
}

// withSubmissions answers forms.submissions from a newest-first list of ids and
// delegates every other host function to the fake already installed.
func withSubmissions(t *testing.T, all []string, calls *[]int) {
	t.Helper()
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsSubmissions {
			return inner(fn, args, out)
		}
		a := args.(map[string]any)
		offset := a["offset"].(int)
		if calls != nil {
			*calls = append(*calls, offset)
		}
		var items []string
		for i := offset; i < len(all) && i < offset+a["limit"].(int); i++ {
			id := all[i]
			if strings.HasPrefix(id, "n") {
				items = append(items, fmt.Sprintf(`{"id":%s,"status":"new","data":{"name":"x"},"created_at":"2027-01-01T00:00:00Z"}`, id[1:]))
			} else {
				items = append(items, fmt.Sprintf(`{"id":%q,"status":"new","data":{},"created_at":"2027-01-01T00:00:00Z"}`, id))
			}
		}
		return json.Unmarshal([]byte(fmt.Sprintf(`{"items":[%s],"total":%d}`, strings.Join(items, ","), len(all))), out)
	}
}
