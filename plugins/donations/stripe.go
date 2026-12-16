package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// stripeTolerance is how far a webhook timestamp may be from the clock.
	stripeTolerance = 300 // seconds
	maxSigHeader    = 1024
	maxSigV1        = 8
	maxItemName     = 120
)

// stripeInterval maps a recurring frequency to Stripe's billing interval.
var stripeInterval = map[string]string{"monthly": "month", "yearly": "year", "weekly": "week"}

// sessionIn is what a Stripe session is created for. AmountMinor is what the
// server computed, in minor units. CancelPath is a site path.
type sessionIn struct {
	GiftID      int64
	AmountMinor int64
	Currency    string
	ItemName    string
	Email       string
	Frequency   string // one_off, monthly, yearly or weekly
	Customer    string // the donor's Stripe customer id, when known
	Retry       bool   // a second try after the customer id was dropped: a new idempotency key
	Origin      string
	CancelPath  string
}

// stripeSession is the part of a checkout session the plugin reads.
type stripeSession struct {
	ID              string            `json:"id"`
	URL             string            `json:"url"`
	Status          string            `json:"status"`
	PaymentStatus   string            `json:"payment_status"`
	AmountTotal     int64             `json:"amount_total"`
	Currency        string            `json:"currency"`
	PaymentIntent   string            `json:"payment_intent"`
	ClientReference string            `json:"client_reference_id"`
	Metadata        map[string]string `json:"metadata"`
}

// stripeCall runs one Stripe API request with the secret key. A form body is
// sent form-encoded. The answer is decoded into out for a 2xx status; every
// other status is an error without the answer's text.
func stripeCall(s settings, method, path string, form url.Values, idemKey string, dl deadline, out any) error {
	if s.StripeKey == "" {
		return errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + s.StripeKey, "Accept": "application/json"}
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
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error.Code == "resource_missing" {
			return errResourceMissing
		}
		return errProviderRefused
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return errProviderBadAnswer
	}
	return nil
}

// errResourceMissing is a refusal because Stripe does not know an object we named (for example a customer).
var errResourceMissing = fmt.Errorf("%w: no such resource", errProviderRefused)

// stripeCreateSession opens a Checkout session (one-off payment or subscription) for a gift and returns
// its id and the page to send the donor to. The gift id is unique, so the
// parameters never differ for one idempotency key.
func stripeCreateSession(s settings, in sessionIn) (id, pageURL string, err error) {
	gift := strconv.FormatInt(in.GiftID, 10)
	form := url.Values{}
	if iv, ok := stripeInterval[in.Frequency]; ok {
		form.Set("mode", "subscription")
		form.Set("line_items[0][price_data][recurring][interval]", iv)
		form.Set("subscription_data[metadata][gift_id]", gift)
		form.Set("subscription_data[metadata][gift_tag]", giftTag(s.StripeHook, in.GiftID))
		form.Set("metadata[gift_tag]", giftTag(s.StripeHook, in.GiftID))
	} else {
		form.Set("mode", "payment")
		form.Set("submit_type", "donate")
	}
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(in.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(in.AmountMinor, 10))
	form.Set("line_items[0][price_data][product_data][name]", capRunes(in.ItemName, maxItemName))
	form.Set("client_reference_id", gift)
	form.Set("metadata[gift_id]", gift)
	form.Set("success_url", in.Origin+"/donate/thanks?session_id={CHECKOUT_SESSION_ID}")
	form.Set("cancel_url", in.Origin+in.CancelPath)
	if strings.HasPrefix(in.Customer, "cus_") && idRe.MatchString(in.Customer) {
		form.Set("customer", in.Customer) // exclusive with customer_email
	} else if in.Email != "" {
		form.Set("customer_email", in.Email)
	}
	key := "donations-gift-" + gift + "-create"
	if in.Retry {
		key += "-nocustomer"
	}
	var res stripeSession
	if err := stripeCall(s, "POST", "/v1/checkout/sessions", form, key, deadline{}, &res); err != nil {
		return "", "", err
	}
	if !strings.HasPrefix(res.ID, "cs_") || !idRe.MatchString(res.ID) || !checkoutURLOK(res.URL) {
		return "", "", errProviderRefused
	}
	return res.ID, res.URL, nil
}

// stripeGetSession reads a session, to reconcile a gift when the donor
// returns before the webhook arrived.
func stripeGetSession(s settings, id string) (stripeSession, error) {
	var res stripeSession
	if !idRe.MatchString(id) {
		return res, errProviderRefused
	}
	err := stripeCall(s, "GET", "/v1/checkout/sessions/"+id, nil, "", deadline{}, &res)
	return res, err
}

// stripeInvoicePaymentIntent finds the payment intent that paid an invoice, for
// API versions whose invoice object no longer carries it. "" when there is none.
func stripeInvoicePaymentIntent(s settings, invoiceID string) (string, error) {
	if !invIDRe.MatchString(invoiceID) {
		return "", errProviderRefused
	}
	var res struct {
		Data []struct {
			Payment struct {
				Type          string `json:"type"`
				PaymentIntent string `json:"payment_intent"`
			} `json:"payment"`
		} `json:"data"`
	}
	if err := stripeCall(s, "GET", "/v1/invoice_payments?invoice="+invoiceID+"&status=paid", nil, "", deadline{}, &res); err != nil {
		return "", err
	}
	for _, d := range res.Data {
		if d.Payment.Type == "payment_intent" && piIDRe.MatchString(d.Payment.PaymentIntent) {
			return d.Payment.PaymentIntent, nil
		}
	}
	return "", nil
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
