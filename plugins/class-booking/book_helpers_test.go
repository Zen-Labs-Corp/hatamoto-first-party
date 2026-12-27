package main

import (
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"hatamoto.dev/sdk"
)

// Helpers of the online-booking tests.

const testOrigin = "https://studio.example.test"

// sentMail is one mail.send call.
type sentMail struct {
	To            []string
	Subject, Text string
}

// bookHost is what withBookHost adds to the host the test installed: mail.send
// is recorded, the site origin is answered, and the class category entries
// are served. calls counts every host call that goes through it.
type bookHost struct {
	mu      sync.Mutex
	mails   []sentMail
	mailErr error
	// categories maps a class id to the category of its entry.
	categories map[string]string
	calls      atomic.Int64
	// visitor answers access.visitor with a raw JSON result; nil is a host
	// without a provider or grant (the call fails, the visitor is public).
	// visits counts the calls.
	visitor func() (string, error)
	visits  atomic.Int64
	// registerPage makes entities.get answer for the /register page.
	registerPage bool
}

// sent returns a copy of the mails sent so far.
func (h *bookHost) sent() []sentMail {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]sentMail(nil), h.mails...)
}

// withBookHost wraps the callHost that newFakeHost or openPG installed (call
// one of them first). It also forgets the cached signing key, now and when the
// test ends.
func withBookHost(t *testing.T) *bookHost {
	t.Helper()
	h := &bookHost{categories: map[string]string{}}
	base := callHost
	resetKey := func() {
		keyMu.Lock()
		keyCache = nil
		keyMu.Unlock()
	}
	resetKey()
	t.Cleanup(func() { callHost = base; resetKey() })
	callHost = func(fn string, args, out any) error {
		h.calls.Add(1)
		a, _ := args.(map[string]any)
		switch fn {
		case sdk.FnAccessVisitor:
			h.visits.Add(1)
			if h.visitor == nil {
				return &sdk.HostError{Code: sdk.ErrCapabilityDenied, Message: "capability_denied"}
			}
			raw, err := h.visitor()
			if err != nil {
				return err
			}
			return jsonInto(raw, out)
		case sdk.FnMailSend:
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.mailErr != nil {
				return h.mailErr
			}
			m := sentMail{}
			m.To, _ = a["to"].([]string)
			m.Subject, _ = a["subject"].(string)
			m.Text, _ = a["text"].(string)
			h.mails = append(h.mails, m)
			return nil
		case sdk.FnEntitiesGet:
			if a["path"] == "/book" {
				return jsonInto(`{"url":"`+testOrigin+`/book"}`, out)
			}
			if a["path"] == "/register" && h.registerPage {
				return jsonInto(`{"url":"`+testOrigin+`/register"}`, out)
			}
			if id, _ := a["id"].(string); id != "" {
				if cat, ok := h.categories[id]; ok {
					return jsonInto(`{"id":"`+id+`","fields":{"category":"`+cat+`"}}`, out)
				}
			}
		}
		return base(fn, args, out)
	}
	return h
}

// publicReq is a public form request from the site.
func publicReq(method, pattern string, pathValues map[string]string, form url.Values, cookies map[string]string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{
		Method:     method,
		Pattern:    pattern,
		PathValues: pathValues,
		Headers:    map[string]string{"origin": testOrigin},
		Cookies:    cookies,
	}
	if method == http.MethodPost {
		r.Headers["content-type"] = "application/x-www-form-urlencoded"
		r.Body = form.Encode()
	}
	return r
}
