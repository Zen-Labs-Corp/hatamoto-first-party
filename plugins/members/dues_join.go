package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The invoice join: a member who may pay by invoice gets a Stripe customer
// (with the billing details) and a send_invoice subscription at the tier's
// annual price. The price, the tier and the collection method come from the
// server's tier row and settings, never from the request. The billing email,
// address and tax number go to Stripe only: no table and no log line holds
// them.

var (
	errInvoiceTier = errors.New("tier is not open to invoices")

	// errHouseholdPeople: the people on a household tier are missing or do not fit it.
	errHouseholdPeople = errors.New("the people on this membership do not fit the tier")
	errTierFull        = errors.New("tier is full")
	errHasPlan         = errors.New("member already has a plan")
	errPlanRuns        = errors.New("member's plan still runs")
	errTaxID           = errors.New("tax number refused")
	errFields          = errors.New("billing details incomplete")
)

// invoiceRequest is what a visitor types on the invoice form.
type invoiceRequest struct {
	Tier         string `json:"tier"`
	Company      string `json:"company"`
	BillingEmail string `json:"billing_email"`
	Line1        string `json:"line1"`
	Line2        string `json:"line2"`
	City         string `json:"city"`
	Postcode     string `json:"postcode"`
	Country      string `json:"country"`
	TaxNumber    string `json:"tax_number"`
	From         string `json:"from"`
}

// clean trims every field to one line.
func (q *invoiceRequest) clean() {
	for _, f := range []*string{&q.Company, &q.BillingEmail, &q.Line1, &q.Line2, &q.City, &q.Postcode, &q.Country, &q.TaxNumber} {
		*f = oneLine(*f)
	}
	q.Country = strings.ToUpper(q.Country)
	q.BillingEmail = strings.ToLower(q.BillingEmail)
}

// validate checks lengths and shapes; the terms box is the caller's. It
// changes nothing: call clean first.
func (q invoiceRequest) validate() error {
	fits := func(s string, n int) bool { return utf8.RuneCountInString(s) <= n }
	if !tierSlugRe.MatchString(q.Tier) {
		return errInvoiceTier
	}
	if q.Company == "" || q.Line1 == "" || q.City == "" || q.Postcode == "" {
		return errFields
	}
	if !fits(q.Company, 200) || !fits(q.Line1, 200) || !fits(q.Line2, 200) || !fits(q.City, 100) || !fits(q.Postcode, 30) || !fits(q.TaxNumber, 40) {
		return errFields
	}
	if _, ok := countryName(q.Country); !ok {
		return errFields
	}
	if _, ok := normEmail(q.BillingEmail); !ok {
		return errFields
	}
	return nil
}

// joinResult is what a finished join tells the caller.
type joinResult struct {
	PeriodEnd *time.Time
}

const sqlPrepareInvoicePlan = `UPDATE members SET stripe_customer_id = $2::text, collection = 'invoice', ` +
	`billing_company = $3::text, invoice_due_at = $4::timestamptz WHERE id = $1::bigint`

// sqlClearInvoiceDue undoes the provisional due date of a join that failed.
const sqlClearInvoiceDue = `UPDATE members SET invoice_due_at = NULL WHERE id = $1::bigint`

// sqlSetInvoicePlan writes the plan of a new send_invoice subscription. A
// status or period a later webhook event already wrote for this very
// subscription stays.
const sqlSetInvoicePlan = `UPDATE members SET ` +
	`plan_status = CASE WHEN plan_status IS NULL OR stripe_subscription_id IS DISTINCT FROM $2::text THEN $4::text ELSE plan_status END, ` +
	`cancel_at_period_end = CASE WHEN stripe_subscription_id IS DISTINCT FROM $2::text THEN false ELSE cancel_at_period_end END, ` +
	`past_due_since = CASE WHEN stripe_subscription_id IS DISTINCT FROM $2::text THEN NULL ELSE past_due_since END, ` +
	`current_period_end = CASE WHEN stripe_subscription_id IS DISTINCT FROM $2::text OR current_period_end IS NULL THEN to_timestamp($5::bigint) ELSE current_period_end END, ` +
	`stripe_subscription_id = $2::text, tier_slug = $3::text, plan_interval = 'year', collection = 'invoice' WHERE id = $1::bigint`

// invoiceSubscription is Stripe's answer to the subscription create.
type invoiceSubscription struct {
	subscriptionObject
	LatestInvoice json.RawMessage `json:"latest_invoice"`
}

