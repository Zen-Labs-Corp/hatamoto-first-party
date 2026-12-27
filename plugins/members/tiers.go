package main

import (
	"cmp"
	"errors"
	"regexp"
	"strings"
)

// intervalQuarter is the stored key of a plan billed every 3 months. Stripe
// reports it as interval month with interval_count 3.
const intervalQuarter = "quarter"

// tierSlugRe is the slug rule of the host (entity access values): a tier whose
// slug does not match is dropped from the editor options and refused as an
// access value. Keep it identical to the CHECK in migrations/002_paid.sql.
var tierSlugRe = regexp.MustCompile(`^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`)

var errSlugTaken = errors.New("tier slug is taken")

// tier is one row of tiers. Amounts are minor units of Currency; the Stripe
// ids and *PriceAmount record what was last synced.
type tier struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Benefits    string `json:"benefits"`
	Currency    string `json:"currency"`
	Monthly     *int64 `json:"monthly_amount"`
	Quarterly   *int64 `json:"quarterly_amount"`
	Annual      *int64 `json:"annual_amount"`
	Founding    bool   `json:"founding"`
	FoundingCap *int   `json:"founding_cap"`
	TrialDays   int    `json:"trial_days"`
	SortOrder   int    `json:"sort_order"`

	InvoiceAllowed bool `json:"invoice_allowed"`

	// Perks and fulfilment. DeliveryCountries are upper-case ISO 3166-1 alpha-2 codes.
	IncludesDelivery  bool     `json:"includes_delivery"`
	PickupAllowed     bool     `json:"pickup_allowed"`
	DeliveryCountries []string `json:"delivery_countries"`
	PickupText        string   `json:"pickup_text"`
	PerksText         string   `json:"perks_text"`
	PerksCode         string   `json:"perks_code"`
	ConfirmText       string   `json:"confirm_text"`

	// A fixed renewal date (both set, or neither) and whether monthly
	// instalments stop at it.
	RenewsMonth             *int `json:"renews_month"`
	RenewsDay               *int `json:"renews_day"`
	InstalmentsEndAtRenewal bool `json:"instalments_end_at_renewal"`

	// Pricing is "single" (one person), "person" (the price per person on the
	// membership) or "family" (one price for the household, at most MaxAdults
	// adults). MinAge and MaxAge limit the age of each person on the cut-off date.
	Pricing   string `json:"pricing"`
	MaxAdults *int   `json:"max_adults"`
	MinAge    *int   `json:"min_age"`
	MaxAge    *int   `json:"max_age"`

	ProductID            string `json:"stripe_product_id"`
	MonthlyPriceID       string `json:"monthly_price_id"`
	MonthlyPriceAmount   *int64 `json:"monthly_price_amount"`
	QuarterlyPriceID     string `json:"quarterly_price_id"`
	QuarterlyPriceAmount *int64 `json:"quarterly_price_amount"`
	AnnualPriceID        string `json:"annual_price_id"`
	AnnualPriceAmount    *int64 `json:"annual_price_amount"`
	PriceCurrency        string `json:"price_currency"`
	Synced               bool   `json:"synced"`
	Archived             bool   `json:"archived"`
}

// delivers is true when the tier has something to fulfil: a delivery or a pickup.
func (t tier) delivers() bool { return t.IncludesDelivery || t.PickupAllowed }

// household is true for a tier that carries several people.
func (t tier) household() bool { return t.Pricing == pricingPerson || t.Pricing == pricingFamily }

// renewal is the tier's fixed renewal date; ok only when both parts are set and in range.
func (t tier) renewal() (month, day int, ok bool) {
	if t.RenewsMonth == nil || t.RenewsDay == nil {
		return 0, 0, false
	}
	month, day = *t.RenewsMonth, *t.RenewsDay
	return month, day, month >= 1 && month <= 12 && day >= 1 && day <= 28
}

