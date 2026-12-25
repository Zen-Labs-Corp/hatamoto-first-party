package main

import (
	"errors"
	"regexp"
)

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
	Annual      *int64 `json:"annual_amount"`
	Founding    bool   `json:"founding"`
	FoundingCap *int   `json:"founding_cap"`
	TrialDays   int    `json:"trial_days"`
	SortOrder   int    `json:"sort_order"`

	InvoiceAllowed bool `json:"invoice_allowed"`

	ProductID          string `json:"stripe_product_id"`
	MonthlyPriceID     string `json:"monthly_price_id"`
	MonthlyPriceAmount *int64 `json:"monthly_price_amount"`
	AnnualPriceID      string `json:"annual_price_id"`
	AnnualPriceAmount  *int64 `json:"annual_price_amount"`
	PriceCurrency      string `json:"price_currency"`
	Synced             bool   `json:"synced"`
	Archived           bool   `json:"archived"`
}

const tierCols = `jsonb_build_object('id', id, 'slug', slug, 'name', name, 'benefits', benefits, 'currency', currency, ` +
	`'monthly_amount', monthly_amount, 'annual_amount', annual_amount, 'founding', founding, 'founding_cap', founding_cap, ` +
	`'trial_days', trial_days, 'sort_order', sort_order, 'invoice_allowed', invoice_allowed, 'stripe_product_id', coalesce(stripe_product_id, ''), ` +
	`'monthly_price_id', coalesce(monthly_price_id, ''), 'monthly_price_amount', monthly_price_amount, ` +
	`'annual_price_id', coalesce(annual_price_id, ''), 'annual_price_amount', annual_price_amount, ` +
	`'price_currency', coalesce(price_currency, ''), 'synced', synced_at IS NOT NULL, 'archived', archived_at IS NOT NULL)`

const sqlListTiers = `SELECT coalesce(jsonb_agg(` + tierCols + ` ORDER BY sort_order, id), '[]'::jsonb) FROM tiers ` +
	`WHERE $1::boolean OR archived_at IS NULL`

const sqlTierByID = `SELECT coalesce(jsonb_agg(` + tierCols + `), '[]'::jsonb) FROM tiers WHERE id = $1::bigint`

const sqlTierBySlug = `SELECT coalesce(jsonb_agg(` + tierCols + `), '[]'::jsonb) FROM tiers WHERE slug = $1`

const sqlInsertTier = `WITH i AS (INSERT INTO tiers (slug, name, benefits, currency, monthly_amount, annual_amount, founding, founding_cap, ` +
	`trial_days, sort_order, invoice_allowed) VALUES ($1, $2, $3, $4, $5::bigint, $6::bigint, $7::boolean, $8::integer, $9::integer, $10::integer, $11::boolean) ` +
	`ON CONFLICT (slug) DO NOTHING RETURNING id) SELECT coalesce(jsonb_agg(jsonb_build_object('id', id)), '[]'::jsonb) FROM i`

// sqlUpdateTier never touches the slug: members and Stripe metadata hold it.
// A saved change is unsynced until the next sync.
const sqlUpdateTier = `UPDATE tiers SET name = $2, benefits = $3, currency = $4, monthly_amount = $5::bigint, annual_amount = $6::bigint, ` +
	`founding = $7::boolean, founding_cap = $8::integer, trial_days = $9::integer, sort_order = $10::integer, invoice_allowed = $11::boolean, ` +
	`synced_at = NULL, updated_at = $12::timestamptz WHERE id = $1::bigint`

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

// saveTier inserts a tier (ID 0) or updates the editable fields of one. The
// slug of an existing tier never changes. It returns the id.
func saveTier(t tier) (int64, error) {
	at := timeArg(now())
	if t.ID != 0 {
		return t.ID, dbExec(sqlUpdateTier, t.ID, t.Name, t.Benefits, t.Currency, t.Monthly, t.Annual, t.Founding, t.FoundingCap, t.TrialDays, t.SortOrder, t.InvoiceAllowed, at)
	}
	var out []struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlInsertTier, &out, t.Slug, t.Name, t.Benefits, t.Currency, t.Monthly, t.Annual, t.Founding, t.FoundingCap, t.TrialDays, t.SortOrder, t.InvoiceAllowed); err != nil {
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