// customerForm is the customer's billing details as a Stripe form.
func (q invoiceRequest) customerForm(memberID int64) url.Values {
	f := url.Values{
		"name":                   {q.Company},
		"email":                  {q.BillingEmail},
		"address[line1]":         {q.Line1},
		"address[city]":          {q.City},
		"address[postal_code]":   {q.Postcode},
		"address[country]":       {q.Country},
		"metadata[hm_member_id]": {strconv.FormatInt(memberID, 10)},
	}
	if q.Line2 != "" {
		f.Set("address[line2]", q.Line2)
	}
	return f
}

// stripeCustomer creates the customer, or updates the one the member has, and
// adds the tax number. It answers errTaxID when Stripe rejects (400) a customer that
// carries a tax number, or a tax number on its own.
func stripeCustomer(s settings, memberID int64, existing string, q invoiceRequest, dl deadline) (string, error) {
	f := q.customerForm(memberID)
	typ, typed := taxType(q.Country)
	tax := ""
	if q.TaxNumber != "" {
		tax = normTaxNumber(q.Country, q.TaxNumber)
	}
	var out struct {
		ID string `json:"id"`
	}
	if existing != "" {
		if !stripeIDRe.MatchString(existing) {
			return "", errProviderBadAnswer
		}
		if tax != "" && !typed {
			f.Set("metadata[tax_id]", tax)
		}
		if err := stripeCall(s, "POST", "/v1/customers/"+existing, f, "", dl, &out); err != nil {
			return "", err
		}
		if tax != "" && typed {
			t := url.Values{"type": {typ}, "value": {tax}}
			err := stripeCall(s, "POST", "/v1/customers/"+existing+"/tax_ids", t, idemKey("invtax", existing, attemptHash(t)), dl, nil)
			if errors.Is(err, errProviderInvalid) {
				return "", errTaxID
			}
			if err != nil {
				return "", err
			}
		}
		return existing, nil
	}
	if tax != "" {
		if typed {
			f.Set("tax_id_data[0][type]", typ)
			f.Set("tax_id_data[0][value]", tax)
		} else {
			f.Set("metadata[tax_id]", tax)
		}
	}
	err := stripeCall(s, "POST", "/v1/customers", f, idemKey("invcust", strconv.FormatInt(memberID, 10), attemptHash(f)), dl, &out)
	if errors.Is(err, errProviderInvalid) && tax != "" {
		return "", errTaxID
	}
	if err != nil {
		return "", err
	}
	if !stripeIDRe.MatchString(out.ID) {
		return "", errProviderBadAnswer
	}
	return out.ID, nil
}

