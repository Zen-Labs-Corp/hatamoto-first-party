package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// stripe.go is the only file besides geocode_drain.go that calls http.fetch.
// It talks to api.stripe.com with the plugin's own key; the key, URLs and
// bodies never reach a log or a reply.
const (
	stripeAPI       = "https://api.stripe.com"
	stripeCallMS    = 4000 // longest a single call may take
	stripeMinLeftMS = 1500 // a call is not started with less time than this left
	stripeMaxAnswer = 1 << 20
	stripeTolerance = 300 // seconds a webhook timestamp may be off the clock
	stripeMaxSigHdr = 1024
	stripeMaxV1     = 8
	stripeMaxMinor  = 99999999
)

// Errors are fixed strings: they never carry a key, a header, a URL or a
// response body.
var (
	errStripeDown    = errors.New("stripe unavailable") // 5xx, 429, transport, truncated
	errStripeRefused = errors.New("stripe refused")     // any other non-2xx, or a bad request
	errStripeAnswer  = errors.New("stripe bad answer")
	errStripeNoTime  = errors.New("stripe no time left")

	stripeIDRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,255}$`)
)

// stripeDeadline is the time a request may still spend on Stripe calls. The
// zero value means only the per-call timeout applies.
type stripeDeadline time.Time

// left is the milliseconds remaining, stripeCallMS for the zero value.
func (d stripeDeadline) left() int {
	if time.Time(d).IsZero() {
		return stripeCallMS
	}
	return int(time.Time(d).Sub(now()) / time.Millisecond)
}

// stripeFetch makes one Stripe API call with the secret key. A form is sent
// form-encoded. The answer is decoded into out for a 2xx status; every other
// status is an error without the answer's text. It never retries.
func stripeFetch(key, method, path string, form url.Values, idem string, dl stripeDeadline, out any) error {
	if key == "" {
		return errStripeRefused
	}
	ms := dl.left()
	if ms < stripeMinLeftMS {
		return errStripeNoTime
	}
	headers := map[string]string{"Authorization": "Bearer " + key, "Accept": "application/json"}
	args := map[string]any{"method": method, "url": stripeAPI + path, "headers": headers, "timeout_ms": min(ms, stripeCallMS)}
	if form != nil {
		headers["Content-Type"] = "application/x-www-form-urlencoded"
		args["body"] = form.Encode()
	}
	if idem != "" {
		headers["Idempotency-Key"] = idem
	}
	var res struct {
		Status    int    `json:"status"`
		Body      string `json:"body"`
		Truncated bool   `json:"truncated"`
	}
	if err := callHost(sdk.FnHTTPFetch, args, &res); err != nil {
		return errStripeDown
	}
	if res.Truncated || len(res.Body) > stripeMaxAnswer {
		return errStripeDown
	}
	switch {
	case res.Status >= 500 || res.Status == 429:
		return errStripeDown
	case res.Status < 200 || res.Status > 299:
		return errStripeRefused
	}
	if out != nil && json.Unmarshal([]byte(res.Body), out) != nil {
		return errStripeAnswer
	}
	return nil
}

// sessionIn is what a Checkout session is created for. AmountMinor and
// Currency come from the plan row, never from a form.
type sessionIn struct {
	PlacementID int64
	Title       string // product name shown at Stripe
	AmountMinor int64
	Currency    string
	SuccessURL  string
	CancelURL   string
	Email       string
	ExpiresAt   time.Time
}

// stripeCreateSession opens a Checkout session for a held placement and
// returns its id and the Stripe page to send the business to.
func stripeCreateSession(key string, in sessionIn, dl stripeDeadline) (id, pageURL string, err error) {
	if in.AmountMinor < 1 || in.AmountMinor > stripeMaxMinor || !currencyRe.MatchString(in.Currency) {
		return "", "", errStripeRefused
	}
	pid := strconv.FormatInt(in.PlacementID, 10)
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(in.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(in.AmountMinor, 10))
	form.Set("line_items[0][price_data][product_data][name]", in.Title)
	form.Set("adaptive_pricing[enabled]", "false") // the charge stays in the row's currency and amount
	form.Set("client_reference_id", "lst-"+pid)
	form.Set("metadata[placement_id]", pid)
	form.Set("success_url", in.SuccessURL)
	form.Set("cancel_url", in.CancelURL)
	form.Set("expires_at", strconv.FormatInt(in.ExpiresAt.Unix(), 10))
	if in.Email != "" {
		form.Set("customer_email", in.Email)
	}
	var res struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	// One key per placement and parameter set: an identical retry gives the
	// same session, other parameters get a key of their own.
	sum := sha256.Sum256([]byte(form.Encode()))
	idem := "lst-session-" + pid + "-" + hex.EncodeToString(sum[:6])
	if err := stripeFetch(key, "POST", "/v1/checkout/sessions", form, idem, dl, &res); err != nil {
		return "", "", err
	}
	if !stripeIDRe.MatchString(res.ID) || !checkoutURLOK(res.URL) {
		return "", "", errStripeAnswer
	}
	return res.ID, res.URL, nil
}

// stripeExpireSession closes a session whose hold ended.
func stripeExpireSession(key, id string, dl stripeDeadline) error {
	if !stripeIDRe.MatchString(id) {
		return errStripeRefused
	}
	return stripeFetch(key, "POST", "/v1/checkout/sessions/"+id+"/expire", url.Values{}, "", dl, nil)
}

// stripeRefund refunds amount of a payment. The idempotency key makes a retry
// reuse the refund the first call made.
func stripeRefund(key, paymentIntent string, amount int64, idem string, dl stripeDeadline) (refundID string, err error) {
	if !stripeIDRe.MatchString(paymentIntent) || amount < 1 || amount > stripeMaxMinor {
		return "", errStripeRefused
	}
	form := url.Values{}
	form.Set("payment_intent", paymentIntent)
	form.Set("amount", strconv.FormatInt(amount, 10))
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeFetch(key, "POST", "/v1/refunds", form, idem, dl, &res); err != nil {
		return "", err
	}
	if !stripeIDRe.MatchString(res.ID) {
		return "", errStripeAnswer
	}
	return res.ID, nil
}

// verifyStripeSignature checks a Stripe-Signature header against the raw body:
// header "t=<unix>,v1=<hex>[,v1=<hex>...]", HMAC-SHA256 of "t.body" keyed with
// the webhook secret, compared in constant time, timestamp within the
// tolerance of at. Anything malformed is false.
func verifyStripeSignature(secret, header, body string, at time.Time) bool {
	if secret == "" || header == "" || len(header) > stripeMaxSigHdr {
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
			if len(sigs) == stripeMaxV1 {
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

// checkoutURLOK reports whether a URL Stripe answered is one the business may
// be sent to: https, no user info, no port, host checkout.stripe.com.
func checkoutURLOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" {
		return false
	}
	return u.Host == "checkout.stripe.com"
}
