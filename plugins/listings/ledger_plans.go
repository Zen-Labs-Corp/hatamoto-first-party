package main

import (
	"encoding/json"
	"net/http"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// ledgerPlan is a credit plan the owner defines: a price, how many entry
// credits it grants, how many days each entry runs and how many days a
// feature credit keeps an entry featured.
type ledgerPlan struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	PriceMinor   int64  `json:"price_minor"`
	Currency     string `json:"currency"`
	Credits      int    `json:"credits"`
	Days         int    `json:"days"` // 1..365, the range of lst_pending.days
	FeaturedDays int    `json:"featured_days"`
	Active       bool   `json:"active"`
	Sort         int    `json:"sort"`
}

// check normalises the plan in place and returns an error message, empty when
// the plan is fine. defCurrency fills an empty currency.
func (p *ledgerPlan) check(defCurrency string) string {
	p.Title = plainText(p.Title, false)
	if n := utf8.RuneCountInString(p.Title); n < 1 || n > 80 {
		return "title must be 1 to 80 characters"
	}
	if p.PriceMinor < 1 || p.PriceMinor > stripeMaxMinor {
		return "price_minor must be 1 to 99999999"
	}
	if p.Currency == "" {
		p.Currency = defCurrency
	}
	if !currencyRe.MatchString(p.Currency) {
		return "currency must be a three letter upper-case code"
	}
	switch {
	case p.Credits < 0 || p.Credits > 100:
		return "credits must be 0 to 100"
	case p.Days < 1 || p.Days > 365:
		return "days must be 1 to 365"
	case p.FeaturedDays < 0 || p.FeaturedDays > 366:
		return "featured_days must be 0 to 366"
	case p.Credits == 0 && p.FeaturedDays == 0:
		return "a plan grants entry credits, featured days or both"
	case p.Sort < 0 || p.Sort > 999:
		return "sort must be 0 to 999"
	}
	return ""
}

// isLedgerAdmin is true for the owner routes asked for the credits view
// (?kind=credits); every other request keeps the placement behaviour.
func isLedgerAdmin(r sdk.HTTPRequest) bool { return queryValue(r, "kind") == "credits" }

// ledgerPlansSQL answers one jsonb document: the plans with how many were
// sold, this month's takings per currency and the live and featured entries.
// $1 and $2 bound this month. No contributor, session or payment id leaves
// the database.
const ledgerPlansSQL = `SELECT jsonb_build_object(
 'plans', coalesce((SELECT jsonb_agg(jsonb_build_object(
   'id', p.id, 'title', p.title, 'price_minor', p.price_minor, 'currency', p.currency, 'credits', p.credits,
   'days', p.days, 'featured_days', p.featured_days, 'active', p.active, 'sort', p.sort,
   'sold', (SELECT count(*) FROM lst_credits c WHERE c.reason = 'purchase' AND c.status = 'paid' AND (c.plan_id = p.id OR c.addon_plan_id = p.id))
 ) ORDER BY p.sort, p.id) FROM lst_credit_plans p WHERE p.deleted_at IS NULL), '[]'::jsonb),
 'revenue', coalesce((SELECT jsonb_agg(jsonb_build_object('currency', r.currency, 'amount_minor', r.total, 'count', r.n))
   FROM (SELECT currency, sum(paid_minor) AS total, count(*) AS n FROM lst_credits
     WHERE reason = 'purchase' AND status = 'paid' AND paid_at >= $1::timestamptz AND paid_at < $2::timestamptz
     GROUP BY currency ORDER BY currency) r), '[]'::jsonb),
 'live', (SELECT count(*) FROM lst_entries WHERE published),
 'featured', (SELECT count(*) FROM lst_entries WHERE published AND featured))`

const ledgerPlanCreateSQL = `INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, active, sort, created_at, updated_at)
VALUES ($1::text, $2::bigint, $3::text, $4::integer, $5::integer, $6::integer, $7::boolean, $8::integer, $9::timestamptz, $9::timestamptz)
RETURNING jsonb_build_object('id', id)`

const ledgerPlanUpdateSQL = `UPDATE lst_credit_plans SET title = $2::text, price_minor = $3::bigint, currency = $4::text, credits = $5::integer,
  days = $6::integer, featured_days = $7::integer, active = $8::boolean, sort = $9::integer, updated_at = $10::timestamptz
WHERE id = $1::bigint AND deleted_at IS NULL
RETURNING jsonb_build_object('id', id)`

const ledgerPlanDeleteSQL = `UPDATE lst_credit_plans SET deleted_at = $2::timestamptz, active = false, updated_at = $2::timestamptz
WHERE id = $1::bigint AND deleted_at IS NULL`

// serveLedgerPlans is GET /admin/plans?kind=credits, owner only (checked by
// the dispatcher): the plans, this month's takings, the live and featured
// counts and what the owner has set up in Stripe. The keys never leave Go.
func serveLedgerPlans(sdk.HTTPRequest) sdk.HTTPResponse {
	s := loadSettings()
	at := now().UTC()
	month := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	var out struct {
		Plans    []json.RawMessage `json:"plans"`
		Revenue  []json.RawMessage `json:"revenue"`
		Live     int               `json:"live"`
		Featured int               `json:"featured"`
	}
	if err := dbJSON(ledgerPlansSQL, &out, stamp(month), stamp(month.AddDate(0, 1, 0))); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{
		"plans": out.Plans, "revenue": out.Revenue, "live": out.Live, "featured": out.Featured,
		"stripe_ready": s.Place.stripeReady(), "test_mode": s.Place.TestModeNote && s.Place.testMode(),
		"tax": s.Ledger.StripeTax, "invoices": s.Ledger.StripeInvoices,
	})
}

// serveLedgerPlanSave is POST /admin/plans?kind=credits: {"plan": {...}}
// creates (id 0) or updates a plan, {"delete": id} retires one. Plans are
// never hard-deleted: the ledger references them.
func serveLedgerPlanSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		Plan   *ledgerPlan `json:"plan"`
		Delete int64       `json:"delete"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	switch {
	case body.Plan != nil && body.Delete == 0:
		return saveLedgerPlan(body.Plan)
	case body.Plan == nil && body.Delete > 0:
		n, err := dbExecN(ledgerPlanDeleteSQL, body.Delete, now())
		switch {
		case err != nil:
			return unavailable()
		case n == 0:
			return plain(http.StatusNotFound, "not found")
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	}
	return failReply(http.StatusBadRequest, "send a plan or a delete id")
}

// saveLedgerPlan creates or updates one credit plan.
func saveLedgerPlan(p *ledgerPlan) sdk.HTTPResponse {
	if msg := p.check(loadSettings().Currency); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var done struct {
		ID int64 `json:"id"`
	}
	if p.ID == 0 {
		if err := dbJSON(ledgerPlanCreateSQL, &done, p.Title, p.PriceMinor, p.Currency, p.Credits, p.Days, p.FeaturedDays, p.Active, p.Sort, now()); err != nil {
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": done.ID})
	}
	switch err := dbJSON(ledgerPlanUpdateSQL, &done, p.ID, p.Title, p.PriceMinor, p.Currency, p.Credits, p.Days, p.FeaturedDays, p.Active, p.Sort, now()); {
	case err == errNoRows:
		return plain(http.StatusNotFound, "not found")
	case err != nil:
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": done.ID})
}
