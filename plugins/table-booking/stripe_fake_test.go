package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/sdk"
)

// stripeReq is one request the plugin made to the fake Stripe.
type stripeReq struct {
	Method, Path, Idem string
	Form               url.Values
}

// fakeStripe answers the http.fetch calls of the plugin like Stripe would,
// with canned JSON by method and path. The same idempotency key gets the same
// answer again. status makes a path answer another status (402, 503 ...) with
// the body in body. It is safe for concurrent use.
type fakeStripe struct {
	t      *testing.T
	mu     sync.Mutex
	reqs   []stripeReq
	status map[string]int    // "METHOD /path" -> status
	body   map[string]string // "METHOD /path" -> body for that status
	byIdem map[string]string
	n      int
}

const (
	fakeKey  = testStripeKey
	fakeHook = testStripeSecret
)

// withFakeStripe sets the fake keys in the settings of e and routes the
// http.fetch of the pg host to a fake Stripe. Set it up before any goroutine
// starts.
func withFakeStripe(t *testing.T, e *pgEnvT) *fakeStripe {
	t.Helper()
	f := &fakeStripe{t: t, status: map[string]int{}, body: map[string]string{}, byIdem: map[string]string{}}
	e.settings = `{"stripe_secret_key":"` + fakeKey + `","stripe_webhook_secret":"` + fakeHook + `"}`
	e.fetch = f.fetch
	return f
}

// withFakeStripeHost is withFakeStripe for the fakeHost of the unit tests.
func withFakeStripeHost(t *testing.T, h *fakeHost) *fakeStripe {
	t.Helper()
	f := &fakeStripe{t: t, status: map[string]int{}, body: map[string]string{}, byIdem: map[string]string{}}
	h.settings = `{"stripe_secret_key":"` + fakeKey + `","stripe_webhook_secret":"` + fakeHook + `"}`
	h.fetch = f.fetch
	return f
}

func (f *fakeStripe) fetch(args any, out any) error {
	a, _ := args.(map[string]any)
	method, _ := a["method"].(string)
	raw, _ := a["url"].(string)
	u, err := url.Parse(raw)
	if err != nil || u.Host != "api.stripe.com" {
		f.t.Errorf("fetch to %q", raw)
		return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "host not allowed"}
	}
	h, _ := a["headers"].(map[string]string)
	body, _ := a["body"].(string)
	form, _ := url.ParseQuery(body)
	status, resp := f.answer(stripeReq{Method: method, Path: u.Path, Idem: h["Idempotency-Key"], Form: form})
	return jsonInto(`{"status":`+strconv.Itoa(status)+`,"body":`+quote(resp)+`}`, out)
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

func (f *fakeStripe) answer(r stripeReq) (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r)
	key := r.Method + " " + r.Path
	if st, ok := f.status[key]; ok {
		return st, f.body[key]
	}
	if r.Idem != "" {
		if body, ok := f.byIdem[r.Idem]; ok {
			return 200, body
		}
	}
	f.n++
	id := strconv.Itoa(f.n)
	var body string
	switch {
	case r.Method == "POST" && r.Path == "/v1/customers":
		body = `{"id":"cus_fake` + id + `"}`
	case r.Method == "POST" && r.Path == "/v1/checkout/sessions":
		body = `{"id":"cs_test_fake` + id + `","url":"https://checkout.stripe.com/c/pay/cs_test_fake` + id + `"}`
	case r.Method == "POST" && strings.HasSuffix(r.Path, "/expire"):
		body = `{"id":"cs_test_x","status":"expired"}`
	case r.Method == "POST" && r.Path == "/v1/refunds":
		body = `{"id":"re_fake` + id + `"}`
	case r.Method == "POST" && r.Path == "/v1/payment_intents":
		body = `{"id":"pi_fake` + id + `","status":"succeeded"}`
	case r.Method == "GET" && strings.HasPrefix(r.Path, "/v1/setup_intents/"):
		body = `{"status":"succeeded","customer":"cus_fake` + id + `","payment_method":"pm_fake` + id + `"}`
	default:
		body = `{}`
	}
	if r.Idem != "" {
		f.byIdem[r.Idem] = body
	}
	return 200, body
}

// failPath makes "METHOD /path" answer status with body.
func (f *fakeStripe) failPath(key string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[key], f.body[key] = status, body
}

// clearFail restores the canned answer of a path.
func (f *fakeStripe) clearFail(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.status, key)
	delete(f.body, key)
}

// calls are the recorded requests to "METHOD /path".
func (f *fakeStripe) calls(key string) []stripeReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []stripeReq
	for _, r := range f.reqs {
		if r.Method+" "+r.Path == key {
			out = append(out, r)
		}
	}
	return out
}

// fetches is the number of requests made (every request is one http.fetch).
func (f *fakeStripe) fetches() int { return f.total() }

// total is the number of requests made.
func (f *fakeStripe) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

// withKeys adds the fake Stripe keys to a settings JSON object.
func withKeys(settings string) string {
	keys := `"stripe_secret_key":"` + fakeKey + `","stripe_webhook_secret":"` + fakeHook + `"`
	if settings == "" || settings == "{}" {
		return `{` + keys + `}`
	}
	return `{` + keys + `,` + strings.TrimPrefix(settings, "{")
}
