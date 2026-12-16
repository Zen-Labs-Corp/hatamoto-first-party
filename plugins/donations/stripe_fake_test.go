package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Placeholder keys: obviously fake, shaped to pass the setting patterns.
const (
	testStripeKey    = "sk_test_fakekey00001"
	testStripeSecret = "whsec_fakehook0001"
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

// stripeFake answers http.fetch for the Stripe client: the answer of a call is
// looked up by "METHOD url" ({status, body}), every call is recorded. Anything
// else goes to the fake host it wraps.
type stripeFake struct {
	answers map[string][2]string
	answer  func(c fetched) ([2]string, bool) // consulted before answers
	netErr  error
	calls   []fetched
}

// useStripe installs the fake over the current callHost (the one newFakeHost
// set) and restores it when the test ends.
func useStripe(t *testing.T) *stripeFake {
	t.Helper()
	f := &stripeFake{answers: map[string][2]string{}}
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return inner(fn, args, out)
		}
		var a struct {
			Method    string            `json:"method"`
			URL       string            `json:"url"`
			Headers   map[string]string `json:"headers"`
			Body      string            `json:"body"`
			TimeoutMS int               `json:"timeout_ms"`
		}
		b, _ := json.Marshal(args)
		_ = json.Unmarshal(b, &a)
		f.calls = append(f.calls, fetched{method: a.Method, url: a.URL, body: a.Body, headers: a.Headers, timeoutMS: a.TimeoutMS})
		if f.netErr != nil {
			return f.netErr
		}
		var ans [2]string
		ok := false
		if f.answer != nil {
			ans, ok = f.answer(f.calls[len(f.calls)-1])
		}
		if !ok {
			ans, ok = f.answers[a.Method+" "+a.URL]
		}
		if !ok {
			ans = [2]string{"404", `{"error":"not found"}`}
		}
		body, _ := json.Marshal(ans[1])
		return jsonInto(`{"status":`+ans[0]+`,"body":`+string(body)+`}`, out)
	}
	return f
}

// withStripe is settings with the placeholder key and secret.
func withStripe() settings {
	s := defaultSettings()
	s.StripeKey, s.StripeHook = testStripeKey, testStripeSecret
	return s
}

// signedHook is a valid Stripe-Signature header for body at time at.
func signedHook(body string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, []byte(testStripeSecret))
	m.Write([]byte(ts + "." + body))
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}
