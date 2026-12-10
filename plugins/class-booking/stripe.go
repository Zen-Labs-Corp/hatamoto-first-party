package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The provider host the plugin talks to, and the only hosts a customer is sent
// to. The API host is in allowed_hosts of plugin.json.
const (
	stripeAPI      = "https://api.stripe.com"
	callTimeoutMS  = 4000 // longest a single provider call may take
	minCallLeftMS  = 1500 // a call is not started with less time than this left
	maxFetchAnswer = 1 << 20

	// stripeTolerance is how far a webhook timestamp may be from the clock.
	stripeTolerance = 300 // seconds
	maxSigHeader    = 1024
	maxSigV1        = 8
	maxIdemKey      = 255
)

var (
	apiHosts      = map[string]bool{"api.stripe.com": true}
	checkoutHosts = map[string]bool{"checkout.stripe.com": true}
	portalHosts   = map[string]bool{"billing.stripe.com": true}
)

// stripeIDRe is what a provider id must match before it is put in a URL path.
var stripeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)

// Errors are fixed strings: they never carry a key, a token, a header, a URL
// or a response body, so they are safe to show or store.
var (
	errProviderDown    = errors.New("payment provider unreachable")
	errProviderRefused = errors.New("payment provider refused the request")
	// errProviderMissing is a 404: the object does not exist. It is also a
	// refusal (errors.Is).
	errProviderMissing   = fmt.Errorf("%w: not found", errProviderRefused)
	errProviderBadAnswer = errors.New("payment provider answer not understood")
	errNoTime            = errors.New("no time left for the payment provider")
)

// deadline is the time a request may still spend on provider calls. The zero
// value means no overall limit, only the per-call timeout.
type deadline time.Time

// newDeadline is the deadline d from now.
func newDeadline(d time.Duration) deadline { return deadline(now().Add(d)) }

// left is the milliseconds remaining, callTimeoutMS for the zero value.
func (d deadline) left() int {
	if time.Time(d).IsZero() {
		return callTimeoutMS
	}
	return int(time.Time(d).Sub(now()) / time.Millisecond)
}

// fetchJSON makes one http.fetch call and returns the status and body. A
// truncated answer is an error. The URL must be https on an API host.
func fetchJSON(method, rawURL string, headers map[string]string, body string, dl deadline) (int, []byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.User != nil || !apiHosts[u.Host] {
		return 0, nil, errProviderRefused
	}
	ms := dl.left()
	if ms < minCallLeftMS {
		return 0, nil, errNoTime
	}
	args := map[string]any{"method": method, "url": rawURL, "headers": headers, "timeout_ms": min(ms, callTimeoutMS)}
	if body != "" {
		args["body"] = body
	}
	var res struct {
		Status    int    `json:"status"`
		Body      string `json:"body"`
		Truncated bool   `json:"truncated"`
	}
	if err := callHost(sdk.FnHTTPFetch, args, &res); err != nil {
		return 0, nil, errProviderDown
	}
	if res.Truncated || len(res.Body) > maxFetchAnswer {
		return res.Status, nil, errProviderBadAnswer
	}
	return res.Status, []byte(res.Body), nil
}

// leaveURLOK reports whether a URL Stripe answered is one the customer may be
// sent to: https, no user info, no port, and a host of the given set.
func leaveURLOK(raw string, hosts map[string]bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" {
		return false
	}
	return hosts[u.Host]
}

func checkoutURLOK(raw string) bool { return leaveURLOK(raw, checkoutHosts) }
func portalURLOK(raw string) bool   { return leaveURLOK(raw, portalHosts) }

// stripeCall runs one Stripe API request with the secret key. A form body is
// sent form-encoded. The answer is decoded into out for a 2xx status; every
// other status is an error without the answer's text.
func stripeCall(c stripeConfig, method, path string, form url.Values, idem string, dl deadline, out any) error {
	key := c.SecretKey
	if key == "" {
		return errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + key, "Accept": "application/json"}
	body := ""
	if form != nil {
		headers["Content-Type"] = "application/x-www-form-urlencoded"
		body = form.Encode()
	}
	if idem != "" {
		headers["Idempotency-Key"] = idem
	}
	status, raw, err := fetchJSON(method, stripeAPI+path, headers, body, dl)
	if err != nil {
		return err
	}
	switch {
	case status >= 500 || status == 429:
		return errProviderDown
	case status == 404:
		return errProviderMissing
	case status < 200 || status > 299:
		return errProviderRefused
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return errProviderBadAnswer
	}
	return nil
}

// verifyStripeSignature checks a Stripe-Signature header against the raw body:
// header "t=<unix>,v1=<hex>[,v1=<hex>...]", HMAC-SHA256 of "t.body" keyed with
// the webhook secret, compared in constant time, timestamp within the
// tolerance of at. Anything malformed is false.
func verifyStripeSignature(secret, header, body string, at time.Time) bool {
	if secret == "" || header == "" || len(header) > maxSigHeader {
		return false
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			if ts != "" {
				return false
			}
			ts = v
		case "v1":
			if len(sigs) == maxSigV1 {
				return false
			}
			sigs = append(sigs, v)
		}
	}
	if ts == "" || len(sigs) == 0 || len(ts) > 12 {
		return false
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || t < 0 {
		return false
	}
	if d := at.Unix() - t; d > stripeTolerance || d < -stripeTolerance {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	want := m.Sum(nil)
	match := false
	for _, sig := range sigs {
		got, err := hex.DecodeString(sig)
		if err == nil && hmac.Equal(got, want) { // no early exit: every v1 is compared
			match = true
		}
	}
	return match
}

// attemptHash names the parameters of one Stripe call: equal forms give equal
// hashes.
func attemptHash(form url.Values) string {
	sum := sha256.Sum256([]byte(form.Encode()))
	return hex.EncodeToString(sum[:8])
}

// idemKey is the Idempotency-Key of one Stripe call: the parts joined under
// one prefix. A key over Stripe's 255 characters is replaced by a hash of it,
// so two long keys never collide by truncation.
func idemKey(parts ...string) string {
	k := "hm-class-" + strings.Join(parts, "-")
	if len(k) > maxIdemKey {
		sum := sha256.Sum256([]byte(k))
		k = "hm-class-h-" + hex.EncodeToString(sum[:])
	}
	return k
}

// stripeExpireSession closes a Checkout session that is still open. Stripe
// refuses a completed one, which is how a paid session is never released.
func stripeExpireSession(c stripeConfig, id string, dl deadline) error {
	if !stripeIDRe.MatchString(id) {
		return errProviderRefused
	}
	return stripeCall(c, "POST", "/v1/checkout/sessions/"+id+"/expire", url.Values{}, "", dl, nil)
}
