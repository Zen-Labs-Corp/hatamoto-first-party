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

var (
	emailRe    = regexp.MustCompile(`^[^@\s]{1,64}@[^@\s]{1,190}\.[^@\s]{2,}$`)
	postcodeRe = regexp.MustCompile(`^[A-Z]{1,2}[0-9][A-Z0-9]?[0-9][A-Z]{2}$`)
)

const (
	maxFirstName = 100
	maxTribute   = 120
	maxHouse     = 100
	maxBackValue = 250 // bytes: the host drops a query value over 256

	msgFreq      = "This gift frequency is not available. Choose another one."
	msgAmount    = "Enter an amount, for example 25."
	msgFor       = "This gift destination is not available. Choose another one."
	msgEmail     = "Enter your email address, for your receipt."
	msgNoSite    = "The site address has not been set yet, so gifts cannot be taken. Please try again later."
	msgNoSiteLog = "site address not set: set it in the site settings, gifts and manage links are refused until then"
	msgBusy      = "Many people are giving right now. Please try again in a minute."
	msgProvider  = "Payments are not available right now. Please try again in a few minutes."
	// last_gift_at is set when a gift is paid, never at checkout start: a post
	// with someone else's address must not keep that donor's data alive.
	// The consent choice is kept on the gift; the webhook applies it to the
	// donor once the gift is paid.
	insertGiftSQL = `WITH d AS (INSERT INTO donors (email, email_lc)
 VALUES ($1::text, lower($1::text))
 ON CONFLICT (email_lc) DO UPDATE SET email = donors.email
 RETURNING id, stripe_customer_id)
INSERT INTO gifts (donor_id, marketing_consent, first_name, last_name, tribute_name, amount_minor, currency, designation_kind, designation_ref, designation_label, frequency)
SELECT d.id, $2::boolean, $3::text, $4::text, $5::text, $6::bigint, $7::text, $8::text, $9::text, $10::text, $11::text FROM d
RETURNING jsonb_build_object('id', id, 'customer', COALESCE((SELECT stripe_customer_id FROM d), ''))`
	msgGAName     = "For Gift Aid, enter your first and last name."
	msgGAHouse    = "For Gift Aid, enter your house name or number."
	msgGAPostcode = "For Gift Aid, enter a UK postcode, for example SW1A 1AA."
	// insertGiftDeclaredSQL is insertGiftSQL plus the Gift Aid declaration, in
	// one statement so a gift never lacks the declaration made with it.
	insertGiftDeclaredSQL = `WITH d AS (INSERT INTO donors (email, email_lc)
 VALUES ($1::text, lower($1::text))
 ON CONFLICT (email_lc) DO UPDATE SET email = donors.email
 RETURNING id, stripe_customer_id),
g AS (INSERT INTO gifts (donor_id, marketing_consent, first_name, last_name, tribute_name, amount_minor, currency, designation_kind, designation_ref, designation_label, frequency)
 SELECT d.id, $2::boolean, $3::text, $4::text, $5::text, $6::bigint, $7::text, $8::text, $9::text, $10::text, $11::text FROM d
 RETURNING id, donor_id),
x AS (INSERT INTO giftaid_declarations (gift_id, donor_id, email_lc, first_name, last_name, house, postcode, scope, declaration_text)
 SELECT g.id, g.donor_id, lower($1::text), $3::text, $4::text, $12::text, $13::text, $14::text, $15::text FROM g)
SELECT jsonb_build_object('id', g.id, 'customer', COALESCE((SELECT stripe_customer_id FROM d), '')) FROM g`
	// clearCustomerSQL forgets a customer id Stripe does not know (a test-mode id
	// under live keys, or a customer deleted in the dashboard).
	clearCustomerSQL = `UPDATE donors SET stripe_customer_id = NULL WHERE email_lc = lower($1::text) AND stripe_customer_id = $2::text`
	// dropGiftSQL removes a pending gift whose Checkout session was refused, with its declaration.
	dropGiftSQL      = `WITH x AS (DELETE FROM giftaid_declarations WHERE gift_id = $1::bigint) DELETE FROM gifts WHERE id = $1::bigint AND status = 'pending'`
	attachSessionSQL = `UPDATE gifts SET stripe_session_id = $2::text, checkout_url = $3::text WHERE id = $1::bigint AND status = 'pending'`
)