// startInvoicePlan gives a member an invoice plan: the tier's annual price,
// billed by Stripe's invoice. It checks the tier and the member's plan first,
// so a refused request creates no Stripe object. The customer and a
// provisional due date are stored before the subscription call, so a webhook
// that arrives first finds the member.
func startInvoicePlan(memberID int64, q invoiceRequest, s settings, dl deadline) (joinResult, error) {
	var res joinResult
	q.clean()
	if err := q.validate(); err != nil {
		return res, err
	}
	t, err := tierBySlug(q.Tier)
	if err != nil {
		return res, err
	}
	if t == nil || t.Archived || !t.InvoiceAllowed {
		return res, errInvoiceTier
	}
	priceID, ok := t.priceFor("year")
	if !ok {
		return res, errInvoiceTier
	}
	if t.FoundingCap != nil {
		taken, err := foundingTaken(t.Slug)
		if err != nil {
			return res, err
		}
		if taken >= *t.FoundingCap {
			return res, errTierFull
		}
	}
	plan, err := planOf(memberID)
	if err != nil {
		return res, err
	}
	at := now()
	if liveSubscription(plan, at, s.graceDays()) {
		return res, errHasPlan
	}
	plan.CompTier, plan.CompUntil, plan.InvoiceDueAt = "", nil, nil
	if runs, _ := holdsPaid(plan, at, s.graceDays()); runs {
		return res, errPlanRuns // a canceled plan that still runs to its end
	}
	qty := 1
	if t.household() {
		n, msg, err := householdCount(*t, memberID, s, at)
		if err != nil {
			return res, err
		}
		if msg != "" {
			return res, errHouseholdPeople
		}
		qty = n
	}
	var rows []member
	if err := dbJSON(sqlMemberByID, &rows, memberID); err != nil {
		return res, err
	}
	if len(rows) == 0 {
		return res, errFields
	}
	memberEmail := rows[0].Email

	customerID, err := stripeCustomer(s, memberID, plan.CustomerID, q, dl)
	if err != nil {
		return res, err
	}
	days := s.invoiceDays()
	due := at.AddDate(0, 0, days)
	if s.firstAccess() == "none" {
		due = time.Unix(0, 0)
	}
	if err := dbExec(sqlPrepareInvoicePlan, memberID, customerID, q.Company, timeArg(due)); err != nil {
		return res, err
	}

	f := url.Values{
		"customer":              {customerID},
		"items[0][price]":       {priceID},
		"collection_method":     {"send_invoice"},
		"days_until_due":        {strconv.Itoa(days)},
		"metadata[hm_tier]":     {t.Slug},
		"metadata[hm_interval]": {"year"},
		"expand[]":              {"latest_invoice"},
	}
	if qty > 1 || t.household() {
		f.Set("items[0][quantity]", strconv.Itoa(qty))
	}
	anchored := invoiceRenewalParams(f, *t, s, at, qty)
	if !anchored && t.TrialDays > 0 {
		f.Set("trial_period_days", strconv.Itoa(t.TrialDays))
	}
	var sub invoiceSubscription
	key := idemKey("inv", strconv.FormatInt(memberID, 10), t.Slug, customerID)
	if anchored {
		// The anchor and the proration change with the clock and the
		// settings; Stripe refuses one key with other parameters.
		key = idemKey("inv", strconv.FormatInt(memberID, 10), t.Slug, customerID, attemptHash(f))
	}
	if err := stripeCall(s, "POST", "/v1/subscriptions", f, key, dl, &sub); err != nil {
		_ = dbExec(sqlClearInvoiceDue, memberID)
		return res, err
	}
	if !stripeIDRe.MatchString(sub.ID) || !planStatuses[sub.Status] {
		_ = dbExec(sqlClearInvoiceDue, memberID)
		return res, errProviderBadAnswer
	}
	end := sub.CurrentPeriodEnd
	if end == nil && len(sub.Items.Data) > 0 {
		end = sub.Items.Data[0].CurrentPeriodEnd
	}
	if err := dbExec(sqlSetInvoicePlan, memberID, sub.ID, t.Slug, sub.Status, end); err != nil {
		return res, err
	}
	if end != nil {
		e := time.Unix(*end, 0).UTC()
		res.PeriodEnd = &e
	}

	// The first invoice, when Stripe answered it expanded. A missing due
	// date keeps the provisional one until invoice.finalized.
	var inv invoiceObject
	var hosted struct {
		URL string `json:"hosted_invoice_url"`
	}
	amount, currency, dueText := t.Annual, t.Currency, due.Format(courseDateLayout)
	if json.Unmarshal(sub.LatestInvoice, &inv) == nil {
		_ = json.Unmarshal(sub.LatestInvoice, &hosted)
		if p := inv.patch(); p != nil {
			p.First, p.SendInvoice = true, true
			if p.DueAt == nil {
				d := due.Unix()
				p.DueAt = &d
			}
			if err := applyInvoiceRecord(planPatch{SubscriptionID: sub.ID, Invoice: p}, s.firstAccess()); err != nil {
				return res, err
			}
			amount, currency, dueText = &p.Amount, strings.ToUpper(p.Currency), time.Unix(*p.DueAt, 0).UTC().Format(courseDateLayout)
		}
	}
	// A first invoice of 0 (the free window before the renewal date) is
	// already paid: there is nothing to pay by a date.
	if amount != nil && *amount > 0 {
		_ = sendInvoiceSent(memberEmail, t.Name, formatAmount(*amount, currency), dueText, hosted.URL, s)
	}
	return res, nil
}

// invoiceRenewalParams anchors the invoice plan of a dated tier to its
// renewal date, with the rules of the card Checkout. An undated tier adds
// nothing.
func invoiceRenewalParams(f url.Values, t tier, s settings, at time.Time, qty int) (anchored bool) {
	month, day, ok := t.renewal()
	if !ok {
		return false
	}
	fp := renewalAt(month, day, at)
	if fp.Anchor.IsZero() {
		return false
	}
	f.Set("billing_cycle_anchor", strconv.FormatInt(fp.Anchor.Unix(), 10))
	if fp.Free || s.firstPayment() != "full" || t.AnnualPriceAmount == nil {
		proration := "create_prorations"
		if fp.Free {
			proration = "none"
		}
		f.Set("proration_behavior", proration)
		return true
	}
	f.Set("proration_behavior", "none")
	f.Set("add_invoice_items[0][price_data][currency]", strings.ToLower(t.Currency))
	f.Set("add_invoice_items[0][price_data][product]", t.ProductID)
	f.Set("add_invoice_items[0][price_data][unit_amount]", strconv.FormatInt(*t.AnnualPriceAmount, 10))
	f.Set("add_invoice_items[0][quantity]", strconv.Itoa(qty))
	return true
}
