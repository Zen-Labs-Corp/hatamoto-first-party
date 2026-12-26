package main

import (
	"slices"
	"strings"
	"time"
)

// planCard is the plan as the account page shows it.
type planCard struct {
	Title      string // "Free member", or "<tier>, yearly"
	Price      string // "EUR 90", empty for free and comps
	Line       string // renewal, end, payment or comp line
	ManageHref string // the billing portal route, only with a Stripe customer
	PlansHref  string // the plans page, for a free member
	Free       bool

	// Renewing is set while a paid plan renews: RenewsOn is the date and
	// RenewsBy "by invoice" or "by card".
	Renewing           bool
	RenewsOn, RenewsBy string
	// Lapsed is set for a member whose plan ended: EndedOn is the date, or ""
	// when the books hold none.
	Lapsed  bool
	EndedOn string
}

const (
	cardDate   = "2 Jan 2006"
	portalPath = "/p/members/portal"
)

// planCardFor describes a member's plan at now. t is the tier of the plan (or of
// the comp) and may be nil, then the slug is used. A subscription that still
// grants access is shown before a comp; everything else is the free plan.
func planCardFor(p planState, t *tier, at time.Time, graceDays int) planCard {
	c := planCard{Title: "Free member", Free: true, PlansHref: pathSubscribe}
	if p.CustomerID != "" {
		c.ManageHref = portalPath
	}
	sub := p
	sub.CompTier, sub.CompUntil = "", nil
	if subPaid, _ := holdsPaid(sub, at, graceDays); subPaid {
		c.Free, c.PlansHref = false, ""
		c.Title = tierLabel(p.Tier, t)
		switch p.Interval {
		case "year":
			c.Title += ", yearly"
		case "month":
			c.Title += ", monthly"
		case intervalQuarter:
			c.Title += ", every 3 months"
		}
		c.Price = tierPrice(t, p.Interval)
		c.Line = subscriptionLine(p, at)
		if p.Status != "past_due" && p.Status != "canceled" && !p.CancelAtEnd && p.Status != "trialing" && p.PeriodEnd != nil && !invoiceOverdue(p, at) {
			c.Renewing, c.RenewsOn, c.RenewsBy = true, p.PeriodEnd.UTC().Format(cardDate), collectionLabel(p)
		}
		return c
	}
	if paid, _ := holdsPaid(planState{CompTier: p.CompTier, CompUntil: p.CompUntil}, at, graceDays); paid {
		c.Free, c.PlansHref = false, ""
		c.Title = "Complimentary"
		if p.CompTier != "" {
			c.Title = tierLabel(p.CompTier, t)
		}
		c.Line = "Complimentary"
		if p.CompUntil != nil {
			c.Line += " until " + p.CompUntil.UTC().Format(cardDate)
		}
		return c
	}
	// A plan that existed and no longer grants access has lapsed.
	if p.Status != "" && p.Status != "incomplete" && p.Status != "incomplete_expired" {
		c.Lapsed = true
		switch {
		case p.PeriodEnd != nil && p.Status == "canceled":
			c.EndedOn = p.PeriodEnd.UTC().Format(cardDate)
		case p.InvoiceDueAt != nil: // the epoch is a first invoice that never granted access: no date
			if p.InvoiceDueAt.Unix() > 0 {
				c.EndedOn = p.InvoiceDueAt.AddDate(0, 0, graceDays).UTC().Format(cardDate)
			}
		case p.PastDueSince != nil:
			c.EndedOn = p.PastDueSince.AddDate(0, 0, graceDays).UTC().Format(cardDate)
		case p.PeriodEnd != nil && p.PeriodEnd.Before(at):
			c.EndedOn = p.PeriodEnd.UTC().Format(cardDate)
		}
	}
	return c
}

// collectionLabel says how a plan is paid: "by invoice", else "by card".
func collectionLabel(p planState) string {
	if p.Collection == "invoice" {
		return "by invoice"
	}
	return "by card"
}

// invoiceOverdue is true for an invoice plan whose open invoice is past its
// due date (still inside the grace, or access would have ended).
func invoiceOverdue(p planState, at time.Time) bool {
	return p.Collection == "invoice" && p.InvoiceDueAt != nil && p.InvoiceDueAt.Unix() > 0 && !at.Before(*p.InvoiceDueAt)
}

func tierLabel(slug string, t *tier) string {
	if t != nil && t.Name != "" {
		return t.Name
	}
	return slug
}

// tierPrice is the amount the plan costs per interval, from the tier row.
func tierPrice(t *tier, interval string) string {
	if t == nil {
		return ""
	}
	amount := t.Monthly
	switch interval {
	case "year":
		amount = t.Annual
	case intervalQuarter:
		amount = t.Quarterly
	}
	if amount == nil {
		return ""
	}
	return shortAmount(*amount, t.Currency)
}

func subscriptionLine(p planState, at time.Time) string {
	end := ""
	if p.PeriodEnd != nil {
		end = " " + p.PeriodEnd.UTC().Format(cardDate)
	}
	switch {
	case p.Status == "past_due" && p.Collection == "invoice", invoiceOverdue(p, at) && p.Status != "canceled":
		return "Invoice overdue"
	case p.Status == "past_due":
		return "Payment failed: update your card"
	case p.Status == "canceled" || p.CancelAtEnd:
		return "Ends" + end
	case p.Status == "trialing":
		return "Trial ends" + end
	case end != "" && p.Collection == "invoice":
		return "Renews" + end + ", by invoice"
	case end != "":
		return "Renews" + end
	}
	return ""
}

