package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const (
	plansType       = "placement_plans"
	maxPlanClaims   = 10
	maxScopeLookups = 8
	checkoutPath    = "/p/listings/checkout"
)

// plansText are the words of the placement_plans section; the block's text
// prop overrides each of them.
var plansText = map[string]string{
	"title": "Featured spots", "note": "You buy position in a labelled \"Featured\" block, never ratings or reviews.",
	"offers_title": "Feature your entry", "mine_title": "Your featured spots", "plans_title": "Spots on offer",
	"top_of": "Top of %s", "spots_left": "%d of %d spots left", "full_until": "Full until %s", "days": "%d days",
	"buy": "Hold this spot and pay", "already": "Already featured here",
	"active": "Featured until %s", "held": "Payment pending", "ended": "Ended", "refunded": "Refunded",
	"remind":      "We will remind you %d days before it ends. It does not renew by itself.",
	"receipt":     "Receipt sent by Stripe",
	"leave_title": "You are leaving for secure checkout", "leave_text": "You will pay on Stripe. Card details never reach this site. Your spot is held for %d minutes.",
	"leave_button": "Continue to secure checkout",
	"paid":         "Thank you. Your spot starts as soon as Stripe confirms the payment.", "cancel": "Checkout was cancelled. Your spot is released.",
	"just_taken": "That spot was just taken.", "already_live": "This entry already has a live spot here.", "not_manager": "Only a manager of this entry can buy a spot.",
	"pay_off": "Payments are not set up on this site.", "pay_down": "Payment is not available right now. Try again later.", "slow_down": "Too many tries. Try again tomorrow.",
	"gone": "That spot is no longer on offer.", "signed_out": "Sign in to buy a spot.",
}

// plansMessages are the status words a redirect can carry to this section.
var plansMessages = []string{"just_taken", "already_live", "not_manager", "pay_off", "pay_down", "slow_down", "gone", "signed_out"}

// plansWords is plansText with the block's text prop applied.
func plansWords(b sdk.Block) map[string]string {
	words := maps.Clone(plansText)
	if m, ok := b.Content["text"].(map[string]any); ok {
		for k := range plansText {
			if v, ok := m[k].(string); ok && label(v) != "" {
				words[k] = label(v)
			}
		}
	}
	return words
}

// plansSQL answers everything the block shows in one document: the active
// plans with their live rows per scope ($1 contributor, 0 when signed out; $2
// the clock; $3 the placement id of a leave view, 0 for none), the
// contributor's approved claims and placements, and the leave row.
const plansSQL = `SELECT jsonb_build_object(
 'plans', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', p.id, 'title', p.title, 'kind', p.scope_kind, 'scope_ids', to_jsonb(p.scope_ids),
   'days', p.days, 'price', p.price_minor, 'currency', p.currency, 'spots', p.spots,
   'live', (SELECT coalesce(jsonb_agg(jsonb_build_object('scope', l.scope_id, 'n', l.n, 'until', l.until)), '[]'::jsonb)
     FROM (SELECT scope_id, count(*) AS n, min(coalesce(ends_at, hold_until)) AS until FROM lst_placements
       WHERE plan_id = p.id AND ((status = 'active' AND ends_at > $2::timestamptz) OR (status = 'held' AND hold_until >= $2::timestamptz))
       GROUP BY scope_id) l)) ORDER BY p.id), '[]'::jsonb)
   FROM lst_plans p WHERE p.active AND p.deleted_at IS NULL),
 'claims', (SELECT coalesce(jsonb_agg(jsonb_build_object('entity', c.entity_id, 'name', c.name, 'area_id', c.area_id, 'refs', to_jsonb(c.refs))), '[]'::jsonb)
   FROM (SELECT cl.entity_id, coalesce(e.name, '') AS name, coalesce(e.area_id, '') AS area_id, e.refs
     FROM lst_claims cl JOIN lst_entries e ON e.entity_id = cl.entity_id AND e.published
     WHERE cl.contributor_id = $1::bigint AND cl.status = 'approved' ORDER BY cl.created_at, cl.id LIMIT 10) c),
 'mine', (SELECT coalesce(jsonb_agg(jsonb_build_object('plan_id', m.plan_id, 'scope', m.scope_id, 'entity', m.entity_id, 'status', m.status,
   'title', m.title, 'name', m.name, 'amount', m.amount_minor, 'currency', m.currency, 'comp', m.comp, 'ends_at', m.ends_at)), '[]'::jsonb)
   FROM (SELECT x.plan_id, x.scope_id, x.entity_id, x.status, p.title, coalesce(e.name, '') AS name, x.amount_minor, x.currency, x.comp, x.ends_at
     FROM lst_placements x JOIN lst_plans p ON p.id = x.plan_id LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
     WHERE x.contributor_id = $1::bigint AND x.status IN ('held', 'active', 'ended', 'refunded') ORDER BY x.created_at DESC, x.id DESC LIMIT 20) m),
 'leave', (SELECT to_jsonb(r) FROM (SELECT checkout_url FROM lst_placements WHERE id = $3::bigint AND contributor_id = $1::bigint
   AND status = 'held' AND hold_until >= $2::timestamptz) r))`