// The price shapes of a tier.
const (
	pricingSingle = "single"
	pricingPerson = "person"
	pricingFamily = "family"
)

const tierCols = `jsonb_build_object('id', id, 'slug', slug, 'name', name, 'benefits', benefits, 'currency', currency, ` +
	`'monthly_amount', monthly_amount, 'annual_amount', annual_amount, 'founding', founding, 'founding_cap', founding_cap, ` +
	`'trial_days', trial_days, 'sort_order', sort_order, 'invoice_allowed', invoice_allowed, 'stripe_product_id', coalesce(stripe_product_id, ''), ` +
	`'monthly_price_id', coalesce(monthly_price_id, ''), 'monthly_price_amount', monthly_price_amount, ` +
	`'annual_price_id', coalesce(annual_price_id, ''), 'annual_price_amount', annual_price_amount, ` +
	`'quarterly_amount', quarterly_amount, 'quarterly_price_id', coalesce(quarterly_price_id, ''), 'quarterly_price_amount', quarterly_price_amount, ` +
	`'includes_delivery', includes_delivery, 'pickup_allowed', pickup_allowed, 'delivery_countries', to_jsonb(delivery_countries), ` +
	`'pickup_text', pickup_text, 'perks_text', perks_text, 'perks_code', perks_code, 'confirm_text', confirm_text, ` +
	`'renews_month', renews_month, 'renews_day', renews_day, 'instalments_end_at_renewal', instalments_end_at_renewal, ` +
	`'pricing', pricing, 'max_adults', max_adults, 'min_age', min_age, 'max_age', max_age, ` +
	`'price_currency', coalesce(price_currency, ''), 'synced', synced_at IS NOT NULL, 'archived', archived_at IS NOT NULL)`

const sqlListTiers = `SELECT coalesce(jsonb_agg(` + tierCols + ` ORDER BY sort_order, id), '[]'::jsonb) FROM tiers ` +
	`WHERE $1::boolean OR archived_at IS NULL`

const sqlTierByID = `SELECT coalesce(jsonb_agg(` + tierCols + `), '[]'::jsonb) FROM tiers WHERE id = $1::bigint`

const sqlTierBySlug = `SELECT coalesce(jsonb_agg(` + tierCols + `), '[]'::jsonb) FROM tiers WHERE slug = $1`

const sqlInsertTier = `WITH i AS (INSERT INTO tiers (slug, name, benefits, currency, monthly_amount, annual_amount, founding, founding_cap, ` +
	`trial_days, sort_order, invoice_allowed, quarterly_amount, includes_delivery, pickup_allowed, delivery_countries, pickup_text, perks_text, perks_code, confirm_text, renews_month, renews_day, instalments_end_at_renewal, pricing, max_adults, min_age, max_age) ` +
	`VALUES ($1, $2, $3, $4, $5::bigint, $6::bigint, $7::boolean, $8::integer, $9::integer, $10::integer, $11::boolean, ` +
	`$12::bigint, $13::boolean, $14::boolean, string_to_array($15::text, ','), $16, $17, $18, $19, $20::integer, $21::integer, $22::boolean, $23, $24::integer, $25::integer, $26::integer) ` +
	`ON CONFLICT (slug) DO NOTHING RETURNING id) SELECT coalesce(jsonb_agg(jsonb_build_object('id', id)), '[]'::jsonb) FROM i`

// sqlUpdateTier never touches the slug: members and Stripe metadata hold it.
// A saved change is unsynced until the next sync.
const sqlUpdateTier = `UPDATE tiers SET name = $2, benefits = $3, currency = $4, monthly_amount = $5::bigint, annual_amount = $6::bigint, ` +
	`founding = $7::boolean, founding_cap = $8::integer, trial_days = $9::integer, sort_order = $10::integer, invoice_allowed = $11::boolean, ` +
	`quarterly_amount = $12::bigint, includes_delivery = $13::boolean, pickup_allowed = $14::boolean, delivery_countries = string_to_array($15::text, ','), ` +
	`pickup_text = $16, perks_text = $17, perks_code = $18, confirm_text = $19, ` +
	`renews_month = $21::integer, renews_day = $22::integer, instalments_end_at_renewal = $23::boolean, ` +
	`pricing = $24, max_adults = $25::integer, min_age = $26::integer, max_age = $27::integer, ` +
	`synced_at = NULL, updated_at = $20::timestamptz WHERE id = $1::bigint`