// serveCheckout handles POST /checkout: validate the form, store a pending
// gift, open a Stripe Checkout session and answer 303 to its page on Stripe. The amount is always the server's own clamped value.
func serveCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, ok := loadSettings()
	if !ok {
		return unavailable()
	}
	if !s.stripeReady() {
		return see303(pathDonate, nil)
	}
	origin := siteOrigin()
	if origin == "" { // Stripe needs absolute return addresses; the Origin check has nothing to compare with
		logWarn(msgNoSiteLog)
		return refusedPage(http.StatusServiceUnavailable, []string{msgNoSite}, pathDonate)
	}
	v, code := parseForm(r, origin)
	if code != 0 {
		return plain(code, http.StatusText(code))
	}
	if formValue(v, "website") != "" { // the honeypot: bots fill every field
		return see303(pathDonate, nil)
	}

	forRaw := formValue(v, "for")
	freq := formValue(v, "freq")
	if freq == "" {
		freq = "one_off"
	}
	// A typed other amount counts when "Other" is chosen, and also when no
	// amount option matches (a form without script, or a stale one).
	amountRaw := formValue(v, "amount")
	if other := formValue(v, "other_amount"); amountRaw == "other" || (other != "" && !s.presetAmount(freq, amountRaw)) {
		amountRaw = other
	}
	back := backLink(forRaw, amountRaw, freq, v)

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
	first, last := capRunes(formValue(v, "first_name"), maxFirstName), capRunes(formValue(v, "last_name"), maxFirstName)
	declared := s.giftAidOn() && formValue(v, "gift_aid") == "on"
	house, postcode := capRunes(formValue(v, "house"), maxHouse), ""
	if declared {
		var pcOK bool
		if first == "" || last == "" {
			errs = append(errs, msgGAName)
		}
		if house == "" {
			errs = append(errs, msgGAHouse)
		}
		if postcode, pcOK = normPostcode(formValue(v, "postcode")); !pcOK {
			errs = append(errs, msgGAPostcode)
		}
	}
	if len(errs) > 0 {
		return refusedPage(http.StatusBadRequest, errs, back)
	}

	if capped, err := ipCapReached("cap:ip", r.AddrKey, ipCapLimit); err != nil {
		logWarn("ip cap " + hostCode(err))
	} else if capped {
		return refusedPage(http.StatusTooManyRequests, []string{msgBusy}, back)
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
	query := insertGiftSQL
	args := []any{email, formValue(v, "news") == "on", first, last,
		capRunes(formValue(v, "tribute"), maxTribute), minor, s.Currency, des.Kind, des.Ref, des.Label, freq}
	if declared { // the wording and scope are the settings', never the posted ones
		query = insertGiftDeclaredSQL
		args = append(args, house, postcode, s.GiftAidScope, s.giftAidWording())
	}
	err := dbJSON(query, &gift, args...)
	if err != nil || gift.ID < 1 {
		logWarn("store " + hostCode(err))
		return refusedPage(http.StatusServiceUnavailable, []string{msgProvider}, back)
	}

	cancel := url.Values{"for": {forRaw}, "amount": {decimalAmount(minor, s.Currency)}, "freq": {freq}}
	in := sessionIn{
		GiftID: gift.ID, AmountMinor: minor, Currency: s.Currency, ItemName: "Gift to " + des.Label,
		Email: email, Frequency: freq, Customer: gift.Customer, Origin: origin, CancelPath: pathDonate + "?" + cancel.Encode(),
	}
	sessionID, pageURL, err := stripeCreateSession(s, in)
	if errors.Is(err, errResourceMissing) && in.Customer != "" {
		// The stored customer may be unknown to these keys: forget it and go on with the email.
		if e := dbExec(clearCustomerSQL, email, in.Customer); e != nil {
			logWarn("clear customer " + hostCode(e))
		}
		in.Customer, in.Retry = "", true
		sessionID, pageURL, err = stripeCreateSession(s, in)
	}
	if err != nil {
		logWarn("session create")
		if errors.Is(err, errProviderRefused) { // a definite no: nothing exists at Stripe, drop the row
			if e := dbExec(dropGiftSQL, gift.ID); e != nil {
				logWarn("drop gift " + hostCode(e))
			}
		}
		status := http.StatusBadGateway
		if errors.Is(err, errProviderDown) {
			status = http.StatusServiceUnavailable
		}
		return refusedPage(status, []string{msgProvider}, back) // else the gift stays pending; cron expires it
	}
	if err := dbExec(attachSessionSQL, gift.ID, sessionID, pageURL); err != nil {
		logWarn("attach " + hostCode(err))
		return refusedPage(http.StatusServiceUnavailable, []string{msgProvider}, back)
	}
	if res, ok := seeOffsite(pageURL, checkoutHosts); ok {
		return res
	}
	logWarn("checkout address") // defensive: stripeCreateSession already refuses a foreign address
	return refusedPage(http.StatusBadGateway, []string{msgProvider}, back)
}

