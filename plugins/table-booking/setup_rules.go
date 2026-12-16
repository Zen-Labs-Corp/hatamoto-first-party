package main

import (
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

// Payment rules are edited by the owner only: they decide what a guest pays.
func init() {
	setupKindRoute("rules", setupKind{
		table:     "tb_payment_rules",
		limit:     100,
		ownerOnly: true,
		list: `SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY s.priority, s.id), '[]'::jsonb)
FROM (SELECT id, name, priority, party_min, party_max, service_id, weekdays, first_day, last_day, kind, per_guest_cents, cancel_hours, online
 FROM tb_payment_rules ORDER BY priority, id LIMIT $1) s`,
		save: saveRule,
		errs: []errRule{
			{"tb_payment_rules_service_fk", 400, "unknown service"},
			{"tb_payment_rules_party_chk", 400, "party to must be at least party from"},
			{"tb_payment_rules_days_chk", 400, "the last day is before the first day"},
		},
	})
}

// ruleRow is the body of a rule save. Money is integer minor units.
type ruleRow struct {
	ID            int64   `json:"id"` // 0 = new
	Name          string  `json:"name"`
	Priority      int     `json:"priority"`
	PartyMin      int     `json:"party_min"`
	PartyMax      *int    `json:"party_max"`  // null = no upper limit
	ServiceID     *int64  `json:"service_id"` // null = every service
	Weekdays      []int   `json:"weekdays"`   // empty = every day
	FirstDay      *string `json:"first_day"`  // YYYY-MM-DD or null
	LastDay       *string `json:"last_day"`
	Kind          string  `json:"kind"`            // deposit | guarantee
	PerGuestCents int64   `json:"per_guest_cents"` // 1..99999999
	CancelHours   *int    `json:"cancel_hours"`    // null = the cancel_window_hours setting
	Online        bool    `json:"online"`
}

const (
	ruleInsertSQL = `WITH r AS (INSERT INTO tb_payment_rules (name, priority, party_min, party_max, service_id, weekdays, first_day, last_day, kind, per_guest_cents, cancel_hours, online)
 VALUES ($1, $2, $3, $4, $5, ARRAY(SELECT d::smallint FROM jsonb_array_elements_text($6::jsonb) AS w(d)), $7::date, $8::date, $9, $10, $11, $12) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
	ruleUpdateSQL = `WITH r AS (UPDATE tb_payment_rules SET name = $2, priority = $3, party_min = $4, party_max = $5, service_id = $6,
 weekdays = ARRAY(SELECT d::smallint FROM jsonb_array_elements_text($7::jsonb) AS w(d)), first_day = $8::date, last_day = $9::date,
 kind = $10, per_guest_cents = $11, cancel_hours = $12, online = $13, updated_at = now() WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`
)

// dayOrNil validates an optional YYYY-MM-DD; "" and null are no date.
func dayOrNil(p *string) (arg any, ok bool) {
	if p == nil || *p == "" {
		return nil, true
	}
	if _, ok := validDay(*p); !ok {
		return nil, false
	}
	return *p, true
}

func saveRule(r sdk.HTTPRequest) (string, []any, string) {
	var in ruleRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return "", nil, "bad request"
	}
	in.Name = strings.TrimSpace(in.Name)
	first, firstOK := dayOrNil(in.FirstDay)
	last, lastOK := dayOrNil(in.LastDay)
	switch {
	case !validText(in.Name, 60):
		return "", nil, "the name is 1 to 60 characters"
	case in.Kind != "deposit" && in.Kind != "guarantee":
		return "", nil, "the rule is a deposit or a card guarantee"
	case in.PerGuestCents < 1 || in.PerGuestCents > maxTotalCents:
		return "", nil, "the amount per guest is above 0 and at most 999999.99"
	case in.Priority < 0 || in.Priority > 999:
		return "", nil, "priority is 0 to 999"
	case in.PartyMin < 1 || in.PartyMin > 500:
		return "", nil, "party from is 1 to 500"
	case in.PartyMax != nil && (*in.PartyMax < in.PartyMin || *in.PartyMax > 500):
		return "", nil, "party to must be at least party from, at most 500"
	case in.ServiceID != nil && !validID(*in.ServiceID):
		return "", nil, "unknown service"
	case len(in.Weekdays) > 7:
		return "", nil, "pick weekdays 1 to 7"
	case !firstOK || !lastOK:
		return "", nil, "days are YYYY-MM-DD"
	case first != nil && last != nil && last.(string) < first.(string):
		return "", nil, "the last day is before the first day"
	case in.CancelHours != nil && (*in.CancelHours < 0 || *in.CancelHours > 720):
		return "", nil, "the free cancellation window is 0 to 720 hours"
	}
	days := slices.Clone(in.Weekdays)
	slices.Sort(days)
	days = slices.Compact(days)
	if len(days) > 0 && (days[0] < 1 || days[len(days)-1] > 7) {
		return "", nil, "pick weekdays 1 to 7"
	}
	if days == nil {
		days = []int{}
	}
	args := []any{in.Name, in.Priority, in.PartyMin, in.PartyMax, in.ServiceID, jsonText(days), first, last, in.Kind, in.PerGuestCents, in.CancelHours, in.Online}
	if in.ID > 0 {
		return ruleUpdateSQL, append([]any{in.ID}, args...), ""
	}
	return ruleInsertSQL, args, ""
}
