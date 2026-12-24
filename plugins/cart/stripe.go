package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// stripeTolerance is how far a webhook timestamp may be from the clock.
const stripeTolerance = 300 // seconds

const (
	maxSigHeader = 1024
	maxSigV1     = 8
	// maxProductName is Stripe's limit for a line item's name.
	maxProductName = 250
)

// stripeSession is the part of a checkout session the plugin reads.
type stripeSession struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// stripeCall runs one Stripe API request with the secret key. A form body is
// sent form-encoded. The answer is decoded into out for a 2xx status; every
// other status is an error without the answer's text.
func stripeCall(f flow, method, path string, form url.Values, idemKey string, dl deadline, out any) error {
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

// sessionKey is the idempotency key of one session attempt of an order. The
// form of an attempt is frozen (hold_until never moves within one), so a retry
// of the same attempt is the same call. It carries the order's random token,
// not its sequential id: Stripe keeps keys per account, and two sites on one
// account both count orders from 1.
func sessionKey(token string, attempt int) string {
	return "cart-" + token + "-" + strconv.Itoa(attempt)
}

// couponID is the id of the ad-hoc Stripe coupon of one session attempt: the
// token and the attempt only, no input text.
func couponID(token string, attempt int) string {
	return "cart-" + token + "-" + strconv.Itoa(attempt)
}

// couponKey is the idempotency key of the coupon create call.
func couponKey(token string, attempt int) string {
	return "cart-coupon-" + token + "-" + strconv.Itoa(attempt)
}

// stripeCreateCoupon creates the single-use coupon that takes the order's
// discount and the gift card part off the session: amount_off in the order's
// currency, once, one redemption. It returns the coupon's id. The name never
// carries the card's code.
func stripeCreateCoupon(f flow, o *orderView, attempt int, dl deadline) (string, error) {
	name := o.DiscountCode
	switch {
	case o.GiftcardTotal > 0 && o.DiscountTotal > 0 && name != "":
		name += " and gift card"
	case o.GiftcardTotal > 0 && o.DiscountTotal > 0:
		name = "Discount and gift card"
	case o.GiftcardTotal > 0:
		name = "Gift card"
	case name == "":
		name = "Discount"
	}
	v := url.Values{}
	v.Set("id", couponID(o.Token, attempt))
	v.Set("amount_off", strconv.FormatInt(o.DiscountTotal+o.GiftcardTotal, 10))
	v.Set("currency", strings.ToLower(o.Currency))
	v.Set("duration", "once")
	v.Set("max_redemptions", "1")
	v.Set("name", capRunes(name, maxProductName))
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeCall(f, "POST", "/v1/coupons", v, couponKey(o.Token, attempt), dl, &res); err != nil {
		return "", err
	}
	if res.ID != couponID(o.Token, attempt) {
		return "", errProviderBadAnswer
	}
	return res.ID, nil
}

var cusRe = regexp.MustCompile(`^cus_[A-Za-z0-9]{1,250}$`)

const (
	sqlStripeCustomer      = `SELECT to_jsonb(COALESCE((SELECT customer_id FROM stripe_customers WHERE subject = $1 AND live = $2), ''))`
	sqlStoreStripeCustomer = `INSERT INTO stripe_customers (subject, live, customer_id, created_at) VALUES ($1, $2, $3, $4::timestamptz) ON CONFLICT (subject, live) DO NOTHING`
	sqlDropStripeCustomer  = `DELETE FROM stripe_customers WHERE subject = $1 AND live = $2 AND customer_id = $3`
)

// stripeLive reports a live-mode secret key: test and live customers are
// separate at Stripe, so the mapping is kept per mode.
func stripeLive(f flow) bool {
	return strings.HasPrefix(f.StripeKey, "sk_live_") || strings.HasPrefix(f.StripeKey, "rk_live_")
}

// customerKey is the idempotency key of the customer of subject: one per
// subject and mode, so a retry never makes a second customer.
func customerKey(subject string, live bool) string {
	h := sha256.Sum256([]byte(subject))
	k := "cart-cus-" + hex.EncodeToString(h[:])
	if !live {
		k += "-test"
	}
	return k
}

// stripeCustomerFor is the Stripe customer of the order's member, made on
// first use. It returns "" (fail open: the session takes customer_email) when
// the setting is off, the order has no subject or anything fails. Subject,
// email and customer id are never logged.
func stripeCustomerFor(f flow, o *orderView, dl deadline) string {
	if !f.StripeCustomer || o.Subject == "" {
		return ""
	}
	live := stripeLive(f)
	var id string
	if dbJSON(sqlStripeCustomer, &id, o.Subject, live) != nil {
		return ""
	}
	if id != "" {
		return id
	}
	v := url.Values{}
	if o.CheckoutEmail != "" {
		v.Set("email", o.CheckoutEmail)
	}
	var res struct {
		ID string `json:"id"`
	}
	if stripeCall(f, "POST", "/v1/customers", v, customerKey(o.Subject, live), dl, &res) != nil || !cusRe.MatchString(res.ID) {
		return ""
	}
	if dbExec(sqlStoreStripeCustomer, o.Subject, live, res.ID, stamp(now())) != nil {
		return ""
	}
	// A racing request may have stored another id first: the stored one wins.
	id = ""
	if dbJSON(sqlStripeCustomer, &id, o.Subject, live) != nil || !cusRe.MatchString(id) {
		return ""
	}
	return id
}

// stripeDeleteCoupon deletes a coupon. It is built on fetchJSON because
// stripeCall cannot tell a missing coupon from a refusal: 2xx and 404 both mean
// it is gone; 429 and 5xx are a provider that is down, anything else a refusal.
func stripeDeleteCoupon(f flow, id string, dl deadline) error {
	if f.StripeKey == "" || !idRe.MatchString(id) {
		return errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + f.StripeKey, "Accept": "application/json"}
	status, _, err := fetchJSON("DELETE", stripeAPI+"/v1/coupons/"+id, headers, "", dl)
	switch {
	case status == 404 || (err == nil && status >= 200 && status <= 299):
		return nil
	case err != nil:
		return err
	case status >= 500 || status == 429:
		return errProviderDown
	}
	return errProviderRefused
}

// stripeCreateSession opens a Checkout session and returns its id and the
// page to send the buyer to.
func stripeCreateSession(f flow, form url.Values, idemKey string, dl deadline) (id, pageURL string, err error) {
	var res stripeSession
	if err := stripeCall(f, "POST", "/v1/checkout/sessions", form, idemKey, dl, &res); err != nil {
		return "", "", err
	}
	if !idRe.MatchString(res.ID) || res.URL == "" {
		return "", "", errProviderBadAnswer
	}
	return res.ID, res.URL, nil
}

// maxRefundAmount bounds a refund in minor units; a larger number is a
// mistake, not a refund.
const maxRefundAmount = 1_000_000_000

// refundKey is the idempotency key of the refund taken when refundedBefore
// minor units were already refunded. A retry of the same refund reuses it and
// gets the refund Stripe already made; a different amount on the same state
// is refused by Stripe, so a crash between Stripe and the database can never
// refund twice. It carries the order token, never its id or number.
func refundKey(token string, refundedBefore int64) string {
	return "cart-refund-" + token + "-" + strconv.FormatInt(refundedBefore, 10)
}

// stripeRefund refunds amount of a payment and returns the refund id.
func stripeRefund(f flow, paymentIntent string, amount int64, idemKey string, dl deadline) (string, error) {
	if !idRe.MatchString(paymentIntent) || amount < 1 || amount > maxRefundAmount {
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

// stripeRefundRow is one refund of a charge as Stripe lists it.
type stripeRefundRow struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
	Status string `json:"status"`
}

// stripeChargeRefunds lists the refunds of a charge, up to 100, keeping those
// that are made or on their way (succeeded, pending). The list is asked of
// Stripe rather than read from an event: newer API versions leave it out of
// the event. A restricted key needs Refunds: read for it.
func stripeChargeRefunds(f flow, chargeID string, dl deadline) ([]stripeRefundRow, error) {
	if !idRe.MatchString(chargeID) {
		return nil, errProviderRefused
	}
	var res struct {
		Data []stripeRefundRow `json:"data"`
	}
	if err := stripeCall(f, "GET", "/v1/refunds?charge="+url.QueryEscape(chargeID)+"&limit=100", nil, "", dl, &res); err != nil {
		return nil, err
	}
	var out []stripeRefundRow
	for _, r := range res.Data {
		if idRe.MatchString(r.ID) && r.Amount > 0 && (r.Status == "succeeded" || r.Status == "pending") {
			out = append(out, r)
		}
	}
	return out, nil
}

// stripeExpireSessionBy closes a session whose hold ended or that a new one
// replaced.
func stripeExpireSessionBy(f flow, id string, dl deadline) error {
	if !idRe.MatchString(id) {
		return errProviderRefused
	}
	return stripeCall(f, "POST", "/v1/checkout/sessions/"+id+"/expire", url.Values{}, "", dl, nil)
}

// sessionForm is the Checkout session of an order. Every amount comes from the
// order's stored lines and totals. Delivery orders collect an address for the
// country chosen at checkout only; rate carries the delivery estimate. A
// coupon is the order's discount; Stripe refuses it together with the
// promotion code box, so promo is only honoured without one.
func sessionForm(o orderView, f flow, origin string, rate cartmath.Rate, coupon string, promo bool, customer string) url.Values {
	v := url.Values{}
	cur := strings.ToLower(o.Currency)
	v.Set("mode", "payment")
	v.Set("client_reference_id", o.Token)
	v.Set("metadata[order_ref]", o.Token)
	for i, l := range o.Lines {
		p := "line_items[" + strconv.Itoa(i) + "]"
		name := l.Name
		if l.VariantLabel != "" {
			name += ", " + l.VariantLabel
		}
		v.Set(p+"[quantity]", strconv.Itoa(l.Qty))
		v.Set(p+"[price_data][currency]", cur)
		v.Set(p+"[price_data][unit_amount]", strconv.FormatInt(l.Unit, 10))
		v.Set(p+"[price_data][product_data][name]", capRunes(name, maxProductName))
		if l.TaxCode != "" {
			v.Set(p+"[price_data][product_data][tax_code]", l.TaxCode)
		}
		v.Set(p+"[price_data][tax_behavior]", taxBehavior(f))
	}
	nLines := len(o.Lines)
	if t := o.exclusiveTax(); t > 0 {
		nLines++
		// the tax of table mode with prices that exclude it: one line, from the stored order
		p := "line_items[" + strconv.Itoa(len(o.Lines)) + "]"
		v.Set(p+"[quantity]", "1")
		v.Set(p+"[price_data][currency]", cur)
		v.Set(p+"[price_data][unit_amount]", strconv.FormatInt(t, 10))
		v.Set(p+"[price_data][product_data][name]", "Tax")
		v.Set(p+"[price_data][tax_behavior]", "exclusive")
	}
	if o.Method == "delivery" {
		v.Set("shipping_address_collection[allowed_countries][0]", o.Country)
		if o.GiftcardTotal > 0 {
			// A coupon that takes the gift card off cannot take it off a shipping
			// option, so the delivery is a line the coupon covers like the rest.
			if o.ShippingTotal > 0 {
				p := "line_items[" + strconv.Itoa(nLines) + "]"
				v.Set(p+"[quantity]", "1")
				v.Set(p+"[price_data][currency]", cur)
				v.Set(p+"[price_data][unit_amount]", strconv.FormatInt(o.ShippingTotal, 10))
				v.Set(p+"[price_data][product_data][name]", capRunes("Delivery: "+o.RateName, maxProductName))
				if f.taxMode() == taxStripe {
					v.Set(p+"[price_data][product_data][tax_code]", taxCodeShipping)
				}
				v.Set(p+"[price_data][tax_behavior]", taxBehavior(f))
			}
		} else {
			s := "shipping_options[0][shipping_rate_data]"
			v.Set(s+"[type]", "fixed_amount")
			v.Set(s+"[fixed_amount][amount]", strconv.FormatInt(o.ShippingTotal, 10))
			v.Set(s+"[fixed_amount][currency]", cur)
			v.Set(s+"[display_name]", capRunes(o.RateName, maxProductName))
			if rate.DaysMin > 0 && rate.DaysMax >= rate.DaysMin {
				v.Set(s+"[delivery_estimate][minimum][unit]", "business_day")
				v.Set(s+"[delivery_estimate][minimum][value]", strconv.Itoa(rate.DaysMin))
				v.Set(s+"[delivery_estimate][maximum][unit]", "business_day")
				v.Set(s+"[delivery_estimate][maximum][value]", strconv.Itoa(rate.DaysMax))
			}
			v.Set(s+"[tax_behavior]", taxBehavior(f))
		}
	}
	if f.Phone {
		v.Set("phone_number_collection[enabled]", "true")
	}
	// Stripe refuses a customer together with customer_email.
	if customer != "" {
		v.Set("customer", customer)
		// With a customer Stripe saves what the buyer types only when told to, and
		// refuses automatic tax, tax-ID collection or a shipping address without it.
		if f.taxMode() == taxStripe {
			v.Set("customer_update[address]", "auto")
		}
		if o.Method == "delivery" {
			v.Set("customer_update[shipping]", "auto")
		}
		if f.TaxIDs {
			v.Set("customer_update[name]", "auto")
		}
	} else if o.CheckoutEmail != "" {
		v.Set("customer_email", o.CheckoutEmail)
	}
	if coupon != "" {
		v.Set("discounts[0][coupon]", coupon)
	} else if promo {
		v.Set("allow_promotion_codes", "true")
	}
	if f.taxMode() == taxStripe {
		v.Set("automatic_tax[enabled]", "true")
	}
	if f.TaxIDs {
		v.Set("tax_id_collection[enabled]", "true")
	}
	if f.Invoice {
		v.Set("invoice_creation[enabled]", "true")
	}
	v.Set("expires_at", strconv.FormatInt(o.HoldUntil.Unix(), 10))
	v.Set("success_url", origin+pathOrder+"?t="+o.Token+"&new=1")
	v.Set("cancel_url", origin+pathCheckout+"?step=pay&t="+o.Token)
	return v
}

func taxBehavior(f flow) string {
	if f.InclTax {
		return "inclusive"
	}
	return "exclusive"
}

// siteOrigin is the origin buyers reach the site at: the origin of the
// /checkout page's url (filled when the site address is set), which the host
// provides. It is empty when that is not known. It is never read from the
// request: a header the sender controls must not decide where Stripe sends the
// buyer back to.
func siteOrigin() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": pathCheckout}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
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
