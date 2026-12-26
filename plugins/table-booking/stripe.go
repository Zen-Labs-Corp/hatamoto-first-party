package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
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
)

var declineCodeRe = regexp.MustCompile(`^[a-z_]{1,64}$`)

// stripeDecline is what is read of a 402 answer, and nothing else of its body.
type stripeDecline struct {
	Code     string // authentication_required, card_declined, ...
	IntentID string // the pi_ id the failed charge belongs to, "" when absent
}

// stripeCall runs one Stripe API request with the secret key. A form body is
// sent form-encoded. The answer is decoded into out for a 2xx status; every
// other status is an error without the answer's text.
func stripeCall(k stripeKeys, method, path string, form url.Values, idem string, dl deadline, out any) error {
	_, err := stripeCallErr(k, method, path, form, idem, dl, out)
	return err
}

// stripeCallErr is stripeCall that also decodes, for a 402 only, the error code
// and the payment intent id (idRe-checked). A 402 is still an error.
func stripeCallErr(k stripeKeys, method, path string, form url.Values, idem string, dl deadline, out any) (stripeDecline, error) {
	var dec stripeDecline
	if k.Secret == "" {
		return dec, errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + k.Secret, "Accept": "application/json"}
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
		return dec, err
	}
	switch {
	case status >= 500 || status == 429:
		return dec, errProviderDown
	case status == 401 || status == 403:
		return dec, errProviderAuth
	case status == 402:
		var e struct {
			Error struct {
				Code          string `json:"code"`
				PaymentIntent struct {
					ID string `json:"id"`
				} `json:"payment_intent"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil {
			if declineCodeRe.MatchString(e.Error.Code) {
				dec.Code = e.Error.Code
			}
			if idRe.MatchString(e.Error.PaymentIntent.ID) {
				dec.IntentID = e.Error.PaymentIntent.ID
			}
		}
		return dec, errProviderRefused
	case status < 200 || status > 299:
		return dec, errProviderRefused
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return dec, errProviderBadAnswer
	}
	return dec, nil
}

// stripeCreateCustomer makes a Stripe Customer that carries only the booking
// id in its metadata (no name, no email).
func stripeCreateCustomer(k stripeKeys, booking int64, idem string, dl deadline) (string, error) {
	site, err := installID()
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("metadata[tb_booking]", strconv.FormatInt(booking, 10))
	form.Set("metadata[tb_site]", site)
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeCall(k, "POST", "/v1/customers", form, idem, dl, &res); err != nil {
		return "", err
	}
	if !idRe.MatchString(res.ID) {
		return "", errProviderBadAnswer
	}
	return res.ID, nil
}

// sessionIn is what a Checkout session is created for. Amount is what the
// server computed, in minor units.
type sessionIn struct {
	Mode    string // "payment" | "setup"
	Kind    string // deposit, prepaid, enquiry (payment), guarantee (setup), fee (payment link); metadata tb_kind
	Booking int64  // metadata tb_booking and client_reference_id: the booking id, never a name or an email
	Enquiry int64  // kind "enquiry" only: metadata tb_enquiry and client_reference_id "enquiry-<id>"; Booking stays 0
	Gift    int64  // kind "gift" only: metadata tb_gift and client_reference_id "gift-<id>"; Booking and Enquiry stay 0
	Amount  int64  // payment mode: one price_data line
	// Lines is a prepaid payment only: one Checkout line per price, their sum is Amount. Empty = one Amount line.
	Lines    []sessionLine
	Currency string
	Label    string
	Customer string // setup mode (required) and the fee link
	Submit   string // custom_text[submit][message]: the stated fee (setup)
	// Promo lets the guest enter a promotion code: payment mode of a deposit or
	// a prepaid experience only, never setup and never the fee link.
	Promo     bool
	Success   string
	Cancel    string
	ExpiresAt time.Time
	Idem      string
}

// sessionLine is one Checkout line of a prepaid experience: a price and how many guests take it.
type sessionLine struct {
	Name string
	Unit int64 // minor units, > 0
	Qty  int
}

// linesOK: lines belong to a prepaid payment, each is a priced, named, counted
// line, and together they add up to the amount.
func linesOK(in sessionIn) bool {
	if in.Kind != "prepaid" || in.Mode != "payment" || len(in.Lines) > 50 {
		return false
	}
	var sum int64
	for _, l := range in.Lines {
		if len(l.Name) < 1 || len(l.Name) > 250 || l.Unit < 1 || l.Unit > maxTotalCents || l.Qty < 1 || l.Qty > 50 {
			return false
		}
		sum += l.Unit * int64(l.Qty)
	}
	return sum == in.Amount
}

// sessionInOK is the guard of stripeCreateSession: an enquiry session is a
// payment with an enquiry id and no booking, a gift session a payment with a
// gift id and neither; every other kind needs a booking and no enquiry or gift.
func sessionInOK(in sessionIn) bool {
	if len(in.Lines) > 0 && !linesOK(in) {
		return false
	}
	if in.Kind == "gift" {
		return in.Mode == "payment" && in.Gift > 0 && in.Booking == 0 && in.Enquiry == 0
	}
	if in.Kind == "enquiry" {
		return in.Mode == "payment" && in.Enquiry > 0 && in.Booking == 0 && in.Gift == 0
	}
	if in.Booking < 1 || in.Enquiry != 0 || in.Gift != 0 {
		return false
	}
	switch in.Mode {
	case "setup":
		return in.Kind == "guarantee" && in.Customer != ""
	case "payment":
		return in.Kind == "deposit" || in.Kind == "prepaid" || in.Kind == "fee"
	}
	return true // the mode switch below refuses any other
}

// stripeCreateSession opens a Checkout session and returns its id and the page
// to send the client to.
func stripeCreateSession(k stripeKeys, in sessionIn, dl deadline) (id, pageURL string, err error) {
	if !sessionInOK(in) {
		return "", "", errProviderRefused
	}
	// The booking kinds name their booking, the enquiry kind its enquiry, the
	// gift kind its card; they never mix, and no key of another kind is sent.
	ref, idKey, idVal := "", "tb_booking", strconv.FormatInt(in.Booking, 10)
	switch in.Kind {
	case "enquiry":
		idKey, idVal = "tb_enquiry", strconv.FormatInt(in.Enquiry, 10)
		ref = "enquiry-"
	case "gift":
		idKey, idVal = "tb_gift", strconv.FormatInt(in.Gift, 10)
		ref = "gift-"
	}
	ref += idVal
	site, err := installID()
	if err != nil {
		return "", "", err
	}
	form := url.Values{}
	form.Set("mode", in.Mode)
	form.Set("client_reference_id", ref)
	form.Set("metadata[tb_kind]", in.Kind)
	form.Set("metadata["+idKey+"]", idVal)
	form.Set("metadata[tb_site]", site)
	form.Set("success_url", in.Success)
	form.Set("cancel_url", in.Cancel)
	form.Set("expires_at", strconv.FormatInt(in.ExpiresAt.Unix(), 10))
	form.Set("locale", "auto")
	switch in.Mode {
	case "payment":
		form.Set("payment_method_types[0]", "card") // a delayed method (bank debit) would charge after the hold is gone
		if len(in.Lines) == 0 {
			form.Set("line_items[0][quantity]", "1")
			form.Set("line_items[0][price_data][currency]", strings.ToLower(in.Currency))
			form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(in.Amount, 10))
			form.Set("line_items[0][price_data][product_data][name]", in.Label)
		} else {
			for i, l := range in.Lines {
				p := "line_items[" + strconv.Itoa(i) + "]"
				form.Set(p+"[quantity]", strconv.Itoa(l.Qty))
				form.Set(p+"[price_data][currency]", strings.ToLower(in.Currency))
				form.Set(p+"[price_data][unit_amount]", strconv.FormatInt(l.Unit, 10))
				form.Set(p+"[price_data][product_data][name]", l.Name)
			}
		}
		// The intent of a fee link is not an off-session fee charge: its own
		// marker keeps the booking fallback of the webhook from settling an old row.
		intentKind := in.Kind
		if intentKind == "fee" {
			intentKind = "fee_link"
		}
		form.Set("payment_intent_data[metadata][tb_kind]", intentKind)
		form.Set("payment_intent_data[metadata]["+idKey+"]", idVal)
		form.Set("payment_intent_data[metadata][tb_site]", site)
		if in.Promo && (in.Kind == "deposit" || in.Kind == "prepaid") {
			form.Set("allow_promotion_codes", "true")
		}
	case "setup":
		form.Set("payment_method_types[0]", "card")
		form.Set("setup_intent_data[metadata][tb_booking]", idVal)
		form.Set("setup_intent_data[metadata][tb_site]", site)
		if in.Submit != "" {
			form.Set("custom_text[submit][message]", in.Submit)
		}
	default:
		return "", "", errProviderRefused
	}
	if in.Customer != "" {
		form.Set("customer", in.Customer)
	}
	var res struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := stripeCall(k, "POST", "/v1/checkout/sessions", form, in.Idem, dl, &res); err != nil {
		return "", "", err
	}
	if !idRe.MatchString(res.ID) || res.URL == "" {
		return "", "", errProviderBadAnswer
	}
	return res.ID, res.URL, nil
}

// stripeExpireSession closes a session whose booking could not be recorded.
func stripeExpireSession(k stripeKeys, id string, dl deadline) error {
	if !idRe.MatchString(id) {
		return errProviderRefused
	}
	return stripeCall(k, "POST", "/v1/checkout/sessions/"+id+"/expire", url.Values{}, "", dl, nil)
}

// stripeGetSetupIntent reads the saved card of a setup session.
func stripeGetSetupIntent(k stripeKeys, id string, dl deadline) (pm, customer, status string, err error) {
	if !idRe.MatchString(id) {
		return "", "", "", errProviderRefused
	}
	var res struct {
		Status        string `json:"status"`
		Customer      string `json:"customer"`
		PaymentMethod string `json:"payment_method"`
	}
	if err := stripeCall(k, "GET", "/v1/setup_intents/"+id, nil, "", dl, &res); err != nil {
		return "", "", "", err
	}
	if res.PaymentMethod != "" && !idRe.MatchString(res.PaymentMethod) || res.Customer != "" && !idRe.MatchString(res.Customer) {
		return "", "", "", errProviderBadAnswer
	}
	return res.PaymentMethod, res.Customer, res.Status, nil
}

// stripeChargeOffSession charges a saved card without the client present. A
// 402 comes back as a decline (with the intent id when Stripe gave one) and
// errProviderRefused; a 200 with a status other than succeeded (for example
// requires_action) comes back as status.
func stripeChargeOffSession(k stripeKeys, cus, pm string, amount int64, cur string, booking int64, idem string, dl deadline) (piID, status string, dec stripeDecline, err error) {
	if !idRe.MatchString(cus) || !idRe.MatchString(pm) || amount < 1 || amount > maxTotalCents {
		return "", "", dec, errProviderRefused
	}
	site, err := installID()
	if err != nil {
		return "", "", dec, err
	}
	form := url.Values{}
	form.Set("amount", strconv.FormatInt(amount, 10))
	form.Set("currency", strings.ToLower(cur))
	form.Set("customer", cus)
	form.Set("payment_method", pm)
	form.Set("off_session", "true")
	form.Set("confirm", "true")
	form.Set("metadata[tb_kind]", "fee")
	form.Set("metadata[tb_booking]", strconv.FormatInt(booking, 10))
	form.Set("metadata[tb_site]", site)
	var res struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	dec, err = stripeCallErr(k, "POST", "/v1/payment_intents", form, idem, dl, &res)
	if err != nil {
		return "", "", dec, err
	}
	if !idRe.MatchString(res.ID) {
		return "", "", dec, errProviderBadAnswer
	}
	return res.ID, res.Status, dec, nil
}

// stripeRefund refunds amount of a payment. The idempotency key makes a retry
// reuse the refund the first call made.
func stripeRefund(k stripeKeys, intent string, amount int64, idem string, dl deadline) (refundID string, err error) {
	if !idRe.MatchString(intent) || amount < 1 || amount > maxTotalCents {
		return "", errProviderRefused
	}
	form := url.Values{}
	form.Set("payment_intent", intent)
	form.Set("amount", strconv.FormatInt(amount, 10))
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeCall(k, "POST", "/v1/refunds", form, idem, dl, &res); err != nil {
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

// idemKey is the Idempotency-Key of one Stripe call:
// tb-<install>-<kind>-<id>-<attempt>. The install id keeps two sites that share
// a Stripe account from replaying each other's answers.
func idemKey(kind string, id int64, attempt int) (string, error) {
	site, err := installID()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("tb-%s-%s-%d-%d", site, kind, id, attempt), nil
}
