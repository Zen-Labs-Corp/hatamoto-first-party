package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// stripeTolerance is how far a webhook timestamp may be from the clock.
const stripeTolerance = 300 // seconds

const (
	maxSigHeader = 1024
	maxSigV1     = 8
	// stripeMinLife is the shortest life Stripe gives a checkout session.
	stripeMinLife = 30 * time.Minute
	// maxTotalCents is the most a payment provider takes in one charge.
	maxTotalCents = 99999999
)

// payIn is what a Stripe session is created for. Amount is what the server
// computed, in minor units.
type payIn struct {
	BookingID  int64
	PayCode    string
	Email      string
	Title      string // product name shown at Stripe
	Currency   string
	Amount     int64
	SuccessURL string
	CancelURL  string
	ExpiresAt  time.Time
	Kind       string // metadata[kind] of the session; "" (a deposit) sends none
}

// stripeSession is the part of a checkout session the plugin reads.
type stripeSession struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	Status          string `json:"status"`
	PaymentStatus   string `json:"payment_status"`
	AmountTotal     int64  `json:"amount_total"`
	Currency        string `json:"currency"`
	PaymentIntent   string `json:"payment_intent"`
	ClientReference string `json:"client_reference_id"`
}

// stripeCall runs one Stripe API request with the secret key. A form body is
// sent form-encoded. The answer is decoded into out for a 2xx status; every
// other status is an error without the answer's text.
func stripeCall(f flowSettings, method, path string, form url.Values, idemKey string, dl deadline, out any) error {
	if f.StripeKey == "" {
		return errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + f.StripeKey, "Accept": "application/json"}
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

// stripeCreateSession opens a Checkout session for a booking and returns its id
// and the page to send the buyer to. The amount is one line item for the
// whole payment. The idempotency key covers every parameter of the call
// (amount, expiry, address, return URLs): an identical retry gives the same
// session, while a new attempt with other parameters gets a key of its own,
// because Stripe refuses a reused key with other parameters for 24 hours.
func stripeCreateSession(f flowSettings, o payIn) (id, pageURL string, err error) {
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(o.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(o.Amount, 10))
	form.Set("line_items[0][price_data][product_data][name]", o.Title)
	form.Set("client_reference_id", o.PayCode)
	form.Set("metadata[booking_id]", strconv.FormatInt(o.BookingID, 10))
	if o.Kind != "" {
		form.Set("metadata[kind]", o.Kind)
	}
	form.Set("success_url", o.SuccessURL)
	form.Set("cancel_url", o.CancelURL)
	form.Set("expires_at", strconv.FormatInt(o.ExpiresAt.Unix(), 10))
	if o.Email != "" {
		form.Set("customer_email", o.Email)
	}
	var res stripeSession
	if err := stripeCall(f, "POST", "/v1/checkout/sessions", form, idemKey(o.PayCode, "create-"+attemptHash(form)), deadline{}, &res); err != nil {
		return "", "", err
	}
	if !idRe.MatchString(res.ID) || res.URL == "" {
		return "", "", errProviderBadAnswer
	}
	return res.ID, res.URL, nil
}

// stripeGetSession reads a session, to reconcile a booking when the buyer
// returns before the webhook arrived.
func stripeGetSession(f flowSettings, id string) (stripeSession, error) {
	return stripeGetSessionBy(f, id, deadline{})
}

// stripeGetSessionBy is stripeGetSession within an overall deadline.
func stripeGetSessionBy(f flowSettings, id string, dl deadline) (stripeSession, error) {
	var res stripeSession
	if !idRe.MatchString(id) {
		return res, errProviderRefused
	}
	err := stripeCall(f, "GET", "/v1/checkout/sessions/"+id, nil, "", dl, &res)
	return res, err
}

// stripeExpireSession closes a session whose hold ended.
func stripeExpireSession(f flowSettings, id string) error {
	return stripeExpireSessionBy(f, id, deadline{})
}

// stripeExpireSessionBy is stripeExpireSession within an overall deadline.
func stripeExpireSessionBy(f flowSettings, id string, dl deadline) error {
	if !idRe.MatchString(id) {
		return errProviderRefused
	}
	return stripeCall(f, "POST", "/v1/checkout/sessions/"+id+"/expire", url.Values{}, "", dl, nil)
}

// stripeRefund refunds amount of a payment. The idempotency key makes a retry
// reuse the refund the first call made.
func stripeRefund(f flowSettings, paymentIntent string, amount int64, idemKey string, dl deadline) (refundID string, err error) {
	if !idRe.MatchString(paymentIntent) || amount < 1 || amount > maxTotalCents {
		return "", errProviderRefused
	}
	form := url.Values{}
	form.Set("payment_intent", paymentIntent)
	form.Set("amount", strconv.FormatInt(amount, 10))
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeCall(f, "POST", "/v1/refunds", form, idemKey, dl, &res); err != nil {
		return "", err
	}
	if !idRe.MatchString(res.ID) {
		return "", errProviderBadAnswer
	}
	return res.ID, nil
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

// idemKey is the Idempotency-Key of one Stripe call for a pay code.
func idemKey(payCode, what string) string { return "sb-" + payCode + "-" + what }
