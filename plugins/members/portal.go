package main

import (
	"net/http"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

const portalWait = 8 * time.Second // inside the 10 s http_handle limit

// servePortal answers GET /portal: a signed-in member with a Stripe customer
// gets a page with one link to their billing portal, where card, invoices,
// plan changes and cancellation live. Nothing is stored. The link is shown
// only after its host is checked; Stripe's error text is never shown.
func servePortal(r sdk.HTTPRequest) sdk.HTTPResponse {
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		logWarn("portal: session " + hostCode(err))
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", pathAccount)
	}
	if sess == nil || sess.Status != "active" {
		return see("/signin?from=" + url.QueryEscape(pathAccount))
	}
	plan, err := planOf(sess.MemberID)
	if err != nil {
		logWarn("portal: plan " + hostCode(err))
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", pathAccount)
	}
	if !stripeIDRe.MatchString(plan.CustomerID) {
		return see(pathSubscribe)
	}
	s, err := loadSettings()
	if err != nil {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", pathAccount)
	}
	if !s.stripeReady() {
		return noticePage(http.StatusOK, "Billing", "Billing is not set up on this site yet.", pathAccount)
	}
	origin, err := siteBase()
	if err != nil {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", pathAccount)
	}
	var out struct {
		URL string `json:"url"`
	}
	form := url.Values{"customer": {plan.CustomerID}, "return_url": {origin + pathAccount}}
	err = stripeCall(s, "POST", "/v1/billing_portal/sessions", form, "", newDeadline(portalWait), &out)
	if err != nil || !portalURLOK(out.URL) {
		if err != nil {
			logWarn("portal: " + err.Error())
		} else {
			logWarn("portal: unexpected address")
		}
		return noticePage(http.StatusServiceUnavailable, "Try again later", "Billing could not be opened. Please try again in a moment.", pathAccount)
	}
	return leavePage("Manage billing", "Card, invoices, switch or cancel on Stripe.", out.URL, "Continue to billing")
}