// accountPlan adds the plan card to the account content. A host error leaves
// the free card: the page never fails because of the plan.
func accountPlan(c map[string]any, memberID int64) {
	p, err := planOf(memberID)
	if err != nil {
		logWarn("account: plan " + hostCode(err))
		return
	}
	grace := defaultGraceDays
	var t *tier
	slug := p.Tier
	if slug == "" {
		slug = p.CompTier
	}
	if p.Status != "" || p.CompTier != "" || p.CompUntil != nil {
		if s, err := loadSettings(); err == nil {
			grace = s.graceDays()
		}
		if slug != "" {
			if t, err = tierBySlug(slug); err != nil {
				logWarn("account: tier " + hostCode(err))
			}
		}
	}
	card := planCardFor(p, t, now(), grace)
	c["plan"] = card.Title
	if card.Price != "" {
		c["plan_price"] = card.Price
	}
	if card.Line != "" {
		c["plan_line"] = card.Line
	}
	meta := card.Price
	if meta != "" {
		switch p.Interval {
		case "year":
			meta += " a year"
		case "month":
			meta += " a month"
		case intervalQuarter:
			meta += " every 3 months"
		}
	}
	if card.Line != "" {
		if meta != "" {
			meta += " · "
		}
		meta += card.Line
	}
	if meta != "" {
		c["plan_meta"] = meta
	}
	if card.Renewing {
		c["renews"] = map[string]any{"date": card.RenewsOn, "by": card.RenewsBy}
	}
	if card.Lapsed {
		line := "Your membership has ended."
		if card.EndedOn != "" {
			line = "Your membership ended on " + card.EndedOn + "."
		}
		c["lapsed"] = map[string]any{"ended": card.EndedOn, "line": line + " Renew to get your member access back.", "renew_href": pathSubscribe}
	}
	if t != nil && slices.Contains(grantedTiers(p, now(), grace), t.Slug) {
		accountPerks(c, *t, memberID)
	}
	accountFeed(c, memberID, p, now(), grace)
	if card.ManageHref != "" {
		c["manage_href"] = card.ManageHref
	}
	if card.PlansHref != "" && !card.Lapsed { // the lapsed block has its own Renew now link
		if card.Free && card.ManageHref == "" && coursesActive() && !sellsPlans() {
			c["no_plan"] = true
		} else {
			c["plans_href"] = card.PlansHref
		}
	}
}

// sellsPlans is false only when the tiers read and none is on offer; an error
// keeps the plan line and link as before.
func sellsPlans() bool {
	tiers, err := offeredTiers()
	if err != nil {
		logWarn("account: tiers " + hostCode(err))
		return true
	}
	return len(tiers) > 0
}

// coursesActive is true when course features run; any error answers false, so
// the plan line stays as it was before courses.
func coursesActive() bool {
	cfg, err := loadSettings()
	if err != nil {
		return false
	}
	on, err := courseOn(cfg)
	return err == nil && on
}

// sqlNextRun is the soonest open delivery run of a tier from a day on, with
// where this member's items go: the choice and the town, never the whole address.
const sqlNextRun = `SELECT coalesce(jsonb_agg(x), '[]'::jsonb) FROM (SELECT r.name, to_char(r.date, 'YYYY-MM-DD') AS date, ` +
	`coalesce(m.fulfilment, '') AS fulfilment, coalesce(m.delivery_address->>'line1', '') AS line1, coalesce(m.delivery_address->>'city', '') AS city ` +
	`FROM delivery_runs r JOIN members m ON m.id = $2::bigint WHERE r.tier = $1::bigint AND r.state = 'open' AND r.date >= $3::date ` +
	`ORDER BY r.date LIMIT 1) x`

// accountPerks adds what the member's own tier gives: its perks and the next
// delivery run. It is called only for a tier the member holds now, and the
// content goes to /account alone (private, never cached). A host error skips
// the run line; the page never fails because of it.
func accountPerks(c map[string]any, t tier, memberID int64) {
	var lines []string
	for _, line := range strings.Split(t.PerksText, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 0 || t.PerksCode != "" {
		c["perks"] = map[string]any{"lines": lines, "code": t.PerksCode}
	}
	if !t.delivers() {
		return
	}
	var rows []struct {
		Name       string `json:"name"`
		Date       string `json:"date"`
		Fulfilment string `json:"fulfilment"`
		Line1      string `json:"line1"`
		City       string `json:"city"`
	}
	if err := dbJSON(sqlNextRun, &rows, t.ID, memberID, now().UTC().Format("2006-01-02")); err != nil {
		logWarn("account: next run " + hostCode(err))
		return
	}
	if len(rows) == 0 {
		return
	}
	r := rows[0]
	to := "collection"
	if r.Fulfilment == "delivery" {
		to = strings.Join(nonEmpty(r.Line1, r.City), ", ")
	}
	date := r.Date
	if d, err := time.Parse("2006-01-02", r.Date); err == nil {
		date = d.Format(cardDate)
	}
	c["next_run"] = map[string]any{"name": r.Name, "date": date, "to": to}
}

// nonEmpty is the arguments that are not empty.
func nonEmpty(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
