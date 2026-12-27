package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

// The invoice join as the visitor meets it. These are the contract's
// POST /invoice and GET /invoice/confirm, served through existing routes
// because the plugin is at the route limit: POST /checkout with pay=invoice,
// and a sign-in token of purpose "invoice" through /verify.
//
// The invoice fields of the /subscribe form: tier, company, billing_email,
// line1, line2, city, postcode, country, tax_number and the terms box
// (terms=1); a signed-out visitor's sign-in address is the form's email field.

const (
	dueRequestPrefix = "dues.req."
	dueRequestTTL    = 900 // seconds: the life of the confirm link
	invoicePath      = "/subscribe?e="
)

var errNoRequest = errors.New("no invoice request held")

func invoiceFormRequest(form url.Values, from string) invoiceRequest {
	q := invoiceRequest{
		Tier: form.Get("tier"), Company: form.Get("company"), BillingEmail: form.Get("billing_email"),
		Line1: form.Get("line1"), Line2: form.Get("line2"), City: form.Get("city"), Postcode: form.Get("postcode"),
		Country: form.Get("country"), TaxNumber: form.Get("tax_number"), From: from,
	}
	q.clean()
	return q
}

// invoiceFailPath is where a failed join lands: a /subscribe answer, or the
// account page for a member who already has a plan.
func invoiceFailPath(err error) string {
	switch {
	case errors.Is(err, errTaxID):
		return invoicePath + "vat"
	case errors.Is(err, errFields):
		return invoicePath + "fields"
	case errors.Is(err, errInvoiceTier), errors.Is(err, errTierFull):
		return invoicePath + "invoice_tier"
	case errors.Is(err, errHouseholdPeople):
		return invoicePath + "invoice_people"
	case errors.Is(err, errHasPlan), errors.Is(err, errPlanRuns):
		return pathAccount
	}
	return invoicePath + "invoice"
}

// logInvoiceFailure names a failed join by its error, which is a fixed string
// or a host code: never a billing detail.
func logInvoiceFailure(err error) {
	switch {
	case errors.Is(err, errProviderDown), errors.Is(err, errProviderRefused), errors.Is(err, errProviderBadAnswer), errors.Is(err, errNoTime):
		logWarn("invoice: " + err.Error())
	default:
		logWarn("invoice: " + hostCode(err))
	}
}

// serveInvoiceJoin is POST /checkout with pay=invoice, after the origin check.
// Whatever the form says about price or amount is not read: the tier row
// decides. A signed-in member joins at once; anyone else gets a link at the
// sign-in address, and nothing is created at Stripe until it is used.
func serveInvoiceJoin(r sdk.HTTPRequest, form url.Values, s settings, from string) sdk.HTTPResponse {
	q := invoiceFormRequest(form, from)
	if form.Get("terms") != "1" {
		return see(invoicePath + "fields")
	}
	if err := q.validate(); err != nil {
		return see(invoiceFailPath(err))
	}
	t, err := tierBySlug(q.Tier)
	if err != nil {
		return see(invoicePath + "invoice")
	}
	if t == nil || t.Archived || !t.InvoiceAllowed {
		return see(invoicePath + "invoice_tier")
	}
	if _, priced := t.priceFor("year"); !priced {
		return see(invoicePath + "invoice_tier")
	}
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		return see(invoicePath + "invoice")
	}
	if sess != nil && sess.Status == "active" {
		if _, err := startInvoicePlan(sess.MemberID, q, s, newDeadline(checkoutWait)); err != nil {
			if errors.Is(err, errHasPlan) || errors.Is(err, errPlanRuns) {
				return leaveReply(http.StatusConflict, leaveData{Title: "You already have a plan",
					Line: "Change or cancel your plan in Manage billing.", Href: portalPath, Label: "Manage billing"})
			}
			logInvoiceFailure(err)
			return see(invoiceFailPath(err))
		}
		return see(invoiceSentPath(from))
	}
	email, ok := normEmail(form.Get("email"))
	if !ok {
		return see(invoicePath + "fields")
	}
	const done = "/subscribe?sent=invoice"
	if !rateAllow(email) {
		return sentAnswer(done, email, false)
	}
	requestInvoiceLink(email, q, s)
	return sentAnswer(done, email, true)
}

// invoiceSentPath is the welcome page after an invoice was issued.
func invoiceSentPath(from string) string {
	to := "/welcome?sent=invoice"
	if from != "" && from != "/" {
		to += "&from=" + url.QueryEscape(from)
	}
	return to
}

// requestInvoiceLink holds the billing fields for the life of the link and
// mails the link to the sign-in address: the same for a new and a known
// address, so the answer tells nothing. Failures are logged by step and code.
func requestInvoiceLink(email string, q invoiceRequest, s settings) {
	m, err := memberByEmail(email)
	if err != nil {
		logWarn("invoice: lookup " + hostCode(err))
		return
	}
	switch {
	case m == nil:
		if !newMailAllow() {
			return
		}
		if m, err = insertPending(email, "invoice", false, ""); err != nil {
			logWarn("invoice: member " + hostCode(err))
			return
		}
		if m == nil { // another request added the address first
			if m, err = memberByEmail(email); err != nil || m == nil {
				return
			}
			break
		}
		if err := recordConsent(m.ID, "signup", consentTextVersion, "/subscribe", "invoice", false); err != nil {
			logWarn("invoice: consent " + hostCode(err))
		}
	case m.Status == "pending":
		if !newMailAllow() {
			return
		}
	case m.Status != "active":
		return
	}
	raw, err := newSignInToken(m.ID, "invoice", q.From)
	if err != nil {
		logWarn("invoice: token " + hostCode(err))
		return
	}
	body, _ := json.Marshal(q)
	err = callHost(sdk.FnKVSet, map[string]any{"key": dueRequestPrefix + hashToken(raw), "value": string(body), "ttl_seconds": dueRequestTTL}, nil)
	if err != nil {
		logWarn("invoice: hold " + hostCode(err))
		return
	}
	_ = sendLink(m.Email, "invoice", raw, s)
}

// takeInvoiceRequest reads and deletes the billing fields held for a token.
func takeInvoiceRequest(raw string) (*invoiceRequest, error) {
	key := dueRequestPrefix + hashToken(raw)
	var kv struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &kv); err != nil {
		return nil, err
	}
	if !kv.Found {
		return nil, errNoRequest
	}
	if err := callHost(sdk.FnKVDelete, map[string]any{"key": key}, nil); err != nil {
		logWarn("invoice: release " + hostCode(err))
	}
	var q invoiceRequest
	if json.Unmarshal([]byte(kv.Value), &q) != nil {
		return nil, errNoRequest
	}
	return &q, nil
}

// finishInvoiceJoin runs the join held for a used invoice link. The member is
// signed in by now, so a failure lands on /subscribe where a resubmit starts
// at once. It answers the path to go to.
func finishInvoiceJoin(memberID int64, raw, from string) string {
	q, err := takeInvoiceRequest(raw)
	if err != nil {
		if !errors.Is(err, errNoRequest) {
			logWarn("invoice: held request " + hostCode(err))
		}
		return invoicePath + "invoice"
	}
	s, err := loadSettings()
	if err == nil && !s.stripeReady() {
		err = errProviderRefused
	}
	if err == nil {
		_, err = startInvoicePlan(memberID, *q, s, newDeadline(7*time.Second))
	}
	if err != nil {
		logInvoiceFailure(err)
		return invoiceFailPath(err)
	}
	return invoiceSentPath(from)
}
