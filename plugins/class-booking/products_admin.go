package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/products", serveProductsGet)
	adminRoute("POST /admin/products", serveProductSave)
	adminRoute("POST /admin/products/{id}/archive", serveProductArchive)
}

// productView is a product as the admin page sees it. The Stripe ids stay
// server side: only the state of the sync is shown.
type productView struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	Kind            string  `json:"kind"`
	Credits         *int    `json:"credits"`
	ValidityDays    *int    `json:"validity_days"`
	AllowanceCount  *int    `json:"allowance_count"`
	AllowancePeriod *string `json:"allowance_period"`
	PriceCents      int64   `json:"price_cents"`
	Currency        string  `json:"currency"`
	AppliesTo       string  `json:"applies_to"`
	Active          bool    `json:"active"`
	Terms           string  `json:"terms"`
	Validity        string  `json:"validity"` // in words, "" without one
	Stripe          string  `json:"stripe"`   // synced | pending | off
	// Membership plans (E3); the product list is owner only.
	Includes   []planGrant    `json:"includes"`
	Discounts  []planDiscount `json:"discounts"`
	MemberInfo string         `json:"member_info"`
}

func viewOf(p product, ready bool) productView {
	state := "off"
	if ready {
		state = syncState(p)
	}
	validity := ""
	if p.ValidityDays != nil {
		validity = validityWords(*p.ValidityDays)
	}
	return productView{
		Validity: validity, ID: p.ID, Name: p.Name, Kind: p.Kind, Credits: p.Credits, ValidityDays: p.ValidityDays,
		AllowanceCount: p.AllowanceCount, AllowancePeriod: p.AllowancePeriod, PriceCents: p.PriceCents,
		Currency: p.Currency, AppliesTo: p.AppliesTo, Active: p.Active, Terms: planTerms(p), Stripe: state,
		Includes: p.Includes, Discounts: p.Discounts, MemberInfo: p.MemberInfo,
	}
}

// serveProductsGet is GET /admin/products. Owner only.
func serveProductsGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	c, _ := loadStripeConfig()
	ensureStripeMode(c)
	ps, err := loadProducts()
	if err != nil {
		logStep("products", err)
		return unavailable()
	}
	s, _ := loadSettings()
	views := make([]productView, 0, len(ps))
	for _, p := range ps {
		views = append(views, viewOf(p, c.ready()))
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "products": views, "currency": s.Currency, "stripe_ready": c.ready()})
}

const (
	insertProductSQL = `WITH i AS (INSERT INTO cb_products (name, kind, credits, validity_days, allowance_count, allowance_period, price_cents, currency, applies_to, active)
  VALUES ($1::text, $2::text, $3::integer, $4::integer, $5::integer, $6::text, $7::integer, $8::text, $9::text, COALESCE($10::boolean, true)) RETURNING id)
SELECT to_jsonb(COALESCE((SELECT id FROM i), 0))`
	updateProductSQL = `WITH u AS (UPDATE cb_products SET name = $1::text, credits = $3::integer, validity_days = $4::integer, allowance_count = $5::integer,
  allowance_period = $6::text, price_cents = $7::integer, currency = $8::text, applies_to = $9::text, active = COALESCE($10::boolean, active), updated_at = now()
  WHERE id = $11::bigint AND kind = $2::text RETURNING id)
SELECT to_jsonb(COALESCE((SELECT id FROM u), 0))`
	productKindSQL = `SELECT to_jsonb((SELECT kind FROM cb_products WHERE id = $1::bigint))`
)

// serveProductSave is POST /admin/products: create (id 0) or update, then sync
// the Stripe Product and Price when Stripe is configured. A failed sync still
// answers 200 with stripe "pending": the maintain cron retries. Owner only.
func serveProductSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	var in productInput
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("products settings", err)
		return unavailable()
	}
	if msg := in.validate(s.Currency); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	id := in.ID
	if id == 0 {
		if err := dbJSON(insertProductSQL, &id, in.Name, in.Kind, in.Credits, in.ValidityDays, in.AllowanceCount,
			in.AllowancePeriod, in.PriceCents, s.Currency, in.AppliesTo, in.Active); err != nil {
			return writeError(err)
		}
	} else {
		var kind *string
		if err := dbJSON(productKindSQL, &kind, id); err != nil {
			logStep("product", err)
			return unavailable()
		}
		if kind == nil {
			return failReply(http.StatusNotFound, "no such product")
		}
		if *kind != in.Kind {
			return failReply(http.StatusConflict, "create a new product instead")
		}
		var got int64
		if err := dbJSON(updateProductSQL, &got, in.Name, in.Kind, in.Credits, in.ValidityDays, in.AllowanceCount,
			in.AllowancePeriod, in.PriceCents, s.Currency, in.AppliesTo, in.Active, id); err != nil {
			return writeError(err)
		}
		if got == 0 {
			return failReply(http.StatusNotFound, "no such product")
		}
	}
	if in.Kind == "membership" {
		if err := savePlan(id, &in); err != nil {
			return writeError(err)
		}
	}
	c, _ := loadStripeConfig()
	ensureStripeMode(c)
	p, err := loadProduct(id)
	if err != nil || p == nil {
		logStep("product", err)
		return unavailable()
	}
	if c.ready() && p.Active {
		if _, err := syncProduct(c, *p, newDeadline(8*time.Second)); err != nil {
			logStep("product sync", err)
		}
		if q, err := loadProduct(id); err == nil && q != nil {
			p = q
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "product": viewOf(*p, c.ready()), "stripe": viewOf(*p, c.ready()).Stripe})
}

// serveProductArchive is POST /admin/products/{id}/archive: the product is no
// longer sold. Past purchases keep it. No Stripe call. Owner only.
func serveProductArchive(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	n, err := dbExecN(`UPDATE cb_products SET active = false, updated_at = now() WHERE id = $1::bigint`, id)
	if err != nil {
		return writeError(err)
	}
	if n == 0 {
		return failReply(http.StatusNotFound, "no such product")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
