package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /checkout", serveCheckout) }

const (
	// checkoutLife is how long a Checkout session stays open. Stripe's
	// minimum is 30 minutes; the hold lasts hold_minutes plus 5.
	checkoutLife   = 31 * time.Minute
	checkoutBudget = 8 * time.Second // the whole route, with a 10 s hook limit
)

// payBack is the place a checkout answers with: the pay step of the class, or
// /pricing without one. The product stays in the query so the page knows what
// the customer was buying.
func payBack(product, session int64) string {
	p := strconv.FormatInt(product, 10)
	if session > 0 {
		return bookPath(session, "pay") + "&product=" + p
	}
	return "/pricing?product=" + p
}

// paidMark is added to the success URL of a purchase made on /pricing, so the
// page can say thanks. The return alone does not prove the payment, so it is
// only a mark for a line of text. The pay step has its own screens.
func paidMark(session int64) string {
	if session > 0 {
		return ""
	}
	return "&step=paid"
}

// seePay is the 303 back to payBack.
func seePay(product, session int64, cookies []sdk.SetCookie) sdk.HTTPResponse {
	q := url.Values{"product": {strconv.FormatInt(product, 10)}}
	if session > 0 {
		q.Set("session", strconv.FormatInt(session, 10))
		q.Set("step", "pay")
		return see303("/book", q, cookies...)
	}
	return see303("/pricing", q, cookies...)
}

// peekCheckout reads the product and session of a post before its rules were
// applied, only to say where a sign-in returns to.
func peekCheckout(r sdk.HTTPRequest) string {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return ""
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return ""
	}
	product, ok := parseSessionID(v.Get("product"))
	if !ok {
		return ""
	}
	session, _ := parseSessionID(v.Get("session"))
	return payBack(product, session)
}

// openCheckoutOf is the customer's open Checkout (its purchase and Stripe
// session) for the class $2, or for the product $3 when $2 is 0.
const openCheckoutOfSQL = `SELECT (SELECT jsonb_build_object('purchase_id', p.id, 'checkout_id', p.stripe_checkout_id)
  FROM cb_purchases p LEFT JOIN cb_bookings b ON b.purchase_id = p.id AND b.status = 'held'
 WHERE p.customer_id = $1::bigint AND p.status = 'pending' AND p.stripe_checkout_id IS NOT NULL AND p.checkout_expires_at > now()
   AND CASE WHEN $2::bigint > 0 THEN b.session_id = $2::bigint ELSE p.product_id = $3::bigint END
 ORDER BY p.id DESC LIMIT 1)`

// serveCheckout answers POST /checkout: the customer chose a product (and
// maybe the class it is for). The price, currency and kind come from the
// product row, never from the form: only product, session and action are
// read. The answer is always a 303 within the site: the page it returns to
// prints the one checked link to Stripe's page, because core refuses a
// Location off the site.
func serveCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	res := checkout(r)
	return privateNoStore(res)
}

