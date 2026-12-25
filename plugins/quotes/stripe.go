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

// The provider hosts the plugin talks to, and the only host a customer is sent
// to. They are the allowed_hosts of plugin.json plus the Checkout page.
const (
	stripeAPI      = "https://api.stripe.com"
	callTimeoutMS  = 4000 // longest a single provider call may take
	minCallLeftMS  = 1500 // a call is not started with less time than this left
	maxFetchAnswer = 1 << 20

	// stripeTolerance is how far a webhook timestamp may be from the clock.
	stripeTolerance = 300 // seconds
	maxSigHeader    = 1024
	maxSigV1        = 8
	// stripeSessionLife is how long a deposit session stays open; Stripe allows
	// 30 minutes to 24 hours.
	stripeSessionLife = time.Hour
	// maxTotalCents is the most a payment provider takes in one charge.
	maxTotalCents = 99999999
)

var apiHosts = map[string]bool{"api.stripe.com": true}

var checkoutHosts = map[string]bool{"checkout.stripe.com": true}

// idRe is what a provider id must match before it is used.
var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)

// Errors are fixed strings: they never carry a key, a token, a header, a URL
// or a response body, so they are safe to show or store.
var (
	errProviderDown      = errors.New("payment provider unreachable")
	errProviderRefused   = errors.New("payment provider refused the request")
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

// checkoutURLOK reports whether a URL a provider answered is one the customer
// may be sent to: https, no user info, no port, and a known checkout host.
func checkoutURLOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" {
		return false
	}
	return checkoutHosts[u.Host]
}

// stripeSession is the part of a checkout session the plugin reads.
type stripeSession struct {
	ID            string `json:"id"`
	URL           string `json:"url"`
	Status        string `json:"status"`
	PaymentStatus string `json:"payment_status"`
}

// stripeCall runs one Stripe API request with the secret key. A form body is
// sent form-encoded. The answer is decoded into out for a 2xx status; every
// other status is an error without the answer's text.
func stripeCall(key, method, path string, form url.Values, idemKey string, dl deadline, out any) error {
	if key == "" {
		return errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + key, "Accept": "application/json"}
	body := ""
	if form != nil {
		headers["Content-Type"] = "application/x-www-form-urlencoded"
		body = form.Encode()
	}
	if idemKey != "" {
		headers["Idempotency-Key"] = idemKey
	}
	status, raw, err := fetchJSON(method, stripeAPI+path, headers, body, dl)
	if err != nil {
		return err
	}
	switch {
	case status >= 500 || status == 429:
		return errProviderDown
	case status < 200 || status > 299:
		return errProviderRefused
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return errProviderBadAnswer
	}
	return nil
}

// checkoutIn is what a deposit session is created for. Amount is what the
// server computed, in minor units.
type checkoutIn struct {
	QuoteID, AcceptanceID int64
	Version, Attempt      int
	Ref, Email, Currency  string
	Amount                int64
	SuccessURL, CancelURL string
	ExpiresAt             time.Time
	// DateID and HoldVersion name the date hold the deposit books; both are 0 on
	// a site without dates, and the form is then exactly what it always was.
	DateID      int64
	HoldVersion int
}

// stripeCreateSession opens a payment-mode Checkout session for one deposit and
// returns its id and the page to send the customer to. The idempotency key
// names the acceptance, the attempt and a hash of the stable parameters, which
// leave out expires_at because it moves with the clock: a retry of the same
// attempt carries the same key and Stripe answers with the session it already
// made, whatever expiry the retry asked for.
func stripeCreateSession(key string, o checkoutIn, dl deadline) (id, pageURL string, err error) {
	if o.Amount <= 0 || o.Amount > maxTotalCents {
		return "", "", errProviderRefused
	}
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(o.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(o.Amount, 10))
	form.Set("line_items[0][price_data][product_data][name]", "Deposit for quote "+o.Ref)
	form.Set("client_reference_id", fmt.Sprintf("quotes-%d", o.AcceptanceID))
	form.Set("metadata[hm_plugin]", "quotes")
	form.Set("metadata[quote_id]", strconv.FormatInt(o.QuoteID, 10))
	form.Set("metadata[version]", strconv.Itoa(o.Version))
	form.Set("metadata[acceptance_id]", strconv.FormatInt(o.AcceptanceID, 10))
	if o.DateID > 0 {
		form.Set("metadata[date_id]", strconv.FormatInt(o.DateID, 10))
		form.Set("metadata[hold_version]", strconv.Itoa(o.HoldVersion))
	}
	form.Set("success_url", o.SuccessURL)
	form.Set("cancel_url", o.CancelURL)
	if o.Email != "" {
		form.Set("customer_email", o.Email)
	}
	idem := fmt.Sprintf("quotes-%d-%d-%s", o.AcceptanceID, o.Attempt, attemptHash(form))
	form.Set("expires_at", strconv.FormatInt(o.ExpiresAt.Unix(), 10))
	var res stripeSession
	if err := stripeCall(key, "POST", "/v1/checkout/sessions", form, idem, dl, &res); err != nil {
		return "", "", err
	}
	if !idRe.MatchString(res.ID) || !strings.HasPrefix(res.ID, "cs_") || !checkoutURLOK(res.URL) {
		return "", "", errProviderBadAnswer
	}
	return res.ID, res.URL, nil
}

// refundIDRe is the shape payments.refund_id accepts.
var refundIDRe = regexp.MustCompile(`^re_[A-Za-z0-9]+$`)

// stripeExpireSession closes an open Checkout session, so a customer cannot
// pay for a hold that was released.
func stripeExpireSession(key, id string, dl deadline) error {
	if !idRe.MatchString(id) || !strings.HasPrefix(id, "cs_") {
		return errProviderRefused
	}
	return stripeCall(key, "POST", "/v1/checkout/sessions/"+id+"/expire", url.Values{}, "", dl, nil)
}

// stripeRefund refunds amount (minor units) of a payment. The idempotency key
// makes a retry reuse the refund the first call made.
func stripeRefund(key, paymentIntent string, amount int64, idemKey string, dl deadline) (refundID string, err error) {
	if !paymentIntentRe.MatchString(paymentIntent) || amount < 1 || amount > maxTotalCents {
		return "", errProviderRefused
	}
	form := url.Values{}
	form.Set("payment_intent", paymentIntent)
	form.Set("amount", strconv.FormatInt(amount, 10))
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeCall(key, "POST", "/v1/refunds", form, idemKey, dl, &res); err != nil {
		return "", err
	}
	if !refundIDRe.MatchString(res.ID) {
		return "", errProviderBadAnswer
	}
	return res.ID, nil
}

// stripeSessionDone reports whether Checkout session id holds the customer's
// money: paid, or complete but still unpaid (a delayed method in flight) while
// the local row, localStatus, is pending. A complete/unpaid session whose row
// the failure event already marked otherwise is a failed payment and may be
// retried. It only blocks a second charge; a payment is still confirmed by the
// signed webhook alone.
func stripeSessionDone(key, id, localStatus string, dl deadline) (bool, error) {
	if !idRe.MatchString(id) || !strings.HasPrefix(id, "cs_") {
		return false, errProviderRefused
	}
	var res stripeSession
	if err := stripeCall(key, "GET", "/v1/checkout/sessions/"+id, nil, "", dl, &res); err != nil {
		return false, err
	}
	if res.Status != "complete" {
		return false, nil
	}
	return res.PaymentStatus == "paid" || (res.PaymentStatus == "unpaid" && localStatus == "pending"), nil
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
