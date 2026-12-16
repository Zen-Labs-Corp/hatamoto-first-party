package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const portalWait = 8 * time.Second // inside the 10 s http_handle limit

const (
	msgPortalExpired = "Enter your email to get a new link."
	msgPortalBusy    = "This page could not be opened. Please try again in a moment."

	// portalSubSQL is the Stripe customer of one running gift of one donor.
	portalSubSQL = `SELECT jsonb_build_object('customer', COALESCE(stripe_customer_id, '')) FROM subscriptions
WHERE id = $1::bigint AND donor_id = $2::bigint AND status IN ('active', 'past_due')`
)

var customerRe = regexp.MustCompile(`^cus_[A-Za-z0-9]+$`)

func queryFirst(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// serveManagePortal is GET /manage/portal: a donor with a session token and
// one of their own running gifts gets a page with one link to Stripe's billing
// portal. The customer id comes from the database, never from the request, and
// Stripe's error text is never shown.
func serveManagePortal(r sdk.HTTPRequest) sdk.HTTPResponse {
	expired := messagePage(http.StatusGone, "This link has expired", msgPortalExpired, pathManage, "Send me a new link")
	busy := messagePage(http.StatusServiceUnavailable, "Try again later", msgPortalBusy, pathManage, "Back")

	t := queryFirst(r, "t")
	sid, _ := strconv.ParseInt(queryFirst(r, "s"), 10, 64)
	if !tokenRe.MatchString(t) || sid <= 0 {
		return expired
	}
	sess, err := kvLookup(tokenKey("sess", t))
	if err != nil {
		logWarn("portal session " + hostCode(err))
		return busy
	}
	if !sess.Found || sess.Value.DonorID <= 0 {
		return expired
	}
	var sub struct {
		Customer string `json:"customer"`
	}
	if err := dbJSON(portalSubSQL, &sub, sid, sess.Value.DonorID); err == errNoRows {
		return expired
	} else if err != nil {
		logWarn("portal lookup " + hostCode(err))
		return busy
	}
	if !customerRe.MatchString(sub.Customer) {
		return expired
	}
	s, ok := loadSettings()
	if !ok || !s.stripeReady() {
		return busy
	}
	var out struct {
		URL string `json:"url"`
	}
	form := url.Values{"customer": {sub.Customer}, "return_url": {siteOrigin() + pathManage}} // no session token: Stripe keeps return URLs
	err = stripeCall(s, "POST", "/v1/billing_portal/sessions", form, "", newDeadline(portalWait), &out)
	if err != nil || !portalURLOK(out.URL) {
		if err != nil {
			logWarn("portal " + err.Error())
		} else {
			logWarn("portal address")
		}
		return busy
	}
	// TODO: answer with a 303 once the host lets a plugin redirect to a listed
	// off-site host (redirect_hosts); until then the donor follows a link.
	return messagePage(http.StatusOK, "Manage your payment", "Your card and your gifts are managed on Stripe.", out.URL, "Continue to Stripe")
}