const sqlArchiveTier = `UPDATE tiers SET archived_at = $2::timestamptz, updated_at = $2::timestamptz WHERE id = $1::bigint AND archived_at IS NULL`

const sqlFoundingTaken = `SELECT jsonb_build_object('n', count(*)) FROM members WHERE tier_slug = $1 AND plan_status IN ('trialing', 'active', 'past_due')`

// listTiers answers the tiers by sort order; archived ones only on request.
func listTiers(includeArchived bool) ([]tier, error) {
	var out []tier
	err := dbJSON(sqlListTiers, &out, includeArchived)
	return out, err
}

func oneTier(sql string, arg any) (*tier, error) {
	var out []tier
	if err := dbJSON(sql, &out, arg); err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

// tierByID is nil, nil when there is no such tier.
func tierByID(id int64) (*tier, error) { return oneTier(sqlTierByID, id) }

// tierBySlug is nil, nil when there is no such tier.
func tierBySlug(slug string) (*tier, error) { return oneTier(sqlTierBySlug, slug) }

// tierAllowed reports whether a plan may carry slug: a tier row exists (archived
// tiers keep theirs) and it is not a course tier.
func tierAllowed(slug string) (bool, error) {
	if slug == enrolledTier || strings.HasPrefix(slug, courseTierPrefix) {
		return false, nil
	}
	t, err := tierBySlug(slug)
	return t != nil, err
}

// saveTier inserts a tier (ID 0) or updates the editable fields of one. The
// slug of an existing tier never changes. It returns the id.
func saveTier(t tier) (int64, error) {
	at := timeArg(now())
	countries := strings.Join(t.DeliveryCountries, ",")
	pricing := cmp.Or(t.Pricing, pricingSingle)
	if t.ID != 0 {
		return t.ID, dbExec(sqlUpdateTier, t.ID, t.Name, t.Benefits, t.Currency, t.Monthly, t.Annual, t.Founding, t.FoundingCap, t.TrialDays, t.SortOrder, t.InvoiceAllowed,
			t.Quarterly, t.IncludesDelivery, t.PickupAllowed, countries, t.PickupText, t.PerksText, t.PerksCode, t.ConfirmText, at, t.RenewsMonth, t.RenewsDay, t.InstalmentsEndAtRenewal, pricing, t.MaxAdults, t.MinAge, t.MaxAge)
	}
	var out []struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlInsertTier, &out, t.Slug, t.Name, t.Benefits, t.Currency, t.Monthly, t.Annual, t.Founding, t.FoundingCap, t.TrialDays, t.SortOrder, t.InvoiceAllowed,
		t.Quarterly, t.IncludesDelivery, t.PickupAllowed, countries, t.PickupText, t.PerksText, t.PerksCode, t.ConfirmText, t.RenewsMonth, t.RenewsDay, t.InstalmentsEndAtRenewal, pricing, t.MaxAdults, t.MinAge, t.MaxAge); err != nil {
		return 0, err
	}
	if len(out) == 0 {
		return 0, errSlugTaken
	}
	return out[0].ID, nil
}

// archiveTier hides a tier from new buyers; members keep what they have.
func archiveTier(id int64) error { return dbExec(sqlArchiveTier, id, timeArg(now())) }

// foundingTaken counts the members who hold a seat of a tier now.
func foundingTaken(slug string) (int, error) {
	var out struct {
		N int `json:"n"`
	}
	err := dbJSON(sqlFoundingTaken, &out, slug)
	return out.N, err
}
