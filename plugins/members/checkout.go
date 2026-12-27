package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const checkoutWait = 8 * time.Second // inside the 10 s http_handle limit

// priceFor is the Stripe price of a tier at an interval, ok only when the tier
// sells that interval and the stored price is the one the owner set now: what
// is charged is what the pricing page shows.
func (t tier) priceFor(interval string) (id string, ok bool) {
	for _, side := range t.sides() {
		if side.interval == interval && side.want != nil && side.id != "" && side.amount != nil &&
			*side.amount == *side.want && t.PriceCurrency == t.Currency {
			return side.id, true
		}
	}
	return "", false
}

// sells reports whether the owner priced the tier at the interval, whether or
// not Stripe has caught up.
func (t tier) sells(interval string) bool {
	for _, side := range t.sides() {
		if side.interval == interval {
			return side.want != nil
		}
	}
	return false
}

// ownInterval is the first period the tier sells (3 months, month, year), or
// "" when it sells none: what a tier without the asked period charges instead.
func (t tier) ownInterval() string {
	for _, interval := range []string{intervalQuarter, "month", "year"} {
		if _, ok := t.priceFor(interval); ok {
			return interval
		}
	}
	return ""
}

// anyTierSellsQuarter is the pricing page's quarterAny: some offered tier sells
// 3 months, so the page shows every other tier at its own period.
func anyTierSellsQuarter() (bool, error) {
	tiers, err := offeredTiers()
	for _, t := range tiers {
		if t.Quarterly != nil {
			return true, nil
		}
	}
	return false, err
}

// serveCheckout is POST /checkout: it creates a Stripe Checkout session for a
// tier and interval and answers a page with one link to it. The price, the
// trial and the tier come from the server's tier row, never from the form; the
// return addresses are built from the site's own origin and a same-site path.
// Nothing is stored here: the plan is written only from the webhook, or from
// the return page's server-side read of the finished session.
func serveCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, refused := readForm(r)
	if refused != nil {
		return *refused
	}
	from := pathOrEmpty(form.Get("from"))
	if from == "" {
		from = "/"
	}
	tryLater := func() sdk.HTTPResponse {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", from)
	}
	s, err := loadSettings()
	if err != nil {
		return tryLater()
	}
	if !s.stripeReady() {
		return noticePage(http.StatusOK, "Payments are not set up", "Payments are not set up on this site yet.", from)
	}
	origin, err := siteBase()
	if err != nil {
		return tryLater()
	}
	if o := headerValue(r.Headers, "origin"); o != "" && o != origin {
		return noticePage(http.StatusForbidden, "Not allowed", "This request did not come from this site.", "")
	}
	if form.Get("pay") == "invoice" {
		return serveInvoiceJoin(r, form, s, from)
	}
	unavailable := func(line string) sdk.HTTPResponse {
		return noticePage(http.StatusUnprocessableEntity, "Not available", line, "/subscribe?from="+url.QueryEscape(from))
	}

	slug, interval := form.Get("tier"), form.Get("interval")
	if !tierSlugRe.MatchString(slug) || (interval != "month" && interval != intervalQuarter && interval != "year") {
		return unavailable("That plan is not available.")
	}
	t, err := tierBySlug(slug)
	if err != nil {
		return tryLater()
	}
	if t == nil || t.Archived {
		return unavailable("That plan is not available.")
	}
	priceID, ok := t.priceFor(interval)
	// A tier that does not sell the asked period at all charges its own, but
	// only where 3-month billing is in play (the asked period is 3 months, or the
	// tier or some offered tier sells it: the pricing page's rule), so older
	// sites answer exactly as before. A period it sells that is not synced or is out of date stays "not
	// available": the buyer never pays for a period they did not pick.
	if !ok && !t.sells(interval) {
		quarter := interval == intervalQuarter || t.Quarterly != nil
		if !quarter {
			if quarter, err = anyTierSellsQuarter(); err != nil {
				return tryLater()
			}
		}
		if quarter {
			if own := t.ownInterval(); own != "" {
				interval = own
				priceID, ok = t.priceFor(own)
			}
		}
	}
	if !ok {
		return unavailable("That plan is not available.")
	}
	if strings.TrimSpace(t.ConfirmText) != "" && form.Get("confirm_"+t.Slug) != "1" {
		return unavailable("Tick the box to continue.")
	}
	fulfilment := ""
	if t.delivers() {
		fulfilment = form.Get("fulfil_" + t.Slug)
		if !t.IncludesDelivery {
			fulfilment = "pickup"
		} else if !t.PickupAllowed {
			fulfilment = "delivery"
		}
		if (fulfilment != "delivery" || !t.IncludesDelivery) && (fulfilment != "pickup" || !t.PickupAllowed) {
			return unavailable("Choose delivery or pickup.")
		}
	}
	if t.FoundingCap != nil {
		taken, err := foundingTaken(slug)
		if err != nil {
			return tryLater()
		}
		if taken >= *t.FoundingCap {
			return unavailable("This plan is full.")
		}
	}

	// A signed-in member is billed under their own address and customer; anyone
	// else gives an address on the form.
	var email, customerID string
	var memberID int64
	qty := 1
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		return tryLater()
	}
	if sess != nil && sess.Status == "active" {
		email, memberID = sess.Email, sess.MemberID
		plan, err := planOf(memberID)
		if err != nil {
			return tryLater()
		}
		customerID = plan.CustomerID
		// A second subscription would bill next to the first and orphan it.
		// A plan change goes through the billing portal.
		if liveSubscription(plan, now(), s.graceDays()) {
			return leaveReply(http.StatusConflict, leaveData{Title: "You already have a plan",
				Line: "Change or cancel your plan in Manage billing.", Href: portalPath, Label: "Manage billing"})
		}
		// The people on the membership set the quantity, never the form.
		if t.household() {
			n, msg, err := householdCount(*t, memberID, s, now())
			if err != nil {
				return tryLater()
			}
			if msg != "" {
				return unavailable(msg)
			}
			qty = n
		}
	} else if t.household() {
		return unavailable("Sign in to add the people on this membership.")
	} else if email, ok = normEmail(form.Get("email")); !ok {
		return unavailable("Enter a valid email address to continue.")
	}

	f := url.Values{
		"mode":                                 {"subscription"},
		"line_items[0][price]":                 {priceID},
		"line_items[0][quantity]":              {strconv.Itoa(qty)},
		"allow_promotion_codes":                {"true"},
		"metadata[hm_tier]":                    {t.Slug},
		"metadata[hm_interval]":                {interval},
		"subscription_data[metadata][hm_tier]": {t.Slug},
		// The braces are Stripe's placeholder and stay literal.
		"success_url": {origin + "/welcome?session_id={CHECKOUT_SESSION_ID}&from=" + url.QueryEscape(from)},
		"cancel_url":  {origin + "/subscribe?from=" + url.QueryEscape(from)},
	}
	if customerID != "" {
		f.Set("customer", customerID)
	} else {
		f.Set("customer_email", email)
	}
	if memberID != 0 {
		f.Set("client_reference_id", strconv.FormatInt(memberID, 10))
	}
	if fulfilment != "" {
		f.Set("metadata[hm_fulfil]", fulfilment)
		f.Set("subscription_data[metadata][hm_fulfil]", fulfilment)
	}
	if fulfilment == "delivery" {
		for i, c := range t.DeliveryCountries {
			f.Set(fmt.Sprintf("shipping_address_collection[allowed_countries][%d]", i), c)
		}
	}
	if !renewalParams(f, *t, interval, s, now(), qty) && t.TrialDays > 0 {
		f.Set("subscription_data[trial_period_days]", strconv.Itoa(t.TrialDays))
	}

	var out struct {
		URL string `json:"url"`
	}
	err = stripeCall(s, "POST", "/v1/checkout/sessions", f, idemKey("co", attemptHash(f)), newDeadline(checkoutWait), &out)
	if err != nil || !checkoutURLOK(out.URL) {
		if err != nil {
			logWarn("checkout: " + err.Error())
		} else {
			logWarn("checkout: unexpected address")
		}
		return noticePage(http.StatusServiceUnavailable, "Try again later", "Checkout could not be started. Please try again in a moment.", "/subscribe?from="+url.QueryEscape(from))
	}
	return leavePage("You are leaving for secure checkout", "You will pay on Stripe. Card details never reach this site.", out.URL, "Continue to secure checkout")
}

