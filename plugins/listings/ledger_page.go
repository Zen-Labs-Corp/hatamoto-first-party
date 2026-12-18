package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// isLedgerBlock is a placement_plans block with the prop kind "credits": it
// sells credit plans instead of featured spots (kit contract section 4).
func isLedgerBlock(b sdk.Block) bool {
	return b.Type == plansType && paramText(b.Content["kind"]) == "credits"
}

// ledgerText are the words of a credits block; the block's text prop
// overrides each of them.
var ledgerText = map[string]string{
	"title": "Choose a plan", "entries": "%d entries", "entry": "1 entry", "days": "%d days",
	"featured_days": "Featured for %d days", "feature_only": "1 featured upgrade",
	"use_within": "Use within 12 months", "addon": "Add a featured upgrade", "buy": "Continue to payment",
	"balance": "%d credits left. Use them by %s.", "feature_balance": "%d featured upgrades left.",
	"balance_one": "1 credit left. Use it by %s.", "feature_balance_one": "1 featured upgrade left.",
	"free_first":  "Your first entry is free.",
	"leave_title": "You are leaving for secure checkout", "leave_text": "You will pay on Stripe. Card details never reach this site.",
	"leave_button": "Continue to secure checkout",
	"credits_paid": "Payment received.", "credits_pending": "Payment received; it is being confirmed.",
	"credits_cancel": "Checkout was cancelled. Nothing was charged.",
	"pay_off":        "Payments are not set up on this site.", "pay_down": "Payment is not available right now. Try again later.",
	"slow_down": "Too many tries. Try again tomorrow.", "gone": "That plan is no longer on offer.", "signed_out": "Sign in to buy credits.",
}

// ledgerMessages are the status words a redirect can carry to a credits block.
var ledgerMessages = []string{"pay_off", "pay_down", "slow_down", "gone", "signed_out"}

func ledgerWords(b sdk.Block) map[string]string {
	words := maps.Clone(ledgerText)
	if m, ok := b.Content["text"].(map[string]any); ok {
		for k := range ledgerText {
			if v, ok := m[k].(string); ok && label(v) != "" {
				words[k] = label(v)
			}
		}
	}
	return words
}

// ledgerPageSQL answers everything a credits block shows: the active plans,
// the contributor's balance ($1, 0 when signed out; $2 the clock), whether
// the contributor has any ledger row yet and the purchase of a leave or paid
// view ($3, 0 for none; only the contributor's own).
const ledgerPageSQL = `SELECT jsonb_build_object(
 'plans', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', p.id, 'title', p.title, 'price', p.price_minor, 'currency', p.currency,
   'credits', p.credits, 'days', p.days, 'featured_days', p.featured_days) ORDER BY p.sort, p.id), '[]'::jsonb)
   FROM lst_credit_plans p WHERE p.active AND p.deleted_at IS NULL),
 'entry', (SELECT coalesce(sum(remaining), 0)::int FROM lst_credits WHERE contributor_id = $1::bigint AND kind = 'entry' AND remaining > 0 AND expires_at > $2::timestamptz),
 'feature', (SELECT coalesce(sum(remaining), 0)::int FROM lst_credits WHERE contributor_id = $1::bigint AND kind = 'feature' AND remaining > 0 AND expires_at > $2::timestamptz),
 'until', (SELECT min(expires_at) FROM lst_credits WHERE contributor_id = $1::bigint AND remaining > 0 AND expires_at > $2::timestamptz),
 'has_rows', EXISTS (SELECT 1 FROM lst_credits WHERE contributor_id = $1::bigint),
 'purchase', (SELECT jsonb_build_object('status', status, 'checkout_url', checkout_url) FROM lst_credits
   WHERE id = $3::bigint AND contributor_id = $1::bigint AND reason = 'purchase'))`

type ledgerPlanRow struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Price        int64  `json:"price"`
	Currency     string `json:"currency"`
	Credits      int    `json:"credits"`
	Days         int    `json:"days"`
	FeaturedDays int    `json:"featured_days"`
}

type ledgerPageData struct {
	Plans    []ledgerPlanRow `json:"plans"`
	Entry    int             `json:"entry"`
	Feature  int             `json:"feature"`
	Until    *time.Time      `json:"until"`
	HasRows  bool            `json:"has_rows"`
	Purchase *struct {
		Status string `json:"status"`
		URL    string `json:"checkout_url"`
	} `json:"purchase"`
}

// fillLedger sets the view model of every visible credits block. A host or
// database error leaves the block as it was.
func fillLedger(p sdk.PageContext, blocks []sdk.Block, s settings) {
	for i, b := range blocks {
		if b.Hidden || !isLedgerBlock(b) {
			continue
		}
		if nb, ok := ledgerPage(p, b, s); ok {
			blocks[i] = nb
		}
	}
}

