package main

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

var emailRe = regexp.MustCompile(`^[^@\s]{1,64}@[^@\s]{1,190}\.[^@\s]{2,}$`)

const (
	maxFirstName = 100
	maxTribute   = 120

	msgFreq     = "This gift frequency is not available. Choose another one."
	msgAmount   = "Enter an amount, for example 25."
	msgFor      = "This gift destination is not available. Choose another one."
	msgEmail    = "Enter your email address, for your receipt."
	msgBusy     = "Many people are giving right now. Please try again in a minute."
	msgProvider = "Payments are not available right now. Please try again in a few minutes."
	// The consent choice is kept on the gift; the webhook applies it to the
	// donor once the gift is paid.
	insertGiftSQL = `WITH d AS (INSERT INTO donors (email, email_lc, last_gift_at)
 VALUES ($1::text, lower($1::text), now())
 ON CONFLICT (email_lc) DO UPDATE SET last_gift_at = now()
 RETURNING id, stripe_customer_id)
INSERT INTO gifts (donor_id, marketing_consent, first_name, last_name, tribute_name, amount_minor, currency, designation_kind, designation_ref, designation_label, frequency)
SELECT d.id, $2::boolean, $3::text, $4::text, $5::text, $6::bigint, $7::text, $8::text, $9::text, $10::text, $11::text FROM d
RETURNING jsonb_build_object('id', id, 'customer', COALESCE((SELECT stripe_customer_id FROM d), ''))`
	// clearCustomerSQL forgets a customer id Stripe does not know (a test-mode id
	// under live keys, or a customer deleted in the dashboard).
	clearCustomerSQL = `UPDATE donors SET stripe_customer_id = NULL WHERE email_lc = lower($1::text) AND stripe_customer_id = $2::text`
	attachSessionSQL = `UPDATE gifts SET stripe_session_id = $2::text, checkout_url = $3::text WHERE id = $1::bigint AND status = 'pending'`
)

// serveCheckout handles POST /checkout: validate the form, store a pending
// gift, open a Stripe Checkout session and send the donor to /donate, which
// shows the link to pay. The amount is always the server's own clamped value.
func serveCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, ok := loadSettings()
	if !ok {
		return unavailable()
	}
	if !s.stripeReady() {
		return see303(pathDonate, nil)
	}
	v, code := parseForm(r, siteOrigin())
	if code != 0 {
		return plain(code, http.StatusText(code))
	}
	if formValue(v, "website") != "" { // the honeypot: bots fill every field
		return see303(pathDonate, nil)
	}

	forRaw := formValue(v, "for")
	amountRaw := formValue(v, "amount")
	if amountRaw == "other" {
		amountRaw = formValue(v, "other_amount")
	}
	freq := formValue(v, "freq")
	if freq == "" {
		freq = "one_off"
	}
	back := backLink(forRaw, amountRaw, freq)

	var errs []string
	if !s.offers(freq) {
		errs = append(errs, msgFreq)
	}
	minor, amountOK := toMinor(amountRaw, s.Currency)
	if amountOK {
		minor = clampMinor(minor, s)
	} else {
		errs = append(errs, msgAmount)
	}
	des, desOK := resolveDesignation(s, forRaw)
	if !desOK {
		errs = append(errs, msgFor)
	}
	email := formValue(v, "email")
	if !emailRe.MatchString(email) {
		errs = append(errs, msgEmail)
	}
	if len(errs) > 0 {
		return refusedPage(http.StatusBadRequest, errs, back)
	}

	if capped, err := sessionCapReached(s.MaxSessions); err != nil {
		logWarn("cap " + hostCode(err))
	} else if capped {
		return refusedPage(http.StatusTooManyRequests, []string{msgBusy}, back)
	}

	var gift struct {
		ID       int64  `json:"id"`
		Customer string `json:"customer"`
	}
	err := dbJSON(insertGiftSQL, &gift, email, formValue(v, "news") == "on",
		capRunes(formValue(v, "first_name"), maxFirstName), capRunes(formValue(v, "last_name"), maxFirstName),
		capRunes(formValue(v, "tribute"), maxTribute), minor, s.Currency, des.Kind, des.Ref, des.Label, freq)
	if err != nil || gift.ID < 1 {
		logWarn("store " + hostCode(err))
		return refusedPage(http.StatusServiceUnavailable, []string{msgProvider}, back)
	}

	origin := siteOrigin()
	cancel := url.Values{"for": {forRaw}, "amount": {decimalAmount(minor, s.Currency)}, "freq": {freq}}
	in := sessionIn{
		GiftID: gift.ID, AmountMinor: minor, Currency: s.Currency, ItemName: "Gift to " + des.Label,
		Email: email, Frequency: freq, Customer: gift.Customer, Origin: origin, CancelPath: pathDonate + "?" + cancel.Encode(),
	}
	sessionID, pageURL, err := stripeCreateSession(s, in)
	if errors.Is(err, errProviderRefused) && in.Customer != "" {
		// The stored customer may be unknown to these keys: forget it and go on with the email.
		if e := dbExec(clearCustomerSQL, email, in.Customer); e != nil {
			logWarn("clear customer " + hostCode(e))
		}
		in.Customer, in.Retry = "", true
		sessionID, pageURL, err = stripeCreateSession(s, in)
	}
	if err != nil {
		logWarn("session create")
		status := http.StatusBadGateway
		if errors.Is(err, errProviderDown) {
			status = http.StatusServiceUnavailable
		}
		return refusedPage(status, []string{msgProvider}, back) // the gift stays pending; cron expires it
	}
	if err := dbExec(attachSessionSQL, gift.ID, sessionID, pageURL); err != nil {
		logWarn("attach " + hostCode(err))
		return refusedPage(http.StatusServiceUnavailable, []string{msgProvider}, back)
	}
	return see303(pathDonate, url.Values{"session_id": {sessionID}})
}

// clampMinor holds an amount inside min_amount..max_amount (whole units).
func clampMinor(minor int64, s settings) int64 {
	unit := int64(1)
	for range currencyExp(s.Currency) {
		unit *= 10
	}
	return min(max(minor, s.Min*unit), s.Max*unit)
}

// backLink is the same-site link back to the form with the donor's choices.
func backLink(forRaw, amountRaw, freq string) string {
	q := url.Values{"freq": {freq}}
	if forRaw != "" {
		q.Set("for", forRaw)
	}
	if amountRaw != "" {
		q.Set("amount", amountRaw)
	}
	return pathDonate + "?" + q.Encode()
}

// refusedPage is the answer to a refused post: a plain HTML page with an error
// summary at the top and a link back to the form. It has no script and no
// inline style; everything echoed is escaped.
func refusedPage(status int, errs []string, back string) sdk.HTTPResponse {
	const title = "There is a problem with your gift"
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>" + title + "</title>\n</head>\n<body>\n<main>\n")
	b.WriteString("<h1>" + title + "</h1>\n")
	b.WriteString("<div role=\"alert\" aria-labelledby=\"err-h\">\n<h2 id=\"err-h\">There is a problem</h2>\n<ul>\n")
	for _, e := range errs {
		b.WriteString("<li>" + html.EscapeString(e) + "</li>\n")
	}
	b.WriteString("</ul>\n</div>\n")
	b.WriteString("<p><a href=\"" + html.EscapeString(back) + "\">Back to the form</a></p>\n</main>\n</body>\n</html>\n")
	return sdk.HTTPResponse{Status: status, Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"}, Body: b.String()}
}
