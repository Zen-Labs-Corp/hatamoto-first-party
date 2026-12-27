package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The Checkout of a desk-day hold. A hold is one pending purchase and N held
// day bookings (days_hold.go); one Checkout pays them all, one line per date.
// Like the class Checkout it never answers with Stripe's address (core refuses
// an off-site Location): the answer is a 303 to the details step, which prints
// the stored link.

// peekHold reports that a /checkout post names a hold, before any rule was
// applied (only the presence of the field is read).
func peekHold(r sdk.HTTPRequest) bool {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return false
	}
	v, err := url.ParseQuery(r.Body)
	return err == nil && v.Get("hold") != ""
}

// holdLoadSQL is the pending hold $1 as the Checkout needs it, null unless the
// purchase is pending and every booking of it is a held day whose hold has not
// lapsed. A paid-or-expired purchase is not a hold any more. dates are the
// days paid by card, each at unit_cents (its card_amount); covered counts the
// days the plan pays; amount_cents is what the purchase asks of the card.
const holdLoadSQL = `WITH p AS (SELECT pu.id, pu.customer_id, pu.product_id, pu.amount_cents, pu.currency, pu.checkout_url, pu.checkout_expires_at
     FROM cb_purchases pu WHERE pu.id = $1::bigint AND pu.status = 'pending'),
 bk AS (SELECT b.id, b.starts_at, b.card_amount, b.source = 'card' AND b.allowance_used = 0 AS card FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id
         WHERE b.purchase_id = $1::bigint AND b.status = 'held' AND b.hold_expires_at > now() AND s.kind = 'day'),
 tot AS (SELECT count(*) AS n FROM cb_bookings WHERE purchase_id = $1::bigint)
SELECT (SELECT jsonb_build_object('customer_id', c.id, 'signed_in', c.signed_in_at IS NOT NULL, 'email', c.email,
    'stripe_customer', CASE WHEN c.stripe_customer_mode = (SELECT mode FROM cb_stripe_state) THEN c.stripe_customer_id END,
    'product', pr.name, 'amount_cents', p.amount_cents, 'currency', p.currency,
    'unit_cents', COALESCE((SELECT max(bk.card_amount) FROM bk WHERE bk.card), pr.price_cents), 'covered', (SELECT count(*) FROM bk WHERE NOT bk.card),
    'checkout_url', CASE WHEN p.checkout_expires_at > now() THEN p.checkout_url END,
    'terms_ok', EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = c.id AND t.version = $2::int),
    'dates', (SELECT jsonb_agg(bk.starts_at ORDER BY bk.starts_at) FROM bk WHERE bk.card))
  FROM p JOIN cb_customers c ON c.id = p.customer_id AND c.anonymised_at IS NULL JOIN cb_products pr ON pr.id = p.product_id
 WHERE (SELECT count(*) FROM bk) > 0 AND (SELECT count(*) FROM bk) = (SELECT n FROM tot))`

// extendHoldSQL gives the held days of purchase $1 the full hold again, from
// the moment the Checkout is made, so the Checkout (31 minutes) always ends
// before the hold ($2 hold minutes plus 5).
const extendHoldSQL = `UPDATE cb_bookings SET hold_expires_at = now() + make_interval(mins => $2::int + 5), updated_at = now()
 WHERE purchase_id = $1::bigint AND status = 'held' AND hold_expires_at > now()`

// heldHold is what holdLoadSQL answers.
type heldHold struct {
	CustomerID     int64       `json:"customer_id"`
	SignedIn       bool        `json:"signed_in"`
	Email          string      `json:"email"`
	StripeCustomer string      `json:"stripe_customer"`
	Product        string      `json:"product"`
	UnitCents      int64       `json:"unit_cents"`
	AmountCents    int64       `json:"amount_cents"`
	Covered        int         `json:"covered"`
	Currency       string      `json:"currency"`
	CheckoutURL    string      `json:"checkout_url"`
	TermsOK        bool        `json:"terms_ok"`
	Dates          []time.Time `json:"dates"`
}

// holdPath is a place of /book for a hold token.
func holdPath(step, tok, e string) string {
	p := "/book?step=" + step + "&hold=" + url.QueryEscape(tok)
	if e != "" {
		p += "&e=" + e
	}
	return p
}

// serveDayCheckout answers POST /checkout for a hold: terms, then one Stripe
// Checkout with a line per date, or the day credits or the desk (days_convert.go).
// A signed-in customer must own the hold and send the csrf value; a visitor
// without a session is only the guest who made it (an unverified customer)
// and needs the form's time token. The token of the hold is never logged.
func serveDayCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	return privateNoStore(dayCheckout(r))
}

func dayCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	s, refuse := publicSettings("daycheckout")
	if refuse != nil {
		return *refuse
	}
	key, err := signingKey()
	if err != nil {
		logStep("daycheckout key", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	tok := v.Get("hold")
	pid, ok := verifyID(key, "hold", tok)
	if !ok {
		return see303("/day-pass", nil)
	}
	var hold *heldHold
	if err := dbJSON(holdLoadSQL, &hold, pid, s.TermsVersion); err != nil {
		logStep("daycheckout hold", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if hold == nil {
		return see303("/day-pass", url.Values{"e": {"closed"}})
	}

	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("daycheckout session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	switch {
	case sess != nil:
		if !ctEq(v.Get("csrf"), sess.CSRF) || sess.CustomerID != hold.CustomerID {
			return plain(http.StatusForbidden, "Forbidden")
		}
	case s.siteSignin():
		return signinRedirect(s, "/day-pass")
	case hold.SignedIn || !tokenFresh(key, v.Get("ft"), signinMinAge):
		return plain(http.StatusForbidden, "Forbidden")
	}
	back := func(step, e string) sdk.HTTPResponse {
		return seePath(holdPath(step, tok, e), cookies...)
	}

	if v.Get("terms") != "" {
		if err := dbJSON(termsSQL, &struct{}{}, hold.CustomerID, s.TermsVersion, ""); err != nil {
			logStep("daycheckout terms", err)
			return plain(http.StatusServiceUnavailable, "try again later")
		}
	} else if !hold.TermsOK {
		return back("details", "terms")
	}
	if hold.AmountCents == 0 {
		if sess == nil { // a free booking needs a verified customer too
			return plain(http.StatusForbidden, "Forbidden")
		}
		return confirmCovered(pid, hold.CustomerID, s, back, "daycheckout")
	}
	if use := v.Get("use"); use != "" {
		if sess == nil { // credits and the desk need a verified customer
			return plain(http.StatusForbidden, "Forbidden")
		}
		return payHoldOtherwise(use, pid, hold, s, back)
	}
	if hold.CheckoutURL != "" {
		return back("details", "") // the page prints the stored link
	}

	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("daycheckout stripe", err)
		return back("details", "pay")
	}
	if !cfg.ready() {
		return back("details", "pay")
	}
	ensureStripeMode(cfg)
	dl := newDeadline(checkoutBudget)
	origin := siteOrigin()
	release := func() sdk.HTTPResponse {
		if err := dbJSON(releasePurchaseSQL, &struct{}{}, pid); err != nil {
			logStep("daycheckout release", err)
		}
		q := url.Values{"e": {"busy"}}
		if len(hold.Dates) > 0 {
			q.Set("dates", dayList(hold.Dates, s.Loc))
		}
		return see303("/day-pass", q, cookies...)
	}
	if origin == "" {
		return release()
	}
	if err := dbExec(extendHoldSQL, pid, s.HoldMinutes); err != nil {
		logStep("daycheckout extend", err)
		return release()
	}
	spid := strconv.FormatInt(pid, 10)
	expires := now().Add(checkoutLife)
	form := url.Values{
		"mode":                {"payment"},
		"client_reference_id": {spid},
		"success_url":         {origin + holdPath("booked", tok, "")},
		"cancel_url":          {origin + holdPath("details", tok, "")},
		"expires_at":          {strconv.FormatInt(expires.Unix(), 10)},
	}
	for i, d := range hold.Dates {
		p := "line_items[" + strconv.Itoa(i) + "]"
		form.Set(p+"[price_data][currency]", strings.ToLower(hold.Currency))
		form.Set(p+"[price_data][unit_amount]", strconv.FormatInt(hold.UnitCents, 10))
		form.Set(p+"[price_data][product_data][name]", hold.Product+", "+d.In(s.Loc).Format("Mon 2 Jan"))
		form.Set(p+"[quantity]", "1")
	}
	meta := map[string]string{"cb_purchase": spid, "cb_hold": spid, "cb_customer": strconv.FormatInt(hold.CustomerID, 10), "cb_site": markerOf(origin)}
	for k, val := range meta {
		form.Set("metadata["+k+"]", val)
		form.Set("payment_intent_data[metadata]["+k+"]", val)
	}
	if hold.StripeCustomer != "" {
		form.Set("customer", hold.StripeCustomer)
	} else {
		form.Set("customer_creation", "always")
		form.Set("customer_email", hold.Email)
	}
	checkoutOptions(form, s, hold.StripeCustomer != "")
	var out struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := stripeCall(cfg, "POST", "/v1/checkout/sessions", form, idemKey("cbdh", spid, attemptHash(form)), dl, &out); err != nil {
		logStep("daycheckout stripe", err)
		return release()
	}
	if !stripeIDRe.MatchString(out.ID) || !checkoutURLOK(out.URL) {
		logStep("daycheckout stripe", errProviderBadAnswer)
		return release()
	}
	if err := dbExec(storeCheckoutSQL, pid, out.ID, out.URL, expires.UTC().Format(time.RFC3339)); err != nil {
		// Nobody saw the link, so nobody pays this session; the hold lapses by itself.
		logStep("daycheckout store", err)
	}
	return back("details", "")
}

// dayList is the dates of a hold as the strip's comma list, in local days.
func dayList(ts []time.Time, loc *time.Location) string {
	days := make([]string, len(ts))
	for i, t := range ts {
		days[i] = t.In(loc).Format(dayLayout)
	}
	return strings.Join(days, ",")
}

// payHoldOtherwise pays a hold with the customer's day credits (use=credits)
// or leaves it to the desk (use=desk, when the site allows it): all dates or
// none. The open Checkout of the hold, if any, is expired after the hold was
// converted.
func payHoldOtherwise(use string, pid int64, hold *heldHold, s settings, back func(step, e string) sdk.HTTPResponse) sdk.HTTPResponse {
	kind := map[string]string{"credits": "credit", "desk": "desk"}[use]
	if kind == "" {
		return back("details", "")
	}
	var checkoutID *string
	if err := dbJSON(openCheckoutIDSQL, &checkoutID, pid); err != nil {
		logStep("daycheckout open", err)
	}
	res, err := convertHold(pid, hold.CustomerID, kind, s)
	if err != nil {
		logStep("daycheckout convert", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	switch res.Reason {
	case "ok":
		if checkoutID != nil {
			expireHoldCheckout(*checkoutID)
		}
		return back("booked", "")
	case "terms":
		return back("details", "terms")
	case "closed":
		return see303("/day-pass", url.Values{"e": {"closed"}})
	case "busy":
		return back("details", "busy")
	}
	return back("details", "pay")
}