func checkout(r sdk.HTTPRequest) sdk.HTTPResponse {
	if peekRoomHold(r) {
		return serveRoomCheckout(r)
	}
	if peekHold(r) {
		return serveDayCheckout(r)
	}
	v, sess, cookies, refuse := customerForm(r, peekCheckout(r))
	if refuse != nil {
		return *refuse
	}
	product, ok := parseSessionID(v.Get("product"))
	if !ok {
		return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
	}
	var session int64
	if raw := v.Get("session"); raw != "" {
		if session, ok = parseSessionID(raw); !ok {
			return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
		}
	}
	if v.Get("pay") == "desk" {
		if session == 0 {
			return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
		}
		return bookSource(v, sess, cookies, session, "desk")
	}
	action := v.Get("action")
	if action != "" && action != "abandon" {
		return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
	}
	back := func() sdk.HTTPResponse { return seePay(product, session, cookies) }

	s, err := loadSettings()
	if err != nil {
		logStep("checkout settings", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("checkout stripe", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if !cfg.ready() {
		return back() // the page offers the desk only
	}
	ensureStripeMode(cfg)
	dl := newDeadline(checkoutBudget)

	if action == "abandon" {
		var open *struct {
			PurchaseID int64  `json:"purchase_id"`
			CheckoutID string `json:"checkout_id"`
		}
		if err := dbJSON(openCheckoutOfSQL, &open, sess.CustomerID, session, product); err != nil {
			logStep("checkout abandon", err)
			return back()
		}
		if open == nil {
			return back()
		}
		// Stripe refuses to expire a session that was paid: then nothing is
		// released and the payment grants as usual.
		if err := stripeExpireSession(cfg, open.CheckoutID, dl); err != nil {
			logStep("checkout expire", err)
			return back()
		}
		if err := dbJSON(releasePurchaseSQL, &struct{}{}, open.PurchaseID); err != nil {
			logStep("checkout release", err)
		}
		return back()
	}

	if session > 0 {
		// The class's rule: a class this visitor cannot book sells nothing,
		// and one that is included for them needs no purchase.
		switch gate, err := ruleGate(session, sess.Level, sess.Tiers); {
		case err != nil:
			logStep("checkout rule", err)
			return back()
		case gate == "closed":
			return back()
		case gate == "included":
			return seeBook(session, "confirm", cookies)
		case gate == "age":
			return seeBook(session, "", cookies) // the page asks who is coming and pays at the desk
		}
		// A card checkout holds one unnamed place: a party pays at the desk.
		if len(v["attendee"]) > 0 || len(v["new_name"]) > 0 {
			var saved []savedAttendee
			if err := dbJSON(savedAttendeesSQL, &saved, sess.CustomerID); err != nil {
				logStep("checkout attendees", err)
				return back()
			}
			if att, why, ok := parseAttendees(v, saved, s.MaxAttendees, now().In(s.Loc)); !ok || why != "" || len(att) > 1 {
				return seeBook(session, "card", cookies)
			}
		}
	}
	category := ""
	if session > 0 {
		var classID *string
		if err := dbJSON(sessionClassSQL, &classID, session); err != nil {
			logStep("checkout class", err)
			return back()
		}
		if classID != nil {
			category = classCategory(*classID)
		}
	}
	st, err := startCheckout(product, sess.CustomerID, session, category, s)
	if err != nil {
		logStep("checkout start", err)
		return back()
	}
	switch st.Reason {
	case "ok":
	case "terms":
		return seeBook(session, "terms", cookies)
	case "full":
		return seeBook(session, "waitlist", cookies)
	case "already":
		return seeBook(session, "booked", cookies)
	default: // open (the page prints the stored link), intro, closed, product, busy
		return back()
	}

	release := func() sdk.HTTPResponse {
		if err := dbJSON(releasePurchaseSQL, &struct{}{}, st.PurchaseID); err != nil {
			logStep("checkout release", err)
		}
		return back()
	}
	origin := siteOrigin()
	if origin == "" {
		return release()
	}
	pid := strconv.FormatInt(st.PurchaseID, 10)
	meta := map[string]string{"cb_purchase": pid, "cb_customer": strconv.FormatInt(sess.CustomerID, 10), "cb_site": markerOf(origin)}
	if st.BookingID > 0 {
		meta["cb_booking"] = strconv.FormatInt(st.BookingID, 10)
	}
	expires := now().Add(checkoutLife)
	form := url.Values{
		"line_items[0][price]":    {st.PriceID},
		"line_items[0][quantity]": {"1"},
		"client_reference_id":     {pid},
		"success_url":             {origin + payBack(product, session) + paidMark(session)},
		"cancel_url":              {origin + payBack(product, session)},
		"expires_at":              {strconv.FormatInt(expires.Unix(), 10)},
	}
	holder := "payment_intent_data"
	if st.Kind == "membership" {
		form.Set("mode", "subscription")
		holder = "subscription_data"
	} else {
		form.Set("mode", "payment")
		if st.StripeCustomer == "" {
			form.Set("customer_creation", "always")
		}
	}
	for k, val := range meta {
		form.Set("metadata["+k+"]", val)
		form.Set(holder+"[metadata]["+k+"]", val)
	}
	if st.StripeCustomer != "" {
		form.Set("customer", st.StripeCustomer)
	} else {
		form.Set("customer_email", st.Email)
	}
	checkoutOptions(form, s, st.StripeCustomer != "")
	var out struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := stripeCall(cfg, "POST", "/v1/checkout/sessions", form, idemKey("cbco", pid, attemptHash(form)), dl, &out); err != nil {
		logStep("checkout stripe", err)
		return release()
	}
	if !stripeIDRe.MatchString(out.ID) || !checkoutURLOK(out.URL) {
		logStep("checkout stripe", errProviderBadAnswer)
		return release()
	}
	if err := dbExec(storeCheckoutSQL, st.PurchaseID, out.ID, out.URL, expires.UTC().Format(time.RFC3339)); err != nil {
		// The customer never saw the link, so nobody pays this session; the
		// hold lapses by itself.
		logStep("checkout store", err)
	}
	return back()
}
