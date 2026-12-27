package main

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("GET /portal", servePortal) }

const portalWait = 8 * time.Second // inside the 10 s http_handle limit

// portalCustomerSQL reads what the portal needs of the customer: the Stripe
// customer and whether they ever had a membership. $1 customer.
const portalCustomerSQL = `SELECT jsonb_build_object('stripe_customer', CASE WHEN c.stripe_customer_mode = (SELECT mode FROM cb_stripe_state) THEN c.stripe_customer_id END,
  'membership', EXISTS (SELECT 1 FROM cb_memberships m WHERE m.customer_id = c.id)) FROM cb_customers c WHERE c.id = $1::bigint`

// leaveData is a page the customer lands on when the plugin sends them to
// Stripe or cannot. The route CSP is a sandbox without script, so the page has
// no form and no script; the action is a link.
type leaveData struct {
	Title, Line, Label string
	Href               string
}

var leaveTmpl = template.Must(template.New("leave").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;margin:0;padding:24px;background:#f6f6f7;color:#1b1b1f}
main{max-width:440px;margin:0 auto;background:#fff;border-radius:12px;padding:24px;box-shadow:0 1px 4px rgba(0,0,0,.12)}
h1{font-size:1.4rem;margin:0 0 12px}
a{color:#0b5fff}.btn{display:inline-block;margin:8px 8px 0 0;padding:8px 14px;border-radius:8px;background:#0b5fff;color:#fff;text-decoration:none}
</style></head><body><main>
<h1>{{.Title}}</h1>
<p>{{.Line}}</p>
{{if .Href}}<a class="btn" href="{{.Href}}">{{.Label}}</a>
{{end}}</main></body></html>
`))

// leavePage answers 200 with one link. The caller has already validated href
// (portalURLOK or a same-site path).
func leavePage(title, line, href, label string) sdk.HTTPResponse {
	return leaveReply(http.StatusOK, leaveData{Title: title, Line: line, Href: href, Label: label})
}

// noticePage answers with a heading and a line, and a way back to a same-site
// path.
func noticePage(status int, title, line, backHref string) sdk.HTTPResponse {
	return leaveReply(status, leaveData{Title: title, Line: line, Href: backHref, Label: "Go back"})
}

// leaveReply renders a page. It is never cached or shared.
func leaveReply(status int, d leaveData) sdk.HTTPResponse {
	var buf bytes.Buffer
	if err := leaveTmpl.Execute(&buf, d); err != nil {
		return plain(http.StatusInternalServerError, "unavailable")
	}
	return sdk.HTTPResponse{
		Status: status,
		Headers: map[string]string{
			"Content-Type":  "text/html; charset=utf-8",
			"Cache-Control": "private, no-store",
		},
		Body: buf.String(),
	}
}

// servePortal answers GET /portal: a signed-in customer with a membership and
// a Stripe customer gets a page with one link to their billing portal, where
// card, invoices and cancelling live. Nothing is stored (a GET changes no
// state). The link is shown only after its host is checked; Stripe's error
// text is never shown.
func servePortal(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, refuse := publicSettings("portal")
	if refuse != nil {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", "/account")
	}
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("portal session", err)
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", "/account")
	}
	if sess == nil {
		return signinRedirect(s, "/account")
	}
	res := portalPage(sess)
	res.SetCookies = cookies
	return res
}

func portalPage(sess *customerSession) sdk.HTTPResponse {
	const title, none = "Membership", "There is no online membership to manage."
	var row *struct {
		StripeCustomer string `json:"stripe_customer"`
		Membership     bool   `json:"membership"`
	}
	if err := dbJSON(portalCustomerSQL, &row, sess.CustomerID); err != nil {
		logStep("portal customer", err)
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", "/account")
	}
	if row == nil || !row.Membership || !stripeIDRe.MatchString(row.StripeCustomer) {
		return noticePage(http.StatusOK, title, none, "/account")
	}
	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("portal stripe", err)
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", "/account")
	}
	if !cfg.ready() {
		return noticePage(http.StatusOK, title, "Online billing is not set up. Please contact us.", "/account")
	}
	origin := siteOrigin()
	if origin == "" {
		logStep("portal site url", errNoOrigin)
		return noticePage(http.StatusServiceUnavailable, "Try again later", "Billing could not be opened. Please try again in a moment.", "/account")
	}
	var out struct {
		URL string `json:"url"`
	}
	form := url.Values{"customer": {row.StripeCustomer}, "return_url": {origin + "/account"}}
	err = stripeCall(cfg, http.MethodPost, "/v1/billing_portal/sessions", form, "", newDeadline(portalWait), &out)
	if err == nil && !portalURLOK(out.URL) {
		err = errProviderBadAnswer
	}
	if err != nil {
		logStep("portal", err)
		return noticePage(http.StatusServiceUnavailable, "Try again later", "Billing could not be opened. Please try again in a moment.", "/account")
	}
	return leavePage("Manage membership", "Card, invoices and cancelling are on Stripe's page.", out.URL, "Continue to Stripe")
}
