package main

import (
	"encoding/json"
	"net/http"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// plan is a paid placement offer the owner defines: which scope kind, which
// scope ids, for how many days, at what price, in how many spots.
type plan struct {
	ID         int64    `json:"id"`
	Title      string   `json:"title"`
	ScopeKind  string   `json:"scope_kind"` // category | area | site
	ScopeIDs   []string `json:"scope_ids"`  // empty for site
	Days       int      `json:"days"`
	PriceMinor int64    `json:"price_minor"`
	Currency   string   `json:"currency"`
	Spots      int      `json:"spots"`
	Active     bool     `json:"active"`
}

const maxPlanScopeIDs = 50

// check normalises the plan in place and returns an error message, empty when
// the plan is fine. defCurrency fills an empty currency.
func (p *plan) check(defCurrency string) string {
	p.Title = plainText(p.Title, false)
	if n := utf8.RuneCountInString(p.Title); n < 1 || n > 80 {
		return "title must be 1 to 80 characters"
	}
	switch p.ScopeKind {
	case "site":
		if len(p.ScopeIDs) != 0 {
			return "a site plan has no scope ids"
		}
	case "category", "area":
		if len(p.ScopeIDs) < 1 || len(p.ScopeIDs) > maxPlanScopeIDs {
			return "scope_ids must hold 1 to 50 ids"
		}
	default:
		return "scope_kind must be category, area or site"
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(p.ScopeIDs))
	for _, id := range p.ScopeIDs {
		if !entryIDRe.MatchString(id) {
			return "scope_ids holds an invalid id"
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	p.ScopeIDs = ids
	if p.Days < 1 || p.Days > 366 {
		return "days must be 1 to 366"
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
	if p.Spots < 1 || p.Spots > 20 {
		return "spots must be 1 to 20"
	}
	return ""
}

// plansListSQL answers one jsonb document with every plan and how many
// placements of it are held or active.
const plansListSQL = `SELECT jsonb_build_object('plans', coalesce(jsonb_agg(jsonb_build_object(
  'id', p.id, 'title', p.title, 'scope_kind', p.scope_kind, 'scope_ids', to_jsonb(p.scope_ids),
  'days', p.days, 'price_minor', p.price_minor, 'currency', p.currency, 'spots', p.spots, 'active', p.active,
  'live', (SELECT count(*) FROM lst_placements x WHERE x.plan_id = p.id AND x.status IN ('held', 'active'))
) ORDER BY p.id), '[]'::jsonb)) FROM lst_plans p WHERE p.deleted_at IS NULL`

const planCreateSQL = `INSERT INTO lst_plans (title, scope_kind, scope_ids, days, price_minor, currency, spots, active, created_at, updated_at)
VALUES ($1::text, $2::text, ARRAY(SELECT jsonb_array_elements_text($3::jsonb)), $4::integer, $5::bigint, $6::text, $7::integer, $8::boolean, $9::timestamptz, $9::timestamptz)
RETURNING jsonb_build_object('id', id)`

// planUpdateSQL refuses (no row) a plan that is gone, whose spots would fall
// below a live slot, or whose scope kind would change after it has placements.
const planUpdateSQL = `UPDATE lst_plans SET title = $2::text, scope_kind = $3::text, scope_ids = ARRAY(SELECT jsonb_array_elements_text($4::jsonb)),
  days = $5::integer, price_minor = $6::bigint, currency = $7::text, spots = $8::integer, active = $9::boolean, updated_at = $10::timestamptz
WHERE id = $1::bigint AND deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM lst_placements x WHERE x.plan_id = $1::bigint AND x.status IN ('held', 'active') AND x.slot > $8::integer)
  AND (scope_kind = $3::text OR NOT EXISTS (SELECT 1 FROM lst_placements y WHERE y.plan_id = $1::bigint))
RETURNING jsonb_build_object('id', id)`

// planStateSQL tells why an update may be refused: the plan, its highest live
// slot and whether it has any placement row.
const planStateSQL = `SELECT jsonb_build_object('kind', p.scope_kind,
  'top_slot', coalesce((SELECT max(x.slot) FROM lst_placements x WHERE x.plan_id = p.id AND x.status IN ('held', 'active')), 0),
  'used', EXISTS (SELECT 1 FROM lst_placements y WHERE y.plan_id = p.id))
FROM lst_plans p WHERE p.id = $1::bigint AND p.deleted_at IS NULL`

const planDeleteSQL = `UPDATE lst_plans SET deleted_at = $2::timestamptz, active = false, updated_at = $2::timestamptz
WHERE id = $1::bigint AND deleted_at IS NULL`

// servePlansAdmin is GET /admin/plans: every plan with its live count.
func servePlansAdmin(sdk.HTTPRequest) sdk.HTTPResponse {
	var out struct {
		Plans []json.RawMessage `json:"plans"`
	}
	if err := dbJSON(plansListSQL, &out); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, out)
}

// servePlanSave is POST /admin/plans: {"plan": {...}} creates (id 0) or
// updates a plan, {"delete": id} retires one. Plans are never hard-deleted:
// placements reference them.
func servePlanSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		Plan   *plan `json:"plan"`
		Delete int64 `json:"delete"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	switch {
	case body.Plan != nil && body.Delete == 0:
		return savePlan(body.Plan)
	case body.Plan == nil && body.Delete > 0:
		n, err := dbExecN(planDeleteSQL, body.Delete, now())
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

// savePlan creates or updates one plan.
func savePlan(p *plan) sdk.HTTPResponse {
	if msg := p.check(loadSettings().Currency); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	ids, _ := json.Marshal(p.ScopeIDs)
	if p.ID == 0 {
		var made struct {
			ID int64 `json:"id"`
		}
		if err := dbJSON(planCreateSQL, &made, p.Title, p.ScopeKind, string(ids), p.Days, p.PriceMinor, p.Currency, p.Spots, p.Active, now()); err != nil {
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": made.ID})
	}
	var st struct {
		Kind    string `json:"kind"`
		TopSlot int    `json:"top_slot"`
		Used    bool   `json:"used"`
	}
	switch err := dbJSON(planStateSQL, &st, p.ID); {
	case err == errNoRows:
		return plain(http.StatusNotFound, "not found")
	case err != nil:
		return unavailable()
	}
	if p.Spots < st.TopSlot {
		return failReply(http.StatusConflict, "spots below live placements")
	}
	if st.Used && p.ScopeKind != st.Kind {
		return failReply(http.StatusConflict, "scope kind cannot change once the plan has placements")
	}
	var done struct {
		ID int64 `json:"id"`
	}
	switch err := dbJSON(planUpdateSQL, &done, p.ID, p.Title, p.ScopeKind, string(ids), p.Days, p.PriceMinor, p.Currency, p.Spots, p.Active, now()); {
	case err == errNoRows:
		return failReply(http.StatusConflict, "This plan changed; reload.")
	case err != nil:
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": done.ID})
}
