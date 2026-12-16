package main

import (
	"errors"
	"strings"
	"time"
)

// freeExpiredSQL cancels held rows of one plan and scope whose hold ran out,
// so their slots can be taken again.
const freeExpiredSQL = `UPDATE lst_placements SET status = 'cancelled', updated_at = $3::timestamptz
 WHERE plan_id = $1::bigint AND scope_id = $2::text AND status = 'held' AND hold_until < $3::timestamptz`

// takeSlotSQL inserts one row at the lowest free slot 1..spots of the plan. A
// lost race (two takers, one slot) inserts nothing: lst_placements_slot_idx
// and ON CONFLICT DO NOTHING turn it into a null answer. A held row carries
// hold_until and no dates ($8 null); a comp row is active from $8.
const takeSlotSQL = `WITH p AS (SELECT id, spots, days, price_minor, currency FROM lst_plans
   WHERE id = $1::bigint AND active AND deleted_at IS NULL),
 s AS (SELECT g AS slot FROM p, generate_series(1, p.spots) g
   WHERE NOT EXISTS (SELECT 1 FROM lst_placements x WHERE x.plan_id = p.id AND x.scope_id = $2::text
     AND x.slot = g AND x.status IN ('held', 'active')) ORDER BY g LIMIT 1),
 ins AS (INSERT INTO lst_placements (plan_id, scope_id, entity_id, contributor_id, slot, status, comp,
     hold_until, starts_at, ends_at, amount_minor, currency, created_at, updated_at)
   SELECT p.id, $2::text, $3::text, $4::bigint, s.slot, $5::text, $6::boolean,
     $7::timestamptz, $8::timestamptz, $8::timestamptz + make_interval(days => p.days),
     CASE WHEN $6::boolean THEN 0 ELSE p.price_minor END, p.currency, $9::timestamptz, $9::timestamptz
   FROM p, s
   ON CONFLICT (plan_id, scope_id, slot) WHERE status IN ('held', 'active') DO NOTHING
   RETURNING id, slot, amount_minor, currency)
 SELECT coalesce((SELECT to_jsonb(ins) FROM ins), 'null'::jsonb)`

// slotTaken is the row takeSlot created.
type slotTaken struct {
	ID          int64  `json:"id"`
	Slot        int    `json:"slot"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

var (
	// errJustTaken: no free slot (full, lost race, or no such live plan).
	errJustTaken = errors.New("just taken")
	// errAlreadyLive: the entry already holds a live spot in this plan and scope.
	errAlreadyLive = errors.New("already live")
)

// takeSlot holds (comp false) or grants (comp true) one slot of a plan for an
// entry. holdUntil is the end of the hold and is ignored for a comp; at is
// the clock. contributorID is nil for an owner comp.
func takeSlot(planID int64, scopeID, entityID string, contributorID *int64, comp bool, holdUntil, at time.Time) (slotTaken, error) {
	if err := dbExec(freeExpiredSQL, planID, scopeID, stamp(at)); err != nil {
		return slotTaken{}, err
	}
	status, hold, starts := "held", any(stamp(holdUntil)), any(nil)
	if comp {
		status, hold, starts = "active", nil, stamp(at)
	}
	var who any
	if contributorID != nil {
		who = *contributorID
	}
	// A second try covers two takers that picked the same free slot while
	// more are left: the loser re-reads and picks the next one.
	for try := 0; try < 2; try++ {
		var got *slotTaken
		err := dbJSON(takeSlotSQL, &got, planID, scopeID, entityID, who, status, comp, hold, starts, stamp(at))
		if err != nil {
			if isInvalid(err) && strings.Contains(err.Error(), "lst_placements_entry_idx") {
				return slotTaken{}, errAlreadyLive
			}
			return slotTaken{}, err
		}
		if got != nil {
			return *got, nil
		}
	}
	return slotTaken{}, errJustTaken
}
