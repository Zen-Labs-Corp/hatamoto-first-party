package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const ledgerBuysPerDay = 10

// checkoutAction is the action of POST /checkout: a credit purchase when the
// form names a credit plan (cplan), a placement hold otherwise.
func checkoutAction(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	if form.Has("cplan") {
		return ledgerBuy(key, b, c, form)
	}
	return buyPlacement(key, b, c, form)
}

// ledgerOfferSQL reads the plan ($1) and the optional add-on ($2, 0 for
// none) a purchase is for. Either side is null when the plan is missing,
// inactive or deleted. Price and currency are read here and nowhere else.
const ledgerOfferSQL = `SELECT jsonb_build_object(
 'plan', (SELECT jsonb_build_object('title', title, 'price_minor', price_minor, 'currency', currency, 'credits', credits, 'days', days, 'featured_days', featured_days)
   FROM lst_credit_plans WHERE id = $1::bigint AND active AND deleted_at IS NULL),
 'addon', (SELECT jsonb_build_object('title', title, 'price_minor', price_minor, 'currency', currency, 'credits', credits, 'days', days, 'featured_days', featured_days)
   FROM lst_credit_plans WHERE id = $2::bigint AND active AND deleted_at IS NULL))`

// ledgerOfferPlan is one side of ledgerOfferSQL.
type ledgerOfferPlan struct {
	Title        string `json:"title"`
	PriceMinor   int64  `json:"price_minor"`
	Currency     string `json:"currency"`
	Credits      int    `json:"credits"`
	Days         int    `json:"days"`
	FeaturedDays int    `json:"featured_days"`
}

// ledgerPurchaseSQL inserts the open purchase row: the sale, and the grant
// once the webhook confirms the payment (remaining stays 0 until then). The
// plan values are a snapshot of the rows read above. $1 contributor, $2 kind,
// $3 delta, $4 plan, $5 add-on (null), $6 title, $7 days, $8 featured days,
// $9 amount, $10 currency, $11 the clock.
const ledgerPurchaseSQL = `INSERT INTO lst_credits (contributor_id, delta, reason, kind, plan_id, addon_plan_id, plan_title, days, featured_days, status, amount_minor, currency, created_at, updated_at)
VALUES ($1::bigint, $3::integer, 'purchase', $2::text, $4::bigint, $5::bigint, $6::text, $7::integer, $8::integer, 'open', $9::bigint, $10::text, $11::timestamptz, $11::timestamptz)
RETURNING jsonb_build_object('id', id)`

const ledgerCancelSQL = `UPDATE lst_credits SET status = 'cancelled', updated_at = $2::timestamptz WHERE id = $1::bigint AND reason = 'purchase' AND status = 'open'`