// clampMinor holds an amount inside min_amount..max_amount (whole units).
func clampMinor(minor int64, s settings) int64 {
	unit := int64(1)
	for range currencyExp(s.Currency) {
		unit *= 10
	}
	return min(max(minor, s.Min*unit), s.Max*unit)
}

// backLinkFields are the form fields a refused post hands back to the form, so
// the donor does not type them again. None is secret; the honeypot is not one.
var backLinkFields = []string{"first_name", "last_name", "email", "tribute", "news", "gift_aid", "house", "postcode"}

// backLink is the same-site link back to the form with the donor's choices.
func backLink(forRaw, amountRaw, freq string, v url.Values) string {
	q := url.Values{"freq": {freq}}
	if forRaw != "" {
		q.Set("for", forRaw)
	}
	if amountRaw != "" {
		q.Set("amount", amountRaw)
	}
	for _, k := range backLinkFields {
		if x := formValue(v, k); x != "" && len(x) <= maxBackValue { // longer values would not reach the form
			q.Set(k, x)
		}
	}
	return pathDonate + "?" + q.Encode()
}

const refusedCSS = `body{font:1rem/1.5 system-ui,sans-serif;color:#1a1a1a;background:#fff}main{max-width:36rem;margin:2rem auto;padding:0 1rem}` +
	`[role=alert]{border-left:.3rem solid #b00020;padding:.5rem 1rem;margin:1rem 0}h2{margin-top:0;font-size:1.1rem}a{color:#0b57d0}`

// refusedPage is the answer to a refused post: a plain HTML page with an error
// summary at the top and a link back to the form. It has no script and only a
// few style rules; everything echoed is escaped.
func refusedPage(status int, errs []string, back string) sdk.HTTPResponse {
	const title = "There is a problem with your gift"
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>" + title + "</title>\n<style>" + refusedCSS + "</style>\n</head>\n<body>\n<main>\n")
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

// normPostcode upper-cases a UK postcode, drops its spaces, checks the shape
// and returns it as "OUTWARD INWARD".
func normPostcode(v string) (string, bool) {
	pc := strings.ToUpper(strings.Join(strings.Fields(v), ""))
	if !postcodeRe.MatchString(pc) {
		return "", false
	}
	return pc[:len(pc)-3] + " " + pc[len(pc)-3:], true
}