type planLive struct {
	Scope string     `json:"scope"`
	N     int        `json:"n"`
	Until *time.Time `json:"until"`
}

type planRow struct {
	ID       int64      `json:"id"`
	Title    string     `json:"title"`
	Kind     string     `json:"kind"`
	ScopeIDs []string   `json:"scope_ids"`
	Days     int        `json:"days"`
	Price    int64      `json:"price"`
	Currency string     `json:"currency"`
	Spots    int        `json:"spots"`
	Live     []planLive `json:"live"`
}

type claimRow struct {
	Entity string   `json:"entity"`
	Name   string   `json:"name"`
	AreaID string   `json:"area_id"`
	Refs   []string `json:"refs"`
}

type mineRow struct {
	PlanID   int64      `json:"plan_id"`
	Scope    string     `json:"scope"`
	Entity   string     `json:"entity"`
	Status   string     `json:"status"`
	Title    string     `json:"title"`
	Name     string     `json:"name"`
	Amount   int64      `json:"amount"`
	Currency string     `json:"currency"`
	Comp     bool       `json:"comp"`
	EndsAt   *time.Time `json:"ends_at"`
}

type plansData struct {
	Plans  []planRow  `json:"plans"`
	Claims []claimRow `json:"claims"`
	Mine   []mineRow  `json:"mine"`
	Leave  *struct {
		URL string `json:"checkout_url"`
	} `json:"leave"`
}

// scopeLeft is how many spots of the plan are free in the scope and, when
// none is, when the first one frees up.
func (p planRow) scopeLeft(scope string) (left int, until *time.Time) {
	left = p.Spots
	for _, l := range p.Live {
		if l.Scope == scope {
			left -= l.N
			until = l.Until
		}
	}
	return max(left, 0), until
}

// planScopes are the scopes the plan sells: the site, or its scope ids.
func (p planRow) planScopes() []string {
	if p.Kind == "site" {
		return []string{siteScope}
	}
	return p.ScopeIDs
}

func shortDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("2 Jan")
}

// fillPlans sets the view model of the first visible placement_plans block and
// of every one with kind "site". A host or database error leaves the block as
// it was.
func fillPlans(p sdk.PageContext, blocks []sdk.Block, s settings) {
	fillPlaced(p, blocks, s)
	fillLedger(p, blocks, s)
	for i, b := range blocks {
		if b.Type != plansType || b.Hidden || isPlacedBlock(b) || isLedgerBlock(b) {
			continue
		}
		if nb, ok := plansPage(p, b, s); ok {
			blocks[i] = nb
		}
		return
	}
}

func plansPage(p sdk.PageContext, b sdk.Block, s settings) (sdk.Block, bool) {
	key, err := hmacSecret()
	if err != nil {
		return b, false
	}
	words := plansWords(b)
	var v view
	if t := p.Query["t"]; t != "" {
		v, _ = readView(key, t)
	}
	bk := signBack(key, back{P: p.Path})
	if bk == "" {
		return b, false
	}
	me := sessionOf(p.Cookies)
	var who, leaveID int64
	if me != nil {
		who = me.ID
		if v.K == "leave" && placementIDRe.MatchString(v.M) {
			leaveID, _ = strconv.ParseInt(v.M, 10, 64)
		}
	}
	var data plansData
	if dbJSON(plansSQL, &data, who, stamp(now()), leaveID) != nil {
		return b, false
	}
	lst := map[string]any{"action": checkoutPath, "b": bk, "title": words["title"], "note": words["note"]}
	switch {
	case v.K == "paid" || v.K == "cancel":
		lst["message"] = words[v.K]
	case v.K == "msg" && slices.Contains(plansMessages, v.M):
		lst["message"] = words[v.M]
	}
	plans := make([]map[string]any, 0, len(data.Plans))
	for _, pl := range data.Plans {
		plans = append(plans, planView(pl, words))
	}
	lst["plans_title"] = words["plans_title"]
	lst["plans"] = plans
	if me != nil {
		lst["c"] = csrfFor(key, me.SidHash)
		lst["offers_title"] = words["offers_title"]
		lst["offers"] = offersView(data, words)
		if mine := mineView(data.Mine, s, words); mine != nil {
			lst["mine"] = mine
		}
		if data.Leave != nil && checkoutURLOK(data.Leave.URL) {
			lst["leave"] = map[string]any{
				"title": words["leave_title"], "text": fmt.Sprintf(words["leave_text"], s.Place.HoldMinutes),
				"href": data.Leave.URL, "button": words["leave_button"],
			}
		}
	}
	c := maps.Clone(b.Content)
	if c == nil {
		c = map[string]any{}
	}
	c["lst"] = lst
	b.Content = c
	return b, true
}

