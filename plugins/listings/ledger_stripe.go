package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ledgerLine is one Checkout line: the plan's title and its price. Lines come
// from plan rows, never from a form.
type ledgerLine struct {
	Name        string
	AmountMinor int64
}

// ledgerSessionIn is what a credits Checkout session is created for.
type ledgerSessionIn struct {
	CreditID   int64        // id of the open purchase row
	Lines      []ledgerLine // the plan, plus the add-on when one is bought
	Currency   string
	SuccessURL string
	CancelURL  string
	Email      string
	ExpiresAt  time.Time
	Tax        bool // stripe_tax: automatic tax
	Invoice    bool // stripe_invoices: Stripe creates an invoice
}

// stripeCreateLedgerSession opens a Checkout session for an open credits
// purchase and returns its id and the Stripe page to send the buyer to. The
// session carries metadata[credit_id] and client_reference_id lcr-<id>; the
// placement metadata is never set on it.
func stripeCreateLedgerSession(key string, in ledgerSessionIn, dl stripeDeadline) (id, pageURL string, err error) {
	if len(in.Lines) < 1 || len(in.Lines) > 2 || in.CreditID < 1 || !currencyRe.MatchString(in.Currency) {
		return "", "", errStripeRefused
	}
	cid := strconv.FormatInt(in.CreditID, 10)
	form := url.Values{}
	form.Set("mode", "payment")
	for i, l := range in.Lines {
		if l.AmountMinor < 1 || l.AmountMinor > stripeMaxMinor {
			return "", "", errStripeRefused
		}
		p := "line_items[" + strconv.Itoa(i) + "]"
		form.Set(p+"[quantity]", "1")
		form.Set(p+"[price_data][currency]", strings.ToLower(in.Currency))
		form.Set(p+"[price_data][unit_amount]", strconv.FormatInt(l.AmountMinor, 10))
		form.Set(p+"[price_data][product_data][name]", l.Name)
	}
	form.Set("allow_promotion_codes", "true")
	form.Set("adaptive_pricing[enabled]", "false") // the charge stays in the row's currency and amount
	form.Set("client_reference_id", ledgerRefPrefix+cid)
	form.Set("metadata[credit_id]", cid)
	form.Set("success_url", in.SuccessURL)
	form.Set("cancel_url", in.CancelURL)
	form.Set("expires_at", strconv.FormatInt(in.ExpiresAt.Unix(), 10))
	if in.Email != "" {
		form.Set("customer_email", in.Email)
	}
	if in.Tax {
		form.Set("automatic_tax[enabled]", "true")
	}
	if in.Invoice {
		form.Set("invoice_creation[enabled]", "true")
	}
	var res struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	// One key per purchase and parameter set: an identical retry gives the
	// same session, other parameters get a key of their own.
	sum := sha256.Sum256([]byte(form.Encode()))
	idem := "lst-credit-" + cid + "-" + hex.EncodeToString(sum[:6])
	if err := stripeFetch(key, "POST", "/v1/checkout/sessions", form, idem, dl, &res); err != nil {
		return "", "", err
	}
	if !stripeIDRe.MatchString(res.ID) || !checkoutURLOK(res.URL) {
		return "", "", errStripeAnswer
	}
	return res.ID, res.URL, nil
}