// ledgerBuy opens a Stripe Checkout session for a credit plan (and an
// optional featured add-on). Amount, currency and credits come from the plan
// rows, never from the form: only cplan and addon are read.
func ledgerBuy(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	s := loadSettings()
	origin := siteOrigin(s)
	if !s.Place.stripeReady() || origin == "" {
		return msgBack(key, b, "pay_off")
	}
	var planID, addonID int64
	if !alertIDRe.MatchString(form.Get("cplan")) {
		return msgBack(key, b, "gone")
	}
	planID, _ = strconv.ParseInt(form.Get("cplan"), 10, 64)
	if v := form.Get("addon"); v != "" {
		if !alertIDRe.MatchString(v) {
			return msgBack(key, b, "gone")
		}
		addonID, _ = strconv.ParseInt(v, 10, 64)
	}
	var offer struct {
		Plan  *ledgerOfferPlan `json:"plan"`
		Addon *ledgerOfferPlan `json:"addon"`
	}
	if err := dbJSON(ledgerOfferSQL, &offer, planID, addonID); err != nil {
		return unavailableReply()
	}
	plan, addon := offer.Plan, offer.Addon
	// The add-on is a feature-only plan of the same currency, sold beside a
	// plan that grants entry credits.
	if plan == nil || (addonID != 0 && (addon == nil || addon.Credits != 0 || addon.Currency != plan.Currency || plan.Credits < 1)) {
		return msgBack(key, b, "gone")
	}
	under, err := limitHit("glob", keyedHash(key, "credits", strconv.FormatInt(c.ID, 10)), ledgerBuysPerDay)
	switch {
	case err != nil:
		return unavailableReply()
	case !under:
		return msgBack(key, b, "slow_down")
	}
	kind, delta := "entry", plan.Credits
	if plan.Credits == 0 { // a feature-only plan grants one feature credit
		kind, delta = "feature", 1
	}
	lines := []ledgerLine{{Name: plan.Title, AmountMinor: plan.PriceMinor}}
	title, amount := plan.Title, plan.PriceMinor
	var addonRef any
	if addonID != 0 {
		lines = append(lines, ledgerLine{Name: addon.Title, AmountMinor: addon.PriceMinor})
		title += " + " + addon.Title
		amount += addon.PriceMinor
		addonRef = addonID
	}
	at := now()
	var made struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(ledgerPurchaseSQL, &made, c.ID, kind, delta, planID, addonRef, title, plan.Days, plan.FeaturedDays, amount, plan.Currency, stamp(at)); err != nil {
		return unavailableReply()
	}
	id := strconv.FormatInt(made.ID, 10)
	bk := signBack(key, b)
	if bk == "" {
		ledgerCancel(made.ID)
		return unavailableReply()
	}
	ret := origin + "/p/listings/checkout/return?b=" + url.QueryEscape(bk) + "&s=" + id
	dl := stripeDeadline(now().Add(checkoutBudget))
	sid, page, err := stripeCreateLedgerSession(s.Place.StripeKey, ledgerSessionIn{
		CreditID: made.ID, Lines: lines, Currency: plan.Currency,
		SuccessURL: ret, CancelURL: ret + "&x=1", Email: c.Email, ExpiresAt: at.Add(time.Hour),
		Tax: s.Ledger.StripeTax, Invoice: s.Ledger.StripeInvoices,
	}, dl)
	if err != nil {
		ledgerCancel(made.ID)
		logID("credits checkout failed", id)
		return msgBack(key, b, "pay_down")
	}
	n, err := dbExecN(`UPDATE lst_credits SET session_id = $2::text, checkout_url = $3::text, updated_at = $4::timestamptz WHERE id = $1::bigint AND status = 'open'`,
		made.ID, sid, page, stamp(now()))
	if err != nil || n == 0 {
		_ = stripeExpireSession(s.Place.StripeKey, sid, dl)
		ledgerCancel(made.ID)
		return unavailableReply()
	}
	return seeOther(backURL(b, signView(key, view{K: "leave_credits", M: id, X: now().Add(viewMsgTTL).Unix()})))
}

// ledgerCancel closes a purchase that never got a session. A failure is left
// to the cron, which expires an open purchase after two hours.
func ledgerCancel(id int64) {
	if err := dbExec(ledgerCancelSQL, id, stamp(now())); err != nil {
		logID("credits purchase not cancelled", strconv.FormatInt(id, 10))
	}
}

// serveCheckoutReturnAny is GET /checkout/return: a credits return (query
// key s) goes to the credits view, everything else is the placement return,
// unchanged.
func serveCheckoutReturnAny(r sdk.HTTPRequest) sdk.HTTPResponse {
	if len(r.Query["s"]) == 0 {
		return serveCheckoutReturn(r)
	}
	key, err := hmacSecret()
	if err != nil {
		return unavailableReply()
	}
	first := func(name string) string {
		if v := r.Query[name]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	b, ok := readBack(key, first("b"))
	if !ok {
		return seeOther("/")
	}
	id := first("s")
	if !placementIDRe.MatchString(id) || strings.HasPrefix(id, "0") {
		return seeOther(b.P)
	}
	kind := "credits_paid"
	if first("x") == "1" {
		kind = "credits_cancel"
	}
	return seeOther(backURL(b, signView(key, view{K: kind, M: id, X: now().Add(viewMsgTTL).Unix()})))
}