// planView is the public line of one plan: the most free spots over its scopes.
func planView(pl planRow, words map[string]string) map[string]any {
	left, until := 0, (*time.Time)(nil)
	for _, sc := range pl.planScopes() {
		l, u := pl.scopeLeft(sc)
		if l > left {
			left = l
		}
		if l == 0 && (until == nil || (u != nil && u.Before(*until))) {
			until = u
		}
	}
	out := map[string]any{
		"title": pl.Title, "price": formatPrice(pl.Price, pl.Currency), "days": fmt.Sprintf(words["days"], pl.Days),
		"spots": pl.Spots, "left": left, "kind": pl.Kind,
	}
	if left == 0 {
		out["status"] = fmt.Sprintf(words["full_until"], shortDate(until))
	} else {
		out["status"] = fmt.Sprintf(words["spots_left"], left, pl.Spots)
	}
	return out
}

// offersView lists, per claimed entry, the plan scopes the entry may buy. Scope
// names come from entities.get, at most maxScopeLookups of them; a scope whose
// name cannot be read is left out.
func offersView(data plansData, words map[string]string) []map[string]any {
	names := map[string]string{}
	lookups := 0
	nameOf := func(scope string) string {
		if n, ok := names[scope]; ok {
			return n
		}
		if lookups == maxScopeLookups {
			return ""
		}
		lookups++
		var e entryRef
		if callHost(sdk.FnEntitiesGet, map[string]any{"id": scope}, &e) == nil {
			names[scope] = label(e.Name)
		}
		return names[scope]
	}
	live := map[string]bool{}
	for _, m := range data.Mine {
		if m.Status == "held" || m.Status == "active" {
			live[fmt.Sprint(m.PlanID, "|", m.Scope, "|", m.Entity)] = true
		}
	}
	offers := []map[string]any{}
	for _, cl := range data.Claims {
		var opts []map[string]any
		for _, pl := range data.Plans {
			t := placementTarget{Kind: pl.Kind, ScopeIDs: pl.ScopeIDs, AreaID: cl.AreaID, Refs: cl.Refs}
			var scopes []string
			switch pl.Kind {
			case "site":
				scopes = []string{siteScope}
			case "area":
				scopes = []string{cl.AreaID}
			default:
				scopes = cl.Refs
			}
			for _, sc := range slices.Compact(slices.Clone(scopes)) {
				if sc == "" || !t.allowed(sc) {
					continue
				}
				text := pl.Title
				if pl.Kind != "site" {
					n := nameOf(sc)
					if n == "" {
						continue
					}
					text = fmt.Sprintf(words["top_of"], n)
				}
				left, until := pl.scopeLeft(sc)
				o := map[string]any{
					"plan": strconv.FormatInt(pl.ID, 10), "scope": sc, "label": text,
					"price": formatPrice(pl.Price, pl.Currency), "days": fmt.Sprintf(words["days"], pl.Days),
				}
				switch {
				case live[fmt.Sprint(pl.ID, "|", sc, "|", cl.Entity)]:
					o["disabled"], o["status"] = true, words["already"]
				case left == 0:
					o["disabled"], o["status"] = true, fmt.Sprintf(words["full_until"], shortDate(until))
				default:
					o["status"] = fmt.Sprintf(words["spots_left"], left, pl.Spots)
				}
				opts = append(opts, o)
			}
		}
		if len(opts) > 0 {
			offers = append(offers, map[string]any{"name": plainText(cl.Name, false), "entity": cl.Entity, "options": opts, "buy": words["buy"]})
		}
	}
	return offers
}

// mineView lists the contributor's own placements; nil when there are none.
func mineView(rows []mineRow, s settings, words map[string]string) map[string]any {
	if len(rows) == 0 {
		return nil
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		status := words[r.Status]
		if r.Status == "active" && r.EndsAt != nil {
			status = fmt.Sprintf(words["active"], r.EndsAt.UTC().Format("2 January"))
		}
		it := map[string]any{"title": r.Title, "name": plainText(r.Name, false), "status": status}
		if r.Amount > 0 && !r.Comp {
			it["amount"] = formatPrice(r.Amount, r.Currency)
		}
		items = append(items, it)
	}
	return map[string]any{
		"title": words["mine_title"], "items": items,
		"remind": fmt.Sprintf(words["remind"], s.Place.ReminderDays), "receipt": words["receipt"],
	}
}
