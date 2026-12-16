package main

import (
	"net/url"
	"testing"
)

// Placeholder keys: obviously fake, shaped to pass the setting patterns.
const (
	testStripeKey    = "sk_test_fakekey001"
	testStripeSecret = "whsec_fakehook01"
)

// fetched is one http.fetch call the plugin made.
type fetched struct {
	method, url, body string
	headers           map[string]string
	timeoutMS         int
}

// form decodes a form-encoded request body.
func (f fetched) form() url.Values {
	v, _ := url.ParseQuery(f.body)
	return v
}

// stripeFake answers http.fetch on a fake host: the answer of a call is
// looked up by "METHOD url" as {status, body}, every call is recorded, and an
// unknown call answers 404 with the key in the body (to prove it never leaks).
type stripeFake struct {
	answers   map[string][2]string
	truncated bool
	calls     []fetched
}

// useStripe installs the fake on h.
func useStripe(h *fakeHost) *stripeFake {
	f := &stripeFake{answers: map[string][2]string{}}
	h.fetch = func(a map[string]any) (map[string]any, error) {
		c := fetched{}
		c.method, _ = a["method"].(string)
		c.url, _ = a["url"].(string)
		c.body, _ = a["body"].(string)
		if hd, ok := a["headers"].(map[string]string); ok {
			c.headers = hd
		}
		c.timeoutMS, _ = a["timeout_ms"].(int)
		f.calls = append(f.calls, c)
		ans, ok := f.answers[c.method+" "+c.url]
		if !ok {
			ans = [2]string{"404", `{"error":"` + testStripeKey + `"}`}
		}
		status := 0
		for _, r := range ans[0] {
			status = status*10 + int(r-'0')
		}
		return map[string]any{"status": status, "body": ans[1], "truncated": f.truncated}, nil
	}
	return f
}

// stripeHost is a fake host with the Stripe fake installed.
func stripeHost(t *testing.T) (*fakeHost, *stripeFake) {
	h := newFakeHost(t)
	return h, useStripe(h)
}