func ledgerPage(p sdk.PageContext, b sdk.Block, s settings) (sdk.Block, bool) {
	key, err := hmacSecret()
	if err != nil {
		return b, false
	}
	words := ledgerWords(b)
	var v view
	if t := p.Query["t"]; t != "" {
		v, _ = readView(key, t)
	}
	bk := signBack(key, back{P: p.Path})
	if bk == "" {
		return b, false
	}
	me := sessionOf(p.Cookies)
	var who, purchaseID int64
	if me != nil {
		who = me.ID
		if (v.K == "leave_credits" || v.K == "credits_paid") && placementIDRe.MatchString(v.M) {
			purchaseID, _ = strconv.ParseInt(v.M, 10, 64)
		}
	}
	at := now()
	var data ledgerPageData
	if dbJSON(ledgerPageSQL, &data, who, stamp(at), purchaseID) != nil {
		return b, false
	}
	lst := map[string]any{"action": checkoutPath, "b": bk, "kind": "credits", "title": words["title"], "use_within": words["use_within"]}
	switch {
	case v.K == "credits_cancel":
		lst["message"] = words["credits_cancel"]
	case v.K == "credits_paid" && data.Purchase != nil:
		if data.Purchase.Status == "paid" {
			lst["message"] = words["credits_paid"]
		} else {
			lst["message"] = words["credits_pending"]
		}
	case v.K == "msg" && slices.Contains(ledgerMessages, v.M):
		lst["message"] = words[v.M]
	}
	if s.Ledger.FreeFirstEntry && !data.HasRows {
		lst["free_first"] = words["free_first"]
	}
	lst["credit_plans"] = ledgerPlanViews(data.Plans, words, me != nil)
	if me == nil {
		lst["signed_out"] = words["signed_out"]
	} else {
		lst["c"] = csrfFor(key, me.SidHash)
		lst["buy"] = words["buy"]
		if bal := ledgerBalanceLines(data, words); len(bal) > 0 {
			lst["balance"] = bal
		}
		if v.K == "leave_credits" && data.Purchase != nil && data.Purchase.Status == "open" && checkoutURLOK(data.Purchase.URL) {
			lst["leave"] = map[string]any{
				"title": words["leave_title"], "text": words["leave_text"], "href": data.Purchase.URL, "button": words["leave_button"],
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

// ledgerBalanceLines are the contributor's credits left, one line per kind.
func ledgerBalanceLines(d ledgerPageData, words map[string]string) []string {
	var out []string
	if d.Entry > 0 && d.Until != nil {
		until := d.Until.UTC().Format("2 January 2006")
		if d.Entry == 1 {
			out = append(out, fmt.Sprintf(words["balance_one"], until))
		} else {
			out = append(out, fmt.Sprintf(words["balance"], d.Entry, until))
		}
	}
	if d.Feature == 1 {
		out = append(out, words["feature_balance_one"])
	} else if d.Feature > 0 {
		out = append(out, fmt.Sprintf(words["feature_balance"], d.Feature))
	}
	return out
}

// ledgerPlanViews are the plans on offer. A plan that grants entries offers
// the feature-only plans of its currency as an add-on; a signed-out visitor
// sees the lines without add-ons.
func ledgerPlanViews(plans []ledgerPlanRow, words map[string]string, signedIn bool) []map[string]any {
	out := make([]map[string]any, 0, len(plans))
	for _, pl := range plans {
		grants := words["feature_only"]
		switch {
		case pl.Credits == 1:
			grants = words["entry"]
		case pl.Credits > 1:
			grants = fmt.Sprintf(words["entries"], pl.Credits)
		}
		it := map[string]any{"id": strconv.FormatInt(pl.ID, 10), "title": pl.Title, "price": formatPrice(pl.Price, pl.Currency), "grants": grants}
		if pl.Credits > 0 {
			it["days"] = fmt.Sprintf(words["days"], pl.Days)
		}
		if pl.FeaturedDays > 0 {
			it["featured"] = fmt.Sprintf(words["featured_days"], pl.FeaturedDays)
		}
		if signedIn && pl.Credits > 0 {
			var addons []map[string]any
			for _, a := range plans {
				if a.Credits == 0 && a.Currency == pl.Currency {
					addons = append(addons, map[string]any{
						"id": strconv.FormatInt(a.ID, 10), "label": fmt.Sprintf("%s · %s · %s", words["addon"], a.Title, formatPrice(a.Price, a.Currency)),
					})
				}
			}
			if len(addons) > 0 {
				it["addons"] = addons
			}
		}
		out = append(out, it)
	}
	return out
}