// liveSubscription reports whether the plan's own subscription is trialing,
// active or past due within the grace; a comp does not count. An owed invoice
// does not end it: the plan is still live and a second one would bill twice.
func liveSubscription(p planState, at time.Time, graceDays int) bool {
	if p.Status == "canceled" {
		return false
	}
	p.CompTier, p.CompUntil, p.InvoiceDueAt = "", nil, nil
	paid, _ := holdsPaid(p, at, graceDays)
	return paid
}

// renewalParams adds the renewal date params of a dated tier to a Checkout
// form; an undated tier adds nothing. It reports whether the subscription is
// anchored (no trial then). Every value comes from the stored tier, the
// settings and the clock, never from the request. qty is the number of
// people a per-person tier bills (1 otherwise).
func renewalParams(f url.Values, t tier, interval string, s settings, at time.Time, qty int) (anchored bool) {
	month, day, ok := t.renewal()
	if !ok {
		return false
	}
	fp := renewalAt(month, day, at)
	switch {
	case interval == "year":
		if fp.Anchor.IsZero() {
			return false
		}
		f.Set("subscription_data[billing_cycle_anchor]", strconv.FormatInt(fp.Anchor.Unix(), 10))
		if fp.Free || s.firstPayment() != "full" || t.AnnualPriceAmount == nil {
			proration := "create_prorations"
			if fp.Free {
				proration = "none"
			}
			f.Set("subscription_data[proration_behavior]", proration)
			return true
		}
		f.Set("subscription_data[proration_behavior]", "none")
		f.Set("line_items[1][price_data][currency]", strings.ToLower(t.Currency))
		f.Set("line_items[1][price_data][product]", t.ProductID)
		f.Set("line_items[1][price_data][unit_amount]", strconv.FormatInt(*t.AnnualPriceAmount, 10))
		f.Set("line_items[1][quantity]", strconv.Itoa(qty))
		return true
	case interval == "month" && t.InstalmentsEndAtRenewal:
		if a := monthlyAnchor(day, at); !a.IsZero() {
			f.Set("subscription_data[billing_cycle_anchor]", strconv.FormatInt(a.Unix(), 10))
			f.Set("subscription_data[proration_behavior]", "create_prorations")
		}
		f.Set("metadata[hm_cancel_at]", strconv.FormatInt(fp.End.Unix(), 10))
		return true
	}
	return false
}
