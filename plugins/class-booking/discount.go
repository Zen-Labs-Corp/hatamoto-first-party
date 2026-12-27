package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a membership product includes each paid period and the discounts its
// members get (E3). Both are rows beside the product, never part of priceKey:
// changing them never makes Stripe a new Price.

const maxMemberInfo = 2000

// planGrant is one "includes each period" line: desk days or room hours.
type planGrant struct {
	Kind        string `json:"kind"`         // "day" | "hour"
	Quantity    *int   `json:"quantity"`     // nil = unlimited; days or whole hours
	RolloverCap *int   `json:"rollover_cap"` // nil = unused units expire at renewal
}

// planDiscount is a percent off for the members of a plan.
type planDiscount struct {
	AppliesTo string `json:"applies_to"` // "room" | "day"
	Percent   int    `json:"percent"`    // 1..100
}

// validPlan checks the includes, discounts and member info of a membership
// and returns a plain message, "" when they are fine. Any other kind has none.
func (in *productInput) validPlan() string {
	in.MemberInfo = strings.TrimSpace(strings.ReplaceAll(in.MemberInfo, "\r", ""))
	if in.Kind != "membership" {
		if len(in.Includes) > 0 || len(in.Discounts) > 0 || in.MemberInfo != "" {
			return "only a membership includes days or hours, a discount or member info"
		}
		return ""
	}
	seen := map[string]bool{}
	for _, g := range in.Includes {
		if g.Kind != "day" && g.Kind != "hour" {
			return "a plan includes desk days or room hours"
		}
		if seen[g.Kind] {
			return "list desk days and room hours once each"
		}
		seen[g.Kind] = true
		if g.Quantity != nil && !intIn(g.Quantity, 1, 10000) {
			return "an included amount is 1 to 10000, or unlimited"
		}
		if g.RolloverCap != nil && !intIn(g.RolloverCap, 0, 10000) {
			return "carry over is 0 to 10000"
		}
		if g.Quantity == nil && g.RolloverCap != nil {
			return "unlimited needs no carry over"
		}
	}
	seen = map[string]bool{}
	for _, d := range in.Discounts {
		if d.AppliesTo != "room" && d.AppliesTo != "day" {
			return "a member discount is for rooms or day passes"
		}
		if seen[d.AppliesTo] {
			return "give each discount once"
		}
		seen[d.AppliesTo] = true
		if d.Percent < 1 || d.Percent > 100 {
			return "a discount is 1 to 100 percent"
		}
	}
	if in.MemberInfo != "" {
		if utf8.RuneCountInString(in.MemberInfo) > maxMemberInfo || !utf8.ValidString(in.MemberInfo) {
			return "member info is up to 2000 characters"
		}
		for _, r := range in.MemberInfo {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return "member info is plain text"
			}
		}
	}
	return ""
}

// savePlanSQL replaces the grants and discounts of membership $1 and sets its
// member info, in one statement. $2 grants jsonb, $3 discounts jsonb, $4
// member info ("" = none). Kinds that are no longer listed are deleted, the
// listed ones upserted, so the two never touch the same key.
const savePlanSQL = `WITH dg AS (DELETE FROM cb_plan_grants WHERE product_id = $1::bigint
    AND kind NOT IN (SELECT g->>'kind' FROM jsonb_array_elements($2::jsonb) g) RETURNING 1),
 ig AS (INSERT INTO cb_plan_grants (product_id, kind, quantity, rollover_cap)
    SELECT $1::bigint, g->>'kind', (g->>'quantity')::integer, (g->>'rollover_cap')::integer FROM jsonb_array_elements($2::jsonb) g
    ON CONFLICT ON CONSTRAINT cb_plan_grants_pkey DO UPDATE SET quantity = EXCLUDED.quantity, rollover_cap = EXCLUDED.rollover_cap RETURNING 1),
 dd AS (DELETE FROM cb_discounts WHERE product_id = $1::bigint
    AND applies_to NOT IN (SELECT d->>'applies_to' FROM jsonb_array_elements($3::jsonb) d) RETURNING 1),
 idc AS (INSERT INTO cb_discounts (product_id, applies_to, percent)
    SELECT $1::bigint, d->>'applies_to', (d->>'percent')::integer FROM jsonb_array_elements($3::jsonb) d
    ON CONFLICT ON CONSTRAINT cb_discounts_pkey DO UPDATE SET percent = EXCLUDED.percent RETURNING 1),
 u AS (UPDATE cb_products SET member_info = NULLIF($4::text, '') WHERE id = $1::bigint AND kind = 'membership' RETURNING id)
SELECT to_jsonb((SELECT count(*) FROM u))`

// savePlan stores the plan of a validated membership input.
func savePlan(id int64, in *productInput) error {
	grants, discounts := in.Includes, in.Discounts
	if grants == nil {
		grants = []planGrant{}
	}
	if discounts == nil {
		discounts = []planDiscount{}
	}
	g, _ := json.Marshal(grants)
	d, _ := json.Marshal(discounts)
	var n int
	return dbJSON(savePlanSQL, &n, id, string(g), string(d), in.MemberInfo)
}

// planLines are the "includes" and discount parts of a membership's terms:
// "6 desk days a month", "unlimited room hours", "30% off rooms".
func planLines(p product) []string {
	var out []string
	for _, k := range []string{"day", "hour"} {
		for _, g := range p.Includes {
			if g.Kind != k {
				continue
			}
			switch {
			case k == "day" && g.Quantity == nil:
				out = append(out, "every day")
			case k == "day":
				out = append(out, plural(*g.Quantity, "desk day")+" a month")
			case g.Quantity == nil:
				out = append(out, "unlimited room hours")
			default:
				out = append(out, plural(*g.Quantity, "room hour")+" a month")
			}
		}
	}
	for _, at := range []string{"room", "day"} {
		for _, d := range p.Discounts {
			if d.AppliesTo != at {
				continue
			}
			what := "rooms"
			if at == "day" {
				what = "day passes"
			}
			out = append(out, fmt.Sprintf("%d%% off %s", d.Percent, what))
		}
	}
	return out
}
